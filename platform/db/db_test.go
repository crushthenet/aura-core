package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

// fakeDBState is an in-memory database/sql/driver backing store so tests can verify
// Open, Migrate, transactions, rollbacks, and dialect placeholders with zero external drivers.
type fakeDBState struct {
	mu           sync.Mutex
	pingErr      error
	failOnSQLSub string
	executed     []string
	insertSQLs   []string
	applied      map[string]string
	commits      int
	rollbacks    int
}

func newFakeDBState() *fakeDBState {
	return &fakeDBState{
		applied: make(map[string]string),
	}
}

type fakeDriver struct {
	mu     sync.Mutex
	states map[string]*fakeDBState
}

var testDriver = &fakeDriver{states: make(map[string]*fakeDBState)}

func init() {
	sql.Register("aurafake", testDriver)
}

func registerFakeDB(t *testing.T, state *fakeDBState) string {
	t.Helper()
	dsn := fmt.Sprintf("fake-%s-%d", t.Name(), time.Now().UnixNano())
	testDriver.mu.Lock()
	testDriver.states[dsn] = state
	testDriver.mu.Unlock()
	t.Cleanup(func() {
		testDriver.mu.Lock()
		delete(testDriver.states, dsn)
		testDriver.mu.Unlock()
	})
	return dsn
}

func (d *fakeDriver) Open(name string) (driver.Conn, error) {
	d.mu.Lock()
	state, ok := d.states[name]
	d.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown fake dsn %q", name)
	}
	return &fakeConn{state: state}, nil
}

type fakeConn struct {
	state     *fakeDBState
	inTx      bool
	txExec    []string
	txInserts []string
	txApplied map[string]string
}

func (c *fakeConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare not implemented")
}

func (c *fakeConn) Close() error { return nil }

func (c *fakeConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *fakeConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	c.inTx = true
	c.txExec = nil
	c.txInserts = nil
	c.txApplied = make(map[string]string)
	return &fakeTx{conn: c}, nil
}

func (c *fakeConn) Ping(context.Context) error {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	return c.state.pingErr
}

func (c *fakeConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.state.mu.Lock()
	failSub := c.state.failOnSQLSub
	c.state.mu.Unlock()

	if failSub != "" && strings.Contains(query, failSub) {
		return nil, errors.New("simulated SQL execution error")
	}

	trimmed := strings.TrimSpace(query)
	if strings.HasPrefix(strings.ToUpper(trimmed), "INSERT INTO ") {
		if len(args) != 2 {
			return nil, fmt.Errorf("expected 2 args for migration insert, got %d", len(args))
		}
		version, _ := args[0].Value.(string)
		appliedAt, _ := args[1].Value.(string)
		if c.inTx {
			c.txInserts = append(c.txInserts, trimmed)
			c.txApplied[version] = appliedAt
		} else {
			c.state.mu.Lock()
			c.state.insertSQLs = append(c.state.insertSQLs, trimmed)
			c.state.applied[version] = appliedAt
			c.state.mu.Unlock()
		}
		return driver.RowsAffected(1), nil
	}

	if c.inTx {
		c.txExec = append(c.txExec, trimmed)
	} else {
		c.state.mu.Lock()
		c.state.executed = append(c.state.executed, trimmed)
		c.state.mu.Unlock()
	}
	return driver.RowsAffected(0), nil
}

func (c *fakeConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(query)), "SELECT VERSION FROM ") {
		c.state.mu.Lock()
		versions := make([]string, 0, len(c.state.applied))
		for v := range c.state.applied {
			versions = append(versions, v)
		}
		c.state.mu.Unlock()
		return &fakeRows{versions: versions}, nil
	}
	return nil, fmt.Errorf("unexpected query: %s", query)
}

type fakeTx struct {
	conn *fakeConn
}

func (tx *fakeTx) Commit() error {
	c := tx.conn
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	c.state.executed = append(c.state.executed, c.txExec...)
	c.state.insertSQLs = append(c.state.insertSQLs, c.txInserts...)
	for k, v := range c.txApplied {
		c.state.applied[k] = v
	}
	c.state.commits++
	c.inTx = false
	return nil
}

func (tx *fakeTx) Rollback() error {
	c := tx.conn
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	c.state.rollbacks++
	c.inTx = false
	c.txExec = nil
	c.txInserts = nil
	c.txApplied = nil
	return nil
}

type fakeRows struct {
	versions []string
	idx      int
}

func (r *fakeRows) Columns() []string { return []string{"version"} }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.versions) {
		return io.EOF
	}
	dest[0] = r.versions[r.idx]
	r.idx++
	return nil
}

func TestOpenValidationAndConnectivity(t *testing.T) {
	ctx := context.Background()

	if _, err := Open(ctx, Config{DSN: "x"}); err == nil {
		t.Fatal("expected error when Driver is empty")
	}
	if _, err := Open(ctx, Config{Driver: "aurafake"}); err == nil {
		t.Fatal("expected error when DSN is empty")
	}

	failState := newFakeDBState()
	failState.pingErr = errors.New("connection refused")
	failDSN := registerFakeDB(t, failState)
	if _, err := Open(ctx, Config{Driver: "aurafake", DSN: failDSN}); err == nil {
		t.Fatal("expected error when Ping fails")
	}

	okState := newFakeDBState()
	okDSN := registerFakeDB(t, okState)
	conn, err := Open(ctx, Config{
		Driver:          "aurafake",
		DSN:             okDSN,
		MaxOpenConns:    10,
		MaxIdleConns:    5,
		ConnMaxLifetime: time.Minute,
		ConnMaxIdleTime: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("Open returned unexpected error: %v", err)
	}
	defer conn.Close()
}

func TestMigrateOrderingIdempotencyAndFiltering(t *testing.T) {
	ctx := context.Background()
	state := newFakeDBState()
	dsn := registerFakeDB(t, state)

	conn, err := Open(ctx, Config{Driver: "aurafake", DSN: dsn})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer conn.Close()

	migrations := fstest.MapFS{
		"002_create_posts.sql": {Data: []byte("CREATE TABLE posts (id INT);")},
		"001_create_users.sql": {Data: []byte("CREATE TABLE users (id INT);")},
		"README.md":            {Data: []byte("# ignore me")},
		"nested/003_skip.sql":  {Data: []byte("CREATE TABLE ignored (id INT);")},
	}

	applied, err := Migrate(ctx, conn, migrations, MigrateOptions{})
	if err != nil {
		t.Fatalf("first Migrate: %v", err)
	}

	want := []string{"001_create_users.sql", "002_create_posts.sql"}
	if !reflect.DeepEqual(applied, want) {
		t.Fatalf("first Migrate applied = %v, want %v", applied, want)
	}

	// Second run must be a no-op.
	appliedAgain, err := Migrate(ctx, conn, migrations, MigrateOptions{})
	if err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	if len(appliedAgain) != 0 {
		t.Fatalf("expected 0 migrations on re-run, got %v", appliedAgain)
	}

	// Adding a third migration applies only the new one.
	migrations["003_add_index.sql"] = &fstest.MapFile{Data: []byte("CREATE INDEX idx_users ON users(id);")}
	appliedThird, err := Migrate(ctx, conn, migrations, MigrateOptions{})
	if err != nil {
		t.Fatalf("third Migrate: %v", err)
	}
	if !reflect.DeepEqual(appliedThird, []string{"003_add_index.sql"}) {
		t.Fatalf("third Migrate applied = %v, want [003_add_index.sql]", appliedThird)
	}

	allApplied, err := AppliedMigrations(ctx, conn, "")
	if err != nil {
		t.Fatalf("AppliedMigrations: %v", err)
	}
	wantAll := []string{"001_create_users.sql", "002_create_posts.sql", "003_add_index.sql"}
	if !reflect.DeepEqual(allApplied, wantAll) {
		t.Fatalf("AppliedMigrations = %v, want %v", allApplied, wantAll)
	}
}

func TestMigrateDialectsAndCustomTable(t *testing.T) {
	ctx := context.Background()
	state := newFakeDBState()
	dsn := registerFakeDB(t, state)

	conn, err := Open(ctx, Config{Driver: "aurafake", DSN: dsn})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer conn.Close()

	migrations := fstest.MapFS{
		"001_init.sql": {Data: []byte("CREATE TABLE items (id INT);")},
	}

	_, err = Migrate(ctx, conn, migrations, MigrateOptions{
		Table:   "custom_migrations",
		Dialect: DialectDollar,
	})
	if err != nil {
		t.Fatalf("Migrate with DialectDollar: %v", err)
	}

	if len(state.insertSQLs) != 1 {
		t.Fatalf("expected 1 insert SQL, got %d", len(state.insertSQLs))
	}
	wantInsert := "INSERT INTO custom_migrations (version, applied_at) VALUES ($1, $2)"
	if state.insertSQLs[0] != wantInsert {
		t.Errorf("insert SQL = %q, want %q", state.insertSQLs[0], wantInsert)
	}
}

func TestMigrateRollsBackOnError(t *testing.T) {
	ctx := context.Background()
	state := newFakeDBState()
	state.failOnSQLSub = "BROKEN_SQL"
	dsn := registerFakeDB(t, state)

	conn, err := Open(ctx, Config{Driver: "aurafake", DSN: dsn})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer conn.Close()

	migrations := fstest.MapFS{
		"001_ok.sql":     {Data: []byte("CREATE TABLE ok (id INT);")},
		"002_broken.sql": {Data: []byte("BROKEN_SQL;")},
		"003_after.sql":  {Data: []byte("CREATE TABLE after (id INT);")},
	}

	applied, err := Migrate(ctx, conn, migrations, MigrateOptions{})
	if err == nil {
		t.Fatal("expected error from broken migration, got nil")
	}

	if !reflect.DeepEqual(applied, []string{"001_ok.sql"}) {
		t.Errorf("expected only 001_ok.sql applied before failure, got %v", applied)
	}
	if state.commits != 1 || state.rollbacks != 1 {
		t.Errorf("expected 1 commit and 1 rollback, got commits=%d rollbacks=%d", state.commits, state.rollbacks)
	}
	if _, recorded := state.applied["002_broken.sql"]; recorded {
		t.Error("failed migration should not be recorded as applied")
	}
}

func TestMigrateRejectsInvalidInputs(t *testing.T) {
	ctx := context.Background()
	state := newFakeDBState()
	dsn := registerFakeDB(t, state)

	conn, err := Open(ctx, Config{Driver: "aurafake", DSN: dsn})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer conn.Close()

	if _, err := Migrate(ctx, conn, fstest.MapFS{}, MigrateOptions{Table: "bad; DROP TABLE users"}); err == nil {
		t.Error("expected error for invalid table name")
	}

	if _, err := Migrate(ctx, conn, fstest.MapFS{}, MigrateOptions{Dialect: "oracle"}); err == nil {
		t.Error("expected error for unsupported dialect")
	}

	emptyFS := fstest.MapFS{
		"001_empty.sql": {Data: []byte("   \n\t ")},
	}
	if _, err := Migrate(ctx, conn, emptyFS, MigrateOptions{}); err == nil {
		t.Error("expected error for empty migration file")
	}
}
