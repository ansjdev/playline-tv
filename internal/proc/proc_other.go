//go:build !linux && !windows

package proc

import "os/exec"

func configure(cmd *exec.Cmd) {}

func tie() error { return nil }
