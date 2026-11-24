package api

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// statusRecorder lets the access log report the real status code.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// accessLog writes exactly one structured line per request. The level follows
// the status code; handlers attach the underlying cause with recordErr so the
// reason appears on that same line instead of in a scattered second log call.
func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		info := &accessInfo{}
		r = r.WithContext(context.WithValue(r.Context(), accessCtxKey, info))

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		attrs := []any{
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"ms", time.Since(start).Milliseconds(),
			"ip", clientIP(r),
		}
		if q := safeQuery(r.URL.Query()); q != "" {
			attrs = append(attrs, "query", q)
		}
		if info.user != "" {
			attrs = append(attrs, "user", info.user)
		}
		if info.err != nil {
			attrs = append(attrs, "err", info.err.Error())
		}

		switch {
		case rec.status >= 500:
			s.Log.Error("http", attrs...)
		case rec.status >= 400 || info.warn:
			s.Log.Warn("http", attrs...)
		default:
			s.Log.Info("http", attrs...)
		}
	})
}

// recordErr attaches the cause of a failed request to its access log line.
// The first (most specific) error wins; a later generic message won't erase it.
func recordErr(r *http.Request, err error) {
	if info := accessFrom(r); info != nil {
		if info.err == nil {
			info.err = err
		}
		info.warn = true
	}
}

// internalErr logs an unexpected failure and returns a uniform 500 response.
func (s *Server) internalErr(w http.ResponseWriter, r *http.Request, message string, err error) {
	recordErr(r, fmt.Errorf("%s: %w", message, err))
	fail(w, http.StatusInternalServerError, message)
}

func clientIP(r *http.Request) string {
	if v := r.Header.Get("X-Forwarded-For"); v != "" {
		return strings.TrimSpace(strings.Split(v, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// Only whitelisted, non-sensitive parameters are logged. OAuth code/state and
// arbitrary values never reach the log files, and long searches are truncated.
var loggedQueryKeys = []string{"q", "page", "page_size", "language", "tag_id", "starred", "sort"}

func safeQuery(v url.Values) string {
	var parts []string
	for _, k := range loggedQueryKeys {
		val := v.Get(k)
		if val == "" {
			continue
		}
		if len(val) > 80 {
			val = val[:80] + "…"
		}
		parts = append(parts, k+"="+val)
	}
	return strings.Join(parts, "&")
}
