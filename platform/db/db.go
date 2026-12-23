// Package db provides driver-agnostic database/sql connection helpers and a
// lightweight forward-only SQL migration runner.
//
// Downstream applications are responsible for registering their chosen SQL
// driver (for example, pgx for PostgreSQL or modernc.org/sqlite for SQLite).
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const defaultPingTimeout = 5 * time.Second

// Config configures a database/sql connection pool.
type Config struct {
	// Driver is the registered database/sql driver name (e.g. "pgx", "postgres", "sqlite").
	Driver string
	// DSN is the driver-specific data source name.
	DSN string
	// MaxOpenConns sets the maximum number of open connections if > 0.
	MaxOpenConns int
	// MaxIdleConns sets the maximum number of idle connections if > 0.
	MaxIdleConns int
	// ConnMaxLifetime sets the maximum amount of time a connection may be reused if > 0.
	ConnMaxLifetime time.Duration
	// ConnMaxIdleTime sets the maximum amount of time a connection may be idle if > 0.
	ConnMaxIdleTime time.Duration
	// PingTimeout bounds the initial connectivity check. Defaults to 5s if <= 0.
	PingTimeout time.Duration
}

// Open opens a database/sql.DB handle, applies pool configuration, and verifies
// connectivity with PingContext. If the ping fails, the handle is closed.
func Open(ctx context.Context, cfg Config) (*sql.DB, error) {
	if cfg.Driver == "" {
		return nil, errors.New("db: driver is required")
	}
	if cfg.DSN == "" {
		return nil, errors.New("db: DSN is required")
	}

	conn, err := sql.Open(cfg.Driver, cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("db: open %s: %w", cfg.Driver, err)
	}

	if cfg.MaxOpenConns > 0 {
		conn.SetMaxOpenConns(cfg.MaxOpenConns)
	}
	if cfg.MaxIdleConns > 0 {
		conn.SetMaxIdleConns(cfg.MaxIdleConns)
	}
	if cfg.ConnMaxLifetime > 0 {
		conn.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	}
	if cfg.ConnMaxIdleTime > 0 {
		conn.SetConnMaxIdleTime(cfg.ConnMaxIdleTime)
	}

	timeout := cfg.PingTimeout
	if timeout <= 0 {
		timeout = defaultPingTimeout
	}

	pingCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if err := conn.PingContext(pingCtx); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("db: ping %s: %w", cfg.Driver, err)
	}

	return conn, nil
}
