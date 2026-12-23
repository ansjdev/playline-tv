package soloist

import (
	"encoding/json"
	"regexp"

	"github.com/ansjdev/playline-tv/internal/state"
)

// Message is one event from the Soloist WebSocket API.
type Message struct {
	Type     string          `json:"type"`
	LoggedIn *bool           `json:"logged_in"`
	IsActive *bool           `json:"is_active"`
	Status   string          `json:"status"`
	Position *Position       `json:"position"`
	Item     json.RawMessage `json:"item"`
	Volume   *float64        `json:"volume"`
	Context  *struct {
		URI string `json:"uri"`
	} `json:"context"`
	Message  string       `json:"message"`
	Upcoming []QueueEntry `json:"upcoming"` // queue_changed: the next songs, in order
}

// QueueEntry is one song of the Soloist's play queue.
type QueueEntry struct {
	Source string          `json:"source"` // context, queue or autoplay
	Item   json.RawMessage `json:"item"`
}

// Position is the Soloist's playback position.
type Position struct {
	PositionMs  *int64   `json:"position_ms"`
	TimestampMs *int64   `json:"timestamp_ms"`
	Speed       *float64 `json:"speed"`
}

type entity struct {
	URI         string `json:"uri"`
	Decorations struct {
		Identity struct {
			Name string `json:"name"`
		} `json:"identity"`
		VisualIdentity struct {
			Cover []struct {
				Size string `json:"size"`
				URL  string `json:"url"`
			} `json:"cover"`
		} `json:"visual_identity"`
		Creators []struct {
			Name   string  `json:"name"`
			Entity *entity `json:"entity"`
		} `json:"creators"`
		Parent *struct {
			Entity *entity `json:"entity"`
		} `json:"parent"`
		Playback struct {
			DurationMs int64 `json:"duration_ms"`
		} `json:"playback"`
	} `json:"decorations"`
}

// ReadItem converts a Soloist item into a Track. The cover prefers the ~300 px size: enough for
// the TV, lighter than 640 px.
func ReadItem(raw json.RawMessage) *state.Track {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var e entity
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil
	}
	d := e.Decorations
	cover := ""
	for _, size := range []string{"default", "large", "small", "xlarge"} {
		for _, c := range d.VisualIdentity.Cover {
			if c.Size == size && cover == "" {
				cover = c.URL
			}
		}
	}
	if cover == "" && len(d.VisualIdentity.Cover) > 0 {
		cover = d.VisualIdentity.Cover[0].URL
	}
	var artists []string
	for _, c := range d.Creators {
		n := c.Name
		if c.Entity != nil && c.Entity.Decorations.Identity.Name != "" {
			n = c.Entity.Decorations.Identity.Name
		}
		if n != "" {
			artists = append(artists, n)
		}
	}
	album := ""
	if d.Parent != nil && d.Parent.Entity != nil {
		album = d.Parent.Entity.Decorations.Identity.Name
	}
	return &state.Track{
		URI:        e.URI,
		Name:       d.Identity.Name,
		Artists:    join(artists),
		Album:      album,
		Cover:      cover,
		DurationMs: d.Playback.DurationMs,
	}
}

func join(s []string) string {
	out := ""
	for i, v := range s {
		if i > 0 {
			out += ", "
		}
		out += v
	}
	return out
}

var jamRe = regexp.MustCompile(`(?i)social[-_]?session[:/]([A-Za-z0-9]+)`)

// Apply updates p with one Soloist message. It returns a Jam link if the message revealed one.
func Apply(p *state.Playback, m Message, nowMs int64) (jam string) {
	setPosition := func(pos *Position) {
		if pos == nil {
			return
		}
		if pos.PositionMs != nil {
			p.PositionMs = *pos.PositionMs
		}
		if pos.TimestampMs != nil {
			p.PositionAt = *pos.TimestampMs
		} else {
			p.PositionAt = nowMs
		}
		if pos.Speed != nil {
			p.Speed = *pos.Speed
		}
	}
	setStatus := func(s string) {
		if s == "" {
			return
		}
		p.Status = s
		p.Playing = s == "playing" || s == "buffering"
	}
	detectJam := func() {
		if m.Context == nil {
			return
		}
		if mm := jamRe.FindStringSubmatch(m.Context.URI); mm != nil {
			jam = "https://open.spotify.com/socialsession/" + mm[1]
		}
	}
	switch m.Type {
	case "auth_state":
		p.Connected = m.LoggedIn != nil && *m.LoggedIn
		p.Active = m.IsActive != nil && *m.IsActive
		if !p.Connected {
			v := p.Volume
			*p = state.Empty()
			p.Volume = v
		}
	case "device_changed":
		p.Active = m.IsActive != nil && *m.IsActive
	case "playback_state":
		p.Connected = true
		if m.IsActive != nil {
			p.Active = *m.IsActive
		}
		setStatus(m.Status)
		setPosition(m.Position)
		if m.Item != nil {
			p.Track = ReadItem(m.Item)
		}
		if m.Volume != nil {
			p.Volume = int(*m.Volume)
		}
		detectJam()
	case "track_changed":
		p.Track = ReadItem(m.Item)
	case "context_changed":
		detectJam()
	case "playback_changed":
		setStatus(m.Status)
	case "position_sync":
		setPosition(m.Position)
	case "volume_changed":
		if m.Volume != nil {
			p.Volume = int(*m.Volume)
		}
	case "queue_changed":
		list := make([]*state.Track, 0, 5)
		for _, e := range m.Upcoming {
			if len(list) == cap(list) {
				break
			}
			list = append(list, ReadItem(e.Item))
		}
		p.SetUpcoming(list)
	}
	p.PickNext() // the track may have changed
	return jam
}
