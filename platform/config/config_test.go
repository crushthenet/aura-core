package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestLoadDotEnvMissingFileIsIgnored(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.env")
	if err := LoadDotEnv(missing); err != nil {
		t.Fatalf("expected missing .env file to be ignored, got error: %v", err)
	}
}

func TestLoadDotEnvLoadsAndRespectsExistingEnv(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	content := "AURA_TEST_FOO=from_file\nAURA_TEST_EXISTING=from_file\n"
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp env file: %v", err)
	}

	t.Setenv("AURA_TEST_EXISTING", "from_os")
	t.Cleanup(func() {
		_ = os.Unsetenv("AURA_TEST_FOO")
	})

	if err := LoadDotEnv(envPath); err != nil {
		t.Fatalf("LoadDotEnv returned unexpected error: %v", err)
	}

	if got := os.Getenv("AURA_TEST_FOO"); got != "from_file" {
		t.Errorf("expected AURA_TEST_FOO=from_file, got %q", got)
	}
	if got := os.Getenv("AURA_TEST_EXISTING"); got != "from_os" {
		t.Errorf("expected existing OS env to take precedence, got %q", got)
	}
}

func TestLoadDotEnvMalformedFileReturnsError(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	// Unterminated quote triggers a parse error in godotenv.
	if err := os.WriteFile(envPath, []byte("BROKEN=\"unterminated\n"), 0o600); err != nil {
		t.Fatalf("write temp env file: %v", err)
	}

	if err := LoadDotEnv(envPath); err == nil {
		t.Fatal("expected error for malformed .env file, got nil")
	}
}

func TestGetters(t *testing.T) {
	t.Setenv("AURA_STR", "hello")
	t.Setenv("AURA_INT", "42")
	t.Setenv("AURA_BAD_INT", "not-an-int")
	t.Setenv("AURA_BOOL", "true")
	t.Setenv("AURA_BAD_BOOL", "maybe")
	t.Setenv("AURA_DUR", "15s")
	t.Setenv("AURA_BAD_DUR", "soon")
	t.Setenv("AURA_SLICE", " https://a.com , , https://b.com ")

	if got := String("AURA_STR", "default"); got != "hello" {
		t.Errorf("String = %q, want hello", got)
	}
	if got := String("AURA_UNSET", "default"); got != "default" {
		t.Errorf("String unset = %q, want default", got)
	}

	if got, err := Required("AURA_STR"); err != nil || got != "hello" {
		t.Errorf("Required = (%q, %v), want (hello, nil)", got, err)
	}
	if _, err := Required("AURA_UNSET"); err == nil {
		t.Error("Required unset expected error, got nil")
	}

	if got, err := Int("AURA_INT", 10); err != nil || got != 42 {
		t.Errorf("Int = (%d, %v), want (42, nil)", got, err)
	}
	if got, err := Int("AURA_UNSET", 10); err != nil || got != 10 {
		t.Errorf("Int unset = (%d, %v), want (10, nil)", got, err)
	}
	if _, err := Int("AURA_BAD_INT", 10); err == nil {
		t.Error("Int invalid expected error, got nil")
	}

	if got, err := Bool("AURA_BOOL", false); err != nil || !got {
		t.Errorf("Bool = (%v, %v), want (true, nil)", got, err)
	}
	if got, err := Bool("AURA_UNSET", true); err != nil || !got {
		t.Errorf("Bool unset = (%v, %v), want (true, nil)", got, err)
	}
	if _, err := Bool("AURA_BAD_BOOL", false); err == nil {
		t.Error("Bool invalid expected error, got nil")
	}

	if got, err := Duration("AURA_DUR", time.Second); err != nil || got != 15*time.Second {
		t.Errorf("Duration = (%v, %v), want (15s, nil)", got, err)
	}
	if got, err := Duration("AURA_UNSET", 5*time.Second); err != nil || got != 5*time.Second {
		t.Errorf("Duration unset = (%v, %v), want (5s, nil)", got, err)
	}
	if _, err := Duration("AURA_BAD_DUR", time.Second); err == nil {
		t.Error("Duration invalid expected error, got nil")
	}

	gotSlice := StringSlice("AURA_SLICE", nil)
	wantSlice := []string{"https://a.com", "https://b.com"}
	if !reflect.DeepEqual(gotSlice, wantSlice) {
		t.Errorf("StringSlice = %v, want %v", gotSlice, wantSlice)
	}
	if got := StringSlice("AURA_UNSET", []string{"fallback"}); !reflect.DeepEqual(got, []string{"fallback"}) {
		t.Errorf("StringSlice unset = %v, want [fallback]", got)
	}
}
