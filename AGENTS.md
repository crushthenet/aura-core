# AGENTS.md — `github.com/crushthenet/aura-core`

This repository is a **public, reusable Go core module** providing shared plumbing for independent Go web apps (deployed to Dokku) and Wails desktop apps.

---

## Core Rules

1. **Public Repo Hygiene (Strict Plumbing Only):**
   * **Never** commit secrets, API keys, `.env` files, personal domains/IPs, or app-specific business logic.
   * Keep `.env` and `.env.*` (except `.env.example`) ignored in `.gitignore`.
2. **Dependency-Light Philosophy:**
   * Prefer the Go standard library (`net/http` Go 1.22+ routing, `log/slog`, `database/sql`, `embed`, `io/fs`).
   * Only add well-established third-party dependencies when they provide clear, meaningful value (currently only `github.com/joho/godotenv`).
3. **Strict Decoupling Boundaries:**
   * **`platform/db` must remain driver-agnostic.** Never add SQLite or PostgreSQL drivers to `go.mod`; downstream apps install and register their own drivers.
   * **`wailskit` must remain independent of the Wails SDK.** Use small interfaces (`EventEmitter`) rather than importing Wails packages directly so web-only consumers stay lightweight.
4. **Avoid Premature Complexity:**
   * Keep APIs small, idiomatic, and directly composable. Avoid wrapper layers or abstractions without a concrete need.
5. **Verification Gate:**
   * After any code change, verify that `go vet ./...`, `go build ./...`, and `go test -race -count=1 ./...` all pass.

---

## Package Reference

### `platform/logger`
Structured logging built on `log/slog`.
* `New(opts Options) *slog.Logger` — Configures level, `FormatText` / `FormatJSON`, output writer, and `AddSource`.
* `NewFromEnv(env, level string) *slog.Logger` — Uses JSON for `prod`/`production`, text otherwise.
* `ParseLevel(s string) slog.Level` — Parses `"debug"`, `"info"`, `"warn"`/`"warning"`, `"error"` (defaults to `slog.LevelInfo`).

### `platform/config`
Environment variable loading with optional `.env` file support (`godotenv`).
* `LoadDotEnv(filenames ...string) error` — Loads `.env` (or specified files) without overwriting existing OS env vars. Missing files are ignored; malformed files return an error.
* `String(key, fallback string) string`
* `Required(key string) (string, error)`
* `Int(key string, fallback int) (int, error)`
* `Bool(key string, fallback bool) (bool, error)`
* `Duration(key string, fallback time.Duration) (time.Duration, error)`
* `StringSlice(key string, fallback []string) []string`

### `platform/db`
Driver-agnostic `database/sql` connection helper and forward-only SQL migration runner.
* `Open(ctx context.Context, cfg Config) (*sql.DB, error)` — Opens a handle, applies pool settings, and verifies connectivity via `PingContext` with a timeout.
* `Migrate(ctx context.Context, conn *sql.DB, migrations fs.FS, opts MigrateOptions) ([]string, error)` — Runs pending root-level `.sql` files in lexicographical order inside per-migration transactions, recording applied versions in `schema_migrations` (configurable table name and `?` / `$1, $2` placeholder dialects).
* `AppliedMigrations(ctx context.Context, conn *sql.DB, table string) ([]string, error)` — Returns sorted applied migration versions.

### `webkit`
Dokku-ready HTTP server built on `net/http`.
* `New(cfg Config) *Server` — Resolves `0.0.0.0:$PORT` (default `8080`), sets safe defaults (`ReadHeaderTimeout: 10s`, `IdleTimeout: 60s`, `ShutdownTimeout: 10s`), and registers `GET /healthz` and `GET /readyz` (using optional `ReadyCheck`).
* `(*Server).Handle`, `(*Server).HandleFunc`, `(*Server).Mux` — Register Go 1.22+ routes.
* `(*Server).Use(mws ...middleware.Middleware)` — Append app-specific middleware.
* `(*Server).Handler() http.Handler` — Returns the full composed handler (ideal for `httptest`).
* `(*Server).Run(ctx context.Context) error` / `(*Server).Serve(ctx context.Context, ln net.Listener) error` — Runs with graceful shutdown on `SIGINT`/`SIGTERM` or context cancellation.
* `WriteJSON(w http.ResponseWriter, status int, data any) error` / `WriteError(w http.ResponseWriter, status int, message string)` / `DecodeJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes ...int64) error` — Standard JSON response/error and size-limited request decoding helpers.

### `webkit/middleware`
Zero-dependency `net/http` middleware.
* `Chain(h http.Handler, mws ...Middleware) http.Handler`
* `RequestID() Middleware` / `GetRequestID(ctx context.Context) string`
* `Recover(log *slog.Logger) Middleware`
* `RequestLogger(log *slog.Logger) Middleware`
* `CORS(opts CORSOptions) Middleware`
* `BearerAuth(verify func(ctx context.Context, token string) (context.Context, error)) Middleware`

### `wailskit`
Wails-SDK-agnostic desktop helpers.
* `NewBaseApp(appName string, log *slog.Logger, emitter EventEmitter) *BaseApp` — Embeddable base struct with `Startup`, `Shutdown`, `Context`, `Name`, `Logger`, and `Notifier`.
* `AppDataDir(appName string) (string, error)` / `AppCacheDir(appName string) (string, error)` — OS-standard per-user directories.
* `LoadWindowState(path string) (WindowState, error)` / `SaveWindowState(path string, state WindowState) error` — JSON window geometry persistence.
* `EventEmitter` / `EmitterFunc` / `Notifier` (`Toast`, `Info`, `Success`, `Warning`, `Error`) — Standard `aura:toast` and `aura:error` event emission.

### `cmd/playground`
Throwaway local sandbox for testing `aura-core` packages together. Downstream apps never import or compile this directory.
