// Package logging configures the service's JSON event stream.
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

const maxBytes = 16 << 20

var credentials = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\s@]+@`)

func logger(service string, out io.Writer) *slog.Logger {
	opts := &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		switch a.Key {
		case slog.TimeKey:
			a.Key = "@timestamp"
			a.Value = slog.TimeValue(a.Value.Time().UTC())
		case slog.MessageKey:
			a.Key = "message"
		case "error":
			a.Value = slog.StringValue(credentials.ReplaceAllString(a.Value.String(), "${1}[redacted]@"))
		}
		return a
	}}
	return slog.New(slog.NewJSONHandler(out, opts)).With("service", service)
}

// Configure keeps stderr usable even when the optional file cannot be opened.
// Each process owns one file. Local runs default to stderr only.
func Configure(service string) func() {
	dir := os.Getenv("MOPS_LOG_DIR")
	if dir == "" {
		slog.SetDefault(logger(service, os.Stderr))
		return func() {}
	}
	file := &rollingFile{path: filepath.Join(dir, service+".json"), limit: maxBytes}
	slog.SetDefault(logger(service, io.MultiWriter(os.Stderr, file)))
	return file.close
}

type rollingFile struct {
	mu          sync.Mutex
	path        string
	limit, size int64
	file        *os.File
	failed      bool
}

func (w *rollingFile) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}
}

func (w *rollingFile) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	stat, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	w.file = f
	w.size = stat.Size()
	return nil
}

// Rename instead of truncating so Logstash can finish reading the old inode.
func (w *rollingFile) Write(b []byte) (n int, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	defer func() {
		if err != nil && !w.failed {
			// Do not call the default logger recursively.
			logger(strings.TrimSuffix(filepath.Base(w.path), ".json"), os.Stderr).Error("file logging unavailable", "error", err)
		}
		w.failed = err != nil
	}()
	if w.file == nil {
		if err = w.open(); err != nil {
			return 0, err
		}
	}
	if w.size > 0 && w.size+int64(len(b)) > w.limit {
		if err = w.file.Close(); err != nil {
			w.file = nil
			return 0, err
		}
		w.file = nil
		if err = os.Rename(w.path, w.path+".1"); err != nil {
			return 0, fmt.Errorf("rotate: %w", err)
		}
		if err = w.open(); err != nil {
			return 0, err
		}
	}
	n, err = w.file.Write(b)
	w.size += int64(n)
	return n, err
}
