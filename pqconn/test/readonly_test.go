package pqconn

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/domonda/go-sqldb"
	"github.com/domonda/go-sqldb/pqconn"
)

func pqReadOnlyConfig(t *testing.T) *sqldb.Config {
	t.Helper()
	cfg := pqConfig(t)
	cfg.ReadOnly = true
	return cfg
}

// TestReadOnlyAppliesToAllPooledConnections verifies that Config.ReadOnly = true
// configures default_transaction_read_only at the connection parameter level so
// every backend session opened by the pool — not only the first — is read-only.
func TestReadOnlyAppliesToAllPooledConnections(t *testing.T) {
	ctx := t.Context()

	t.Run("multiple concurrent pooled sessions are all read-only", func(t *testing.T) {
		cfg := pqReadOnlyConfig(t)
		cfg.MaxOpenConns = 4
		cfg.MaxIdleConns = 4

		conn, err := pqconn.Connect(ctx, cfg)
		require.NoError(t, err)
		t.Cleanup(func() { conn.Close() })

		// Caller's Extra map must not be mutated by Connect.
		_, mutated := cfg.Extra["default_transaction_read_only"]
		assert.False(t, mutated, "Connect must not mutate caller's Config.Extra")

		// Check out two distinct backend sessions simultaneously so the pool
		// must open a second physical connection after Connect returns.
		pinned1, err := sqldb.PinConn(ctx, conn)
		require.NoError(t, err)
		t.Cleanup(func() { pinned1.Close() })

		pinned2, err := sqldb.PinConn(ctx, conn)
		require.NoError(t, err)
		t.Cleanup(func() { pinned2.Close() })

		pid1, err := sqldb.QueryRowAs[int](ctx, pinned1, nil, pinned1,
			/*sql*/ `SELECT pg_backend_pid()`,
		)
		require.NoError(t, err)
		pid2, err := sqldb.QueryRowAs[int](ctx, pinned2, nil, pinned2,
			/*sql*/ `SELECT pg_backend_pid()`,
		)
		require.NoError(t, err)
		require.NotEqual(t, pid1, pid2, "pinned connections must use distinct backend sessions")

		for i, c := range []sqldb.Connection{pinned1, pinned2} {
			defaultRO, err := sqldb.QueryRowAs[string](ctx, c, nil, c,
				/*sql*/ `SHOW default_transaction_read_only`,
			)
			require.NoError(t, err)
			assert.Equal(t, "on", defaultRO, "session %d must have default_transaction_read_only = on", i+1)

			txRO, err := sqldb.QueryRowAs[string](ctx, c, nil, c,
				/*sql*/ `SHOW transaction_read_only`,
			)
			require.NoError(t, err)
			assert.Equal(t, "on", txRO, "session %d must have transaction_read_only = on", i+1)

			err = c.Exec(ctx,
				/*sql*/ `CREATE TABLE should_fail_readonly_test (id INT)`,
			)
			require.Error(t, err, "session %d must reject writes", i+1)
			assert.True(t, pqconn.IsReadOnlySQLTransaction(err), "session %d write error should be ReadOnlySQLTransaction, got: %v", i+1, err)
		}
	})

	t.Run("fresh connections without idle reuse are read-only", func(t *testing.T) {
		cfg := pqReadOnlyConfig(t)
		cfg.MaxIdleConns = -1 // never retain idle connections; every query opens a new backend session

		conn, err := pqconn.Connect(ctx, cfg)
		require.NoError(t, err)
		t.Cleanup(func() { conn.Close() })

		mode, err := sqldb.QueryRowAs[string](ctx, conn, nil, conn,
			/*sql*/ `SHOW transaction_read_only`,
		)
		require.NoError(t, err)
		assert.Equal(t, "on", mode)

		err = conn.Exec(ctx,
			/*sql*/ `CREATE TABLE should_fail_readonly_fresh (id INT)`,
		)
		require.Error(t, err)
		assert.True(t, pqconn.IsReadOnlySQLTransaction(err), "expected ReadOnlySQLTransaction, got: %v", err)
	})

	t.Run("read-only preserves extra options and overrides off setting", func(t *testing.T) {
		cfg := pqReadOnlyConfig(t)
		cfg.Extra["options"] = "-c work_mem=16MB"
		cfg.Extra["default_transaction_read_only"] = "off"

		conn, err := pqconn.Connect(ctx, cfg)
		require.NoError(t, err)
		t.Cleanup(func() { conn.Close() })

		workMem, err := sqldb.QueryRowAs[string](ctx, conn, nil, conn,
			/*sql*/ `SHOW work_mem`,
		)
		require.NoError(t, err)
		assert.Equal(t, "16MB", workMem)

		mode, err := sqldb.QueryRowAs[string](ctx, conn, nil, conn,
			/*sql*/ `SHOW transaction_read_only`,
		)
		require.NoError(t, err)
		assert.Equal(t, "on", mode)
	})
}
