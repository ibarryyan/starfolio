package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// newTransferStore is the import/export test rig. It migrates the full schema,
// ImportBatch included, so the batch table is exercised exactly as in production.
func newTransferStore(t *testing.T) *Store {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "transfer.db") + "?_pragma=busy_timeout(5000)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := db.AutoMigrate(&User{}, &Repository{}, &Tag{}, &Session{}, &SyncSetting{}, &RepoSummary{}, &ImportBatch{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return &Store{DB: db}
}

// seedExportable fills one account with a small library: two live stars (one
// tagged, one with a note), plus an un-starred row that must never travel.
func seedExportable(t *testing.T, s *Store, userID uint, tag *Tag) {
	t.Helper()
	repos := []Repository{
		{GithubID: 101, FullName: "golang/go", Name: "go", Owner: "golang",
			Description: "The Go programming language", Language: "Go",
			Stargazers: 128000, Note: "标准库写法参考", Category: "backend", Starred: true},
		{GithubID: 102, FullName: "vuejs/core", Name: "core", Owner: "vuejs",
			Description: "Vue.js core", Language: "TypeScript",
			Stargazers: 48000, Category: "frontend", Starred: true},
	}
	for i := range repos {
		r := &repos[i]
		r.UserID = userID
		r.Source = SourceGitHub
		if err := s.DB.Create(r).Error; err != nil {
			t.Fatalf("seed %s: %v", r.FullName, err)
		}
	}

	// GORM writes the `default:true` tag back on Create, so an un-starred row
	// needs a raw statement to pin starred = 0.
	gone := Repository{UserID: userID, GithubID: 103, FullName: "old/gone",
		Name: "gone", Owner: "old", Source: SourceGitHub}
	if err := s.DB.Create(&gone).Error; err != nil {
		t.Fatalf("seed old/gone: %v", err)
	}
	if err := s.DB.Exec("UPDATE repositories SET starred = 0 WHERE id = ?", gone.ID).Error; err != nil {
		t.Fatal(err)
	}

	if tag != nil {
		tag.UserID = userID
		if err := s.DB.Create(tag).Error; err != nil {
			t.Fatal(err)
		}
		if err := s.DB.Model(&repos[0]).Association("Tags").Append(tag); err != nil {
			t.Fatal(err)
		}
	}
}

// sharedBundle seeds a sender account and returns the file it would export.
func sharedBundle(t *testing.T, s *Store) *Bundle {
	t.Helper()
	seedExportable(t, s, 1, &Tag{Name: "必读源码", Color: "#4ade80"})
	return exportOf(t, s, 1, "sender")
}

func exportOf(t *testing.T, s *Store, userID uint, login string) *Bundle {
	t.Helper()
	b, err := s.ExportBundle(userID, login, "")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// repoWithTags reloads one row including its many-to-many tags.
func repoWithTags(t *testing.T, s *Store, userID uint, fullName string) *Repository {
	t.Helper()
	var r Repository
	if err := s.DB.Preload("Tags").
		Where("user_id = ? AND full_name = ?", userID, fullName).First(&r).Error; err != nil {
		t.Fatalf("load %s: %v", fullName, err)
	}
	return &r
}

func TestExportBundleShape(t *testing.T) {
	s := newTransferStore(t)
	seedExportable(t, s, 1, &Tag{Name: "必读源码", Color: "#4ade80"})

	b, err := s.ExportBundle(1, "octocat", "The Octocat")
	if err != nil {
		t.Fatal(err)
	}
	if b.Format != ExportFormat || b.Version != ExportVersion {
		t.Fatalf("envelope = %q v%d", b.Format, b.Version)
	}
	if b.Owner.Login != "octocat" || b.Owner.Name != "The Octocat" {
		t.Fatalf("owner = %+v", b.Owner)
	}
	if b.ExportedAt == nil {
		t.Fatalf("exported_at missing")
	}
	if len(b.Repos) != 2 {
		t.Fatalf("repos = %d, want 2 (un-starred row excluded)", len(b.Repos))
	}
	if b.Counts == nil || b.Counts.Repos != 2 || b.Counts.Tags != 1 {
		t.Fatalf("counts = %+v", b.Counts)
	}
	if len(b.Tags) != 1 || b.Tags[0].Name != "必读源码" || b.Tags[0].Color != "#4ade80" {
		t.Fatalf("tags = %+v", b.Tags)
	}
	// Tag references travel by name, never by id: ids are per-instance.
	goRepo := findBundleRepo(t, b, "golang/go")
	if len(goRepo.Tags) != 1 || goRepo.Tags[0] != "必读源码" {
		t.Fatalf("go tags = %+v", goRepo.Tags)
	}
	if goRepo.Note != "标准库写法参考" || goRepo.Category != "backend" {
		t.Fatalf("user fields lost: %+v", goRepo)
	}
	if goRepo.Stargazers != 128000 || goRepo.Language != "Go" {
		t.Fatalf("github fields lost: %+v", goRepo)
	}

	// The document must survive a JSON round trip: that is what actually
	// travels between two instances.
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	var back Bundle
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Repos) != 2 || len(back.Tags) != 1 || back.Tags[0].Name != "必读源码" {
		t.Fatalf("round trip = %+v", back)
	}
	if err := back.Validate(); err != nil {
		t.Fatalf("round-tripped bundle must be valid: %v", err)
	}
}

func findBundleRepo(t *testing.T, b *Bundle, fullName string) BundleRepo {
	t.Helper()
	for _, r := range b.Repos {
		if r.FullName == fullName {
			return r
		}
	}
	t.Fatalf("%s not in bundle", fullName)
	return BundleRepo{}
}

func TestImportSkipsExistingRows(t *testing.T) {
	s := newTransferStore(t)
	b := sharedBundle(t, s)

	// The recipient already starred golang/go and filed it under their own tag.
	if _, err := s.SyncRepos(2, []Repository{
		{GithubID: 101, FullName: "golang/go", Name: "go", Owner: "golang", Stargazers: 1},
	}); err != nil {
		t.Fatal(err)
	}
	mine := Tag{UserID: 2, Name: "自己整理", Color: "#38bdf8"}
	if err := s.DB.Create(&mine).Error; err != nil {
		t.Fatal(err)
	}
	own, err := s.GetRepoByFullName(2, "golang/go")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Model(&own).Association("Tags").Append(&mine); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Model(&Repository{}).Where("id = ?", own.ID).
		Update("note", "我自己的笔记").Error; err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewImport(2, b)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Total != 2 || preview.New != 1 || preview.Skipped != 1 {
		t.Fatalf("preview = %+v, want total 2 new 1 skipped 1", preview)
	}
	if preview.OwnerLogin != "sender" || preview.ExportedAt == nil {
		t.Fatalf("preview owner = %+v", preview)
	}
	if len(preview.TagsToCreate) != 1 || preview.TagsToCreate[0] != "必读源码" {
		t.Fatalf("tags_to_create = %v", preview.TagsToCreate)
	}
	if len(preview.TagsReused) != 0 {
		t.Fatalf("tags_reused = %v, want none", preview.TagsReused)
	}

	res, err := s.ApplyImport(2, b, "来自 sender")
	if err != nil {
		t.Fatal(err)
	}
	if res.New != 1 || res.Skipped != 1 || res.TagsCreated != 1 || res.TagsReused != 0 {
		t.Fatalf("result = %+v", res)
	}

	// The recipient's own row keeps their note and their tag: an import never
	// rewrites work someone did themselves.
	kept := repoWithTags(t, s, 2, "golang/go")
	if kept.Source != SourceGitHub || !kept.Starred {
		t.Fatalf("existing row = %+v", kept)
	}
	if kept.Note != "我自己的笔记" {
		t.Fatalf("note overwritten by import: %q", kept.Note)
	}
	if len(kept.Tags) != 1 || kept.Tags[0].Name != "自己整理" {
		t.Fatalf("recipient tag replaced: %+v", kept.Tags)
	}

	// The new row is flagged as imported. It carries no tag of its own (the
	// sender only tagged golang/go, which was skipped above), but the shared
	// tag definition still has to be created for the next import to reuse.
	vue := repoWithTags(t, s, 2, "vuejs/core")
	if vue.Source != SourceImport || vue.ImportBatch != res.BatchKey || !vue.Starred {
		t.Fatalf("imported row = %+v", vue)
	}
	if len(vue.Tags) != 0 {
		t.Fatalf("vue tags = %+v, want none in the source", vue.Tags)
	}
	var tag Tag
	if err := s.DB.Where("user_id = ? AND name = ?", 2, "必读源码").First(&tag).Error; err != nil {
		t.Fatalf("shared tag definition missing: %v", err)
	}
	if tag.Color != "#4ade80" {
		t.Fatalf("tag colour = %q", tag.Color)
	}
}

// The whole point of the source column: a GitHub pull must not label an
// imported repo as un-starred, or the purge button would offer to delete it.
func TestSyncDoesNotFlagImportedRows(t *testing.T) {
	s := newTransferStore(t)
	b := sharedBundle(t, s)
	if _, err := s.ApplyImport(2, b, ""); err != nil {
		t.Fatal(err)
	}

	// The recipient syncs two real stars, neither of them an imported one.
	_, err := s.SyncRepos(2, []Repository{
		{GithubID: 9001, FullName: "real/one", Name: "one", Owner: "real"},
		{GithubID: 9002, FullName: "real/two", Name: "two", Owner: "real"},
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"golang/go", "vuejs/core"} {
		got, err := s.GetRepoByFullName(2, name)
		if err != nil {
			t.Fatalf("%s vanished: %v", name, err)
		}
		if !got.Starred {
			t.Fatalf("%s was flagged un-starred by a sync", name)
		}
		if got.Source != SourceImport {
			t.Fatalf("%s source = %q", name, got.Source)
		}
	}

	// And the purge count stays zero, so the destructive button stays hidden.
	if n, err := s.CountUnstarred(2); err != nil || n != 0 {
		t.Fatalf("unstarred = %d err=%v, want 0", n, err)
	}
	removed, err := s.PurgeUnstarred(2)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 0 {
		t.Fatalf("purge removed %d imported rows", removed)
	}
}

// Once the user really stars an imported repo, the next sync claims that row
// instead of creating a twin: tags and note survive, no duplicate appears.
func TestSyncClaimsImportedRow(t *testing.T) {
	s := newTransferStore(t)
	b := sharedBundle(t, s)
	if _, err := s.ApplyImport(2, b, ""); err != nil {
		t.Fatal(err)
	}
	imported := repoWithTags(t, s, 2, "golang/go")
	if imported.Source != SourceImport {
		t.Fatalf("precondition: %+v", imported)
	}

	res, err := s.SyncRepos(2, []Repository{
		{GithubID: 4242, FullName: "golang/go", Name: "go", Owner: "golang", Stargazers: 130000},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != 0 || res.Updated != 1 {
		t.Fatalf("sync result = %+v, want claimed (created 0 updated 1)", res)
	}

	var count int64
	s.DB.Model(&Repository{}).Where("user_id = ? AND full_name = ?", 2, "golang/go").Count(&count)
	if count != 1 {
		t.Fatalf("duplicate rows after claim: %d", count)
	}

	got := repoWithTags(t, s, 2, "golang/go")
	if got.ID != imported.ID {
		t.Fatalf("claim must reuse the imported row: %d vs %d", got.ID, imported.ID)
	}
	if got.Source != SourceGitHub || got.ImportBatch != "" {
		t.Fatalf("claimed row = %+v", got)
	}
	if got.GithubID != 4242 || got.Stargazers != 130000 {
		t.Fatalf("github fields not refreshed: %+v", got)
	}
	if len(got.Tags) != 1 || got.Tags[0].Name != "必读源码" {
		t.Fatalf("claim lost the imported tags: %+v", got.Tags)
	}
}

// A repo that is un-starred and then starred again must come back to life. The
// sync upsert only writes repoColumns, so "starred" has to stay in that list —
// otherwise the row stays flagged false and the purge button deletes a repo the
// user still has on GitHub. Invisible until you undo a star by accident.
func TestSyncRestoresRestarredRow(t *testing.T) {
	s := newTransferStore(t)
	star := func(names ...string) {
		t.Helper()
		repos := make([]Repository, 0, len(names))
		for i, name := range names {
			owner, short, _ := strings.Cut(name, "/")
			repos = append(repos, Repository{
				GithubID: int64(7001 + i), FullName: name, Name: short, Owner: owner,
			})
		}
		if _, err := s.SyncRepos(2, repos); err != nil {
			t.Fatal(err)
		}
	}

	star("acme/one", "acme/two")
	// The next pull no longer sees acme/two, so it gets flagged un-starred.
	star("acme/one")
	if n, err := s.CountUnstarred(2); err != nil || n != 1 {
		t.Fatalf("unstarred = %d err=%v, want 1", n, err)
	}

	// The user stars it again; the same row must become starred once more.
	star("acme/one", "acme/two")
	if n, err := s.CountUnstarred(2); err != nil || n != 0 {
		t.Fatalf("after re-star: unstarred = %d err=%v, want 0", n, err)
	}
	if removed, err := s.PurgeUnstarred(2); err != nil || removed != 0 {
		t.Fatalf("purge removed %d rows that are still starred (err=%v)", removed, err)
	}
}

func TestImportValidation(t *testing.T) {
	s := newTransferStore(t)
	cases := []struct {
		name string
		b    Bundle
	}{
		{"wrong format", Bundle{Format: "something.else", Version: 1}},
		{"future version", Bundle{Format: ExportFormat, Version: ExportVersion + 1}},
		{"no version", Bundle{Format: ExportFormat}},
		{"empty", Bundle{}},
	}
	for _, c := range cases {
		if _, err := s.PreviewImport(1, &c.b); err == nil {
			t.Fatalf("%s: expected an error", c.name)
		}
		if _, err := s.ApplyImport(1, &c.b, ""); err == nil {
			t.Fatalf("%s: apply must reject too", c.name)
		}
	}
}

// A malformed file must not be able to write nonsense: bad names are dropped,
// duplicates collapse, and an invalid colour falls back instead of reaching
// every card that renders a tag dot.
func TestImportNormalizesUntrustedInput(t *testing.T) {
	s := newTransferStore(t)
	b := &Bundle{
		Format: ExportFormat, Version: ExportVersion,
		Tags: []BundleTag{{Name: "前端", Color: "javascript:alert(1)"}},
		Repos: []BundleRepo{
			{FullName: "good/repo", Tags: []string{"前端", "  "}},
			{FullName: "good/repo", Tags: []string{"前端"}}, // duplicate
			{FullName: "no-slash"},
			{FullName: "/missing-owner"},
			{FullName: "a/b/c"},
		},
	}
	preview, err := s.PreviewImport(1, b)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Total != 1 || preview.New != 1 {
		t.Fatalf("preview = %+v, want the one valid repo", preview)
	}
	if len(preview.TagsToCreate) != 1 || preview.TagsToCreate[0] != "前端" {
		t.Fatalf("tags_to_create = %v", preview.TagsToCreate)
	}

	if _, err := s.ApplyImport(1, b, ""); err != nil {
		t.Fatal(err)
	}
	got := repoWithTags(t, s, 1, "good/repo")
	if len(got.Tags) != 1 {
		t.Fatalf("tags = %+v, want one (blank name dropped)", got.Tags)
	}
	if got.Tags[0].Color != DefaultTagColor {
		t.Fatalf("colour not sanitised: %q", got.Tags[0].Color)
	}
}

// Re-importing the same file must be idempotent: the second run finds every
// row already present and writes nothing.
func TestImportIsIdempotent(t *testing.T) {
	s := newTransferStore(t)
	b := sharedBundle(t, s)

	if _, err := s.ApplyImport(2, b, ""); err != nil {
		t.Fatal(err)
	}
	second, err := s.ApplyImport(2, b, "")
	if err != nil {
		t.Fatal(err)
	}
	if second.New != 0 || second.Skipped != 2 || second.TagsCreated != 0 {
		t.Fatalf("second import = %+v, want nothing new", second)
	}
	var count int64
	s.DB.Model(&Repository{}).Where("user_id = ?", 2).Count(&count)
	if count != 2 {
		t.Fatalf("repeated import duplicated rows: %d", count)
	}

	// A no-op import still gets a batch record, so the history is honest about
	// what the user did — but it has nothing to undo.
	removed, err := s.DeleteImportBatch(2, second.BatchKey)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 0 {
		t.Fatalf("no-op batch removed %d rows", removed)
	}
	s.DB.Model(&Repository{}).Where("user_id = ?", 2).Count(&count)
	if count != 2 {
		t.Fatalf("undoing a no-op batch deleted rows: %d", count)
	}
}

func TestUndoImportBatch(t *testing.T) {
	s := newTransferStore(t)
	b := sharedBundle(t, s)
	res, err := s.ApplyImport(2, b, "")
	if err != nil {
		t.Fatal(err)
	}

	// The user stars one of the two imported repos for real; a sync claims it.
	if _, err := s.SyncRepos(2, []Repository{
		{GithubID: 777, FullName: "golang/go", Name: "go", Owner: "golang"},
	}); err != nil {
		t.Fatal(err)
	}

	removed, err := s.DeleteImportBatch(2, res.BatchKey)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want only the still-imported row", removed)
	}

	if _, err := s.GetRepoByFullName(2, "vuejs/core"); err == nil {
		t.Fatalf("imported row survived the undo")
	}
	// The claimed one is now a real star and must survive.
	kept, err := s.GetRepoByFullName(2, "golang/go")
	if err != nil {
		t.Fatalf("claimed row was deleted by the undo: %v", err)
	}
	if kept.Source != SourceGitHub {
		t.Fatalf("claimed row = %+v", kept)
	}

	// The batch record itself is gone, and undoing twice is an error (the
	// handler turns that into a 404).
	if _, err := s.DeleteImportBatch(2, res.BatchKey); err == nil {
		t.Fatalf("second undo should fail")
	}
	batches, err := s.ListImportBatches(2)
	if err != nil {
		t.Fatal(err)
	}
	if len(batches) != 0 {
		t.Fatalf("batch record left behind: %+v", batches)
	}
}

func TestImportBatchBookkeeping(t *testing.T) {
	s := newTransferStore(t)
	b := sharedBundle(t, s)
	res, err := s.ApplyImport(2, b, "来自 octocat 的星单")
	if err != nil {
		t.Fatal(err)
	}
	batches, err := s.ListImportBatches(2)
	if err != nil {
		t.Fatal(err)
	}
	if len(batches) != 1 {
		t.Fatalf("batches = %d, want 1", len(batches))
	}
	one := batches[0]
	if one.BatchKey != res.BatchKey || one.SourceLogin != "sender" {
		t.Fatalf("batch = %+v", one)
	}
	if one.Note != "来自 octocat 的星单" {
		t.Fatalf("note = %q", one.Note)
	}
	if one.NewCount != 2 || one.TagCount != 1 {
		t.Fatalf("batch counts = %+v", one)
	}
	if one.ExportedAt == nil {
		t.Fatalf("exported_at missing")
	}
	if remaining, _ := s.CountBatchRepos(2, one.BatchKey); remaining != 2 {
		t.Fatalf("remaining = %d, want 2", remaining)
	}
	if n, _ := s.CountImportBatches(2); n != 1 {
		t.Fatalf("batch count = %d", n)
	}
	// Another user's batch list stays empty.
	if n, _ := s.CountImportBatches(3); n != 0 {
		t.Fatalf("leaked batches across users: %d", n)
	}
	// And the imported source count drives the sidebar's 导入 entry.
	if n, _ := s.CountReposBySource(2, SourceImport); n != 2 {
		t.Fatalf("imported count = %d, want 2", n)
	}
}

// Imported rows are a distinct source in the list filter, which is what the
// sidebar's "导入" entry reads.
func TestListReposBySource(t *testing.T) {
	s := newTransferStore(t)
	b := sharedBundle(t, s)
	if _, err := s.ApplyImport(2, b, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncRepos(2, []Repository{
		{GithubID: 1, FullName: "real/one", Name: "one", Owner: "real"},
	}); err != nil {
		t.Fatal(err)
	}

	imported, total, err := s.ListRepos(2, RepoFilter{Source: SourceImport, Sort: "name", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(imported) != 2 {
		t.Fatalf("imported = %d/%d, want 2", len(imported), total)
	}
	owned, _, err := s.ListRepos(2, RepoFilter{Source: SourceGitHub, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(owned) != 1 || owned[0].FullName != "real/one" {
		t.Fatalf("github rows = %+v", owned)
	}
	all, total, err := s.ListRepos(2, RepoFilter{Sort: "name", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || len(all) != 3 {
		t.Fatalf("all = %d/%d, want 3", len(all), total)
	}
	// A batch filter narrows to one import.
	batches, _ := s.ListImportBatches(2)
	if len(batches) != 1 {
		t.Fatalf("batches = %d", len(batches))
	}
	inBatch, total, err := s.ListRepos(2, RepoFilter{Batch: batches[0].BatchKey, Sort: "name", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(inBatch) != 2 {
		t.Fatalf("batch filter = %d/%d, want 2", len(inBatch), total)
	}
}

func TestSyntheticIDIsStableAndNegative(t *testing.T) {
	a := syntheticID("golang/go")
	b := syntheticID("golang/go")
	c := syntheticID("vuejs/core")
	if a != b {
		t.Fatalf("synthetic id not stable: %d vs %d", a, b)
	}
	if a == c {
		t.Fatalf("collision between two names")
	}
	if a >= 0 || c >= 0 {
		t.Fatalf("synthetic ids must be negative: %d %d", a, c)
	}
	if syntheticID("Golang/Go") != syntheticID("golang/go") {
		t.Fatalf("case-sensitive synthetic id")
	}
}

// Note stripping is the caller's job, so the store keeps the note; the API is
// what decides whether to share it.
func TestExportKeepsNotesByDefault(t *testing.T) {
	s := newTransferStore(t)
	seedExportable(t, s, 1, nil)
	b := exportOf(t, s, 1, "sender")
	if findBundleRepo(t, b, "golang/go").Note != "标准库写法参考" {
		t.Fatalf("export dropped the note")
	}
}

// starred_at must survive the trip: the yearly report counts by it, so an
// import that stamped "now" would fabricate a year of activity.
func TestImportKeepsStarredAt(t *testing.T) {
	s := newTransferStore(t)
	at := cst(t, 2024, 3, 15, 10, 0)
	b := &Bundle{
		Format: ExportFormat, Version: ExportVersion,
		Repos: []BundleRepo{{FullName: "stamped/repo", StarredAt: at}},
	}
	if _, err := s.ApplyImport(1, b, ""); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetRepoByFullName(1, "stamped/repo")
	if err != nil {
		t.Fatal(err)
	}
	if got.StarredAt == nil || !got.StarredAt.Equal(*at) {
		t.Fatalf("starred_at = %v, want %v", got.StarredAt, at)
	}
	// And the report for that year sees it, while the import year stays empty.
	stats, err := s.YearReport(1, 2024)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Total != 1 {
		t.Fatalf("2024 total = %d, want 1", stats.Total)
	}
	now, err := s.YearReport(1, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if now.Total != 0 {
		t.Fatalf("current year total = %d, want 0", now.Total)
	}
}
