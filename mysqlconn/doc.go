/*
Package mysqlconn implements github.com/domonda/go-sqldb.Connection
for MySQL and MariaDB using github.com/go-sql-driver/mysql.

Basic usage:

	import (
		"context"
		"github.com/domonda/go-sqldb"
		"github.com/domonda/go-sqldb/mysqlconn"
	)

	config := &sqldb.Config{
		Driver:   mysqlconn.Driver,
		Host:     "localhost",
		Port:     3306,
		User:     "root",
		Password: "secret",
		Database: "mydb",
	}

	conn, err := mysqlconn.Connect(ctx, config)
	if err != nil {
		panic(err)
	}
	defer conn.Close()

The connection uses ? placeholders and backtick identifier quoting.

MySQL/MariaDB-specific features:
  - Pinned sessions via the sqldb.ConnPinner interface (Conn) for
    session-scoped state like GET_LOCK named locks
  - Default isolation level is sql.LevelRepeatableRead
  - ON DUPLICATE KEY UPDATE upsert via UpsertQueryBuilder
  - Schema introspection via information_schema (sqldb.Information)
  - EscapeIdentifier wraps identifiers in backticks when needed
  - DropAllTables disables foreign key checks to drop tables in any order
*/
package mysqlconn
