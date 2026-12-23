// Package lyrics finds synced lyrics on LRCLIB (lrclib.net) for the TV, so the TV makes one small
// request per song instead of talking to the internet itself.
package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Line is one timed line.
type Line struct {
	T    int64  `json:"t"` // ms from the start of the song
	Text string `json:"text"`
}

// Song is what LRCLIB needs to find a song.
type Song struct {
	URI, Name, Artists, Album string
	DurationMs                int64
}

// Service caches the last 40 songs.
type Service struct {
	Base   string
	Client *http.Client
	Log    func(format string, args ...any) // optional: failed lookups

	mu    sync.Mutex
	cache map[string]*entry
	order []string
}

type entry struct {
	lines   []Line
	ready   chan struct{}
	err     error // the lookup failed (no internet, LRCLIB down): not the same as "no lyrics"
	fetched time.Time
}

// ErrUnavailable means LRCLIB could not be asked right now; asking again later may work.
var ErrUnavailable = errors.New("LRCLIB não respondeu")

const cacheSize = 40

// New returns a Service using lrclib.net.
func New() *Service {
	return &Service{Base: "https://lrclib.net", Client: &http.Client{Timeout: 10 * time.Second}, cache: map[string]*entry{}}
}

// Get returns the lines for song (empty when there are none). Concurrent calls share one lookup.
// A failed lookup (no internet) returns ErrUnavailable, never "no lyrics", and is retried by the
// first call after 30 s.
func (s *Service) Get(ctx context.Context, song Song) ([]Line, error) {
	s.mu.Lock()
	e, ok := s.cache[song.URI]
	if ok && e.err != nil && time.Since(e.fetched) > 30*time.Second {
		delete(s.cache, song.URI)
		ok = false
	}
	if !ok {
		e = &entry{ready: make(chan struct{})}
		s.cache[song.URI] = e
		s.order = append(s.order, song.URI)
		for len(s.order) > cacheSize {
			delete(s.cache, s.order[0])
			s.order = s.order[1:]
		}
		s.mu.Unlock()
		go s.fill(e, song)
	} else {
		s.mu.Unlock()
	}
	select {
	case <-e.ready:
		if e.err != nil {
			return nil, e.err
		}
		return e.lines, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Service) fill(e *entry, song Song) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	lines, err := s.find(ctx, song)
	if err != nil {
		if s.Log != nil {
			s.Log("Letra de \"%s\": %v (tento de novo em 30 s)", song.Name, err)
		}
		err = fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	s.mu.Lock()
	e.lines, e.err, e.fetched = lines, err, time.Now()
	s.mu.Unlock()
	close(e.ready)
}

type result struct {
	Duration     float64 `json:"duration"`
	SyncedLyrics string  `json:"syncedLyrics"`
	Instrumental bool    `json:"instrumental"`
}

func (s *Service) find(ctx context.Context, song Song) ([]Line, error) {
	artist := strings.TrimSpace(strings.Split(song.Artists, ",")[0])
	dur := int(math.Round(float64(song.DurationMs) / 1000))
	var got result
	code, err := s.getJSON(ctx, "/api/get?"+url.Values{
		"track_name": {song.Name}, "artist_name": {artist}, "album_name": {song.Album}, "duration": {strconv.Itoa(dur)},
	}.Encode(), &got)
	if err != nil {
		return nil, err
	}
	if code == http.StatusOK && (got.SyncedLyrics != "" || got.Instrumental) {
		return ParseLRC(got.SyncedLyrics), nil
	}
	var list []result
	if _, err := s.getJSON(ctx, "/api/search?"+url.Values{"track_name": {CleanName(song.Name)}, "artist_name": {artist}}.Encode(), &list); err != nil {
		return nil, err
	}
	best, bestDiff := "", 6.0
	for _, r := range list {
		if d := math.Abs(r.Duration - float64(dur)); r.SyncedLyrics != "" && d <= 5 && d < bestDiff {
			best, bestDiff = r.SyncedLyrics, d
		}
	}
	return ParseLRC(best), nil
}

func (s *Service) getJSON(ctx context.Context, path string, v any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.Base+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "playline-tv (https://github.com/ansjdev/playline-tv)")
	resp, err := s.Client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return resp.StatusCode, nil
	}
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, errors.New("lrclib: HTTP " + resp.Status)
	}
	return resp.StatusCode, json.NewDecoder(resp.Body).Decode(v)
}

var (
	tagRe  = regexp.MustCompile(`\[(\d+):(\d+(?:\.\d+)?)\]`)
	anyTag = regexp.MustCompile(`\[[^\]]*\]`)
	dashRe = regexp.MustCompile(`(?i)\s+[-–]\s+.*(remaster|live|ao vivo|mono|stereo|edit|version|vers[ãa]o|remix|mix).*$`)
	parRe  = regexp.MustCompile(`(?i)\s*[(\[][^)\]]*(remaster|live|ao vivo|feat|with|version|edit|mono)[^)\]]*[)\]]`)
)

// ParseLRC reads "[mm:ss.xx] text" lines, sorted by time.
func ParseLRC(txt string) []Line {
	out := []Line{}
	for _, line := range strings.Split(strings.ReplaceAll(txt, "\r", ""), "\n") {
		text := strings.TrimSpace(anyTag.ReplaceAllString(line, ""))
		for _, m := range tagRe.FindAllStringSubmatch(line, -1) {
			min, _ := strconv.Atoi(m[1])
			sec, _ := strconv.ParseFloat(m[2], 64)
			out = append(out, Line{T: int64(math.Round((float64(min)*60 + sec) * 1000)), Text: text})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].T < out[j].T })
	return out
}

// CleanName drops " - Remastered 2011", "(Live)", "(feat. X)"… for the fuzzy search.
func CleanName(s string) string {
	return strings.TrimSpace(parRe.ReplaceAllString(dashRe.ReplaceAllString(s, ""), ""))
}
