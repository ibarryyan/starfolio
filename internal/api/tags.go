package api

import (
	"net/http"
	"strings"

	"starfolio/internal/store"
)

const defaultTagColor = "#38bdf8"

func (s *Server) listTags(w http.ResponseWriter, r *http.Request) {
	tags, err := s.Store.ListTags(sessionFrom(r).User.ID)
	if err != nil {
		s.internalErr(w, r, "查询标签失败", err)
		return
	}
	ok(w, map[string]any{"items": tags})
}

func (s *Server) createTag(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if err := bindJSON(r, &body); err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadRequest, "invalid json body")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || len([]rune(name)) > 30 {
		fail(w, http.StatusBadRequest, "标签名不能为空且不超过 30 个字符")
		return
	}
	if body.Color == "" {
		body.Color = defaultTagColor
	}
	tag := &store.Tag{UserID: sessionFrom(r).User.ID, Name: name, Color: body.Color}
	if err := s.Store.CreateTag(tag); err != nil {
		recordErr(r, err)
		fail(w, http.StatusConflict, "同名标签已存在")
		return
	}
	ok(w, tag)
}

func (s *Server) updateTag(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if err := bindJSON(r, &body); err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if err := s.Store.UpdateTag(sessionFrom(r).User.ID, id, strings.TrimSpace(body.Name), body.Color); err != nil {
		recordErr(r, err)
		fail(w, http.StatusConflict, "更新标签失败")
		return
	}
	ok(w, map[string]bool{"ok": true})
}

func (s *Server) deleteTag(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Store.DeleteTag(sessionFrom(r).User.ID, id); err != nil {
		recordErr(r, err)
		fail(w, http.StatusNotFound, "标签不存在")
		return
	}
	ok(w, map[string]bool{"ok": true})
}
