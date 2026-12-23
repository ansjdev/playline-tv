package httpapi

import (
	"bytes"
	_ "embed"
	"errors"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"

	"github.com/ansjdev/playline-tv/internal/auth"
	"github.com/ansjdev/playline-tv/internal/settings"
	"github.com/ansjdev/playline-tv/internal/suggest"
)

// stretchJS runs inside the stretched site: it finds the page's fixed-size stage and gives it the
// shape of the area, scaled evenly.
//
//go:embed stretch.js
var stretchJS []byte

const (
	stretchScript  = "/__playline/stretch.js"
	maxStretchHTML = 16 << 20 // biggest page that gets the script; more is refused
)

// Stretch serves the saved site through this computer, on STRETCH_PORT, when "Esticar o site" is
// on. The port gives the page an origin of its own, apart from the player's: it cannot reach the
// player, the API or the admin session, which is never sent to the site. Every HTML page gets
// stretch.js. The site's own rules still apply: one that refuses to be framed stays refused.
type Stretch struct {
	d          Deps
	transport  http.RoundTripper
	allowLocal bool // tests: let the proxy reach 127.0.0.1
}

// NewStretch returns the handler for STRETCH_PORT.
func NewStretch(d Deps) *Stretch {
	return &Stretch{d: d, transport: suggest.NoLocal(http.DefaultTransport)}
}

func (p *Stretch) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !hostAllowed(r.Host, p.d.Config.AllowedHosts) {
		http.Error(w, "Playline: abra pelo IP deste computador (ou ponha este nome em ALLOWED_HOSTS).", http.StatusMisdirectedRequest)
		return
	}
	target := stretchTarget(p.d.Settings.Get())
	if target == nil {
		http.Error(w, `Playline: o site esticado está desligado (ajuste "Esticar o site" no /admin).`, http.StatusNotFound)
		return
	}
	if strings.EqualFold(target.Host, r.Host) {
		http.Error(w, "Playline: o site esticado não pode ser o próprio Playline.", http.StatusLoopDetected)
		return
	}
	if r.URL.Path == stretchScript {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(stretchJS)
		return
	}
	transport := p.transport
	if p.allowLocal {
		transport = http.DefaultTransport
	}
	rp := &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = target.Host
			// the transport then asks for gzip itself and unpacks it, so pages can get the script
			pr.Out.Header.Del("Accept-Encoding")
			if pr.Out.Header.Get("Origin") != "" {
				pr.Out.Header.Set("Origin", target.Scheme+"://"+target.Host)
			}
			if ref, err := url.Parse(pr.Out.Header.Get("Referer")); err == nil && ref.Host != "" {
				ref.Scheme, ref.Host = target.Scheme, target.Host
				pr.Out.Header.Set("Referer", ref.String())
			}
			siteCookies(pr.Out)
		},
		ModifyResponse: func(resp *http.Response) error { return stretchResponse(resp, target) },
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			msg := "Playline: não consegui abrir o site agora."
			if errors.Is(err, suggest.ErrLocal) {
				msg = "Playline: o site esticado não pode ser um endereço deste computador."
			}
			http.Error(w, msg, http.StatusBadGateway)
		},
	}
	rp.ServeHTTP(w, r)
}

// stretchTarget is the origin of the saved site when stretching is on, else nil.
func stretchTarget(s settings.Settings) *url.URL {
	if !s.Stretch || s.Page != settings.PageSite || s.SiteURL == "" {
		return nil
	}
	u, err := url.Parse(s.SiteURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host}
}

// siteCookies drops Playline's own session cookie: browsers send it to every port of this
// address, and it must never reach the site.
func siteCookies(r *http.Request) {
	cookies := r.Cookies()
	r.Header.Del("Cookie")
	for _, c := range cookies {
		if c.Name != auth.CookieName {
			r.AddCookie(c)
		}
	}
}

func stretchResponse(resp *http.Response, target *url.URL) error {
	h := resp.Header
	// a redirect to the site itself stays inside the proxy
	if u, err := url.Parse(h.Get("Location")); err == nil && u.IsAbs() && strings.EqualFold(u.Host, target.Host) {
		u.Scheme, u.Host = "", ""
		h.Set("Location", u.String())
	}
	if all := h.Values("Set-Cookie"); len(all) > 0 {
		h.Del("Set-Cookie")
		for _, c := range all {
			if v, ok := localCookie(c); ok {
				h.Add("Set-Cookie", v)
			}
		}
	}
	if resp.StatusCode != http.StatusOK || h.Get("Content-Encoding") != "" ||
		!strings.HasPrefix(strings.ToLower(h.Get("Content-Type")), "text/html") {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxStretchHTML+1))
	resp.Body.Close()
	if err != nil {
		return err
	}
	if len(body) > maxStretchHTML {
		return errors.New("página grande demais pra esticar")
	}
	body = injectStretch(body)
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	h.Set("Content-Length", strconv.Itoa(len(body)))
	return nil
}

// localCookie keeps one of the site's cookies for this address: no Domain (it would not match),
// no Secure (the proxy is plain http on the home network). Playline's own name is refused.
func localCookie(line string) (string, bool) {
	parts := strings.Split(line, ";")
	name, _, _ := strings.Cut(parts[0], "=")
	if strings.TrimSpace(name) == auth.CookieName {
		return "", false
	}
	out := []string{strings.TrimSpace(parts[0])}
	for _, a := range parts[1:] {
		a = strings.TrimSpace(a)
		k, v, _ := strings.Cut(a, "=")
		switch strings.ToLower(k) {
		case "domain", "secure", "partitioned":
			continue
		case "samesite":
			if strings.EqualFold(v, "none") { // None needs Secure
				a = "SameSite=Lax"
			}
		}
		if a != "" {
			out = append(out, a)
		}
	}
	return strings.Join(out, "; "), true
}

// injectStretch adds the script before the last </body> (after the page's own scripts, so its
// resize handler runs after theirs), or at the end.
func injectStretch(html []byte) []byte {
	tag := []byte(`<script src="` + stretchScript + `"></script>`)
	i := bytes.LastIndex(asciiLower(html), []byte("</body"))
	if i < 0 {
		return append(html, tag...)
	}
	out := make([]byte, 0, len(html)+len(tag))
	out = append(out, html[:i]...)
	out = append(out, tag...)
	return append(out, html[i:]...)
}

// asciiLower lowers A-Z only, so byte offsets stay the same as in the original.
func asciiLower(b []byte) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return out
}
