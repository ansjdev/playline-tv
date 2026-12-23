package audio

import (
	"context"
	"io"
)

// SourceConfig configures the platform capture.
type SourceConfig struct {
	DataDir     string
	AudioDevice string // Windows only: auto, padrao or an output name
	Log         func(format string, args ...any)
}

// Source captures only the Soloist's sound, as PCM.
type Source interface {
	// Prepare sets up the output the Soloist plays to and returns the extra Soloist arguments and
	// environment, plus a human note (e.g. "the PC speakers will also play").
	Prepare(ctx context.Context) (args, env []string, note string, err error)
	// Capture blocks, delivering PCM to push until ctx ends or the capture fails.
	Capture(ctx context.Context, soloistPID int, push func([]byte)) error
	// Cleanup undoes Prepare.
	Cleanup()
}

// pump copies r to push in small blocks.
func pump(r io.Reader, push func([]byte)) error {
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			push(buf[:n])
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}
