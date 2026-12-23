// Package soloist runs the Spotify Soloist (Spotify's official headless Connect player): it
// downloads it from Spotify, keeps it running, renews it before the 90-day build expires, reads its
// events and frees the device for the next person.
package soloist

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/ansjdev/playline-tv/internal/proc"
	"github.com/ansjdev/playline-tv/internal/state"
)

// Options configures the Manager.
type Options struct {
	DataDir    string
	Key        string
	DeviceName string
	WSPort     int
	ExtraArgs  []string
	ExtraEnv   []string
	State      *state.Store
	Log        func(format string, args ...any)
	OnJam      func(link string)                  // a Jam was detected in the Soloist's context
	OnStart    func(ctx context.Context, pid int) // the Soloist process started (begin capturing)
	OnRelease  func()                             // the device was freed (clear the Jam)
	NoDownload bool                               // tests: never download
}

// Manager keeps the Soloist running.
type Manager struct {
	o Options

	// swap is held while a process is being started and while a renewal swaps the build, so a
	// restart never runs a build that is being replaced.
	swap sync.Mutex

	mu         sync.Mutex
	problem    string
	running    bool
	daysLeft   int
	stop       context.CancelFunc // stops the current Soloist process
	stopping   bool               // the current process is being stopped on purpose
	ws         *websocket.Conn
	releasing  bool
	renewing   bool
	wake       chan struct{}
	lastRenew  time.Time
	renewError string
}

// New returns a Manager.
func New(o Options) *Manager {
	if o.Log == nil {
		o.Log = func(string, ...any) {}
	}
	return &Manager{o: o, daysLeft: -1, wake: make(chan struct{}, 1)}
}

// Status is shown on the TV and in /admin.
type Status struct {
	Running    bool   `json:"running"`
	Problem    string `json:"problem"`
	DaysLeft   int    `json:"daysLeft"` // -1 = unknown
	RenewError string `json:"renewError,omitempty"`
}

// Status returns the current status.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Status{Running: m.running, Problem: m.problem, DaysLeft: m.daysLeft, RenewError: m.renewError}
}

func (m *Manager) setProblem(p string) {
	m.mu.Lock()
	m.problem = p
	m.mu.Unlock()
	if p != "" {
		m.o.Log("⚠  %s", p)
	}
}

// dataPaths returns the Soloist data and cache folders. On Windows they are passed as short
// (8.3) paths: with a long path the Soloist cannot open its database and no song loads.
func (m *Manager) dataPaths() (string, string) {
	data := filepath.Join(m.o.DataDir, "soloist-data")
	cache := filepath.Join(m.o.DataDir, "soloist-cache")
	os.MkdirAll(data, 0o700)
	os.MkdirAll(cache, 0o700)
	return shortPath(data), shortPath(cache)
}

// Run keeps the Soloist running until ctx ends.
func (m *Manager) Run(ctx context.Context) {
	go m.renewLoop(ctx)
	backoff := 2 * time.Second
	for ctx.Err() == nil {
		started := time.Now()
		err := m.runOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) > time.Minute {
			backoff = 2 * time.Second
		}
		switch {
		case errors.Is(err, errStopped):
			backoff = time.Second // whoever stopped it wakes us when it is ready
		case errors.Is(err, errNoKey), errors.Is(err, errWaiting):
			backoff = 3 * time.Second
		case IsExpired(err):
			m.setProblem("O Soloist expirou (cada versão dura 90 dias). Baixando a versão nova…")
			if rerr := m.Renew(ctx); rerr != nil {
				m.setProblem("O Soloist expirou e não consegui baixar a versão nova: " + rerr.Error())
				backoff = time.Hour
			} else {
				backoff = time.Second
			}
		case err != nil:
			m.o.Log("Soloist parou (%v), reiniciando em %s", err, backoff)
		}
		select {
		case <-ctx.Done():
			return
		case <-m.wake:
		case <-time.After(backoff):
		}
		if backoff < time.Minute && !errors.Is(err, errNoKey) && !errors.Is(err, errStopped) {
			backoff *= 2
		}
	}
}

var (
	errNoKey   = errors.New("sem chave")
	errWaiting = errors.New("aguardando")
	errStopped = errors.New("parado de propósito") // Release, Restart or Renew: start again at once
)

func (m *Manager) runOnce(ctx context.Context) error {
	m.swap.Lock()
	locked := true
	defer func() {
		if locked {
			m.swap.Unlock()
		}
	}()
	bin, err := FindBinary(m.o.DataDir)
	if err != nil {
		if m.o.NoDownload {
			m.setProblem("Soloist não encontrado")
			return errWaiting
		}
		m.setProblem("")
		if bin, err = Install(ctx, m.o.DataDir, m.o.Log); err != nil {
			m.setProblem("Não consegui baixar o Soloist: " + err.Error())
			return errWaiting
		}
	}
	if m.o.Key == "" {
		m.setProblem("Falta a chave do Soloist (SOLOIST_API_KEY)")
		return errNoKey
	}
	data, cache := m.dataPaths()
	if err := m.ensureKey(ctx, bin, data); err != nil {
		m.setProblem("A chave do Soloist foi recusada: " + err.Error())
		return errNoKey
	}
	m.setProblem("")

	pctx, cancel := context.WithCancel(ctx)
	defer cancel()
	args := append([]string{
		"-n", m.o.DeviceName,
		"--integrator-name", "playline",
		"-D", data, "-C", cache,
		"--ws", "127.0.0.1:" + strconv.Itoa(m.o.WSPort),
		"-i", "100", "--volume-passthrough", // the phone's volume controls the TV, not the PC
	}, m.o.ExtraArgs...)
	cmd := proc.Command(pctx, bin, args...)
	cmd.Env = append(os.Environ(), m.o.ExtraEnv...)
	logFile, _ := os.Create(filepath.Join(m.o.DataDir, "soloist.log"))
	if logFile != nil {
		defer logFile.Close()
	}
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		return err
	}
	m.mu.Lock()
	m.running, m.stop, m.stopping = true, cancel, false
	m.mu.Unlock()
	m.swap.Unlock()
	locked = false
	defer func() {
		m.mu.Lock()
		m.running, m.stop = false, nil
		m.mu.Unlock()
		m.o.State.Reset()
	}()
	go m.readLog(pr, logFile)
	if m.o.OnStart != nil {
		go m.o.OnStart(pctx, cmd.Process.Pid)
	}
	go m.events(pctx)
	err = cmd.Wait()
	pw.Close()
	m.mu.Lock()
	onPurpose := m.stopping
	m.stopping = false
	m.mu.Unlock()
	if onPurpose {
		return errStopped
	}
	return err
}

func (m *Manager) readLog(r io.Reader, file io.Writer) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if file != nil {
			fmt.Fprintln(file, line)
		}
		if n, ok := ParseDaysLeft(line); ok {
			m.mu.Lock()
			m.daysLeft = n
			m.mu.Unlock()
			if n <= 3 {
				m.o.Log("O Soloist expira em %d dia(s): vou renovar", n)
				select {
				case m.wake <- struct{}{}:
				default:
				}
			}
		}
		l := strings.ToLower(line)
		if strings.Contains(l, "error") || strings.Contains(l, "expired") || strings.Contains(l, "invalid") {
			if len(line) > 300 {
				line = line[:300]
			}
			m.o.Log("[soloist] %s", strings.TrimSpace(line))
		}
	}
}

// ensureKey hands the key to the Soloist through stdin (it never shows in the process list),
// only when it differs from the stored one.
func (m *Manager) ensureKey(ctx context.Context, bin, data string) error {
	keyFile := filepath.Join(m.o.DataDir, "soloist-data", "credentials", "api_key")
	if cur, err := os.ReadFile(keyFile); err == nil && strings.TrimSpace(string(cur)) == m.o.Key {
		return nil
	}
	kctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := proc.Command(kctx, bin, "setup-api-key", "--data-dir", data)
	cmd.Stdin = strings.NewReader(m.o.Key + "\n")
	var out bytes.Buffer
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%v %s", err, strings.TrimSpace(out.String()))
	}
	m.o.Log("Chave do Soloist salva.")
	return nil
}

// events reads the Soloist WebSocket API until ctx ends, reconnecting as needed.
func (m *Manager) events(ctx context.Context) {
	url := "ws://127.0.0.1:" + strconv.Itoa(m.o.WSPort)
	for ctx.Err() == nil {
		dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		c, _, err := websocket.Dial(dctx, url, nil)
		cancel()
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
				continue
			}
		}
		c.SetReadLimit(4 << 20)
		m.mu.Lock()
		m.ws = c
		m.mu.Unlock()
		m.send(ctx, map[string]string{"type": "command", "command": "get_auth_state"})
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				break
			}
			var msg Message
			if json.Unmarshal(data, &msg) != nil {
				continue
			}
			if msg.Type == "error" {
				m.o.Log("[soloist] erro: %s", msg.Message)
				continue
			}
			var jam string
			var askQueue bool
			m.o.State.Update(func(p *state.Playback) {
				was, wasIn := trackURI(p), p.Connected
				jam = Apply(p, msg, time.Now().UnixMilli())
				askQueue = p.Connected && (!wasIn || trackURI(p) != was)
			})
			if jam != "" && m.o.OnJam != nil {
				m.o.OnJam(jam)
			}
			if askQueue {
				// the Soloist also sends the queue when it changes; asking covers the first song
				m.send(ctx, map[string]any{"type": "command", "command": "get_queue", "limit": 5})
			}
		}
		m.mu.Lock()
		if m.ws == c {
			m.ws = nil
		}
		m.mu.Unlock()
		c.CloseNow()
	}
}

func trackURI(p *state.Playback) string {
	if p.Track == nil {
		return ""
	}
	return p.Track.URI
}

func (m *Manager) send(ctx context.Context, v any) {
	m.mu.Lock()
	c := m.ws
	m.mu.Unlock()
	if c == nil {
		return
	}
	data, _ := json.Marshal(v)
	wctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := c.Write(wctx, websocket.MessageText, data); err != nil {
		m.o.Log("⚠  comando não chegou no Soloist: %v", err)
	}
}

// Release frees the device for the next person: pauses, stops the Soloist, deletes the session
// (keeping the key and the device identity) and starts again.
func (m *Manager) Release(ctx context.Context, reason string) {
	m.mu.Lock()
	if m.releasing {
		m.mu.Unlock()
		return
	}
	m.releasing = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.releasing = false
		m.mu.Unlock()
	}()
	m.o.Log("Liberando o aparelho: %s", reason)
	m.send(ctx, map[string]string{"type": "command", "command": "pause"})
	time.Sleep(300 * time.Millisecond)
	m.swap.Lock() // no restart until the old session is gone
	m.stopProcess()
	if err := WipeSession(filepath.Join(m.o.DataDir, "soloist-data")); err != nil {
		m.o.Log("Erro ao limpar a sessão: %v", err)
	}
	m.swap.Unlock()
	m.o.State.Reset()
	if m.o.OnRelease != nil {
		m.o.OnRelease()
	}
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *Manager) stopProcess() {
	m.mu.Lock()
	stop := m.stop
	if stop != nil {
		m.stopping = true
	}
	m.mu.Unlock()
	if stop == nil {
		return
	}
	stop()
	for i := 0; i < 40; i++ { // up to 4 s
		m.mu.Lock()
		running := m.running
		m.mu.Unlock()
		if !running {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Restart stops the Soloist; Run starts it again right away.
func (m *Manager) Restart() {
	m.stopProcess()
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// WipeSession deletes everything in the Soloist data folder except the API key and the device id.
func WipeSession(dir string) error {
	keep := map[string]bool{
		filepath.Join("credentials", "api_key"): true,
		".device_id":                            true,
	}
	var wipe func(d, rel string) error
	wipe = func(d, rel string) error {
		entries, err := os.ReadDir(d)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		for _, e := range entries {
			r := filepath.Join(rel, e.Name())
			full := filepath.Join(d, e.Name())
			if e.IsDir() {
				if err := wipe(full, r); err != nil {
					return err
				}
				if left, _ := os.ReadDir(full); len(left) == 0 {
					os.Remove(full)
				}
				continue
			}
			if !keep[r] {
				if err := os.Remove(full); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return wipe(dir, "")
}

// Renew downloads the current Soloist build and restarts on it. The old build keeps playing during
// the download; it is stopped only for the swap, and the Soloist is not started again until the
// swap is done.
func (m *Manager) Renew(ctx context.Context) error {
	m.mu.Lock()
	if m.renewing {
		m.mu.Unlock()
		return errors.New("já renovando")
	}
	m.renewing = true
	m.lastRenew = time.Now()
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.renewing = false
		m.mu.Unlock()
	}()
	work, version, err := Prepare(ctx, m.o.DataDir, "soloist.renew", m.o.Log)
	if err == nil {
		m.swap.Lock()
		m.stopProcess()
		_, err = Activate(m.o.DataDir, work, version, m.o.Log)
		m.swap.Unlock()
	}
	m.mu.Lock()
	if err != nil {
		m.renewError = err.Error()
	} else {
		m.renewError = ""
		m.daysLeft = -1
	}
	m.mu.Unlock()
	select {
	case m.wake <- struct{}{}:
	default:
	}
	return err
}

// renewLoop checks once a day (hourly after a failure) and renews with 3 days or less left.
func (m *Manager) renewLoop(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		m.mu.Lock()
		days, last, failed := m.daysLeft, m.lastRenew, m.renewError != ""
		m.mu.Unlock()
		due := days >= 0 && days <= 3
		wait := 24 * time.Hour
		if failed {
			wait = time.Hour
		}
		if due && time.Since(last) >= wait && !m.o.NoDownload {
			if err := m.Renew(ctx); err != nil {
				m.o.Log("Renovação do Soloist falhou (tento de novo em 1 h): %v", err)
			}
		}
	}
}
