package sqliteconn

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"time"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/domonda/go-sqldb"
)

// Driver is the database/sql driver name used for SQLite connections.
const Driver = "sqlite"

// DefaultBusyTimeoutMs is the default value applied to PRAGMA busy_timeout
// when Config.Extra["busy_timeout"] is not set. SQLite's native default is 0,
// which makes any contended write fail immediately with SQLITE_BUSY — a
// footgun for the multi-process workloads that WAL mode is intended to
// support. 5 seconds matches typical recommendations for desktop/server use.
const DefaultBusyTimeoutMs = 5000

// Connect establishes a new [sqldb.Connection] using the passed config
// and zombiezen.com/go/sqlite as the underlying SQLite implementation.
func Connect(ctx context.Context, config *sqldb.Config) (sqldb.Connection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if config.Driver != Driver {
		return nil, fmt.Errorf(`invalid driver %q, expected %q`, config.Driver, Driver)
	}
	if err := config.Validate(); err != nil {
		return nil, err
	}

	// Build connection flags
	flags := sqlite.OpenReadWrite | sqlite.OpenCreate | sqlite.OpenURI
	if config.ReadOnly {
		flags = sqlite.OpenReadOnly | sqlite.OpenURI
	}

	// Open the SQLite connection
	conn, err := sqlite.OpenConn(config.Database, flags)
	if err != nil {
		return nil, fmt.Errorf("failed to open SQLite connection: %w", err)
	}

	// Enable foreign keys for SQLite (disabled by default)
	if err := sqlitex.ExecuteTransient(conn, `PRAGMA foreign_keys = ON`, nil); err != nil {
		return nil, errors.Join(fmt.Errorf("failed to enable foreign keys: %w", err), conn.Close())
	}

	// Enable WAL mode for better concurrency (unless read-only)
	if !config.ReadOnly {
		if err := sqlitex.ExecuteTransient(conn, `PRAGMA journal_mode = WAL`, nil); err != nil {
			return nil, errors.Join(fmt.Errorf("failed to enable WAL mode: %w", err), conn.Close())
		}
	}

	if config.ReadOnly {
		// Set connection to read-only mode
		if err := sqlitex.ExecuteTransient(conn, `PRAGMA query_only = ON`, nil); err != nil {
			return nil, errors.Join(fmt.Errorf("failed to set read-only mode: %w", err), conn.Close())
		}
	}

	// Set busy_timeout so that contended writes wait instead of failing
	// immediately with SQLITE_BUSY. Override via Config.Extra["busy_timeout"]
	// as a non-negative millisecond integer; 0 keeps SQLite's native
	// "fail fast" behavior.
	busyTimeoutMs := DefaultBusyTimeoutMs
	if v, ok := config.Extra["busy_timeout"]; ok {
		parsed, err := strconv.Atoi(v)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("invalid busy_timeout %q: %w", v, err), conn.Close())
		}
		if parsed < 0 {
			return nil, errors.Join(fmt.Errorf("invalid busy_timeout %d: must be >= 0", parsed), conn.Close())
		}
		busyTimeoutMs = parsed
	}
	err = sqlitex.ExecuteTransient(conn, fmt.Sprintf(`PRAGMA busy_timeout = %d`, busyTimeoutMs), nil)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("failed to set busy_timeout: %w", err), conn.Close())
	}

	return &connection{
		conn:   conn,
		config: config,
	}, nil
}

// MustConnect creates a new sqldb.Connection using the passed sqldb.Config
// and zombiezen.com/go/sqlite as the underlying implementation.
// Errors are panicked.
func MustConnect(ctx context.Context, config *sqldb.Config) sqldb.Connection {
	conn, err := Connect(ctx, config)
	if err != nil {
		panic(err)
	}
	return conn
}

type connection struct {
	QueryFormatter // SQLite specific implementation
	QueryBuilder   // SQLite UpsertQueryBuilder and ReturningQueryBuilder

	conn   *sqlite.Conn
	config *sqldb.Config
	txOpts *sql.TxOptions
	txID   uint64
}

func (c *connection) Config() *sqldb.Config {
	return c.config
}

func (c *connection) Ping(ctx context.Context, timeout time.Duration) error {
	if timeout > 0 {
		var cancel func()
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	// Simple query to verify connection is working
	return sqlitex.ExecuteTransient(c.conn, `SELECT 1`, nil)
}

func (c *connection) Stats() sql.DBStats {
	// zombiezen.com/go/sqlite doesn't provide pool statistics for single connections
	// Return minimal stats
	return sql.DBStats{
		OpenConnections: 1,
	}
}

func (c *connection) Exec(ctx context.Context, query string, args ...any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	resolved, err := resolveDriverValueArgs(args)
	if err != nil {
		return err
	}
	err = sqlitex.Execute(c.conn, query, &sqlitex.ExecOptions{
		Args: resolved,
	})
	if err != nil {
		return wrapKnownErrors(err)
	}
	return nil
}

func (c *connection) ExecRowsAffected(ctx context.Context, query string, args ...any) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	resolved, err := resolveDriverValueArgs(args)
	if err != nil {
		return 0, err
	}
	err = sqlitex.Execute(c.conn, query, &sqlitex.ExecOptions{
		Args: resolved,
	})
	if err != nil {
		return 0, wrapKnownErrors(err)
	}
	return int64(c.conn.Changes()), nil
}

func (c *connection) Query(ctx context.Context, query string, args ...any) sqldb.Rows {
	if err := ctx.Err(); err != nil {
		return sqldb.NewErrRows(err)
	}
	stmt, err := c.conn.Prepare(query)
	if err != nil {
		return sqldb.NewErrRows(wrapKnownErrors(err))
	}

	// Bind arguments
	if err := bindArgs(stmt, args); err != nil {
		return sqldb.NewErrRows(errors.Join(wrapKnownErrors(err), stmt.Finalize()))
	}

	return &rows{
		stmt:               stmt,
		conn:               c.conn,
		shouldFinalizeStmt: true, // Query() owns the statement
	}
}

func (c *connection) Prepare(ctx context.Context, query string) (sqldb.Stmt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stmt, err := c.conn.Prepare(query)
	if err != nil {
		return nil, wrapKnownErrors(err)
	}

	return &statement{
		query: query,
		stmt:  stmt,
		conn:  c.conn,
	}, nil
}

func (c *connection) Begin(ctx context.Context, id uint64, opts *sql.TxOptions) (sqldb.Connection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Start a transaction
	immediate := false
	if opts != nil && opts.Isolation >= sql.LevelReadCommitted {
		immediate = true
	}

	var err error
	if immediate {
		err = sqlitex.ExecuteTransient(c.conn, `BEGIN IMMEDIATE`, nil)
	} else {
		err = sqlitex.ExecuteTransient(c.conn, `BEGIN DEFERRED`, nil)
	}

	if err != nil {
		return nil, wrapKnownErrors(err)
	}

	return &transaction{
		parent: c,
		txOpts: opts,
		txID:   id,
	}, nil
}

func (c *connection) Commit() error {
	return sqldb.ErrNotWithinTransaction
}

func (c *connection) Rollback() error {
	return sqldb.ErrNotWithinTransaction
}

func (c *connection) Transaction() sqldb.TransactionState {
	return sqldb.TransactionState{
		Opts: c.txOpts,
		ID:   c.txID,
	}
}

func (c *connection) DefaultIsolationLevel() sql.IsolationLevel {
	return sql.LevelSerializable
}

func (c *connection) Close() error {
	return c.conn.Close()
}

// bindArgs binds arguments to a prepared statement
func bindArgs(stmt *sqlite.Stmt, args []any) error {
	for i, arg := range args {
		pos := i + 1 // SQLite parameters are 1-indexed

		switch v := arg.(type) {
		case nil:
			stmt.BindNull(pos)
		case int:
			stmt.BindInt64(pos, int64(v))
		case int8:
			stmt.BindInt64(pos, int64(v))
		case int16:
			stmt.BindInt64(pos, int64(v))
		case int32:
			stmt.BindInt64(pos, int64(v))
		case int64:
			stmt.BindInt64(pos, v)
		case uint:
			if v > math.MaxInt64 {
				return fmt.Errorf("integer overflow: uint value %d exceeds int64 range at position %d", v, pos)
			}
			stmt.BindInt64(pos, int64(v))
		case uint8:
			stmt.BindInt64(pos, int64(v))
		case uint16:
			stmt.BindInt64(pos, int64(v))
		case uint32:
			stmt.BindInt64(pos, int64(v))
		case uint64:
			if v > math.MaxInt64 {
				return fmt.Errorf("integer overflow: uint64 value %d exceeds int64 range at position %d", v, pos)
			}
			stmt.BindInt64(pos, int64(v))
		case float32:
			stmt.BindFloat(pos, float64(v))
		case float64:
			stmt.BindFloat(pos, v)
		case bool:
			if v {
				stmt.BindInt64(pos, 1)
			} else {
				stmt.BindInt64(pos, 0)
			}
		case string:
			stmt.BindText(pos, v)
		case []byte:
			stmt.BindBytes(pos, v)
		case driver.Valuer:
			val, err := callValuerValue(v)
			if err != nil {
				return fmt.Errorf("driver.Valuer error at position %d: %w", pos, err)
			}
			if err := bindDriverValue(stmt, pos, val); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported argument type at position %d: %T", pos, arg)
		}
	}
	return nil
}

var valuerReflectType = reflect.TypeFor[driver.Valuer]()

// callValuerValue invokes v.Value() safely, returning (nil, nil) for a typed-nil
// pointer to a value-receiver driver.Valuer (matching database/sql/driver.callValuerValue).
func callValuerValue(v driver.Valuer) (driver.Value, error) {
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Pointer && rv.IsNil() && rv.Type().Elem().Implements(valuerReflectType) {
		return nil, nil
	}
	return v.Value()
}

// resolveDriverValueArgs resolves any driver.Valuer arguments to their
// underlying driver.Value so they can be passed to sqlitex.Execute.
func resolveDriverValueArgs(args []any) ([]any, error) {
	resolved := make([]any, len(args))
	for i, arg := range args {
		if valuer, ok := arg.(driver.Valuer); ok {
			val, err := callValuerValue(valuer)
			if err != nil {
				return nil, fmt.Errorf("driver.Valuer error at position %d: %w", i+1, err)
			}
			resolved[i] = val
		} else {
			resolved[i] = arg
		}
	}
	return resolved, nil
}

// bindDriverValue binds a driver.Value to a prepared statement position.
func bindDriverValue(stmt *sqlite.Stmt, pos int, val driver.Value) error {
	switch v := val.(type) {
	case nil:
		stmt.BindNull(pos)
	case int64:
		stmt.BindInt64(pos, v)
	case float64:
		stmt.BindFloat(pos, v)
	case bool:
		if v {
			stmt.BindInt64(pos, 1)
		} else {
			stmt.BindInt64(pos, 0)
		}
	case string:
		stmt.BindText(pos, v)
	case []byte:
		stmt.BindBytes(pos, v)
	case time.Time:
		stmt.BindText(pos, v.Format(time.RFC3339Nano))
	default:
		return fmt.Errorf("unsupported driver.Value type at position %d: %T", pos, val)
	}
	return nil
}
