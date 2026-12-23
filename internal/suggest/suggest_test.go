package suggest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Recorded from the real endpoint (client=chrome, q=netflix).
const netflix = `["netflix",["netflix entrar","netflix planos","netflix login","http://netflix.com","netflix conta"],["","","","",""],[],{"google:suggestrelevance":[1000,602,601,600,560],"google:suggesttype":["QUERY","QUERY","QUERY","NAVIGATION","QUERY"]}]`

func TestParseChromeSitesFirst(t *testing.T) {
	items, err := ParseChrome([]byte(netflix))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 5 || items[0].Kind != "site" || items[0].URL != "http://netflix.com/" || items[0].Label != "netflix.com" {
		t.Fatalf("got %+v", items)
	}
	if items[1].Kind != "search" || items[1].Text != "netflix entrar" {
		t.Fatalf("got %+v", items[1])
	}
	if _, err := ParseChrome([]byte("<html>")); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestSuggestTypedAddressComesFirst(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("client") != "chrome" {
			t.Error("client=chrome missing")
		}
		w.Write([]byte(`["exemplo.com",["exemplo.com","exemplo com acento"],[],[],{"google:suggesttype":["NAVIGATION","QUERY"]}]`))
	}))
	defer srv.Close()
	s := New()
	s.SuggestURL = srv.URL
	items, err := s.Suggest(context.Background(), "exemplo.com", "")
	if err != nil {
		t.Fatal(err)
	}
	if items[0].URL != "https://exemplo.com/" || len(items) != 2 {
		t.Fatalf("got %+v", items)
	}
}

func TestSuggestNoDuplicateSiteAndCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Google answers the same site as http://www. and 7 entries in total
		w.Write([]byte(`["example.com",["http://www.example.com/","a","b","c","d","e","f"],[],[],{"google:suggesttype":["NAVIGATION","QUERY","QUERY","QUERY","QUERY","QUERY","QUERY"]}]`))
	}))
	defer srv.Close()
	s := New()
	s.SuggestURL = srv.URL
	items, err := s.Suggest(context.Background(), "example.com", "")
	if err != nil {
		t.Fatal(err)
	}
	sites := 0
	for _, it := range items {
		if it.Kind == "site" {
			sites++
		}
	}
	if sites != 1 || len(items) != MaxItems {
		t.Fatalf("want 1 site and %d items, got %+v", MaxItems, items)
	}
}

func TestFrameable(t *testing.T) {
	cases := []struct {
		h    map[string]string
		want bool
	}{
		{map[string]string{}, true},
		{map[string]string{"X-Frame-Options": "SAMEORIGIN"}, false},
		{map[string]string{"X-Frame-Options": "DENY"}, false},
		{map[string]string{"Content-Security-Policy": "default-src 'self'; frame-ancestors 'self'"}, false},
		{map[string]string{"Content-Security-Policy": "frame-ancestors *"}, true},
		{map[string]string{"Content-Security-Policy": "script-src 'self'"}, true},
	}
	for _, c := range cases {
		h := http.Header{}
		for k, v := range c.h {
			h.Set(k, v)
		}
		if got, _ := Frameable(h); got != c.want {
			t.Errorf("%v: got %v want %v", c.h, got, c.want)
		}
	}
}

func TestCheckFrame(t *testing.T) {
	blocked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
	}))
	defer blocked.Close()
	open := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer open.Close()
	s := New()
	s.allowLocal = true // the test servers listen on 127.0.0.1
	if c := s.CheckFrame(context.Background(), blocked.URL, nil); c.OK || !strings.Contains(c.Reason, "não deixa") {
		t.Fatalf("blocked: %+v", c)
	}
	if c := s.CheckFrame(context.Background(), open.URL, nil); !c.OK {
		t.Fatalf("open: %+v", c)
	}
	self := strings.TrimPrefix(open.URL, "http://")
	if c := s.CheckFrame(context.Background(), open.URL, []string{self}); c.OK {
		t.Fatal("Playline itself must be refused")
	}
	if c := s.CheckFrame(context.Background(), "http://127.0.0.1:1/", nil); !c.OK || c.Reason == "" {
		t.Fatalf("offline site should be allowed with a note: %+v", c)
	}
}

func TestCheckFrameNeverReachesThisMachine(t *testing.T) {
	hit := false
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer local.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, local.URL, http.StatusFound)
	}))
	defer redirect.Close()
	s := New()
	c := s.CheckFrame(context.Background(), local.URL, nil)
	if hit || !c.OK || !strings.Contains(c.Reason, "local") {
		t.Fatalf("a local address must not be fetched: hit=%v %+v", hit, c)
	}
	if strings.Contains(c.Reason, "127.0.0.1") {
		t.Fatalf("the reason must not echo connection details: %q", c.Reason)
	}
}

func TestGoogleResultsURL(t *testing.T) {
	if u := GoogleResultsURL("bolo de cenoura"); u != "https://www.google.com/search?igu=1&q=bolo+de+cenoura" {
		t.Fatal(u)
	}
}
