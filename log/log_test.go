package log_test

import (
	"bytes"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	applog "github.com/rapide-go/rapide/log"
)

func TestNewFileAndExtraMultiHandler(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	extra := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})
	logPath := filepath.Join(t.TempDir(), "app.log")

	logger, closer, err := applog.New(applog.Config{
		Channel: "file",
		Level:   "info",
		Path:    logPath,
	}, extra)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer closer.Close()

	logger.Info("hello", "user_id", 42)
	if !strings.Contains(buf.String(), `"msg":"hello"`) || !strings.Contains(buf.String(), `"user_id":42`) {
		t.Fatalf("expected extra handler to receive log record, got %s", buf.String())
	}
}
