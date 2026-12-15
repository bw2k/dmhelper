package dmh

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"
)

// fakeDriver is an in-memory database/sql driver used to test the connector
// assembly of openPool/connOpen without a database server. It records how many
// physical connections were created, which SQL statements were executed, and how
// many were closed.
type fakeDriver struct {
	mu       sync.Mutex
	connects int
	execs    []string
	closed   int
	failExec bool
}

var fakeDriverSeq atomic.Int64

// registerFakeDriver registers a uniquely named fake driver that lives for the
// rest of the test run.
func registerFakeDriver(t *testing.T, failExec bool) (string, *fakeDriver) {
	t.Helper()
	d := &fakeDriver{failExec: failExec}
	name := fmt.Sprintf("dmh-fake-%d", fakeDriverSeq.Add(1))
	sql.Register(name, d)
	return name, d
}

func (d *fakeDriver) Open(string) (driver.Conn, error) {
	return d.connect()
}

func (d *fakeDriver) OpenConnector(string) (driver.Connector, error) {
	return &fakeConnector{driver: d}, nil
}

func (d *fakeDriver) connect() (driver.Conn, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.connects++
	return &fakeConn{driver: d}, nil
}

func (d *fakeDriver) snapshot() (connects int, execs []string, closed int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.connects, append([]string(nil), d.execs...), d.closed
}

type fakeConnector struct {
	driver *fakeDriver
}

func (c *fakeConnector) Connect(context.Context) (driver.Conn, error) {
	return c.driver.connect()
}

func (c *fakeConnector) Driver() driver.Driver {
	return c.driver
}

type fakeConn struct {
	driver *fakeDriver
	closed bool
	mu     sync.Mutex
}

func (c *fakeConn) Prepare(query string) (driver.Stmt, error) {
	return &fakeStmt{conn: c, query: query}, nil
}

func (c *fakeConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	c.driver.mu.Lock()
	c.driver.closed++
	c.driver.mu.Unlock()
	return nil
}

func (c *fakeConn) Begin() (driver.Tx, error) {
	return nil, errors.New("transactions not supported by fake driver")
}

func (c *fakeConn) ExecContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	c.driver.mu.Lock()
	defer c.driver.mu.Unlock()
	c.driver.execs = append(c.driver.execs, query)
	if c.driver.failExec {
		return nil, errors.New("fake exec failure")
	}
	return driver.RowsAffected(0), nil
}

type fakeStmt struct {
	conn  *fakeConn
	query string
}

func (s *fakeStmt) Close() error  { return nil }
func (s *fakeStmt) NumInput() int { return -1 }

func (s *fakeStmt) Exec([]driver.Value) (driver.Result, error) {
	s.conn.driver.mu.Lock()
	defer s.conn.driver.mu.Unlock()
	s.conn.driver.execs = append(s.conn.driver.execs, s.query)
	if s.conn.driver.failExec {
		return nil, errors.New("fake exec failure")
	}
	return driver.RowsAffected(0), nil
}

func (s *fakeStmt) Query([]driver.Value) (driver.Rows, error) {
	return nil, errors.New("queries not supported by fake driver")
}

func newSchemaTestInfo(schema string) *DMConnInfo {
	return &DMConnInfo{
		Username:  "SYSDBA",
		Password:  "SYSDBA",
		Addresses: parseTestAddresses("127.0.0.1"),
		Port:      5236,
		Schema:    schema,
	}
}

func TestOpenPoolSetsSchemaPerConnection(t *testing.T) {
	name, fake := registerFakeDriver(t, false)
	db, err := openPool(name, "ignored", "MY.SCHEMA")
	if err != nil {
		t.Fatalf("openPool() error = %v, want nil", err)
	}
	defer func() { _ = db.Close() }()

	const wantSQL = `SET SCHEMA "MY.SCHEMA"`

	// openPool pings once, so the first connection has already executed SET SCHEMA
	connects, execs, _ := fake.snapshot()
	if connects != 1 || len(execs) != 1 || execs[0] != wantSQL {
		t.Fatalf("after openPool: connects = %d, execs = %v; want 1 and [%q]", connects, execs, wantSQL)
	}

	// Reusing a pooled connection must not execute SET SCHEMA again
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatalf("db.Conn() error = %v", err)
	}
	if err := conn.Close(); err != nil {
		t.Fatalf("conn.Close() error = %v", err)
	}
	connects, execs, _ = fake.snapshot()
	if connects != 1 || len(execs) != 1 {
		t.Fatalf("after pool reuse: connects = %d, execs = %v; want 1 and 1 exec", connects, execs)
	}

	// The second concurrent connection is a new physical connection and must execute
	// SET SCHEMA again
	db.SetMaxOpenConns(2)
	first, err := db.Conn(context.Background())
	if err != nil {
		t.Fatalf("db.Conn() error = %v", err)
	}
	second, err := db.Conn(context.Background())
	if err != nil {
		t.Fatalf("db.Conn() error = %v", err)
	}
	_ = first.Close()
	_ = second.Close()

	connects, execs, _ = fake.snapshot()
	if connects != 2 || len(execs) != 2 {
		t.Fatalf("after second connection: connects = %d, execs = %v; want 2 and 2 execs", connects, execs)
	}
	for _, q := range execs {
		if q != wantSQL {
			t.Fatalf("executed %q, want %q", q, wantSQL)
		}
	}
}

func TestOpenPoolSchemaExecFailure(t *testing.T) {
	name, fake := registerFakeDriver(t, true)
	db, err := openPool(name, "ignored", "MY.SCHEMA")
	if err == nil {
		t.Fatal("openPool() error = nil, want SET SCHEMA failure")
	}
	if db != nil {
		t.Fatalf("openPool() db = %v, want nil", db)
	}
	if _, _, closed := fake.snapshot(); closed != 1 {
		t.Fatalf("closed connections = %d, want 1", closed)
	}
}

func TestConnOpenSchemaConnector(t *testing.T) {
	name, fake := registerFakeDriver(t, false)
	db, err := connOpen(newSchemaTestInfo("MY.SCHEMA"), name, &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("connOpen() error = %v, want nil", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB() error = %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	const wantSQL = `SET SCHEMA "MY.SCHEMA"`
	if _, execs, _ := fake.snapshot(); len(execs) != 1 || execs[0] != wantSQL {
		t.Fatalf("execs = %v, want [%q] (openPool fail-fast ping)", execs, wantSQL)
	}

	// Two concurrent connections force a second physical connection, and both must
	// set the schema
	sqlDB.SetMaxOpenConns(2)
	first, err := sqlDB.Conn(context.Background())
	if err != nil {
		t.Fatalf("sqlDB.Conn() error = %v", err)
	}
	second, err := sqlDB.Conn(context.Background())
	if err != nil {
		t.Fatalf("sqlDB.Conn() error = %v", err)
	}
	_ = first.Close()
	_ = second.Close()

	if _, execs, _ := fake.snapshot(); len(execs) != 2 {
		t.Fatalf("execs = %v, want 2 SET SCHEMA statements", execs)
	}
}

func TestConnOpenPlainSchemaSkipsConnector(t *testing.T) {
	name, fake := registerFakeDriver(t, false)
	db, err := connOpen(newSchemaTestInfo("TEST"), name, &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("connOpen() error = %v, want nil", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB() error = %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	// A plain schema is set via the driver DSN property: it neither connects early
	// nor executes SET SCHEMA
	if connects, execs, _ := fake.snapshot(); connects != 0 || len(execs) != 0 {
		t.Fatalf("connects = %d, execs = %v; want 0 and none", connects, execs)
	}
}

func TestExecSetSchemaFallbacks(t *testing.T) {
	const wantSQL = `SET SCHEMA "MY.SCHEMA"`

	t.Run("Execer (no context)", func(t *testing.T) {
		rec := &execRecorder{}
		if err := execSetSchema(context.Background(), &legacyExecConn{rec: rec}, "MY.SCHEMA"); err != nil {
			t.Fatalf("execSetSchema() error = %v", err)
		}
		if got := rec.snapshot(); len(got) != 1 || got[0] != wantSQL {
			t.Fatalf("execs = %v, want [%q]", got, wantSQL)
		}
	})

	t.Run("prepared statement", func(t *testing.T) {
		rec := &execRecorder{}
		if err := execSetSchema(context.Background(), &preparerOnlyConn{rec: rec}, "MY.SCHEMA"); err != nil {
			t.Fatalf("execSetSchema() error = %v", err)
		}
		if got := rec.snapshot(); len(got) != 1 || got[0] != wantSQL {
			t.Fatalf("execs = %v, want [%q]", got, wantSQL)
		}
	})
}

type execRecorder struct {
	mu    sync.Mutex
	execs []string
}

func (r *execRecorder) record(q string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.execs = append(r.execs, q)
}

func (r *execRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.execs...)
}

// legacyExecConn implements only driver.Conn and driver.Execer (no context
// variant), used to test the legacy execer fallback.
type legacyExecConn struct{ rec *execRecorder }

func (c *legacyExecConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected Prepare call")
}
func (c *legacyExecConn) Close() error              { return nil }
func (c *legacyExecConn) Begin() (driver.Tx, error) { return nil, errors.New("unused") }
func (c *legacyExecConn) Exec(q string, _ []driver.Value) (driver.Result, error) {
	c.rec.record(q)
	return driver.RowsAffected(0), nil
}

// preparerOnlyConn implements only driver.ConnPrepareContext, used to test the
// prepared statement fallback.
type preparerOnlyConn struct{ rec *execRecorder }

func (c *preparerOnlyConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("unexpected legacy Prepare call")
}
func (c *preparerOnlyConn) Close() error              { return nil }
func (c *preparerOnlyConn) Begin() (driver.Tx, error) { return nil, errors.New("unused") }
func (c *preparerOnlyConn) PrepareContext(context.Context, string) (driver.Stmt, error) {
	return &recordingStmt{rec: c.rec}, nil
}

type recordingStmt struct{ rec *execRecorder }

func (s *recordingStmt) Close() error  { return nil }
func (s *recordingStmt) NumInput() int { return -1 }
func (s *recordingStmt) Exec([]driver.Value) (driver.Result, error) {
	return nil, errors.New("unexpected legacy Stmt.Exec call")
}
func (s *recordingStmt) Query([]driver.Value) (driver.Rows, error) {
	return nil, errors.New("unused")
}
func (s *recordingStmt) ExecContext(_ context.Context, _ []driver.NamedValue) (driver.Result, error) {
	s.rec.record(`SET SCHEMA "MY.SCHEMA"`)
	return driver.RowsAffected(0), nil
}
