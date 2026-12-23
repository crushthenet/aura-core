package webkit

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestDefaultAddrFromPortEnv(t *testing.T) {
	t.Setenv("PORT", "9090")
	srv := New(Config{Logger: quietLogger()})
	if srv.Addr() != "0.0.0.0:9090" {
		t.Fatalf("Addr = %q, want 0.0.0.0:9090", srv.Addr())
	}

	t.Setenv("PORT", "")
	srvDefault := New(Config{Logger: quietLogger()})
	if srvDefault.Addr() != "0.0.0.0:8080" {
		t.Fatalf("default Addr = %q, want 0.0.0.0:8080", srvDefault.Addr())
	}
}

func TestHealthzReadyzAndRoutes(t *testing.T) {
	readyErr := error(nil)
	srv := New(Config{
		Logger: quietLogger(),
		ReadyCheck: func(context.Context) error {
			return readyErr
		},
	})
	srv.HandleFunc("GET /hello/{name}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello " + r.PathValue("name")))
	})

	h := srv.Handler()

	// /healthz
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != `{"status":"ok"}` {
		t.Fatalf("/healthz got (%d, %q), want (200, ok)", rec.Code, rec.Body.String())
	}

	// /readyz healthy
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != `{"status":"ready"}` {
		t.Fatalf("/readyz healthy got (%d, %q), want (200, ready)", rec.Code, rec.Body.String())
	}

	// /readyz unhealthy
	readyErr = errors.New("db down")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("/readyz unhealthy status = %d, want 503", rec.Code)
	}

	// Go 1.22+ path parameter route
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/hello/world", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "hello world" {
		t.Fatalf("/hello/world got (%d, %q), want (200, hello world)", rec.Code, rec.Body.String())
	}
}

func TestServeGracefulShutdown(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	srv := New(Config{
		Logger:          quietLogger(),
		ShutdownTimeout: 2 * time.Second,
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- srv.Serve(ctx, ln)
	}()

	resp, err := http.Get("http://" + ln.Addr().String() + "/healthz")
	if err != nil {
		cancel()
		t.Fatalf("GET /healthz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		cancel()
		t.Fatalf("GET /healthz status = %d, want 200", resp.StatusCode)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve returned unexpected error on shutdown: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for graceful shutdown")
	}
}
