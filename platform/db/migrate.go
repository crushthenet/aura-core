package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"
)

const defaultMigrationsTable = "schema_migrations"

// Dialect controls the SQL parameter placeholder style used by the migration tracker.
type Dialect string

const (
	// DialectQuestion uses "?" placeholders (SQLite, MySQL, MariaDB). This is the default.
	DialectQuestion Dialect = "question"
	// DialectDollar uses "$1, $2" placeholders (PostgreSQL, CockroachDB).
	DialectDollar Dialect = "dollar"
)

// MigrateOptions configures the forward-only SQL migration runner.
type MigrateOptions struct {
	// Table is the name of the migration tracking table. Defaults to "schema_migrations".
	Table string
	// Dialect selects the placeholder format for inserting migration records.
	// Defaults to DialectQuestion ("?").
	Dialect Dialect
}

// Migrate applies all pending .sql files found in the root of migrations in
// lexicographical order. Each migration executes inside its own transaction and
// is recorded in the tracking table upon success.
//
// It returns the filenames of the migrations that were newly applied during this call.
func Migrate(ctx context.Context, conn *sql.DB, migrations fs.FS, opts MigrateOptions) ([]string, error) {
	if conn == nil {
		return nil, errors.New("db: nil *sql.DB")
	}
	if migrations == nil {
		return nil, errors.New("db: nil migrations fs.FS")
	}

	table, err := resolveTableName(opts.Table)
	if err != nil {
		return nil, err
	}

	dialect := opts.Dialect
	if dialect == "" {
		dialect = DialectQuestion
	}
	if dialect != DialectQuestion && dialect != DialectDollar {
		return nil, fmt.Errorf("db: unsupported dialect %q", dialect)
	}

	if err := ensureMigrationsTable(ctx, conn, table); err != nil {
		return nil, err
	}

	applied, err := loadAppliedSet(ctx, conn, table)
	if err != nil {
		return nil, err
	}

	files, err := listSQLFiles(migrations)
	if err != nil {
		return nil, err
	}

	insertQuery := fmt.Sprintf("INSERT INTO %s (version, applied_at) VALUES (?, ?)", table)
	if dialect == DialectDollar {
		insertQuery = fmt.Sprintf("INSERT INTO %s (version, applied_at) VALUES ($1, $2)", table)
	}

	var newlyApplied []string
	for _, name := range files {
		if applied[name] {
			continue
		}

		raw, err := fs.ReadFile(migrations, name)
		if err != nil {
			return newlyApplied, fmt.Errorf("db: read migration %s: %w", name, err)
		}

		sqlText := strings.TrimSpace(string(raw))
		if sqlText == "" {
			return newlyApplied, fmt.Errorf("db: migration %s is empty", name)
		}

		if err := applyOne(ctx, conn, name, sqlText, insertQuery); err != nil {
			return newlyApplied, err
		}

		newlyApplied = append(newlyApplied, name)
	}

	return newlyApplied, nil
}

// AppliedMigrations returns the sorted list of migration versions recorded in the tracking table.
// If table is empty, "schema_migrations" is used.
func AppliedMigrations(ctx context.Context, conn *sql.DB, table string) ([]string, error) {
	if conn == nil {
		return nil, errors.New("db: nil *sql.DB")
	}
	resolved, err := resolveTableName(table)
	if err != nil {
		return nil, err
	}

	applied, err := loadAppliedSet(ctx, conn, resolved)
	if err != nil {
		return nil, err
	}

	versions := make([]string, 0, len(applied))
	for v := range applied {
		versions = append(versions, v)
	}
	sort.Strings(versions)
	return versions, nil
}

func applyOne(ctx context.Context, conn *sql.DB, name, sqlText, insertQuery string) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("db: begin tx for migration %s: %w", name, err)
	}

	if _, err := tx.ExecContext(ctx, sqlText); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("db: execute migration %s: %w", name, err)
	}

	appliedAt := time.Now().UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, insertQuery, name, appliedAt); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("db: record migration %s: %w", name, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("db: commit migration %s: %w", name, err)
	}

	return nil
}

func ensureMigrationsTable(ctx context.Context, conn *sql.DB, table string) error {
	query := fmt.Sprintf(
		"CREATE TABLE IF NOT EXISTS %s (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)",
		table,
	)
	if _, err := conn.ExecContext(ctx, query); err != nil {
		return fmt.Errorf("db: ensure migrations table %s: %w", table, err)
	}
	return nil
}

func loadAppliedSet(ctx context.Context, conn *sql.DB, table string) (map[string]bool, error) {
	rows, err := conn.QueryContext(ctx, fmt.Sprintf("SELECT version FROM %s", table))
	if err != nil {
		return nil, fmt.Errorf("db: query applied migrations from %s: %w", table, err)
	}
	defer rows.Close()

	applied := make(map[string]bool)
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return nil, fmt.Errorf("db: scan migration version: %w", err)
		}
		applied[version] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db: iterate applied migrations: %w", err)
	}

	return applied, nil
}

func listSQLFiles(migrations fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(migrations, ".")
	if err != nil {
		return nil, fmt.Errorf("db: read migrations directory: %w", err)
	}

	var files []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasSuffix(strings.ToLower(name), ".sql") {
			files = append(files, name)
		}
	}

	sort.Strings(files)
	return files, nil
}

func resolveTableName(table string) (string, error) {
	if table == "" {
		return defaultMigrationsTable, nil
	}
	if !isSafeIdentifier(table) {
		return "", fmt.Errorf("db: invalid migrations table name %q", table)
	}
	return table, nil
}

func isSafeIdentifier(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i, r := range s {
		isLetter := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_'
		isDigit := r >= '0' && r <= '9'
		if i == 0 && !isLetter {
			return false
		}
		if !isLetter && !isDigit {
			return false
		}
	}
	return true
}
