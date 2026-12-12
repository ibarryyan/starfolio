package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"starfolio/internal/secretbox"
	"starfolio/internal/store"
)

// seedLibrary gives a test account a small exportable library.
func seedLibrary(t *testing.T, st *store.Store, userID uint) {
	t.Helper()
	if _, err := st.SyncRepos(userID, []store.Repository{
		{GithubID: 101, FullName: "golang/go", Name: "go", Owner: "golang", Language: "Go", Stargazers: 128000},
		{GithubID: 102, FullName: "vuejs/core", Name: "core", Owner: "vuejs", Language: "TypeScript"},
	}); err != nil {
		t.Fatal(err)
	}
}

// seedSecondUser creates another account in the same store with its own GitHub
// id and session.
//
// The shared helper pins GithubID to one value, which collapses two seeded
// users into the same account — fine for single-user tests, wrong for anything
// that needs a distinct sender and recipient.
func seedSecondUser(t *testing.T, st *store.Store, box *secretbox.Box, login string) (*http.Cookie, *store.User) {
	t.Helper()
	u := &store.User{GithubID: 424242, Login: login}
	if err := st.UpsertUser(u); err != nil {
		t.Fatal(err)
	}
	sealed, err := box.Seal("tok-" + login)
	if err != nil {
		t.Fatal(err)
	}
	raw := "sess-" + login
	if err := st.CreateSession(raw, u.ID, sealed); err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: sessionCookie, Value: raw}, u
}

func TestExportEndpointServesAFile(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, u := seedSessionWithCookie(t, st, box, "export-user")
	seedLibrary(t, st, u.ID)

	w, body := doReq(t, s, "GET", "/api/repositories/export", "", ck)
	if w.Code != 200 {
		t.Fatalf("export: %d %s", w.Code, body)
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") ||
		!strings.Contains(cd, "starfolio-export-user-") {
		t.Fatalf("disposition = %q", cd)
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("content type = %q", ct)
	}

	// The body is a bare bundle, not the usual {data} envelope.
	var b store.Bundle
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if b.Format != store.ExportFormat || len(b.Repos) != 2 {
		t.Fatalf("bundle = %+v", b)
	}
	if b.Owner.Login != "export-user" {
		t.Fatalf("owner = %+v", b.Owner)
	}
}

// notes=0 exists so someone can share the list without publishing the private
// annotations they wrote for themselves.
func TestExportCanStripNotes(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, u := seedSessionWithCookie(t, st, box, "notes-user")
	seedLibrary(t, st, u.ID)
	repo, err := st.GetRepoByFullName(u.ID, "golang/go")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateRepoFields(u.ID, repo.ID, strPtr("我的私密笔记"), nil); err != nil {
		t.Fatal(err)
	}

	w, body := doReq(t, s, "GET", "/api/repositories/export?notes=0", "", ck)
	if w.Code != 200 {
		t.Fatalf("export: %d %s", w.Code, body)
	}
	var b store.Bundle
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		t.Fatal(err)
	}
	for _, r := range b.Repos {
		if r.Note != "" {
			t.Fatalf("note leaked with notes=0: %+v", r)
		}
	}

	// Without the flag the note stays: it is part of the library being shared.
	w, body = doReq(t, s, "GET", "/api/repositories/export", "", ck)
	if w.Code != 200 {
		t.Fatalf("export: %d", w.Code)
	}
	if !strings.Contains(body, "我的私密笔记") {
		t.Fatalf("note missing from a full export")
	}
}

func strPtr(s string) *string { return &s }

// exportFor returns the bundle a given account would export, as the recipient
// would receive it.
func exportFor(t *testing.T, s *Server, ck *http.Cookie) string {
	t.Helper()
	w, body := doReq(t, s, "GET", "/api/repositories/export", "", ck)
	if w.Code != 200 {
		t.Fatalf("export: %d %s", w.Code, body)
	}
	return body
}

func importBody(t *testing.T, bundleJSON, note string) string {
	t.Helper()
	var b store.Bundle
	if err := json.Unmarshal([]byte(bundleJSON), &b); err != nil {
		t.Fatalf("bundle: %v", err)
	}
	payload, err := json.Marshal(map[string]any{"payload": b, "note": note})
	if err != nil {
		t.Fatal(err)
	}
	return string(payload)
}

func TestImportPreviewThenApply(t *testing.T) {
	s, st, box := newTestServer(t)
	senderCK, sender := seedSessionWithCookie(t, st, box, "sender")
	seedLibrary(t, st, sender.ID)
	bundle := exportFor(t, s, senderCK)

	recipientCK, recipient := seedSecondUser(t, st, box, "recipient")

	// Preview writes nothing.
	w, body := doReq(t, s, "POST", "/api/import/preview", importBody(t, bundle, ""), recipientCK)
	if w.Code != 200 {
		t.Fatalf("preview: %d %s", w.Code, body)
	}
	if !strings.Contains(body, `"new":2`) || !strings.Contains(body, `"skipped":0`) {
		t.Fatalf("preview body = %s", body)
	}
	if n, _ := st.CountRepos(recipient.ID); n != 0 {
		t.Fatalf("preview wrote %d rows", n)
	}

	// Apply writes both rows and records the batch.
	w, body = doReq(t, s, "POST", "/api/import", importBody(t, bundle, "来自 sender"), recipientCK)
	if w.Code != 200 {
		t.Fatalf("import: %d %s", w.Code, body)
	}
	var res store.ImportResult
	if err := json.Unmarshal(envelope(t, body), &res); err != nil {
		t.Fatalf("result: %v (%s)", err, body)
	}
	if res.New != 2 || res.BatchKey == "" {
		t.Fatalf("result = %+v", res)
	}
	if n, _ := st.CountRepos(recipient.ID); n != 2 {
		t.Fatalf("rows after import = %d", n)
	}

	// The batch shows up with its source and can be undone.
	w, body = doReq(t, s, "GET", "/api/import/batches", "", recipientCK)
	if w.Code != 200 || !strings.Contains(body, `"source_login":"sender"`) {
		t.Fatalf("batches: %d %s", w.Code, body)
	}
	if !strings.Contains(body, `"remaining":2`) {
		t.Fatalf("remaining missing: %s", body)
	}

	w, body = doReq(t, s, "DELETE", "/api/import/batches/"+res.BatchKey, "", recipientCK)
	if w.Code != 200 || !strings.Contains(body, `"removed":2`) {
		t.Fatalf("undo: %d %s", w.Code, body)
	}
	if n, _ := st.CountRepos(recipient.ID); n != 0 {
		t.Fatalf("rows after undo = %d", n)
	}
}

// envelope unwraps the {"data": ...} shape the rest of the API uses.
func envelope(t *testing.T, body string) []byte {
	t.Helper()
	var wrap struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &wrap); err != nil {
		t.Fatalf("envelope: %v (%s)", err, body)
	}
	return wrap.Data
}

func TestImportRejectsBadFiles(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, _ := seedSessionWithCookie(t, st, box, "reader")

	// A truncated body is a 400 with a readable message, not a panic.
	w, body := doReq(t, s, "POST", "/api/import/preview", `{"payload":`, ck)
	if w.Code != 400 || !strings.Contains(body, "无法解析") {
		t.Fatalf("bad json: %d %s", w.Code, body)
	}

	// A well-formed body that is not a Starfolio export says so.
	w, body = doReq(t, s, "POST", "/api/import",
		`{"payload":{"format":"other.thing","version":1}}`, ck)
	if w.Code != 400 || !strings.Contains(body, "不是 Starfolio 导出的文件") {
		t.Fatalf("wrong format: %d %s", w.Code, body)
	}

	// A payload from a newer version is refused rather than guessed at.
	w, body = doReq(t, s, "POST", "/api/import",
		`{"payload":{"format":"starfolio.export","version":99}}`, ck)
	if w.Code != 400 || !strings.Contains(body, "版本过新") {
		t.Fatalf("future version: %d %s", w.Code, body)
	}

	// Missing payload field.
	w, body = doReq(t, s, "POST", "/api/import/preview", `{}`, ck)
	if w.Code != 400 || !strings.Contains(body, "缺少 payload") {
		t.Fatalf("no payload: %d %s", w.Code, body)
	}
}

// The import route must accept bodies past the 1MB default on the other JSON
// endpoints: a real library with notes and tags exceeds it.
func TestImportBodyCapIsRaised(t *testing.T) {
	s, st, box := newTestServer(t)
	ck, _ := seedSessionWithCookie(t, st, box, "big-file")

	// One row with a large but legal description, padded past 1MB total.
	big := strings.Repeat("x", 900)
	repos := make([]store.BundleRepo, 0, 1200)
	for i := 0; i < 1200; i++ {
		repos = append(repos, store.BundleRepo{
			FullName:    "big/repo-" + strings.Repeat("a", 1) + string(rune('0'+i%10)) + "-" + big[:4],
			Description: big,
		})
	}
	payload, err := json.Marshal(map[string]any{
		"payload": store.Bundle{Format: store.ExportFormat, Version: 1, Repos: repos},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(payload) < 1<<20 {
		t.Fatalf("test body is only %d bytes, does not exercise the cap", len(payload))
	}

	w, body := doReq(t, s, "POST", "/api/import/preview", string(payload), ck)
	if w.Code == http.StatusRequestEntityTooLarge || strings.Contains(body, "request body too large") {
		t.Fatalf("1MB cap still applies: %d %s", w.Code, body)
	}
}

func TestImportRequiresLogin(t *testing.T) {
	s, _, _ := newTestServer(t)
	for _, tc := range []struct{ method, path string }{
		{"POST", "/api/import/preview"},
		{"POST", "/api/import"},
		{"GET", "/api/import/batches"},
		{"DELETE", "/api/import/batches/abc"},
		{"GET", "/api/repositories/export"},
	} {
		w, _ := doReq(t, s, tc.method, tc.path, "", nil)
		if w.Code != 401 {
			t.Fatalf("%s %s without session: %d", tc.method, tc.path, w.Code)
		}
	}
}

// Undoing someone else's batch must 404: the batch key alone is not authority.
func TestUndoForeignBatchIsNotFound(t *testing.T) {
	s, st, box := newTestServer(t)
	senderCK, sender := seedSessionWithCookie(t, st, box, "sender2")
	seedLibrary(t, st, sender.ID)
	bundle := exportFor(t, s, senderCK)

	recipientCK, _ := seedSecondUser(t, st, box, "recipient2")
	if w, b := doReq(t, s, "POST", "/api/import", importBody(t, bundle, ""), recipientCK); w.Code != 200 {
		t.Fatalf("import: %d %s", w.Code, b)
	}
	_, body := doReq(t, s, "GET", "/api/import/batches", "", recipientCK)
	var list struct {
		Items []struct {
			BatchKey string `json:"batch_key"`
		} `json:"items"`
	}
	if err := json.Unmarshal(envelope(t, body), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("batches = %d", len(list.Items))
	}

	// The sender owns no batch with that key.
	w, resp := doReq(t, s, "DELETE", "/api/import/batches/"+list.Items[0].BatchKey, "", senderCK)
	if w.Code != 404 {
		t.Fatalf("foreign undo: %d %s", w.Code, resp)
	}
	// And the batch is still there for its real owner.
	w, _ = doReq(t, s, "GET", "/api/import/batches", "", recipientCK)
	if w.Code != 200 {
		t.Fatalf("owner list broken")
	}
}

// Source filtering is what the sidebar's 来源 block drives.
func TestListFilterBySource(t *testing.T) {
	s, st, box := newTestServer(t)
	senderCK, sender := seedSessionWithCookie(t, st, box, "src-sender")
	seedLibrary(t, st, sender.ID)
	bundle := exportFor(t, s, senderCK)

	ck, me := seedSecondUser(t, st, box, "src-me")
	if w, b := doReq(t, s, "POST", "/api/import", importBody(t, bundle, ""), ck); w.Code != 200 {
		t.Fatalf("import: %d %s", w.Code, b)
	}
	// Plus one real star of their own.
	if _, err := st.SyncRepos(me.ID, []store.Repository{
		{GithubID: 555, FullName: "mine/own", Name: "own", Owner: "mine"},
	}); err != nil {
		t.Fatal(err)
	}

	w, body := doReq(t, s, "GET", "/api/repositories?source=import&sort=name", "", ck)
	if w.Code != 200 || !strings.Contains(body, `"total":2`) {
		t.Fatalf("imported filter: %d %s", w.Code, body)
	}
	if strings.Contains(body, "mine/own") {
		t.Fatalf("github row leaked into the import filter")
	}

	w, body = doReq(t, s, "GET", "/api/repositories?source=github", "", ck)
	if w.Code != 200 || !strings.Contains(body, `"total":1`) || !strings.Contains(body, "mine/own") {
		t.Fatalf("github filter: %d %s", w.Code, body)
	}

	// The facets call exposes the two counts the sidebar needs.
	w, body = doReq(t, s, "GET", "/api/categories", "", ck)
	if w.Code != 200 || !strings.Contains(body, `"imported":2`) || !strings.Contains(body, `"import_batches":1`) {
		t.Fatalf("facets: %d %s", w.Code, body)
	}
}
