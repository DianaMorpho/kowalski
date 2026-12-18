package dashboard

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

const (
	indexFile     = "index.html"
	assetsPrefix  = "assets/"
	indexPolicy   = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
	staleLinkPage = `<!doctype html><html lang="zh"><meta charset="utf-8"><title>Kowalski</title>
<body style="font-family:system-ui;padding:48px;color:#333"><h2>登录链接已失效</h2>
<p>在终端运行 <code>kow dashboard current</code> 获取当前的登录链接。</p></body></html>`
)

//go:embed all:ui/dist
var uiFiles embed.FS

func distFS() fs.FS {
	dist, err := fs.Sub(uiFiles, "ui/dist")
	if err != nil {
		panic(err)
	}
	return dist
}

// handleUI logs the browser in when the link carries the token, then serves the page's files, and the page itself for
// any other path, so the page's own routes load on reload.
func (s *Server) handleUI(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has(tokenQueryParam) {
		s.login(w, r)
		return
	}
	dist := distFS()
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" || name == "." {
		name = indexFile
	}
	if info, err := fs.Stat(dist, name); err != nil || info.IsDir() {
		name = indexFile
	}
	if strings.HasPrefix(name, assetsPrefix) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if name == indexFile {
		w.Header().Set("Content-Security-Policy", indexPolicy)
	}
	http.ServeFileFS(w, r, dist, name)
}

// login sets the login cookie and sends the browser to the same page without the token, so the token does not stay in
// the address bar or the history.
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.token.matches(r.URL.Query().Get(tokenQueryParam)) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(staleLinkPage))
		return
	}
	setLoginCookie(w, s.token.get())
	target := *r.URL
	query := target.Query()
	query.Del(tokenQueryParam)
	target.RawQuery = query.Encode()
	target.Scheme, target.Host = "", ""
	http.Redirect(w, r, target.RequestURI(), http.StatusFound)
}
