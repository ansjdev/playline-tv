package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDefaultsAndGeneratedPassword(t *testing.T) {
	dir := t.TempDir()
	c, err := Load(dir, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != 8080 || c.WSPort != 9123 || c.DeviceName != "Playline" || c.Bitrate != 192 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if !c.PasswordGenerated || len(c.AdminPassword) != 6 || !ValidPassword(c.AdminPassword) {
		t.Fatalf("expected a generated 6-digit password, got %q", c.AdminPassword)
	}
}

func TestFixedPassword(t *testing.T) {
	c, err := Load(t.TempDir(), env(map[string]string{"ADMIN_PASSWORD": "4821"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.PasswordGenerated || c.AdminPassword != "4821" {
		t.Fatalf("got %q generated=%v", c.AdminPassword, c.PasswordGenerated)
	}
}

func TestPasswordWithLettersIsRefused(t *testing.T) {
	for _, p := range []string{"abc123", "123", "123456789", "12 34"} {
		_, err := Load(t.TempDir(), env(map[string]string{"ADMIN_PASSWORD": p}))
		var ce *Error
		if !errors.As(err, &ce) || !strings.Contains(err.Error(), "ADMIN_PASSWORD") {
			t.Fatalf("%q: expected an ADMIN_PASSWORD error, got %v", p, err)
		}
	}
}

func TestEnvFileAndProcessEnvPrecedence(t *testing.T) {
	dir := t.TempDir()
	if err := WriteEnvFile(filepath.Join(dir, EnvFile), map[string]string{
		"SOLOIST_API_KEY": "from-file", "PORT": "8890", "DEVICE_NAME": "Sala",
	}); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir, env(map[string]string{"DEVICE_NAME": "Quarto"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.SoloistKey != "from-file" || c.Port != 8890 || c.DeviceName != "Quarto" {
		t.Fatalf("precedence wrong: %+v", c)
	}
	if st, _ := os.Stat(filepath.Join(dir, EnvFile)); st.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("env file must not be readable by others: %v", st.Mode())
	}
}

func TestBadNumbersAreReportedTogether(t *testing.T) {
	_, err := Load(t.TempDir(), env(map[string]string{"PORT": "x", "BITRATE": "9999", "MDNS_RELAY": "maybe"}))
	var ce *Error
	if !errors.As(err, &ce) || len(ce.Problems) != 3 {
		t.Fatalf("expected 3 problems, got %v", err)
	}
}

func TestReadEnvFileQuotesAndComments(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.env")
	os.WriteFile(p, []byte("# comment\nexport A=\"1 2\"\nB='x'\nC = y \nbroken\n"), 0o600)
	m, err := ReadEnvFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if m["A"] != "1 2" || m["B"] != "x" || m["C"] != "y" || len(m) != 3 {
		t.Fatalf("got %v", m)
	}
}

func TestSetEnvValueKeepsTheRest(t *testing.T) {
	path := filepath.Join(t.TempDir(), EnvFile)
	if err := WriteEnvFile(path, map[string]string{"SOLOIST_API_KEY": "", "PORT": "8890", "DEVICE_NAME": "Playline (teste)"}); err != nil {
		t.Fatal(err)
	}
	if err := SetEnvValue(path, "SOLOIST_API_KEY", "abc123"); err != nil {
		t.Fatal(err)
	}
	got, err := ReadEnvFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got["SOLOIST_API_KEY"] != "abc123" || got["PORT"] != "8890" || got["DEVICE_NAME"] != "Playline (teste)" {
		t.Fatalf("got %v", got)
	}
	if _, err := os.Stat(path + ".tmp"); err == nil {
		t.Fatal("the temporary copy should be gone")
	}
}

func TestAllowedHosts(t *testing.T) {
	env := map[string]string{"SOLOIST_API_KEY": "k", "ALLOWED_HOSTS": " TV.MinhaCasa.com, ,outra.lan "}
	c, err := Load(t.TempDir(), func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if len(c.AllowedHosts) != 2 || c.AllowedHosts[0] != "tv.minhacasa.com" || c.AllowedHosts[1] != "outra.lan" {
		t.Fatalf("got %q", c.AllowedHosts)
	}
}

func TestGeneratedPasswordIsKeptForTheNextStart(t *testing.T) {
	dir := t.TempDir()
	if err := WriteEnvFile(filepath.Join(dir, EnvFile), map[string]string{"ADMIN_PASSWORD": "", "PORT": "8890", "FFMPEG": `C:\ff\ffmpeg.exe`}); err != nil {
		t.Fatal(err)
	}
	first, err := Load(dir, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !first.PasswordGenerated {
		t.Fatal("expected a generated password")
	}
	if err := first.SavePassword(); err != nil {
		t.Fatal(err)
	}
	second, err := Load(dir, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if second.PasswordGenerated || second.AdminPassword != first.AdminPassword || second.PasswordFromEnv {
		t.Fatalf("second start: %q generated=%v fromEnv=%v (first %q)", second.AdminPassword, second.PasswordGenerated, second.PasswordFromEnv, first.AdminPassword)
	}
	// the rest of the file is kept, hand-written keys included
	if second.Port != 8890 || second.FFmpeg != `C:\ff\ffmpeg.exe` {
		t.Fatalf("lost keys: port %d ffmpeg %q", second.Port, second.FFmpeg)
	}
}

func TestPasswordFromEnvironmentWinsAndIsMarked(t *testing.T) {
	dir := t.TempDir()
	if err := WriteEnvFile(filepath.Join(dir, EnvFile), map[string]string{"ADMIN_PASSWORD": "111111"}); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir, env(map[string]string{"ADMIN_PASSWORD": "2468"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.AdminPassword != "2468" || !c.PasswordFromEnv || c.PasswordGenerated {
		t.Fatalf("got %q fromEnv=%v generated=%v", c.AdminPassword, c.PasswordFromEnv, c.PasswordGenerated)
	}
	if err := c.SavePassword(); err != nil { // nothing to save
		t.Fatal(err)
	}
	if got, _ := ReadEnvFile(filepath.Join(dir, EnvFile)); got["ADMIN_PASSWORD"] != "111111" {
		t.Fatalf("the file changed: %v", got)
	}
}

func TestStretchPort(t *testing.T) {
	c, err := Load(t.TempDir(), env(map[string]string{"PORT": "8888"}))
	if err != nil || c.StretchPort != 8889 {
		t.Fatalf("default: %v %d", err, c.StretchPort)
	}
	if c, err := Load(t.TempDir(), env(map[string]string{"STRETCH_PORT": "9000"})); err != nil || c.StretchPort != 9000 {
		t.Fatalf("chosen: %v %+v", err, c)
	}
	for _, v := range []string{"8080", "9123", "abc"} {
		if _, err := Load(t.TempDir(), env(map[string]string{"STRETCH_PORT": v})); err == nil {
			t.Errorf("STRETCH_PORT=%s accepted", v)
		}
	}
}
