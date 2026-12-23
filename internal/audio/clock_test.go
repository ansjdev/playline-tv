package audio

import (
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (f *fakeClock) now() time.Time { return f.t }

type recorder struct {
	bytes   int
	walls   []float64
	nonZero int
}

func (r *recorder) Write(pcm []byte, wall float64) {
	r.bytes += len(pcm)
	r.walls = append(r.walls, wall)
	for _, b := range pcm {
		if b != 0 {
			r.nonZero++
		}
	}
}

func newTestClock(paused *bool) (*Clock, *fakeClock, *recorder) {
	fc := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	rec := &recorder{}
	c := NewClock(func() bool { return *paused }, rec)
	c.now = fc.now
	return c, fc, rec
}

func tone(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = 0x40
	}
	return b
}

func TestFillsSilenceInRealTime(t *testing.T) {
	paused := false
	c, fc, rec := newTestClock(&paused)
	c.Tick()
	for i := 0; i < 100; i++ { // 1 s
		fc.t = fc.t.Add(10 * time.Millisecond)
		c.Tick()
	}
	if rec.bytes != BytesPerSec || rec.nonZero != 0 {
		t.Fatalf("expected 1 s of silence, got %d bytes (%d non-zero)", rec.bytes, rec.nonZero)
	}
}

func TestPlaysQueuedAudioAfterPriming(t *testing.T) {
	paused := false
	c, fc, rec := newTestClock(&paused)
	c.Tick()
	c.Push(tone(BytesPerSec / 2))
	for i := 0; i < 50; i++ {
		fc.t = fc.t.Add(10 * time.Millisecond)
		c.Tick()
	}
	if rec.nonZero == 0 {
		t.Fatal("queued audio never played")
	}
}

func TestDropsOldestWhenQueueTooLong(t *testing.T) {
	paused := false
	c, _, _ := newTestClock(&paused)
	for i := 0; i < 30; i++ {
		c.Push(tone(BytesPerSec / 10))
	}
	if c.queued > maxQueue {
		t.Fatalf("queue %d > max %d", c.queued, maxQueue)
	}
}

func TestPausedHoldsAndProducesNothing(t *testing.T) {
	paused := false
	c, fc, rec := newTestClock(&paused)
	c.Tick()
	fc.t = fc.t.Add(100 * time.Millisecond)
	c.Tick()
	before := rec.bytes

	paused = true
	c.Push(make([]byte, 4410*4)) // silence from the monitor is dropped while paused
	for i := 0; i < 300; i++ {   // 3 s paused
		fc.t = fc.t.Add(10 * time.Millisecond)
		c.Tick()
	}
	if rec.bytes != before || !c.Holding() {
		t.Fatalf("produced %d bytes while paused (holding=%v)", rec.bytes-before, c.Holding())
	}

	paused = false
	fc.t = fc.t.Add(10 * time.Millisecond)
	c.Tick()
	fc.t = fc.t.Add(10 * time.Millisecond)
	c.Tick()
	if got := rec.bytes - before; got > BytesPerSec/50 {
		t.Fatalf("resume produced a burst of %d bytes", got)
	}
}

func TestPausedStillDrainsTheTail(t *testing.T) {
	paused := false
	c, fc, rec := newTestClock(&paused)
	c.Tick()
	c.Push(tone(BytesPerSec / 2))
	paused = true // pause arrives while half a second is still queued
	for i := 0; i < 80; i++ {
		fc.t = fc.t.Add(10 * time.Millisecond)
		c.Tick()
	}
	if rec.nonZero == 0 || !c.Holding() {
		t.Fatalf("tail not drained before holding (nonZero=%d holding=%v)", rec.nonZero, c.Holding())
	}
}

func TestWallIsWhenSoloistPlayed(t *testing.T) {
	paused := false
	c, fc, rec := newTestClock(&paused)
	c.Tick()
	c.Push(tone(BytesPerSec / 2)) // 500 ms queued
	fc.t = fc.t.Add(10 * time.Millisecond)
	c.Tick()
	nowMs := float64(fc.t.UnixNano()) / 1e6
	last := rec.walls[len(rec.walls)-1]
	if d := nowMs - last; d < 480 || d > 510 {
		t.Fatalf("wall should be ~500 ms before now, got %.0f ms", d)
	}
}
