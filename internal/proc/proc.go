// Package proc starts child processes that never outlive Playline: closing the window (or the
// process dying abruptly) ends Soloist, ffmpeg and the capture too.
package proc

import (
	"context"
	"os/exec"
)

// Command is exec.CommandContext with the platform's "die with the parent" settings applied.
func Command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	configure(cmd)
	return cmd
}

// TieChildrenToThisProcess makes every child started from now on end when this process ends,
// even on a crash. Call once at startup. Errors are not fatal: children are still stopped on a
// normal exit.
func TieChildrenToThisProcess() error { return tie() }
