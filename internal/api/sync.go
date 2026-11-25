package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"starfolio/internal/store"
)

// Auto-sync bounds. The UI exposes presets inside this range; the API accepts
// any value in it so a curl user is not restricted to the presets.
const (
	minSyncInterval = 60    // one minute
	maxSyncInterval = 86400 // one day
	syncScanEvery   = 15    // how often the scheduler looks for due users
)

// syncResponse is the shape the SPA renders for the auto-sync switch.
type syncResponse struct {
	Enabled         bool       `json:"enabled"`
	IntervalSeconds int        `json:"interval_seconds"`
	NextRunAt       *time.Time `json:"next_run_at"`
	LastRunAt       *time.Time `json:"last_run_at"`
	LastTrigger     string     `json:"last_trigger"`
	LastStatus      string     `json:"last_status"`
	LastMessage     string     `json:"last_message"`
	LastCreated     int        `json:"last_created"`
	LastUpdated     int        `json:"last_updated"`
	LastUnstarred   int        `json:"last_unstarred"`
	LastTotal       int        `json:"last_total"`
}

func (s *Server) syncSettingsResponse(userID uint) (syncResponse, error) {
	st, err := s.Store.SyncSetting(userID)
	if err != nil {
		return syncResponse{}, err
	}
	out := syncResponse{
		Enabled:         st.Enabled,
		IntervalSeconds: st.IntervalSeconds,
		LastRunAt:       st.LastRunAt,
		LastTrigger:     st.LastTrigger,
		LastStatus:      st.LastStatus,
		LastMessage:     st.LastMessage,
		LastCreated:     st.LastCreated,
		LastUpdated:     st.LastUpdated,
		LastUnstarred:   st.LastUnstarred,
		LastTotal:       st.LastTotal,
	}
	// next_run_at is a hint for the countdown, so it must never be in the past:
	// lowering the interval below the time already elapsed would otherwise show
	// a deadline that already expired.
	now := time.Now()
	if st.Enabled {
		next := now
		if st.LastRunAt != nil {
			next = st.LastRunAt.Add(time.Duration(st.IntervalSeconds) * time.Second)
			if next.Before(now) {
				next = now
			}
		}
		out.NextRunAt = &next
	}
	return out, nil
}

// getSyncSettings backs the switch in the header.
func (s *Server) getSyncSettings(w http.ResponseWriter, r *http.Request) {
	out, err := s.syncSettingsResponse(sessionFrom(r).User.ID)
	if err != nil {
		s.internalErr(w, r, "读取自动同步设置失败", err)
		return
	}
	ok(w, out)
}

// putSyncSettings toggles auto-sync and picks the interval.
func (s *Server) putSyncSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled         *bool `json:"enabled"`
		IntervalSeconds *int  `json:"interval_seconds"`
	}
	if err := bindJSON(r, &body); err != nil {
		recordErr(r, err)
		fail(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if body.Enabled == nil && body.IntervalSeconds == nil {
		fail(w, http.StatusBadRequest, "至少需要提供 enabled 或 interval_seconds")
		return
	}

	userID := sessionFrom(r).User.ID
	st, err := s.Store.SyncSetting(userID)
	if err != nil {
		s.internalErr(w, r, "读取自动同步设置失败", err)
		return
	}
	if body.Enabled != nil {
		st.Enabled = *body.Enabled
	}
	if body.IntervalSeconds != nil {
		if *body.IntervalSeconds < minSyncInterval || *body.IntervalSeconds > maxSyncInterval {
			fail(w, http.StatusBadRequest,
				fmt.Sprintf("interval_seconds 必须在 %d 到 %d 秒之间", minSyncInterval, maxSyncInterval))
			return
		}
		st.IntervalSeconds = *body.IntervalSeconds
	}
	if err := s.Store.SaveSyncConfig(userID, st.Enabled, st.IntervalSeconds); err != nil {
		s.internalErr(w, r, "保存自动同步设置失败", err)
		return
	}
	s.Log.Info("auto sync settings",
		"user", sessionFrom(r).User.Login, "enabled", st.Enabled, "interval_s", st.IntervalSeconds)

	out, err := s.syncSettingsResponse(userID)
	if err != nil {
		s.internalErr(w, r, "读取自动同步设置失败", err)
		return
	}
	ok(w, out)
}

// --- the sync run itself ----------------------------------------------------

// perUserLock serializes GitHub pulls for one account so a scheduler tick and a
// manual click never write the same rows concurrently.
var syncLocks sync.Map // user ID -> *sync.Mutex

func syncLock(userID uint) *sync.Mutex {
	if v, ok := syncLocks.Load(userID); ok {
		return v.(*sync.Mutex)
	}
	v, _ := syncLocks.LoadOrStore(userID, &sync.Mutex{})
	return v.(*sync.Mutex)
}

// pullAndStore is the shared body of the manual and automatic sync: fetch all
// stars from GitHub, then merge them without touching user-owned fields.
func (s *Server) pullAndStore(ctx context.Context, login, token string, userID uint) (store.SyncResult, error) {
	stars, err := s.GH.Starred(ctx, token, login)
	if err != nil {
		return store.SyncResult{}, fmt.Errorf("fetch github stars: %w", err)
	}
	repos := make([]store.Repository, 0, len(stars))
	for _, gh := range stars {
		repos = append(repos, store.Repository{
			GithubID: gh.GithubID, FullName: gh.FullName, Name: gh.Name, Owner: gh.Owner,
			Description: gh.Description, HTMLURL: gh.HTMLURL, Homepage: gh.Homepage,
			Language: gh.Language, Topics: gh.Topics,
			Stargazers: gh.Stargazers, Forks: gh.Forks, OpenIssues: gh.OpenIssues,
			IsFork: gh.IsFork, Archived: gh.Archived,
			PushedAt: gh.PushedAt, StarredAt: gh.StarredAt,
		})
	}
	return s.Store.SyncRepos(userID, repos)
}

// recordSync stores the last-run outcome next to the switch, so the UI can show
// "auto · 30s ago" without a second request.
func (s *Server) recordSync(userID uint, trigger string, result store.SyncResult, runErr error) {
	st, err := s.Store.SyncSetting(userID)
	if err != nil {
		s.Log.Warn("load sync setting for bookkeeping", "err", err)
		return
	}
	now := time.Now()
	st.LastRunAt = &now
	st.LastTrigger = trigger
	st.LastCreated, st.LastUpdated = result.Created, result.Updated
	st.LastUnstarred, st.LastTotal = result.Unstarred, result.Total
	if runErr != nil {
		st.LastStatus = "error"
		st.LastMessage = runErr.Error()
	} else {
		st.LastStatus = "ok"
		st.LastMessage = ""
	}
	if err := s.Store.RecordSyncRun(st); err != nil {
		s.Log.Warn("save sync result", "err", err)
	}
}

// runAutoSync performs one scheduled run for a user, borrowing the token from
// their newest live session. It never disables the switch on failure: a stale
// GitHub token should surface as an error badge, not silently stop the feature.
func (s *Server) runAutoSync(ctx context.Context, st store.SyncSetting) {
	mu := syncLock(st.UserID)
	if !mu.TryLock() {
		return // a manual sync is already writing these rows
	}
	defer mu.Unlock()

	sess, err := s.Store.LatestLiveSession(st.UserID)
	if err != nil {
		s.recordSync(st.UserID, "auto", store.SyncResult{}, errors.New("登录会话已过期，重新登录后才能自动同步"))
		return
	}
	user, err := s.Store.GetUser(st.UserID)
	if err != nil {
		s.recordSync(st.UserID, "auto", store.SyncResult{}, err)
		return
	}
	token, err := s.Box.Open(sess.Token)
	if err != nil {
		s.recordSync(st.UserID, "auto", store.SyncResult{}, errors.New("登录会话已过期，重新登录后才能自动同步"))
		return
	}

	// Cap a scheduled run so a slow GitHub response cannot block the ticker.
	runCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	start := time.Now()
	result, err := s.pullAndStore(runCtx, user.Login, token, st.UserID)
	if err != nil {
		s.recordSync(st.UserID, "auto", store.SyncResult{}, err)
		s.Log.Warn("auto sync failed", "user", user.Login, "err", err)
		return
	}
	s.recordSync(st.UserID, "auto", result, nil)
	s.Log.Info("auto sync ok",
		"user", user.Login, "created", result.Created, "updated", result.Updated,
		"unstarred", result.Unstarred, "total", result.Total,
		"ms", time.Since(start).Milliseconds())
}

// StartAutoSync runs the scheduler in the background until ctx is cancelled.
// One ticker for the whole instance: the due check is per row, and a tick only
// touches users whose own interval has elapsed.
func (s *Server) StartAutoSync(ctx context.Context) {
	s.Log.Info("auto sync scheduler started", "scan_every", syncScanEvery*time.Second)
	go func() {
		ticker := time.NewTicker(syncScanEvery * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				due, err := s.Store.DueSyncSettings(now)
				if err != nil {
					s.Log.Warn("scan due auto syncs", "err", err)
					continue
				}
				for _, st := range due {
					// Each run is independent; a slow one must not delay the rest.
					go s.runAutoSync(ctx, st)
				}
			}
		}
	}()
}

// --- manual sync ------------------------------------------------------------

// syncRepos pulls all stars of the logged-in account and merges them locally.
func (s *Server) syncRepos(w http.ResponseWriter, r *http.Request) {
	sc := sessionFrom(r)
	mu := syncLock(sc.User.ID)
	if !mu.TryLock() {
		fail(w, http.StatusConflict, "同步正在进行中，请稍候")
		return
	}
	defer mu.Unlock()

	start := time.Now()
	result, err := s.pullAndStore(r.Context(), sc.User.Login, sc.Token, sc.User.ID)
	if err != nil {
		recordErr(r, err)
		s.recordSync(sc.User.ID, "manual", store.SyncResult{}, err)
		fail(w, http.StatusBadGateway, "拉取 GitHub Stars 失败："+err.Error())
		return
	}
	s.recordSync(sc.User.ID, "manual", result, nil)
	s.Log.Info("sync stars ok",
		"user", sc.User.Login,
		"fetched", result.Total,
		"created", result.Created,
		"updated", result.Updated,
		"unstarred", result.Unstarred,
		"total", result.Total,
		"ms", time.Since(start).Milliseconds())
	ok(w, result)
}
