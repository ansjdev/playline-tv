package doctor

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ansjdev/playline-tv/internal/config"
	"github.com/ansjdev/playline-tv/internal/platform"
)

func TestNeverPrintsSecrets(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{DataDir: dir, SoloistKey: "sk-very-secret-key", AdminPassword: "918273", Port: 18890, DeviceName: "x"}
	checks := Run(context.Background(), cfg, nil, Options{Offline: true})
	var b bytes.Buffer
	Print(&b, checks)
	for _, n := range Notes(checks) {
		b.WriteString(n)
	}
	if strings.Contains(b.String(), "sk-very-secret-key") || strings.Contains(b.String(), "918273") {
		t.Fatalf("secret printed:\n%s", b.String())
	}
	if !strings.Contains(b.String(), "6 dígitos") {
		t.Fatalf("password length not reported:\n%s", b.String())
	}
}

func TestMissingKeyFails(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir(), Port: 18891}
	checks := Run(context.Background(), cfg, nil, Options{Offline: true})
	if checks[0].Level != Fail || !strings.Contains(checks[0].Fix, "developer.spotify.com") {
		t.Fatalf("%+v", checks[0])
	}
}

func TestConfigErrorStopsEarly(t *testing.T) {
	err := &config.Error{Problems: []string{"PORT inválida", "ADMIN_PASSWORD só números"}}
	checks := Run(context.Background(), &config.Config{EnvPath: "x.env"}, err, Options{})
	if len(checks) != 1 || checks[0].Level != Fail || !strings.Contains(checks[0].Detail, "PORT inválida; ADMIN_PASSWORD") {
		t.Fatalf("%+v", checks)
	}
}

func TestDaysLeftFromLog(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "soloist.log"), []byte("a\nclient expires in 80 days\nb\nclient expires in 79 days\n"), 0o644)
	if d := daysLeft(dir); d != 79 {
		t.Fatalf("got %d", d)
	}
	if d := daysLeft(t.TempDir()); d != -1 {
		t.Fatalf("got %d", d)
	}
}

func TestWindowsFirewallCountsRulesFromThePrompt(t *testing.T) {
	progs := map[string]string{"o Playline": `C:\P\playline.exe`, "o Soloist": `C:\P\playline-data\soloist\soloist.exe`}
	prompt := []platform.ProgramRule{ // what the Windows "allow access" prompt creates, any case
		{Program: `c:\p\playline.exe`, Allow: true, Profile: "Public"},
		{Program: `c:\p\playline-data\soloist\soloist.exe`, Allow: true, Profile: "Public"},
	}
	if c := windowsFirewall(prompt, progs, "Wi-Fi", "Public"); len(c) != 1 || c[0].Level != OK {
		t.Fatalf("allowed on Public by the prompt: %+v", c)
	}
	if c := windowsFirewall(nil, progs, "Wi-Fi", "Public"); c[0].Level != Warn || !strings.Contains(c[0].Detail, "Pública") {
		t.Fatalf("nothing allowed on a Public network: %+v", c)
	}
	ours := []platform.ProgramRule{ // playline firewall add: Private only
		{Program: progs["o Playline"], Allow: true, Profile: "Private"},
		{Program: progs["o Soloist"], Allow: true, Profile: "Private"},
	}
	if c := windowsFirewall(ours, progs, "Wi-Fi", "Private"); c[0].Level != OK {
		t.Fatalf("our rules on Private: %+v", c)
	}
	if c := windowsFirewall(ours, progs, "Wi-Fi", "Public"); c[0].Level != Warn {
		t.Fatalf("our Private rules do not help on Public: %+v", c)
	}
	blocked := append(prompt, platform.ProgramRule{Program: progs["o Soloist"], Allow: false, Profile: "Any"})
	if c := windowsFirewall(blocked, progs, "Wi-Fi", "Public"); c[0].Level != Warn || !strings.Contains(c[0].Detail, "bloqueia o Soloist") {
		t.Fatalf("a block rule wins: %+v", c)
	}
}
