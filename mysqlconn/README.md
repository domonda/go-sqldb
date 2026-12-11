# mysqlconn

[![Go Reference](https://pkg.go.dev/badge/github.com/domonda/go-sqldb/mysqlconn.svg)](https://pkg.go.dev/github.com/domonda/go-sqldb/mysqlconn)

Package `mysqlconn` implements the [`github.com/domonda/go-sqldb`](../README.md) interfaces for MySQL (8.0+) and MariaDB (10.11+) using [`github.com/go-sql-driver/mysql`](https://github.com/go-sql-driver/mysql).

## Installation

```bash
go get github.com/domonda/go-sqldb/mysqlconn
```

## Connecting

Use `Connect` to open and ping a connection from an `sqldb.Config` (`MustConnect` panics on error):

```go
config := &sqldb.Config{
    Driver:   mysqlconn.Driver, // "mysql"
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
```

Extra DSN parameters can be passed via `config.Extra`:

```go
config.Extra = map[string]string{
    "charset":   "utf8mb4",
    "parseTime": "true",
}
```

## Pinned connections

The connection implements `sqldb.ConnPinner`. `Conn(ctx)` checks out one dedicated session from the pool (via `(*sql.DB).Conn`) and returns an `sqldb.PinnedConnection`. Every query runs on the same underlying `*sql.Conn` and `database/sql` does not reap checked-out sessions (`ConnMaxLifetime` / `ConnMaxIdleTime` do not apply), making it the right primitive for session-scoped state such as `GET_LOCK` named locks, `SET @session_var`, or `CREATE TEMPORARY TABLE`. `Close` returns the session to the pool without closing the underlying `*sql.DB`.

```go
pinned, err := sqldb.PinConn(ctx, conn)
if err != nil {
    return err
}
defer pinned.Close()

locked, err := sqldb.QueryRowAs[sql.NullInt64](ctx, pinned, nil, pinned, /*sql*/ `SELECT GET_LOCK(?, -1)`, lockName)
if err != nil {
    return err
}
if !locked.Valid || locked.Int64 != 1 {
    return fmt.Errorf("failed to acquire lock %q", lockName)
}
defer func() {
    unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
    defer cancel()
    _ = pinned.Exec(unlockCtx, /*sql*/ `SELECT RELEASE_LOCK(?)`, lockName)
}()
// ... session-scoped work on pinned ...
```

A pinned connection is not itself a transaction (`Commit`/`Rollback` return `sqldb.ErrNotWithinTransaction`), but `Begin` starts a real transaction on the same pinned session. Only the pool-backed connection implements `ConnPinner`; `sqldb.PinConn` on an active transaction returns `sqldb.ErrWithinTransaction`. For callback-scoped usage with the `db` package, prefer `db.PinnedConn` / `db.PinnedConnResult`.

## Query builder

`QueryBuilder` implements `sqldb.QueryBuilder` and `sqldb.UpsertQueryBuilder`:

- Standard CRUD via embedded `sqldb.StdQueryBuilder` (with `Update` overridden to reorder arguments for positional `?` placeholders)
- `Upsert` via `INSERT ... ON DUPLICATE KEY UPDATE col=VALUES(col)`
- `InsertUnique` via `INSERT ... ON DUPLICATE KEY UPDATE col = col` (no-op update so `ExecRowsAffected` returns `1` on insert and `0` on conflict)

It does not implement `sqldb.ReturningQueryBuilder` because MySQL does not support `RETURNING`.

## Query formatting

`QueryFormatter` implements `sqldb.QueryFormatter` for MySQL and MariaDB:

- Identifiers are validated against a conservative regex (max 64 characters per part) and backtick-quoted by `EscapeIdentifier` when containing uppercase/special characters or MySQL 8.0 reserved words
- Placeholders use `?` syntax (positional index is ignored; MySQL binds by order of appearance)
- String literals use MySQL backslash escaping
- Maximum query arguments: `65,535`

### Identifier escaping

`EscapeIdentifier` wraps identifiers in backticks when needed:

```go
mysqlconn.EscapeIdentifier("order")  // → `order`  (reserved word)
mysqlconn.EscapeIdentifier("name")   // → name     (safe, no quoting)
mysqlconn.EscapeIdentifier("my col") // → `my col` (contains space)
```

Schema-qualified table names (`database.table`) are supported by `QueryFormatter.FormatTableName`.

## Error inspection

MySQL/MariaDB errors are automatically wrapped into portable `sqldb` errors. Driver-specific helpers are also provided:

| Function                          | MySQL Error                 | Description                         |
| --------------------------------- | --------------------------- | ----------------------------------- |
| `IsNotNullViolation(err)`         | `1048`                      | `NULL` inserted into `NOT NULL` col |
| `IsUniqueViolation(err)`          | `1062`                      | Duplicate entry for unique key      |
| `IsDeadlockDetected(err)`         | `1213`                      | Deadlock detected                   |
| `IsForeignKeyViolation(err, ...)` | `1216`/`1217`/`1451`/`1452` | Foreign key constraint failed       |
| `IsCheckViolation(err)`           | `3819`                      | `CHECK` constraint violated         |

MySQL error `1644` (`SIGNAL` user-defined exception) is wrapped as `sqldb.ErrRaisedException`.

### Generic `sqldb` errors

- [ ] `ErrIntegrityConstraintViolation` *(not mapped directly, but `errors.As` matches it via unwrapping from the checked constraint subtypes below)*
- [x] `ErrNotNullViolation`
- [x] `ErrUniqueViolation`
- [x] `ErrForeignKeyViolation`
- [x] `ErrCheckViolation`
- [ ] `ErrRestrictViolation`
- [ ] `ErrExclusionViolation`
- [x] `ErrRaisedException`
- [x] `ErrDeadlock`
- [ ] `ErrSerializationFailure`
- [ ] `ErrQueryCanceled`
- [ ] `ErrNullValueNotAllowed`

```go
err := db.Exec(ctx, /*sql*/ `INSERT INTO orders ...`)
if mysqlconn.IsUniqueViolation(err) {
    // handle duplicate key
}

var uniqueErr sqldb.ErrUniqueViolation
if errors.As(err, &uniqueErr) {
    fmt.Println("violated constraint:", uniqueErr.Constraint)
}
```

## Schema introspection

`mysqlconn` implements `sqldb.Information` using `information_schema` views. MySQL and MariaDB treat "schema" and "database" as synonyms, so `Schemas` returns the databases visible to the connected user:

| Method             | Source                                                                                                                         |
| ------------------ | ------------------------------------------------------------------------------------------------------------------------------ |
| `Schemas`          | `information_schema.schemata`, excluding `mysql`, `sys`, `performance_schema`, and `information_schema`                        |
| `CurrentSchema`    | `DATABASE()`                                                                                                                   |
| `Tables` / `Views` | `information_schema.tables` filtered by `table_type`                                                                           |
| `Columns`          | `information_schema.columns`                                                                                                   |
| `PrimaryKey`       | `information_schema.statistics` filtered on `index_name = 'PRIMARY'`, ordered by `seq_in_index` (constraint-declaration order) |
| `ForeignKeys`      | `information_schema.referential_constraints` + `key_column_usage` with composite-FK ordering preserved                         |
| `Routines`         | `information_schema.routines` + `parameters` formatted as `schema.name(argtypes)`                                              |
| `RoutineExists`    | Signature match when the argument contains `(`, otherwise name match in the resolved schema                                    |

MySQL does not support routine overloading, so each routine name appears at most once. Parameter type names follow MySQL's `information_schema.parameters.data_type` spelling (e.g. `int`, `varchar`).

## Drop tables for testing

`DropAllTables` disables foreign key checks, drops all base tables in the current database, and re-enables foreign key checks:

```go
err := mysqlconn.DropAllTables(ctx, conn)
```

### Example: test setup

```go
func TestMain(m *testing.M) {
    ctx := context.Background()
    config := &sqldb.Config{
        Driver:   mysqlconn.Driver,
        Host:     "localhost",
        Port:     3306,
        User:     "root",
        Password: "secret",
        Database: "myapp_test",
    }
    conn, err := mysqlconn.Connect(ctx, config)
    if err != nil {
        log.Fatal(err)
    }
    db.SetConn(conn)

    if err := mysqlconn.DropAllTables(ctx, conn); err != nil {
        log.Fatal(err)
    }
    if err := db.Exec(ctx, mySchema); err != nil {
        log.Fatal(err)
    }

    m.Run()
}
```
