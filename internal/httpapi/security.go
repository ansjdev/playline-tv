package httpapi

import (
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// HeaderName must be sent by our own pages on every API call that changes something. A page in an
// iframe (the site or the custom HTML) is another origin: the browser refuses to send a custom
// header cross-origin without a CORS preflight, which this server never approves.
const HeaderName = "X-Playline"

const maxBody = 64 << 10

// guard protects routes that change something: JSON body, our header, same origin and, when
// needSession, a logged-in admin.
func (s *Server) guard(needSession bool, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
			writeError(w, http.StatusUnsupportedMediaType, "envie JSON")
			return
		}
		if r.Header.Get(HeaderName) != "1" || !sameOrigin(r) {
			writeError(w, http.StatusForbidden, "pedido recusado")
			return
		}
		if needSession && !s.d.Auth.Authorized(r) {
			writeError(w, http.StatusUnauthorized, "entre com a senha do admin")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next(w, r)
	}
}

// readGuard protects routes that only our own pages call (suggestions, site check, the TV's log
// lines), so other sites cannot use them.
func (s *Server) readGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(HeaderName) != "1" || !sameOrigin(r) {
			writeError(w, http.StatusForbidden, "pedido recusado")
			return
		}
		next(w, r)
	}
}

// localZones are host name endings that only resolve inside the home network: nobody on the
// internet can point them at this PC.
var localZones = []string{".local", ".localhost", ".lan", ".home", ".home.arpa", ".internal"}

// hostAllowed refuses requests addressed to a public domain name. Without it a site could point
// its own name at this PC (DNS rebinding) and, to the browser, be the "same origin" as Playline.
// IP addresses, localhost, single names (meupc) and local zones are fine, plus ALLOWED_HOSTS.
func hostAllowed(host string, extra []string) bool {
	h := host
	if hh, _, err := net.SplitHostPort(host); err == nil {
		h = hh
	}
	h = strings.TrimSuffix(strings.ToLower(strings.Trim(h, "[]")), ".")
	if h == "" || net.ParseIP(h) != nil || !strings.Contains(h, ".") {
		return true
	}
	for _, z := range localZones {
		if strings.HasSuffix(h, z) {
			return true
		}
	}
	for _, e := range extra {
		if h == e {
			return true
		}
	}
	return false
}

// sameOrigin accepts requests from our own pages (or tools without an Origin, like curl).
func sameOrigin(r *http.Request) bool {
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		return err == nil && strings.EqualFold(u.Host, r.Host)
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
		return true
	}
	return false
}

// pageCSP is the policy of the TV page, /admin and /jam: only our own code runs, any http(s) site
// may be shown in the page iframe, and nobody can put these pages inside their own iframe.
const pageCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: https:; media-src 'self' blob:; connect-src 'self'; frame-src http: https:; " +
	"frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'"

// customCSP sandboxes the custom HTML even when opened directly: scripts run, but in an origin of
// its own, without our cookies or API.
const customCSP = "sandbox allow-scripts; frame-ancestors 'self'"

func securityHeaders(w http.ResponseWriter, csp string) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", csp)
}

// selfHosts are the host:port forms that point at this Playline (a site that would show the TV
// page inside itself).
func (s *Server) selfHosts(r *http.Request) []string {
	port := strconv.Itoa(s.d.Config.Port)
	hosts := []string{r.Host, "localhost:" + port, "127.0.0.1:" + port, "[::1]:" + port}
	if a := s.d.Address(); a != "" {
		if u, err := url.Parse(a); err == nil {
			hosts = append(hosts, u.Host)
		}
	}
	// the stretched site's port too: a site there would serve itself in a loop
	stretch := strconv.Itoa(s.d.Config.StretchPort)
	for _, h := range hosts {
		if host, p, err := net.SplitHostPort(h); err == nil && p == port && s.d.Config.StretchPort > 0 {
			hosts = append(hosts, net.JoinHostPort(host, stretch))
		}
	}
	if s.d.Config.Port == 80 {
		var bare []string
		for _, h := range hosts {
			if host, _, err := net.SplitHostPort(h); err == nil {
				bare = append(bare, host)
			}
		}
		hosts = append(hosts, bare...)
	}
	return hosts
}

func isSelf(raw string, hosts []string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	for _, h := range hosts {
		if strings.EqualFold(u.Host, h) {
			return true
		}
	}
	return false
}
