// Package app wires everything together and runs the server: audio capture, the clock, the
// segmenter, the Soloist, the mDNS relay, the HTTP server and the watchdogs.
package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/ansjdev/playline-tv/internal/audio"
	"github.com/ansjdev/playline-tv/internal/auth"
	"github.com/ansjdev/playline-tv/internal/config"
	"github.com/ansjdev/playline-tv/internal/doctor"
	"github.com/ansjdev/playline-tv/internal/fetch"
	"github.com/ansjdev/playline-tv/internal/httpapi"
	"github.com/ansjdev/playline-tv/internal/logx"
	"github.com/ansjdev/playline-tv/internal/lyrics"
	"github.com/ansjdev/playline-tv/internal/mdns"
	"github.com/ansjdev/playline-tv/internal/netinfo"
	"github.com/ansjdev/playline-tv/internal/palette"
	"github.com/ansjdev/playline-tv/internal/settings"
	"github.com/ansjdev/playline-tv/internal/soloist"
	"github.com/ansjdev/playline-tv/internal/state"
	"github.com/ansjdev/playline-tv/internal/suggest"
	"github.com/ansjdev/playline-tv/internal/version"
)

// ErrWatchdog ends the process so the supervisor (or Docker) starts a fresh one.
var ErrWatchdog = errors.New("o som travou 3 vezes seguidas: reiniciando o Playline")

// Options for Serve.
type Options struct {
	Config    *config.Config
	Log       *logx.Logger
	Web       fs.FS
	NoSoloist bool // serve the page and silence only (tests, trying the page)
	Offline   bool // never download anything
	// PasswordSaved: a generated admin password was written to the settings file
	PasswordSaved bool
}

// Serve runs until ctx ends or a watchdog gives up.
func Serve(ctx context.Context, o Options) error {
	cfg, log := o.Config, o.Log.Printf
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	ffmpeg, err := fetch.FFmpeg(ctx, cfg.FFmpeg, cfg.DataDir, o.Offline, log)
	if err != nil {
		return err
	}
	store, err := settings.Open(cfg.DataDir, cfg.HasPage())
	if err != nil {
		return err
	}
	st := state.NewStore()

	// audio: capture -> clock -> (segments for the TV, MP3 fallback)
	segs := audio.NewSegments(ffmpeg, cfg.Bitrate, 30, log)
	mp3 := audio.NewMP3(ffmpeg, cfg.Bitrate, cfg.DeviceName, log)
	clock := audio.NewClock(func() bool { return st.Get().Paused() }, segs, mp3)
	go clock.Run(ctx)
	go segs.Run(ctx)

	addr := newAddress(cfg)
	var notesMu sync.Mutex
	var notes []string
	setNotes := func(n []string) { notesMu.Lock(); notes = n; notesMu.Unlock() }
	getNotes := func() []string { notesMu.Lock(); defer notesMu.Unlock(); return append([]string{}, notes...) }

	// mDNS relay (Windows with VPNs; see the package doc)
	var relay *mdns.Relay
	if cfg.RelayEnabled() && !o.NoSoloist {
		if ip := net.ParseIP(addr.ip()); ip != nil {
			if relay, err = mdns.Start(cfg.DeviceName, ip, log); err != nil {
				log("mDNS: repetidor não iniciou (%v); o próprio Soloist anuncia", err)
				relay = nil
			} else {
				defer relay.Stop()
			}
		}
	}

	// Soloist
	var player httpapi.Player // stays a nil interface with --no-soloist
	var mgr *soloist.Manager
	sourceNote := ""
	if !o.NoSoloist {
		src := audio.NewSource(audio.SourceConfig{DataDir: cfg.DataDir, AudioDevice: cfg.AudioDevice, Log: log})
		args, env, note, perr := src.Prepare(ctx)
		if perr != nil {
			return fmt.Errorf("som: %w", perr)
		}
		defer src.Cleanup()
		sourceNote = note
		if note != "" {
			log("⚠  %s", note)
		}
		mgr = soloist.New(soloist.Options{
			DataDir: cfg.DataDir, Key: cfg.SoloistKey, DeviceName: cfg.DeviceName, WSPort: cfg.WSPort,
			ExtraArgs: args, ExtraEnv: env, State: st, Log: log, NoDownload: o.Offline,
			OnStart: func(pctx context.Context, pid int) {
				for pctx.Err() == nil {
					if err := src.Capture(pctx, pid, clock.Push); err != nil {
						log("Captura de som parou: %v", err)
					}
					select {
					case <-pctx.Done():
					case <-time.After(time.Second):
					}
				}
			},
			OnJam: func(link string) {
				if store.Get().JamLink != link {
					if _, err := store.Update(func(s *settings.Settings) { s.JamLink = link }); err != nil {
						log("⚠ não consegui salvar o link da Jam: %v", err)
					}
				}
			},
			OnRelease: func() {
				if _, err := store.Update(func(s *settings.Settings) { s.JamLink = "" }); err != nil {
					log("⚠ não consegui apagar o link da Jam: %v", err)
				}
				if relay != nil {
					relay.Reset()
				}
			},
		})
		player = mgr
		go mgr.Run(ctx)
		go idleRelease(ctx, store, st, mgr)
		go watchdog(ctx, cancel, st, clock, segs, mgr, log)
	}
	go colors(ctx, st)

	// quick doctor in the background: problems go to the log and /admin
	go func() {
		checks := doctor.Run(ctx, cfg, nil, doctor.Options{Running: true, Offline: true, NoSoloist: o.NoSoloist})
		n := doctor.Notes(checks)
		if sourceNote != "" {
			n = append([]string{sourceNote}, n...)
		}
		for _, line := range doctor.Notes(checks) {
			log("⚠  %s", line)
		}
		setNotes(n)
	}()

	api := httpapi.New(ctx, httpapi.Deps{
		Config: cfg, Settings: store, State: st, Auth: auth.New(cfg.AdminPassword), Player: player,
		Live: segs, MP3: mp3, Lyrics: lyricsService(log), Suggest: suggest.New(), Web: o.Web, Version: version.Version,
		Address: addr.url, Notes: getNotes, Log: log,
		Health: func() map[string]any {
			h := map[string]any{
				"holding":      clock.Holding(),
				"audioAgeMs":   ageMs(clock.LastInput()),
				"segmentAgeMs": ageMs(segs.LastSegment()),
			}
			if mgr != nil {
				h["soloist"] = mgr.Status()
			}
			return h
		},
	})

	ln, err := net.Listen("tcp", ":"+strconv.Itoa(cfg.Port))
	if err != nil {
		return fmt.Errorf("a porta %d está em uso (outro programa ou outro Playline): mude PORT em %s", cfg.Port, cfg.EnvPath)
	}
	srv := &http.Server{
		Handler:           api,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		BaseContext:       func(net.Listener) context.Context { return ctx }, // streams end with the server
	}
	// the stretched site ("Esticar o site"): its own port, so its own origin
	var stretch *http.Server
	if sln, err := net.Listen("tcp", ":"+strconv.Itoa(cfg.StretchPort)); err != nil {
		log("⚠  A porta %d (site esticado) está em uso: \"Esticar o site\" não vai funcionar. Mude STRETCH_PORT em %s.", cfg.StretchPort, cfg.EnvPath)
	} else {
		stretch = &http.Server{
			Handler:           api.Stretch(),
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       2 * time.Minute,
			BaseContext:       func(net.Listener) context.Context { return ctx },
		}
		go func() {
			if err := stretch.Serve(sln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log("Site esticado parou: %v", err)
			}
		}()
	}
	banner(o.Log, cfg, addr.url(), o.PasswordSaved)
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
	case err := <-errc:
		return err
	}
	sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer scancel()
	srv.Shutdown(sctx)
	if stretch != nil {
		stretch.Shutdown(sctx)
	}
	if cause := context.Cause(ctx); errors.Is(cause, ErrWatchdog) {
		return cause
	}
	return nil
}

func ageMs(t time.Time) int64 {
	if t.IsZero() {
		return -1
	}
	return time.Since(t).Milliseconds()
}

// address is the URL the TV opens, refreshed every 30 s (Wi-Fi can change).
type address struct {
	cfg  *config.Config
	mu   sync.Mutex
	last string
	at   time.Time
}

func newAddress(cfg *config.Config) *address { return &address{cfg: cfg} }

func (a *address) ip() string {
	if a.cfg.LanIP != "" {
		return a.cfg.LanIP
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.last == "" || time.Since(a.at) > 30*time.Second {
		a.last, a.at = netinfo.HomeIP(netinfo.Interfaces()), time.Now()
	}
	return a.last
}

func (a *address) url() string {
	ip := a.ip()
	if ip == "" {
		return ""
	}
	if a.cfg.Port == 80 {
		return "http://" + ip
	}
	return "http://" + ip + ":" + strconv.Itoa(a.cfg.Port)
}

// idleRelease frees the device after the chosen time connected without playing.
func idleRelease(ctx context.Context, store *settings.Store, st *state.Store, mgr *soloist.Manager) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		min := store.Get().IdleReleaseMin
		p := st.Get()
		if min > 0 && p.Connected && !p.Playing && time.Since(st.LastPlayingAt()) > time.Duration(min)*time.Minute {
			mgr.Release(ctx, fmt.Sprintf("%d min sem tocar", min))
		}
	}
}

// watchdog restarts the chain when the sound stops while the Soloist says it is playing, and
// gives up (ending the process, so it starts fresh) after 3 failures in a row.
func watchdog(ctx context.Context, cancel context.CancelCauseFunc, st *state.Store, clock *audio.Clock, segs *audio.Segments, mgr *soloist.Manager, log func(string, ...any)) {
	started := time.Now()
	failures := 0
	lastFailure := time.Time{}
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if time.Since(started) < 30*time.Second {
			continue
		}
		p := st.Get()
		captureStuck := p.Playing && mgr.Status().Running && time.Since(clock.LastInput()) > 15*time.Second
		segmentsStuck := !clock.Holding() && time.Since(segs.LastSegment()) > 15*time.Second
		if !captureStuck && !segmentsStuck {
			if failures > 0 && time.Since(lastFailure) > 10*time.Minute {
				failures = 0
			}
			continue
		}
		failures++
		lastFailure = time.Now()
		if failures >= 3 {
			log("Vigia: %v", ErrWatchdog)
			cancel(ErrWatchdog)
			return
		}
		if captureStuck {
			log("Vigia: tocando há 15 s sem som chegar, reiniciando o Soloist e a captura (%d/3)", failures)
			mgr.Restart()
		} else {
			log("Vigia: o ffmpeg parou de gerar som há 15 s (%d/3)", failures)
		}
		started = time.Now() // give the restart time
	}
}

// colors takes the cover colors of each new song on the server, so the TV only receives 3 colors.
func colors(ctx context.Context, st *state.Store) {
	type job struct{ uri, cover string }
	jobs := make(chan job, 8)
	var mu sync.Mutex
	cache := map[string][][3]float64{}
	var order []string
	pending := map[string]bool{}
	st.OnChange(func(p state.Playback) {
		if p.Track == nil || p.Track.Cover == "" || len(p.Track.Colors) > 0 {
			return
		}
		uri := p.Track.URI
		mu.Lock()
		c, ok := cache[uri]
		busy := pending[uri]
		if !ok && !busy {
			pending[uri] = true
		}
		mu.Unlock()
		if ok {
			go st.SetColors(uri, c)
			return
		}
		if !busy {
			select {
			case jobs <- job{uri, p.Track.Cover}:
			default:
				mu.Lock()
				delete(pending, uri)
				mu.Unlock()
			}
		}
	})
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-jobs:
			cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			c, err := palette.FromURL(cctx, j.cover)
			cancel()
			if err != nil {
				c = palette.Default
			}
			mu.Lock()
			delete(pending, j.uri)
			cache[j.uri] = c
			order = append(order, j.uri)
			for len(order) > 50 {
				delete(cache, order[0])
				order = order[1:]
			}
			mu.Unlock()
			st.SetColors(j.uri, c)
		}
	}
}

// passwordLines shows the admin password in the window (never in the log file). In Docker, a
// password chosen in the compose .env is not printed: the logs end up pasted in bug reports.
func passwordLines(cfg *config.Config, saved bool) string {
	where := filepath.Join(filepath.Base(cfg.DataDir), config.EnvFile)
	change := "pra trocar, mude ADMIN_PASSWORD em " + where
	if cfg.InContainer {
		where = cfg.EnvPath
		change = "pra escolher outra, defina ADMIN_PASSWORD no .env do docker compose"
	}
	var title string
	switch {
	case cfg.PasswordGenerated && saved:
		title = "gerada agora, fica guardada em " + where
	case cfg.PasswordGenerated:
		title = "não deu pra guardar, vale até fechar"
	case cfg.InContainer && cfg.PasswordFromEnv:
		return "  Senha do admin: a do ADMIN_PASSWORD no .env do docker compose\n"
	default:
		title = change
	}
	return "  Senha do admin (" + title + "):\n\n" + logx.Big(cfg.AdminPassword) + "\n"
}

func banner(l *logx.Logger, cfg *config.Config, url string, saved bool) {
	b := "\n  Playline " + version.Version + " rodando\n\n"
	if url != "" {
		b += "  Na TV, abra:  " + url + "\n\n" + logx.Big(url[len("http://"):]) + "\n"
		b += "  Ajustes:      " + url + "/admin\n"
	} else {
		b += "  ⚠  Não achei o IP da rede de casa: conecte o PC ao Wi-Fi/cabo ou defina LAN_IP.\n"
	}
	b += passwordLines(cfg, saved)
	b += "  No celular:   Spotify → ícone de aparelhos → \"" + cfg.DeviceName + "\"\n\n"
	if !cfg.InContainer {
		b += "  Feche esta janela (ou Ctrl+C) para encerrar tudo.\n\n"
	}
	l.Raw(b)
}

func lyricsService(log func(string, ...any)) *lyrics.Service {
	l := lyrics.New()
	l.Log = log
	return l
}
