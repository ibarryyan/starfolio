package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// newTestStore builds an isolated in-memory database with the real schema.
func newTestStore(t *testing.T) *Store {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "test.db") + "?_pragma=busy_timeout(5000)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := db.AutoMigrate(&User{}, &Repository{}, &Tag{}, &Session{}, &SyncSetting{}, &RepoSummary{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return &Store{DB: db}
}

// helper builds the UTC instant for a wall-clock time in ReportZone, which is
// what the sync actually stores.
func cst(t *testing.T, y int, m time.Month, d, hh, mm int) *time.Time {
	t.Helper()
	v := time.Date(y, m, d, hh, mm, 0, 0, ReportZone).UTC()
	return &v
}

func seedYear(t *testing.T, s *Store, userID uint, repos []Repository) {
	t.Helper()
	for i := range repos {
		// Index into the slice: taking the range value would write the new ID to
		// a copy, and the follow-up Update would then target id 0.
		r := &repos[i]
		r.UserID = userID
		// Capture the intended state before Create: GORM's `default:true` tag
		// writes the column default back into the struct, so r.Starred reads
		// true afterwards even though the caller asked for an unstarred row.
		wantStarred := r.Starred
		if err := s.DB.Create(r).Error; err != nil {
			t.Fatalf("seed %s: %v", r.FullName, err)
		}
		if wantStarred {
			continue
		}
		// A raw statement, because GORM replaces the false zero value with the
		// schema default on both Create and Update.
		if err := s.DB.Exec("UPDATE repositories SET starred = 0 WHERE id = ?", r.ID).Error; err != nil {
			t.Fatalf("set unstarred %s: %v", r.FullName, err)
		}
		var check int
		if err := s.DB.Raw("SELECT starred FROM repositories WHERE id = ?", r.ID).
			Scan(&check).Error; err != nil {
			t.Fatalf("verify %s: %v", r.FullName, err)
		}
		if check != 0 {
			t.Fatalf("seed %s: starred stayed %d after update", r.FullName, check)
		}
	}
}

func TestYearReportCounts(t *testing.T) {
	s := newTestStore(t)
	seedYear(t, s, 1, []Repository{
		{GithubID: 1, FullName: "a/one", Language: "Go", Stargazers: 100, Category: "backend", StarredAt: cst(t, 2026, 1, 5, 9, 0)},
		{GithubID: 2, FullName: "b/two", Language: "Go", Stargazers: 900, Category: "backend", StarredAt: cst(t, 2026, 1, 6, 9, 0)},
		{GithubID: 3, FullName: "c/three", Language: "TypeScript", Stargazers: 50, Category: "", StarredAt: cst(t, 2026, 3, 8, 9, 0)},
	})

	got, err := s.YearReport(1, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 3 || got.ActiveDays != 3 || got.LongestStreak != 2 {
		t.Fatalf("total/active/streak = %d/%d/%d, want 3/3/2", got.Total, got.ActiveDays, got.LongestStreak)
	}
	if got.Months[0] != 2 || got.Months[2] != 1 {
		t.Fatalf("months = %v, want Jan=2 Mar=1", got.Months)
	}
	if got.SumStars != 1050 {
		t.Fatalf("sum stars = %d, want 1050", got.SumStars)
	}
	if got.BusiestCount != 1 {
		t.Fatalf("busiest count = %d, want 1 (three distinct days)", got.BusiestCount)
	}
	if got.TopRepo == nil || got.TopRepo.FullName != "b/two" {
		t.Fatalf("top repo = %+v, want b/two", got.TopRepo)
	}
	if got.FirstRepo == nil || got.FirstRepo.FullName != "a/one" {
		t.Fatalf("first repo = %+v, want a/one", got.FirstRepo)
	}
	if len(got.Languages) != 2 || got.Languages[0].Label != "Go" || got.Languages[0].Count != 2 {
		t.Fatalf("languages = %+v", got.Languages)
	}
	if got.Uncategorized != 1 {
		t.Fatalf("uncategorized = %d, want 1", got.Uncategorized)
	}
}

// The year is the user's calendar, not UTC: a star made at 00:30 on Jan 1 in
// Beijing is still 16:30 Dec 31 in UTC and must stay in the old year.
func TestYearReportUsesLocalCalendar(t *testing.T) {
	s := newTestStore(t)
	seedYear(t, s, 1, []Repository{
		{GithubID: 1, FullName: "x/late-nye", StarredAt: cst(t, 2026, 1, 1, 0, 30)},
		{GithubID: 2, FullName: "x/early-nye", StarredAt: cst(t, 2028, 12, 31, 23, 30)},
	})
	got, err := s.YearReport(1, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 1 || got.FirstRepo.FullName != "x/late-nye" {
		t.Fatalf("2026 total = %d first = %+v, want 1 x/late-nye", got.Total, got.FirstRepo)
	}
	got28, err := s.YearReport(1, 2028)
	if err != nil {
		t.Fatal(err)
	}
	if got28.Total != 1 {
		t.Fatalf("2028 total = %d, want 1", got28.Total)
	}
}

// A year with no stars must render an empty but valid card, not nil slices
// (the canvas loops over them unconditionally).
func TestYearReportEmptyYear(t *testing.T) {
	s := newTestStore(t)
	got, err := s.YearReport(1, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 0 || got.TopRepo != nil || got.FirstRepo != nil {
		t.Fatalf("empty year = %+v", got)
	}
	if got.Months == nil || len(got.Months) != 12 {
		t.Fatalf("months = %v, want 12 buckets", got.Months)
	}
	if got.BusiestDay != "" || got.BusiestCount != 0 {
		t.Fatalf("busiest = %q/%d, want empty", got.BusiestDay, got.BusiestCount)
	}
}

// Unstarred repos still count as "starred that year" — the report is about the
// year's activity, and Kept tells the card how many survived.
func TestYearReportCountsThenUnstarred(t *testing.T) {
	s := newTestStore(t)
	seedYear(t, s, 1, []Repository{
		{GithubID: 1, FullName: "a/keep", StarredAt: cst(t, 2026, 5, 1, 9, 0), Starred: true},
		{GithubID: 2, FullName: "b/gone", StarredAt: cst(t, 2026, 5, 1, 9, 0), Starred: false},
	})
	got, err := s.YearReport(1, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 2 || got.Kept != 1 {
		t.Fatalf("total/kept = %d/%d, want 2/1", got.Total, got.Kept)
	}
}

func TestYearReportKeepsCategoryDenominator(t *testing.T) {
	s := newTestStore(t)
	// Seven categories: five survive the top-5 cut, two are dropped. The card
	// sizes its interest bar from categories + uncategorized, so a truncated
	// tail has to fall into the remainder bucket. If it silently vanished,
	// every share would inflate and the stacked bar would stop short of the
	// right edge.
	seedYear(t, s, 1, []Repository{
		{GithubID: 1, FullName: "a/1", Category: "ai", StarredAt: cst(t, 2026, 2, 1, 9, 0)},
		{GithubID: 2, FullName: "a/2", Category: "ai", StarredAt: cst(t, 2026, 2, 2, 9, 0)},
		{GithubID: 3, FullName: "a/3", Category: "ai", StarredAt: cst(t, 2026, 2, 3, 9, 0)},
		{GithubID: 4, FullName: "a/4", Category: "backend", StarredAt: cst(t, 2026, 2, 4, 9, 0)},
		{GithubID: 5, FullName: "a/5", Category: "backend", StarredAt: cst(t, 2026, 2, 5, 9, 0)},
		{GithubID: 6, FullName: "a/6", Category: "data", StarredAt: cst(t, 2026, 2, 6, 9, 0)},
		{GithubID: 7, FullName: "a/7", Category: "frontend", StarredAt: cst(t, 2026, 2, 7, 9, 0)},
		{GithubID: 8, FullName: "a/8", Category: "systems", StarredAt: cst(t, 2026, 2, 8, 9, 0)},
		// Two low-ranked categories that the top-5 cut drops.
		{GithubID: 9, FullName: "a/9", Category: "tools", StarredAt: cst(t, 2026, 2, 9, 9, 0)},
		{GithubID: 10, FullName: "a/10", Category: "security", StarredAt: cst(t, 2026, 2, 10, 9, 0)},
	})

	got, err := s.YearReport(1, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Categories) != 5 {
		t.Fatalf("categories = %d, want 5", len(got.Categories))
	}
	// Every starred repo is either in the top-5 or in the remainder: the two
	// dropped categories must show up as uncategorized, not disappear.
	sum := got.Uncategorized
	for _, c := range got.Categories {
		sum += c.Count
	}
	if sum != got.Total {
		t.Fatalf("categories+uncategorized = %d, want total %d", sum, got.Total)
	}
	if got.Uncategorized != 2 {
		t.Fatalf("uncategorized = %d, want 2 (tools + security)", got.Uncategorized)
	}
}

func TestLongestStreak(t *testing.T) {
	cases := []struct {
		days []string
		want int
	}{
		{[]string{"2026-01-01"}, 1},
		{[]string{"2026-01-01", "2026-01-02", "2026-01-05"}, 2},
		{[]string{"2026-01-30", "2026-01-31", "2026-02-01"}, 3},
		{[]string{"2026-01-01", "2026-01-02", "2026-01-03", "2026-01-04"}, 4},
		{nil, 0},
	}
	for _, c := range cases {
		m := map[string]int{}
		for _, d := range c.days {
			m[d] = 1
		}
		if got := longestStreak(m); got != c.want {
			t.Fatalf("longestStreak(%v) = %d, want %d", c.days, got, c.want)
		}
	}
}

func TestTopCountsStableTies(t *testing.T) {
	got := topCounts(map[string]int{"b": 2, "a": 2, "c": 1}, 2)
	if len(got) != 2 || got[0].Label != "a" || got[1].Label != "b" {
		t.Fatalf("ties must break alphabetically: %+v", got)
	}
}
