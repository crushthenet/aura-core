// Package middleware provides standard net/http middleware for logging, panic recovery,
// CORS, and bearer authentication.
package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

// RequestIDHeader is the HTTP header used to propagate request IDs.
const RequestIDHeader = "X-Request-ID"

type requestIDKey struct{}

// GetRequestID returns the request ID stored in ctx, or an empty string if none is set.
func GetRequestID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// RequestID reads a safe incoming X-Request-ID header or generates a random 128-bit hex ID,
// writes it to the response header, and stores it in the request context.
func RequestID() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := sanitizeRequestID(r.Header.Get(RequestIDHeader))
			if id == "" {
				id = generateRequestID()
			}
			w.Header().Set(RequestIDHeader, id)
			ctx := context.WithValue(r.Context(), requestIDKey{}, id)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func sanitizeRequestID(raw string) string {
	id := strings.TrimSpace(raw)
	if id == "" || len(id) > 128 {
		return ""
	}
	for _, r := range id {
		if r < 0x21 || r > 0x7e {
			return ""
		}
	}
	return id
}

func generateRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b[:])
}

// Middleware wraps an http.Handler with additional behavior.
type Middleware func(http.Handler) http.Handler

// Chain applies middlewares to h in the order provided so the first middleware
// in the slice is the outermost wrapper executed first on each request.
func Chain(h http.Handler, mws ...Middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		if mws[i] != nil {
			h = mws[i](h)
		}
	}
	return h
}

// Recover catches panics in downstream handlers, logs the panic and stack trace,
// and returns a 500 Internal Server Error response.
func Recover(log *slog.Logger) Middleware {
	if log == nil {
		log = slog.Default()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					attrs := []any{
						"panic", rec,
						"method", r.Method,
						"path", r.URL.Path,
						"stack", string(debug.Stack()),
					}
					if reqID := GetRequestID(r.Context()); reqID != "" {
						attrs = append(attrs, "request_id", reqID)
					}
					log.ErrorContext(r.Context(), "http handler panic", attrs...)
					http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Write(b []byte) (int, error) {
	n, err := sr.ResponseWriter.Write(b)
	sr.bytes += n
	return n, err
}

// Unwrap exposes the underlying ResponseWriter for http.ResponseController compatibility.
func (sr *statusRecorder) Unwrap() http.ResponseWriter {
	return sr.ResponseWriter
}

// RequestLogger logs completed HTTP requests using slog.
func RequestLogger(log *slog.Logger) Middleware {
	if log == nil {
		log = slog.Default()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{
				ResponseWriter: w,
				status:         http.StatusOK,
			}

			next.ServeHTTP(rec, r)

			attrs := []any{
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"bytes", rec.bytes,
				"duration_ms", time.Since(start).Milliseconds(),
				"remote_addr", r.RemoteAddr,
			}
			if reqID := GetRequestID(r.Context()); reqID != "" {
				attrs = append(attrs, "request_id", reqID)
			}
			log.InfoContext(r.Context(), "http request", attrs...)
		})
	}
}

// CORSOptions configures cross-origin resource sharing headers.
type CORSOptions struct {
	// AllowedOrigins lists origins permitted to make cross-origin requests.
	// Use "*" only for public APIs without credentials; if AllowCredentials is true,
	// wildcard "*" is ignored for safety.
	AllowedOrigins []string
	// AllowedMethods defaults to GET, POST, PUT, PATCH, DELETE, OPTIONS if empty.
	AllowedMethods []string
	// AllowedHeaders defaults to Accept, Authorization, Content-Type if empty.
	AllowedHeaders []string
	// AllowCredentials sets Access-Control-Allow-Credentials: true for explicitly matched origins.
	AllowCredentials bool
	// MaxAgeSeconds sets Access-Control-Max-Age for preflight responses when > 0.
	MaxAgeSeconds int
}

// CORS returns middleware that enforces the configured CORS policy and responds to
// OPTIONS preflight requests with 204 No Content.
func CORS(opts CORSOptions) Middleware {
	methods := opts.AllowedMethods
	if len(methods) == 0 {
		methods = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions}
	}
	headers := opts.AllowedHeaders
	if len(headers) == 0 {
		headers = []string{"Accept", "Authorization", "Content-Type"}
	}

	allowAll := false
	allowedSet := make(map[string]bool, len(opts.AllowedOrigins))
	for _, o := range opts.AllowedOrigins {
		o = strings.TrimSpace(o)
		if o == "" {
			continue
		}
		if o == "*" {
			if !opts.AllowCredentials {
				allowAll = true
			}
			continue
		}
		allowedSet[o] = true
	}

	methodsHeader := strings.Join(methods, ", ")
	headersHeader := strings.Join(headers, ", ")
	var maxAgeHeader string
	if opts.MaxAgeSeconds > 0 {
		maxAgeHeader = strconv.Itoa(opts.MaxAgeSeconds)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" {
				var matchedOrigin string
				if allowAll {
					matchedOrigin = "*"
				} else if allowedSet[origin] {
					matchedOrigin = origin
					w.Header().Add("Vary", "Origin")
				}

				if matchedOrigin != "" {
					w.Header().Set("Access-Control-Allow-Origin", matchedOrigin)
					if opts.AllowCredentials && matchedOrigin != "*" {
						w.Header().Set("Access-Control-Allow-Credentials", "true")
					}
					if r.Method == http.MethodOptions {
						w.Header().Set("Access-Control-Allow-Methods", methodsHeader)
						w.Header().Set("Access-Control-Allow-Headers", headersHeader)
						if maxAgeHeader != "" {
							w.Header().Set("Access-Control-Max-Age", maxAgeHeader)
						}
						w.WriteHeader(http.StatusNoContent)
						return
					}
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}

// BearerAuth extracts a Bearer token from the Authorization header and invokes verify.
// If the header is missing/malformed or verify returns an error, it responds with 401 Unauthorized.
// The context returned by verify replaces the request context for downstream handlers.
func BearerAuth(verify func(ctx context.Context, token string) (context.Context, error)) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			const prefix = "Bearer "
			if !strings.HasPrefix(authHeader, prefix) {
				http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
				return
			}
			token := strings.TrimSpace(strings.TrimPrefix(authHeader, prefix))
			if token == "" {
				http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
				return
			}

			ctx, err := verify(r.Context(), token)
			if err != nil {
				http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
				return
			}
			if ctx != nil {
				r = r.WithContext(ctx)
			}
			next.ServeHTTP(w, r)
		})
	}
}
