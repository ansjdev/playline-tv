// Command playline shows a web page on the TV with a Spotify player under it. It is portable:
// run it and it creates playline-data/ next to itself with everything it needs.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/ansjdev/playline-tv/internal/app"
	"github.com/ansjdev/playline-tv/internal/config"
	"github.com/ansjdev/playline-tv/internal/console"
	"github.com/ansjdev/playline-tv/internal/doctor"
	"github.com/ansjdev/playline-tv/internal/fetch"
	"github.com/ansjdev/playline-tv/internal/logx"
	"github.com/ansjdev/playline-tv/internal/netinfo"
	"github.com/ansjdev/playline-tv/internal/platform"
	"github.com/ansjdev/playline-tv/internal/proc"
	"github.com/ansjdev/playline-tv/internal/setup"
	"github.com/ansjdev/playline-tv/internal/soloist"
	"github.com/ansjdev/playline-tv/internal/supervisor"
	"github.com/ansjdev/playline-tv/internal/version"
	"github.com/ansjdev/playline-tv/web"
)

const usage = `Playline %s: uma página na TV com um player do Spotify embaixo.

Uso:
  playline                  abre (na 1ª vez, faz 3 perguntas) e fica rodando; fechar a janela encerra tudo
  playline doctor           confere tudo e diz o que corrigir
  playline firewall add     libera o Playline no firewall (só rede Privada/local)
  playline firewall remove  tira as regras do Playline do firewall
  playline firewall show    mostra as regras
  playline version          mostra a versão
  playline health           sai com 0 se o servidor responde (usado pelo HEALTHCHECK do Docker)

Opções:
  --no-soloist   só a página e silêncio (sem Spotify), pra testar a TV
  --offline      não baixa nada

Tudo fica na pasta playline-data, ao lado do executável (ou em $PLAYLINE_DATA).
`

type flags struct {
	noSoloist, offline, elevated bool
	rest                         []string
}

func parse(args []string) (flags, error) {
	var f flags
	for _, a := range args {
		switch a {
		case "--no-soloist":
			f.noSoloist = true
		case "--offline":
			f.offline = true
		case "--elevated":
			f.elevated = true
		default:
			if strings.HasPrefix(a, "-") {
				return f, fmt.Errorf("opção desconhecida: %s", a)
			}
			f.rest = append(f.rest, a)
		}
	}
	return f, nil
}

func main() {
	console.Setup()
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	f, err := parse(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Fprintf(os.Stderr, usage, version.Version)
		os.Exit(2)
	}
	switch cmd {
	case "":
		os.Exit(runDefault(f))
	case "serve":
		os.Exit(runServe(f))
	case "doctor":
		os.Exit(runDoctor(f))
	case "firewall":
		os.Exit(runFirewall(f))
	case "health":
		os.Exit(runHealth())
	case "version":
		fmt.Printf("playline %s (%s/%s)\n", version.Version, runtime.GOOS, runtime.GOARCH)
	case "help":
		fmt.Printf(usage, version.Version)
	default:
		fmt.Fprintf(os.Stderr, "comando desconhecido: %s\n\n", cmd)
		fmt.Fprintf(os.Stderr, usage, version.Version)
		os.Exit(2)
	}
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// pause keeps a double-clicked window open on Windows so the message can be read.
func pause() {
	if runtime.GOOS == "windows" && term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Print("\nAperte Enter para fechar.")
		bufio.NewReader(os.Stdin).ReadString('\n')
	}
}

func fail(code int, format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "\n  ✗ "+format+"\n", a...)
	pause()
	return code
}

func printConfigError(err error) {
	var ce *config.Error
	if errors.As(err, &ce) {
		fmt.Fprintln(os.Stderr, "\n  A configuração tem problemas:")
		for _, p := range ce.Problems {
			fmt.Fprintln(os.Stderr, "   - "+p)
		}
		return
	}
	fmt.Fprintln(os.Stderr, "\n  "+err.Error())
}

// runDefault: first-run assistant if needed, then the server under its own supervisor.
func runDefault(f flags) int {
	dataDir, err := config.Home()
	if err != nil {
		return fail(1, "%v", err)
	}
	if os.Getenv("PLAYLINE_CONTAINER") == "1" {
		return runServe(f)
	}
	if !config.EnvExists(dataDir) {
		if code := firstRun(dataDir, f); code != 0 {
			return code
		}
	}
	cfg, err := config.Load(dataDir, os.Getenv)
	if err != nil {
		printConfigError(err)
		fmt.Fprintf(os.Stderr, "\n  Corrija o arquivo %s e abra de novo.\n", cfg.EnvPath)
		pause()
		return supervisor.ExitConfig
	}
	if cfg.SoloistKey == "" && !f.noSoloist {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return fail(supervisor.ExitConfig, "Falta a chave do Soloist (SOLOIST_API_KEY) em %s.\n    Gere em https://developer.spotify.com/dashboard/soloist", cfg.EnvPath)
		}
		key, err := setup.AskKey(newTerminal())
		if err != nil {
			return fail(1, "%v", err)
		}
		if err := config.SetEnvValue(cfg.EnvPath, "SOLOIST_API_KEY", key); err != nil {
			return fail(1, "não consegui salvar a chave em %s: %v", cfg.EnvPath, err)
		}
		fmt.Printf("       Chave salva em %s\n", cfg.EnvPath)
	}
	// closing the window ends the server and everything it opened
	if err := proc.TieChildrenToThisProcess(); err != nil {
		fmt.Printf("  ⚠ %v (os programas filhos ainda fecham numa saída normal)\n", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return fail(1, "%v", err)
	}
	child := []string{"serve"}
	if f.noSoloist {
		child = append(child, "--no-soloist")
	}
	if f.offline {
		child = append(child, "--offline")
	}
	ctx, stop := signalContext()
	defer stop()
	code := supervisor.Run(ctx, exe, child, func(format string, a ...any) { fmt.Printf("  "+format+"\n", a...) })
	if code != 0 {
		pause()
	}
	return code
}

// newTerminal reads answers from the console; secrets are read without echo.
func newTerminal() setup.Terminal {
	return setup.Terminal{
		In:  bufio.NewReader(os.Stdin),
		Out: os.Stdout,
		ReadSecret: func() (string, error) {
			b, err := term.ReadPassword(int(os.Stdin.Fd()))
			return string(b), err
		},
	}
}

// firstRun asks the 3 questions, downloads what is needed and offers the firewall rules.
func firstRun(dataDir string, f flags) int {
	envPath := filepath.Join(dataDir, config.EnvFile)
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		if err := config.WriteEnvFile(envPath, templateValues(setup.Answers{DeviceName: "Playline"})); err != nil {
			return fail(1, "não consegui criar %s: %v", envPath, err)
		}
		return fail(supervisor.ExitConfig, "Primeira vez: preencha a chave do Soloist em %s e abra de novo.", envPath)
	}
	t := newTerminal()
	answers, err := setup.Ask(t)
	if err != nil {
		return fail(1, "%v", err)
	}
	if err := config.WriteEnvFile(envPath, templateValues(answers)); err != nil {
		return fail(1, "não consegui salvar %s: %v", envPath, err)
	}
	fmt.Printf("\n  Salvo em %s (dá pra editar depois).\n\n", envPath)
	if f.noSoloist || f.offline {
		return 0
	}
	ctx, stop := signalContext()
	defer stop()
	say := func(format string, a ...any) { fmt.Printf("  "+format+"\n", a...) }
	soloistBin, err := soloist.FindBinary(dataDir)
	if err != nil {
		if soloistBin, err = soloist.Install(ctx, dataDir, say); err != nil {
			say("⚠  Não consegui baixar o Soloist agora (%v). Tento de novo ao abrir.", err)
		}
	}
	if _, err := fetch.FFmpeg(ctx, "", dataDir, false, say); err != nil {
		say("⚠  %v", err)
	}
	cfg, err := config.Load(dataDir, os.Getenv)
	if err != nil {
		return 0
	}
	offerFirewall(ctx, t, cfg, soloistBin)
	return 0
}

func templateValues(a setup.Answers) map[string]string {
	v := a.Values()
	for k, d := range map[string]string{"PORT": "8080", "WS_PORT": "9123", "BITRATE": "192",
		"LAN_IP": "", "MDNS_RELAY": "auto", "AUDIO_DEVICE": "auto"} {
		v[k] = d
	}
	return v
}

func firewallRules(cfg *config.Config, soloistBin string) (string, []platform.Rule) {
	ports := platform.Ports{HTTP: cfg.Port, Stretch: cfg.StretchPort, LAN: netinfo.HomeSubnet(netinfo.Interfaces())}
	switch fw := platform.Firewall(); fw {
	case "windows":
		ports.Exe, _ = os.Executable()
		ports.Soloist = soloistBin
		return fw, platform.WindowsRules(ports)
	case "ufw":
		return fw, platform.UfwRules(ports)
	case "firewalld":
		return fw, platform.FirewalldRules(ports)
	}
	return "", nil
}

func offerFirewall(ctx context.Context, t setup.Terminal, cfg *config.Config, soloistBin string) {
	fw, rules := firewallRules(cfg, soloistBin)
	if fw == "" {
		fmt.Println("  Firewall: nenhum ativo, nada a liberar.")
		return
	}
	fmt.Println("  Firewall: para a TV e o celular acharem este computador, o Playline libera (só rede Privada/local):")
	for _, r := range rules {
		if r.What != "aplicar" {
			fmt.Println("    - " + r.What)
		}
	}
	if runtime.GOOS == "windows" {
		fmt.Println("  O Windows vai pedir permissão de administrador uma vez.")
	} else {
		fmt.Println("  Comandos (com sudo):")
		for _, r := range rules {
			fmt.Println("    sudo " + platform.Quote(r.Command))
		}
	}
	ok, err := setup.YesNo(t, "  Liberar agora?")
	if err != nil || !ok {
		fmt.Println("  Tudo bem. Depois é só rodar: playline firewall add")
		return
	}
	if err := platform.ApplyRules(ctx, rules, []string{"firewall", "add"}); err != nil {
		fmt.Printf("  ⚠  Não deu: %v\n  Tente depois com: playline firewall add\n", err)
		return
	}
	fmt.Println("  ✓ Firewall liberado.")
}

// runServe runs the server in this process (the supervisor's child, or Docker's entrypoint).
// runHealth asks the running server for /api/health on this machine.
func runHealth() int {
	port := 8080
	if dataDir, err := config.Home(); err == nil {
		if cfg, err := config.Load(dataDir, os.Getenv); err == nil || cfg.Port != 0 {
			port = cfg.Port
		}
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/health", port))
	if err != nil {
		fmt.Fprintln(os.Stderr, "sem resposta:", err)
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "HTTP", resp.StatusCode)
		return 1
	}
	return 0
}

func runServe(f flags) int {
	dataDir, err := config.Home()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	cfg, err := config.Load(dataDir, os.Getenv)
	if err != nil {
		printConfigError(err)
		return supervisor.ExitConfig
	}
	log := logx.New(os.Stdout, filepath.Join(dataDir, "logs"))
	defer log.Close()
	passwordSaved := false
	if cfg.PasswordGenerated {
		if err := cfg.SavePassword(); err != nil {
			log.Printf("⚠ não consegui guardar a senha gerada em %s: %v (ela vale até fechar)", cfg.EnvPath, err)
		} else {
			passwordSaved = true
		}
	}
	if err := proc.TieChildrenToThisProcess(); err != nil {
		log.Printf("⚠ %v (os programas filhos ainda fecham numa saída normal)", err)
	}
	ctx, stop := signalContext()
	defer stop()
	err = app.Serve(ctx, app.Options{Config: cfg, Log: log, Web: web.Dist(), NoSoloist: f.noSoloist, Offline: f.offline, PasswordSaved: passwordSaved})
	if err != nil {
		log.Printf("✗ %v", err)
		if errors.Is(err, app.ErrWatchdog) {
			return 1
		}
		if strings.Contains(err.Error(), "porta") {
			return supervisor.ExitConfig
		}
		return 1
	}
	log.Printf("Playline encerrado.")
	return 0
}

func runDoctor(f flags) int {
	dataDir, err := config.Home()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	cfg, lerr := config.Load(dataDir, os.Getenv)
	if cfg == nil {
		cfg = &config.Config{DataDir: dataDir, EnvPath: filepath.Join(dataDir, config.EnvFile)}
	}
	// in Docker the settings come from the compose .env, not from a file in /data
	inDocker := os.Getenv("PLAYLINE_CONTAINER") == "1"
	switch {
	case f.noSoloist || inDocker || os.Getenv("SOLOIST_API_KEY") != "":
	case !config.EnvExists(dataDir):
		lerr = fmt.Errorf("ainda não configurado: abra o playline uma vez (ele pergunta) ou crie %s", cfg.EnvPath)
	}
	ctx, stop := signalContext()
	defer stop()
	fmt.Printf("\n  Playline %s — diagnóstico (%s)\n\n", version.Version, dataDir)
	checks := doctor.Run(ctx, cfg, lerr, doctor.Options{Full: true, Offline: f.offline, NoSoloist: f.noSoloist})
	failed := doctor.Print(os.Stdout, checks)
	fmt.Println()
	if failed {
		return 1
	}
	return 0
}

func runFirewall(f flags) int {
	action := "show"
	if len(f.rest) > 0 {
		action = f.rest[0]
	}
	dataDir, err := config.Home()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	cfg, err := config.Load(dataDir, os.Getenv)
	if cfg == nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	soloistBin, _ := soloist.FindBinary(dataDir)
	fw, rules := firewallRules(cfg, soloistBin)
	ctx, stop := signalContext()
	defer stop()
	switch action {
	case "show":
		if fw == "" {
			fmt.Println("Nenhum firewall ativo (ufw/firewalld): nada a liberar.")
			return 0
		}
		present := platform.RulesPresent(ctx)
		fmt.Printf("Firewall: %s. Regras do Playline (só rede Privada/local):\n", fw)
		for _, r := range rules {
			mark := " "
			if present != nil {
				mark = "✗"
				if present[r.Name] {
					mark = "✓"
				}
			}
			fmt.Printf("  %s %s\n      %s\n", mark, r.What, platform.Quote(r.Command))
		}
		if soloistBin == "" && runtime.GOOS == "windows" {
			fmt.Println("\n  O Soloist ainda não foi baixado: a regra dele entra depois do primeiro início.")
		}
		return 0
	case "add":
		if fw == "" {
			fmt.Println("Nenhum firewall ativo (ufw/firewalld): nada a liberar.")
			return 0
		}
		if err := platform.ApplyRules(ctx, rules, []string{"firewall", "add"}); err != nil {
			return fail(1, "%v", err)
		}
		if !f.elevated {
			fmt.Println("✓ Firewall liberado para o Playline (só rede Privada/local).")
		}
		return 0
	case "remove":
		if err := platform.RemoveRules(ctx, []string{"firewall", "remove"}); err != nil {
			return fail(1, "%v", err)
		}
		if !f.elevated {
			fmt.Println("✓ Regras do Playline removidas.")
		}
		return 0
	}
	fmt.Fprintf(os.Stderr, "use: playline firewall add | remove | show\n")
	return 2
}
