//go:build linux

package proc

import (
	"os/exec"
	"syscall"
)

// On Linux the kernel sends SIGKILL to the child when its parent thread dies.
func configure(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL, Setpgid: true}
}

func tie() error { return nil }
