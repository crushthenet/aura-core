package webkit

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// DefaultMaxJSONBodyBytes is the default maximum request body size (1 MiB)
// enforced by DecodeJSON.
const DefaultMaxJSONBodyBytes int64 = 1 << 20

// WriteJSON encodes data as JSON and writes it with the given HTTP status code.
func WriteJSON(w http.ResponseWriter, status int, data any) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("webkit: marshal json: %w", err)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, err = w.Write(payload)
	return err
}

// WriteError writes a JSON error payload of the form {"error": message}.
func WriteError(w http.ResponseWriter, status int, message string) {
	_ = WriteJSON(w, status, map[string]string{"error": message})
}

// DecodeJSON reads and decodes a single JSON value from r.Body into dst.
// It limits the request body size using http.MaxBytesReader (defaulting to
// DefaultMaxJSONBodyBytes if maxBytes is not provided or <= 0) and rejects
// trailing data after the first JSON value.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes ...int64) error {
	limit := DefaultMaxJSONBodyBytes
	if len(maxBytes) > 0 && maxBytes[0] > 0 {
		limit = maxBytes[0]
	}

	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)

	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("webkit: request body must not be empty")
		}
		return fmt.Errorf("webkit: decode json: %w", err)
	}

	// Ensure there is only a single JSON value in the body.
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("webkit: request body must contain a single JSON value")
	}

	return nil
}
