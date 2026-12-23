// Package wailskit provides Wails-SDK-agnostic desktop application helpers
// including lifecycle state, OS-standard app directories, window state persistence,
// and Go-to-frontend event notification interfaces.
//
// This package intentionally avoids importing the Wails SDK directly so web-only
// downstream modules do not pull desktop dependencies into their module graph.
package wailskit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// BaseApp provides common desktop application lifecycle state that downstream
// Wails app structs can embed.
type BaseApp struct {
	mu       sync.RWMutex
	ctx      context.Context
	name     string
	log      *slog.Logger
	notifier *Notifier
}

// NewBaseApp creates a BaseApp for the given application name.
// If log is nil, slog.Default() is used. If emitter is nil, notifications are no-ops.
func NewBaseApp(appName string, log *slog.Logger, emitter EventEmitter) *BaseApp {
	if log == nil {
		log = slog.Default()
	}
	return &BaseApp{
		name:     appName,
		log:      log,
		notifier: NewNotifier(emitter),
	}
}

// Startup records the runtime context provided by Wails OnStartup.
func (a *BaseApp) Startup(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	a.mu.Unlock()
}

// Shutdown clears the stored runtime context on Wails OnShutdown.
func (a *BaseApp) Shutdown(_ context.Context) {
	a.mu.Lock()
	a.ctx = nil
	a.mu.Unlock()
}

// Context returns the stored runtime context, or context.Background() if Startup has not run.
func (a *BaseApp) Context() context.Context {
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// Name returns the configured application name.
func (a *BaseApp) Name() string {
	return a.name
}

// Logger returns the application's *slog.Logger.
func (a *BaseApp) Logger() *slog.Logger {
	return a.log
}

// Notifier returns the Go-to-frontend event notifier.
func (a *BaseApp) Notifier() *Notifier {
	return a.notifier
}

// AppDataDir returns the OS-standard per-user config/data directory for appName,
// creating it with 0700 permissions if it does not exist.
func AppDataDir(appName string) (string, error) {
	if err := validateAppName(appName); err != nil {
		return "", err
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("wailskit: resolve user config dir: %w", err)
	}
	dir := filepath.Join(base, appName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("wailskit: create app data dir %s: %w", dir, err)
	}
	return dir, nil
}

// AppCacheDir returns the OS-standard per-user cache directory for appName,
// creating it with 0700 permissions if it does not exist.
func AppCacheDir(appName string) (string, error) {
	if err := validateAppName(appName); err != nil {
		return "", err
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("wailskit: resolve user cache dir: %w", err)
	}
	dir := filepath.Join(base, appName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("wailskit: create app cache dir %s: %w", dir, err)
	}
	return dir, nil
}

// WindowState captures persisted desktop window geometry and maximized state.
type WindowState struct {
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Maximized bool `json:"maximized"`
}

// LoadWindowState reads a JSON-encoded WindowState from path.
func LoadWindowState(path string) (WindowState, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return WindowState{}, fmt.Errorf("wailskit: read window state %s: %w", path, err)
	}
	var state WindowState
	if err := json.Unmarshal(data, &state); err != nil {
		return WindowState{}, fmt.Errorf("wailskit: parse window state %s: %w", path, err)
	}
	return state, nil
}

// SaveWindowState writes state as JSON to path, creating parent directories if needed.
func SaveWindowState(path string, state WindowState) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("wailskit: create window state dir: %w", err)
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("wailskit: marshal window state: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("wailskit: write window state %s: %w", path, err)
	}
	return nil
}

func validateAppName(appName string) error {
	trimmed := strings.TrimSpace(appName)
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return errors.New("wailskit: app name must be a non-empty directory name")
	}
	if strings.ContainsAny(trimmed, `/\`) || strings.Contains(trimmed, "..") {
		return fmt.Errorf("wailskit: invalid app name %q", appName)
	}
	return nil
}
