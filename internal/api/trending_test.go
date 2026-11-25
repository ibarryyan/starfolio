package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"starfolio/internal/store"
	"starfolio/internal/trending"
)

// fakeGitHub serves the two endpoints the star flow touches. It reports the
// given scopes in X-OAuth-Scopes and counts every star write it receives.
func fakeGitHub(t *testing.T, scopes string, starStatus int) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var writes atomic.Int32

	mux := http.NewServeMux()
	mux.HandleFunc("/user", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-OAuth-Scopes", scopes)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"login":"tester"}`))
	})
	mux.HandleFunc("/user/starred/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut || r.Method == http.MethodDelete {
			writes.Add(1)
		}
		w.WriteHeader(starStatus)
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &writes
}

// useFixture makes the server read a saved GitHub page instead of the network.
func useFixture(t *testing.T, s *Server, name string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "trending", "testdata", name))
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(raw)
	}))
	t.Cleanup(srv.Close)
	s.Trending = trending.NewWithSource(srv.URL+"/trending?since=", 0)
}

func decodeBoard(t *testing.T, raw string) trendingResponse {
	t.Helper()
	var payload struct {
		Data trendingResponse `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return payload.Data
}

// fixtureRepos reads the same fixture the handler will read, so a test can
// learn the row names without duplicating the parsing.
func fixtureRepos(t *testing.T, s *Server) []trending.Repo {
	t.Helper()
	repos, err := s.Trending.Fetch(context.Background(), trending.Daily, 10)
	if err != nil {
		t.Fatalf("fetch fixture: %v", err)
	}
	return repos
}

func TestTrendingLeaderboard(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, user := seedSessionWithCookie(t, st, box, "carol")
	useFixture(t, s, "daily.html")
	s.GH = s.GH.WithAPIBase(fakeGitHubWith(t, "read:user public_repo", http.StatusNoContent))

	// Seed one row into the library: it must come back flagged, the rest not.
	full := fixtureRepos(t, s)[0].FullName
	owner, name, _ := strings.Cut(full, "/")
	if _, err := st.SyncRepos(user.ID, []store.Repository{{
		GithubID: 1, FullName: full, Name: name, Owner: owner,
	}}); err != nil {
		t.Fatalf("seed library: %v", err)
	}

	w, body := doReq(t, s, "GET", "/api/trending?period=daily&limit=10", "", ck)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, body)
	}
	board := decodeBoard(t, body)

	if board.Period != "daily" {
		t.Errorf("period = %q", board.Period)
	}
	if len(board.Items) != 10 {
		t.Fatalf("want 10 rows, got %d", len(board.Items))
	}
	if !board.CanStar {
		t.Error("public_repo scope should allow starring")
	}
	var flagged int
	for i, item := range board.Items {
		if item.Rank != i+1 || item.FullName == "" || item.HTMLURL == "" || item.Gained <= 0 {
			t.Errorf("row %d malformed: %+v", i, item)
		}
		if item.InLibrary {
			flagged++
			if item.FullName != full {
				t.Errorf("unexpected library flag on %s", item.FullName)
			}
		}
	}
	if flagged != 1 {
		t.Errorf("want exactly 1 repo flagged as in-library, got %d", flagged)
	}
}

// fakeGitHubWith is fakeGitHub for callers that only need the base URL.
func fakeGitHubWith(t *testing.T, scopes string, starStatus int) string {
	t.Helper()
	srv, _ := fakeGitHub(t, scopes, starStatus)
	return srv.URL
}

func TestTrendingRejectsBadPeriod(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, _ := seedSessionWithCookie(t, st, box, "dave")

	for _, period := range []string{"", "yearly", "DAILY2", "../x", "all"} {
		w, _ := doReq(t, s, "GET", "/api/trending?period="+period, "", ck)
		if w.Code != http.StatusBadRequest {
			t.Errorf("period %q: %d, want 400", period, w.Code)
		}
	}
}

func TestTrendingRequiresLogin(t *testing.T) {
	s, _, _ := newTestServer(t)
	w, _ := doReq(t, s, "GET", "/api/trending?period=daily", "",
		&http.Cookie{Name: sessionCookie, Value: "bad"})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401", w.Code)
	}
}

func TestToggleStarMirrorsLocalRow(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, user := seedSessionWithCookie(t, st, box, "erin")
	gh, writes := fakeGitHub(t, "repo", http.StatusNoContent)
	s.GH = s.GH.WithAPIBase(gh.URL)
	useFixture(t, s, "daily.html")

	full := fixtureRepos(t, s)[0].FullName
	owner, name, _ := strings.Cut(full, "/")
	if _, err := st.SyncRepos(user.ID, []store.Repository{{
		GithubID: 1, FullName: full, Name: name, Owner: owner,
	}}); err != nil {
		t.Fatalf("seed library: %v", err)
	}

	w, body := doReq(t, s, "POST", "/api/trending/star", `{"full_name":"`+full+`","starred":false}`, ck)
	if w.Code != http.StatusOK || !strings.Contains(body, `"starred":false`) {
		t.Fatalf("unstar: %d %s", w.Code, body)
	}
	if writes.Load() != 1 {
		t.Errorf("want 1 upstream write, got %d", writes.Load())
	}

	// The local mirror must agree, otherwise the board and the library disagree.
	if inLib, err := st.InLibrary(user.ID, []string{full}); err != nil || inLib[full] {
		t.Errorf("local row still starred after unstar (err=%v)", err)
	}

	w, body = doReq(t, s, "POST", "/api/trending/star", `{"full_name":"`+full+`","starred":true}`, ck)
	if w.Code != http.StatusOK || !strings.Contains(body, `"starred":true`) {
		t.Fatalf("star: %d %s", w.Code, body)
	}
	if inLib, _ := st.InLibrary(user.ID, []string{full}); !inLib[full] {
		t.Error("local row not restored after re-star")
	}
}

func TestToggleStarValidation(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, _ := seedSessionWithCookie(t, st, box, "frank")
	s.GH = s.GH.WithAPIBase(fakeGitHubWith(t, "public_repo", http.StatusNoContent))

	cases := map[string]string{
		"invalid json":   `xxx`,
		"missing name":   `{"starred":true}`,
		"missing toggle": `{"full_name":"a/b"}`,
		"too many parts": `{"full_name":"a/b/c","starred":true}`,
		"empty owner":    `{"full_name":"/b","starred":true}`,
		"url as name":    `{"full_name":"http://evil.example/x","starred":true}`,
		"query in name":  `{"full_name":"a/b?x=1","starred":true}`,
	}
	for label, body := range cases {
		w, resp := doReq(t, s, "POST", "/api/trending/star", body, ck)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", label, w.Code, resp)
		}
	}
}

func TestToggleStarScopeRejected(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, _ := seedSessionWithCookie(t, st, box, "gina")
	s.GH = s.GH.WithAPIBase(fakeGitHubWith(t, "public_repo", http.StatusForbidden))

	w, body := doReq(t, s, "POST", "/api/trending/star", `{"full_name":"owner/repo","starred":true}`, ck)
	if w.Code != http.StatusForbidden {
		t.Fatalf("status %d: %s", w.Code, body)
	}
	if !strings.Contains(body, "public_repo") {
		t.Errorf("error should name the missing scope: %s", body)
	}
}

func TestToggleStarExpiredToken(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, _ := seedSessionWithCookie(t, st, box, "ivan")
	s.GH = s.GH.WithAPIBase(fakeGitHubWith(t, "public_repo", http.StatusUnauthorized))

	// An expired token is a login problem, not a permission one.
	w, body := doReq(t, s, "POST", "/api/trending/star", `{"full_name":"owner/repo","starred":true}`, ck)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status %d: %s", w.Code, body)
	}
	if !strings.Contains(body, "重新登录") {
		t.Errorf("error should ask for a fresh login: %s", body)
	}
}

func TestTrendingReadOnlyScopeHint(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, _ := seedSessionWithCookie(t, st, box, "hank")
	s.GH = s.GH.WithAPIBase(fakeGitHubWith(t, "read:user", http.StatusNoContent))
	useFixture(t, s, "weekly.html")

	w, body := doReq(t, s, "GET", "/api/trending?period=weekly", "", ck)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, body)
	}
	board := decodeBoard(t, body)
	if board.CanStar {
		t.Error("read:user only must not be reported as writable")
	}
	if !strings.Contains(board.ScopeHint, "public_repo") {
		t.Errorf("hint should name public_repo: %q", board.ScopeHint)
	}
}
