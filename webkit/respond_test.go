package webkit

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteJSONAndWriteError(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := WriteJSON(rec, http.StatusCreated, map[string]string{"id": "123"}); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["id"] != "123" {
		t.Fatalf("unexpected body %q (err=%v)", rec.Body.String(), err)
	}

	errRec := httptest.NewRecorder()
	WriteError(errRec, http.StatusBadRequest, "invalid input")
	if errRec.Code != http.StatusBadRequest {
		t.Fatalf("WriteError status = %d, want 400", errRec.Code)
	}
	if !strings.Contains(errRec.Body.String(), `"error":"invalid input"`) {
		t.Fatalf("WriteError body = %q", errRec.Body.String())
	}
}

func TestDecodeJSON(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
	}

	// Valid single JSON object
	req := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader(`{"name":"aura"}`))
	rec := httptest.NewRecorder()
	var got payload
	if err := DecodeJSON(rec, req, &got); err != nil {
		t.Fatalf("DecodeJSON valid: %v", err)
	}
	if got.Name != "aura" {
		t.Errorf("got.Name = %q, want aura", got.Name)
	}

	// Empty body rejected
	emptyReq := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader(""))
	if err := DecodeJSON(httptest.NewRecorder(), emptyReq, &got); err == nil {
		t.Error("expected error for empty body")
	}

	// Trailing extra JSON value rejected
	trailingReq := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader(`{"name":"a"}{"name":"b"}`))
	if err := DecodeJSON(httptest.NewRecorder(), trailingReq, &got); err == nil {
		t.Error("expected error for trailing JSON value")
	}

	// Body exceeding custom maxBytes rejected
	largeReq := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader(`{"name":"this is way too long"}`))
	if err := DecodeJSON(httptest.NewRecorder(), largeReq, &got, 10); err == nil {
		t.Error("expected error when body exceeds maxBytes")
	}
}
