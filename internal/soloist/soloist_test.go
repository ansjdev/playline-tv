package soloist

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/ansjdev/playline-tv/internal/state"
)

// The test binary doubles as a fake Soloist: with PLAYLINE_FAKE_SOLOIST=1 it prints a version.
func TestMain(m *testing.M) {
	if os.Getenv("PLAYLINE_FAKE_SOLOIST") == "1" {
		fmt.Println("soloist 9.9.9 (fake)")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func msg(t *testing.T, s string) Message {
	var m Message
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

const item = `{"uri":"spotify:track:1","decorations":{"identity":{"name":"Song"},
 "visual_identity":{"cover":[{"size":"large","url":"L"},{"size":"default","url":"D"}]},
 "creators":[{"entity":{"decorations":{"identity":{"name":"A"}}}},{"name":"B"}],
 "parent":{"entity":{"decorations":{"identity":{"name":"Album"}}}},
 "playback":{"duration_ms":180000}}}`

func TestApplyPlaybackFlow(t *testing.T) {
	p := state.Empty()
	Apply(&p, msg(t, `{"type":"auth_state","logged_in":true,"is_active":true}`), 1)
	if !p.Connected || !p.Active {
		t.Fatalf("auth: %+v", p)
	}
	Apply(&p, msg(t, `{"type":"playback_state","status":"playing","is_active":true,"volume":55,
	  "position":{"position_ms":1000,"timestamp_ms":5000,"speed":1},"item":`+item+`}`), 1)
	if !p.Playing || p.Volume != 55 || p.PositionMs != 1000 || p.PositionAt != 5000 || p.Track == nil {
		t.Fatalf("playback_state: %+v", p)
	}
	tr := p.Track
	if tr.Name != "Song" || tr.Artists != "A, B" || tr.Album != "Album" || tr.Cover != "D" || tr.DurationMs != 180000 {
		t.Fatalf("track: %+v", tr)
	}
	Apply(&p, msg(t, `{"type":"playback_changed","status":"paused"}`), 1)
	if p.Playing || !p.Paused() {
		t.Fatalf("pause: %+v", p)
	}
	Apply(&p, msg(t, `{"type":"position_sync","position":{"position_ms":2000}}`), 9)
	if p.PositionMs != 2000 || p.PositionAt != 9 {
		t.Fatalf("sync: %+v", p)
	}
	Apply(&p, msg(t, `{"type":"auth_state","logged_in":false}`), 1)
	if p.Connected || p.Track != nil || p.Volume != 55 {
		t.Fatalf("logout should reset but keep volume: %+v", p)
	}
}

func TestApplyDetectsJam(t *testing.T) {
	p := state.Empty()
	jam := Apply(&p, msg(t, `{"type":"context_changed","context":{"uri":"spotify:social-session:AbC123"}}`), 1)
	if jam != "https://open.spotify.com/socialsession/AbC123" {
		t.Fatalf("jam = %q", jam)
	}
}

func TestParseDaysLeft(t *testing.T) {
	if n, ok := ParseDaysLeft("[info] client expires in 89 days"); !ok || n != 89 {
		t.Fatalf("got %d %v", n, ok)
	}
	if n, ok := ParseDaysLeft("client expires in 1 day"); !ok || n != 1 {
		t.Fatalf("got %d %v", n, ok)
	}
	if _, ok := ParseDaysLeft("playing"); ok {
		t.Fatal("false positive")
	}
}

func TestWipeSessionKeepsKeyAndDeviceID(t *testing.T) {
	dir := t.TempDir()
	write := func(p string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		os.WriteFile(filepath.Join(dir, p), []byte("x"), 0o600)
	}
	write("credentials/api_key")
	write("credentials/session")
	write(".device_id")
	write("db/cache.sqlite")
	if err := WipeSession(dir); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{"credentials/api_key": true, ".device_id": true, "credentials/session": false, "db": false} {
		_, err := os.Stat(filepath.Join(dir, p))
		if (err == nil) != want {
			t.Errorf("%s exists=%v want %v", p, err == nil, want)
		}
	}
}

func TestBuildURL(t *testing.T) {
	for _, c := range [][2]string{{"linux", "amd64"}, {"linux", "arm64"}, {"linux", "arm"}, {"windows", "amd64"}} {
		if u, err := BuildURL(c[0], c[1]); err != nil || u == "" {
			t.Errorf("%v: %v", c, err)
		}
	}
	if _, err := BuildURL("plan9", "386"); err == nil {
		t.Fatal("plan9 accepted")
	}
}

func archiveWith(t *testing.T, name string, content []byte) []byte {
	var b bytes.Buffer
	if runtime.GOOS == "windows" {
		zw := zip.NewWriter(&b)
		w, _ := zw.Create("soloist_release/" + name)
		w.Write(content)
		zw.Close()
		return b.Bytes()
	}
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "soloist_release/" + name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg})
	tw.Write(content)
	tw.Close()
	gz.Close()
	return b.Bytes()
}

func TestInstallVerifiesBeforeReplacing(t *testing.T) {
	if _, err := BuildURL(runtime.GOOS, runtime.GOARCH); err != nil {
		t.Skip(err)
	}
	self, _ := os.Executable()
	good, _ := os.ReadFile(self)
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(body) }))
	defer srv.Close()
	old := buildsBase
	buildsBase = srv.URL + "/"
	defer func() { buildsBase = old }()
	t.Setenv("PLAYLINE_FAKE_SOLOIST", "1")
	dir := t.TempDir()
	log := func(string, ...any) {}

	body = archiveWith(t, binName(), good)
	bin, err := Install(context.Background(), dir, log)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(bin) != binName() {
		t.Fatalf("bin = %s", bin)
	}

	body = archiveWith(t, binName(), []byte("not a program"))
	if _, err := Install(context.Background(), dir, log); err == nil {
		t.Fatal("broken build accepted")
	}
	if b, err := FindBinary(dir); err != nil || b != bin {
		t.Fatalf("old build should still be installed: %v %v", b, err)
	}
}

func TestPrepareLeavesTheInstalledBuildAlone(t *testing.T) {
	if _, err := BuildURL(runtime.GOOS, runtime.GOARCH); err != nil {
		t.Skip(err)
	}
	self, _ := os.Executable()
	good, _ := os.ReadFile(self)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(archiveWith(t, binName(), good))
	}))
	defer srv.Close()
	old := buildsBase
	buildsBase = srv.URL + "/"
	defer func() { buildsBase = old }()
	t.Setenv("PLAYLINE_FAKE_SOLOIST", "1")
	dir := t.TempDir()
	log := func(string, ...any) {}

	installed, err := Install(context.Background(), dir, log)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(filepath.Dir(installed), "marker")
	os.WriteFile(marker, []byte("old"), 0o600)

	work, version, err := Prepare(context.Background(), dir, "soloist.renew", log)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("Prepare touched the installed build")
	}
	bin, err := Activate(dir, work, version, log)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(bin), "marker")); err == nil {
		t.Fatal("the new build should be in place")
	}
	if _, err := os.Stat(work); err == nil {
		t.Fatal("the work folder should be gone")
	}
}

func song(uri, name string) string {
	return `{"uri":"` + uri + `","entity_type":"track","decorations":{"identity":{"name":"` + name + `"},` +
		`"creators":[{"name":"Artist"}]}}`
}

func TestApplyQueuePicksTheNextSong(t *testing.T) {
	p := state.Empty()
	Apply(&p, msg(t, `{"type":"auth_state","logged_in":true,"is_active":true}`), 1)
	Apply(&p, msg(t, `{"type":"track_changed","item":`+song("spotify:track:a", "A")+`}`), 1)
	Apply(&p, msg(t, `{"type":"queue_changed","previous":[],"upcoming":[
	  {"uid":"1","source":"queue","item":`+song("spotify:track:b", "B")+`},
	  {"uid":"2","source":"context","item":`+song("spotify:track:c", "C")+`}]}`), 1)
	if p.Next == nil || p.Next.Name != "B" || p.Next.Artists != "Artist" {
		t.Fatalf("next after A: %+v", p.Next)
	}
	// the track changes before the queue does: the next one is the entry after the new song
	Apply(&p, msg(t, `{"type":"track_changed","item":`+song("spotify:track:b", "B")+`}`), 1)
	if p.Next == nil || p.Next.Name != "C" {
		t.Fatalf("next after B (old queue): %+v", p.Next)
	}
	// an entry without metadata leaves the next song unknown instead of skipping it
	Apply(&p, msg(t, `{"type":"queue_changed","upcoming":[{"uid":"3","source":"autoplay","item":{"uri":"spotify:track:d","decorations":{}}}]}`), 1)
	if p.Next != nil {
		t.Fatalf("nameless next shown: %+v", p.Next)
	}
	Apply(&p, msg(t, `{"type":"queue_changed","upcoming":[]}`), 1)
	if p.Next != nil {
		t.Fatalf("empty queue kept a next song: %+v", p.Next)
	}
	Apply(&p, msg(t, `{"type":"queue_changed","upcoming":[{"uid":"4","source":"queue","item":`+song("spotify:track:e", "E")+`}]}`), 1)
	Apply(&p, msg(t, `{"type":"auth_state","logged_in":false}`), 1)
	if p.Next != nil {
		t.Fatalf("logout kept the next song: %+v", p.Next)
	}
}
