package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"starfolio/internal/store"
)

const stateCookie = "starfolio_oauth_state"

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.Cfg.GitHub.IsConfigured() {
		recordErr(r, errors.New("GitHub OAuth 未配置"))
		fail(w, http.StatusServiceUnavailable, "GitHub OAuth 尚未配置，请先在 .env 中填写 GITHUB_CLIENT_ID / GITHUB_CLIENT_SECRET")
		return
	}
	state, err := store.RandomHex(16)
	if err != nil {
		s.internalErr(w, r, "生成 OAuth state 失败", err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: stateCookie, Value: state, Path: "/", MaxAge: 600,
		HttpOnly: true, Secure: s.Cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, s.GH.AuthURL(state), http.StatusFound)
}

func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		recordErr(r, errors.New("GitHub 授权失败："+e))
		redirectWithError(w, r, "GitHub 授权失败："+e)
		return
	}
	if cookie, err := r.Cookie(stateCookie); err != nil || cookie.Value == "" || cookie.Value != q.Get("state") {
		redirectWithError(w, r, "OAuth state 校验失败，请重新登录")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: stateCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})

	code := q.Get("code")
	if code == "" {
		redirectWithError(w, r, "缺少授权 code")
		return
	}
	token, err := s.GH.Exchange(r.Context(), code)
	if err != nil {
		recordErr(r, fmt.Errorf("oauth exchange failed: %w", err))
		redirectWithError(w, r, "换取 access token 失败")
		return
	}
	info, err := s.GH.User(r.Context(), token)
	if err == nil && info.Login == "" {
		err = errors.New("empty login")
	}
	if err != nil {
		recordErr(r, fmt.Errorf("fetch github user failed: %w", err))
		redirectWithError(w, r, "读取 GitHub 用户信息失败")
		return
	}

	user := &store.User{
		GithubID: info.ID, Login: info.Login,
		Name: info.Name, AvatarURL: info.AvatarURL,
	}
	if err := s.Store.UpsertUser(user); err != nil {
		recordErr(r, fmt.Errorf("upsert user failed: %w", err))
		redirectWithError(w, r, "保存用户信息失败")
		return
	}
	sealed, err := s.Box.Seal(token)
	if err != nil {
		recordErr(r, fmt.Errorf("seal token failed: %w", err))
		redirectWithError(w, r, "保护 access token 失败")
		return
	}
	raw, err := store.RandomHex(32)
	if err != nil {
		recordErr(r, fmt.Errorf("generate session id failed: %w", err))
		redirectWithError(w, r, "创建会话失败")
		return
	}
	if err := s.Store.CreateSession(raw, user.ID, sealed); err != nil {
		recordErr(r, fmt.Errorf("create session failed: %w", err))
		redirectWithError(w, r, "创建会话失败")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: raw, Path: "/",
		MaxAge:   int(store.SessionTTL.Seconds()),
		HttpOnly: true, Secure: s.Cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
	s.Log.Info("oauth login ok", "user", info.Login)
	http.Redirect(w, r, "/", http.StatusFound)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	ok(w, map[string]any{
		"user":             sessionFrom(r).User,
		"oauth_configured": s.Cfg.GitHub.IsConfigured(),
		"ai_configured":    s.AI.Enabled(),
	})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		_ = s.Store.DeleteSession(cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	ok(w, map[string]bool{"ok": true})
}

// redirectWithError also attaches the reason to the request's access log line.
func redirectWithError(w http.ResponseWriter, r *http.Request, message string) {
	recordErr(r, errors.New(message))
	http.Redirect(w, r, "/?auth_error="+url.QueryEscape(message), http.StatusFound)
}
