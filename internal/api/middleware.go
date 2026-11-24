package api

import (
	"context"
	"net/http"

	"starfolio/internal/store"
)

type ctxKey string

const (
	sessionCtxKey ctxKey = "session"
	accessCtxKey  ctxKey = "access"
)

const sessionCookie = "starfolio_session"

// accessInfo is request-scoped data collected for the single access log line.
// A pointer lives in the context so inner handlers can enrich it.
type accessInfo struct {
	user string
	err  error
	warn bool // escalate an otherwise successful response (e.g. OAuth failure)
}

func accessFrom(r *http.Request) *accessInfo {
	info, _ := r.Context().Value(accessCtxKey).(*accessInfo)
	return info
}

// SessionCtx carries the logged-in user and their live GitHub token.
type SessionCtx struct {
	User  *store.User
	Token string
}

func sessionFrom(r *http.Request) *SessionCtx {
	sc, _ := r.Context().Value(sessionCtxKey).(*SessionCtx)
	return sc
}

// requireUser guards a handler and injects the session into the request context.
func (s *Server) requireUser(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || cookie.Value == "" {
			fail(w, http.StatusUnauthorized, "not logged in")
			return
		}
		sess, err := s.Store.GetSession(cookie.Value)
		if err != nil {
			fail(w, http.StatusUnauthorized, "not logged in")
			return
		}
		token, err := s.Box.Open(sess.Token)
		if err != nil {
			fail(w, http.StatusUnauthorized, "session expired, please sign in again")
			return
		}
		user, err := s.Store.GetUser(sess.UserID)
		if err != nil {
			fail(w, http.StatusUnauthorized, "not logged in")
			return
		}
		if info := accessFrom(r); info != nil {
			info.user = user.Login
		}
		ctx := context.WithValue(r.Context(), sessionCtxKey, &SessionCtx{User: user, Token: token})
		next(w, r.WithContext(ctx))
	})
}
