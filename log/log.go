package log

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// New constructs a configured *slog.Logger and returns an optional io.Closer
// for any opened log files. Additional slog.Handlers (e.g. an observability sink)
// are fanned out using Go 1.26's slog.NewMultiHandler.
func New(cfg Config, extra ...slog.Handler) (*slog.Logger, io.Closer, error) {
	handlerOpts := &slog.HandlerOptions{
		Level:     ParseLevel(cfg.Level),
		AddSource: cfg.AddSource,
	}

	var (
		primary slog.Handler
		closer  io.Closer
	)

	switch strings.ToLower(strings.TrimSpace(cfg.Channel)) {
	case "json":
		primary = slog.NewJSONHandler(os.Stderr, handlerOpts)
	case "file", "single":
		f, err := openLogFile(cfg.Path)
		if err != nil {
			return nil, nil, err
		}
		closer = f
		primary = slog.NewJSONHandler(f, handlerOpts)
	case "daily":
		dw, err := NewDailyWriter(cfg.Path)
		if err != nil {
			return nil, nil, err
		}
		closer = dw
		primary = slog.NewJSONHandler(dw, handlerOpts)
	case "stack":
		dw, err := NewDailyWriter(cfg.Path)
		if err != nil {
			return nil, nil, err
		}
		closer = dw
		primary = slog.NewMultiHandler(
			slog.NewTextHandler(os.Stderr, handlerOpts),
			slog.NewJSONHandler(dw, handlerOpts),
		)
	default: // "text"
		primary = slog.NewTextHandler(os.Stderr, handlerOpts)
	}

	if len(extra) > 0 {
		all := make([]slog.Handler, 0, 1+len(extra))
		all = append(all, primary)
		for _, h := range extra {
			if h != nil {
				all = append(all, h)
			}
		}
		primary = slog.NewMultiHandler(all...)
	}

	return slog.New(primary), closer, nil
}

func openLogFile(path string) (*os.File, error) {
	if path == "" {
		path = "storage/logs/rapide.log"
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
}
