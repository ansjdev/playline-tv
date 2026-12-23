// Package httpapi serves the TV page, /admin, the live audio and the JSON/SSE API.
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"sync"
	"time"

	"github.com/ansjdev/playline-tv/internal/auth"
	"github.com/ansjdev/playline-tv/internal/config"
	"github.com/ansjdev/playline-tv/internal/lyrics"
	"github.com/ansjdev/playline-tv/internal/settings"
	"github.com/ansjdev/playline-tv/internal/soloist"
	"github.com/ansjdev/playline-tv/internal/state"
	"github.com/ansjdev/playline-tv/internal/suggest"
)

// Player is the part of the Soloist manager the API uses.
type Player interface {
	Release(ctx context.Context, reason string)
	Renew(ctx context.Context) error
	Status() soloist.Status
}

// Live serves /live/* (the audio segments).
type Live interface {
	Handle(w http.ResponseWriter, r *http.Request) bool
}

// Deps are the server's collaborators. Live, MP3, Lyrics and Suggest may be nil (tests, --no-soloist).
type Deps struct {
	Config   *config.Config
	Settings *settings.Store
	State    *state.Store
	Auth     *auth.Guard
	Player   Player
	Live     Live
	MP3      http.Handler
	Lyrics   *lyrics.Service
	Suggest  *suggest.Service
	Web      fs.FS // the built front (web/dist)
	Version  string
	Address  func() string   // "http://192.168.1.10:8080", what the TV opens
	Notes    func() []string // current warnings (doctor's short check, no virtual output…)
	Health   func() map[string]any
	Log      func(format string, args ...any)
}

// Server is the HTTP handler.
type Server struct {
	d      Deps
	mux    *http.ServeMux
	hub    *hub
	tracks *recentTracks
	diag   *limiter
	static *staticFiles
	ctx    context.Context

	jamMu  sync.Mutex
	jamFor string
	jamSVG []byte
}

// New builds the server. ctx bounds background work started by requests (release, renew).
// Stretch returns the handler for STRETCH_PORT, with the same collaborators.
func (s *Server) Stretch() http.Handler { return NewStretch(s.d) }

func New(ctx context.Context, d Deps) *Server {
	if d.Log == nil {
		d.Log = func(string, ...any) {}
	}
	if d.Notes == nil {
		d.Notes = func() []string { return nil }
	}
	if d.Address == nil {
		d.Address = func() string { return "" }
	}
	s := &Server{d: d, mux: http.NewServeMux(), hub: newHub(), tracks: newRecentTracks(20),
		diag: newLimiter(30, time.Minute), static: newStatic(d.Web), ctx: ctx}
	s.routes()
	d.State.OnChange(func(p state.Playback) {
		if p.Track != nil && s.tracks.add(*p.Track) && d.Lyrics != nil {
			song := songOf(*p.Track)
			go func() { _, _ = d.Lyrics.Get(ctx, song) }() // warm the cache before the TV asks
		}
		s.hub.publish("playback", withNow(p))
	})
	d.Settings.OnChange(func(v settings.Settings) { s.hub.publish("settings", s.publicSettings(v)) })
	go s.watchStatus(ctx)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !hostAllowed(r.Host, s.d.Config.AllowedHosts) {
		http.Error(w, "Playline: abra pelo IP deste computador (ou ponha este nome em ALLOWED_HOSTS).", http.StatusMisdirectedRequest)
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	m := s.mux
	// pages
	m.HandleFunc("GET /{$}", s.page("index.html"))
	m.HandleFunc("GET /admin", s.page("admin.html"))
	m.HandleFunc("GET /jam", s.jamPage)
	m.HandleFunc("GET /page", s.customPage)
	m.HandleFunc("GET /assets/", s.asset)
	m.HandleFunc("GET /", s.rootFile)

	// audio
	m.HandleFunc("GET /live/", s.live)
	m.HandleFunc("GET /stream.mp3", s.mp3)

	// TV API
	m.HandleFunc("GET /api/events", s.serveEvents)
	m.HandleFunc("GET /api/state", s.getState)
	m.HandleFunc("GET /api/lyrics", s.getLyrics)
	m.HandleFunc("GET /api/jam.svg", s.jamQR)
	m.HandleFunc("GET /api/jampage.svg", s.jamPageQR)
	m.HandleFunc("POST /api/jam", s.guard(false, s.setJam))
	m.HandleFunc("POST /api/disconnect", s.guard(false, s.disconnect))
	m.HandleFunc("POST /api/diag", s.readGuard(s.postDiag))
	m.HandleFunc("GET /api/health", s.health)
	m.HandleFunc("GET /api/suggest", s.readGuard(s.getSuggest))
	m.HandleFunc("GET /api/check-site", s.readGuard(s.checkSite))

	// admin
	m.HandleFunc("POST /api/admin/login", s.guard(false, s.login))
	m.HandleFunc("POST /api/admin/logout", s.guard(false, s.logout))
	m.HandleFunc("GET /api/admin/status", s.adminStatus)
	m.HandleFunc("POST /api/admin/settings", s.guard(true, s.saveSettings))
	m.HandleFunc("POST /api/admin/renew", s.guard(true, s.renew))
}

// ---- shared views ---------------------------------------------------------------------------

// PublicSettings is what the TV and /admin receive.
type PublicSettings struct {
	settings.Settings
	EffectiveSize float64 `json:"effectiveSize"`
	StretchPort   int     `json:"stretchPort"` // where the TV opens the site when "stretch" is on
	SizeMin       float64 `json:"sizeMin"`
	SizeMax       float64 `json:"sizeMax"`
	HasHTML       bool    `json:"hasHTML"`
}

func (s *Server) publicSettings(v settings.Settings) PublicSettings {
	if !v.Jam {
		v.JamLink = ""
	}
	return PublicSettings{Settings: v, EffectiveSize: v.EffectiveSize(), SizeMin: settings.MinSize(v.Mode, v.Position),
		SizeMax: settings.MaxSize(v.Position), HasHTML: s.d.Config.HasPage(), StretchPort: s.d.Config.StretchPort}
}

// Status is the server status shown on the TV and in /admin.
type Status struct {
	Version    string   `json:"version"`
	DeviceName string   `json:"deviceName"`
	Address    string   `json:"address"`
	Running    bool     `json:"running"`
	Problem    string   `json:"problem"`
	Notes      []string `json:"notes"`
	DaysLeft   int      `json:"daysLeft"`
	RenewError string   `json:"renewError,omitempty"`
}

func (s *Server) status() Status {
	st := Status{Version: s.d.Version, DeviceName: s.d.Config.DeviceName, Address: s.d.Address(), Notes: s.d.Notes(), DaysLeft: -1}
	if st.Notes == nil {
		st.Notes = []string{}
	}
	if s.d.Player != nil {
		ps := s.d.Player.Status()
		st.Running, st.Problem, st.DaysLeft, st.RenewError = ps.Running, ps.Problem, ps.DaysLeft, ps.RenewError
	}
	return st
}

// watchStatus publishes the status when it changes (checked every 2 s; it changes rarely).
func (s *Server) watchStatus(ctx context.Context) {
	var last []byte
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		data, _ := json.Marshal(s.status())
		if !bytes.Equal(data, last) {
			last = data
			s.hub.publish("status", json.RawMessage(data))
		}
	}
}

type playbackView struct {
	state.Playback
	Now int64 `json:"now"` // server clock, so the TV can line its clock up with ours
}

func withNow(p state.Playback) playbackView {
	return playbackView{Playback: p, Now: time.Now().UnixMilli()}
}

// ---- small helpers --------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

type recentTracks struct {
	mu    sync.Mutex
	max   int
	byURI map[string]state.Track
	order []string
}

func newRecentTracks(max int) *recentTracks {
	return &recentTracks{max: max, byURI: map[string]state.Track{}}
}

// add remembers t and reports whether it is new.
func (r *recentTracks) add(t state.Track) bool {
	if t.URI == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, seen := r.byURI[t.URI]
	r.byURI[t.URI] = t
	if !seen {
		r.order = append(r.order, t.URI)
		for len(r.order) > r.max {
			delete(r.byURI, r.order[0])
			r.order = r.order[1:]
		}
	}
	return !seen
}

func (r *recentTracks) get(uri string) (state.Track, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.byURI[uri]
	return t, ok
}

func songOf(t state.Track) lyrics.Song {
	return lyrics.Song{URI: t.URI, Name: t.Name, Artists: t.Artists, Album: t.Album, DurationMs: t.DurationMs}
}

// limiter allows n events per window per key (the TV's diagnostic log lines).
type limiter struct {
	mu     sync.Mutex
	n      int
	window time.Duration
	hits   map[string][]time.Time
}

func newLimiter(n int, window time.Duration) *limiter {
	return &limiter{n: n, window: window, hits: map[string][]time.Time{}}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	h := l.hits[key]
	for len(h) > 0 && now.Sub(h[0]) > l.window {
		h = h[1:]
	}
	if len(h) >= l.n {
		l.hits[key] = h
		return false
	}
	l.hits[key] = append(h, now)
	if len(l.hits) > 1000 {
		l.hits = map[string][]time.Time{}
	}
	return true
}
