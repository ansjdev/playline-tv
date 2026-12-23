// Package supervisor keeps the server process running: the portable executable watches itself
// (a small parent process restarts the server if it crashes). Nothing is installed in the system.
package supervisor

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"time"
)

// ExitConfig is the server's exit code for a configuration error: restarting would not help.
const ExitConfig = 3

// Run starts exe args and restarts it when it fails, with a growing wait (1 s up to 30 s, back to
// 1 s after a minute up). A clean exit (0) or ExitConfig ends supervision. When ctx ends (Ctrl+C,
// window closed) the child gets 5 s to finish on its own (it received the same signal).
func Run(ctx context.Context, exe string, args []string, log func(string, ...any)) int {
	backoff := time.Second
	for {
		cmd := exec.Command(exe, args...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		configureChild(cmd)
		started := time.Now()
		if err := cmd.Start(); err != nil {
			log("Não consegui abrir o servidor: %v", err)
			return 1
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		var err error
		select {
		case err = <-done:
		case <-ctx.Done():
			select {
			case <-done: //nolint:errcheck // stopping: the exit status no longer matters
			case <-time.After(5 * time.Second):
				cmd.Process.Kill()
				<-done //nolint:errcheck // same
			}
			return 0
		}
		code := 0
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else if err != nil {
			code = 1
		}
		if code == 0 || code == ExitConfig || ctx.Err() != nil {
			return code
		}
		if time.Since(started) > time.Minute {
			backoff = time.Second
		}
		log("O servidor parou (código %d). Abrindo de novo em %s…", code, backoff)
		select {
		case <-ctx.Done():
			return 0
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}
