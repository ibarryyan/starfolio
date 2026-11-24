package api

import (
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// static serves the built SPA. If the frontend has not been built yet, a small
// setup page is shown instead of a blank 404, which keeps local onboarding easy.
func (s *Server) static() http.Handler {
	dir := s.Cfg.StaticDir
	fs := http.FileServer(http.Dir(dir))
	index := filepath.Join(dir, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			fail(w, http.StatusNotFound, "not found")
			return
		}
		if _, err := os.Stat(index); err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, setupPage)
			return
		}
		if r.URL.Path != "/" {
			rel := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
			full := filepath.Join(dir, filepath.FromSlash(rel))
			if info, err := os.Stat(full); err == nil && !info.IsDir() {
				fs.ServeHTTP(w, r)
				return
			}
		}
		http.ServeFile(w, r, index)
	})
}

const setupPage = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">
<title>Starfolio</title><style>
body{margin:0;min-height:100vh;display:grid;place-items:center;background:#070b18;color:#e6edf3;
font:15px/1.7 ui-monospace,SFMono-Regular,Menlo,monospace}
div{max-width:640px;padding:40px;border:1px solid #1e2a44;border-radius:16px;background:#0d1526}
h1{font-size:22px;margin:0 0 12px;color:#7dd3fc}code{color:#a5b4fc}
p{color:#94a3b8}</style></head><body><div>
<h1>Starfolio API is running</h1>
<p>前端尚未构建。请在 <code>web/</code> 目录执行：</p>
<p><code>npm install &amp;&amp; npm run build</code></p>
<p>或用 <code>STATIC_DIR</code> 指向已有的 dist 目录。后端 API 已可直接访问 <code>/api/health</code>。</p>
</div></body></html>`
