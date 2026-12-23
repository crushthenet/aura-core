// Package logger provides structured logging built on the Go standard library's log/slog.
package logger

import (
	"io"
	"log/slog"
	"os"
	"strings"
)

// Format controls how log records are serialized.
type Format string

const (
	// FormatText outputs human-readable key=value log lines (recommended for local development).
	FormatText Format = "text"
	// FormatJSON outputs JSON-encoded log lines (recommended for production / Dokku).
	FormatJSON Format = "json"
)

// Options configures a new slog.Logger.
type Options struct {
	// Level sets the minimum enabled log level. Defaults to slog.LevelInfo if nil.
	Level slog.Leveler
	// Format selects text or JSON output. Defaults to FormatText.
	Format Format
	// Output sets the destination writer. Defaults to os.Stdout if nil.
	Output io.Writer
	// AddSource includes source file and line number in log records when true.
	AddSource bool
}

// New creates a configured *slog.Logger using the provided options.
func New(opts Options) *slog.Logger {
	out := opts.Output
	if out == nil {
		out = os.Stdout
	}

	level := opts.Level
	if level == nil {
		level = slog.LevelInfo
	}

	handlerOpts := &slog.HandlerOptions{
		Level:     level,
		AddSource: opts.AddSource,
	}

	var handler slog.Handler
	if opts.Format == FormatJSON {
		handler = slog.NewJSONHandler(out, handlerOpts)
	} else {
		handler = slog.NewTextHandler(out, handlerOpts)
	}

	return slog.New(handler)
}

// NewFromEnv creates a *slog.Logger configured from typical environment values.
// When env is "prod" or "production" (case-insensitive), JSON formatting is used;
// otherwise text formatting is used.
func NewFromEnv(env, level string) *slog.Logger {
	format := FormatText
	switch strings.ToLower(strings.TrimSpace(env)) {
	case "prod", "production":
		format = FormatJSON
	}

	return New(Options{
		Level:  ParseLevel(level),
		Format: format,
	})
}

// ParseLevel converts a level name ("debug", "info", "warn", "warning", "error")
// into a slog.Level. Unrecognized or empty values default to slog.LevelInfo.
func ParseLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
