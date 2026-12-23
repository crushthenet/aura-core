// Package config provides lightweight environment variable loading with optional .env file support.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// LoadDotEnv loads environment variables from the given files (defaulting to ".env" if none are provided).
// Existing OS environment variables are never overwritten, ensuring production overrides (e.g. Dokku config)
// take precedence. Missing files are silently ignored, while malformed or unreadable files return an error.
func LoadDotEnv(filenames ...string) error {
	if len(filenames) == 0 {
		filenames = []string{".env"}
	}

	for _, name := range filenames {
		if err := godotenv.Load(name); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("config: load %s: %w", name, err)
		}
	}

	return nil
}

// String returns the value of the environment variable named by key, or fallback if unset or empty.
func String(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// Required returns the value of the environment variable named by key, or an error if unset or empty.
func Required(key string) (string, error) {
	v := os.Getenv(key)
	if v == "" {
		return "", fmt.Errorf("config: required environment variable %q is not set", key)
	}
	return v, nil
}

// Int returns the integer value of key, or fallback if unset or empty.
// An error is returned if the variable is set to a non-integer value.
func Int(key string, fallback int) (int, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("config: invalid int for %q (%q): %w", key, v, err)
	}
	return n, nil
}

// Bool returns the boolean value of key, or fallback if unset or empty.
// An error is returned if the variable is set to a value that cannot be parsed by strconv.ParseBool.
func Bool(key string, fallback bool) (bool, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("config: invalid bool for %q (%q): %w", key, v, err)
	}
	return b, nil
}

// Duration returns the time.Duration value of key, or fallback if unset or empty.
// An error is returned if the variable is set to an invalid duration string.
func Duration(key string, fallback time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("config: invalid duration for %q (%q): %w", key, v, err)
	}
	return d, nil
}

// StringSlice splits a comma-separated environment variable into trimmed, non-empty strings.
// If unset or empty, fallback is returned.
func StringSlice(key string, fallback []string) []string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}
