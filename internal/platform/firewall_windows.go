//go:build windows

package platform

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// Firewall reports which firewall this system uses.
func Firewall() string { return "windows" }

// Elevated reports whether this process runs as administrator.
func Elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

// ApplyRules creates the rules. Without administrator rights it runs itself elevated once (one UAC
// prompt) with the same arguments plus --elevated, and waits.
func ApplyRules(ctx context.Context, rules []Rule, selfArgs []string) error {
	if !Elevated() {
		return runSelfElevated(ctx, selfArgs)
	}
	for _, c := range WindowsRemove() { // replace, never duplicate
		netsh(ctx, c).Run()
	}
	for _, r := range rules {
		if out, err := netsh(ctx, r.Command).CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %v %s", r.Name, err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// RemoveRules deletes every Playline rule.
func RemoveRules(ctx context.Context, selfArgs []string) error {
	if !Elevated() {
		return runSelfElevated(ctx, selfArgs)
	}
	for _, c := range WindowsRemove() {
		netsh(ctx, c).Run()
	}
	return nil
}

// netsh runs a command with the exact command line netsh expects (name="a b", program="C:\x y\z.exe").
func netsh(ctx context.Context, cmd []string) *exec.Cmd {
	c := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: Quote(cmd)}
	return c
}

func runSelfElevated(ctx context.Context, args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	quoted := make([]string, 0, len(args)+1)
	for _, a := range append(args, "--elevated") {
		quoted = append(quoted, "'"+strings.ReplaceAll(a, "'", "''")+"'")
	}
	ps := fmt.Sprintf("$p = Start-Process -FilePath '%s' -ArgumentList %s -Verb RunAs -Wait -PassThru -WindowStyle Hidden; exit $p.ExitCode",
		strings.ReplaceAll(exe, "'", "''"), strings.Join(quoted, ","))
	cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(cctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", ps).CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "canceled by the user") || strings.Contains(string(out), "cancelada pelo usuário") {
			return errors.New("a permissão de administrador foi negada")
		}
		return fmt.Errorf("não consegui pedir permissão de administrador: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// RulesPresent reports which Playline rules exist.
func RulesPresent(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	for _, n := range []string{"(página)", "(descoberta)", "(Spotify Connect)"} {
		name := RulePrefix + " " + n
		err := netsh(ctx, []string{"netsh", "advfirewall", "firewall", "show", "rule", "name=" + name}).Run()
		out[name] = err == nil
	}
	return out
}

// ProgramRules lists the enabled inbound rules tied to programs (any name: ours or the ones the
// Windows prompt created when the program first listened).
func ProgramRules(ctx context.Context, programs []string) []ProgramRule {
	if len(programs) == 0 {
		return nil
	}
	list := make([]string, len(programs))
	for i, p := range programs {
		list[i] = "'" + strings.ReplaceAll(p, "'", "''") + "'"
	}
	ps := "$p=@(" + strings.Join(list, ",") + "); " +
		"Get-NetFirewallApplicationFilter -PolicyStore ActiveStore | " +
		"Where-Object { $p -contains [Environment]::ExpandEnvironmentVariables($_.Program) } | ForEach-Object { " +
		"$prog=[Environment]::ExpandEnvironmentVariables($_.Program); " +
		"$_ | Get-NetFirewallRule | Where-Object { $_.Enabled -eq 'True' -and $_.Direction -eq 'Inbound' } | " +
		"ForEach-Object { $prog + '|' + $_.Action + '|' + $_.Profile } }"
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	b, err := exec.CommandContext(cctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", ps).Output()
	if err != nil {
		return nil
	}
	var out []ProgramRule
	for _, line := range strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n") {
		f := strings.Split(strings.TrimSpace(line), "|")
		if len(f) != 3 {
			continue
		}
		out = append(out, ProgramRule{Program: f[0], Allow: strings.EqualFold(f[1], "Allow"), Profile: f[2]})
	}
	return out
}

// NetworkProfiles maps interface alias -> Public/Private/DomainAuthenticated.
func NetworkProfiles(ctx context.Context) map[string]string {
	out := map[string]string{}
	b, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command",
		"Get-NetConnectionProfile | ForEach-Object { $_.InterfaceAlias + '|' + $_.NetworkCategory }").Output()
	if err != nil {
		return out
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n") {
		if alias, cat, ok := strings.Cut(strings.TrimSpace(line), "|"); ok {
			out[alias] = cat
		}
	}
	return out
}
