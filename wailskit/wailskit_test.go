package wailskit

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestBaseAppLifecycle(t *testing.T) {
	app := NewBaseApp("demo-app", nil, nil)
	if app.Name() != "demo-app" {
		t.Fatalf("Name = %q, want demo-app", app.Name())
	}
	if app.Logger() == nil {
		t.Fatal("expected default non-nil logger")
	}
	if app.Context() == nil {
		t.Fatal("expected non-nil fallback context before Startup")
	}

	type key string
	ctx := context.WithValue(context.Background(), key("k"), "v")
	app.Startup(ctx)
	if got := app.Context().Value(key("k")); got != "v" {
		t.Fatalf("Context value = %v, want v", got)
	}

	app.Shutdown(ctx)
	if got := app.Context().Value(key("k")); got != nil {
		t.Fatalf("expected context to be cleared on Shutdown, got %v", got)
	}
}

func TestAppDataAndCacheDirs(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(tmp, "cache"))

	dataDir, err := AppDataDir("aura-notes")
	if err != nil {
		t.Fatalf("AppDataDir: %v", err)
	}
	if info, err := os.Stat(dataDir); err != nil || !info.IsDir() {
		t.Fatalf("expected data dir %s to exist, err=%v", dataDir, err)
	}

	cacheDir, err := AppCacheDir("aura-notes")
	if err != nil {
		t.Fatalf("AppCacheDir: %v", err)
	}
	if info, err := os.Stat(cacheDir); err != nil || !info.IsDir() {
		t.Fatalf("expected cache dir %s to exist, err=%v", cacheDir, err)
	}

	for _, bad := range []string{"", " ", ".", "..", "../escape", "a/b", `a\b`} {
		if _, err := AppDataDir(bad); err == nil {
			t.Errorf("AppDataDir(%q) expected error, got nil", bad)
		}
		if _, err := AppCacheDir(bad); err == nil {
			t.Errorf("AppCacheDir(%q) expected error, got nil", bad)
		}
	}
}

func TestWindowStateRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "window.json")
	want := WindowState{
		Width:     1280,
		Height:    800,
		X:         100,
		Y:         50,
		Maximized: true,
	}

	if err := SaveWindowState(path, want); err != nil {
		t.Fatalf("SaveWindowState: %v", err)
	}

	got, err := LoadWindowState(path)
	if err != nil {
		t.Fatalf("LoadWindowState: %v", err)
	}
	if got != want {
		t.Fatalf("LoadWindowState = %+v, want %+v", got, want)
	}
}

func TestNotifierEmitsToastAndError(t *testing.T) {
	type emittedEvent struct {
		name string
		data []any
	}
	var events []emittedEvent

	emitter := EmitterFunc(func(_ context.Context, name string, data ...any) {
		events = append(events, emittedEvent{name: name, data: data})
	})

	n := NewNotifier(emitter)
	ctx := context.Background()
	n.Success(ctx, "Saved", "Document updated")
	n.Error(ctx, "SYNC_FAILED", "Unable to reach server")

	if len(events) != 2 {
		t.Fatalf("expected 2 emitted events, got %d", len(events))
	}

	if events[0].name != EventToast {
		t.Errorf("event[0].name = %q, want %q", events[0].name, EventToast)
	}
	toast, ok := events[0].data[0].(ToastPayload)
	if !ok || toast.Level != ToastSuccess || toast.Title != "Saved" || toast.Message != "Document updated" {
		t.Errorf("unexpected toast payload: %#v", events[0].data[0])
	}

	if events[1].name != EventError {
		t.Errorf("event[1].name = %q, want %q", events[1].name, EventError)
	}
	errPayload, ok := events[1].data[0].(ErrorPayload)
	if !ok || errPayload.Code != "SYNC_FAILED" || errPayload.Message != "Unable to reach server" {
		t.Errorf("unexpected error payload: %#v", events[1].data[0])
	}

	// Nil emitter must safely no-op.
	NewNotifier(nil).Info(ctx, "Noop", "Should not panic")
}
