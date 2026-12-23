package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/ansjdev/playline-tv/internal/auth"
	"github.com/ansjdev/playline-tv/internal/jam"
	"github.com/ansjdev/playline-tv/internal/settings"
	"github.com/ansjdev/playline-tv/internal/suggest"
)

// ---- audio ----------------------------------------------------------------------------------

func (s *Server) live(w http.ResponseWriter, r *http.Request) {
	if s.d.Live == nil || !s.d.Live.Handle(w, r) {
		http.NotFound(w, r)
	}
}

func (s *Server) mp3(w http.ResponseWriter, r *http.Request) {
	if s.d.MP3 == nil {
		http.NotFound(w, r)
		return
	}
	s.d.MP3.ServeHTTP(w, r)
}

// ---- TV -------------------------------------------------------------------------------------

func (s *Server) getState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   s.status(),
		"settings": s.publicSettings(s.d.Settings.Get()),
		"playback": withNow(s.d.State.Get()),
	})
}

func (s *Server) getLyrics(w http.ResponseWriter, r *http.Request) {
	if s.d.Lyrics == nil {
		http.NotFound(w, r)
		return
	}
	t, ok := s.tracks.get(r.URL.Query().Get("uri"))
	if !ok {
		writeError(w, http.StatusNotFound, "música desconhecida")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	lines, err := s.d.Lyrics.Get(ctx, songOf(t))
	if err != nil {
		// an error (not "no lyrics"), with no-store: the TV asks again in 30 s
		writeError(w, http.StatusServiceUnavailable, "letra indisponível agora")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	json.NewEncoder(w).Encode(map[string]any{"lines": lines})
}

func (s *Server) writeQR(w http.ResponseWriter, r *http.Request, text string) {
	s.jamMu.Lock()
	if s.jamFor != text {
		svg, err := jam.SVG(text)
		if err != nil {
			s.jamMu.Unlock()
			http.Error(w, "QR", http.StatusInternalServerError)
			return
		}
		s.jamFor, s.jamSVG = text, svg
	}
	svg := s.jamSVG
	s.jamMu.Unlock()
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(svg)
}

// jamQR is the QR of the Jam link (to join the Jam).
func (s *Server) jamQR(w http.ResponseWriter, r *http.Request) {
	st := s.d.Settings.Get()
	if !st.Jam || st.JamLink == "" {
		http.NotFound(w, r)
		return
	}
	s.writeQR(w, r, st.JamLink)
}

// jamPageQR is the QR of the /jam page (to paste a Jam link from the phone).
func (s *Server) jamPageQR(w http.ResponseWriter, r *http.Request) {
	addr := s.d.Address()
	if !s.d.Settings.Get().Jam || addr == "" {
		http.NotFound(w, r)
		return
	}
	s.writeQR(w, r, addr+"/jam")
}

// setJam is used by the /jam page: anyone on the network can show their Jam (like today), unless
// the admin turned the Jam off.
func (s *Server) setJam(w http.ResponseWriter, r *http.Request) {
	if !s.d.Settings.Get().Jam {
		writeError(w, http.StatusForbidden, "a Jam está desligada no admin")
		return
	}
	var body struct {
		Link string `json:"link"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	link := extractLink(body.Link)
	if body.Link != "" && link == "" {
		writeError(w, http.StatusBadRequest, "esse não parece um link de Jam do Spotify")
		return
	}
	if _, err := s.d.Settings.Update(func(v *settings.Settings) { v.JamLink = link }); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "link": link})
}

// extractLink takes the first http(s) link from text ("Join my Jam! https://spotify.link/x").
func extractLink(text string) string {
	for _, f := range strings.Fields(text) {
		if strings.HasPrefix(f, "https://") || strings.HasPrefix(f, "http://") {
			return f
		}
	}
	return ""
}

// disconnect frees the device. The TV's own button needs no password: whoever is in the room can
// already do it from the phone.
func (s *Server) disconnect(w http.ResponseWriter, r *http.Request) {
	if s.d.Player == nil {
		writeError(w, http.StatusServiceUnavailable, "Soloist desligado")
		return
	}
	go s.d.Player.Release(s.ctx, "botão Desconectar")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// postDiag writes one line from the TV to the log (rate-limited; only our pages can send it).
func (s *Server) postDiag(w http.ResponseWriter, r *http.Request) {
	addr := auth.ClientAddr(r)
	if !s.diag.allow(addr) {
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	b, _ := io.ReadAll(io.LimitReader(r.Body, 2048))
	msg := string(b)
	msg = strings.Map(func(c rune) rune {
		if c < 32 {
			return ' '
		}
		return c
	}, msg)
	if len(msg) > 300 {
		msg = msg[:300]
	}
	if msg != "" {
		s.d.Log("[tv %s] %s", addr, msg)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"ok": true, "version": s.d.Version, "clients": s.hub.count()}
	if s.d.Health != nil {
		for k, v := range s.d.Health() {
			out[k] = v
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- start screen ---------------------------------------------------------------------------

func (s *Server) getSuggest(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) > 200 {
		q = q[:200]
	}
	out := map[string]any{"items": []suggest.Item{}, "google": ""}
	if q == "" || s.d.Suggest == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	out["google"] = suggest.GoogleResultsURL(q)
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	items, err := s.d.Suggest.Suggest(ctx, q, "pt-BR")
	if items != nil {
		out["items"] = items
	}
	if err != nil {
		out["error"] = "sem sugestões agora"
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) checkSite(w http.ResponseWriter, r *http.Request) {
	if s.d.Suggest == nil {
		writeJSON(w, http.StatusOK, suggest.FrameCheck{OK: true})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.d.Suggest.CheckFrame(ctx, r.URL.Query().Get("url"), s.selfHosts(r)))
}

// ---- admin ----------------------------------------------------------------------------------

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	res := s.d.Auth.Login(auth.ClientAddr(r), body.Password)
	switch {
	case res.OK:
		auth.SetCookie(w, res.Token)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case res.RetryAfter > 0:
		secs := int(math.Ceil(res.RetryAfter.Seconds()))
		w.Header().Set("Retry-After", fmt.Sprint(secs))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error": fmt.Sprintf("Muitas tentativas. Tente de novo em %s.", humanWait(secs)), "retryAfter": secs})
	default:
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Senha errada", "triesLeft": res.TriesLeft})
	}
}

func humanWait(secs int) string {
	if secs < 90 {
		return fmt.Sprintf("%d s", secs)
	}
	return fmt.Sprintf("%d min", (secs+59)/60)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.CookieName); err == nil {
		s.d.Auth.Logout(c.Value)
	}
	auth.ClearCookie(w)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminStatus(w http.ResponseWriter, r *http.Request) {
	if !s.d.Auth.Authorized(r) {
		writeJSON(w, http.StatusOK, map[string]bool{"loggedIn": false})
		return
	}
	p := s.d.State.Get()
	playing := map[string]any{"connected": p.Connected, "playing": p.Playing}
	if p.Track != nil {
		playing["track"] = p.Track.Name
		playing["artists"] = p.Track.Artists
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"loggedIn": true,
		"settings": s.publicSettings(s.d.Settings.Get()),
		"status":   s.status(),
		"playback": playing,
	})
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "pedido grande demais")
		return
	}
	next := s.d.Settings.Get()
	if err := settings.MergeJSON(&next, body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if next.Page == settings.PageHTML && !s.d.Config.HasPage() {
		writeError(w, http.StatusBadRequest, "não há HTML personalizado: ele só pode ser posto ao criar o container ou a pasta")
		return
	}
	if next.SiteURL != "" {
		if u, err := settings.NormalizeURL(next.SiteURL); err == nil && isSelf(u, s.selfHosts(r)) {
			writeError(w, http.StatusBadRequest, "esse endereço é o próprio Playline")
			return
		}
	}
	saved, err := s.d.Settings.Update(func(v *settings.Settings) { *v = next })
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": s.publicSettings(saved)})
}

func (s *Server) renew(w http.ResponseWriter, r *http.Request) {
	if s.d.Player == nil {
		writeError(w, http.StatusServiceUnavailable, "Soloist desligado")
		return
	}
	go func() {
		if err := s.d.Player.Renew(s.ctx); err != nil {
			s.d.Log("Renovação pedida no admin falhou: %v", err)
		}
	}()
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}
