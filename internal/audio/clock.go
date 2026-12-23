// Package audio turns the Soloist's raw sound into what the TV plays.
//
//	capture (PCM) -> Clock (real time, 10 ms) -> Segments (AAC fMP4, /live/*)
//	                                           -> MP3 (/stream.mp3, for TVs without MSE)
//
// PCM everywhere is signed 16-bit little endian, 44.1 kHz, stereo.
package audio

import (
	"context"
	"sync"
	"time"
)

const (
	// SampleRate of all PCM.
	SampleRate = 44100
	// BytesPerSec of all PCM (16-bit stereo).
	BytesPerSec = SampleRate * 2 * 2
	maxQueue    = BytesPerSec     // more than 1 s waiting: drop the oldest (keeps latency down)
	prime       = BytesPerSec / 7 // after running dry, wait ~150 ms before playing again (no clicks)
	tickEvery   = 10 * time.Millisecond
)

// Sink receives PCM in real time. wallMs is when the Soloist played the first sample of pcm.
type Sink interface {
	Write(pcm []byte, wallMs float64)
}

// Clock paces captured PCM in real time: it fills gaps with silence so the TV never starves,
// drops audio that piles up, and stamps every block with the time the Soloist played it.
//
// While the Soloist is paused and nothing is waiting, the clock holds: no new audio is produced,
// so the TV can pause instantly and resume from its reserve without a gap.
type Clock struct {
	mu     sync.Mutex
	queue  [][]byte
	queued int
	primed bool
	sinks  []Sink
	paused func() bool
	now    func() time.Time

	start     time.Time
	sent      int
	holding   bool
	lastInput time.Time
}

// NewClock returns a clock. paused reports whether the Soloist is paused by the user.
func NewClock(paused func() bool, sinks ...Sink) *Clock {
	if paused == nil {
		paused = func() bool { return false }
	}
	return &Clock{sinks: sinks, paused: paused, now: time.Now}
}

// Push queues a block of captured PCM (any length, multiple of 4 bytes expected).
func (c *Clock) Push(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastInput = c.now()
	// Paused: drop silence (the Linux monitor keeps sending zeros) so the queue drains and we hold.
	if c.paused() && isSilent(chunk) {
		return
	}
	b := make([]byte, len(chunk))
	copy(b, chunk)
	c.queue = append(c.queue, b)
	c.queued += len(b)
	for c.queued > maxQueue && len(c.queue) > 1 {
		c.queued -= len(c.queue[0])
		c.queue = c.queue[1:]
	}
	if !c.primed && c.queued >= prime {
		c.primed = true
	}
}

// LastInput is when the capture last delivered anything (for the watchdog).
func (c *Clock) LastInput() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastInput
}

// Holding reports whether the clock is holding because the Soloist is paused.
func (c *Clock) Holding() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.holding
}

// Run ticks every 10 ms until ctx ends.
func (c *Clock) Run(ctx context.Context) {
	t := time.NewTicker(tickEvery)
	defer t.Stop()
	c.mu.Lock()
	c.start = c.now()
	c.mu.Unlock()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.Tick()
		}
	}
}

// Tick produces the PCM due since the last tick (exported for tests).
func (c *Clock) Tick() {
	c.mu.Lock()
	now := c.now()
	if c.start.IsZero() {
		c.start = now
	}
	if c.paused() && c.queued == 0 {
		// Hold. Restart the pacing so resuming doesn't produce a burst.
		c.holding = true
		c.primed = false
		c.start, c.sent = now, 0
		c.mu.Unlock()
		return
	}
	c.holding = false
	elapsed := now.Sub(c.start).Seconds()
	due := int(elapsed*BytesPerSec) / 4 * 4
	need := due - c.sent
	if need > BytesPerSec { // the process stalled for over a second: start over
		c.start, c.sent = now, 0
		c.mu.Unlock()
		return
	}
	if need <= 0 {
		c.mu.Unlock()
		return
	}
	wall := float64(now.UnixNano()) / 1e6
	if c.primed {
		wall -= float64(c.queued) / BytesPerSec * 1000 // when the Soloist played the first byte
	}
	out := make([]byte, need) // silence by default
	off := 0
	for c.primed && off < need && len(c.queue) > 0 {
		b := c.queue[0]
		n := copy(out[off:], b)
		off += n
		c.queued -= n
		if n == len(b) {
			c.queue = c.queue[1:]
		} else {
			c.queue[0] = b[n:]
		}
	}
	if c.queued == 0 {
		c.primed = false
	}
	c.sent = due
	sinks := c.sinks
	c.mu.Unlock()
	for _, s := range sinks {
		s.Write(out, wall)
	}
}

// isSilent reports whether a PCM block is (nearly) silent.
func isSilent(pcm []byte) bool {
	for i := 0; i+1 < len(pcm); i += 2 {
		v := int16(uint16(pcm[i]) | uint16(pcm[i+1])<<8)
		if v > 8 || v < -8 {
			return false
		}
	}
	return true
}
