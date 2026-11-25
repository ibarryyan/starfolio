package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"starfolio/internal/ai"
	"starfolio/internal/config"
	"starfolio/internal/store"
)

// fakeDeepSeek answers one chat completion with a fixed summary and counts
// how many completions it served, which is what the cache assertions use.
func fakeDeepSeek(t *testing.T, summary ai.Summary) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	raw, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"role": "assistant", "content": string(raw)}},
			},
		})
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

// enableAI points the server at a stub model. newTestServer builds a keyless
// AI client, so the handler must see a configured one to do anything.
func enableAI(t *testing.T, s *Server, baseURL string) {
	t.Helper()
	s.AI = ai.New(config.AI{
		APIKey:  "test-key",
		BaseURL: baseURL,
		Model:   "test-model",
		Timeout: 10 * time.Second,
	})
}

// stubGitHubForSummary makes the README lookup answer 404 locally instead of
// reaching api.github.com. A missing README is a supported path: the intro is
// written from metadata alone.
func stubGitHubForSummary(t *testing.T, s *Server) {
	t.Helper()
	s.GH = s.GH.WithAPIBase(fakeGitHubWith(t, "read:user public_repo", http.StatusNoContent))
}

func decodeSummaryResponse(t *testing.T, raw string) map[string]any {
	t.Helper()
	var payload struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return payload.Data
}

func TestTrendingSummaryGeneratesOnceAndSharesCache(t *testing.T) {
	s, st, box := newTestServer(t)
	model, calls := fakeDeepSeek(t, ai.Summary{
		Tagline:    "一个测试仓库",
		Summary:    "用于验证排行榜悬浮简介的缓存行为。",
		Highlights: []string{"生成一次", "全站共享", "二次命中"},
		Audience:   "后端开发者",
	})
	enableAI(t, s, model.URL)
	stubGitHubForSummary(t, s)

	// Two different users hover the same row: the text is per repository, so
	// the second one must be a cache hit rather than a second model call.
	ckA, _ := seedSessionWithCookie(t, st, box, "hover_a")
	ckB, _ := seedSessionWithCookie(t, st, box, "hover_b")
	body := `{"full_name":"owner/repo","description":"a test repository","language":"Go","stars":1234}`

	w, raw := doReq(t, s, "POST", "/api/trending/summary", body, ckA)
	if w.Code != http.StatusOK {
		t.Fatalf("first hover: %d %s", w.Code, raw)
	}
	first := decodeSummaryResponse(t, raw)
	if first["cached"] != false {
		t.Errorf("first generation must report cached=false: %v", first["cached"])
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("want 1 model call, got %d", got)
	}

	w, raw = doReq(t, s, "POST", "/api/trending/summary", body, ckB)
	if w.Code != http.StatusOK {
		t.Fatalf("second hover: %d %s", w.Code, raw)
	}
	second := decodeSummaryResponse(t, raw)
	if second["cached"] != true {
		t.Errorf("second hover must be served from cache: %v", second["cached"])
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("shared cache should prevent a second model call, got %d", got)
	}

	// The payload shape the card renders must survive the round trip.
	sum, _ := second["summary"].(map[string]any)
	if sum["tagline"] != "一个测试仓库" {
		t.Errorf("tagline lost: %v", sum)
	}
	if hl, _ := sum["highlights"].([]any); len(hl) != 3 {
		t.Errorf("highlights lost: %v", sum["highlights"])
	}
}

func TestTrendingSummaryFeedsLibraryCache(t *testing.T) {
	s, st, box := newTestServer(t)
	model, calls := fakeDeepSeek(t, ai.Summary{Tagline: "共享简介", Summary: "这段文字来自星榜。"})
	enableAI(t, s, model.URL)
	stubGitHubForSummary(t, s)

	ck, user := seedSessionWithCookie(t, st, box, "hover_lib")
	if _, err := st.SyncRepos(user.ID, []store.Repository{{
		GithubID: 1, FullName: "owner/repo", Name: "repo", Owner: "owner",
	}}); err != nil {
		t.Fatal(err)
	}

	w, raw := doReq(t, s, "POST", "/api/trending/summary", `{"full_name":"owner/repo"}`, ck)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, raw)
	}

	// The library row must now be warm: hovering the card costs nothing.
	repo, err := st.GetRepoByFullName(user.ID, "owner/repo")
	if err != nil {
		t.Fatal(err)
	}
	if repo.AISummary == "" {
		t.Fatal("library row did not adopt the shared summary")
	}
	w, raw = doReq(t, s, "GET", "/api/repositories/1/summary", "", ck)
	if w.Code != http.StatusOK {
		t.Fatalf("library hover: %d %s", w.Code, raw)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("library hover should not call the model again, got %d calls", got)
	}
}

func TestTrendingSummaryLibraryGenerationPublishesShared(t *testing.T) {
	s, st, box := newTestServer(t)
	model, calls := fakeDeepSeek(t, ai.Summary{Tagline: "从卡片来", Summary: "先生成于仓库卡片。"})
	enableAI(t, s, model.URL)
	stubGitHubForSummary(t, s)

	ck, user := seedSessionWithCookie(t, st, box, "card_first")
	if _, err := st.SyncRepos(user.ID, []store.Repository{{
		GithubID: 1, FullName: "owner/repo", Name: "repo", Owner: "owner",
	}}); err != nil {
		t.Fatal(err)
	}

	// Generating from the library card must also fill the shared slot, so the
	// leaderboard row for the same repo is instantly warm.
	w, raw := doReq(t, s, "GET", "/api/repositories/1/summary", "", ck)
	if w.Code != http.StatusOK {
		t.Fatalf("library summary: %d %s", w.Code, raw)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected one generation, got %d", got)
	}

	w, raw = doReq(t, s, "POST", "/api/trending/summary", `{"full_name":"owner/repo"}`, ck)
	if w.Code != http.StatusOK {
		t.Fatalf("board hover: %d %s", w.Code, raw)
	}
	if got := decodeSummaryResponse(t, raw)["cached"]; got != true {
		t.Errorf("board hover must reuse the card's summary: cached=%v", got)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("want exactly 1 model call, got %d", got)
	}
}

func TestTrendingSummaryValidation(t *testing.T) {
	s, st, box := newTestServer(t)
	model, _ := fakeDeepSeek(t, ai.Summary{Tagline: "x", Summary: "y"})
	enableAI(t, s, model.URL)
	stubGitHubForSummary(t, s)
	ck, _ := seedSessionWithCookie(t, st, box, "hover_val")

	cases := []struct {
		label string
		body  string
	}{
		{"invalid json", `xxx`},
		{"missing name", `{}`},
		{"empty name", `{"full_name":""}`},
		{"path traversal", `{"full_name":"../../etc/passwd"}`},
		{"url as name", `{"full_name":"http://evil.example/x"}`},
		{"too many parts", `{"full_name":"a/b/c"}`},
		{"query in name", `{"full_name":"a/b?x=1"}`},
	}
	for _, tc := range cases {
		w, raw := doReq(t, s, "POST", "/api/trending/summary", tc.body, ck)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", tc.label, w.Code, raw)
		}
	}

	// A name at the length limit is still well formed, so validation must not
	// be over-strict: 99 + slash + 99 characters.
	long := strings.Repeat("a", 99) + "/" + strings.Repeat("b", 99)
	w, raw := doReq(t, s, "POST", "/api/trending/summary", `{"full_name":"`+long+`"}`, ck)
	if w.Code != http.StatusOK {
		t.Errorf("long but valid name rejected: %d %s", w.Code, raw)
	}
}

func TestTrendingSummaryRequiresLoginAndAI(t *testing.T) {
	s, _, _ := newTestServer(t)
	w, _ := doReq(t, s, "POST", "/api/trending/summary", `{"full_name":"owner/repo"}`, nil)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("no session: %d", w.Code)
	}

	// A keyless server explains how to turn the feature on rather than 500.
	s2, st, box := newTestServer(t)
	ck, _ := seedSessionWithCookie(t, st, box, "hover_nokey")
	w, raw := doReq(t, s2, "POST", "/api/trending/summary", `{"full_name":"owner/repo"}`, ck)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(raw, "DEEPSEEK_API_KEY") {
		t.Errorf("keyless: %d %s", w.Code, raw)
	}
}

// TestTrendingSummaryClipsDescription guards the prompt boundary: a huge page
// description must be trimmed before it reaches the model.
func TestTrendingSummaryClipsDescription(t *testing.T) {
	s, st, box := newTestServer(t)
	var seen atomic.Value
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err == nil && len(req.Messages) > 1 {
			seen.Store(req.Messages[1].Content)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"tagline\":\"t\",\"summary\":\"s\"}"}}]}`))
	}))
	t.Cleanup(srv.Close)
	enableAI(t, s, srv.URL)
	stubGitHubForSummary(t, s)
	ck, _ := seedSessionWithCookie(t, st, box, "hover_clip")

	huge := strings.Repeat("字", 5000)
	body, err := json.Marshal(map[string]any{"full_name": "owner/repo", "description": huge})
	if err != nil {
		t.Fatal(err)
	}
	w, raw := doReq(t, s, "POST", "/api/trending/summary", string(body), ck)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, raw)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("want 1 call, got %d", got)
	}
	prompt, _ := seen.Load().(string)
	if strings.Contains(prompt, strings.Repeat("字", 401)) {
		t.Error("description over 400 runes leaked into the prompt")
	}
}

func TestTrendingSummaryCachesRefresh(t *testing.T) {
	s, st, box := newTestServer(t)
	model, calls := fakeDeepSeek(t, ai.Summary{Tagline: "初版", Summary: "第一版简介。"})
	enableAI(t, s, model.URL)
	stubGitHubForSummary(t, s)
	ck, _ := seedSessionWithCookie(t, st, box, "hover_refresh")

	w, raw := doReq(t, s, "POST", "/api/trending/summary", `{"full_name":"owner/repo"}`, ck)
	if w.Code != http.StatusOK {
		t.Fatalf("first: %d %s", w.Code, raw)
	}

	// refresh=true must bypass the cache and pay for one more generation.
	w, raw = doReq(t, s, "POST", "/api/trending/summary", `{"full_name":"owner/repo","refresh":true}`, ck)
	if w.Code != http.StatusOK {
		t.Fatalf("refresh: %d %s", w.Code, raw)
	}
	if got := decodeSummaryResponse(t, raw)["cached"]; got != false {
		t.Errorf("refresh must regenerate: cached=%v", got)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("want 2 model calls after refresh, got %d", got)
	}
}
