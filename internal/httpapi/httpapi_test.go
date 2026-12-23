package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ansjdev/playline-tv/internal/auth"
	"github.com/ansjdev/playline-tv/internal/config"
	"github.com/ansjdev/playline-tv/internal/settings"
	"github.com/ansjdev/playline-tv/internal/soloist"
	"github.com/ansjdev/playline-tv/internal/state"
)

type fakePlayer struct{ released chan string }

func (f *fakePlayer) Release(_ context.Context, reason string) { f.released <- reason }
func (f *fakePlayer) Renew(context.Context) error              { return nil }
func (f *fakePlayer) Status() soloist.Status                   { return soloist.Status{Running: true, DaysLeft: 80} }

type env struct {
	srv    *httptest.Server
	store  *settings.Store
	state  *state.Store
	player *fakePlayer
	dir    string
}

func setup(t *testing.T, page string) *env {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{DataDir: dir, DeviceName: "Playline (teste)", Port: 8890, StretchPort: 8891}
	if page != "" {
		cfg.PagePath = filepath.Join(dir, "page.html")
		os.WriteFile(cfg.PagePath, []byte(page), 0o644)
	}
	store, err := settings.Open(dir, cfg.HasPage())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	e := &env{store: store, state: state.NewStore(), player: &fakePlayer{released: make(chan string, 1)}, dir: dir}
	web := fstest.MapFS{
		"index.html":       {Data: []byte("<!DOCTYPE html><title>tv</title>")},
		"admin.html":       {Data: []byte("<!DOCTYPE html><title>admin</title>")},
		"jam.html":         {Data: []byte("<!DOCTYPE html><title>jam</title>")},
		"assets/tv-ab1.js": {Data: []byte(strings.Repeat("console.log(1);", 100))},
		"favicon.svg":      {Data: []byte("<svg/>")},
	}
	s := New(ctx, Deps{Config: cfg, Settings: store, State: e.state, Auth: auth.New("4321"), Player: e.player,
		Web: web, Version: "test", Address: func() string { return "http://192.168.1.10:8890" }})
	e.srv = httptest.NewServer(s)
	t.Cleanup(e.srv.Close)
	return e
}

func (e *env) client() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

// call sends a request the way our own pages do.
func (e *env) call(c *http.Client, method, path, body string, hdr map[string]string) *http.Response {
	req, _ := http.NewRequest(method, e.srv.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(HeaderName, "1")
	req.Header.Set("Origin", e.srv.URL)
	for k, v := range hdr {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, err := c.Do(req)
	if err != nil {
		panic(err)
	}
	return resp
}

func decode(t *testing.T, r *http.Response) map[string]any {
	t.Helper()
	defer r.Body.Close()
	var m map[string]any
	json.NewDecoder(r.Body).Decode(&m)
	return m
}

func login(t *testing.T, e *env, c *http.Client) {
	t.Helper()
	if r := e.call(c, "POST", "/api/admin/login", `{"password":"4321"}`, nil); r.StatusCode != 200 {
		t.Fatalf("login: %d", r.StatusCode)
	}
}

func TestLoginLockAndLogout(t *testing.T) {
	e := setup(t, "")
	c := e.client()
	for i := 0; i < 4; i++ {
		r := e.call(c, "POST", "/api/admin/login", `{"password":"0000"}`, nil)
		if r.StatusCode != 401 {
			t.Fatalf("wrong password: %d", r.StatusCode)
		}
		r.Body.Close()
	}
	r := e.call(c, "POST", "/api/admin/login", `{"password":"0000"}`, nil)
	if r.StatusCode != 429 || r.Header.Get("Retry-After") == "" {
		t.Fatalf("5th wrong password should lock: %d", r.StatusCode)
	}
	r = e.call(c, "POST", "/api/admin/login", `{"password":"4321"}`, nil)
	if r.StatusCode != 429 {
		t.Fatal("right password accepted while locked")
	}

	c2 := e.client()
	r = e.call(c2, "POST", "/api/admin/login", `{"password":"4321"}`, map[string]string{})
	// same address (127.0.0.1) is still locked in this test
	if r.StatusCode != 429 {
		t.Fatalf("lock is per address: %d", r.StatusCode)
	}
}

func TestSettingsNeedSessionHeaderAndOrigin(t *testing.T) {
	e := setup(t, "")
	c := e.client()
	if r := e.call(c, "POST", "/api/admin/settings", `{"mode":"inline"}`, nil); r.StatusCode != 401 {
		t.Fatalf("no session: %d", r.StatusCode)
	}
	login(t, e, c)
	cases := map[string]map[string]string{
		"no header":      {HeaderName: ""},
		"other origin":   {"Origin": "https://evil.example"},
		"sandbox iframe": {"Origin": "null"},
		"form post":      {"Content-Type": "text/plain"},
		"cross-site":     {"Origin": "", "Sec-Fetch-Site": "cross-site"},
	}
	for name, h := range cases {
		r := e.call(c, "POST", "/api/admin/settings", `{"mode":"inline"}`, h)
		if r.StatusCode < 400 {
			t.Errorf("%s: accepted (%d)", name, r.StatusCode)
		}
		r.Body.Close()
	}
	if e.store.Get().Mode != "full" {
		t.Fatal("a refused request changed the settings")
	}
	r := e.call(c, "POST", "/api/admin/settings", `{"mode":"inline","size":1}`, nil)
	m := decode(t, r)
	if r.StatusCode != 200 || e.store.Get().Mode != "inline" {
		t.Fatalf("save: %d %v", r.StatusCode, m)
	}
	if got := m["settings"].(map[string]any)["effectiveSize"].(float64); got != settings.MinSize("inline", "bottom") {
		t.Fatalf("size below minimum not clamped: %v", got)
	}
}

func TestSettingsRefusals(t *testing.T) {
	e := setup(t, "")
	c := e.client()
	login(t, e, c)
	for body, why := range map[string]string{
		`{"page":"html"}`: "html without a mounted file",
		`{"page":"site","siteUrl":"http://192.168.1.10:8890/"}`: "Playline itself",
		`{"color":"red"}`:         "unknown field",
		`{"position":"diagonal"}`: "bad enum",
	} {
		r := e.call(c, "POST", "/api/admin/settings", body, nil)
		if r.StatusCode != 400 {
			t.Errorf("%s: %d", why, r.StatusCode)
		}
		r.Body.Close()
	}
	r := e.call(c, "POST", "/api/admin/settings", `{"page":"site","siteUrl":"exemplo.com"}`, nil)
	if r.StatusCode != 200 || e.store.Get().SiteURL != "https://exemplo.com/" {
		t.Fatalf("site not saved: %d %+v", r.StatusCode, e.store.Get())
	}
}

func readEvent(t *testing.T, br *bufio.Reader) (string, string) {
	t.Helper()
	var name, data string
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		line = strings.TrimRight(line, "\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			name = line[7:]
		case strings.HasPrefix(line, "data: "):
			data = line[6:]
		case line == "" && name != "":
			return name, data
		}
	}
}

func TestEventsSnapshotThenChanges(t *testing.T) {
	e := setup(t, "")
	resp, err := http.Get(e.srv.URL + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	br := bufio.NewReader(resp.Body)
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		n, _ := readEvent(t, br)
		seen[n] = true
	}
	if !seen["status"] || !seen["settings"] || !seen["playback"] {
		t.Fatalf("snapshot incomplete: %v", seen)
	}

	start := time.Now()
	e.store.Update(func(s *settings.Settings) { s.Position = "left" })
	n, data := readEvent(t, br)
	if n != "settings" || !strings.Contains(data, `"position":"left"`) {
		t.Fatalf("got %s %s", n, data)
	}
	if time.Since(start) > time.Second {
		t.Fatal("settings took more than 1 s to reach the TV")
	}
	e.state.Update(func(p *state.Playback) { p.Connected, p.Status = true, "paused" })
	n, data = readEvent(t, br)
	if n != "playback" || !strings.Contains(data, `"status":"paused"`) || !strings.Contains(data, `"now":`) {
		t.Fatalf("got %s %s", n, data)
	}
}

func TestCustomPageIsSandboxed(t *testing.T) {
	e := setup(t, "<h1>oi</h1>")
	r, _ := http.Get(e.srv.URL + "/page")
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if string(body) != "<h1>oi</h1>" || !strings.Contains(r.Header.Get("Content-Security-Policy"), "sandbox allow-scripts") {
		t.Fatalf("page: %q csp=%q", body, r.Header.Get("Content-Security-Policy"))
	}
	if strings.Contains(r.Header.Get("Content-Security-Policy"), "allow-same-origin") {
		t.Fatal("custom page must not share our origin")
	}
	if e.store.Get().Page != settings.PageHTML {
		t.Fatal("a mounted page should be the initial page")
	}
	e2 := setup(t, "")
	if r, _ := http.Get(e2.srv.URL + "/page"); r.StatusCode != 404 {
		t.Fatal("no page should be 404")
	}
}

func TestPagesAndAssets(t *testing.T) {
	e := setup(t, "")
	r, _ := http.Get(e.srv.URL + "/")
	csp := r.Header.Get("Content-Security-Policy")
	if r.StatusCode != 200 || !strings.Contains(csp, "frame-ancestors 'none'") || !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("tv page: %d %q", r.StatusCode, csp)
	}
	req, _ := http.NewRequest("GET", e.srv.URL+"/assets/tv-ab1.js", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	r, _ = http.DefaultTransport.RoundTrip(req)
	if r.Header.Get("Content-Encoding") != "gzip" || !strings.Contains(r.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("asset headers: %v", r.Header)
	}
	for _, p := range []string{"/index.html", "/assets/../index.html", "/nope.js"} {
		if r, _ := http.Get(e.srv.URL + p); r.StatusCode == 200 && p != "/assets/../index.html" {
			t.Errorf("%s served", p)
		}
	}
	if r, _ := http.Get(e.srv.URL + "/favicon.svg"); r.StatusCode != 200 {
		t.Fatal("favicon")
	}
}

func TestJamAndDisconnect(t *testing.T) {
	e := setup(t, "")
	c := e.client()
	if r, _ := http.Get(e.srv.URL + "/api/jam.svg"); r.StatusCode != 404 {
		t.Fatal("jam QR without a link")
	}
	r := e.call(c, "POST", "/api/jam", `{"link":"Entra na minha Jam! https://spotify.link/AbC"}`, nil)
	if r.StatusCode != 200 || e.store.Get().JamLink != "https://spotify.link/AbC" {
		t.Fatalf("jam: %d %q", r.StatusCode, e.store.Get().JamLink)
	}
	if r, _ := http.Get(e.srv.URL + "/api/jam.svg"); r.StatusCode != 200 || r.Header.Get("Content-Type") != "image/svg+xml" {
		t.Fatal("jam QR")
	}
	if r := e.call(c, "POST", "/api/jam", `{"link":"https://evil.example/x"}`, nil); r.StatusCode != 400 {
		t.Fatalf("non-Spotify link accepted: %d", r.StatusCode)
	}
	if r := e.call(c, "POST", "/api/disconnect", `{}`, map[string]string{"Origin": "https://site-in-iframe.example"}); r.StatusCode != 403 {
		t.Fatal("iframe could disconnect")
	}
	if r := e.call(c, "POST", "/api/disconnect", `{}`, nil); r.StatusCode != 200 {
		t.Fatal("TV button refused")
	}
	select {
	case <-e.player.released:
	case <-time.After(time.Second):
		t.Fatal("release not called")
	}
	e.store.Update(func(s *settings.Settings) { s.Jam = false })
	if r, _ := http.Get(e.srv.URL + "/jam"); r.StatusCode != 404 {
		t.Fatal("/jam open with Jam off")
	}
}

func TestReadGuard(t *testing.T) {
	e := setup(t, "")
	if r, _ := http.Get(e.srv.URL + "/api/check-site?url=exemplo.com"); r.StatusCode != 403 {
		t.Fatal("check-site without header")
	}
	if r, _ := http.Get(e.srv.URL + "/api/suggest?q=x"); r.StatusCode != 403 {
		t.Fatal("suggest without header")
	}
}

func TestDiagOnlyFromOurPages(t *testing.T) {
	e := setup(t, "")
	if r, _ := http.Get(e.srv.URL + "/api/diag?m=oi"); r.StatusCode == 200 {
		t.Fatalf("GET diag (an <img> from any site) must be refused, got %d", r.StatusCode)
	}
	plain, _ := http.Post(e.srv.URL+"/api/diag", "text/plain", strings.NewReader("oi"))
	if plain.StatusCode != 403 {
		t.Fatalf("diag without our header: %d", plain.StatusCode)
	}
	if r := e.call(http.DefaultClient, "POST", "/api/diag", "oi", nil); r.StatusCode != 200 {
		t.Fatalf("diag from the TV page: %d", r.StatusCode)
	}
}

func TestHostAllowed(t *testing.T) {
	for host, want := range map[string]bool{
		"192.168.1.10:8080": true, "[::1]:8080": true, "localhost:8080": true, "meupc:8080": true,
		"meupc.local:8080": true, "meupc.lan": true, "tv.home.arpa": true, "": true,
		"evil.example:8080": false, "evil.example.:8080": false, "192.168.1.10.nip.io:8080": false,
		"tv.minhacasa.com": true, // ALLOWED_HOSTS
	} {
		if got := hostAllowed(host, []string{"tv.minhacasa.com"}); got != want {
			t.Errorf("%q = %v, want %v", host, got, want)
		}
	}
}

func TestPublicDomainIsRefused(t *testing.T) {
	e := setup(t, "")
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/disconnect", strings.NewReader("{}"))
	req.Host = "evil.example:8890" // a site that pointed its name at this PC (DNS rebinding)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(HeaderName, "1")
	req.Header.Set("Origin", "http://evil.example:8890")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if r.StatusCode != http.StatusMisdirectedRequest {
		t.Fatalf("got %d", r.StatusCode)
	}
	select {
	case <-e.player.released:
		t.Fatal("the device was released")
	default:
	}
}

func TestAdminStatusHidesEverythingWhenLoggedOut(t *testing.T) {
	e := setup(t, "")
	r, _ := http.Get(e.srv.URL + "/api/admin/status")
	m := decode(t, r)
	if m["loggedIn"] != false || len(m) != 1 {
		t.Fatalf("logged out status leaks: %v", m)
	}
	c := e.client()
	login(t, e, c)
	r = e.call(c, "GET", "/api/admin/status", "", nil)
	m = decode(t, r)
	if m["loggedIn"] != true || m["status"].(map[string]any)["daysLeft"].(float64) != 80 {
		t.Fatalf("status: %v", m)
	}
	if r := e.call(c, "POST", "/api/admin/logout", `{}`, nil); r.StatusCode != 200 {
		t.Fatal("logout")
	}
	r = e.call(c, "GET", "/api/admin/status", "", nil)
	if decode(t, r)["loggedIn"] != false {
		t.Fatal("still logged in after logout")
	}
}
