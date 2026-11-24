// Package logging configures Starfolio's single application logger.
//
// Every line is written to stdout AND to a file under a day-partitioned
// directory, so `docker compose logs` keeps working while a durable, browsable
// history also exists on disk:
//
//	logs/2026-11-23/21.log     LOG_ROTATE=hour (default)
//	logs/2026-11-23/app.log    LOG_ROTATE=day
//
// A new hour/day lazily creates a new directory and file on the next write;
// no external logrotate or cron job is required. Old files are left intact for
// you to archive or prune.
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Options are the log-related settings from config.Config.
type Options struct {
	Dir    string // root log directory, e.g. "logs"
	Rotate string // "hour" or "day"
	Level  string // debug / info / warn / error
}

// New builds the logger and returns a close function for graceful shutdown.
// It fails fast when the log directory cannot be created, so a broken setup
// never silently degrades to stdout-only logging.
func New(opts Options) (*slog.Logger, func(), error) {
	rotate := opts.Rotate
	if rotate == "" {
		rotate = "hour"
	}
	if rotate != "hour" && rotate != "day" {
		return nil, nil, fmt.Errorf("LOG_ROTATE must be hour or day, got %q", rotate)
	}
	if opts.Dir == "" {
		return nil, nil, fmt.Errorf("LOG_DIR must not be empty")
	}
	w, err := newRotatingWriter(opts.Dir, rotate)
	if err != nil {
		return nil, nil, err
	}
	log := slog.New(slog.NewTextHandler(io.MultiWriter(os.Stdout, w), &slog.HandlerOptions{
		Level: parseLevel(opts.Level),
	}))
	return log, func() { _ = w.Close() }, nil
}

func parseLevel(s string) slog.Level {
	switch s {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// rotatingWriter appends to the file for the current period, switching files
// lazily on the first write after a rollover. Safe for concurrent use.
type rotatingWriter struct {
	mu     sync.Mutex
	dir    string
	rotate string
	period string
	file   *os.File
}

func newRotatingWriter(dir, rotate string) (*rotatingWriter, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create log dir %q: %w", dir, err)
	}
	return &rotatingWriter{dir: dir, rotate: rotate}, nil
}

func (w *rotatingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	period, path := w.pathFor(time.Now())
	if period != w.period {
		if err := w.open(period, path); err != nil {
			return 0, err
		}
	}
	return w.file.Write(p)
}

// pathFor returns a period key and the file path for an instant. The day is
// always a directory; the hour is a file inside it.
func (w *rotatingWriter) pathFor(t time.Time) (string, string) {
	day := t.Format("2006-01-02")
	if w.rotate == "day" {
		return day, filepath.Join(w.dir, day, "app.log")
	}
	hour := t.Format("15")
	return day + "-" + hour, filepath.Join(w.dir, day, hour+".log")
}

func (w *rotatingWriter) open(period, path string) error {
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create log period dir: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open log file %q: %w", path, err)
	}
	w.period, w.file = period, f
	return nil
}

func (w *rotatingWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file != nil {
		return w.file.Close()
	}
	return nil
}
