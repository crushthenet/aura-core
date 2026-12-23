package middleware

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChainOrder(t *testing.T) {
	var order []string
	mk := func(label string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, label)
				next.ServeHTTP(w, r)
			})
		}
	}

	h := Chain(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "handler")
		}),
		mk("first"),
		mk("second"),
	)

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	got := strings.Join(order, ",")
	if got != "first,second,handler" {
		t.Fatalf("order = %q, want first,second,handler", got)
	}
}

func TestRecoverCatchesPanic(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))

	h := Recover(log)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boom", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if !strings.Contains(buf.String(), "boom") {
		t.Errorf("expected panic log to contain 'boom', got %q", buf.String())
	}
}

func TestRequestLoggerRecordsStatusAndBytes(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))

	h := RequestLogger(log)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("created"))
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/items", nil))

	out := buf.String()
	for _, want := range []string{"method=POST", "path=/items", "status=201", "bytes=7"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected log to contain %q, got %q", want, out)
		}
	}
}

func TestCORSPreflightAndOriginChecks(t *testing.T) {
	h := CORS(CORSOptions{
		AllowedOrigins:   []string{"https://app.example.com"},
		AllowCredentials: true,
		MaxAgeSeconds:    600,
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Allowed preflight
	req := httptest.NewRequest(http.MethodOptions, "/api", nil)
	req.Header.Set("Origin", "https://app.example.com")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
		t.Errorf("ACAO = %q, want https://app.example.com", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Errorf("ACAC = %q, want true", got)
	}
	if got := rec.Header().Get("Access-Control-Max-Age"); got != "600" {
		t.Errorf("ACMA = %q, want 600", got)
	}

	// Disallowed origin gets no CORS header
	badReq := httptest.NewRequest(http.MethodGet, "/api", nil)
	badReq.Header.Set("Origin", "https://evil.example.com")
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if got := badRec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("expected empty ACAO for disallowed origin, got %q", got)
	}

	// Wildcard with AllowCredentials must be ignored for safety
	unsafeH := CORS(CORSOptions{
		AllowedOrigins:   []string{"*"},
		AllowCredentials: true,
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	uReq := httptest.NewRequest(http.MethodGet, "/api", nil)
	uReq.Header.Set("Origin", "https://any.example.com")
	uRec := httptest.NewRecorder()
	unsafeH.ServeHTTP(uRec, uReq)
	if got := uRec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("expected wildcard with credentials to be ignored, got ACAO=%q", got)
	}
}

func TestBearerAuth(t *testing.T) {
	type ctxKey string
	const userKey ctxKey = "user"

	h := BearerAuth(func(ctx context.Context, token string) (context.Context, error) {
		if token != "secret-token" {
			return nil, errors.New("invalid token")
		}
		return context.WithValue(ctx, userKey, "alice"), nil
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, _ := r.Context().Value(userKey).(string)
		_, _ = w.Write([]byte(user))
	}))

	// Missing header
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/private", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing header status = %d, want 401", rec.Code)
	}

	// Wrong token
	req := httptest.NewRequest(http.MethodGet, "/private", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %d, want 401", rec.Code)
	}

	// Valid token
	req = httptest.NewRequest(http.MethodGet, "/private", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "alice" {
		t.Fatalf("valid token got (%d, %q), want (200, alice)", rec.Code, rec.Body.String())
	}
}

func TestRequestIDGenerationPropagationAndLogging(t *testing.T) {
	var logBuf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logBuf, nil))

	var seenID string
	h := Chain(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seenID = GetRequestID(r.Context())
			w.WriteHeader(http.StatusOK)
		}),
		RequestID(),
		RequestLogger(log),
	)

	// Generated ID when header is absent
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/auto", nil))
	if seenID == "" {
		t.Fatal("expected generated request ID in context")
	}
	if got := rec.Header().Get(RequestIDHeader); got != seenID {
		t.Errorf("response header %s = %q, want %q", RequestIDHeader, got, seenID)
	}
	if !strings.Contains(logBuf.String(), "request_id="+seenID) {
		t.Errorf("expected request_id in log output, got %q", logBuf.String())
	}

	// Preserves valid incoming header
	logBuf.Reset()
	req := httptest.NewRequest(http.MethodGet, "/incoming", nil)
	req.Header.Set(RequestIDHeader, "req-abc-123")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if seenID != "req-abc-123" || rec.Header().Get(RequestIDHeader) != "req-abc-123" {
		t.Errorf("expected incoming ID req-abc-123 to be preserved, got ctx=%q hdr=%q", seenID, rec.Header().Get(RequestIDHeader))
	}

	// Rejects unsafe incoming header (control chars / whitespace) and generates fresh ID
	badReq := httptest.NewRequest(http.MethodGet, "/bad", nil)
	badReq.Header.Set(RequestIDHeader, "bad\nid")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, badReq)
	if seenID == "" || seenID == "bad\nid" {
		t.Errorf("expected unsafe incoming request ID to be replaced, got %q", seenID)
	}
}
