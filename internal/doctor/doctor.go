// Package doctor checks everything Playline depends on and says, in plain words, what to fix.
// A short version runs at every start (problems go to the log and /admin); `playline doctor` runs
// the full one. It never prints the Soloist key or the admin password.
package doctor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/ansjdev/playline-tv/internal/audio"
	"github.com/ansjdev/playline-tv/internal/config"
	"github.com/ansjdev/playline-tv/internal/fetch"
	"github.com/ansjdev/playline-tv/internal/netinfo"
	"github.com/ansjdev/playline-tv/internal/platform"
	"github.com/ansjdev/playline-tv/internal/settings"
	"github.com/ansjdev/playline-tv/internal/soloist"
)

// Level of a check.
type Level int

// Levels.
const (
	OK Level = iota
	Warn
	Fail
)

// Check is one line of the report.
type Check struct {
	Name   string `json:"name"`
	Level  Level  `json:"level"`
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

// Options select what runs.
type Options struct {
	Full      bool // also check the running server, mDNS and the firewall rules
	Offline   bool // never download (ffmpeg)
	Running   bool // called from inside the server (skip the port and health checks)
	NoSoloist bool // --no-soloist: skip the key, the Soloist and the sound
}

// Run checks cfg (which may be partial when it failed to load: pass the load error).
func Run(ctx context.Context, cfg *config.Config, loadErr error, o Options) []Check {
	var out []Check
	add := func(c Check) { out = append(out, c) }

	// configuration
	if loadErr != nil {
		detail := loadErr.Error()
		if ce, ok := loadErr.(*config.Error); ok {
			detail = strings.Join(ce.Problems, "; ")
		}
		add(Check{"Configuração", Fail, detail, "corrija " + envFile(cfg)})
		return out
	}
	switch {
	case o.NoSoloist:
		add(Check{"Configuração", OK, "modo sem Spotify (--no-soloist)", ""})
	case cfg.SoloistKey == "":
		add(Check{"Configuração", Fail, "falta a chave do Soloist (SOLOIST_API_KEY)",
			"gere em https://developer.spotify.com/dashboard/soloist e ponha " + envIn(cfg)})
	case cfg.PasswordGenerated:
		add(Check{"Configuração", OK, "chave do Soloist definida; senha do admin vazia: o Playline gera uma no próximo início e guarda", ""})
	default:
		add(Check{"Configuração", OK, fmt.Sprintf("chave do Soloist definida; senha do admin definida (%d dígitos)", len(cfg.AdminPassword)), ""})
	}
	if _, err := settings.Open(cfg.DataDir, cfg.HasPage()); err != nil {
		add(Check{"Ajustes", Fail, err.Error(), "apague " + filepath.Join(cfg.DataDir, "settings.json") + " para voltar ao padrão"})
	}
	if cfg.PagePath != "" {
		if _, err := os.Stat(cfg.PagePath); err == nil {
			add(Check{"HTML personalizado", OK, cfg.PagePath, ""})
		}
	}

	// Soloist
	if o.NoSoloist {
		// nothing to check
	} else if bin, err := soloist.FindBinary(cfg.DataDir); err != nil {
		add(Check{"Soloist", Warn, "ainda não baixado", "ele é baixado sozinho do site do Spotify ao iniciar"})
	} else {
		days := daysLeft(cfg.DataDir)
		switch {
		case days < 0:
			add(Check{"Soloist", OK, "baixado (" + bin + ")", ""})
		case days <= 3:
			add(Check{"Soloist", Warn, fmt.Sprintf("expira em %d dia(s)", days), "o Playline renova sozinho; para forçar: /admin → Renovar o Soloist"})
		default:
			add(Check{"Soloist", OK, fmt.Sprintf("baixado, expira em %d dias (renova sozinho)", days), ""})
		}
	}

	// ffmpeg
	if p, err := fetch.FFmpeg(ctx, cfg.FFmpeg, cfg.DataDir, true, func(string, ...any) {}); err != nil {
		lvl, fix := Fail, "sudo apt install ffmpeg"
		if runtime.GOOS == "windows" {
			lvl, fix = Warn, "ele é baixado sozinho ao iniciar"
		}
		add(Check{"ffmpeg", lvl, err.Error(), fix})
	} else {
		add(Check{"ffmpeg", OK, p, ""})
	}

	// sound
	if o.NoSoloist {
		// nothing to capture
	} else if detail, err := audio.CheckAudio(ctx, audio.SourceConfig{DataDir: cfg.DataDir, AudioDevice: cfg.AudioDevice}); err != nil {
		lvl := Fail
		if runtime.GOOS == "windows" && !strings.Contains(err.Error(), "compilado") {
			lvl = Warn
		}
		add(Check{"Som", lvl, err.Error(), ""})
	} else {
		add(Check{"Som", OK, detail, ""})
	}

	// network
	ifs := netinfo.Interfaces()
	home := cfg.LanIP
	if home == "" {
		home = netinfo.HomeIP(ifs)
	}
	if home == "" {
		add(Check{"Rede", Fail, "nenhum IP de rede local (192.168.x, 10.x, 172.16-31.x)", "conecte o PC ao Wi-Fi/cabo de casa ou defina LAN_IP"})
	} else {
		add(Check{"Rede", OK, fmt.Sprintf("na TV, abra http://%s:%d", home, cfg.Port), ""})
	}
	if vpns := netinfo.VPNs(ifs); len(vpns) > 0 {
		fix := "o repetidor de anúncio está ligado (MDNS_RELAY), deve funcionar"
		if !cfg.RelayEnabled() {
			fix = "se o aparelho não aparecer no celular, defina MDNS_RELAY=on e LAN_IP=" + home
		}
		add(Check{"VPN", Warn, "VPN ligada (" + strings.Join(vpns, ", ") + "): o anúncio do Spotify pode sair por ela", fix})
	}
	if cfg.InContainer && home != "" && strings.HasPrefix(home, "172.") && !anyIn(ifs, "192.168.", "10.") {
		add(Check{"Docker", Fail, "o container não está na rede de casa (modo bridge)", "use network_mode: host no docker-compose.yml"})
	}
	if !o.Running {
		if err := portFree(cfg.Port); err != nil {
			if h, herr := health(ctx, cfg.Port); herr == nil {
				add(Check{"Porta", OK, fmt.Sprintf("%d: o Playline já está rodando (versão %v)", cfg.Port, h["version"]), ""})
			} else {
				add(Check{"Porta", Fail, fmt.Sprintf("%d em uso por outro programa", cfg.Port), "feche o outro programa ou mude PORT " + envIn(cfg)})
			}
		} else {
			add(Check{"Porta", OK, fmt.Sprintf("%d livre", cfg.Port), ""})
		}
		if cfg.StretchPort > 0 && portFree(cfg.StretchPort) != nil {
			add(Check{"Porta", Warn, fmt.Sprintf("%d (site esticado) em uso por outro programa: \"Esticar o site\" não vai funcionar", cfg.StretchPort),
				"feche o outro programa ou mude STRETCH_PORT " + envIn(cfg)})
		}
	}

	// firewall
	out = append(out, firewallChecks(ctx, cfg, ifs, home)...)
	return out
}

func firewallChecks(ctx context.Context, cfg *config.Config, ifs []netinfo.Iface, home string) []Check {
	if cfg.InContainer {
		return []Check{{"Firewall", OK, "no Docker vale o firewall do servidor: libere " + tcpPorts(cfg) + " e 5353/udp nele", ""}}
	}
	switch runtime.GOOS {
	case "windows":
		alias, profile := homeProfile(platform.NetworkProfiles(ctx), ifs, home)
		progs := map[string]string{}
		if exe, err := os.Executable(); err == nil {
			progs["o Playline"] = exe
		}
		if bin, err := soloist.FindBinary(cfg.DataDir); err == nil {
			progs["o Soloist"] = bin
		}
		paths := make([]string, 0, len(progs))
		for _, p := range progs {
			paths = append(paths, p)
		}
		return windowsFirewall(platform.ProgramRules(ctx, paths), progs, alias, profile)
	default:
		switch fw := platform.Firewall(); fw {
		case "":
			return []Check{{"Firewall", OK, "nenhum firewall ativo (ufw/firewalld)", ""}}
		default:
			return []Check{{"Firewall", Warn, fw + " ativo: confira se " + tcpPorts(cfg) + " e 5353/udp estão liberadas", "playline firewall add"}}
		}
	}
}

// tcpPorts names the TCP ports the TV opens: the page and, when set, the stretched site.
func tcpPorts(cfg *config.Config) string {
	if cfg.StretchPort > 0 && cfg.StretchPort != cfg.Port {
		return fmt.Sprintf("as portas %d/tcp e %d/tcp", cfg.Port, cfg.StretchPort)
	}
	return "a porta " + strconv.Itoa(cfg.Port) + "/tcp"
}

// homeProfile returns the name and profile (Public, Private, Domain) of the home network's
// interface; "" when unknown.
func homeProfile(profiles map[string]string, ifs []netinfo.Iface, home string) (string, string) {
	for _, i := range ifs {
		for _, ip := range i.IPs {
			if ip == home {
				p := profiles[i.Name]
				if p == "DomainAuthenticated" {
					p = "Domain"
				}
				return i.Name, p
			}
		}
	}
	return "", ""
}

// windowsFirewall looks at the rules that apply to our programs on the home network's profile,
// whoever made them (`playline firewall add` or the Windows prompt): what counts is whether the
// TV and the phone get through.
func windowsFirewall(rules []platform.ProgramRule, progs map[string]string, alias, profile string) []Check {
	check := profile
	if check == "" {
		check = "Private"
	}
	var blocked, missing []string
	for _, name := range []string{"o Playline", "o Soloist"} {
		p, ok := progs[name]
		if !ok {
			continue
		}
		switch allowed, block := platform.ProgramAllowed(rules, p, check); {
		case block:
			blocked = append(blocked, name)
		case !allowed:
			missing = append(missing, name)
		}
	}
	where := "rede " + profileName(check)
	switch {
	case len(blocked) > 0:
		return []Check{{"Firewall", Warn, "o Windows tem uma regra que bloqueia " + strings.Join(blocked, " e ") + " na " + where + ": a TV e o celular não chegam",
			"Painel de Controle → Firewall do Windows Defender → Permitir um aplicativo: libere " + strings.Join(blocked, " e ") + " na " + where}}
	case len(missing) > 0 && check == "Public":
		name := "A rede"
		if alias != "" {
			name = "A rede \"" + alias + "\""
		}
		return []Check{{"Perfil da rede", Warn, name + " está como Pública e nada libera " + strings.Join(missing, " e ") + " nela: o Windows bloqueia a TV e o celular",
			"Configurações → Rede e Internet → " + alias + " → Perfil de rede: Privada; depois playline firewall add"}}
	case len(missing) > 0:
		return []Check{{"Firewall", Warn, "nada libera " + strings.Join(missing, " e ") + " no firewall: a TV e o celular podem não achar o PC", "playline firewall add"}}
	}
	return []Check{{"Firewall", OK, "o Windows deixa a TV e o celular chegarem (" + where + ")", ""}}
}

func profileName(p string) string {
	switch p {
	case "Public":
		return "Pública"
	case "Domain":
		return "de domínio"
	}
	return "Privada"
}

// Notes turns the problems of a report into short lines for the log and /admin.
func Notes(checks []Check) []string {
	var out []string
	for _, c := range checks {
		if c.Level == OK {
			continue
		}
		s := c.Name + ": " + c.Detail
		if c.Fix != "" {
			s += " → " + c.Fix
		}
		out = append(out, s)
	}
	return out
}

// Print writes the report for people.
func Print(w io.Writer, checks []Check) (failed bool) {
	width := 0
	for _, c := range checks {
		width = max(width, len([]rune(c.Name)))
	}
	for _, c := range checks {
		mark := "✓"
		switch c.Level {
		case Warn:
			mark = "!"
		case Fail:
			mark, failed = "✗", true
		}
		pad := strings.Repeat(" ", width-len([]rune(c.Name)))
		fmt.Fprintf(w, "  %s  %s%s  %s\n", mark, c.Name, pad, c.Detail)
		if c.Fix != "" {
			fmt.Fprintf(w, "     %s  → %s\n", strings.Repeat(" ", width), c.Fix)
		}
	}
	return failed
}

func envPath(cfg *config.Config) string {
	if cfg != nil && cfg.EnvPath != "" {
		return cfg.EnvPath
	}
	return "playline-data/playline.env"
}

// envFile names the settings file ("o arquivo …" or, in Docker, "o .env do docker compose").
func envFile(cfg *config.Config) string {
	if cfg != nil && cfg.InContainer {
		return "o .env do docker compose"
	}
	return "o arquivo " + envPath(cfg)
}

// envIn says where to put a value ("em …" or, in Docker, "no .env do docker compose").
func envIn(cfg *config.Config) string {
	if cfg != nil && cfg.InContainer {
		return "no .env do docker compose"
	}
	return "em " + envPath(cfg)
}

var expiresRe = regexp.MustCompile(`(?i)expires in (\d+) day`)

// daysLeft reads the last "expires in N days" from the Soloist log, or -1.
func daysLeft(dataDir string) int {
	b, err := os.ReadFile(filepath.Join(dataDir, "soloist.log"))
	if err != nil {
		return -1
	}
	m := expiresRe.FindAllSubmatch(b, -1)
	if len(m) == 0 {
		return -1
	}
	n, _ := strconv.Atoi(string(m[len(m)-1][1]))
	return n
}

func anyIn(ifs []netinfo.Iface, prefixes ...string) bool {
	for _, i := range ifs {
		for _, ip := range i.IPs {
			for _, p := range prefixes {
				if strings.HasPrefix(ip, p) {
					return true
				}
			}
		}
	}
	return false
}

func portFree(port int) error {
	l, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		return err
	}
	return l.Close()
}

func health(ctx context.Context, port int) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(port)+"/api/health", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var m map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return nil, err
	}
	return m, nil
}
