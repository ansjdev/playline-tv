package soloist

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"time"

	"github.com/ansjdev/playline-tv/internal/fetch"
)

// Builds are downloaded from Spotify's official CDN, never redistributed.
var buildsBase = "https://soloist-builds.spotifycdn.com/"

// BuildURL returns the official Soloist build for this platform.
func BuildURL(goos, goarch string) (string, error) {
	switch goos + "/" + goarch {
	case "linux/amd64":
		return buildsBase + "soloist_release_x86_64.tar.gz", nil
	case "linux/arm64":
		return buildsBase + "soloist_release_arm64.tar.gz", nil
	case "linux/arm":
		return buildsBase + "soloist_release_arm32.tar.gz", nil
	case "windows/amd64":
		return buildsBase + "soloist_release_windows_x86_64.zip", nil
	case "darwin/arm64":
		return buildsBase + "soloist_release_osx_arm64.tar.gz", nil
	}
	return "", fmt.Errorf("o Spotify não tem Soloist para %s/%s", goos, goarch)
}

func binName() string {
	if runtime.GOOS == "windows" {
		return "soloist.exe"
	}
	return "soloist"
}

// FindBinary returns the installed Soloist in dataDir/soloist, if any.
func FindBinary(dataDir string) (string, error) {
	return fetch.FindFile(filepath.Join(dataDir, "soloist"), binName())
}

// Install downloads the current official build into dataDir/soloist, checks that it runs, and only
// then replaces the old one (kept as soloist.old until the next install).
func Install(ctx context.Context, dataDir string, log func(string, ...any)) (string, error) {
	work, version, err := Prepare(ctx, dataDir, "soloist.new", log)
	if err != nil {
		return "", err
	}
	return Activate(dataDir, work, version, log)
}

// Prepare downloads the current official build into dataDir/<workName> and checks that it runs,
// without touching the installed one (which may keep playing meanwhile). It returns the folder
// and the build's --version line.
func Prepare(ctx context.Context, dataDir, workName string, log func(string, ...any)) (string, string, error) {
	url, err := BuildURL(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", "", err
	}
	ext := ".tar.gz"
	if filepath.Ext(url) == ".zip" {
		ext = ".zip"
	}
	work := filepath.Join(dataDir, workName)
	os.RemoveAll(work)
	archive := filepath.Join(dataDir, workName+"-download"+ext)
	log("Baixando o Spotify Soloist do site oficial do Spotify…")
	if err := fetch.Download(ctx, url, archive, "", log); err != nil {
		return "", "", err
	}
	defer os.Remove(archive)
	fail := func(err error) (string, string, error) {
		os.RemoveAll(work)
		return "", "", err
	}
	if err := fetch.Extract(archive, work); err != nil {
		return fail(err)
	}
	bin, err := fetch.FindFile(work, binName())
	if err != nil {
		return fail(err)
	}
	if err := os.Chmod(bin, 0o755); err != nil {
		return fail(err)
	}
	vctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(vctx, bin, "--version").CombinedOutput()
	if err != nil {
		return fail(fmt.Errorf("o Soloist baixado não abriu (%v): %s", err, out))
	}
	return work, firstLine(out), nil
}

// Activate puts a prepared build in place of dataDir/soloist. The Soloist must be stopped: on
// Windows a folder with a running program inside cannot be renamed.
func Activate(dataDir, work, version string, log func(string, ...any)) (string, error) {
	final := filepath.Join(dataDir, "soloist")
	old := filepath.Join(dataDir, "soloist.old")
	os.RemoveAll(old)
	if _, err := os.Stat(final); err == nil {
		// Windows may hold the folder for a moment after the process ends
		if err := retry(func() error { return os.Rename(final, old) }); err != nil {
			os.RemoveAll(work)
			return "", err
		}
	}
	if err := retry(func() error { return os.Rename(work, final) }); err != nil {
		os.Rename(old, final)
		os.RemoveAll(work)
		return "", err
	}
	log("Soloist pronto: %s", version)
	return FindBinary(dataDir)
}

func retry(fn func() error) error {
	var err error
	for i := 0; i < 20; i++ { // up to ~5 s
		if err = fn(); err == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}

var expiresRe = regexp.MustCompile(`(?i)expires in (\d+) day`)

// ParseDaysLeft reads "client expires in N days" from a Soloist log line.
func ParseDaysLeft(line string) (int, bool) {
	m := expiresRe.FindStringSubmatch(line)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil
}

// ExitExpired is the Soloist exit code for an expired build.
const ExitExpired = 10

// IsExpired reports whether err is the Soloist's "this build expired" exit.
func IsExpired(err error) bool {
	var ee *exec.ExitError
	return errors.As(err, &ee) && ee.ExitCode() == ExitExpired
}

func firstLine(b []byte) string {
	for i, c := range b {
		if c == '\n' || c == '\r' {
			return string(b[:i])
		}
	}
	return string(b)
}
