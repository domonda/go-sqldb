# pqconn

[![Go Reference](https://pkg.go.dev/badge/github.com/domonda/go-sqldb/pqconn.svg)](https://pkg.go.dev/github.com/domonda/go-sqldb/pqconn)

Package `pqconn` implements the [`github.com/domonda/go-sqldb`](../README.md) interfaces for PostgreSQL using [`github.com/lib/pq`](https://github.com/lib/pq).

## Installation

```bash
go get github.com/domonda/go-sqldb/pqconn
```

## Connecting

Use `Connect` to open and ping a connection from an `sqldb.Config` (`MustConnect` panics on error):

```go
config := &sqldb.Config{
    Driver:   pqconn.Driver, // "postgres"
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
```

### Read-only connections

Set `config.ReadOnly = true` to configure `default_transaction_read_only=on` via the connection DSN parameters (so every pooled connection inherits read-only mode) and verify `SHOW transaction_read_only` before returning the connection.

## LISTEN/NOTIFY

`pqconn` implements `sqldb.ListenerConnection` via `ListenOnChannel`, `UnlistenChannel`, and `IsListeningOnChannel`.

- Each connection manages its own listener lazily on first `ListenOnChannel` call and closes it when `conn.Close()` is called.
- Calling `ListenOnChannel` multiple times on the same channel adds additional callbacks. Callbacks execute concurrently in separate goroutines (panics are recovered and logged), so callbacks must be safe for concurrent execution.
- `UnlistenChannel` stops listening and removes all callbacks for the channel (waiting for registered `onUnlisten` callbacks to complete).
- The listener automatically reconnects and resubscribes all active channels after a connection drop, resuming notification delivery without manual intervention. Configure timing via `Config.ListenerMinReconnectInterval` (default `10s`), `ListenerMaxReconnectInterval` (default `60s`), `ListenerPingInterval` (default `90s`), and `ListenerEventLogger`.

## Automatic array wrapping

`pqconn` automatically wraps Go slices and arrays with `pq.Array()` for both query arguments and scan destinations, so PostgreSQL array columns work directly without a custom `TypeWrapper`. This applies to all slices and arrays except `[]byte` and types that already implement `driver.Valuer` or `sql.Scanner`.

## Pinned connections

The connection implements `sqldb.ConnPinner`. `Conn(ctx)` checks out one dedicated session from the pool (via `(*sql.DB).Conn`) and returns an `sqldb.PinnedConnection`. Every query runs on the same underlying `*sql.Conn` and `database/sql` does not reap checked-out sessions (`ConnMaxLifetime` / `ConnMaxIdleTime` do not apply), making it the right primitive for session-scoped state such as `pg_advisory_lock`, `SET SESSION ...`, or temporary tables. `Close` returns the session to the pool without closing the underlying `*sql.DB`.

```go
pinned, err := sqldb.PinConn(ctx, conn)
if err != nil {
    return err
}
defer pinned.Close()

if err := pinned.Exec(ctx, /*sql*/ `SELECT pg_advisory_lock($1)`, lockID); err != nil {
    return err
}
defer func() {
    unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
    defer cancel()
    _ = pinned.Exec(unlockCtx, /*sql*/ `SELECT pg_advisory_unlock($1)`, lockID)
}()
// ... session-scoped work on pinned ...
```

A pinned connection is not itself a transaction (`Commit`/`Rollback` return `sqldb.ErrNotWithinTransaction`), but `Begin` starts a real transaction on the same pinned session. Only the pool-backed connection implements `ConnPinner`; a `pqconn` transaction is already bound to one session, so `sqldb.PinConn` on a transaction returns `sqldb.ErrWithinTransaction`. For callback-scoped usage with the `db` package, prefer `db.PinnedConn` / `db.PinnedConnResult`.

## Query builder

`QueryBuilder` (aliased from `postgres.QueryBuilder`) implements `sqldb.QueryBuilder`, `sqldb.UpsertQueryBuilder`, and `sqldb.ReturningQueryBuilder`:

- Standard CRUD and `RETURNING` via embedded `sqldb.StdReturningQueryBuilder`
- `Upsert` via `INSERT ... ON CONFLICT (...) DO UPDATE SET col=$N`
- `InsertUnique` via `INSERT ... ON CONFLICT (...) DO NOTHING`

## Query formatting

`QueryFormatter` implements `sqldb.QueryFormatter` for PostgreSQL:

- Identifiers are validated against a conservative regex (max 63 characters per part) and double-quoted by `EscapeIdentifier` when containing uppercase/special characters or PostgreSQL reserved words
- Placeholders use `$1`, `$2`, … syntax
- String literals use `pq.QuoteLiteral`
- Maximum query arguments: `65,535`

## Error inspection

PostgreSQL errors are automatically wrapped into portable `sqldb` errors. Driver-specific helpers check individual PostgreSQL SQLSTATE codes directly:

| Function                                 | PostgreSQL Code | Description                                  |
| ---------------------------------------- | --------------- | -------------------------------------------- |
| `IsInvalidTextRepresentation(err)`       | `22P02`         | Invalid input for type (e.g. malformed UUID) |
| `IsStringDataRightTruncation(err)`       | `22001`         | Value too long for column type               |
| `IsRestrictViolation(err)`               | `23001`         | `RESTRICT` constraint violated               |
| `IsNotNullViolation(err)`                | `23502`         | `NOT NULL` constraint violated               |
| `IsForeignKeyViolation(err, ...)`        | `23503`         | Foreign key constraint violated              |
| `IsUniqueViolation(err)`                 | `23505`         | Unique constraint violated                   |
| `IsCheckViolation(err)`                  | `23514`         | `CHECK` constraint violated                  |
| `IsExclusionViolation(err)`              | `23P01`         | Exclusion constraint violated                |
| `IsReadOnlySQLTransaction(err)`          | `25006`         | Write attempted in read-only transaction     |
| `IsInFailedTransaction(err)`             | `25P02`         | Statement executed in a failed transaction   |
| `IsFailedTransaction(ctx, conn)`         | `25P02`         | Probes if `conn` is in a failed transaction  |
| `IsIdleInTransactionSessionTimeout(err)` | `25P03`         | Transaction exceeded idle session timeout    |
| `IsTransactionTimeout(err)`              | `25P04`         | Transaction exceeded `transaction_timeout`   |
| `IsSerializationFailure(err)`            | `40001`         | Serialization conflict (retry transaction)   |
| `IsDeadlockDetected(err)`                | `40P01`         | Deadlock detected (retry transaction)        |
| `IsInsufficientPrivilege(err)`           | `42501`         | Permission denied                            |
| `IsUndefinedTable(err)`                  | `42P01`         | Referenced table does not exist              |
| `IsUndefinedColumn(err)`                 | `42703`         | Referenced column does not exist             |
| `IsTooManyConnections(err)`              | `53300`         | Server connection limit exceeded             |
| `IsLockNotAvailable(err)`                | `55P03`         | Lock not acquired (e.g. `FOR UPDATE NOWAIT`) |
| `IsQueryCanceled(err)`                   | `57014`         | Query canceled (e.g. context cancellation)   |
| `IsAdminShutdown(err)`                   | `57P01`         | Server shutting down for maintenance         |
| `IsRaisedException(err)`                 | `P0001`         | PL/pgSQL `RAISE EXCEPTION`                   |
| `GetRaisedException(err)`                | `P0001`         | Returns the `RAISE EXCEPTION` message        |

In addition, `pqconn` exports class-level predicates (`IsConnectionExceptionClass`, `IsDataExceptionClass`, `IsIntegrityConstraintViolationClass`, `IsTransactionRollbackClass`, `IsOperatorInterventionClass`, `IsPLPGSQLErrorClass`, etc.) covering all standard PostgreSQL SQLSTATE classes. See the [Go Reference](https://pkg.go.dev/github.com/domonda/go-sqldb/pqconn) for the full list.

### Generic `sqldb` errors

- [x] `ErrIntegrityConstraintViolation`
- [x] `ErrNotNullViolation`
- [x] `ErrUniqueViolation`
- [x] `ErrForeignKeyViolation`
- [x] `ErrCheckViolation`
- [x] `ErrRestrictViolation`
- [x] `ErrExclusionViolation`
- [x] `ErrRaisedException`
- [x] `ErrDeadlock`
- [x] `ErrSerializationFailure`
- [x] `ErrQueryCanceled`
- [x] `ErrNullValueNotAllowed`

```go
err := db.Exec(ctx, /*sql*/ `INSERT INTO orders ...`)
if pqconn.IsUniqueViolation(err) {
    // pqconn-specific check
}

var fkErr sqldb.ErrForeignKeyViolation
if errors.As(err, &fkErr) {
    fmt.Println("violated foreign key constraint:", fkErr.Constraint)
}
```

## Schema introspection

`pqconn` implements `sqldb.Information` directly against `pg_catalog` (the canonical PostgreSQL catalog), exposing PK ordinal ordering, composite FK alignment, and overloaded routine signatures cleanly:

| Method             | Source                                                                                                        |
| ------------------ | ------------------------------------------------------------------------------------------------------------- |
| `Schemas`          | `pg_catalog.pg_namespace`, excluding `pg_catalog`, `information_schema`, and `pg_toast`                       |
| `CurrentSchema`    | `current_schema()`                                                                                            |
| `Tables` / `Views` | `pg_catalog.pg_class` filtered by `relkind`                                                                   |
| `Columns`          | `pg_catalog.pg_attribute` joined with `pg_class` and `pg_namespace`                                           |
| `PrimaryKey`       | `pg_catalog.pg_constraint`, returning columns in constraint-declaration order (not column-declaration order)  |
| `ForeignKeys`      | `pg_catalog.pg_constraint` with composite-FK local and referenced columns aligned by ordinal position         |
| `Routines`         | `pg_proc` + `pg_get_function_identity_arguments` formatted as `schema.name(argtypes)`; one entry per overload |
| `RoutineExists`    | Signature match when the argument contains `(`, otherwise name match against any overload                     |

Because PostgreSQL supports function/procedure overloading, `Routines` returns one entry per overload. Pass the full `schema.name(argtypes)` signature to `RoutineExists` to check a specific overload, or pass `schema.name` (without parentheses) to match any overload.

## Drop queries for testing

Pre-built `DO $$ ... $$` SQL constants drop all user-created tables and types to reset a test database:

| Constant                            | Scope          | Drops          |
| ----------------------------------- | -------------- | -------------- |
| `DropAllTablesQuery`                | All schemas    | Tables         |
| `DropAllTypesQuery`                 | All schemas    | Types          |
| `DropAllQuery`                      | All schemas    | Tables + Types |
| `DropAllTablesInCurrentSchemaQuery` | Current schema | Tables         |
| `DropAllTypesInCurrentSchemaQuery`  | Current schema | Types          |
| `DropAllInCurrentSchemaQuery`       | Current schema | Tables + Types |

"All schemas" covers every user schema (excluding `pg_catalog` and `information_schema`); "Current schema" targets `current_schema()` (typically `public`).

**Execution order:** Tables **must** be dropped before types because PostgreSQL automatically creates a composite type for every table and refuses `DROP TYPE` on it (`2BP01`). The combined constants (`DropAllQuery`, `DropAllInCurrentSchemaQuery`) handle this ordering automatically.

### Example: test setup

```go
func TestMain(m *testing.M) {
    ctx := context.Background()
    config := &sqldb.Config{
        Driver:   pqconn.Driver,
        Host:     "localhost",
        Port:     5432,
        User:     "postgres",
        Password: "postgres",
        Database: "myapp_test",
        Extra:    map[string]string{"sslmode": "disable"},
    }
    conn, err := pqconn.Connect(ctx, config)
    if err != nil {
        log.Fatal(err)
    }
    db.SetConn(conn)

    if err := db.Exec(ctx, pqconn.DropAllInCurrentSchemaQuery); err != nil {
        log.Fatal(err)
    }
    if err := db.Exec(ctx, mySchema); err != nil {
        log.Fatal(err)
    }

    m.Run()
}
```
