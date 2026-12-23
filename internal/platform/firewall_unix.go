//go:build !windows

package platform

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Firewall returns "ufw" or "firewalld" when one is active, otherwise "".
func Firewall() string {
	if _, err := exec.LookPath("ufw"); err == nil {
		if out, err := exec.Command("ufw", "status").Output(); err == nil && strings.Contains(string(out), "Status: active") {
			return "ufw"
		}
		// ufw status needs root on some systems: check the config file instead
		if b, err := os.ReadFile("/etc/ufw/ufw.conf"); err == nil && strings.Contains(string(b), "ENABLED=yes") {
			return "ufw"
		}
	}
	if _, err := exec.LookPath("firewall-cmd"); err == nil {
		if out, _ := exec.Command("firewall-cmd", "--state").Output(); strings.TrimSpace(string(out)) == "running" {
			return "firewalld"
		}
	}
	return ""
}

// Elevated reports whether this process runs as root.
func Elevated() bool { return os.Geteuid() == 0 }

// ApplyRules runs the commands, through sudo when not root (sudo asks for the password in the
// window).
func ApplyRules(ctx context.Context, rules []Rule, _ []string) error {
	if len(rules) == 0 {
		return errors.New("nenhum firewall ativo")
	}
	for _, r := range rules {
		cmd := r.Command
		if !Elevated() {
			cmd = append([]string{"sudo"}, cmd...)
		}
		c := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
		c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := c.Run(); err != nil {
			return fmt.Errorf("%s: %w", Quote(cmd), err)
		}
	}
	return nil
}

// RemoveRules is manual on Linux: the README lists the commands (ufw delete / firewall-cmd --remove-port).
func RemoveRules(context.Context, []string) error {
	return errors.New("no Linux, remova as regras com os comandos do README (ufw delete … / firewall-cmd --remove-port …)")
}

// RulesPresent is not checked on Linux (needs root).
func RulesPresent(context.Context) map[string]bool { return nil }

// ProgramRules does not exist on Linux (rules are by port there).
func ProgramRules(context.Context, []string) []ProgramRule { return nil }

// NetworkProfiles does not exist on Linux.
func NetworkProfiles(context.Context) map[string]string { return nil }
