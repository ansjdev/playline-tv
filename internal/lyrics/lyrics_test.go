package lyrics

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseLRC(t *testing.T) {
	got := ParseLRC("[ar: X]\n[00:12.50]Hello\n[00:05.00][01:00.00]Again\n[00:20.00]\nno tag\n")
	want := []Line{{5000, "Again"}, {12500, "Hello"}, {20000, ""}, {60000, "Again"}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("line %d: %+v want %+v", i, got[i], want[i])
		}
	}
}

func TestCleanName(t *testing.T) {
	cases := map[string]string{
		"Song - Remastered 2011":   "Song",
		"Song (feat. Someone)":     "Song",
		"Song (Ao Vivo)":           "Song",
		"Plain":                    "Plain",
		"Two Words - Live at Home": "Two Words",
	}
	for in, want := range cases {
		if got := CleanName(in); got != want {
			t.Errorf("CleanName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGetUsesExactThenSearchAndCaches(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/api/get":
			http.NotFound(w, r)
		case "/api/search":
			if r.URL.Query().Get("track_name") != "Song" {
				t.Errorf("search should use the clean name, got %q", r.URL.Query().Get("track_name"))
			}
			w.Write([]byte(`[{"duration":300,"syncedLyrics":"[00:01.00]far"},{"duration":181,"syncedLyrics":"[00:01.00]close"}]`))
		}
	}))
	defer srv.Close()
	s := New()
	s.Base = srv.URL
	song := Song{URI: "u1", Name: "Song (Live)", Artists: "A, B", DurationMs: 180_000}
	lines, err := s.Get(context.Background(), song)
	if err != nil || len(lines) != 1 || lines[0].Text != "close" {
		t.Fatalf("got %+v %v", lines, err)
	}
	s.Get(context.Background(), song)
	if calls.Load() != 2 {
		t.Fatalf("expected 2 HTTP calls (get+search), cached after; got %d", calls.Load())
	}
}

func TestFailureIsAnErrorAndIsRetried(t *testing.T) {
	var down atomic.Bool
	down.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "busy", http.StatusBadGateway)
			return
		}
		w.Write([]byte(`{"duration":180,"syncedLyrics":"[00:01.00]oi"}`))
	}))
	defer srv.Close()
	s := New()
	s.Base = srv.URL
	logged := 0
	s.Log = func(string, ...any) { logged++ }
	song := Song{URI: "u", Name: "n", Artists: "a", DurationMs: 180_000}
	if lines, err := s.Get(context.Background(), song); !errors.Is(err, ErrUnavailable) || lines != nil {
		t.Fatalf("a failed lookup must be an error, not \"no lyrics\": %v %v", lines, err)
	}
	if logged != 1 {
		t.Fatalf("logged %d", logged)
	}
	down.Store(false)
	s.mu.Lock()
	s.cache["u"].fetched = time.Now().Add(-time.Minute) // 30 s later
	s.mu.Unlock()
	if lines, err := s.Get(context.Background(), song); err != nil || len(lines) != 1 {
		t.Fatalf("should be retried: %v %v", lines, err)
	}
}

func TestNoLyricsIsEmptyNotError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "search") {
			w.Write([]byte(`[]`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	s := New()
	s.Base = srv.URL
	lines, err := s.Get(context.Background(), Song{URI: "x", Name: "n"})
	if err != nil || lines == nil || len(lines) != 0 {
		t.Fatalf("got %v %v", lines, err)
	}
}
