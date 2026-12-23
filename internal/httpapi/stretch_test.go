package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ansjdev/playline-tv/internal/auth"
	"github.com/ansjdev/playline-tv/internal/config"
	"github.com/ansjdev/playline-tv/internal/settings"
)

// stretchEnv is a fake site behind the stretch proxy.
func stretchEnv(t *testing.T, site http.HandlerFunc, on bool) (*httptest.Server, *httptest.Server) {
	t.Helper()
	upstream := httptest.NewServer(site)
	t.Cleanup(upstream.Close)
	dir := t.TempDir()
	store, err := settings.Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(func(s *settings.Settings) {
		s.Page, s.SiteURL, s.Stretch = settings.PageSite, upstream.URL+"/painel/", on
	}); err != nil {
		t.Fatal(err)
	}
	p := NewStretch(Deps{Config: &config.Config{DataDir: dir, Port: 8890, StretchPort: 8891}, Settings: store})
	p.allowLocal = true
	proxy := httptest.NewServer(p)
	t.Cleanup(proxy.Close)
	return upstream, proxy
}

func get(t *testing.T, req *http.Request) (*http.Response, string) {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r, string(b)
}

func TestStretchServesTheSiteWithTheScript(t *testing.T) {
	var gotCookie, gotOrigin, gotHost string
	upstream, proxy := stretchEnv(t, func(w http.ResponseWriter, r *http.Request) {
		gotCookie, gotOrigin, gotHost = r.Header.Get("Cookie"), r.Header.Get("Origin"), r.Host
		switch r.URL.Path {
		case "/painel/":
			http.SetCookie(w, &http.Cookie{Name: "painel", Value: "1", Domain: "example.com", Secure: true, SameSite: http.SameSiteNoneMode})
			http.SetCookie(w, &http.Cookie{Name: auth.CookieName, Value: "forged"})
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, "<html><body><div id=stage></div><script>x()</script></BODY></html>")
		case "/velho":
			http.Redirect(w, r, "http://"+r.Host+"/painel/?v=2", http.StatusFound)
		default:
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"ok":true}`)
		}
	}, true)

	req, _ := http.NewRequest("GET", proxy.URL+"/painel/", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "admin-session"})
	req.AddCookie(&http.Cookie{Name: "painel", Value: "1"})
	req.Header.Set("Origin", proxy.URL)
	r, body := get(t, req)
	if r.StatusCode != 200 {
		t.Fatalf("status %d: %s", r.StatusCode, body)
	}
	if want := `<script>x()</script><script src="/__playline/stretch.js"></script></BODY>`; !strings.Contains(body, want) {
		t.Errorf("script not after the page's own, before </body>: %s", body)
	}
	if strings.Contains(gotCookie, auth.CookieName) || !strings.Contains(gotCookie, "painel=1") {
		t.Errorf("cookies sent to the site: %q", gotCookie)
	}
	if gotOrigin != upstream.URL || gotHost != strings.TrimPrefix(upstream.URL, "http://") {
		t.Errorf("site saw origin %q host %q", gotOrigin, gotHost)
	}
	cookies := strings.Join(r.Header.Values("Set-Cookie"), " | ")
	if strings.Contains(cookies, auth.CookieName) {
		t.Errorf("the site set Playline's own cookie: %s", cookies)
	}
	if !strings.Contains(cookies, "painel=1") || strings.Contains(cookies, "Domain") || strings.Contains(cookies, "Secure") ||
		!strings.Contains(cookies, "SameSite=Lax") {
		t.Errorf("site cookie not kept for this address: %s", cookies)
	}

	// data the page asks for comes through untouched
	req, _ = http.NewRequest("GET", proxy.URL+"/api/v1/query", nil)
	if r, body := get(t, req); r.StatusCode != 200 || body != `{"ok":true}` {
		t.Errorf("api: %d %s", r.StatusCode, body)
	}
	// a redirect to the site itself stays inside the proxy
	req, _ = http.NewRequest("GET", proxy.URL+"/velho", nil)
	if r, _ := get(t, req); r.Header.Get("Location") != "/painel/?v=2" {
		t.Errorf("redirect: %q", r.Header.Get("Location"))
	}
	// the script itself
	req, _ = http.NewRequest("GET", proxy.URL+stretchScript, nil)
	if r, body := get(t, req); r.StatusCode != 200 || !strings.Contains(body, "findStage") ||
		!strings.HasPrefix(r.Header.Get("Content-Type"), "text/javascript") {
		t.Errorf("script: %d %s", r.StatusCode, r.Header.Get("Content-Type"))
	}
}

func TestStretchOffOrForeignHostServesNothing(t *testing.T) {
	_, proxy := stretchEnv(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "site") }, false)
	req, _ := http.NewRequest("GET", proxy.URL+"/painel/", nil)
	if r, _ := get(t, req); r.StatusCode != http.StatusNotFound {
		t.Errorf("stretch off: %d", r.StatusCode)
	}

	_, proxy = stretchEnv(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "site") }, true)
	req, _ = http.NewRequest("GET", proxy.URL+"/painel/", nil)
	req.Host = "evil.example"
	if r, _ := get(t, req); r.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("public host name: %d", r.StatusCode)
	}
}

func TestStretchNeverReachesThisMachine(t *testing.T) {
	_, proxy := stretchEnv(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "local") }, true)
	// a real proxy (not the test one): 127.0.0.1 is this machine
	u := strings.TrimPrefix(proxy.URL, "http://")
	dir := t.TempDir()
	store, _ := settings.Open(dir, false)
	store.Update(func(s *settings.Settings) {
		s.Page, s.SiteURL, s.Stretch = settings.PageSite, "http://127.0.0.1:9/", true
	})
	p := NewStretch(Deps{Config: &config.Config{DataDir: dir, Port: 8890, StretchPort: 8891}, Settings: store})
	w := httptest.NewRecorder()
	p.ServeHTTP(w, httptest.NewRequest("GET", "http://"+u+"/", nil))
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "deste computador") {
		t.Errorf("local site: %d %s", w.Code, w.Body.String())
	}
}

func TestLocalCookie(t *testing.T) {
	for in, want := range map[string]string{
		"a=1; Path=/; Domain=.example.com; Secure; HttpOnly": "a=1; Path=/; HttpOnly",
		"b=2; SameSite=None; Secure; Partitioned":            "b=2; SameSite=Lax",
		"c=3; SameSite=Strict; Max-Age=60":                   "c=3; SameSite=Strict; Max-Age=60",
	} {
		if got, ok := localCookie(in); !ok || got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
	if _, ok := localCookie(auth.CookieName + "=x; Path=/"); ok {
		t.Error("Playline's cookie accepted from the site")
	}
}

func TestStretchPortIsSelf(t *testing.T) {
	e := setup(t, "")
	c := e.client()
	login(t, e, c)
	r := e.call(c, "POST", "/api/admin/settings", `{"page":"site","siteUrl":"http://127.0.0.1:8891/"}`, nil)
	if r.StatusCode != http.StatusBadRequest {
		t.Errorf("the stretch port of this machine accepted as the site: %d", r.StatusCode)
	}
	r.Body.Close()
}
