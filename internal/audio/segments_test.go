package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

func box(typ string, payload ...[]byte) []byte {
	body := bytes.Join(payload, nil)
	b := make([]byte, 8, 8+len(body))
	binary.BigEndian.PutUint32(b, uint32(8+len(body)))
	copy(b[4:], typ)
	return append(b, body...)
}

func u32(v uint32) []byte { b := make([]byte, 4); binary.BigEndian.PutUint32(b, v); return b }

// initSegment builds ftyp+moov with an mdhd (version 0) of the given timescale.
func initSegment(timescale uint32) []byte {
	mdhd := box("mdhd", u32(0), u32(0), u32(0), u32(timescale), u32(0), u32(0))
	return append(box("ftyp", []byte("iso6")), box("moov", box("trak", box("mdia", mdhd)))...)
}

// fragment builds moof(tfhd default duration 1024, tfdt base, trun count)+mdat.
func fragment(base uint32, samples uint32) []byte {
	tfhd := box("tfhd", u32(0x000008), u32(1), u32(1024)) // default-sample-duration present
	tfdt := box("tfdt", u32(0), u32(base))
	trun := box("trun", u32(0), u32(samples))
	return append(box("moof", box("traf", tfhd, tfdt, trun)), box("mdat", make([]byte, 32))...)
}

func newTestSegments() *Segments {
	s := NewSegments("ffmpeg", 192, 120, nil)
	s.epoch = 42
	return s
}

func TestParseSplitsHeaderAndFragmentsAcrossReads(t *testing.T) {
	s := newTestSegments()
	stream := append(initSegment(44100), fragment(0, 43)...)
	stream = append(stream, fragment(43*1024, 43)...)
	// feed it in awkward 7-byte reads
	r := &slowReader{data: stream, step: 7}
	if err := s.parse(r); err != nil {
		t.Fatal(err)
	}
	if s.init == nil || s.next != 2 || s.timescale != 44100 {
		t.Fatalf("init=%v next=%d ts=%d", s.init != nil, s.next, s.timescale)
	}
	if fragmentDuration(s.segs[0].data) != 43*1024 {
		t.Fatalf("duration %d", fragmentDuration(s.segs[0].data))
	}
}

type slowReader struct {
	data []byte
	step int
}

func (r *slowReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := min(r.step, len(p), len(r.data))
	copy(p, r.data[:n])
	r.data = r.data[n:]
	return n, nil
}

func TestWallFollowsMarksAndReportsJumps(t *testing.T) {
	s := newTestSegments()
	s.feed = make(chan []byte, 1000)
	// 1 s of audio played at t=1000, then a 5 s pause, then more audio
	block := make([]byte, 441*4) // 10 ms
	for i := 0; i < 100; i++ {
		s.Write(block, 1000+float64(i*10))
	}
	for i := 0; i < 100; i++ {
		s.Write(block, 7000+float64(i*10))
	}
	s.setInit(initSegment(44100))
	// one fragment covering samples [1024-1024=0 .. 2 s): crosses the pause
	s.addSeg(fragment(priming, 86))
	seg := s.segs[0]
	if seg.wall != 1000 {
		t.Fatalf("wall = %v, want 1000", seg.wall)
	}
	if len(seg.marks) != 1 || seg.marks[0].Wall != 7000 || seg.marks[0].OffsetMs != 1000 {
		t.Fatalf("marks = %+v", seg.marks)
	}
}

func TestHandleInfoInitSegCodes(t *testing.T) {
	seekWaitFor = 50 * time.Millisecond
	s := newTestSegments()
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		if !s.Handle(w, httptest.NewRequest("GET", path, nil)) {
			t.Fatalf("%s not handled", path)
		}
		return w
	}
	if w := get("/live/info"); w.Code != 503 {
		t.Fatalf("info before init: %d", w.Code)
	}
	s.setInit(initSegment(44100))
	s.addSeg(fragment(0, 43))
	w := get("/live/info")
	var info Info
	json.Unmarshal(w.Body.Bytes(), &info)
	if w.Code != 200 || info.Next != 1 || info.MIME != MIME {
		t.Fatalf("info: %d %+v", w.Code, info)
	}
	e := strconv.FormatInt(s.epoch, 10)
	if w := get("/live/init?e=1"); w.Code != 409 {
		t.Fatalf("stale epoch init: %d", w.Code)
	}
	if w := get("/live/init?e=" + e); w.Code != 200 || w.Body.Len() == 0 {
		t.Fatalf("init: %d", w.Code)
	}
	if w := get("/live/seg?e=" + e + "&n=0"); w.Code != 200 || w.Header().Get("X-Next") != "1" {
		t.Fatalf("seg 0: %d %v", w.Code, w.Header())
	}
	if w := get("/live/seg?e=999&n=0"); w.Code != 409 {
		t.Fatalf("wrong epoch: %d", w.Code)
	}
	if w := get("/live/seg?e=" + e + "&n=99"); w.Code != 410 {
		t.Fatalf("far future: %d", w.Code)
	}
	start := time.Now()
	if w := get("/live/seg?e=" + e + "&n=1"); w.Code != 204 || time.Since(start) < 40*time.Millisecond {
		t.Fatalf("not-yet fragment should wait then 204: %d", w.Code)
	}
	if s.Handle(httptest.NewRecorder(), httptest.NewRequest("GET", "/other", nil)) {
		t.Fatal("other path handled")
	}
}

func TestOldFragmentsAreDropped(t *testing.T) {
	s := newTestSegments()
	s.Keep = 3
	s.setInit(initSegment(44100))
	for i := 0; i < 10; i++ {
		s.addSeg(fragment(uint32(i*44032), 43))
	}
	if s.first != 7 || len(s.segs) != 3 {
		t.Fatalf("first=%d len=%d", s.first, len(s.segs))
	}
}

// Real ffmpeg, end to end (skipped when ffmpeg is not installed).
func TestRealFFmpegProducesFragments(t *testing.T) {
	path, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	s := NewSegments(path, 128, 120, t.Logf)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)
	paused := false
	c := NewClock(func() bool { return paused }, s)
	go c.Run(ctx)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		n := s.next
		s.mu.Unlock()
		if n >= 2 {
			w := httptest.NewRecorder()
			s.Handle(w, httptest.NewRequest(http.MethodGet, "/live/seg?e="+strconv.FormatInt(s.epoch, 10)+"&n=1", nil))
			wall, _ := strconv.ParseFloat(w.Header().Get("X-Wall"), 64)
			if w.Code != 200 || wall < float64(time.Now().Add(-time.Minute).UnixMilli()) {
				t.Fatalf("seg 1: %d wall=%v", w.Code, wall)
			}
			if !strings.Contains(MIME, "mp4a") {
				t.Fatal("mime")
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("ffmpeg produced no fragments in 15 s")
}
