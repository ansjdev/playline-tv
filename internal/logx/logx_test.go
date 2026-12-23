package logx

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoggerWritesBoth(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	l := New(&out, dir)
	l.Printf("hello %d", 7)
	l.Close()
	data, _ := os.ReadFile(filepath.Join(dir, "playline.log"))
	if !strings.Contains(out.String(), "hello 7") || !strings.Contains(string(data), "hello 7") {
		t.Fatalf("out=%q file=%q", out.String(), data)
	}
}

func TestBig(t *testing.T) {
	b := Big("10.0:8")
	lines := strings.Split(strings.TrimRight(b, "\n"), "\n")
	if len(lines) != 5 || !strings.Contains(lines[0], "███") {
		t.Fatalf("%q", b)
	}
}
