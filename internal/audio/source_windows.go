//go:build windows

package audio

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ansjdev/playline-tv/internal/proc"
)

// The capture helper (capture/, Rust, WASAPI process loopback) is built by CI and embedded.
//
//go:embed winhelper
var winhelper embed.FS

type wasapiSource struct {
	cfg    SourceConfig
	helper string
}

// NewSource returns the Windows capture: records only the Soloist process, whatever output it
// plays to. If a virtual output exists (Steam Streaming, VB-Cable), the Soloist plays there and
// the PC stays silent.
func NewSource(cfg SourceConfig) Source { return &wasapiSource{cfg: cfg} }

// HelperPath extracts the embedded helper into dataDir/bin and returns its path.
func HelperPath(dataDir string) (string, error) {
	data, err := winhelper.ReadFile("winhelper/capture.exe")
	if err != nil {
		return "", errors.New("este playline.exe foi compilado sem o capturador de som (capture.exe); use a versão da Release")
	}
	path := filepath.Join(dataDir, "bin", "capture.exe")
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return "", err
	}
	return path, os.Rename(tmp, path)
}

// Device is a Windows audio output.
type Device struct {
	ID, Name string
	Default  bool
}

// ParseDevices reads `capture.exe --devices` (id<TAB>name<TAB>padrao).
func ParseDevices(out string) []Device {
	var list []Device
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 2 || f[0] == "" {
			continue
		}
		list = append(list, Device{ID: f[0], Name: f[1], Default: len(f) > 2 && f[2] == "padrao"})
	}
	return list
}

// PickDevice chooses the Soloist output: an explicit name, the PC speakers ("padrao") or, for
// "auto", a virtual output so nothing plays out loud.
func PickDevice(list []Device, want string) (Device, bool) {
	switch strings.ToLower(want) {
	case "padrao", "default":
		return Device{}, false
	case "", "auto":
		for _, d := range list {
			n := strings.ToLower(d.Name)
			if strings.Contains(n, "steam streaming speakers") || strings.Contains(n, "cable input") || strings.Contains(n, "virtual") {
				return d, true
			}
		}
		return Device{}, false
	}
	for _, d := range list {
		if strings.EqualFold(d.Name, want) || d.ID == want {
			return d, true
		}
	}
	return Device{}, false
}

func (s *wasapiSource) Prepare(ctx context.Context) ([]string, []string, string, error) {
	helper, err := HelperPath(s.cfg.DataDir)
	if err != nil {
		return nil, nil, "", err
	}
	s.helper = helper
	out, err := proc.Command(ctx, helper, "--devices").Output()
	if err != nil {
		return nil, nil, "", fmt.Errorf("não consegui listar as saídas de som: %w", err)
	}
	if d, ok := PickDevice(ParseDevices(string(out)), s.cfg.AudioDevice); ok {
		s.cfg.Log("Saída de som do Soloist: %s (o PC fica mudo)", d.Name)
		return []string{"-d", d.ID}, nil, "", nil
	}
	note := "Nenhuma saída de som virtual encontrada: o som também vai sair nas caixas do PC. " +
		"Para o PC ficar mudo, instale o VB-Cable (grátis) e abra o Playline de novo."
	if strings.EqualFold(s.cfg.AudioDevice, "padrao") {
		note = ""
	}
	return nil, nil, note, nil
}

func (s *wasapiSource) Capture(ctx context.Context, pid int, push func([]byte)) error {
	if s.helper == "" {
		return errors.New("captura não preparada")
	}
	cmd := proc.Command(ctx, s.helper, strconv.Itoa(pid))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	perr := pump(stdout, push)
	werr := cmd.Wait()
	if ctx.Err() != nil {
		return nil
	}
	if werr != nil {
		return fmt.Errorf("captura: %v %s", werr, strings.TrimSpace(stderr.String()))
	}
	return perr
}

func (s *wasapiSource) Cleanup() {}

// CheckAudio reports the capture helper and which output the Soloist will use.
func CheckAudio(ctx context.Context, cfg SourceConfig) (string, error) {
	helper, err := HelperPath(cfg.DataDir)
	if err != nil {
		return "", err
	}
	out, err := proc.Command(ctx, helper, "--devices").Output()
	if err != nil {
		return "", fmt.Errorf("o capturador de som não abriu: %w", err)
	}
	if d, ok := PickDevice(ParseDevices(string(out)), cfg.AudioDevice); ok {
		return "o Soloist toca em \"" + d.Name + "\" (o PC fica mudo)", nil
	}
	return "", errors.New("sem saída de som virtual: o som também sai nas caixas do PC (instale o VB-Cable para o PC ficar mudo)")
}
