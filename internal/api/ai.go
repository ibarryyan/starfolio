package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"starfolio/internal/ai"
	"starfolio/internal/store"
)

const (
	// classifyBatchSize keeps each model call small and fast.
	classifyBatchSize = 20
	// classifyMaxPerRun bounds one click. Users can click again to continue;
	// this keeps a single request comfortably inside the HTTP write timeout.
	classifyMaxPerRun = 120
)

// repoSummary returns the cached AI intro for a repository, generating it from
// the README on first use. Results are persisted, so only the first hover pays
// the model latency.
func (s *Server) repoSummary(w http.ResponseWriter, r *http.Request) {
	sc := sessionFrom(r)
	id, err := pathID(r, "id")
	if err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.AI.Enabled() {
		fail(w, http.StatusServiceUnavailable, aiDisabledMessage)
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1"

	repo, err := s.Store.GetRepo(sc.User.ID, id)
	if err != nil {
		fail(w, http.StatusNotFound, "仓库不存在")
		return
	}
	if !refresh {
		if sum, at, hit := cachedSummary(repo); hit {
			ok(w, map[string]any{"summary": sum, "cached": true, "generated_at": at})
			return
		}
		// The same repository may already have been summarized from the
		// trending board, where the text lives in a shared cache slot.
		if raw, at, err := s.Store.GetSharedSummary(repo.FullName); err == nil {
			if sum, valid := decodeSummary(raw); valid {
				if err := s.Store.SaveRepoSummary(sc.User.ID, repo.ID, raw); err != nil {
					s.Log.Warn("summary: adopt shared failed", "repo", repo.FullName, "err", err)
				}
				ok(w, map[string]any{"summary": sum, "cached": true, "generated_at": at})
				return
			}
		}
	}

	unlock := s.lockSummary(repo.FullName)
	defer unlock()

	// While waiting for the lock another request may have finished the job.
	if !refresh {
		if fresh, err := s.Store.GetRepo(sc.User.ID, id); err == nil {
			if sum, at, hit := cachedSummary(fresh); hit {
				ok(w, map[string]any{"summary": sum, "cached": true, "generated_at": at})
				return
			}
			repo = fresh
		}
	}

	readme, err := s.GH.Readme(r.Context(), sc.Token, repo.Owner, repo.Name)
	if err != nil {
		// A missing or unreadable README is not fatal: metadata can still
		// produce a useful intro.
		s.Log.Warn("ai summary: fetch readme failed", "repo", repo.FullName, "err", err)
		readme = ""
	}

	start := time.Now()
	sum, err := s.AI.Summarize(r.Context(), ai.RepoInfo{
		FullName:    repo.FullName,
		Description: repo.Description,
		Language:    repo.Language,
		Topics:      repo.Topics,
		Stars:       repo.Stargazers,
	}, readme)
	if err != nil {
		recordErr(r, fmt.Errorf("ai summary %s: %w", repo.FullName, err))
		fail(w, http.StatusBadGateway, "AI 解析失败："+err.Error())
		return
	}

	raw, _ := json.Marshal(sum)
	if err := s.Store.SaveRepoSummary(sc.User.ID, repo.ID, string(raw)); err != nil {
		s.Log.Warn("ai summary: cache write failed", "repo", repo.FullName, "err", err)
	}
	// Publish it to the shared slot too: the trending board shows the same
	// repository and would otherwise pay for a second generation.
	if err := s.Store.SaveSharedSummary(repo.FullName, string(raw)); err != nil {
		s.Log.Warn("ai summary: shared cache write failed", "repo", repo.FullName, "err", err)
	}
	s.Log.Info("ai summary ok",
		"repo", repo.FullName,
		"readme_chars", len(readme),
		"ms", time.Since(start).Milliseconds())
	ok(w, map[string]any{"summary": sum, "cached": false})
}

// classifyRepos files repositories into the fixed category set. It is button
// driven on purpose: never automatically invoked by listing or syncing.
func (s *Server) classifyRepos(w http.ResponseWriter, r *http.Request) {
	sc := sessionFrom(r)
	if !s.AI.Enabled() {
		fail(w, http.StatusServiceUnavailable, aiDisabledMessage)
		return
	}
	var body struct {
		All bool `json:"all"` // true re-classifies already tagged repos
	}
	_ = bindJSON(r, &body) // an empty body means "classify the unlabeled ones"

	repos, err := s.Store.ReposForClassification(sc.User.ID, !body.All, classifyMaxPerRun)
	if err != nil {
		s.internalErr(w, r, "读取仓库失败", err)
		return
	}
	if len(repos) == 0 {
		remaining, _ := s.Store.CountUncategorized(sc.User.ID)
		ok(w, map[string]any{"classified": 0, "scanned": 0, "remaining": remaining})
		return
	}

	classified := 0
	start := time.Now()
	for from := 0; from < len(repos); from += classifyBatchSize {
		to := from + classifyBatchSize
		if to > len(repos) {
			to = len(repos)
		}
		items := make([]ai.ClassifyItem, 0, to-from)
		for _, repo := range repos[from:to] {
			items = append(items, ai.ClassifyItem{
				ID:          repo.ID,
				FullName:    repo.FullName,
				Description: repo.Description,
				Language:    repo.Language,
				Topics:      repo.Topics,
			})
		}
		result, err := s.AI.Classify(r.Context(), items)
		if err != nil {
			recordErr(r, fmt.Errorf("ai classify: %w", err))
			if classified == 0 {
				fail(w, http.StatusBadGateway, "AI 分类失败："+err.Error())
				return
			}
			break // keep the batches that already succeeded
		}
		if err := s.Store.SaveRepoCategories(sc.User.ID, result); err != nil {
			s.internalErr(w, r, "保存分类失败", err)
			return
		}
		classified += len(result)
	}

	remaining, _ := s.Store.CountUncategorized(sc.User.ID)
	s.Log.Info("ai classify ok",
		"user", sc.User.Login,
		"classified", classified,
		"remaining", remaining,
		"ms", time.Since(start).Milliseconds())
	ok(w, map[string]any{
		"classified": classified,
		"scanned":    len(repos),
		"remaining":  remaining,
	})
}

// listCategories exposes the closed category set plus per-category counts, so
// the sidebar and the classify button always agree with the backend.
func (s *Server) listCategories(w http.ResponseWriter, r *http.Request) {
	userID := sessionFrom(r).User.ID
	counts, err := s.Store.CategoryCounts(userID)
	if err != nil {
		s.internalErr(w, r, "查询分类失败", err)
		return
	}
	out := make([]map[string]any, 0, len(ai.Categories))
	var classified int64
	for _, c := range ai.Categories {
		n := counts[c.Slug]
		classified += n
		out = append(out, map[string]any{"slug": c.Slug, "name": c.Name, "count": n})
	}
	remaining, _ := s.Store.CountUncategorized(userID)
	total, _ := s.Store.CountRepos(userID)
	// unstarred rides along because this is the SPA's single facets call: the
	// sidebar needs it to label the purge button and to grey it out at zero.
	unstarred, _ := s.Store.CountUnstarred(userID)
	// Counts for the "来源" block: the import block only renders when there is
	// at least one batch, and the imported row count tells the user how much of
	// their library arrived that way.
	imported, _ := s.Store.CountReposBySource(userID, store.SourceImport)
	batches, _ := s.Store.CountImportBatches(userID)
	ok(w, map[string]any{
		"categories":     out,
		"classified":     classified,
		"remaining":      remaining,
		"total":          total,
		"unstarred":      unstarred,
		"imported":       imported,
		"import_batches": batches,
		"ai_configured":  s.AI.Enabled(),
	})
}

const aiDisabledMessage = "AI 尚未配置：请在 .env 中填写 DEEPSEEK_API_KEY 后重启服务"

// cachedSummary parses the persisted summary JSON. Invalid or empty caches are
// treated as a miss so they can be regenerated.
func cachedSummary(repo *store.Repository) (*ai.Summary, *time.Time, bool) {
	if repo.AISummary == "" {
		return nil, nil, false
	}
	if sum, ok := decodeSummary(repo.AISummary); ok {
		return sum, repo.AISummaryAt, true
	}
	return nil, nil, false
}

// decodeSummary turns stored summary JSON into a payload, rejecting anything
// without actual text so a half-written cache never renders as blank.
func decodeSummary(raw string) (*ai.Summary, bool) {
	if strings.TrimSpace(raw) == "" {
		return nil, false
	}
	var sum ai.Summary
	if err := json.Unmarshal([]byte(raw), &sum); err != nil {
		return nil, false
	}
	if sum.Tagline == "" && sum.Summary == "" {
		return nil, false
	}
	return &sum, true
}

// lockSummary serializes generation for one repository. The key may be a
// library row ID or a full name, so both code paths land on the same mutex
// when they refer to the same repository. Locks live for the process
// lifetime: the map is bounded by the number of repositories touched.
func (s *Server) lockSummary(key any) func() {
	v, _ := s.summaryLocks.LoadOrStore(key, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}
