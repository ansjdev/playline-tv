package fetch

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// The Windows ffmpeg is a fixed release from the official build linked by ffmpeg.org (gyan.dev,
// mirrored on GitHub), checked against its SHA-256 before use.
const (
	FFmpegVersion = "9.0.2"
	ffmpegURL     = "https://github.com/GyanD/codexffmpeg/releases/download/9.0.2/ffmpeg-9.0.2-essentials_build.zip"
	ffmpegSHA256  = "60f467265b1e312373dbcd92200c2618a74850f98d3d078e94296bb3fa2047ba"
)

// FFmpeg returns the ffmpeg to use: explicit path, then playline-data/bin, then the system's.
// On Windows it is downloaded into playline-data/bin when missing. On Linux it comes from the
// package manager (apt install ffmpeg), like the audio tools.
func FFmpeg(ctx context.Context, explicit, dataDir string, offline bool, log func(string, ...any)) (string, error) {
	if explicit != "" {
		if _, err := os.Stat(explicit); err != nil {
			return "", fmt.Errorf("FFMPEG=%s não existe", explicit)
		}
		return explicit, nil
	}
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name = "ffmpeg.exe"
	}
	local := filepath.Join(dataDir, "bin", name)
	if _, err := os.Stat(local); err == nil {
		return local, nil
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p, nil
	}
	if runtime.GOOS != "windows" {
		return "", errors.New("ffmpeg não encontrado: instale com o gerenciador de pacotes (ex.: sudo apt install ffmpeg)")
	}
	if offline {
		return "", errors.New("ffmpeg não encontrado e o modo offline não deixa baixar")
	}
	log("Baixando o ffmpeg %s (uma vez só, ~110 MB)…", FFmpegVersion)
	archive := filepath.Join(dataDir, "ffmpeg-download.zip")
	if err := Download(ctx, ffmpegURL, archive, ffmpegSHA256, log); err != nil {
		return "", err
	}
	defer os.Remove(archive)
	if err := ExtractOne(archive, name, local); err != nil {
		return "", err
	}
	log("ffmpeg pronto.")
	return local, nil
}

// ExtractOne copies the first file called name (in any folder) out of a zip archive to dst.
func ExtractOne(archive, name, dst string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !strings.EqualFold(path.Base(f.Name), name) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		tmp := dst + ".part"
		if err := writeFile(tmp, rc, 0o755); err != nil {
			return err
		}
		return os.Rename(tmp, dst)
	}
	return fmt.Errorf("%s não está no arquivo baixado", name)
}
