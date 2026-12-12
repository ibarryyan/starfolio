package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"starfolio/internal/store"

	"gorm.io/gorm"
)

// importMaxBody is the request cap for the import routes. The regular JSON
// helper caps at 1MB, which a few hundred repositories exceed: a library of
// 1000 repos with notes and tags is roughly 1.2MB of JSON. 10MB comfortably
// covers MaxImportRepos without letting an arbitrary upload exhaust memory.
const importMaxBody = 10 << 20

// exportRepos streams the whole library as a shareable .starfolio.json.
//
// The response is a file, not a {data} envelope: the browser saves it straight
// to disk, and a curl user can pipe it somewhere else. Everything else in the
// API keeps the envelope, so this handler writes its own headers.
func (s *Server) exportRepos(w http.ResponseWriter, r *http.Request) {
	sc := sessionFrom(r)
	bundle, err := s.Store.ExportBundle(sc.User.ID, sc.User.Login, sc.User.Name)
	if err != nil {
		s.internalErr(w, r, "导出失败", err)
		return
	}

	// omitNotes lets someone share the list without publishing the private
	// annotations they wrote for themselves.
	if r.URL.Query().Get("notes") == "0" {
		for i := range bundle.Repos {
			bundle.Repos[i].Note = ""
		}
	}

	filename := fmt.Sprintf("starfolio-%s-%s.json", sc.User.Login, time.Now().Format("2006-01-02"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ") // a shared file people may open in an editor
	_ = enc.Encode(bundle)

	s.Log.Info("export repos ok",
		"user", sc.User.Login, "repos", len(bundle.Repos), "tags", len(bundle.Tags),
		"notes", r.URL.Query().Get("notes") != "0")
}

// importPayloadRequest is the shape both preview and import accept: the parsed
// document, so what the user confirmed is exactly what gets written.
type importPayloadRequest struct {
	Payload *store.Bundle `json:"payload"`
	Note    string        `json:"note"`
}

// bindImportJSON reads a body against the import cap instead of the 1MB default.
func bindImportJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, importMaxBody))
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

// importError maps validation failures onto 400s with a readable message.
func importError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, store.ErrImportFormat), errors.Is(err, store.ErrImportVersion):
		fail(w, http.StatusBadRequest, err.Error())
		return true
	}
	// Anything else is either a size violation (wrapped fmt error) or a genuine
	// server fault; the caller distinguishes them by checking the message.
	if strings.Contains(err.Error(), "超过单次导入上限") {
		fail(w, http.StatusBadRequest, err.Error())
		return true
	}
	return false
}

// previewImport reports what would change, without writing anything. It is a
// separate round trip on purpose: importing someone else's file blind, into a
// library that cannot undo per-row deletes, is how users lose their own work.
func (s *Server) previewImport(w http.ResponseWriter, r *http.Request) {
	var body importPayloadRequest
	if err := bindImportJSON(r, &body); err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadRequest, "文件内容无法解析："+err.Error())
		return
	}
	if body.Payload == nil {
		fail(w, http.StatusBadRequest, "缺少 payload 字段")
		return
	}
	preview, err := s.Store.PreviewImport(sessionFrom(r).User.ID, body.Payload)
	if err != nil {
		recordErr(r, err)
		if importError(w, err) {
			return
		}
		s.internalErr(w, r, "解析导入文件失败", err)
		return
	}
	ok(w, preview)
}

// importRepos writes a confirmed import and records the batch.
func (s *Server) importRepos(w http.ResponseWriter, r *http.Request) {
	sc := sessionFrom(r)
	mu := syncLock(sc.User.ID)
	if !mu.TryLock() {
		fail(w, http.StatusConflict, "同步或导入正在进行中，请稍候")
		return
	}
	defer mu.Unlock()

	var body importPayloadRequest
	if err := bindImportJSON(r, &body); err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadRequest, "文件内容无法解析："+err.Error())
		return
	}
	if body.Payload == nil {
		fail(w, http.StatusBadRequest, "缺少 payload 字段")
		return
	}

	start := time.Now()
	note := strings.TrimSpace(body.Note)
	if len([]rune(note)) > 200 {
		note = string([]rune(note)[:200])
	}
	result, err := s.Store.ApplyImport(sc.User.ID, body.Payload, note)
	if err != nil {
		recordErr(r, err)
		if importError(w, err) {
			return
		}
		s.internalErr(w, r, "导入失败", err)
		return
	}
	s.Log.Info("import repos ok",
		"user", sc.User.Login, "batch", result.BatchKey,
		"new", result.New, "skipped", result.Skipped,
		"tags_created", result.TagsCreated, "tags_reused", result.TagsReused,
		"ms", time.Since(start).Milliseconds())
	ok(w, result)
}

// listImportBatches backs the "imported" section of the sidebar.
func (s *Server) listImportBatches(w http.ResponseWriter, r *http.Request) {
	userID := sessionFrom(r).User.ID
	batches, err := s.Store.ListImportBatches(userID)
	if err != nil {
		s.internalErr(w, r, "读取导入记录失败", err)
		return
	}
	// Remaining rows per batch keep the undo button honest: a batch whose rows
	// were all later starred for real has nothing left to remove.
	var out []map[string]any = make([]map[string]any, 0, len(batches))
	for _, b := range batches {
		remaining, err := s.Store.CountBatchRepos(userID, b.BatchKey)
		if err != nil {
			s.internalErr(w, r, "读取导入记录失败", err)
			return
		}
		out = append(out, map[string]any{
			"batch_key": b.BatchKey, "source_login": b.SourceLogin,
			"exported_at": b.ExportedAt, "note": b.Note,
			"new_count": b.NewCount, "skipped_count": b.SkippedCount,
			"tag_count": b.TagCount, "created_at": b.CreatedAt,
			"remaining": remaining,
		})
	}
	ok(w, map[string]any{"items": out})
}

// deleteImportBatch undoes one whole import.
func (s *Server) deleteImportBatch(w http.ResponseWriter, r *http.Request) {
	batchKey := strings.TrimSpace(r.PathValue("batch"))
	if batchKey == "" {
		fail(w, http.StatusBadRequest, "缺少批次标识")
		return
	}
	userID := sessionFrom(r).User.ID
	removed, err := s.Store.DeleteImportBatch(userID, batchKey)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			fail(w, http.StatusNotFound, "导入记录不存在")
			return
		}
		s.internalErr(w, r, "撤销导入失败", err)
		return
	}
	s.Log.Info("undo import ok",
		"user", sessionFrom(r).User.Login, "batch", batchKey, "removed", removed)
	ok(w, map[string]any{"removed": removed})
}
