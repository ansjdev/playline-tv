package supervisor

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// The test binary doubles as the supervised server: it counts its runs in a file and exits with
// the code given for that run.
func TestMain(m *testing.M) {
	if f := os.Getenv("SUPERVISOR_COUNTER"); f != "" {
		b, _ := os.ReadFile(f)
		n, _ := strconv.Atoi(string(b))
		n++
		os.WriteFile(f, []byte(strconv.Itoa(n)), 0o644)
		codes := []int{1, 1, 0}
		if os.Getenv("SUPERVISOR_CONFIG") == "1" {
			codes = []int{ExitConfig}
		}
		os.Exit(codes[min(n-1, len(codes)-1)])
	}
	os.Exit(m.Run())
}

func run(t *testing.T, config bool) (int, int) {
	counter := filepath.Join(t.TempDir(), "n")
	t.Setenv("SUPERVISOR_COUNTER", counter)
	if config {
		t.Setenv("SUPERVISOR_CONFIG", "1")
	}
	exe, _ := os.Executable()
	code := Run(context.Background(), exe, []string{"-test.run=none"}, t.Logf)
	b, _ := os.ReadFile(counter)
	n, _ := strconv.Atoi(string(b))
	return code, n
}

func TestRestartsUntilCleanExit(t *testing.T) {
	if testing.Short() {
		t.Skip("waits 3 s of backoff")
	}
	code, runs := run(t, false)
	if code != 0 || runs != 3 {
		t.Fatalf("code %d after %d runs", code, runs)
	}
}

func TestConfigErrorIsNotRestarted(t *testing.T) {
	code, runs := run(t, true)
	if code != ExitConfig || runs != 1 {
		t.Fatalf("code %d after %d runs", code, runs)
	}
}
