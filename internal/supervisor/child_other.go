//go:build !linux

package supervisor

import "os/exec"

// configureChild: on Windows the parent's job object already ends the server with the window.
func configureChild(*exec.Cmd) {}
