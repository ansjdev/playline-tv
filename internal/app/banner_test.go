package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ansjdev/playline-tv/internal/config"
	"github.com/ansjdev/playline-tv/internal/logx"
)

func TestPasswordLines(t *testing.T) {
	big := logx.Big("246813")
	// a path of this system: the banner shows only the folder name and the file
	dir := filepath.Join("x", "playline-data")
	exe := &config.Config{DataDir: dir, EnvPath: filepath.Join(dir, config.EnvFile), AdminPassword: "246813"}
	cases := []struct {
		name      string
		cfg       config.Config
		saved     bool
		want      string
		showsDigs bool
	}{
		{"generated and saved", withPass(*exe, true, false, false), true, "gerada agora, fica guardada em playline-data", true},
		{"generated, not saved", withPass(*exe, true, false, false), false, "vale até fechar", true},
		{"kept from the file", withPass(*exe, false, false, false), false, "pra trocar, mude ADMIN_PASSWORD em playline-data", true},
		{"docker, chosen in compose", withPass(config.Config{DataDir: "/data", EnvPath: "/data/playline.env", AdminPassword: "246813"}, false, true, true), false, "a do ADMIN_PASSWORD no .env do docker compose", false},
		{"docker, kept in the volume", withPass(config.Config{DataDir: "/data", EnvPath: "/data/playline.env", AdminPassword: "246813"}, false, false, true), false, "defina ADMIN_PASSWORD no .env do docker compose", true},
	}
	for _, c := range cases {
		got := passwordLines(&c.cfg, c.saved)
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: %q does not say %q", c.name, got, c.want)
		}
		if strings.Contains(got, big) != c.showsDigs {
			t.Errorf("%s: shows digits = %v, want %v", c.name, !c.showsDigs, c.showsDigs)
		}
	}
}

func withPass(c config.Config, generated, fromEnv, container bool) config.Config {
	c.PasswordGenerated, c.PasswordFromEnv, c.InContainer = generated, fromEnv, container
	return c
}
