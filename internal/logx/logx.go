// Package logx writes Playline's log to the window and to playline-data/logs/playline.log.
package logx

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const maxSize = 5 << 20 // rotate at 5 MB, keeping one old file

// Logger is safe for concurrent use.
type Logger struct {
	mu   sync.Mutex
	out  io.Writer
	file *os.File
	path string
	size int64
}

// New logs to out and, when dir is not empty, to dir/playline.log.
func New(out io.Writer, dir string) *Logger {
	l := &Logger{out: out}
	if dir != "" {
		os.MkdirAll(dir, 0o755)
		l.path = filepath.Join(dir, "playline.log")
		l.open()
	}
	return l
}

func (l *Logger) open() {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	st, _ := f.Stat()
	l.file, l.size = f, st.Size()
}

// Printf writes one timestamped line.
func (l *Logger) Printf(format string, args ...any) {
	line := time.Now().Format("15:04:05") + "  " + fmt.Sprintf(format, args...) + "\n"
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.out != nil {
		io.WriteString(l.out, line)
	}
	if l.file == nil {
		return
	}
	if l.size+int64(len(line)) > maxSize {
		l.file.Close()
		os.Rename(l.path, l.path+".1")
		l.open()
		if l.file == nil {
			return
		}
	}
	n, _ := io.WriteString(l.file, time.Now().Format("2006-01-02 ")+line)
	l.size += int64(n)
}

// Raw writes text as is (banners), to the window only.
func (l *Logger) Raw(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.out != nil {
		io.WriteString(l.out, s)
	}
}

// Close closes the file.
func (l *Logger) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		l.file.Close()
		l.file = nil
	}
}
