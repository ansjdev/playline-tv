// Package state keeps what is playing, as reported by the Soloist, and tells listeners when it
// changes.
package state

import (
	"sync"
	"time"
)

// Track is the current song.
type Track struct {
	URI        string       `json:"uri"`
	Name       string       `json:"name"`
	Artists    string       `json:"artists"`
	Album      string       `json:"album"`
	Cover      string       `json:"cover"`
	DurationMs int64        `json:"durationMs"`
	Colors     [][3]float64 `json:"colors,omitempty"` // 3 dark colors from the cover, filled in later
}

// Playback is the Soloist's view of playback.
type Playback struct {
	Connected  bool    `json:"connected"`
	Active     bool    `json:"active"`
	Playing    bool    `json:"playing"`
	Status     string  `json:"status"` // idle, playing, buffering, paused, stopped
	Track      *Track  `json:"track"`
	PositionMs int64   `json:"positionMs"`
	PositionAt int64   `json:"positionAt"` // ms, server clock
	Speed      float64 `json:"speed"`
	Volume     int     `json:"volume"`
	Next       *Track  `json:"next"` // the song after this one, from the Soloist's queue; nil if unknown

	upcoming [5]*Track // the first songs of the queue, to pick Next again when the track changes
}

// SetUpcoming keeps the first songs of the Soloist's queue and picks the next one.
func (p *Playback) SetUpcoming(list []*Track) {
	p.upcoming = [5]*Track{}
	copy(p.upcoming[:], list)
	p.PickNext()
}

// PickNext sets Next to the song after the one playing. The queue and the track change come as
// separate events, in either order: if the queue still lists the song now playing, the next one
// is the entry after it. An entry without a name (no metadata yet) leaves Next unknown.
func (p *Playback) PickNext() {
	p.Next = nil
	at := 0
	if p.Track != nil {
		for i, t := range p.upcoming {
			if t != nil && t.URI == p.Track.URI {
				at = i + 1
				break
			}
		}
	}
	if at < len(p.upcoming) {
		if t := p.upcoming[at]; t != nil && t.Name != "" {
			p.Next = t
		}
	}
}

// Empty is the state with nobody connected.
func Empty() Playback {
	return Playback{Status: "idle", Volume: 100, PositionAt: time.Now().UnixMilli()}
}

// Paused reports whether someone connected paused the music (the audio clock holds).
func (p Playback) Paused() bool { return p.Connected && p.Status == "paused" }

// Store holds the playback state.
type Store struct {
	mu            sync.Mutex
	cur           Playback
	lastPlayingAt time.Time
	listeners     []func(Playback)
}

// NewStore starts empty.
func NewStore() *Store { return &Store{cur: Empty(), lastPlayingAt: time.Now()} }

// Get returns a copy (the Track pointer is shared but never mutated in place).
func (s *Store) Get() Playback {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur
}

// LastPlayingAt is the last time music was playing (or someone connected).
func (s *Store) LastPlayingAt() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastPlayingAt
}

// Update changes the state and notifies listeners if anything changed.
func (s *Store) Update(fn func(*Playback)) {
	s.mu.Lock()
	before := s.cur
	fn(&s.cur)
	if s.cur.Playing {
		s.lastPlayingAt = time.Now()
	}
	if s.cur.Connected && !before.Connected {
		s.lastPlayingAt = time.Now()
	}
	after := s.cur
	ls := append([]func(Playback){}, s.listeners...)
	s.mu.Unlock()
	if !same(before, after) {
		for _, l := range ls {
			l(after)
		}
	}
}

// Reset goes back to "nobody connected", keeping the volume.
func (s *Store) Reset() {
	s.Update(func(p *Playback) {
		v := p.Volume
		*p = Empty()
		p.Volume = v
	})
}

// OnChange registers a listener.
func (s *Store) OnChange(fn func(Playback)) {
	s.mu.Lock()
	s.listeners = append(s.listeners, fn)
	s.mu.Unlock()
}

// SetColors attaches cover colors to the current track if it is still uri.
func (s *Store) SetColors(uri string, colors [][3]float64) {
	s.Update(func(p *Playback) {
		if p.Track != nil && p.Track.URI == uri {
			t := *p.Track
			t.Colors = colors
			p.Track = &t
		}
	})
}

func same(a, b Playback) bool {
	if !sameTrack(a.Track, b.Track) || !sameTrack(a.Next, b.Next) {
		return false
	}
	a.Track, b.Track, a.Next, b.Next = nil, nil, nil, nil
	a.upcoming, b.upcoming = [5]*Track{}, [5]*Track{} // not sent: only Next matters
	return a == b
}

func sameTrack(a, b *Track) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.URI == b.URI && a.Name == b.Name && a.Artists == b.Artists && a.Cover == b.Cover && len(a.Colors) == len(b.Colors)
}
