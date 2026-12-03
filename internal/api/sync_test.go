package api

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"starfolio/internal/ai"
	"starfolio/internal/config"
	"starfolio/internal/ghclient"
	"starfolio/internal/secretbox"
	"starfolio/internal/store"
)

func newTestServer(t *testing.T) (*Server, *store.Store, *secretbox.Box) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Config{
		Driver: "sqlite", DSN: filepath.Join(dir, "t.db"),
		SessionSecret: "test-secret", GitHub: config.GitHub{},
		AI: config.AI{},
		// Report tests run against an enabled feature; the switch gets its own
		// test so that turning it off is verified rather than assumed.
		YearReport: config.YearReport{Enable: true, SiteURL: "https://example.test"},
	}
	log := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
	st, err := store.Open(cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	box, err := secretbox.New(cfg.SessionSecret)
	if err != nil {
		t.Fatal(err)
	}
	return New(cfg, st, ghclient.New(cfg.GitHub), ai.New(cfg.AI), box, log), st, box
}

func seedSessionWithCookie(t *testing.T, st *store.Store, box *secretbox.Box, login string) (*http.Cookie, *store.User) {
	t.Helper()
	u := &store.User{GithubID: 7, Login: login}
	if err := st.UpsertUser(u); err != nil {
		t.Fatal(err)
	}
	sealed, err := box.Seal("tok-" + login)
	if err != nil {
		t.Fatal(err)
	}
	// The cookie value must be unique per login: a fixed value would collide
	// with the sessions primary key as soon as one test seeds two users.
	raw := fmt.Sprintf("sess-%s-%d", login, len(login))
	if err := st.CreateSession(raw, u.ID, sealed); err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: sessionCookie, Value: raw}, u
}

func doReq(t *testing.T, s *Server, method, path, body string, ck *http.Cookie) (*httptest.ResponseRecorder, string) {
	t.Helper()
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
	}
	if ck != nil {
		r.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w, w.Body.String()
}

func TestSyncSettingsAPI(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, _ := seedSessionWithCookie(t, st, box, "alice")

	// Defaults: disabled, 60s.
	w, body := doReq(t, s, "GET", "/api/sync/settings", "", ck)
	if w.Code != 200 || !strings.Contains(body, `"enabled":false`) || !strings.Contains(body, `"interval_seconds":60`) {
		t.Fatalf("defaults: %d %s", w.Code, body)
	}

	// Enable + set interval.
	w, body = doReq(t, s, "PUT", "/api/sync/settings", `{"enabled":true,"interval_seconds":300}`, ck)
	if w.Code != 200 || !strings.Contains(body, `"enabled":true`) || !strings.Contains(body, `"interval_seconds":300`) {
		t.Fatalf("enable: %d %s", w.Code, body)
	}

	// Interval-only update keeps enabled=true (upsert must not reset other fields).
	w, body = doReq(t, s, "PUT", "/api/sync/settings", `{"interval_seconds":900}`, ck)
	if w.Code != 200 || !strings.Contains(body, `"enabled":true`) || !strings.Contains(body, `"interval_seconds":900`) {
		t.Fatalf("interval only: %d %s", w.Code, body)
	}

	// Out-of-range interval is rejected.
	for _, tc := range []string{`{"interval_seconds":59}`, `{"interval_seconds":86401}`, `{"interval_seconds":-5}`} {
		w, body = doReq(t, s, "PUT", "/api/sync/settings", tc, ck)
		if w.Code != 400 || !strings.Contains(body, "interval_seconds 必须在") {
			t.Fatalf("range %s: %d %s", tc, w.Code, body)
		}
	}
	// Empty body rejected; unauthenticated rejected.
	if w, _ = doReq(t, s, "PUT", "/api/sync/settings", `{}`, ck); w.Code != 400 {
		t.Fatalf("empty body: %d", w.Code)
	}
	if w, _ = doReq(t, s, "GET", "/api/sync/settings", "", &http.Cookie{Name: sessionCookie, Value: "nope"}); w.Code != 401 {
		t.Fatalf("no session: %d", w.Code)
	}

	// Disable keeps the chosen interval for the next enable.
	w, body = doReq(t, s, "PUT", "/api/sync/settings", `{"enabled":false}`, ck)
	if w.Code != 200 || !strings.Contains(body, `"enabled":false`) || !strings.Contains(body, `"interval_seconds":900`) {
		t.Fatalf("disable: %d %s", w.Code, body)
	}
	if strings.Contains(body, `"next_run_at":"`) {
		t.Fatalf("disabled must not expose next_run_at: %s", body)
	}
}

func TestDueSyncSettingsAndSessionBorrowing(t *testing.T) {
	_, st, _ := newTestServer(t)
	u := &store.User{GithubID: 8, Login: "bob"}
	if err := st.UpsertUser(u); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	if due, err := st.DueSyncSettings(now); err != nil || len(due) != 0 {
		t.Fatalf("no rows => no due: %v %d", err, len(due))
	}

	stt := store.SyncSetting{UserID: u.ID, Enabled: true, IntervalSeconds: 60}
	if err := st.SaveSyncSetting(stt); err != nil {
		t.Fatal(err)
	}
	due, err := st.DueSyncSettings(now)
	if err != nil || len(due) != 1 {
		t.Fatalf("enabled + never run => due: %v %v", err, due)
	}

	// Just ran => not due inside the window, due once it elapses.
	ran := now
	stt.LastRunAt = &ran
	if err := st.SaveSyncSetting(stt); err != nil {
		t.Fatal(err)
	}
	if due, _ = st.DueSyncSettings(now.Add(30 * time.Second)); len(due) != 0 {
		t.Fatalf("within window must not be due: %d", len(due))
	}
	if due, _ = st.DueSyncSettings(now.Add(61 * time.Second)); len(due) != 1 {
		t.Fatalf("past window must be due: %d", len(due))
	}

	// Disabled rows never fire.
	stt.Enabled = false
	stt.LastRunAt = nil
	if err := st.SaveSyncSetting(stt); err != nil {
		t.Fatal(err)
	}
	if due, _ = st.DueSyncSettings(now); len(due) != 0 {
		t.Fatalf("disabled must not be due: %d", len(due))
	}

	// Repeated upserts must stay a single row.
	var n int64
	st.DB.Table("sync_settings").Where("user_id = ?", u.ID).Count(&n)
	if n != 1 {
		t.Fatalf("expected 1 settings row, got %d", n)
	}

	// Session borrowing: only live sessions of that user.
	if _, err := st.LatestLiveSession(u.ID); err == nil {
		t.Fatalf("no session yet should error")
	}
}

func TestSyncBookkeepingSurvives(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, u := seedSessionWithCookie(t, st, box, "carol")

	// A failed manual sync records the error but must not disable the switch.
	w, body := doReq(t, s, "PUT", "/api/sync/settings", `{"enabled":true,"interval_seconds":60}`, ck)
	if w.Code != 200 {
		t.Fatalf("enable: %d %s", w.Code, body)
	}
	s.recordSync(u.ID, "manual", store.SyncResult{}, errFake{"boom"})
	w, body = doReq(t, s, "GET", "/api/sync/settings", "", ck)
	if w.Code != 200 || !strings.Contains(body, `"last_status":"error"`) || !strings.Contains(body, "boom") {
		t.Fatalf("error bookkeeping: %d %s", w.Code, body)
	}
	if !strings.Contains(body, `"enabled":true`) {
		t.Fatalf("error must not disable auto sync: %s", body)
	}

	// A successful run overwrites it and exposes next_run_at.
	s.recordSync(u.ID, "auto", store.SyncResult{Created: 2, Updated: 7, Total: 9}, nil)
	w, body = doReq(t, s, "GET", "/api/sync/settings", "", ck)
	if w.Code != 200 || !strings.Contains(body, `"last_status":"ok"`) || !strings.Contains(body, `"next_run_at":"`) {
		t.Fatalf("ok bookkeeping: %d %s", w.Code, body)
	}
}

// The switch and the run bookkeeping are written independently: a sync that
// finishes right after the user toggles must not resurrect the old switch state.
func TestSyncConfigAndBookkeepingDoNotClobber(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, u := seedSessionWithCookie(t, st, box, "dave")

	if w, b := doReq(t, s, "PUT", "/api/sync/settings", `{"enabled":true,"interval_seconds":60}`, ck); w.Code != 200 {
		t.Fatalf("enable: %d %s", w.Code, b)
	}
	s.recordSync(u.ID, "auto", store.SyncResult{Created: 1, Total: 1}, nil)

	// The user turns auto-sync off; the last-run snapshot must survive.
	if w, b := doReq(t, s, "PUT", "/api/sync/settings", `{"enabled":false}`, ck); w.Code != 200 {
		t.Fatalf("disable: %d %s", w.Code, b)
	}
	got, err := st.SyncSetting(u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled {
		t.Fatalf("toggle off must persist")
	}
	if got.LastRunAt == nil || got.LastStatus != "ok" {
		t.Fatalf("disable must keep the last-run snapshot: %+v", got)
	}

	// A run reporting through the narrow writer must not re-enable the switch.
	stale := got
	stale.Enabled = true // pretend the run captured the OLD setting
	now := time.Now()
	stale.LastRunAt, stale.LastStatus = &now, "ok"
	if err := st.RecordSyncRun(stale); err != nil {
		t.Fatal(err)
	}
	got, err = st.SyncSetting(u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled {
		t.Fatalf("bookkeeping must not touch the switch: %+v", got)
	}
	if got.LastRunAt == nil || got.LastStatus != "ok" {
		t.Fatalf("bookkeeping must still write the snapshot: %+v", got)
	}

	// Interval changes must also survive a late run report.
	if w, b := doReq(t, s, "PUT", "/api/sync/settings", `{"interval_seconds":1800}`, ck); w.Code != 200 {
		t.Fatalf("interval: %d %s", w.Code, b)
	}
	if err := st.RecordSyncRun(stale); err != nil {
		t.Fatal(err)
	}
	got, err = st.SyncSetting(u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.IntervalSeconds != 1800 || got.Enabled {
		t.Fatalf("bookkeeping must not touch the interval/switch: %+v", got)
	}
}

type errFake struct{ msg string }

func (e errFake) Error() string { return e.msg }
