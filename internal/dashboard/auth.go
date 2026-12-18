package dashboard

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/DianaMorpho/kowalski/internal/component/dashboardauth"
)

const (
	cookieName      = "kowalski_dashboard"
	cookieMaxAge    = 30 * 24 * 60 * 60
	tokenQueryParam = "token"
	bearerPrefix    = "Bearer "
)

var loopbackHosts = []string{"127.0.0.1", "localhost", "::1"}

// tokenHolder is the token the dashboard takes, which kow dashboard rotate changes while kow run runs.
type tokenHolder struct {
	mu    sync.RWMutex
	token string
}

func (h *tokenHolder) get() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.token
}

func (h *tokenHolder) set(token string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.token = token
}

func (h *tokenHolder) matches(token string) bool {
	return dashboardauth.SameToken(token, h.get())
}

func bearerToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, bearerPrefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(header, bearerPrefix))
}

func cookieToken(r *http.Request) string {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func setLoginCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   cookieMaxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

// loopbackHost tells whether the request is addressed to this machine by name, so a page whose DNS name a third party
// pointed at 127.0.0.1 can not reach the dashboard.
func loopbackHost(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	return isLoopbackName(host)
}

func isLoopbackName(host string) bool {
	host = strings.Trim(host, "[]")
	for _, name := range loopbackHosts {
		if strings.EqualFold(host, name) {
			return true
		}
	}
	return false
}

// sameOrigin tells whether a request that changes something comes from a dashboard page: its Origin, or its Referer
// when the browser sent no Origin, is this server on 127.0.0.1 or localhost.
func sameOrigin(r *http.Request) bool {
	source := r.Header.Get("Origin")
	if source == "" {
		source = r.Header.Get("Referer")
	}
	if source == "" || source == "null" {
		return false
	}
	origin, err := url.Parse(source)
	if err != nil || origin.Scheme != "http" || !isLoopbackName(origin.Hostname()) {
		return false
	}
	_, requestPort, err := net.SplitHostPort(r.Host)
	if err != nil {
		return origin.Port() == "" || origin.Port() == "80"
	}
	return origin.Port() == requestPort
}

func safeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}
