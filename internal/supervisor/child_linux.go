//go:build linux

package supervisor

import (
	"os/exec"
	"syscall"
)

// configureChild: the server gets SIGTERM if this parent dies, so it can still clean up. It stays
// in our process group, so Ctrl+C reaches it too.
func configureChild(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
}
