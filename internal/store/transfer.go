package store

import (
	"errors"
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
)

// The export file is a versioned document rather than a database dump. It only
// carries what another Starfolio instance needs to reproduce the library, and
// it is written to be read by a human too: a shared .starfolio.json is a
// readable list of repositories, notes and tags, not an opaque blob.
const (
	ExportFormat  = "starfolio.export"
	ExportVersion = 1
	// MaxImportRepos bounds one file. A public Star list of a few thousand is
	// realistic; a file past this is a mistake or an attempt to exhaust memory.
	MaxImportRepos = 5000
	// DefaultTagColor matches the colour a tag gets when created through the UI.
	DefaultTagColor = "#38bdf8"
)

// ErrImportFormat means the JSON is not a Starfolio export at all.
var ErrImportFormat = errors.New("不是 Starfolio 导出的文件")
var ErrImportVersion = errors.New("导出文件版本过新，请升级 Starfolio 后再导入")

// Bundle is the whole export file: one shape for writing and reading it.
type Bundle struct {
	Format     string        `json:"format"`
	Version    int           `json:"version"`
	ExportedAt *time.Time    `json:"exported_at"`
	Owner      BundleOwner   `json:"owner"`
	Counts     *BundleCounts `json:"counts,omitempty"`
	Tags       []BundleTag   `json:"tags"`
	Repos      []BundleRepo  `json:"repos"`
}

// BundleOwner identifies who produced the file, so an imported row can say
// where it came from instead of appearing out of nowhere.
type BundleOwner struct {
	Login string `json:"login"`
	Name  string `json:"name"`
}

// BundleCounts is a convenience summary. It is never trusted on import — the
// arrays are the source of truth — but it lets a recipient see the shape of a
// file before loading it.
type BundleCounts struct {
	Repos int `json:"repos"`
	Tags  int `json:"tags"`
}

// BundleTag is the tag definition. Repos reference tags by name rather than by
// id: ids are per-instance and would point at nothing on the receiving side.
type BundleTag struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

// BundleRepo is one repository. GitHub-owned fields are exported so the
// recipient's list looks complete, but only the first import writes them; an
// existing row is never overwritten by a shared file.
type BundleRepo struct {
	FullName    string     `json:"full_name"`
	Name        string     `json:"name"`
	Owner       string     `json:"owner"`
	Description string     `json:"description"`
	HTMLURL     string     `json:"html_url"`
	Homepage    string     `json:"homepage"`
	Language    string     `json:"language"`
	Topics      string     `json:"topics"`
	Stargazers  int        `json:"stargazers"`
	Forks       int        `json:"forks"`
	OpenIssues  int        `json:"open_issues"`
	IsFork      bool       `json:"is_fork"`
	Archived    bool       `json:"archived"`
	PushedAt    *time.Time `json:"pushed_at"`
	StarredAt   *time.Time `json:"starred_at"`
	Note        string     `json:"note"`
	Category    string     `json:"category"`
	Tags        []string   `json:"tags"`
}

// ExportBundle builds the shareable document for one user.
//
// Only rows still in the library are exported: an un-starred row is a record of
// something the user removed, and sharing it would smuggle deletions into the
// recipient's list. Tags are limited to the ones the exported repos actually
// carry, so a private label never travels just because it exists.
func (s *Store) ExportBundle(userID uint, login, name string) (*Bundle, error) {
	var repos []Repository
	if err := s.DB.Preload("Tags").
		Where("user_id = ? AND starred = ?", userID, true).
		Order("full_name").Find(&repos).Error; err != nil {
		return nil, err
	}

	b := &Bundle{
		Format:  ExportFormat,
		Version: ExportVersion,
		Owner:   BundleOwner{Login: login, Name: name},
		Tags:    []BundleTag{},
		Repos:   make([]BundleRepo, 0, len(repos)),
	}
	now := time.Now()
	b.ExportedAt = &now

	// One tag definition per name, with its colour taken from the first repo
	// that carries it (tags are per-user, so the colour is identical anyway).
	colors := map[string]string{}
	for i := range repos {
		r := &repos[i]
		names := make([]string, 0, len(r.Tags))
		for _, t := range r.Tags {
			names = append(names, t.Name)
			if _, ok := colors[t.Name]; !ok {
				colors[t.Name] = t.Color
			}
		}
		sort.Strings(names)
		b.Repos = append(b.Repos, BundleRepo{
			FullName: r.FullName, Name: r.Name, Owner: r.Owner,
			Description: r.Description, HTMLURL: r.HTMLURL, Homepage: r.Homepage,
			Language: r.Language, Topics: r.Topics,
			Stargazers: r.Stargazers, Forks: r.Forks, OpenIssues: r.OpenIssues,
			IsFork: r.IsFork, Archived: r.Archived,
			PushedAt: r.PushedAt, StarredAt: r.StarredAt,
			Note: r.Note, Category: r.Category, Tags: names,
		})
	}

	names := make([]string, 0, len(colors))
	for n := range colors {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		b.Tags = append(b.Tags, BundleTag{Name: n, Color: colors[n]})
	}
	b.Counts = &BundleCounts{Repos: len(b.Repos), Tags: len(b.Tags)}
	return b, nil
}

// ImportPreview is what the user gets to look at before anything is written.
type ImportPreview struct {
	OwnerLogin string     `json:"owner_login"`
	ExportedAt *time.Time `json:"exported_at"`
	Total      int        `json:"total"`
	New        int        `json:"new"`
	// Skipped counts rows already present. SkippedUnstarred is the subset that
	// exists locally but was flagged un-starred, which reads very differently to
	// a user ("it's here but folded away") and so is called out separately.
	Skipped          int      `json:"skipped"`
	SkippedUnstarred int      `json:"skipped_unstarred"`
	TagsToCreate     []string `json:"tags_to_create"`
	TagsReused       []string `json:"tags_reused"`
}

// ImportResult reports what the confirmed import actually did.
type ImportResult struct {
	BatchKey         string `json:"batch_key"`
	New              int    `json:"new"`
	Skipped          int    `json:"skipped"`
	SkippedUnstarred int    `json:"skipped_unstarred"`
	TagsCreated      int    `json:"tags_created"`
	TagsReused       int    `json:"tags_reused"`
}

// Validate checks the document envelope. Anything unrecognised is rejected
// outright: guessing at a file from a future version could write rows the
// current code cannot read back.
func (b *Bundle) Validate() error {
	if b.Format != ExportFormat {
		return ErrImportFormat
	}
	if b.Version <= 0 || b.Version > ExportVersion {
		return ErrImportVersion
	}
	if len(b.Repos) > MaxImportRepos {
		return fmt.Errorf("文件里有 %d 个仓库，超过单次导入上限 %d 个", len(b.Repos), MaxImportRepos)
	}
	return nil
}

// validFullName accepts exactly one slash with both sides non-empty, which is
// the only shape GitHub names ever take.
func validFullName(name string) bool {
	parts := strings.Split(name, "/")
	if len(parts) != 2 {
		return false
	}
	return strings.TrimSpace(parts[0]) != "" && strings.TrimSpace(parts[1]) != ""
}

// normalizeBundle drops unusable rows, dedupes them by full name and trims tag
// names, so preview and import always see the same list.
func normalizeBundle(b *Bundle) *Bundle {
	seen := map[string]bool{}
	repos := make([]BundleRepo, 0, len(b.Repos))
	for _, r := range b.Repos {
		name := strings.TrimSpace(r.FullName)
		if !validFullName(name) || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		r.FullName = name
		if r.Owner == "" || r.Name == "" {
			parts := strings.SplitN(name, "/", 2)
			r.Owner, r.Name = parts[0], parts[1]
		}
		tags := make([]string, 0, len(r.Tags))
		for _, t := range r.Tags {
			if t = strings.TrimSpace(t); t != "" {
				tags = append(tags, t)
			}
		}
		r.Tags = tags
		repos = append(repos, r)
	}
	out := *b
	out.Repos = repos
	return &out
}

// PreviewImport estimates the outcome without touching the database.
func (s *Store) PreviewImport(userID uint, b *Bundle) (*ImportPreview, error) {
	nb, existing, existingTags, err := s.planImport(userID, b)
	if err != nil {
		return nil, err
	}

	p := &ImportPreview{
		OwnerLogin:   nb.Owner.Login,
		ExportedAt:   nb.ExportedAt,
		Total:        len(nb.Repos),
		TagsToCreate: []string{},
		TagsReused:   []string{},
	}
	toCreate := map[string]bool{}
	for _, r := range nb.Repos {
		row, ok := existing[strings.ToLower(r.FullName)]
		if !ok {
			p.New++
		} else {
			p.Skipped++
			if !row.Starred {
				p.SkippedUnstarred++
			}
		}
		for _, name := range r.Tags {
			if existingTags[name] {
				if !hasString(p.TagsReused, name) {
					p.TagsReused = append(p.TagsReused, name)
				}
			} else if !toCreate[name] {
				toCreate[name] = true
				p.TagsToCreate = append(p.TagsToCreate, name)
			}
		}
	}
	sort.Strings(p.TagsToCreate)
	sort.Strings(p.TagsReused)
	return p, nil
}

// planImport normalizes the bundle and reads the current state once, so preview
// and the real import cannot disagree about what counts as "already there".
func (s *Store) planImport(userID uint, b *Bundle) (*Bundle, map[string]Repository, map[string]bool, error) {
	if err := b.Validate(); err != nil {
		return nil, nil, nil, err
	}
	nb := normalizeBundle(b)

	existing := map[string]Repository{}
	if len(nb.Repos) > 0 {
		names := make([]string, 0, len(nb.Repos))
		for _, r := range nb.Repos {
			names = append(names, r.FullName)
		}
		var rows []Repository
		if err := s.DB.Where("user_id = ? AND full_name IN ?", userID, names).Find(&rows).Error; err != nil {
			return nil, nil, nil, err
		}
		for _, r := range rows {
			existing[strings.ToLower(r.FullName)] = r
		}
	}

	var tags []Tag
	if err := s.DB.Where("user_id = ?", userID).Find(&tags).Error; err != nil {
		return nil, nil, nil, err
	}
	existingTags := make(map[string]bool, len(tags))
	for _, t := range tags {
		existingTags[t.Name] = true
	}
	return nb, existing, existingTags, nil
}

// ApplyImport writes a confirmed import in one transaction: new rows, any tags
// they need, and the batch record that makes the whole thing reversible.
//
// A repo already in the library is skipped rather than overwritten. The
// recipient's own note, tags and category are their work, and a shared file has
// no business rewriting them.
func (s *Store) ApplyImport(userID uint, b *Bundle, note string) (*ImportResult, error) {
	nb, existing, existingTags, err := s.planImport(userID, b)
	if err != nil {
		return nil, err
	}

	batchKey, err := RandomHex(16)
	if err != nil {
		return nil, err
	}
	res := &ImportResult{BatchKey: batchKey, SkippedUnstarred: 0}

	err = s.DB.Transaction(func(tx *gorm.DB) error {
		// Colour per tag name comes from the file's own definitions; a name the
		// file's repos use but the tag list forgot still gets a default colour.
		colors := map[string]string{}
		for _, t := range nb.Tags {
			colors[t.Name] = t.Color
		}

		byName := map[string]Tag{}
		for _, name := range collectTagNames(nb) {
			if existingTags[name] {
				var t Tag
				if err := tx.Where("user_id = ? AND name = ?", userID, name).First(&t).Error; err != nil {
					return err
				}
				byName[name] = t
				res.TagsReused++
				continue
			}
			t := Tag{UserID: userID, Name: name, Color: cleanColor(colors[name])}
			if err := tx.Create(&t).Error; err != nil {
				return err
			}
			byName[name] = t
			res.TagsCreated++
		}

		for _, r := range nb.Repos {
			row, ok := existing[strings.ToLower(r.FullName)]
			if ok {
				res.Skipped++
				if !row.Starred {
					res.SkippedUnstarred++
				}
				continue
			}
			repo := Repository{
				UserID:   userID,
				GithubID: syntheticID(r.FullName),
				FullName: r.FullName, Name: r.Name, Owner: r.Owner,
				Description: r.Description, HTMLURL: r.HTMLURL, Homepage: r.Homepage,
				Language: r.Language, Topics: r.Topics,
				Stargazers: r.Stargazers, Forks: r.Forks, OpenIssues: r.OpenIssues,
				IsFork: r.IsFork, Archived: r.Archived,
				PushedAt: r.PushedAt, StarredAt: r.StarredAt,
				Note:        r.Note,
				Category:    r.Category,
				Starred:     true,
				Source:      SourceImport,
				ImportBatch: batchKey,
			}
			// The row and its tag links are written in two explicit steps.
			// Create() with a pre-filled Tags slice goes through GORM's
			// association upsert, which can skip the join rows for tags that
			// already exist; appending after the insert (when the row has an
			// ID) writes the links unconditionally.
			if err := tx.Create(&repo).Error; err != nil {
				return err
			}
			if len(r.Tags) > 0 {
				linked := make([]Tag, 0, len(r.Tags))
				for _, name := range r.Tags {
					linked = append(linked, byName[name])
				}
				if err := tx.Model(&repo).Association("Tags").Append(linked); err != nil {
					return err
				}
			}
			res.New++
		}

		batch := ImportBatch{
			UserID: userID, BatchKey: batchKey,
			SourceLogin: nb.Owner.Login, ExportedAt: nb.ExportedAt, Note: note,
			NewCount: res.New, SkippedCount: res.Skipped, TagCount: res.TagsCreated,
		}
		return tx.Create(&batch).Error
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// syntheticID derives a stable negative id from the repository name.
//
// The (user_id, github_id) unique index still applies to imported rows, and
// they have no GitHub id of their own. A negative hash keeps them clear of real
// GitHub ids (always positive) while staying stable, so importing the same file
// twice matches the same row instead of creating a twin.
func syntheticID(fullName string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(strings.ToLower(fullName)))
	return -int64(h.Sum64() & 0x7fffffffffffffff)
}

func collectTagNames(b *Bundle) []string {
	set := map[string]bool{}
	for _, r := range b.Repos {
		for _, name := range r.Tags {
			set[name] = true
		}
	}
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// cleanColor keeps a tag colour to something the UI can render. A file is
// untrusted input; a malformed value must not reach the database and break
// every card that draws the tag.
func cleanColor(c string) string {
	c = strings.TrimSpace(c)
	if len(c) != 7 || c[0] != '#' {
		return DefaultTagColor
	}
	for _, ch := range c[1:] {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return DefaultTagColor
		}
	}
	return c
}

func hasString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// ListImportBatches returns a user's imports, newest first.
func (s *Store) ListImportBatches(userID uint) ([]ImportBatch, error) {
	var out []ImportBatch
	err := s.DB.Where("user_id = ?", userID).Order("id DESC").Find(&out).Error
	return out, err
}

// DeleteImportBatch removes every row that came from one import, together with
// its tag links, and then the batch record itself. Only imported rows are
// touched: a repo the user later starred for real has already been claimed by a
// sync and is no longer part of the batch.
func (s *Store) DeleteImportBatch(userID uint, batchKey string) (int64, error) {
	var removed int64
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var batch ImportBatch
		if err := tx.Where("user_id = ? AND batch_key = ?", userID, batchKey).First(&batch).Error; err != nil {
			return err
		}
		if err := tx.Exec(`
			DELETE FROM repository_tags
			WHERE repository_id IN (
				SELECT id FROM repositories
				WHERE user_id = ? AND source = ? AND import_batch = ?
			)`, userID, SourceImport, batchKey).Error; err != nil {
			return err
		}
		res := tx.Where("user_id = ? AND source = ? AND import_batch = ?", userID, SourceImport, batchKey).
			Delete(&Repository{})
		if res.Error != nil {
			return res.Error
		}
		removed = res.RowsAffected
		return tx.Where("user_id = ? AND batch_key = ?", userID, batchKey).Delete(&ImportBatch{}).Error
	})
	return removed, err
}

// CountImportBatches backs the sidebar entry: one query, not a per-batch loop.
func (s *Store) CountImportBatches(userID uint) (int64, error) {
	var n int64
	err := s.DB.Model(&ImportBatch{}).Where("user_id = ?", userID).Count(&n).Error
	return n, err
}

// CountBatchRepos reports how many rows of one batch are still imported. It
// shrinks when the user stars a repo for real, because a sync claims the row and
// clears its import_batch.
func (s *Store) CountBatchRepos(userID uint, batchKey string) (int64, error) {
	var n int64
	err := s.DB.Model(&Repository{}).
		Where("user_id = ? AND source = ? AND import_batch = ?", userID, SourceImport, batchKey).
		Count(&n).Error
	return n, err
}
