// Package config reads the infrastructure settings: the things that need a restart
// (Soloist key, ports, admin password). Everything about the screen lives in package settings.
//
// Values come from the process environment first, then from the env file
// (playline-data/playline.env next to the executable, or the Docker .env passed as environment).
package config

import (
	"bufio"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// DataFolder is the folder created next to the executable that holds everything.
const DataFolder = "playline-data"

// EnvFile is the env file name inside the data folder.
const EnvFile = "playline.env"

// Config is the infrastructure configuration.
type Config struct {
	DataDir           string // everything Playline writes: Soloist, ffmpeg, settings, logs
	EnvPath           string // env file that was (or will be) read
	PagePath          string // optional custom HTML page (read only)
	SoloistKey        string
	AdminPassword     string
	PasswordGenerated bool // ADMIN_PASSWORD was empty: made now, SavePassword keeps it for the next starts
	PasswordFromEnv   bool // set as an environment variable (the compose .env in Docker), not in the file
	DeviceName        string
	Port              int
	StretchPort       int // the stretched site is served here, on its own origin (default PORT+1)
	WSPort            int
	Bitrate           int
	LanIP             string
	MDNSRelay         string // auto, on, off
	AudioDevice       string // Windows only: auto, padrao or an output name
	FFmpeg            string // explicit ffmpeg path (optional)
	InContainer       bool
	AllowedHosts      []string // extra host names the server answers to (a reverse proxy domain…)
}

var digits = regexp.MustCompile(`^[0-9]{4,8}$`)

// Home returns the data folder: $PLAYLINE_DATA if set, else playline-data next to the executable.
func Home() (string, error) {
	if d := os.Getenv("PLAYLINE_DATA"); d != "" {
		return filepath.Abs(d)
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return filepath.Join(filepath.Dir(exe), DataFolder), nil
}

// EnvExists reports whether the env file exists in the data folder.
func EnvExists(dataDir string) bool {
	_, err := os.Stat(filepath.Join(dataDir, EnvFile))
	return err == nil
}

// ReadEnvFile parses KEY=VALUE lines. Missing file is not an error.
func ReadEnvFile(path string) (map[string]string, error) {
	out := map[string]string{}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(strings.TrimPrefix(k, "export "))
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
			v = v[1 : len(v)-1]
		}
		out[k] = v
	}
	return out, sc.Err()
}

// WriteEnvFile writes values in a stable order with comments, readable by hand.
func WriteEnvFile(path string, values map[string]string) error {
	order := []struct{ key, comment string }{
		{"SOLOIST_API_KEY", "Chave do Soloist (gere em https://developer.spotify.com/dashboard/soloist). Nunca sai deste computador"},
		{"ADMIN_PASSWORD", "Senha do /admin, só números, 4 a 8 dígitos. Vazia = o Playline gera uma e guarda aqui"},
		{"DEVICE_NAME", "Nome na lista de aparelhos do Spotify"},
		{"PORT", "Porta que a TV abre (http://<este computador>:PORT)"},
		{"STRETCH_PORT", "Porta do site esticado (ajuste \"Esticar o site\" no /admin). Vazio = PORT+1; libere no firewall junto com PORT"},
		{"WS_PORT", "Porta local de controle do Soloist (nunca aberta pra rede)"},
		{"BITRATE", "Qualidade do som enviado pra TV, em kbit/s"},
		{"LAN_IP", "IP deste computador na rede de casa (vazio = automático)"},
		{"MDNS_RELAY", "Repetir o anúncio do Spotify na rede de casa (ajuda com VPN): auto, on, off"},
		{"AUDIO_DEVICE", "Só no Windows: auto (procura saída virtual), padrao (caixas do PC) ou o nome da saída"},
		{"ALLOWED_HOSTS", "Nomes extras pelos quais o Playline pode ser aberto, separados por vírgula (ex.: tv.minhacasa.com)"},
	}
	var b strings.Builder
	b.WriteString("# Playline TV: o que precisa reabrir o programa. A tela se ajusta no /admin, na hora.\n\n")
	known := map[string]bool{}
	for _, o := range order {
		known[o.key] = true
		v, ok := values[o.key]
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "# %s\n%s=%s\n\n", o.comment, o.key, v)
	}
	// keys written by hand (FFMPEG, PAGE_HTML…) stay, after the known ones
	var extra []string
	for k := range values {
		if !known[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		fmt.Fprintf(&b, "%s=%s\n", k, values[k])
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// write a copy and swap it in, so a crash halfway never leaves a cut file (and no key)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o600); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// SavePassword writes a generated admin password to the settings file, so the next starts use
// the same one. In Docker the file lives in the /data volume and the compose .env, if it sets
// ADMIN_PASSWORD, still wins.
func (c *Config) SavePassword() error {
	if !c.PasswordGenerated {
		return nil
	}
	return SetEnvValue(c.EnvPath, "ADMIN_PASSWORD", c.AdminPassword)
}

// SetEnvValue changes one key in the settings file and keeps the others.
func SetEnvValue(path, key, value string) error {
	values, err := ReadEnvFile(path)
	if err != nil {
		return err
	}
	values[key] = value
	return WriteEnvFile(path, values)
}

// Load builds the configuration. getenv is os.Getenv in production (injectable for tests).
func Load(dataDir string, getenv func(string) string) (*Config, error) {
	envPath := filepath.Join(dataDir, EnvFile)
	file, err := ReadEnvFile(envPath)
	if err != nil {
		return nil, fmt.Errorf("lendo %s: %w", envPath, err)
	}
	get := func(k, def string) string {
		if v := strings.TrimSpace(getenv(k)); v != "" {
			return v
		}
		if v := strings.TrimSpace(file[k]); v != "" {
			return v
		}
		return def
	}
	var problems []string
	num := func(k string, def, min, max int) int {
		s := get(k, strconv.Itoa(def))
		n, err := strconv.Atoi(s)
		if err != nil || n < min || n > max {
			problems = append(problems, fmt.Sprintf("%s=%q tem que ser um número de %d a %d", k, s, min, max))
			return def
		}
		return n
	}

	c := &Config{
		DataDir:     dataDir,
		EnvPath:     envPath,
		SoloistKey:  get("SOLOIST_API_KEY", ""),
		DeviceName:  get("DEVICE_NAME", "Playline"),
		Port:        num("PORT", 8080, 1, 65535),
		StretchPort: num("STRETCH_PORT", 0, 0, 65535),
		WSPort:      num("WS_PORT", 9123, 1, 65535),
		Bitrate:     num("BITRATE", 192, 64, 320),
		LanIP:       get("LAN_IP", ""),
		MDNSRelay:   strings.ToLower(get("MDNS_RELAY", "auto")),
		AudioDevice: get("AUDIO_DEVICE", "auto"),
		FFmpeg:      get("FFMPEG", ""),
		InContainer: get("PLAYLINE_CONTAINER", "") == "1",
	}
	for _, h := range strings.Split(get("ALLOWED_HOSTS", ""), ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			c.AllowedHosts = append(c.AllowedHosts, h)
		}
	}
	c.PagePath = get("PAGE_HTML", defaultPagePath(c))

	switch c.MDNSRelay {
	case "auto", "on", "off":
	default:
		problems = append(problems, fmt.Sprintf("MDNS_RELAY=%q tem que ser auto, on ou off", c.MDNSRelay))
		c.MDNSRelay = "auto"
	}
	if c.StretchPort == 0 {
		c.StretchPort = c.Port + 1
		if c.Port == 65535 {
			c.StretchPort = c.Port - 1
		}
	}
	if c.Port == c.WSPort {
		problems = append(problems, "PORT e WS_PORT têm que ser diferentes")
	}
	if c.StretchPort == c.Port || c.StretchPort == c.WSPort {
		problems = append(problems, "STRETCH_PORT tem que ser diferente de PORT e de WS_PORT")
	}

	pass := get("ADMIN_PASSWORD", "")
	switch {
	case pass == "":
		c.AdminPassword = RandomDigits(6)
		c.PasswordGenerated = true
	case !digits.MatchString(pass):
		problems = append(problems, "ADMIN_PASSWORD tem que ter só números, de 4 a 8 dígitos (o controle da TV digita números)")
	default:
		c.AdminPassword = pass
		c.PasswordFromEnv = strings.TrimSpace(getenv("ADMIN_PASSWORD")) != ""
	}

	if len(problems) > 0 {
		return c, &Error{Problems: problems}
	}
	return c, nil
}

func defaultPagePath(c *Config) string {
	if c.InContainer {
		return "/config/page.html"
	}
	return filepath.Join(c.DataDir, "page.html")
}

// RelayEnabled reports whether the mDNS relay should run.
func (c *Config) RelayEnabled() bool {
	switch c.MDNSRelay {
	case "on":
		return true
	case "off":
		return false
	}
	return runtime.GOOS == "windows" && !c.InContainer
}

// HasPage reports whether a custom HTML page was provided.
func (c *Config) HasPage() bool {
	st, err := os.Stat(c.PagePath)
	return err == nil && !st.IsDir()
}

// Error lists every configuration problem at once.
type Error struct{ Problems []string }

func (e *Error) Error() string { return "configuração inválida: " + strings.Join(e.Problems, "; ") }

// RandomDigits returns n random decimal digits.
func RandomDigits(n int) string {
	b := make([]byte, n)
	for i := range b {
		d, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			panic(err)
		}
		b[i] = byte('0' + d.Int64())
	}
	return string(b)
}

// ValidPassword reports whether s is an acceptable admin password.
func ValidPassword(s string) bool { return digits.MatchString(s) }
