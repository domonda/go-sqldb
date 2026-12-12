package sqliteconn

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/domonda/go-sqldb"
)

func TestConnect(t *testing.T) {
	t.Run("successful connection", func(t *testing.T) {
		config := &sqldb.Config{
			Driver:   "sqlite",
			Host:     "localhost",
			Database: ":memory:",
		}

		conn, err := Connect(t.Context(), config)
		require.NoError(t, err)
		require.NotNil(t, conn)
		t.Cleanup(func() { conn.Close() })

		// Verify connection is working
		err = conn.Ping(t.Context(), time.Second)
		assert.NoError(t, err)
	})

	t.Run("invalid driver", func(t *testing.T) {
		config := &sqldb.Config{
			Driver:   "postgres",
			Host:     "localhost",
			Database: ":memory:",
		}

		conn, err := Connect(t.Context(), config)
		assert.Error(t, err)
		assert.Nil(t, conn)
		assert.Contains(t, err.Error(), "invalid driver")
	})

	t.Run("read-only mode", func(t *testing.T) {
		config := &sqldb.Config{
			Driver:   "sqlite",
			Host:     "localhost",
			Database: ":memory:",
			ReadOnly: true,
		}

		conn, err := Connect(t.Context(), config)
		require.NoError(t, err)
		require.NotNil(t, conn)
		t.Cleanup(func() { conn.Close() })
	})

	t.Run("busy_timeout default applied", func(t *testing.T) {
		config := &sqldb.Config{
			Driver:   "sqlite",
			Host:     "localhost",
			Database: ":memory:",
		}
		conn, err := Connect(t.Context(), config)
		require.NoError(t, err)
		t.Cleanup(func() { conn.Close() })

		assert.Equal(t, int64(DefaultBusyTimeoutMs), readBusyTimeout(t, conn))
	})

	t.Run("busy_timeout override via Extra", func(t *testing.T) {
		config := &sqldb.Config{
			Driver:   "sqlite",
			Host:     "localhost",
			Database: ":memory:",
			Extra:    map[string]string{"busy_timeout": "1234"},
		}
		conn, err := Connect(t.Context(), config)
		require.NoError(t, err)
		t.Cleanup(func() { conn.Close() })

		assert.Equal(t, int64(1234), readBusyTimeout(t, conn))
	})

	t.Run("busy_timeout zero accepted", func(t *testing.T) {
		config := &sqldb.Config{
			Driver:   "sqlite",
			Host:     "localhost",
			Database: ":memory:",
			Extra:    map[string]string{"busy_timeout": "0"},
		}
		conn, err := Connect(t.Context(), config)
		require.NoError(t, err)
		t.Cleanup(func() { conn.Close() })

		assert.Equal(t, int64(0), readBusyTimeout(t, conn))
	})

	t.Run("busy_timeout negative rejected", func(t *testing.T) {
		config := &sqldb.Config{
			Driver:   "sqlite",
			Host:     "localhost",
			Database: ":memory:",
			Extra:    map[string]string{"busy_timeout": "-1"},
		}
		conn, err := Connect(t.Context(), config)
		assert.Error(t, err)
		assert.Nil(t, conn)
		assert.Contains(t, err.Error(), "busy_timeout")
	})

	t.Run("busy_timeout non-numeric rejected", func(t *testing.T) {
		config := &sqldb.Config{
			Driver:   "sqlite",
			Host:     "localhost",
			Database: ":memory:",
			Extra:    map[string]string{"busy_timeout": "5s"},
		}
		conn, err := Connect(t.Context(), config)
		assert.Error(t, err)
		assert.Nil(t, conn)
		assert.Contains(t, err.Error(), "busy_timeout")
	})

	t.Run("busy_timeout default applied in read-only mode", func(t *testing.T) {
		config := &sqldb.Config{
			Driver:   "sqlite",
			Host:     "localhost",
			Database: ":memory:",
			ReadOnly: true,
		}
		conn, err := Connect(t.Context(), config)
		require.NoError(t, err)
		t.Cleanup(func() { conn.Close() })

		assert.Equal(t, int64(DefaultBusyTimeoutMs), readBusyTimeout(t, conn))
	})
}

func TestMustConnect(t *testing.T) {

	t.Run("successful connection", func(t *testing.T) {
		config := &sqldb.Config{
			Driver:   "sqlite",
			Host:     "localhost",
			Database: ":memory:",
		}

		conn := MustConnect(t.Context(), config)
		require.NotNil(t, conn)
		t.Cleanup(func() { conn.Close() })
	})

	t.Run("panic on error", func(t *testing.T) {
		config := &sqldb.Config{
			Driver:   "invalid",
			Host:     "localhost",
			Database: ":memory:",
		}

		assert.Panics(t, func() {
			MustConnect(t.Context(), config)
		})
	})
}

func TestConnection_ConstraintViolations(t *testing.T) {
	conn := testConnection(t)
	t.Cleanup(func() { conn.Close() })

	err := conn.Exec(t.Context(), `
		CREATE TABLE users (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			email TEXT UNIQUE
		)
	`)
	require.NoError(t, err)

	t.Run("unique violation", func(t *testing.T) {
		err := conn.Exec(t.Context(), `INSERT INTO users (id, name, email) VALUES (?, ?, ?)`, 1, "Alice", "alice@example.com")
		require.NoError(t, err)

		err = conn.Exec(t.Context(), `INSERT INTO users (id, name, email) VALUES (?, ?, ?)`, 2, "Bob", "alice@example.com")
		assert.Error(t, err)
		assert.True(t, IsUniqueViolation(err))
	})

	t.Run("not null violation", func(t *testing.T) {
		err := conn.Exec(t.Context(), `INSERT INTO users (id, name) VALUES (?, ?)`, 3, nil)
		assert.Error(t, err)
		assert.True(t, IsNotNullViolation(err))
	})
}

func TestConnection_ForeignKeys(t *testing.T) {
	conn := testConnection(t)
	t.Cleanup(func() { conn.Close() })

	err := conn.Exec(t.Context(), `CREATE TABLE parent (id INTEGER PRIMARY KEY)`)
	require.NoError(t, err)

	err = conn.Exec(t.Context(), `
		CREATE TABLE child (
			id INTEGER PRIMARY KEY,
			parent_id INTEGER NOT NULL,
			FOREIGN KEY (parent_id) REFERENCES parent(id)
		)
	`)
	require.NoError(t, err)

	t.Run("foreign key constraint enforced", func(t *testing.T) {
		err := conn.Exec(t.Context(), `INSERT INTO child (id, parent_id) VALUES (?, ?)`, 1, 999)
		assert.Error(t, err)
		assert.True(t, IsForeignKeyViolation(err))
	})

	t.Run("foreign key constraint satisfied", func(t *testing.T) {
		err := conn.Exec(t.Context(), `INSERT INTO parent (id) VALUES (?)`, 1)
		require.NoError(t, err)

		err = conn.Exec(t.Context(), `INSERT INTO child (id, parent_id) VALUES (?, ?)`, 1, 1)
		assert.NoError(t, err)
	})
}

func TestConnection_CheckConstraint(t *testing.T) {
	conn := testConnection(t)
	t.Cleanup(func() { conn.Close() })

	err := conn.Exec(t.Context(), `
		CREATE TABLE products (
			id INTEGER PRIMARY KEY,
			price REAL CHECK(price > 0)
		)
	`)
	require.NoError(t, err)

	t.Run("check constraint violated", func(t *testing.T) {
		err := conn.Exec(t.Context(), `INSERT INTO products (id, price) VALUES (?, ?)`, 1, -10.0)
		assert.Error(t, err)
		assert.True(t, IsCheckViolation(err))
	})

	t.Run("check constraint satisfied", func(t *testing.T) {
		err := conn.Exec(t.Context(), `INSERT INTO products (id, price) VALUES (?, ?)`, 2, 10.0)
		assert.NoError(t, err)
	})
}

func TestConnection_ContextCancellation(t *testing.T) {
	conn := testConnection(t)
	t.Cleanup(func() { conn.Close() })
	setupTestTable(t, conn)

	t.Run("cancelled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel() // Cancel immediately

		err := conn.Exec(ctx, `INSERT INTO users (name, email) VALUES (?, ?)`, "Test", "test@example.com")
		// SQLite operations are very fast and might complete before context cancellation is detected
		if err != nil {
			t.Logf("Got error with cancelled context: %v", err)
		}
	})

	t.Run("timeout context", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 1*time.Nanosecond)
		defer cancel()
		time.Sleep(10 * time.Millisecond) // Ensure timeout

		err := conn.Exec(ctx, `INSERT INTO users (name, email) VALUES (?, ?)`, "Test", "test@example.com")
		if err != nil {
			t.Logf("Got error with timeout context: %v", err)
		}
	})
}

// customTextType is a test type implementing driver.Valuer and sql.Scanner
// for testing custom type support in bindArgs and scanColumn.
type customTextType struct {
	data string
}

func (c customTextType) Value() (driver.Value, error) {
	if c.data == "" {
		return nil, nil
	}
	return c.data, nil
}

func (c *customTextType) Scan(src any) error {
	if src == nil {
		c.data = ""
		return nil
	}
	switch v := src.(type) {
	case string:
		c.data = v
	case []byte:
		c.data = string(v)
	default:
		return fmt.Errorf("customTextType.Scan: unsupported type %T", src)
	}
	return nil
}

func TestDriverValuerAndSQLScanner(t *testing.T) {
	conn := testConnection(t)
	t.Cleanup(func() { conn.Close() })

	err := conn.Exec(t.Context(), `
		CREATE TABLE custom_types (
			id INTEGER PRIMARY KEY,
			val TEXT
		)
	`)
	require.NoError(t, err)

	t.Run("insert and query custom type", func(t *testing.T) {
		input := customTextType{data: "hello world"}
		err := conn.Exec(t.Context(), `INSERT INTO custom_types (id, val) VALUES (?, ?)`, 1, input)
		require.NoError(t, err)

		rows := conn.Query(t.Context(), `SELECT val FROM custom_types WHERE id = ?`, 1)
		t.Cleanup(func() { rows.Close() })

		require.True(t, rows.Next())
		var output customTextType
		err = rows.Scan(&output)
		require.NoError(t, err)
		assert.Equal(t, "hello world", output.data)
	})

	t.Run("insert nil via Valuer", func(t *testing.T) {
		input := customTextType{data: ""}
		err := conn.Exec(t.Context(), `INSERT INTO custom_types (id, val) VALUES (?, ?)`, 2, input)
		require.NoError(t, err)

		rows := conn.Query(t.Context(), `SELECT val FROM custom_types WHERE id = ?`, 2)
		t.Cleanup(func() { rows.Close() })

		require.True(t, rows.Next())
		var output customTextType
		err = rows.Scan(&output)
		require.NoError(t, err)
		assert.Equal(t, "", output.data)
	})

	t.Run("multi-argument query with Valuer before remaining args", func(t *testing.T) {
		c := testConnection(t)
		t.Cleanup(func() { c.Close() })

		err := c.Exec(t.Context(),
			/*sql*/ `CREATE TABLE multi_valuer (
				id   INTEGER PRIMARY KEY,
				a    TEXT,
				b    TEXT,
				code INTEGER
			)`,
		)
		require.NoError(t, err)

		err = c.Exec(t.Context(),
			/*sql*/ `INSERT INTO multi_valuer (id, a, b, code) VALUES (?, ?, ?, ?)`,
			1, "alpha", "beta", 42,
		)
		require.NoError(t, err)
		err = c.Exec(t.Context(),
			/*sql*/ `INSERT INTO multi_valuer (id, a, b, code) VALUES (?, ?, ?, ?)`,
			2, "alpha", "gamma", 99,
		)
		require.NoError(t, err)

		// Valuer at position 1 followed by plain args and another Valuer.
		rows := c.Query(t.Context(),
			/*sql*/ `SELECT id, a, b, code FROM multi_valuer WHERE a = ? AND b = ? AND code = ?`,
			customTextType{data: "alpha"},
			customTextType{data: "gamma"},
			99,
		)
		t.Cleanup(func() { rows.Close() })

		require.True(t, rows.Next(), "expected matching row when Valuer precedes remaining args")
		var (
			id   int
			a, b customTextType
			code int
		)
		require.NoError(t, rows.Scan(&id, &a, &b, &code))
		assert.Equal(t, 2, id)
		assert.Equal(t, "alpha", a.data)
		assert.Equal(t, "gamma", b.data)
		assert.Equal(t, 99, code)
		assert.False(t, rows.Next())
		require.NoError(t, rows.Err())
	})

	t.Run("nil Valuer followed by non-nil argument in Query", func(t *testing.T) {
		c := testConnection(t)
		t.Cleanup(func() { c.Close() })

		rows := c.Query(t.Context(),
			/*sql*/ `SELECT ? IS NULL, ?`,
			customTextType{data: ""},
			"after-nil",
		)
		t.Cleanup(func() { rows.Close() })

		require.True(t, rows.Next())
		var isNull bool
		var trailing string
		require.NoError(t, rows.Scan(&isNull, &trailing))
		assert.True(t, isNull)
		assert.Equal(t, "after-nil", trailing)
	})

	t.Run("typed-nil pointer to value-receiver Valuer binds NULL", func(t *testing.T) {
		c := testConnection(t)
		t.Cleanup(func() { c.Close() })

		var nilNullStr *sql.NullString
		rows := c.Query(t.Context(),
			/*sql*/ `SELECT ? IS NULL, ?`,
			nilNullStr,
			"after-typed-nil",
		)
		t.Cleanup(func() { rows.Close() })

		require.True(t, rows.Next())
		var isNull bool
		var trailing string
		require.NoError(t, rows.Scan(&isNull, &trailing))
		assert.True(t, isNull)
		assert.Equal(t, "after-typed-nil", trailing)

		require.NoError(t, c.Exec(t.Context(),
			/*sql*/ `CREATE TABLE typed_nil_test (id INTEGER PRIMARY KEY, val TEXT)`,
		))
		require.NoError(t, c.Exec(t.Context(),
			/*sql*/ `INSERT INTO typed_nil_test (id, val) VALUES (?, ?)`,
			1, nilNullStr,
		))
	})

	t.Run("prepared statement binds arguments after Valuer", func(t *testing.T) {
		c := testConnection(t)
		t.Cleanup(func() { c.Close() })

		require.NoError(t, c.Exec(t.Context(),
			/*sql*/ `CREATE TABLE multi_valuer (
				id   INTEGER PRIMARY KEY,
				a    TEXT,
				b    TEXT,
				code INTEGER
			)`,
		))

		stmt, err := c.Prepare(t.Context(),
			/*sql*/ `INSERT INTO multi_valuer (id, a, b, code) VALUES (?, ?, ?, ?)`,
		)
		require.NoError(t, err)
		t.Cleanup(func() { stmt.Close() })

		require.NoError(t, stmt.Exec(t.Context(), 3, customTextType{data: "first"}, "second", 7))

		affected, err := stmt.ExecRowsAffected(t.Context(), 4, customTextType{data: "third"}, customTextType{data: "fourth"}, 8)
		require.NoError(t, err)
		assert.Equal(t, int64(1), affected)

		qStmt, err := c.Prepare(t.Context(),
			/*sql*/ `SELECT id, b, code FROM multi_valuer WHERE a = ? AND b = ? AND code = ?`,
		)
		require.NoError(t, err)
		t.Cleanup(func() { qStmt.Close() })

		rows := qStmt.Query(t.Context(), customTextType{data: "first"}, "second", 7)
		t.Cleanup(func() { rows.Close() })

		require.True(t, rows.Next())
		var (
			id   int
			b    string
			code int
		)
		require.NoError(t, rows.Scan(&id, &b, &code))
		assert.Equal(t, 3, id)
		assert.Equal(t, "second", b)
		assert.Equal(t, 7, code)
	})

	t.Run("transaction Query binds arguments after Valuer", func(t *testing.T) {
		c := testConnection(t)
		t.Cleanup(func() { c.Close() })

		require.NoError(t, c.Exec(t.Context(),
			/*sql*/ `CREATE TABLE multi_valuer (
				id   INTEGER PRIMARY KEY,
				a    TEXT,
				b    TEXT,
				code INTEGER
			)`,
		))
		require.NoError(t, c.Exec(t.Context(),
			/*sql*/ `INSERT INTO multi_valuer (id, a, b, code) VALUES (?, ?, ?, ?)`,
			4, "third", "fourth", 8,
		))

		tx, err := c.Begin(t.Context(), 1, nil)
		require.NoError(t, err)
		t.Cleanup(func() { tx.Rollback() })

		rows := tx.Query(t.Context(),
			/*sql*/ `SELECT id FROM multi_valuer WHERE a = ? AND code = ?`,
			customTextType{data: "third"},
			8,
		)
		t.Cleanup(func() { rows.Close() })

		require.True(t, rows.Next())
		var id int
		require.NoError(t, rows.Scan(&id))
		assert.Equal(t, 4, id)
	})

	t.Run("Valuer error propagates without silent binding", func(t *testing.T) {
		c := testConnection(t)
		t.Cleanup(func() { c.Close() })

		rows := c.Query(t.Context(),
			/*sql*/ `SELECT ?, ?`,
			failingValuer{},
			"second",
		)
		t.Cleanup(func() { rows.Close() })

		assert.False(t, rows.Next())
		require.Error(t, rows.Err())
		assert.Contains(t, rows.Err().Error(), "driver.Valuer error at position 1")
	})

	t.Run("unsupported driver.Value from Valuer returns error", func(t *testing.T) {
		c := testConnection(t)
		t.Cleanup(func() { c.Close() })

		rows := c.Query(t.Context(),
			/*sql*/ `SELECT ?, ?`,
			unsupportedValuer{},
			"second",
		)
		t.Cleanup(func() { rows.Close() })

		assert.False(t, rows.Next())
		require.Error(t, rows.Err())
		assert.Contains(t, rows.Err().Error(), "unsupported driver.Value type at position 1")
	})

	// Generated by /gstack-ship Step 7 test coverage audit.
	// Value: protects=sqliteconn.bindArgs rejects unsupported non-Valuer argument types with 1-based position even after a driver.Valuer arg;
	// fails_when=the refactored default branch in bindArgs silently ignores unknown types, reports wrong position, or exits early after a Valuer;
	// why_new=sqliteconn/connection_test.go only tests unsupported driver.Value from a Valuer, never bindArgs default arm;
	// seam=none;
	// no_claim=Exec and ExecRowsAffected argument handling (they use resolveDriverValueArgs instead of bindArgs)
	t.Run("unsupported non-Valuer argument after Valuer returns error", func(t *testing.T) {
		c := testConnection(t)
		t.Cleanup(func() { c.Close() })

		rows := c.Query(t.Context(),
			/*sql*/ `SELECT ?, ?`,
			customTextType{data: "ok"},
			struct{}{},
		)
		t.Cleanup(func() { rows.Close() })

		assert.False(t, rows.Next())
		require.Error(t, rows.Err())
		assert.Contains(t, rows.Err().Error(), "unsupported argument type at position 2: struct {}")
	})
}

type failingValuer struct{}

func (failingValuer) Value() (driver.Value, error) {
	return nil, fmt.Errorf("boom")
}

type unsupportedValuer struct{}

func (unsupportedValuer) Value() (driver.Value, error) {
	return struct{}{}, nil
}

// Helper functions

func readBusyTimeout(t *testing.T, conn sqldb.Connection) int64 {
	t.Helper()
	rows := conn.Query(t.Context(), `PRAGMA busy_timeout`)
	t.Cleanup(func() { rows.Close() })
	require.True(t, rows.Next(), "PRAGMA busy_timeout returned no row")
	var ms int64
	require.NoError(t, rows.Scan(&ms))
	return ms
}

func testConnection(t *testing.T) sqldb.Connection {
	t.Helper()
	config := &sqldb.Config{
		Driver:   "sqlite",
		Host:     "localhost",
		Database: ":memory:",
	}
	conn, err := Connect(t.Context(), config)
	require.NoError(t, err)
	require.NotNil(t, conn)
	return conn
}

func setupTestTable(t *testing.T, conn sqldb.Connection) {
	t.Helper()

	err := conn.Exec(t.Context(), `
		CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			email TEXT UNIQUE
		)
	`)
	require.NoError(t, err)

	err = conn.Exec(t.Context(), `DELETE FROM users`)
	require.NoError(t, err)

	err = conn.Exec(t.Context(), `INSERT INTO users (name, email) VALUES (?, ?)`, "Alice", "alice@example.com")
	require.NoError(t, err)

	err = conn.Exec(t.Context(), `INSERT INTO users (name, email) VALUES (?, ?)`, "Bob", "bob@example.com")
	require.NoError(t, err)

	err = conn.Exec(t.Context(), `INSERT INTO users (name, email) VALUES (?, ?)`, "Charlie", "charlie@example.com")
	require.NoError(t, err)
}
