// Package api contains the HTTP layer: routes, middleware and handlers.
package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"sync"

	"starfolio/internal/ai"
	"starfolio/internal/config"
	"starfolio/internal/ghclient"
	"starfolio/internal/secretbox"
	"starfolio/internal/store"
	"starfolio/internal/trending"
)

// Server holds the few dependencies every handler needs.
type Server struct {
	Cfg   config.Config
	Store *store.Store
	GH    *ghclient.Client
	AI    *ai.Client
	Box   *secretbox.Box
	Log   *slog.Logger
	// Trending serves GitHub's leaderboard from a shared, time-limited cache.
	Trending *trending.Client

	// summaryLocks deduplicates concurrent summary generation per repository,
	// so a rapid hover does not bill the model twice.
	summaryLocks sync.Map // repo full name -> *sync.Mutex

	// scopeCache memoizes the token's OAuth scopes so the star button's
	// capability check costs one extra GitHub call per session at most.
	scopeCache sync.Map // token -> scopeEntry
}

func New(cfg config.Config, st *store.Store, gh *ghclient.Client, aiClient *ai.Client, box *secretbox.Box, log *slog.Logger) *Server {
	return &Server{
		Cfg: cfg, Store: st, GH: gh, AI: aiClient, Box: box, Log: log,
		Trending: trending.New(),
	}
}

// Handler builds the whole router. Go 1.22 ServeMux patterns make an external
// router unnecessary: method + path + {wildcard} are all supported.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Public
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/config", s.appConfig)
	mux.HandleFunc("GET /api/auth/login", s.login)
	mux.HandleFunc("GET /api/auth/callback", s.callback)

	// Requires a session
	mux.Handle("GET /api/me", s.requireUser(s.me))
	mux.Handle("POST /api/auth/logout", s.requireUser(s.logout))
	mux.Handle("POST /api/repositories/sync", s.requireUser(s.syncRepos))
	mux.Handle("GET /api/sync/settings", s.requireUser(s.getSyncSettings))
	mux.Handle("PUT /api/sync/settings", s.requireUser(s.putSyncSettings))
	mux.Handle("GET /api/repositories", s.requireUser(s.listRepos))
	mux.Handle("GET /api/repositories/export", s.requireUser(s.exportRepos))
	mux.Handle("GET /api/repositories/starmap", s.requireUser(s.starMap))
	mux.Handle("GET /api/repositories/languages", s.requireUser(s.listLanguages))
	mux.Handle("GET /api/report/year", s.requireUser(s.yearReport))
	mux.Handle("POST /api/import/preview", s.requireUser(s.previewImport))
	mux.Handle("POST /api/import", s.requireUser(s.importRepos))
	mux.Handle("GET /api/import/batches", s.requireUser(s.listImportBatches))
	mux.Handle("DELETE /api/import/batches/{batch}", s.requireUser(s.deleteImportBatch))
	mux.Handle("PATCH /api/repositories/{id}", s.requireUser(s.updateRepo))
	mux.Handle("DELETE /api/repositories/{id}", s.requireUser(s.deleteRepo))
	mux.Handle("DELETE /api/repositories/unstarred", s.requireUser(s.purgeUnstarred))
	mux.Handle("PUT /api/repositories/{id}/tags", s.requireUser(s.setRepoTags))
	mux.Handle("GET /api/repositories/{id}/summary", s.requireUser(s.repoSummary))
	mux.Handle("POST /api/repositories/ai-classify", s.requireUser(s.classifyRepos))
	mux.Handle("GET /api/categories", s.requireUser(s.listCategories))
	mux.Handle("GET /api/trending", s.requireUser(s.listTrending))
	mux.Handle("POST /api/trending/star", s.requireUser(s.toggleStar))
	mux.Handle("POST /api/trending/summary", s.requireUser(s.trendingSummary))
	mux.Handle("GET /api/tags", s.requireUser(s.listTags))
	mux.Handle("POST /api/tags", s.requireUser(s.createTag))
	mux.Handle("PATCH /api/tags/{id}", s.requireUser(s.updateTag))
	mux.Handle("DELETE /api/tags/{id}", s.requireUser(s.deleteTag))

	// Everything else is the SPA (or a 404 for unknown API paths).
	mux.Handle("/", s.static())

	// accessLog is outermost, so even a recovered panic produces one line.
	return s.accessLog(s.recovery(mux))
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	ok(w, map[string]string{"status": "ok", "product": "Starfolio"})
}

func (s *Server) appConfig(w http.ResponseWriter, _ *http.Request) {
	// A missing count must not break the config call the SPA boots from: the
	// readout simply falls back to "—" instead of blocking sign-in.
	users, err := s.Store.CountUsers()
	if err != nil {
		s.Log.Warn("count users failed", "err", err)
		users = -1
	}
	ok(w, map[string]any{
		"product":             "Starfolio",
		"oauth_configured":    s.Cfg.GitHub.IsConfigured(),
		"ai_configured":       s.AI.Enabled(),
		"user_count":          users,
		"year_report_enabled": s.Cfg.YearReport.Enabled(),
		"site_url":            s.Cfg.YearReport.SiteURL,
	})
}

// recovery turns a panic into a 500 and attaches the stack trace to the
// request's access log line (accessLog wraps this handler from the outside).
func (s *Server) recovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				recordErr(r, fmt.Errorf("panic: %v\n%s", v, debug.Stack()))
				fail(w, http.StatusInternalServerError, "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
