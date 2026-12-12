package api

import (
	"errors"
	"net/http"
	"strconv"

	"starfolio/internal/ai"
	"starfolio/internal/store"

	"gorm.io/gorm"
)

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
		Category: q.Get("category"), Source: q.Get("source"), Batch: q.Get("batch"),
		Sort: q.Get("sort"), Page: page, PageSize: size,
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

// starMap feeds the optional 3D view: one flat node list for the whole library,
// honouring the same filters as the list so the scene always explains itself.
func (s *Server) starMap(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.RepoFilter{
		Q: q.Get("q"), Language: q.Get("language"), Starred: q.Get("starred"),
		Category: q.Get("category"), Source: q.Get("source"), Batch: q.Get("batch"),
		TagID: uint(intParam(q.Get("tag_id"), 0)),
	}
	nodes, err := s.Store.StarMap(sessionFrom(r).User.ID, f, starMapLimit)
	if err != nil {
		s.internalErr(w, r, "查询星图失败", err)
		return
	}
	ok(w, map[string]any{"nodes": nodes, "limit": starMapLimit})
}

// starMapLimit bounds the scene's payload. A library that hits it still renders
// — the extra rows would have been near-invisible dust.
const starMapLimit = 800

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

// purgeUnstarred implements "clear out everything I un-starred on GitHub". The
// count is returned so the caller can report exactly what went away.
func (s *Server) purgeUnstarred(w http.ResponseWriter, r *http.Request) {
	removed, err := s.Store.PurgeUnstarred(sessionFrom(r).User.ID)
	if err != nil {
		s.internalErr(w, r, "清理已取消 Star 失败", err)
		return
	}
	s.Log.Info("purge unstarred ok", "removed", removed, "user", sessionFrom(r).User.Login)
	ok(w, map[string]any{"removed": removed})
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
