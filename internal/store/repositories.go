package store

import (
	"errors"
	"time"

	"gorm.io/gorm"
)

// repoColumns are the fields owned by GitHub. User-owned fields (note, tags)
// are deliberately handled separately so a sync never loses them.
//
// "starred" belongs here even though it reads like local state: a repo that
// shows up in a sync is starred on GitHub right now, so an existing row must be
// flipped back to true. Without it a repo that was un-starred and starred again
// stays flagged false and the purge button would delete it.
var repoColumns = []string{
	"full_name", "name", "owner", "description", "html_url", "homepage",
	"language", "topics", "stargazers", "forks", "open_issues",
	"is_fork", "archived", "pushed_at", "starred_at", "starred",
}

// githubFields is the map form of repoColumns, used when a row has to be
// rewritten together with its provenance columns (see the import claim below).
func githubFields(in Repository) map[string]any {
	return map[string]any{
		"full_name": in.FullName, "name": in.Name, "owner": in.Owner,
		"description": in.Description, "html_url": in.HTMLURL, "homepage": in.Homepage,
		"language": in.Language, "topics": in.Topics,
		"stargazers": in.Stargazers, "forks": in.Forks, "open_issues": in.OpenIssues,
		"is_fork": in.IsFork, "archived": in.Archived,
		"pushed_at": in.PushedAt, "starred_at": in.StarredAt,
	}
}

// SyncResult describes what a sync run did.
type SyncResult struct {
	Created   int `json:"created"`
	Updated   int `json:"updated"`
	Unstarred int `json:"unstarred"`
	Total     int `json:"total"`
}

// SyncRepos upserts a full page set of stars and flags repos that are no
// longer starred on GitHub. It never deletes user data.
//
// Only rows owned by GitHub are considered: an import brought repos that were
// never starred on this account, and a pull that does not see them must not
// label them "un-starred" — that would put them one click away from the purge
// button. When the user later stars an imported repo for real, the imported row
// is claimed instead of duplicated, so its tags and note survive.
func (s *Store) SyncRepos(userID uint, repos []Repository) (SyncResult, error) {
	var result SyncResult
	githubIDs := make([]int64, 0, len(repos))

	err := s.DB.Transaction(func(tx *gorm.DB) error {
		for _, incoming := range repos {
			incoming.UserID = userID
			incoming.Starred = true
			incoming.Source = SourceGitHub
			incoming.ImportBatch = ""
			incoming.Tags = nil
			githubIDs = append(githubIDs, incoming.GithubID)

			var existing Repository
			err := tx.Where("user_id = ? AND github_id = ?", userID, incoming.GithubID).First(&existing).Error
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
				if claimed, err := s.claimImported(tx, userID, incoming); err != nil {
					return err
				} else if claimed {
					result.Updated++
					continue
				}
				if err := tx.Create(&incoming).Error; err != nil {
					return err
				}
				result.Created++
			case err != nil:
				return err
			default:
				if err := tx.Model(&existing).Select(repoColumns).Updates(incoming).Error; err != nil {
					return err
				}
				result.Updated++
			}
		}

		if len(githubIDs) > 0 {
			res := tx.Model(&Repository{}).
				Where("user_id = ? AND source = ? AND starred = ? AND github_id NOT IN ?",
					userID, SourceGitHub, true, githubIDs).
				Update("starred", false)
			if res.Error != nil {
				return res.Error
			}
			result.Unstarred = int(res.RowsAffected)
		}
		return nil
	})

	result.Total = len(repos)
	return result, err
}

// claimImported turns an imported row for the same repository into a GitHub row
// instead of leaving a duplicate behind once the user actually stars it. It
// reports whether a row was claimed.
func (s *Store) claimImported(tx *gorm.DB, userID uint, incoming Repository) (bool, error) {
	var imported Repository
	err := tx.Where("user_id = ? AND source = ? AND full_name = ?",
		userID, SourceImport, incoming.FullName).First(&imported).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	updates := githubFields(incoming)
	updates["github_id"] = incoming.GithubID
	updates["source"] = SourceGitHub
	updates["import_batch"] = ""
	updates["starred"] = true
	return true, tx.Model(&Repository{}).Where("id = ? AND user_id = ?", imported.ID, userID).
		Updates(updates).Error
}

// RepoFilter is the whitelisted set of list/search options.
type RepoFilter struct {
	Q        string
	Language string
	TagID    uint
	Starred  string // "", "1" or "0"
	Category string // fixed AI category slug, "" for all
	Source   string // "", SourceGitHub or SourceImport
	Batch    string // import batch key, "" for all
	Sort     string
	Page     int
	PageSize int
}

var sortClauses = map[string]string{
	"starred":  "starred DESC, starred_at DESC, id DESC",
	"stars":    "starred DESC, stargazers DESC, id DESC",
	"name":     "starred DESC, name ASC",
	"recent":   "starred DESC, pushed_at DESC, id DESC",
	"category": "starred DESC, category ASC, stargazers DESC, id DESC",
}

// filteredRepoQuery applies the whitelisted search options. Both the paginated
// list and the star map use it, so a filter can never behave differently in the
// two views.
func (s *Store) filteredRepoQuery(userID uint, f RepoFilter) *gorm.DB {
	q := s.DB.Model(&Repository{}).Where("repositories.user_id = ?", userID)
	if f.Q != "" {
		like := "%" + f.Q + "%"
		q = q.Where("(name LIKE ? OR full_name LIKE ? OR description LIKE ? OR note LIKE ?)", like, like, like, like)
	}
	if f.Language != "" {
		q = q.Where("language = ?", f.Language)
	}
	if f.TagID > 0 {
		q = q.Where("repositories.id IN (SELECT repository_id FROM repository_tags WHERE tag_id = ?)", f.TagID)
	}
	if f.Category != "" {
		q = q.Where("category = ?", f.Category)
	}
	if f.Source == SourceGitHub || f.Source == SourceImport {
		q = q.Where("source = ?", f.Source)
	}
	if f.Batch != "" {
		q = q.Where("import_batch = ?", f.Batch)
	}
	if f.Starred == "1" {
		q = q.Where("starred = ?", true)
	} else if f.Starred == "0" {
		q = q.Where("starred = ?", false)
	}
	return q
}

// ListRepos returns a page of repositories plus the total matching count.
func (s *Store) ListRepos(userID uint, f RepoFilter) ([]Repository, int64, error) {
	q := s.filteredRepoQuery(userID, f)

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	order, ok := sortClauses[f.Sort]
	if !ok {
		order = sortClauses["starred"]
	}
	var repos []Repository
	err := q.Preload("Tags").Order(order).
		Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).
		Find(&repos).Error
	return repos, total, err
}

// StarNode is the minimum a 3D scene needs from a repository: identity for the
// tooltip, a weight for the node radius, and the two labels that decide colour
// and clustering. Nothing else leaves the database for the star map.
type StarNode struct {
	ID         uint   `json:"id"`
	FullName   string `json:"full_name"`
	Name       string `json:"name"`
	Owner      string `json:"owner"`
	Language   string `json:"language"`
	Category   string `json:"category"`
	Stargazers int    `json:"stargazers"`
	Forks      int    `json:"forks"`
	Starred    bool   `json:"starred"`
	HTMLURL    string `json:"html_url"`
}

// StarMap returns every repository matching the filter as a flat node list,
// ordered by star count so a client can draw the heaviest nodes last. The cap
// keeps a pathological library from shipping megabytes: nodes past it are the
// dimmest faint stars, which the scene would draw at a sub-pixel radius anyway.
func (s *Store) StarMap(userID uint, f RepoFilter, limit int) ([]StarNode, error) {
	if limit <= 0 {
		limit = 800
	}
	var nodes []StarNode
	err := s.filteredRepoQuery(userID, f).
		Select("id", "full_name", "name", "owner", "language", "category",
			"stargazers", "forks", "starred", "html_url").
		Order("stargazers DESC, id DESC").
		Limit(limit).
		Scan(&nodes).Error
	return nodes, err
}

// ListLanguages returns the distinct languages for the filter sidebar.
func (s *Store) ListLanguages(userID uint) ([]string, error) {
	var langs []string
	err := s.DB.Model(&Repository{}).
		Where("user_id = ? AND language <> ''", userID).
		Distinct().Order("language").Pluck("language", &langs).Error
	return langs, err
}

// GetRepo loads one repository, enforcing ownership.
func (s *Store) GetRepo(userID, id uint) (*Repository, error) {
	var repo Repository
	if err := s.DB.Preload("Tags").Where("id = ? AND user_id = ?", id, userID).First(&repo).Error; err != nil {
		return nil, err
	}
	return &repo, nil
}

// UpdateRepoFields edits user-owned fields: note and the AI category. A nil
// pointer leaves the field untouched; an empty category clears it, which also
// puts the repo back into the AI classification queue.
func (s *Store) UpdateRepoFields(userID, id uint, note, category *string) error {
	update := map[string]any{}
	if note != nil {
		update["note"] = *note
	}
	if category != nil {
		update["category"] = *category
	}

	// Ownership is checked with an explicit lookup instead of RowsAffected:
	// MySQL reports 0 affected rows when an UPDATE writes identical values
	// (unless CLIENT_FOUND_ROWS is on), which would turn a harmless re-save
	// into a bogus 404. This also gives an empty-payload PATCH a 404 for a
	// repo that does not exist or belongs to someone else.
	var count int64
	if err := s.DB.Model(&Repository{}).
		Where("id = ? AND user_id = ?", id, userID).
		Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return gorm.ErrRecordNotFound
	}
	if len(update) == 0 {
		return nil
	}
	return s.DB.Model(&Repository{}).
		Where("id = ? AND user_id = ?", id, userID).
		Updates(update).Error
}

// DeleteRepo removes one repository and its tag links.
func (s *Store) DeleteRepo(userID, id uint) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		var repo Repository
		if err := tx.Where("id = ? AND user_id = ?", id, userID).First(&repo).Error; err != nil {
			return err
		}
		if err := tx.Model(&repo).Association("Tags").Clear(); err != nil {
			return err
		}
		return tx.Delete(&repo).Error
	})
}

// PurgeUnstarred deletes every repository the user has un-starred on GitHub,
// together with its tag links, and reports how many rows went away. A sync only
// ever flags such rows; this is the explicit "throw them away" action, so it is
// permanent locally — GitHub itself is never touched.
//
// Imported rows are excluded twice over: they are never flagged by a sync, and
// this statement additionally pins source = github. A row that came from a
// shared file was never starred by this account, so "clear my un-starred repos"
// must not be able to delete it by accident.
func (s *Store) PurgeUnstarred(userID uint) (int64, error) {
	var removed int64
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		// repository_tags has no cascade, so the links must go first or they
		// would be left pointing at rows that no longer exist.
		if err := tx.Exec(`
			DELETE FROM repository_tags
			WHERE repository_id IN (
				SELECT id FROM repositories WHERE user_id = ? AND source = ? AND starred = ?
			)`, userID, SourceGitHub, false).Error; err != nil {
			return err
		}
		res := tx.Where("user_id = ? AND source = ? AND starred = ?", userID, SourceGitHub, false).
			Delete(&Repository{})
		if res.Error != nil {
			return res.Error
		}
		removed = res.RowsAffected
		return nil
	})
	return removed, err
}

// CountUnstarred counts the rows a purge would delete, so the UI can label the
// button without guessing from the current page. It must match the purge's
// filter exactly, or the button would promise to delete more than it does.
func (s *Store) CountUnstarred(userID uint) (int64, error) {
	var n int64
	err := s.DB.Model(&Repository{}).
		Where("user_id = ? AND source = ? AND starred = ?", userID, SourceGitHub, false).
		Count(&n).Error
	return n, err
}

// GetRepoByFullName loads one row by owner/name. It is used by the trending
// board, which knows repositories by name rather than by library ID.
func (s *Store) GetRepoByFullName(userID uint, fullName string) (*Repository, error) {
	var repo Repository
	err := s.DB.Where("user_id = ? AND full_name = ?", userID, fullName).First(&repo).Error
	if err != nil {
		return nil, err
	}
	return &repo, nil
}

// --- AI summary cache & classification -------------------------------------

// SaveRepoSummary caches the AI summary JSON for one repository.
func (s *Store) SaveRepoSummary(userID, id uint, summary string) error {
	now := time.Now()
	return s.DB.Model(&Repository{}).
		Where("id = ? AND user_id = ?", id, userID).
		Updates(map[string]any{"ai_summary": summary, "ai_summary_at": &now}).Error
}

// SaveRepoCategories writes a batch of category slugs. Ownership is enforced
// per row; rows that do not belong to the user are left untouched.
func (s *Store) SaveRepoCategories(userID uint, byID map[uint]string) error {
	if len(byID) == 0 {
		return nil
	}
	return s.DB.Transaction(func(tx *gorm.DB) error {
		for id, cat := range byID {
			if err := tx.Model(&Repository{}).
				Where("id = ? AND user_id = ?", id, userID).
				Update("category", cat).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// ReposForClassification returns starred repositories, oldest first. With
// onlyUncategorized it skips repos that already carry a category.
func (s *Store) ReposForClassification(userID uint, onlyUncategorized bool, limit int) ([]Repository, error) {
	if limit <= 0 {
		limit = 100
	}
	q := s.DB.Where("user_id = ? AND starred = ?", userID, true)
	if onlyUncategorized {
		q = q.Where("category = '' OR category IS NULL")
	}
	var repos []Repository
	err := q.Order("id").Limit(limit).Find(&repos).Error
	return repos, err
}

// CountRepos counts every repository row the user owns. It is deliberately
// filter-free: the readout needs a denominator that never moves when the user
// changes search or filters.
func (s *Store) CountRepos(userID uint) (int64, error) {
	var n int64
	err := s.DB.Model(&Repository{}).Where("user_id = ?", userID).Count(&n).Error
	return n, err
}

// CountReposBySource counts rows of one provenance, so the sidebar can label
// "imported" without reading the whole list.
func (s *Store) CountReposBySource(userID uint, source string) (int64, error) {
	var n int64
	err := s.DB.Model(&Repository{}).
		Where("user_id = ? AND source = ? AND starred = ?", userID, source, true).
		Count(&n).Error
	return n, err
}

// CountUncategorized counts starred repos without a category.
func (s *Store) CountUncategorized(userID uint) (int64, error) {
	var n int64
	err := s.DB.Model(&Repository{}).
		Where("user_id = ? AND starred = ? AND (category = '' OR category IS NULL)", userID, true).
		Count(&n).Error
	return n, err
}

// CategoryCounts returns the number of starred repos in each category.
func (s *Store) CategoryCounts(userID uint) (map[string]int64, error) {
	var rows []struct {
		Category string `gorm:"column:category"`
		Count    int64  `gorm:"column:c"`
	}
	err := s.DB.Raw(`
		SELECT category, COUNT(*) AS c
		FROM repositories
		WHERE user_id = ? AND starred = ? AND category <> ''
		GROUP BY category`, userID, true).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(rows))
	for _, r := range rows {
		out[r.Category] = r.Count
	}
	return out, nil
}

// --- trending leaderboard helpers -----------------------------------------

// InLibrary reports, for each given full_name, whether the user already has it
// starred locally. One query; unknown names simply read as false.
func (s *Store) InLibrary(userID uint, fullNames []string) (map[string]bool, error) {
	out := make(map[string]bool, len(fullNames))
	if len(fullNames) == 0 {
		return out, nil
	}
	var hits []string
	err := s.DB.Model(&Repository{}).
		Where("user_id = ? AND starred = ? AND full_name IN ?", userID, true, fullNames).
		Pluck("full_name", &hits).Error
	if err != nil {
		return nil, err
	}
	for _, name := range hits {
		out[name] = true
	}
	return out, nil
}

// SetRepoStarredByFullName mirrors a star/unstar done on GitHub into the local
// row, if one exists. A repo the user never synced is left alone: the next
// sync creates it with the right state.
func (s *Store) SetRepoStarredByFullName(userID uint, fullName string, starred bool) error {
	return s.DB.Model(&Repository{}).
		Where("user_id = ? AND full_name = ?", userID, fullName).
		Update("starred", starred).Error
}
