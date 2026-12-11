/*
Package pqconn implements github.com/domonda/go-sqldb.Connection
for PostgreSQL using github.com/lib/pq.

Basic usage:

	import (
		"context"
		"github.com/domonda/go-sqldb"
		"github.com/domonda/go-sqldb/pqconn"
	)

	config := &sqldb.Config{
		Driver:   pqconn.Driver,
		Host:     "localhost",
		Port:     5432,
		User:     "postgres",
		Password: "postgres",
		Database: "mydb",
		Extra:    map[string]string{"sslmode": "disable"},
	}

	conn, err := pqconn.Connect(ctx, config)
	if err != nil {
		panic(err)
	}
	defer conn.Close()

The connection uses $1, $2, ... placeholders and PostgreSQL identifier quoting.

PostgreSQL-specific features:
  - LISTEN/NOTIFY via ListenOnChannel, UnlistenChannel, and IsListeningOnChannel
  - Automatic pq.Array wrapping for Go slices and arrays (except []byte)
  - Pinned sessions via the sqldb.ConnPinner interface (Conn) for
    session-scoped state like pg_advisory_lock
  - Read-only mode (sets default_transaction_read_only = on)
  - ON CONFLICT upsert and RETURNING support via QueryBuilder
  - Schema introspection via pg_catalog (sqldb.Information)
  - Typed error inspection (IsUniqueViolation, IsForeignKeyViolation, etc.)
  - Default isolation level is sql.LevelReadCommitted
*/
package pqconn
