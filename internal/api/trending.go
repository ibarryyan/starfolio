package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"starfolio/internal/ai"
	"starfolio/internal/store"
	"starfolio/internal/trending"

	"github.com/google/go-github/v61/github"
)

// repoNamespace guards the star endpoint: only a plain owner/name may reach
// the GitHub API, so a crafted value can never steer the request elsewhere.
var repoNamespace = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// scopeCacheTTL keeps the OAuth-scope probe to at most one extra GitHub call
// per user per ten minutes; the answer never changes within one session.
const scopeCacheTTL = 10 * time.Minute

type scopeEntry struct {
	at     time.Time
	scopes []string
	known  bool
}

// trendingResponse is what the SPA renders in the leaderboard dialog.
type trendingResponse struct {
	Period    string         `json:"period"`
	Items     []trendingRepo `json:"items"`
	FetchedAt time.Time      `json:"fetched_at"`
	CanStar   bool           `json:"can_star"`
	ScopeHint string         `json:"scope_hint,omitempty"`
}

// trendingRepo is a trending row plus whether the repo already sits in this
// user's library.
type trendingRepo struct {
	Rank          int    `json:"rank"`
	FullName      string `json:"full_name"`
	Owner         string `json:"owner"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	Language      string `json:"language"`
	LanguageColor string `json:"language_color"`
	Stars         int    `json:"stars"`
	Gained        int    `json:"gained"`
	HTMLURL       string `json:"html_url"`
	InLibrary     bool   `json:"in_library"`
}

// listTrending serves the daily / weekly / monthly leaderboard.
func (s *Server) listTrending(w http.ResponseWriter, r *http.Request) {
	period, okPeriod := trending.ValidPeriod(r.URL.Query().Get("period"))
	if !okPeriod {
		fail(w, http.StatusBadRequest, "period 只能是 daily / weekly / monthly")
		return
	}
	limit := intParam(r.URL.Query().Get("limit"), 10)
	if limit < 1 || limit > 25 {
		limit = 10
	}

	repos, err := s.Trending.Fetch(r.Context(), period, limit)
	if err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadGateway, "读取 GitHub Trending 失败："+err.Error())
		return
	}

	sess := sessionFrom(r)
	names := make([]string, 0, len(repos))
	for _, repo := range repos {
		names = append(names, repo.FullName)
	}
	// A local lookup is free and avoids ten GitHub calls: a row missing from
	// the result simply reads as "not in your library yet".
	inLibrary, err := s.Store.InLibrary(sess.User.ID, names)
	if err != nil {
		s.internalErr(w, r, "查询已 Star 状态失败", err)
		return
	}

	items := make([]trendingRepo, 0, len(repos))
	for _, repo := range repos {
		items = append(items, trendingRepo{
			Rank: repo.Rank, FullName: repo.FullName, Owner: repo.Owner, Name: repo.Name,
			Description: repo.Description, Language: repo.Language,
			LanguageColor: repo.LanguageColor, Stars: repo.Stars, Gained: repo.Gained,
			HTMLURL: repo.HTMLURL, InLibrary: inLibrary[repo.FullName],
		})
	}

	canStar, scopes, known := s.canStar(r, sess.Token)
	out := trendingResponse{
		Period: string(period), Items: items,
		FetchedAt: time.Now(), CanStar: canStar,
	}
	if known && !canStar {
		out.ScopeHint = "当前 GitHub 授权缺少 public_repo 范围，无法直接加星。请把 .env 中的 GITHUB_SCOPES 改成 “read:user public_repo” 并重新登录" +
			scopeNote(scopes) + "。也可以直接点击仓库名到 GitHub 上手动 Star。"
	}
	ok(w, out)
}

// toggleStar stars or unstars one repository for the logged-in user.
func (s *Server) toggleStar(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FullName string `json:"full_name"`
		Starred  *bool  `json:"starred"`
	}
	if err := bindJSON(r, &body); err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadRequest, "invalid json body")
		return
	}
	full := strings.TrimSpace(body.FullName)
	if !repoNamespace.MatchString(full) || len(full) > 200 {
		fail(w, http.StatusBadRequest, "full_name 必须是 owner/repo 形式")
		return
	}
	if body.Starred == nil {
		fail(w, http.StatusBadRequest, "缺少 starred 参数")
		return
	}
	owner, name, _ := strings.Cut(full, "/")

	if err := s.GH.SetStar(r.Context(), sessionFrom(r).Token, owner, name, *body.Starred); err != nil {
		if msg, code, actionable := starError(err); actionable {
			recordErr(r, err)
			fail(w, code, msg)
			return
		}
		recordErr(r, err)
		fail(w, http.StatusBadGateway, "调用 GitHub 失败："+err.Error())
		return
	}

	// Mirror the change locally so the leaderboard and the library agree right
	// away; a repo not yet in the library is picked up by the next sync.
	if err := s.Store.SetRepoStarredByFullName(sessionFrom(r).User.ID, full, *body.Starred); err != nil {
		s.Log.Warn("mirror star state failed", "repo", full, "err", err)
	}
	ok(w, map[string]any{"full_name": full, "starred": *body.Starred})
}

// trendingSummary returns the AI intro for a repository that appears on the
// leaderboard. Trending rows are not necessarily starred by the viewer, so the
// text is cached by repository name and shared across users: one generation
// serves everyone, and a later hover on the library card is instant.
func (s *Server) trendingSummary(w http.ResponseWriter, r *http.Request) {
	if !s.AI.Enabled() {
		fail(w, http.StatusServiceUnavailable, aiDisabledMessage)
		return
	}
	var body struct {
		FullName    string `json:"full_name"`
		Description string `json:"description"`
		Language    string `json:"language"`
		Stars       int    `json:"stars"`
		Refresh     bool   `json:"refresh"`
	}
	if err := bindJSON(r, &body); err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadRequest, "invalid json body")
		return
	}
	// The page description is only prompt material, so it is clipped here
	// rather than trusted: an oversized or instruction-shaped blob must not
	// blow up the request.
	body.Description = clipRunes(strings.TrimSpace(body.Description), 400)
	full := strings.TrimSpace(body.FullName)
	if !repoNamespace.MatchString(full) || len(full) > 200 {
		fail(w, http.StatusBadRequest, "full_name 必须是 owner/repo 形式")
		return
	}
	sess := sessionFrom(r)

	// A library row (starred by this user) already has its own cache slot.
	var libraryRepo *store.Repository
	if repo, err := s.Store.GetRepoByFullName(sess.User.ID, full); err == nil {
		libraryRepo = repo
		if !body.Refresh {
			if sum, at, hit := cachedSummary(repo); hit {
				ok(w, map[string]any{"summary": sum, "cached": true, "generated_at": at})
				return
			}
		}
	}

	// Shared cache: whoever hovered this repository first paid for the model.
	if !body.Refresh {
		if raw, at, err := s.Store.GetSharedSummary(full); err == nil {
			if sum, valid := decodeSummary(raw); valid {
				s.adoptSharedSummary(sess.User.ID, full, raw)
				ok(w, map[string]any{"summary": sum, "cached": true, "generated_at": at})
				return
			}
		}
	}

	unlock := s.lockSummary(full)
	defer unlock()

	// Another request may have finished while this one waited for the lock.
	if !body.Refresh {
		if raw, at, err := s.Store.GetSharedSummary(full); err == nil {
			if sum, valid := decodeSummary(raw); valid {
				s.adoptSharedSummary(sess.User.ID, full, raw)
				ok(w, map[string]any{"summary": sum, "cached": true, "generated_at": at})
				return
			}
		}
	}

	info := ai.RepoInfo{
		FullName: full,
		Language: body.Language,
		Stars:    body.Stars,
	}
	owner, name, _ := strings.Cut(full, "/")
	if libraryRepo != nil {
		info.Description = libraryRepo.Description
		info.Language = libraryRepo.Language
		info.Topics = libraryRepo.Topics
		info.Stars = libraryRepo.Stargazers
	} else {
		info.Description = body.Description
	}

	start := time.Now()
	readme, err := s.GH.Readme(r.Context(), sess.Token, owner, name)
	if err != nil {
		// Metadata alone still yields a usable intro; do not fail the hover.
		s.Log.Warn("trending summary: fetch readme failed", "repo", full, "err", err)
		readme = ""
	}

	sum, err := s.AI.Summarize(r.Context(), info, readme)
	if err != nil {
		recordErr(r, fmt.Errorf("trending summary %s: %w", full, err))
		fail(w, http.StatusBadGateway, "AI 解析失败："+err.Error())
		return
	}

	raw, _ := json.Marshal(sum)
	if err := s.Store.SaveSharedSummary(full, string(raw)); err != nil {
		s.Log.Warn("trending summary: shared cache write failed", "repo", full, "err", err)
	}
	s.adoptSharedSummary(sess.User.ID, full, string(raw))
	s.Log.Info("trending summary ok",
		"repo", full,
		"readme_chars", len(readme),
		"ms", time.Since(start).Milliseconds())
	ok(w, map[string]any{"summary": sum, "cached": false})
}

// adoptSharedSummary copies a shared result into the user's library row, if
// one exists, so the repository card hover hits a warm cache.
func (s *Server) adoptSharedSummary(userID uint, fullName, raw string) {
	if err := s.Store.CopySummaryToLibrary(userID, fullName, raw); err != nil {
		s.Log.Warn("summary: library cache fill failed", "repo", fullName, "err", err)
	}
}

// clipRunes trims free text to max runes without splitting a character.
func clipRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max])
}

// starError turns the actionable GitHub failures into a client-facing message
// and the status code it should carry. Anything else stays a generic 502.
func starError(err error) (string, int, bool) {
	var respErr *github.ErrorResponse
	if !errors.As(err, &respErr) || respErr.Response == nil {
		return "", 0, false
	}
	switch respErr.Response.StatusCode {
	case http.StatusUnauthorized:
		// The stored token no longer works: the fix is a fresh login.
		return "GitHub 授权已失效，请退出后重新登录", http.StatusUnauthorized, true
	case http.StatusForbidden:
		if strings.Contains(strings.ToLower(respErr.Message), "rate limit") {
			return "GitHub API 调用额度已用尽，请稍后再试", http.StatusForbidden, true
		}
		return "GitHub 拒绝了该操作：当前授权缺少 public_repo 范围。请把 .env 中的 GITHUB_SCOPES 改成 “read:user public_repo” 后重新登录", http.StatusForbidden, true
	case http.StatusNotFound:
		return "仓库不存在，或已转为私有 / 被删除", http.StatusNotFound, true
	default:
		return "", 0, false
	}
}

// canStar reports whether the session token may write stars, plus the scopes
// it actually carries and whether the answer is definite.
func (s *Server) canStar(r *http.Request, token string) (bool, []string, bool) {
	if cached, hit := s.scopeCache.Load(token); hit {
		e := cached.(scopeEntry)
		if time.Since(e.at) < scopeCacheTTL {
			return e.scopes != nil && hasWriteScope(e.scopes), e.scopes, e.known
		}
	}
	scopes, err := s.GH.Scopes(r.Context(), token)
	if err != nil {
		// Treat unknown as permitted: the button stays enabled, and if it really
		// is a scope problem the error message from GitHub explains it.
		return true, nil, false
	}
	s.scopeCache.Store(token, scopeEntry{at: time.Now(), scopes: scopes, known: true})
	return hasWriteScope(scopes), scopes, true
}

func hasWriteScope(scopes []string) bool {
	for _, sc := range scopes {
		if sc == "public_repo" || sc == "repo" {
			return true
		}
	}
	return false
}

func scopeNote(scopes []string) string {
	if len(scopes) == 0 {
		return "（当前授权未携带任何写权限范围）"
	}
	return "（当前范围：" + strings.Join(scopes, ", ") + "）"
}
