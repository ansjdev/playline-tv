//go:build linux

package audio

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/ansjdev/playline-tv/internal/proc"
)

// SinkName is the virtual output the Soloist plays to.
const SinkName = "playline"

type pulseSource struct {
	cfg    SourceConfig
	module string // module id we loaded (empty if the sink already existed)
}

// NewSource returns the PulseAudio/PipeWire capture: a virtual output "playline" (nothing comes
// out of the speakers) whose monitor is recorded with parec.
func NewSource(cfg SourceConfig) Source { return &pulseSource{cfg: cfg} }

func (p *pulseSource) Prepare(ctx context.Context) ([]string, []string, string, error) {
	if _, err := exec.LookPath("pactl"); err != nil {
		return nil, nil, "", errors.New("pactl não encontrado: instale pulseaudio-utils (ou pipewire-pulse)")
	}
	if _, err := exec.LookPath("parec"); err != nil {
		return nil, nil, "", errors.New("parec não encontrado: instale pulseaudio-utils")
	}
	out, err := proc.Command(ctx, "pactl", "list", "short", "sinks").Output()
	if err != nil {
		return nil, nil, "", fmt.Errorf("PulseAudio/PipeWire não respondeu (pactl): %w", err)
	}
	if !HasSink(string(out), SinkName) {
		id, err := proc.Command(ctx, "pactl", "load-module", "module-null-sink",
			"sink_name="+SinkName, "sink_properties=device.description=Playline",
			"rate=44100", "channels=2").Output()
		if err != nil {
			return nil, nil, "", fmt.Errorf("não consegui criar a saída virtual %q: %w", SinkName, err)
		}
		p.module = strings.TrimSpace(string(id))
		p.cfg.Log("Saída de som virtual %q criada (o som não sai nas caixas)", SinkName)
	}
	// PULSE_SINK for PulseAudio; -d selects the PipeWire node of the same name.
	return []string{"-d", SinkName}, []string{"PULSE_SINK=" + SinkName}, "", nil
}

func (p *pulseSource) Capture(ctx context.Context, _ int, push func([]byte)) error {
	cmd := proc.Command(ctx, "parec", "-d", SinkName+".monitor", "--raw",
		"--format=s16le", "--rate=44100", "--channels=2", "--latency-msec=20")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	perr := pump(stdout, push)
	werr := cmd.Wait()
	if ctx.Err() != nil {
		return nil
	}
	if werr != nil {
		return fmt.Errorf("parec: %w", werr)
	}
	return perr
}

func (p *pulseSource) Cleanup() {
	if p.module != "" {
		exec.Command("pactl", "unload-module", p.module).Run()
		p.module = ""
	}
}

// HasSink reports whether `pactl list short sinks` output lists name.
func HasSink(list, name string) bool {
	for _, line := range strings.Split(list, "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[1] == name {
			return true
		}
	}
	return false
}

// CheckAudio reports whether the sound tools work, without changing anything.
func CheckAudio(ctx context.Context, _ SourceConfig) (string, error) {
	for _, tool := range []string{"pactl", "parec"} {
		if _, err := exec.LookPath(tool); err != nil {
			return "", fmt.Errorf("%s não encontrado: sudo apt install pulseaudio-utils (ou pipewire-pulse)", tool)
		}
	}
	out, err := proc.Command(ctx, "pactl", "info").Output()
	if err != nil {
		return "", errors.New("PulseAudio/PipeWire não respondeu: o Playline precisa de uma sessão de som (no Docker, a imagem já traz)")
	}
	server := "PulseAudio"
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "Server Name:") {
			server = strings.TrimSpace(strings.TrimPrefix(line, "Server Name:"))
		}
	}
	return server + ", saída virtual \"" + SinkName + "\" criada ao iniciar", nil
}
