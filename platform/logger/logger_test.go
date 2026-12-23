package logger

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func TestNewJSONFormat(t *testing.T) {
	var buf bytes.Buffer
	log := New(Options{
		Level:  slog.LevelInfo,
		Format: FormatJSON,
		Output: &buf,
	})

	log.Info("server started", "port", 8080)

	var record map[string]any
	if err := json.Unmarshal(buf.Bytes(), &record); err != nil {
		t.Fatalf("expected valid JSON log output, got error: %v (output=%q)", err, buf.String())
	}
	if record["msg"] != "server started" {
		t.Errorf("expected msg 'server started', got %v", record["msg"])
	}
	if record["level"] != "INFO" {
		t.Errorf("expected level INFO, got %v", record["level"])
	}
	if record["port"] != float64(8080) {
		t.Errorf("expected port 8080, got %v", record["port"])
	}
}

func TestNewTextFormatAndLevelFiltering(t *testing.T) {
	var buf bytes.Buffer
	log := New(Options{
		Level:  slog.LevelWarn,
		Format: FormatText,
		Output: &buf,
	})

	log.Info("ignored info")
	log.Warn("important warning", "component", "db")

	out := buf.String()
	if strings.Contains(out, "ignored info") {
		t.Errorf("expected info message to be filtered out, got %q", out)
	}
	if !strings.Contains(out, "important warning") || !strings.Contains(out, "component=db") {
		t.Errorf("expected warn message with attributes, got %q", out)
	}
}

func TestParseLevel(t *testing.T) {
	tests := []struct {
		input string
		want  slog.Level
	}{
		{"debug", slog.LevelDebug},
		{"DEBUG", slog.LevelDebug},
		{" info ", slog.LevelInfo},
		{"warn", slog.LevelWarn},
		{"WARNING", slog.LevelWarn},
		{"error", slog.LevelError},
		{"", slog.LevelInfo},
		{"unknown", slog.LevelInfo},
	}

	for _, tc := range tests {
		if got := ParseLevel(tc.input); got != tc.want {
			t.Errorf("ParseLevel(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}
}

func TestNewFromEnv(t *testing.T) {
	prodLog := NewFromEnv("production", "error")
	if prodLog == nil {
		t.Fatal("expected non-nil logger for production")
	}
	if _, ok := prodLog.Handler().(*slog.JSONHandler); !ok {
		t.Errorf("expected JSONHandler for production, got %T", prodLog.Handler())
	}

	devLog := NewFromEnv("development", "debug")
	if devLog == nil {
		t.Fatal("expected non-nil logger for development")
	}
	if _, ok := devLog.Handler().(*slog.TextHandler); !ok {
		t.Errorf("expected TextHandler for development, got %T", devLog.Handler())
	}
}
