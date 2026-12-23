package fetch

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func serve(t *testing.T, body []byte) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(body) }))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestDownloadChecksHash(t *testing.T) {
	body := []byte("hello soloist")
	sum := sha256.Sum256(body)
	url := serve(t, body)
	dst := filepath.Join(t.TempDir(), "a", "file.bin")
	if err := Download(context.Background(), url, dst, hex.EncodeToString(sum[:]), nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dst); !bytes.Equal(got, body) {
		t.Fatal("content differs")
	}
	bad := filepath.Join(t.TempDir(), "bad.bin")
	err := Download(context.Background(), url, bad, strings.Repeat("0", 64), nil)
	if err == nil || !strings.Contains(err.Error(), "não confere") {
		t.Fatalf("wrong hash accepted: %v", err)
	}
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatal("file with wrong hash was kept")
	}
}

func TestExtractZipAndTarGzAndFind(t *testing.T) {
	dir := t.TempDir()
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	w, _ := zw.Create("soloist_release/soloist.exe")
	w.Write([]byte("exe"))
	zw.Close()
	zp := filepath.Join(dir, "s.zip")
	os.WriteFile(zp, zb.Bytes(), 0o644)
	if err := Extract(zp, filepath.Join(dir, "z")); err != nil {
		t.Fatal(err)
	}
	if p, err := FindFile(filepath.Join(dir, "z"), "soloist.exe", "soloist"); err != nil || filepath.Base(p) != "soloist.exe" {
		t.Fatalf("find: %v %v", p, err)
	}

	var tb bytes.Buffer
	gz := gzip.NewWriter(&tb)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "soloist/bin/soloist", Mode: 0o755, Size: 3, Typeflag: tar.TypeReg})
	tw.Write([]byte("elf"))
	tw.Close()
	gz.Close()
	tp := filepath.Join(dir, "s.tar.gz")
	os.WriteFile(tp, tb.Bytes(), 0o644)
	if err := Extract(tp, filepath.Join(dir, "t")); err != nil {
		t.Fatal(err)
	}
	if _, err := FindFile(filepath.Join(dir, "t"), "soloist"); err != nil {
		t.Fatal(err)
	}
}

func TestZipSlipIsRefused(t *testing.T) {
	dir := t.TempDir()
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	w, _ := zw.Create("../../evil.txt")
	w.Write([]byte("x"))
	zw.Close()
	zp := filepath.Join(dir, "evil.zip")
	os.WriteFile(zp, zb.Bytes(), 0o644)
	if err := Extract(zp, filepath.Join(dir, "out")); err == nil {
		t.Fatal("zip slip accepted")
	}
}
