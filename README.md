# aura-core

[![CI](https://github.com/crushthenet/aura-core/actions/workflows/ci.yml/badge.svg)](https://github.com/crushthenet/aura-core/actions/workflows/ci.yml)

A lightweight, reusable Go core module (`github.com/crushthenet/aura-core`) providing shared infrastructure for independent **Go web apps** (Dokku-ready) and **Wails desktop apps**.

Built primarily on the Go standard library (`net/http`, `log/slog`, `database/sql`, `io/fs`), with minimal external dependencies (`github.com/joho/godotenv`).

## Packages

| Package | Purpose |
| :--- | :--- |
| `platform/logger` | Structured `log/slog` setup with dev (text) and prod (JSON) formatting |
| `platform/config` | Env var getters (`String`, `Required`, `Int`, `Bool`, `Duration`, `StringSlice`) + optional `.env` loading |
| `platform/db` | Driver-agnostic `database/sql` connection pool helper and transactional forward-only SQL migration runner |
| `webkit` | Dokku-ready `net/http` server (`0.0.0.0:$PORT`, `/healthz`, `/readyz`, graceful shutdown, JSON helpers) |
| `webkit/middleware` | `RequestID`, `Recover`, `RequestLogger`, `CORS`, `BearerAuth`, and `Chain` |
| `wailskit` | Wails-SDK-agnostic desktop lifecycle, OS app-data/cache directories, window state persistence, and toast/error event emitter |
| `cmd/playground` | Throwaway local sandbox for testing packages together (never imported by downstream apps) |

## Installation

```bash
go get github.com/crushthenet/aura-core@v0.1.0
```

## Quickstart

### Web App (Dokku-ready)

```go
package main

import (
	"context"
	"net/http"
	"os"

	"github.com/crushthenet/aura-core/platform/config"
	"github.com/crushthenet/aura-core/platform/logger"
	"github.com/crushthenet/aura-core/webkit"
)

func main() {
	_ = config.LoadDotEnv()
	log := logger.NewFromEnv(config.String("APP_ENV", "dev"), config.String("LOG_LEVEL", "info"))

	srv := webkit.New(webkit.Config{Logger: log})
	srv.HandleFunc("GET /api/ping", func(w http.ResponseWriter, r *http.Request) {
		_ = webkit.WriteJSON(w, http.StatusOK, map[string]string{"message": "pong"})
	})

	if err := srv.Run(context.Background()); err != nil {
		log.Error("server exited", "error", err)
		os.Exit(1)
	}
}
```

### Database Migrations (Driver-Agnostic)

Downstream apps blank-import their own SQL driver (e.g. `pgx` or `modernc.org/sqlite`):

```go
//go:embed migrations/*.sql
var migrationFS embed.FS

conn, err := db.Open(ctx, db.Config{
	Driver: "pgx",
	DSN:    dsn,
})
// ...
sub, _ := fs.Sub(migrationFS, "migrations")
applied, err := db.Migrate(ctx, conn, sub, db.MigrateOptions{
	Dialect: db.DialectDollar, // use db.DialectQuestion (default) for SQLite/MySQL
})
```

### Wails Desktop App

Wire Wails `runtime.EventsEmit` without pulling the Wails SDK into `aura-core`:

```go
base := wailskit.NewBaseApp(
	"my-desktop-app",
	log,
	wailskit.EmitterFunc(runtime.EventsEmit),
)
```

## Running the Local Playground

```bash
go run ./cmd/playground
```

Then visit `http://localhost:8080/`, `http://localhost:8080/healthz`, or `http://localhost:8080/readyz`.

## Local Co-Development with a Downstream App

Use a Go workspace in the parent directory so changes to `aura-core` are picked up immediately without tagging:

```bash
go work init ./aura-core ./my-new-app
```

## License

MIT — see [LICENSE](LICENSE).
