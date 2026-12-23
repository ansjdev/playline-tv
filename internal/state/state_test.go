package state

import "testing"

func TestUpdateNotifiesOnlyOnChange(t *testing.T) {
	s := NewStore()
	n := 0
	s.OnChange(func(Playback) { n++ })
	s.Update(func(p *Playback) { p.Connected = true })
	s.Update(func(p *Playback) { p.Connected = true })
	if n != 1 {
		t.Fatalf("notified %d times", n)
	}
	s.Update(func(p *Playback) { p.Track = &Track{URI: "a"} })
	s.Update(func(p *Playback) { p.Track = &Track{URI: "a"} }) // same content, new pointer
	if n != 2 {
		t.Fatalf("notified %d times", n)
	}
	s.SetColors("a", [][3]float64{{.1, .2, .3}})
	if n != 3 || len(s.Get().Track.Colors) != 1 {
		t.Fatalf("colors not applied: %d %+v", n, s.Get().Track)
	}
	s.SetColors("other", [][3]float64{{1, 1, 1}})
	if n != 3 {
		t.Fatal("colors for an old track must be ignored")
	}
	s.Update(func(p *Playback) { p.Volume = 40 })
	s.Reset()
	if g := s.Get(); g.Connected || g.Volume != 40 {
		t.Fatalf("reset: %+v", g)
	}
}

func TestPaused(t *testing.T) {
	p := Empty()
	p.Status = "paused"
	if p.Paused() {
		t.Fatal("paused without connection")
	}
	p.Connected = true
	if !p.Paused() {
		t.Fatal("should be paused")
	}
}

func TestQueueNotifiesOnlyWhenTheNextSongChanges(t *testing.T) {
	s := NewStore()
	n := 0
	s.OnChange(func(Playback) { n++ })
	s.Update(func(p *Playback) { p.Track = &Track{URI: "a", Name: "A"} })
	s.Update(func(p *Playback) { p.SetUpcoming([]*Track{{URI: "b", Name: "B"}, {URI: "c", Name: "C"}}) })
	if n != 2 || s.Get().Next == nil || s.Get().Next.URI != "b" {
		t.Fatalf("next: %d %+v", n, s.Get().Next)
	}
	// the rest of the queue changes, the next song stays: the TV hears nothing
	s.Update(func(p *Playback) { p.SetUpcoming([]*Track{{URI: "b", Name: "B"}, {URI: "z", Name: "Z"}}) })
	if n != 2 {
		t.Fatalf("notified for a hidden change: %d", n)
	}
}
