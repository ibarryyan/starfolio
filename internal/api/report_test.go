package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"starfolio/internal/config"
	"starfolio/internal/secretbox"
	"starfolio/internal/store"
)

// newServerWithReport builds a server with a specific report configuration,
// reusing the same isolated database helper so the switch can be varied
// without duplicating setup.
func newServerWithReport(t *testing.T, yr config.YearReport) (*Server, *store.Store, *secretbox.Box) {
	t.Helper()
	s, st, box := newTestServer(t)
	s.Cfg.YearReport = yr
	return s, st, box
}

func cstTime(t *testing.T, y int, m time.Month, d int) *time.Time {
	t.Helper()
	v := time.Date(y, m, d, 9, 0, 0, 0, store.ReportZone).UTC()
	return &v
}

// TestYearReportEndpoint covers the share card's data contract: it scopes to
// one user, one calendar year, defaults to the current year, and rejects a
// nonsensical year instead of returning an empty card.
func TestYearReportEndpoint(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, user := seedSessionWithCookie(t, st, box, "reporter")

	if _, err := st.SyncRepos(user.ID, []store.Repository{
		{GithubID: 1, FullName: "a/in-year", Language: "Go", Stargazers: 10, Category: "backend", StarredAt: cstTime(t, 2026, 3, 4)},
		{GithubID: 2, FullName: "a/other-year", Language: "Go", Stargazers: 20, Category: "backend", StarredAt: cstTime(t, 2025, 8, 9)},
	}); err != nil {
		t.Fatal(err)
	}

	res, body := doReq(t, s, http.MethodGet, "/api/report/year?year=2026", "", ck)
	if res.Code != http.StatusOK {
		t.Fatalf("status %d: %s", res.Code, body)
	}
	var payload struct {
		Data store.YearStats `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode: %v (%s)", err, body)
	}
	if payload.Data.Year != 2026 || payload.Data.Total != 1 {
		t.Fatalf("year/total = %d/%d, want 2026/1", payload.Data.Year, payload.Data.Total)
	}
	if payload.Data.Months[2] != 1 {
		t.Fatalf("months = %v, want Mar=1", payload.Data.Months)
	}
	if payload.Data.FirstRepo == nil || payload.Data.FirstRepo.FullName != "a/in-year" {
		t.Fatalf("first repo = %+v", payload.Data.FirstRepo)
	}

	// Without ?year it falls back to the current year rather than erroring, so
	// the button works on Jan 1 without the caller knowing the year.
	res, body = doReq(t, s, http.MethodGet, "/api/report/year", "", ck)
	if res.Code != http.StatusOK {
		t.Fatalf("default year: %d %s", res.Code, body)
	}

	// Out-of-range years are rejected outright; a non-numeric value falls back
	// to the current year, matching intParam everywhere else in the API.
	for _, bad := range []string{"0", "1999", "3000"} {
		res, body = doReq(t, s, http.MethodGet, "/api/report/year?year="+bad, "", ck)
		if res.Code != http.StatusBadRequest {
			t.Fatalf("year=%s: want 400, got %d %s", bad, res.Code, body)
		}
	}
	res, body = doReq(t, s, http.MethodGet, "/api/report/year?year=abc", "", ck)
	if res.Code != http.StatusOK {
		t.Fatalf("year=abc: want fallback to current year, got %d %s", res.Code, body)
	}

	// Another user's library must not leak into the card.
	other := &store.User{GithubID: 88, Login: "nosy"}
	if err := st.UpsertUser(other); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SyncRepos(other.ID, []store.Repository{
		{GithubID: 3, FullName: "b/theirs", StarredAt: cstTime(t, 2026, 3, 4)},
	}); err != nil {
		t.Fatal(err)
	}
	otherCookie, _ := seedSessionWithCookie(t, st, box, "nosy-2")
	res, body = doReq(t, s, http.MethodGet, "/api/report/year?year=2026", "", otherCookie)
	var otherPayload struct {
		Data store.YearStats `json:"data"`
	}
	_ = json.Unmarshal([]byte(body), &otherPayload)
	if res.Code != http.StatusOK || otherPayload.Data.Total != 1 {
		t.Fatalf("other user sees %d rows (status %d)", otherPayload.Data.Total, res.Code)
	}
}

// An empty year must still return a well-formed card body: twelve month buckets
// and no hero repo, because the canvas iterates months unconditionally.
func TestYearReportEndpointEmptyYear(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, user := seedSessionWithCookie(t, st, box, "empty")
	if _, err := st.SyncRepos(user.ID, []store.Repository{
		{GithubID: 1, FullName: "a/old", StarredAt: cstTime(t, 2024, 1, 1)},
	}); err != nil {
		t.Fatal(err)
	}
	res, body := doReq(t, s, http.MethodGet, "/api/report/year?year=2026", "", ck)
	if res.Code != http.StatusOK {
		t.Fatalf("status %d: %s", res.Code, body)
	}
	var payload struct {
		Data struct {
			Total   int   `json:"total"`
			Months  []int `json:"months"`
			TopRepo any   `json:"top_repo"`
			Busiest int   `json:"busiest_count"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if payload.Data.Total != 0 || payload.Data.TopRepo != nil || payload.Data.Busiest != 0 {
		t.Fatalf("empty card = %+v", payload.Data)
	}
	if len(payload.Data.Months) != 12 {
		t.Fatalf("months = %v, want 12 buckets", payload.Data.Months)
	}
}

// The endpoint is behind the session middleware like every other data route.
func TestYearReportRequiresSession(t *testing.T) {
	s, _, _ := newTestServer(t)
	res, _ := doReq(t, s, http.MethodGet, "/api/report/year?year=2026", "", nil)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", res.Code)
	}
	_ = fmt.Sprint()
}

// The config switch must be enforced server-side, not just used to hide a
// button: a disabled feature that still answers the request is only hidden.
func TestYearReportDisabledByConfig(t *testing.T) {
	cases := []struct {
		name string
		cfg  config.YearReport
	}{
		{"switch off", config.YearReport{Enable: false, SiteURL: "https://example.test"}},
		// A card whose QR code points nowhere is worse than no card, so the
		// switch alone is not enough: the public URL has to be present too.
		{"no site url", config.YearReport{Enable: true, SiteURL: ""}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, st, box := newServerWithReport(t, c.cfg)
			ck, user := seedSessionWithCookie(t, st, box, "disabled")
			if _, err := st.SyncRepos(user.ID, []store.Repository{
				{GithubID: 1, FullName: "a/x", StarredAt: cstTime(t, 2026, 3, 4)},
			}); err != nil {
				t.Fatal(err)
			}
			res, body := doReq(t, s, http.MethodGet, "/api/report/year?year=2026", "", ck)
			if res.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404 (%s)", res.Code, body)
			}

			// And the SPA is told the feature is off, so no button is rendered.
			res, body = doReq(t, s, http.MethodGet, "/api/config", "", nil)
			if res.Code != http.StatusOK {
				t.Fatalf("config status = %d: %s", res.Code, body)
			}
			var payload struct {
				Data struct {
					Enabled bool   `json:"year_report_enabled"`
					SiteURL string `json:"site_url"`
				} `json:"data"`
			}
			if err := json.Unmarshal([]byte(body), &payload); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if payload.Data.Enabled {
				t.Fatalf("year_report_enabled = true, want false")
			}
		})
	}
}
