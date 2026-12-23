// Package suggest powers the start screen: search suggestions (Google's autocomplete, which also
// returns sites, e.g. "netflix" -> netflix.com) and checking whether a site can be shown inside
// another page.
package suggest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/ansjdev/playline-tv/internal/settings"
)

// Item is one suggestion. Kind is "site" (open directly) or "search" (a search term).
type Item struct {
	Kind  string `json:"kind"`
	Text  string `json:"text"`
	URL   string `json:"url,omitempty"`
	Label string `json:"label,omitempty"`
}

// Service talks to Google.
type Service struct {
	SuggestURL string
	Client     *http.Client
	allowLocal bool // tests: let CheckFrame reach 127.0.0.1
}

// New returns a Service using Google's autocomplete.
func New() *Service {
	return &Service{SuggestURL: "https://www.google.com/complete/search", Client: &http.Client{Timeout: 5 * time.Second}}
}

// GoogleResultsURL is the one Google results page that may be shown inside another page.
func GoogleResultsURL(q string) string {
	return "https://www.google.com/search?igu=1&q=" + url.QueryEscape(q)
}

// MaxItems is how many suggestions fit on the start screen above the "results on Google" line.
const MaxItems = 5

// Suggest returns up to MaxItems suggestions for what was typed. If the text is already an address
// it comes first as a site; the same site is never listed twice (http/https, www, trailing slash).
func (s *Service) Suggest(ctx context.Context, q, lang string) ([]Item, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return []Item{}, nil
	}
	var items []Item
	if settings.LooksLikeURL(q) {
		if u, err := settings.NormalizeURL(q); err == nil {
			items = append(items, Item{Kind: "site", Text: q, URL: u, Label: hostLabel(u)})
		}
	}
	if lang == "" {
		lang = "pt-BR"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.SuggestURL+"?"+url.Values{
		"client": {"chrome"}, "q": {q}, "hl": {lang},
	}.Encode(), nil)
	if err != nil {
		return items, err
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return items, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return items, errors.New("Google: HTTP " + resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return items, err
	}
	more, err := ParseChrome(body)
	if err != nil {
		return items, err
	}
	seen := map[string]bool{}
	for _, it := range items {
		seen[siteKey(it.URL)] = true
	}
	for _, it := range more {
		if len(items) >= MaxItems {
			break
		}
		if it.URL != "" {
			if seen[siteKey(it.URL)] {
				continue
			}
			seen[siteKey(it.URL)] = true
		}
		items = append(items, it)
	}
	return items, nil
}

// siteKey identifies a site regardless of scheme, "www." and a trailing slash.
func siteKey(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return u
	}
	return strings.TrimPrefix(strings.ToLower(p.Host), "www.") + strings.TrimSuffix(p.EscapedPath(), "/") + "?" + p.RawQuery
}

// ParseChrome reads the "client=chrome" autocomplete format:
// ["q", ["s1","http://site.com",...], [...], [], {"google:suggesttype":["QUERY","NAVIGATION",...]}]
func ParseChrome(body []byte) ([]Item, error) {
	var raw []json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil || len(raw) < 2 {
		return nil, errors.New("resposta de sugestões inválida")
	}
	var texts []string
	if err := json.Unmarshal(raw[1], &texts); err != nil {
		return nil, errors.New("resposta de sugestões inválida")
	}
	var types []string
	if len(raw) >= 5 {
		var meta map[string]json.RawMessage
		if json.Unmarshal(raw[4], &meta) == nil {
			_ = json.Unmarshal(meta["google:suggesttype"], &types) // optional: without it all are searches
		}
	}
	out := []Item{}
	for i, t := range texts {
		kind := "search"
		if i < len(types) && types[i] == "NAVIGATION" {
			kind = "site"
		}
		if kind == "site" {
			u, err := settings.NormalizeURL(t)
			if err != nil {
				continue
			}
			out = append(out, Item{Kind: "site", Text: t, URL: u, Label: hostLabel(u)})
			continue
		}
		out = append(out, Item{Kind: "search", Text: t})
	}
	// sites first, they are what the start screen is for
	sites, searches := []Item{}, []Item{}
	for _, it := range out {
		if it.Kind == "site" {
			sites = append(sites, it)
		} else {
			searches = append(searches, it)
		}
	}
	return append(sites, searches...), nil
}

func hostLabel(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return u
	}
	return strings.TrimPrefix(p.Host, "www.")
}

// FrameCheck says whether a site allows being shown inside another page.
type FrameCheck struct {
	OK     bool   `json:"ok"`
	URL    string `json:"url"`
	Reason string `json:"reason,omitempty"`
}

// CheckFrame fetches url and reads X-Frame-Options and CSP frame-ancestors. Unreachable sites are
// reported but not blocked (it may be a local dashboard that is off right now).
func (s *Service) CheckFrame(ctx context.Context, raw string, selfHosts []string) FrameCheck {
	u, err := settings.NormalizeURL(raw)
	if err != nil {
		return FrameCheck{URL: raw, Reason: err.Error()}
	}
	p, _ := url.Parse(u)
	for _, h := range selfHosts {
		if strings.EqualFold(p.Host, h) {
			return FrameCheck{URL: u, Reason: "esse endereço é o próprio Playline"}
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return FrameCheck{URL: u, Reason: err.Error()}
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (playline-tv frame check)")
	client := *s.Client
	if !s.allowLocal {
		client.Transport = NoLocal(client.Transport)
	}
	client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("redirecionamentos demais")
		}
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, ErrLocal) {
			return FrameCheck{OK: true, URL: u, Reason: "endereço local: não deu pra conferir"}
		}
		var ne net.Error
		if errors.As(err, &ne) || strings.Contains(err.Error(), "connect") {
			return FrameCheck{OK: true, URL: u, Reason: "não consegui abrir o site agora; ele vai aparecer quando estiver no ar"}
		}
		return FrameCheck{OK: true, URL: u, Reason: "não consegui conferir agora; se o site aceitar, ele aparece"}
	}
	resp.Body.Close()
	if ok, why := Frameable(resp.Header); !ok {
		return FrameCheck{URL: u, Reason: why}
	}
	return FrameCheck{OK: true, URL: u}
}

// ErrLocal is the dial error for this machine's own and link-local addresses.
var ErrLocal = errors.New("endereço local")

// NoLocal makes a transport refuse to connect to this machine or link-local addresses (even
// after a redirect): the site check and the stretched site fetch what someone typed, so they must
// not become a way into local services such as the Soloist's API.
func NoLocal(rt http.RoundTripper) http.RoundTripper {
	if rt == nil {
		rt = http.DefaultTransport
	}
	t, ok := rt.(*http.Transport)
	if !ok {
		return rt
	}
	t = t.Clone()
	d := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
				return ErrLocal
			}
			return nil
		}}
	t.DialContext = d.DialContext
	return t
}

// Frameable decides from response headers whether the page may be embedded by another site.
func Frameable(h http.Header) (bool, string) {
	const blocked = "esse site não deixa ser exibido dentro de outra página"
	xfo := strings.ToLower(strings.TrimSpace(h.Get("X-Frame-Options")))
	if xfo == "deny" || xfo == "sameorigin" || strings.HasPrefix(xfo, "allow-from") {
		return false, blocked
	}
	for _, csp := range h.Values("Content-Security-Policy") {
		for _, d := range strings.Split(csp, ";") {
			f := strings.Fields(strings.ToLower(d))
			if len(f) == 0 || f[0] != "frame-ancestors" {
				continue
			}
			for _, src := range f[1:] {
				if src == "*" || src == "http:" || src == "https:" {
					return true, ""
				}
			}
			return false, blocked
		}
	}
	return true, ""
}
