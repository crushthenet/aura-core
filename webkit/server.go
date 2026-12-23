// Package webkit provides a Dokku-ready HTTP server built on the Go standard library's net/http.
package webkit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/crushthenet/aura-core/platform/config"
	"github.com/crushthenet/aura-core/webkit/middleware"
)

const (
	defaultPort              = "8080"
	defaultReadHeaderTimeout = 10 * time.Second
	defaultIdleTimeout       = 60 * time.Second
	defaultShutdownTimeout   = 10 * time.Second
)

// Config configures a webkit Server.
type Config struct {
	// Addr is the TCP address to listen on. If empty, it resolves to "0.0.0.0:$PORT"
	// (defaulting PORT to 8080 for Dokku compatibility).
	Addr string
	// Logger is used for server lifecycle and request logs. Defaults to slog.Default().
	Logger *slog.Logger
	// ReadHeaderTimeout bounds time spent reading request headers. Defaults to 10s.
	ReadHeaderTimeout time.Duration
	// ReadTimeout bounds total time reading a full request. Zero means no timeout.
	ReadTimeout time.Duration
	// WriteTimeout bounds time writing a response. Zero means no timeout (safe for streaming/SSE).
	WriteTimeout time.Duration
	// IdleTimeout bounds keep-alive idle connections. Defaults to 60s.
	IdleTimeout time.Duration
	// ShutdownTimeout bounds graceful shutdown on SIGINT/SIGTERM. Defaults to 10s.
	ShutdownTimeout time.Duration
	// CORS enables CORS middleware when non-nil.
	CORS *middleware.CORSOptions
	// ReadyCheck is an optional probe (e.g. db.PingContext) called by GET /readyz.
	ReadyCheck func(context.Context) error
}

// Server wraps net/http.ServeMux and http.Server with standard middleware,
// health/readiness endpoints, and graceful shutdown.
type Server struct {
	cfg    Config
	log    *slog.Logger
	mux    *http.ServeMux
	extra  []middleware.Middleware
	server *http.Server
}

// New creates a new Server with /healthz and /readyz registered.
func New(cfg Config) *Server {
	if cfg.Addr == "" {
		cfg.Addr = "0.0.0.0:" + config.String("PORT", defaultPort)
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.ReadHeaderTimeout <= 0 {
		cfg.ReadHeaderTimeout = defaultReadHeaderTimeout
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = defaultIdleTimeout
	}
	if cfg.ShutdownTimeout <= 0 {
		cfg.ShutdownTimeout = defaultShutdownTimeout
	}

	s := &Server{
		cfg: cfg,
		log: cfg.Logger,
		mux: http.NewServeMux(),
	}

	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /readyz", s.handleReadyz)

	return s
}

// Addr returns the configured listen address.
func (s *Server) Addr() string {
	return s.cfg.Addr
}

// Mux returns the underlying *http.ServeMux for registering Go 1.22+ routes.
func (s *Server) Mux() *http.ServeMux {
	return s.mux
}

// Handle registers a handler for the given pattern on the server's ServeMux.
func (s *Server) Handle(pattern string, handler http.Handler) {
	s.mux.Handle(pattern, handler)
}

// HandleFunc registers a handler function for the given pattern on the server's ServeMux.
func (s *Server) HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	s.mux.HandleFunc(pattern, handler)
}

// Use appends additional middleware to run after the built-in recovery, logging, and CORS layers.
func (s *Server) Use(mws ...middleware.Middleware) {
	s.extra = append(s.extra, mws...)
}

// Handler builds and returns the complete http.Handler with all middleware applied.
func (s *Server) Handler() http.Handler {
	stack := make([]middleware.Middleware, 0, 4+len(s.extra))
	stack = append(stack,
		middleware.RequestID(),
		middleware.Recover(s.log),
		middleware.RequestLogger(s.log),
	)
	if s.cfg.CORS != nil {
		stack = append(stack, middleware.CORS(*s.cfg.CORS))
	}
	stack = append(stack, s.extra...)
	return middleware.Chain(s.mux, stack...)
}

// Run starts the HTTP server and blocks until ctx is canceled or SIGINT/SIGTERM is received,
// then performs a graceful shutdown.
func (s *Server) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return fmt.Errorf("webkit: listen %s: %w", s.cfg.Addr, err)
	}
	return s.Serve(ctx, ln)
}

// Serve serves HTTP requests on an existing net.Listener until ctx is canceled or
// SIGINT/SIGTERM is received, then performs a graceful shutdown.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	s.server = &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: s.cfg.ReadHeaderTimeout,
		ReadTimeout:       s.cfg.ReadTimeout,
		WriteTimeout:      s.cfg.WriteTimeout,
		IdleTimeout:       s.cfg.IdleTimeout,
	}

	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		s.log.Info("http server listening", "addr", ln.Addr().String())
		if err := s.server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-sigCtx.Done():
		s.log.Info("http server shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), s.cfg.ShutdownTimeout)
		defer cancel()

		if err := s.server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("webkit: graceful shutdown: %w", err)
		}
		return <-errCh
	}
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if s.cfg.ReadyCheck != nil {
		if err := s.cfg.ReadyCheck(r.Context()); err != nil {
			s.log.WarnContext(r.Context(), "readiness check failed", "error", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"not ready"}`))
			return
		}
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ready"}`))
}
