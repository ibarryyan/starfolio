package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"starfolio/internal/ai"
	"starfolio/internal/store"

	"gorm.io/gorm"
)

// syncRepos pulls all stars of the logged-in account and merges them locally.
func (s *Server) syncRepos(w http.ResponseWriter, r *http.Request) {
	sc := sessionFrom(r)
	start := time.Now()
	stars, err := s.GH.Starred(r.Context(), sc.Token, sc.User.Login)
	if err != nil {
		recordErr(r, fmt.Errorf("fetch github stars: %w", err))
		fail(w, http.StatusBadGateway, "拉取 GitHub Stars 失败："+err.Error())
		return
	}

	repos := make([]store.Repository, 0, len(stars))
	for _, st := range stars {
		repos = append(repos, store.Repository{
			GithubID: st.GithubID, FullName: st.FullName, Name: st.Name, Owner: st.Owner,
			Description: st.Description, HTMLURL: st.HTMLURL, Homepage: st.Homepage,
			Language: st.Language, Topics: st.Topics,
			Stargazers: st.Stargazers, Forks: st.Forks, OpenIssues: st.OpenIssues,
			IsFork: st.IsFork, Archived: st.Archived,
			PushedAt: st.PushedAt, StarredAt: st.StarredAt,
		})
	}
	result, err := s.Store.SyncRepos(sc.User.ID, repos)
	if err != nil {
		s.internalErr(w, r, "保存 Stars 失败", err)
		return
	}
	s.Log.Info("sync stars ok",
		"user", sc.User.Login,
		"fetched", len(stars),
		"created", result.Created,
		"updated", result.Updated,
		"unstarred", result.Unstarred,
		"total", result.Total,
		"ms", time.Since(start).Milliseconds())
	ok(w, result)
}

// listRepos is the search endpoint: keyword, language, tag, star status, sort.
func (s *Server) listRepos(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page := intParam(q.Get("page"), 1)
	if page < 1 {
		page = 1
	}
	size := intParam(q.Get("page_size"), 20)
	if size < 1 || size > 100 {
		size = 20
	}
	f := store.RepoFilter{
		Q: q.Get("q"), Language: q.Get("language"), Starred: q.Get("starred"),
		Category: q.Get("category"),
		Sort:     q.Get("sort"), Page: page, PageSize: size,
		TagID: uint(intParam(q.Get("tag_id"), 0)),
	}
	repos, total, err := s.Store.ListRepos(sessionFrom(r).User.ID, f)
	if err != nil {
		s.internalErr(w, r, "查询仓库失败", err)
		return
	}
	ok(w, map[string]any{
		"items": repos, "total": total, "page": page, "page_size": size,
	})
}

func (s *Server) listLanguages(w http.ResponseWriter, r *http.Request) {
	langs, err := s.Store.ListLanguages(sessionFrom(r).User.ID)
	if err != nil {
		s.internalErr(w, r, "查询语言失败", err)
		return
	}
	ok(w, map[string]any{"languages": langs})
}

func (s *Server) updateRepo(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	// Both fields are optional. Absent (null) leaves a field untouched; note
	// may be set to "", category must be "" or one of the closed slugs.
	var body struct {
		Note     *string `json:"note"`
		Category *string `json:"category"`
	}
	if err := bindJSON(r, &body); err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if body.Category != nil && *body.Category != "" && !ai.ValidCategory(*body.Category) {
		fail(w, http.StatusBadRequest, "未知的分类，请使用 GET /api/categories 返回的固定分类")
		return
	}
	if err := s.Store.UpdateRepoFields(sessionFrom(r).User.ID, id, body.Note, body.Category); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			recordErr(r, err)
			fail(w, http.StatusNotFound, "仓库不存在")
			return
		}
		s.internalErr(w, r, "更新失败", err)
		return
	}
	ok(w, map[string]bool{"ok": true})
}

func (s *Server) deleteRepo(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Store.DeleteRepo(sessionFrom(r).User.ID, id); err != nil {
		recordErr(r, err)
		fail(w, http.StatusNotFound, "仓库不存在")
		return
	}
	ok(w, map[string]bool{"ok": true})
}

func (s *Server) setRepoTags(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		TagIDs []uint `json:"tag_ids"`
	}
	if err := bindJSON(r, &body); err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if err := s.Store.SetRepoTags(sessionFrom(r).User.ID, id, body.TagIDs); err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadRequest, "设置标签失败："+err.Error())
		return
	}
	ok(w, map[string]bool{"ok": true})
}

func intParam(raw string, fallback int) int {
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}
