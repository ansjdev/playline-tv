package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ansjdev/playline-tv/internal/proc"
)

// MIME of the live segments.
const MIME = `audio/mp4; codecs="mp4a.40.2"`

const (
	priming  = 1024 // AAC encoder delay, in samples
	maxMarks = 20000
	jumpMs   = 40 // a wall jump bigger than this inside a segment gets its own mark
)

// seekWaitFor is how long /live/seg waits for a fragment that is not out yet.
var seekWaitFor = 4 * time.Second

type mark struct {
	idx  int64   // sample index written to ffmpeg
	wall float64 // ms, when the Soloist played that sample
}

// WallMark is a discontinuity inside a segment: from OffsetMs on, the sound was played at Wall.
type WallMark struct {
	OffsetMs float64
	Wall     float64
}

type segment struct {
	data  []byte
	wall  float64
	marks []WallMark
}

// Segments encodes PCM into ~1 s AAC fragments (fragmented MP4), numbered like HLS. The TV asks
// for them one by one; a failed request asks for the same number again, so nothing is lost.
// Each fragment carries the time the Soloist played it (X-Wall), so the bar and lyrics follow the
// sound the TV is actually playing.
type Segments struct {
	FFmpeg  string
	Bitrate int
	Keep    int
	Log     func(format string, args ...any)

	mu        sync.Mutex
	epoch     int64
	init      []byte
	segs      map[int]*segment
	first     int
	next      int
	written   int64
	marks     []mark
	timescale uint32
	feed      chan []byte
	changed   chan struct{}
	lastSeg   time.Time
}

// NewSegments returns a stopped encoder; call Run.
func NewSegments(ffmpeg string, bitrate, keep int, log func(string, ...any)) *Segments {
	if log == nil {
		log = func(string, ...any) {}
	}
	return &Segments{FFmpeg: ffmpeg, Bitrate: bitrate, Keep: keep, Log: log,
		segs: map[int]*segment{}, changed: make(chan struct{}), timescale: SampleRate}
}

// Write implements Sink. It never blocks the clock: if ffmpeg falls behind, audio is dropped.
func (s *Segments) Write(pcm []byte, wallMs float64) {
	s.mu.Lock()
	feed := s.feed
	if feed == nil {
		s.mu.Unlock()
		return
	}
	select {
	case feed <- pcm:
		s.marks = append(s.marks, mark{idx: s.written, wall: wallMs})
		s.written += int64(len(pcm) / 4)
		if len(s.marks) > maxMarks {
			s.marks = append([]mark(nil), s.marks[len(s.marks)-maxMarks/2:]...)
		}
	default:
		s.Log("[pedaços] ffmpeg atrasado, descartei %d ms", len(pcm)*1000/BytesPerSec)
	}
	s.mu.Unlock()
}

// LastSegment is when the last fragment came out (for the watchdog).
func (s *Segments) LastSegment() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastSeg
}

// Run keeps ffmpeg running until ctx ends, restarting it if it stops.
func (s *Segments) Run(ctx context.Context) {
	for ctx.Err() == nil {
		err := s.runOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		s.Log("[pedaços] ffmpeg parou (%v), reiniciando", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

func (s *Segments) runOnce(ctx context.Context) error {
	cmd := proc.Command(ctx, s.FFmpeg, "-hide_banner", "-loglevel", "error",
		"-f", "s16le", "-ar", "44100", "-ac", "2", "-i", "pipe:0",
		"-c:a", "aac", "-b:a", fmt.Sprintf("%dk", s.Bitrate),
		"-f", "mp4", "-movflags", "+empty_moov+default_base_moof", "-frag_duration", "1000000",
		"-flush_packets", "1", "pipe:1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	feed := make(chan []byte, 200) // ~2 s of 10 ms blocks
	s.reset(feed)
	done := make(chan struct{})
	go func() {
		defer stdin.Close()
		for {
			select {
			case <-done:
				return
			case b := <-feed:
				if _, err := stdin.Write(b); err != nil {
					return
				}
			}
		}
	}()
	parseErr := s.parse(stdout)
	close(done)
	s.mu.Lock()
	s.feed = nil
	s.mu.Unlock()
	waitErr := cmd.Wait()
	if msg := strings.TrimSpace(stderr.String()); msg != "" {
		return fmt.Errorf("%v: %s", waitErr, msg)
	}
	if waitErr != nil {
		return waitErr
	}
	return parseErr
}

func (s *Segments) reset(feed chan []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.epoch = time.Now().UnixMilli()
	s.init = nil
	s.segs = map[int]*segment{}
	s.first, s.next = 0, 0
	s.written = 0
	s.marks = nil
	s.timescale = SampleRate
	s.feed = feed
	s.broadcast()
}

// parse reads MP4 boxes: ftyp+moov is the header; every moof+mdat is one fragment.
func (s *Segments) parse(r io.Reader) error {
	var (
		buf       []byte
		initParts [][]byte
		cur       [][]byte
		chunk     = make([]byte, 64*1024)
		haveInit  bool
	)
	for {
		n, err := r.Read(chunk)
		buf = append(buf, chunk[:n]...)
		for len(buf) >= 8 {
			size := uint64(binary.BigEndian.Uint32(buf[0:4]))
			typ := string(buf[4:8])
			if size == 1 {
				if len(buf) < 16 {
					break
				}
				size = binary.BigEndian.Uint64(buf[8:16])
			}
			if size < 8 || uint64(len(buf)) < size {
				break
			}
			box := append([]byte(nil), buf[:size]...)
			buf = buf[size:]
			if !haveInit {
				if typ != "moof" {
					initParts = append(initParts, box)
					continue
				}
				s.setInit(bytes.Join(initParts, nil))
				haveInit = true
			}
			switch {
			case typ == "moof":
				cur = [][]byte{box}
			case cur != nil:
				cur = append(cur, box)
				if typ == "mdat" {
					s.addSeg(bytes.Join(cur, nil))
					cur = nil
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func (s *Segments) setInit(init []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init = init
	if ts := mdhdTimescale(init); ts > 0 {
		s.timescale = ts
	}
	s.broadcast()
}

func (s *Segments) addSeg(data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	start := int64(-priming)
	dur := int64(SampleRate)
	if base, ok := tfdtBase(data); ok {
		start = int64(base*SampleRate/uint64(s.timescale)) - priming
	}
	if d := fragmentDuration(data); d > 0 {
		dur = int64(d * SampleRate / uint64(s.timescale))
	}
	wall := s.wallAt(start)
	seg := &segment{data: data, wall: math.Round(wall), marks: s.jumps(start, start+dur, wall)}
	s.segs[s.next] = seg
	s.next++
	for len(s.segs) > s.Keep {
		delete(s.segs, s.first)
		s.first++
	}
	s.lastSeg = time.Now()
	s.broadcast()
}

// wallAt maps a sample index to the time the Soloist played it.
func (s *Segments) wallAt(idx int64) float64 {
	if len(s.marks) == 0 {
		return float64(time.Now().UnixNano()) / 1e6
	}
	lo, hi := 0, len(s.marks)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if s.marks[mid].idx <= idx {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	m := s.marks[lo]
	return m.wall + float64(idx-m.idx)*1000/SampleRate
}

// jumps lists the places inside [start, end) where the wall time is not continuous (pause,
// resume, running dry), so the TV can map every part of the fragment exactly.
func (s *Segments) jumps(start, end int64, wall0 float64) []WallMark {
	var out []WallMark
	prevIdx, prevWall := start, wall0
	for _, m := range s.marks {
		if m.idx <= start || m.idx >= end {
			continue
		}
		expected := prevWall + float64(m.idx-prevIdx)*1000/SampleRate
		if math.Abs(m.wall-expected) > jumpMs {
			out = append(out, WallMark{OffsetMs: math.Round(float64(m.idx-start) * 1000 / SampleRate), Wall: math.Round(m.wall)})
		}
		prevIdx, prevWall = m.idx, m.wall
	}
	return out
}

func (s *Segments) broadcast() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// Info is what /live/info returns.
type Info struct {
	Epoch  int64  `json:"epoch"`
	First  int    `json:"first"`
	Next   int    `json:"next"`
	MIME   string `json:"mime"`
	SegSec int    `json:"segSec"`
}

func (s *Segments) info() Info {
	return Info{Epoch: s.epoch, First: s.first, Next: s.next, MIME: MIME, SegSec: 1}
}

// Handle serves /live/info, /live/init?e= and /live/seg?e=&n=. It returns false for other paths.
func (s *Segments) Handle(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/live/info":
		s.mu.Lock()
		ok, info := s.init != nil, s.info()
		s.mu.Unlock()
		code := http.StatusOK
		if !ok {
			code = http.StatusServiceUnavailable
		}
		writeJSON(w, code, info)
	case "/live/init":
		s.mu.Lock()
		init, info := s.init, s.info()
		s.mu.Unlock()
		e := r.URL.Query().Get("e")
		switch {
		case init == nil:
			writeJSON(w, http.StatusServiceUnavailable, info)
		case e != "" && e != strconv.FormatInt(info.Epoch, 10):
			writeJSON(w, http.StatusConflict, info)
		default:
			writeBin(w, init, info.Next, nil)
		}
	case "/live/seg":
		s.serveSeg(w, r)
	default:
		return false
	}
	return true
}

func (s *Segments) serveSeg(w http.ResponseWriter, r *http.Request) {
	e, _ := strconv.ParseInt(r.URL.Query().Get("e"), 10, 64)
	n, err := strconv.Atoi(r.URL.Query().Get("n"))
	deadline := time.NewTimer(seekWaitFor)
	defer deadline.Stop()
	for {
		s.mu.Lock()
		info := s.info()
		if e != s.epoch {
			s.mu.Unlock()
			writeJSON(w, http.StatusConflict, info)
			return
		}
		if err != nil || n < s.first || n > s.next+5 {
			s.mu.Unlock()
			writeJSON(w, http.StatusGone, info)
			return
		}
		if seg, ok := s.segs[n]; ok {
			s.mu.Unlock()
			writeBin(w, seg.data, info.Next, seg)
			return
		}
		wait := s.changed
		s.mu.Unlock()
		// not out yet: wait up to 4 s for it
		select {
		case <-wait:
		case <-deadline.C:
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusNoContent)
			return
		case <-r.Context().Done():
			return
		}
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// writeBin sends a header or fragment. X-Next is the next fragment number (how far behind live
// the TV is); X-Wall and X-Wall-Marks say when the Soloist played it.
func writeBin(w http.ResponseWriter, data []byte, next int, seg *segment) {
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Next", strconv.Itoa(next))
	if seg != nil && seg.wall > 0 {
		h.Set("X-Wall", strconv.FormatFloat(seg.wall, 'f', 0, 64))
		if len(seg.marks) > 0 {
			parts := make([]string, len(seg.marks))
			for i, m := range seg.marks {
				parts[i] = strconv.FormatFloat(m.OffsetMs, 'f', 0, 64) + ":" + strconv.FormatFloat(m.Wall, 'f', 0, 64)
			}
			h.Set("X-Wall-Marks", strings.Join(parts, ","))
		}
	}
	h.Set("Access-Control-Expose-Headers", "X-Next, X-Wall, X-Wall-Marks")
	w.WriteHeader(http.StatusOK)
	w.Write(data)
}

// ---- MP4 box helpers ----------------------------------------------------------------------

func mdhdTimescale(init []byte) uint32 {
	i := bytes.Index(init, []byte("mdhd"))
	if i < 0 || i+28 > len(init) {
		return 0
	}
	if init[i+4] == 1 {
		return binary.BigEndian.Uint32(init[i+24:])
	}
	return binary.BigEndian.Uint32(init[i+16:])
}

func tfdtBase(seg []byte) (uint64, bool) {
	i := bytes.Index(seg, []byte("tfdt"))
	if i < 0 || i+16 > len(seg) {
		return 0, false
	}
	if seg[i+4] == 1 {
		return binary.BigEndian.Uint64(seg[i+8:]), true
	}
	return uint64(binary.BigEndian.Uint32(seg[i+8:])), true
}

// fragmentDuration sums the sample durations of the fragment, in media timescale units.
func fragmentDuration(seg []byte) uint64 {
	t := bytes.Index(seg, []byte("trun"))
	if t < 0 || t+12 > len(seg) {
		return 0
	}
	flags := binary.BigEndian.Uint32(seg[t+4:]) & 0xffffff
	count := uint64(binary.BigEndian.Uint32(seg[t+8:]))
	if flags&0x100 == 0 {
		def := uint64(1024)
		if h := bytes.Index(seg, []byte("tfhd")); h >= 0 && h+12 <= len(seg) {
			tf := binary.BigEndian.Uint32(seg[h+4:]) & 0xffffff
			p := h + 12
			if tf&0x1 != 0 {
				p += 8
			}
			if tf&0x2 != 0 {
				p += 4
			}
			if tf&0x8 != 0 && p+4 <= len(seg) {
				def = uint64(binary.BigEndian.Uint32(seg[p:]))
			}
		}
		return count * def
	}
	p := t + 12
	if flags&0x1 != 0 {
		p += 4
	}
	if flags&0x4 != 0 {
		p += 4
	}
	per := 0
	for _, f := range []uint32{0x100, 0x200, 0x400, 0x800} {
		if flags&f != 0 {
			per += 4
		}
	}
	var sum uint64
	for k := uint64(0); k < count && p+4 <= len(seg); k++ {
		sum += uint64(binary.BigEndian.Uint32(seg[p:]))
		p += per
	}
	return sum
}
