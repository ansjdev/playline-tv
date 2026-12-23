// Package settings holds everything about the screen. It is changed live from /admin (or the
// start screen), saved to settings.json and pushed to the TV without restarting anything.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Page kinds.
const (
	PageNone = ""     // start screen: search Google or type an address
	PageSite = "site" // the saved link, in an iframe
	PageHTML = "html" // the custom HTML mounted when the container/folder was created
)

// Settings is what /admin edits.
type Settings struct {
	Page           string  `json:"page"`
	SiteURL        string  `json:"siteUrl"`
	Interactive    bool    `json:"interactive"`
	Stretch        bool    `json:"stretch"`  // serve the site through Playline and stretch its fixed-size stage
	Position       string  `json:"position"` // bottom, top, left, right
	Mode           string  `json:"mode"`     // full, inline, hidden
	Size           float64 `json:"size"`     // rem at 1920x1080; 0 = the minimum for mode+position
	Lyrics         bool    `json:"lyrics"`
	UpNext         bool    `json:"upNext"` // "A seguir": the next song of the queue, under the artist
	Jam            bool    `json:"jam"`
	JamLink        string  `json:"jamLink"`
	IdleReleaseMin int     `json:"idleReleaseMin"` // 0 = never
}

// Defaults are the settings of a fresh install: the player as it always looked.
func Defaults() Settings {
	return Settings{Position: "bottom", Mode: "full", Lyrics: true, UpNext: true, Jam: true, IdleReleaseMin: 30}
}

// MinSize returns the smallest player size (rem) for a mode and position. The full horizontal
// bar keeps today's height (7.5rem).
func MinSize(mode, position string) float64 {
	vertical := position == "left" || position == "right"
	switch {
	case mode == "inline" && vertical:
		return 5.5 // a thin rail, as wide as the cover
	case mode == "inline":
		return 3.5
	case vertical:
		return 22
	default:
		return 7.5
	}
}

// MaxSize is the biggest allowed size.
func MaxSize(position string) float64 {
	if position == "left" || position == "right" {
		return 48
	}
	return 20
}

// EffectiveSize returns Size clamped to [MinSize, MaxSize], with 0 meaning the minimum.
func (s Settings) EffectiveSize() float64 {
	min, max := MinSize(s.Mode, s.Position), MaxSize(s.Position)
	if s.Size < min {
		return min
	}
	if s.Size > max {
		return max
	}
	return s.Size
}

// Validate normalizes s and returns an error describing the first invalid field.
func (s *Settings) Validate() error {
	switch s.Page {
	case PageNone, PageSite, PageHTML:
	default:
		return fmt.Errorf("página inválida: %q", s.Page)
	}
	switch s.Position {
	case "bottom", "top", "left", "right":
	default:
		return fmt.Errorf("posição inválida: %q", s.Position)
	}
	switch s.Mode {
	case "full", "inline", "hidden":
	default:
		return fmt.Errorf("modo inválido: %q", s.Mode)
	}
	if math.IsNaN(s.Size) || math.IsInf(s.Size, 0) || s.Size < 0 {
		return errors.New("tamanho inválido")
	}
	s.Size = math.Round(s.Size*2) / 2 // steps of 0.5rem
	if s.Size != 0 {
		s.Size = s.EffectiveSize()
	}
	switch s.IdleReleaseMin {
	case 0, 15, 30, 60:
	default:
		return fmt.Errorf("tempo para liberar inválido: %d", s.IdleReleaseMin)
	}
	if s.SiteURL != "" {
		u, err := NormalizeURL(s.SiteURL)
		if err != nil {
			return err
		}
		s.SiteURL = u
	}
	if s.Page == PageSite && s.SiteURL == "" {
		s.Page = PageNone
	}
	if s.JamLink != "" && !IsJamLink(s.JamLink) {
		return errors.New("esse não parece um link de Jam do Spotify")
	}
	return nil
}

// NormalizeURL turns what someone typed into an absolute http(s) URL:
// "exemplo.com" -> "https://exemplo.com/", "192.168.0.10:3000" -> "http://192.168.0.10:3000/".
func NormalizeURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("endereço vazio")
	}
	if !strings.Contains(s, "://") {
		host := s
		if i := strings.IndexAny(host, "/?#"); i >= 0 {
			host = host[:i]
		}
		h := host
		if i := strings.LastIndex(h, ":"); i >= 0 {
			h = h[:i]
		}
		if isLocalHost(h) {
			s = "http://" + s
		} else {
			s = "https://" + s
		}
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("endereço inválido: %q", raw)
	}
	if strings.ContainsAny(u.Host, " \t") || (!strings.Contains(u.Hostname(), ".") && !isLocalHost(u.Hostname()) && u.Hostname() != "localhost") {
		return "", fmt.Errorf("endereço inválido: %q", raw)
	}
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), nil
}

// LooksLikeURL reports whether text typed in the search box is an address rather than a search.
func LooksLikeURL(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" || strings.ContainsAny(t, " \t") {
		return false
	}
	if strings.Contains(t, "://") {
		return true
	}
	_, err := NormalizeURL(t)
	if err != nil {
		return false
	}
	host := t
	if i := strings.IndexAny(host, "/?#:"); i >= 0 {
		host = host[:i]
	}
	last := host[strings.LastIndex(host, ".")+1:]
	return isLocalHost(host) || (len(last) >= 2 && !strings.ContainsAny(last, "0123456789") || isIPv4(host))
}

func isLocalHost(h string) bool {
	return h == "localhost" || isIPv4(h) || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".lan")
}

func isIPv4(h string) bool {
	parts := strings.Split(h, ".")
	if len(parts) != 4 {
		return false
	}
	for _, p := range parts {
		if p == "" || len(p) > 3 || strings.Trim(p, "0123456789") != "" {
			return false
		}
	}
	return true
}

// IsJamLink accepts Spotify share links.
func IsJamLink(link string) bool {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "spotify.link" || h == "open.spotify.com" || strings.HasSuffix(h, ".spotify.link") || h == "spotify.app.link"
}

// Store keeps the current settings, persists them and notifies listeners.
type Store struct {
	mu        sync.Mutex
	path      string
	cur       Settings
	listeners []func(Settings)
}

// Open loads settings.json from dir, or starts from defaults. hasHTML picks the custom page as
// the initial page when one was provided and nothing was saved yet.
func Open(dir string, hasHTML bool) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "settings.json"), cur: Defaults()}
	data, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if hasHTML {
			s.cur.Page = PageHTML
		}
		return s, nil
	case err != nil:
		return nil, err
	}
	loaded := Defaults()
	if err := json.Unmarshal(data, &loaded); err != nil {
		return nil, fmt.Errorf("settings.json corrompido: %w", err)
	}
	if err := loaded.Validate(); err != nil {
		return nil, fmt.Errorf("settings.json: %w", err)
	}
	s.cur = loaded
	return s, nil
}

// Get returns a copy of the current settings.
func (s *Store) Get() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur
}

// Update applies fn to a copy, validates, saves and notifies. The stored value is unchanged on error.
func (s *Store) Update(fn func(*Settings)) (Settings, error) {
	s.mu.Lock()
	next := s.cur
	fn(&next)
	if err := next.Validate(); err != nil {
		s.mu.Unlock()
		return s.cur, err
	}
	if err := s.save(next); err != nil {
		s.mu.Unlock()
		return s.cur, err
	}
	s.cur = next
	ls := append([]func(Settings){}, s.listeners...)
	s.mu.Unlock()
	for _, l := range ls {
		l(next)
	}
	return next, nil
}

// OnChange registers a listener called after every successful update.
func (s *Store) OnChange(fn func(Settings)) {
	s.mu.Lock()
	s.listeners = append(s.listeners, fn)
	s.mu.Unlock()
}

func (s *Store) save(v Settings) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// MergeJSON applies a partial JSON object (only the fields present) onto s. A new position or
// mode puts the size back to the minimum, unless the patch sets one: a size means the bar's
// height on top/bottom and its width on the sides, so the old number does not fit the new place.
func MergeJSON(s *Settings, body []byte) error {
	var patch map[string]json.RawMessage
	if err := json.Unmarshal(body, &patch); err != nil {
		return errors.New("JSON inválido")
	}
	before := *s
	known := map[string]any{
		"page": &s.Page, "siteUrl": &s.SiteURL, "interactive": &s.Interactive, "stretch": &s.Stretch, "position": &s.Position,
		"mode": &s.Mode, "size": &s.Size, "lyrics": &s.Lyrics, "upNext": &s.UpNext, "jam": &s.Jam, "jamLink": &s.JamLink,
		"idleReleaseMin": &s.IdleReleaseMin,
	}
	for k, raw := range patch {
		dst, ok := known[k]
		if !ok {
			return fmt.Errorf("ajuste desconhecido: %q", k)
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			return fmt.Errorf("valor inválido para %q", k)
		}
	}
	if _, sized := patch["size"]; !sized && (s.Position != before.Position || s.Mode != before.Mode) {
		s.Size = 0
	}
	return nil
}
