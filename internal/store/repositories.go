package store

import (
	"errors"
	"time"

	"gorm.io/gorm"
)

// repoColumns are the fields owned by GitHub. User-owned fields (note, tags,
// starred) are deliberately handled separately so a sync never loses them.
var repoColumns = []string{
	"full_name", "name", "owner", "description", "html_url", "homepage",
	"language", "topics", "stargazers", "forks", "open_issues",
	"is_fork", "archived", "pushed_at", "starred_at", "starred",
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
func (s *Store) SyncRepos(userID uint, repos []Repository) (SyncResult, error) {
	var result SyncResult
	githubIDs := make([]int64, 0, len(repos))

	err := s.DB.Transaction(func(tx *gorm.DB) error {
		for _, incoming := range repos {
			incoming.UserID = userID
			incoming.Starred = true
			incoming.Tags = nil
			githubIDs = append(githubIDs, incoming.GithubID)

			var existing Repository
			err := tx.Where("user_id = ? AND github_id = ?", userID, incoming.GithubID).First(&existing).Error
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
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
				Where("user_id = ? AND starred = ? AND github_id NOT IN ?", userID, true, githubIDs).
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

// RepoFilter is the whitelisted set of list/search options.
type RepoFilter struct {
	Q        string
	Language string
	TagID    uint
	Starred  string // "", "1" or "0"
	Category string // fixed AI category slug, "" for all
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

// ListRepos returns a page of repositories plus the total matching count.
func (s *Store) ListRepos(userID uint, f RepoFilter) ([]Repository, int64, error) {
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
	if f.Starred == "1" {
		q = q.Where("starred = ?", true)
	} else if f.Starred == "0" {
		q = q.Where("starred = ?", false)
	}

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

// UpdateRepo edits only the user-owned note field.
func (s *Store) UpdateRepo(userID, id uint, note string) error {
	return s.DB.Model(&Repository{}).
		Where("id = ? AND user_id = ?", id, userID).
		Update("note", note).Error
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
