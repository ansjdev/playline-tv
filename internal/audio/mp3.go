package audio

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/ansjdev/playline-tv/internal/proc"
)

// MP3 is the fallback for TVs without Media Source Extensions: one continuous stream, like an
// internet radio. ffmpeg only runs while someone is listening.
type MP3 struct {
	FFmpeg  string
	Bitrate int
	Name    string
	Log     func(format string, args ...any)

	mu        sync.Mutex
	listeners map[chan []byte]struct{}
	recent    [][]byte
	recentN   int
	feed      chan []byte
	cancel    context.CancelFunc
	idleTimer *time.Timer
}

// NewMP3 returns an idle MP3 streamer.
func NewMP3(ffmpeg string, bitrate int, name string, log func(string, ...any)) *MP3 {
	if log == nil {
		log = func(string, ...any) {}
	}
	return &MP3{FFmpeg: ffmpeg, Bitrate: bitrate, Name: name, Log: log, listeners: map[chan []byte]struct{}{}}
}

// Write implements Sink.
func (m *MP3) Write(pcm []byte, _ float64) {
	m.mu.Lock()
	feed := m.feed
	m.mu.Unlock()
	if feed == nil {
		return
	}
	select {
	case feed <- pcm:
	default:
	}
}

func (m *MP3) burstBytes() int { return m.Bitrate * 1000 / 8 * 5 / 2 } // last ~2.5 s

func (m *MP3) startLocked() {
	if m.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.feed = make(chan []byte, 200)
	feed := m.feed
	go func() {
		for ctx.Err() == nil {
			if err := m.run(ctx, feed); err != nil && ctx.Err() == nil {
				m.Log("[mp3] ffmpeg parou (%v), reiniciando", err)
				time.Sleep(time.Second)
			}
		}
	}()
}

func (m *MP3) run(ctx context.Context, feed chan []byte) error {
	cmd := proc.Command(ctx, m.FFmpeg, "-hide_banner", "-loglevel", "error",
		"-f", "s16le", "-ar", "44100", "-ac", "2", "-i", "pipe:0",
		"-c:a", "libmp3lame", "-b:a", fmt.Sprintf("%dk", m.Bitrate), "-f", "mp3", "-flush_packets", "1", "pipe:1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		defer stdin.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case b := <-feed:
				if _, err := stdin.Write(b); err != nil {
					return
				}
			}
		}
	}()
	buf := make([]byte, 8192)
	for {
		n, err := stdout.Read(buf)
		if n > 0 {
			m.publish(append([]byte(nil), buf[:n]...))
		}
		if err != nil {
			break
		}
	}
	return cmd.Wait()
}

func (m *MP3) publish(chunk []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recent = append(m.recent, chunk)
	m.recentN += len(chunk)
	for len(m.recent) > 1 && m.recentN-len(m.recent[0]) > m.burstBytes() {
		m.recentN -= len(m.recent[0])
		m.recent = m.recent[1:]
	}
	for ch := range m.listeners {
		select {
		case ch <- chunk:
		default: // too slow: it will catch up or reconnect
		}
	}
}

// ServeHTTP streams /stream.mp3 without chunked encoding (some TV browsers refuse chunked audio).
func (m *MP3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "audio/mpeg")
	h.Set("Cache-Control", "no-cache, no-store")
	h.Set("Accept-Ranges", "none")
	h.Set("Transfer-Encoding", "identity") // Go: no chunking, close after the reply
	h.Set("icy-name", m.Name)
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)

	ch := make(chan []byte, 256)
	m.mu.Lock()
	if m.idleTimer != nil {
		m.idleTimer.Stop()
		m.idleTimer = nil
	}
	m.startLocked()
	burst := append([][]byte(nil), m.recent...)
	m.listeners[ch] = struct{}{}
	count := len(m.listeners)
	m.mu.Unlock()
	m.Log("[som] TV conectou no MP3 (%s), %d ouvindo", r.RemoteAddr, count)

	defer func() {
		m.mu.Lock()
		delete(m.listeners, ch)
		if len(m.listeners) == 0 && m.cancel != nil {
			m.idleTimer = time.AfterFunc(30*time.Second, m.stopIfIdle)
		}
		m.mu.Unlock()
	}()
	for _, b := range burst {
		if _, err := w.Write(b); err != nil {
			return
		}
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-ch:
			if _, err := w.Write(b); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

func (m *MP3) stopIfIdle() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.listeners) > 0 || m.cancel == nil {
		return
	}
	m.cancel()
	m.cancel, m.feed = nil, nil
	m.recent, m.recentN = nil, 0
}
