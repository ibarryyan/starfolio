package store

import (
	"sort"
	"time"
)

// ReportZone is the calendar the yearly report is counted in. Stars are stored
// as UTC instants, but a report that says "2026" should follow the user's
// calendar: a repo starred at 00:30 on Jan 1 in Beijing happened on Dec 31 in
// UTC and must not be filed under the new year. China has a single offset and
// no DST, so a fixed zone keeps the result independent of the server's TZ.
var ReportZone = time.FixedZone("CST", 8*60*60)

// LabelCount is one slice of a distribution (a language or a category).
type LabelCount struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

// YearRepo is the small projection of a repository used inside the report.
type YearRepo struct {
	FullName    string `json:"full_name"`
	HTMLURL     string `json:"html_url"`
	Language    string `json:"language"`
	Description string `json:"description"`
	Stargazers  int    `json:"stargazers"`
	StarredAt   string `json:"starred_at"` // YYYY-MM-DD in ReportZone
}

// YearStats is everything the share card draws. It is computed server-side so
// the numbers never depend on what the browser happens to have loaded: the list
// view is paginated and filtered, and a report built from it would silently
// shrink when the user is on page 3 with a language filter on.
type YearStats struct {
	Year          int          `json:"year"`
	Total         int          `json:"total"`          // starred within the year
	Kept          int          `json:"kept"`           // still starred today
	ActiveDays    int          `json:"active_days"`    // distinct days with at least one star
	LongestStreak int          `json:"longest_streak"` // consecutive days
	BusiestDay    string       `json:"busiest_day"`    // YYYY-MM-DD, empty when Total == 0
	BusiestCount  int          `json:"busiest_count"`
	Months        []int        `json:"months"`        // 12 buckets, Jan..Dec
	Languages     []LabelCount `json:"languages"`     // top 5, empty language excluded
	Categories    []LabelCount `json:"categories"`    // top 5 classified
	Uncategorized int          `json:"uncategorized"` // leftovers, so the bar can say "未分类"
	SumStars      int64        `json:"sum_stars"`     // summed stargazers of the year's repos
	TopRepo       *YearRepo    `json:"top_repo"`      // the biggest project starred that year
	FirstRepo     *YearRepo    `json:"first_repo"`    // the earliest star of the year
}

// YearReport aggregates one user's stars for one calendar year.
//
// The rows are read once and folded in Go rather than aggregated in SQL: the
// whole year is at most a few thousand rows of six small columns, and streak /
// month / hour maths over a cursor is far easier to test than the equivalent
// strftime chain, which is also SQLite-only.
func (s *Store) YearReport(userID uint, year int) (*YearStats, error) {
	var rows []struct {
		FullName    string
		HTMLURL     string
		Language    string
		Description string
		Stargazers  int
		Category    string
		StarredAt   *time.Time
		Starred     bool
	}
	err := s.DB.Model(&Repository{}).
		Select("full_name", "html_url", "language", "description", "stargazers", "category", "starred_at", "starred").
		Where("user_id = ? AND starred_at IS NOT NULL", userID).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	stats := &YearStats{Year: year, Months: make([]int, 12)}
	langs := map[string]int{}
	cats := map[string]int{}
	days := map[string]int{}
	var top, first *YearRepo

	for _, r := range rows {
		if r.StarredAt == nil {
			continue
		}
		local := r.StarredAt.In(ReportZone)
		if local.Year() != year {
			continue
		}
		day := local.Format("2006-01-02")
		stats.Total++
		if r.Starred {
			stats.Kept++
		}
		stats.Months[int(local.Month())-1]++
		days[day]++
		stats.SumStars += int64(r.Stargazers)
		if r.Language != "" {
			langs[r.Language]++
		}
		// An empty slug means "not classified yet"; it is counted separately so
		// the interest bar can be honest about the gap instead of pretending the
		// sample is complete.
		if r.Category == "" {
			stats.Uncategorized++
		} else {
			cats[r.Category]++
		}

		row := YearRepo{
			FullName: r.FullName, HTMLURL: r.HTMLURL, Language: r.Language,
			Description: r.Description, Stargazers: r.Stargazers, StarredAt: day,
		}
		if top == nil || r.Stargazers > top.Stargazers {
			c := row
			top = &c
		}
		if first == nil || day < first.StarredAt {
			c := row
			first = &c
		}
	}

	for day, n := range days {
		if n > stats.BusiestCount {
			stats.BusiestCount, stats.BusiestDay = n, day
		}
	}
	stats.ActiveDays = len(days)
	stats.LongestStreak = longestStreak(days)
	stats.Languages = topCounts(langs, 5)
	stats.Categories = topCounts(cats, 5)
	// Truncating the tail must not shrink the denominator: the card draws the
	// interest bar as shares of the whole year, so a dropped sixth category has
	// to land in the "other" bucket. Otherwise every percentage above it
	// inflates and the stacked bar stops short of the right edge.
	for k, v := range cats {
		if !hasLabel(stats.Categories, k) {
			stats.Uncategorized += v
		}
	}
	stats.TopRepo, stats.FirstRepo = top, first
	if stats.Total == 0 {
		stats.BusiestDay, stats.BusiestCount = "", 0
	}
	return stats, nil
}

// longestStreak finds the longest run of consecutive calendar days.
func longestStreak(days map[string]int) int {
	if len(days) == 0 {
		return 0
	}
	dates := make([]time.Time, 0, len(days))
	for day := range days {
		t, err := time.ParseInLocation("2006-01-02", day, ReportZone)
		if err != nil {
			continue
		}
		dates = append(dates, t)
	}
	sort.Slice(dates, func(i, j int) bool { return dates[i].Before(dates[j]) })

	best, run := 1, 1
	for i := 1; i < len(dates); i++ {
		// Compare calendar days rather than 24h spans: a DST-free zone still has
		// equal-length days, but rounding keeps this correct if ReportZone ever
		// changes to a DST zone.
		a := dates[i-1].Format("2006-01-02")
		b := dates[i].Format("2006-01-02")
		prev, _ := time.Parse("2006-01-02", a)
		next, _ := time.Parse("2006-01-02", b)
		if next.Sub(prev) == 24*time.Hour {
			run++
			if run > best {
				best = run
			}
		} else {
			run = 1
		}
	}
	return best
}

// topCounts sorts a label map into a stable, largest-first slice.
// Ties break alphabetically so the same data always renders the same card.
func topCounts(m map[string]int, limit int) []LabelCount {
	out := make([]LabelCount, 0, len(m))
	for k, v := range m {
		out = append(out, LabelCount{Label: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Label < out[j].Label
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// hasLabel reports whether a slug survived the top-N cut.
func hasLabel(list []LabelCount, label string) bool {
	for _, item := range list {
		if item.Label == label {
			return true
		}
	}
	return false
}
