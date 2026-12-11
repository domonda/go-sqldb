# mssqlconn

[![Go Reference](https://pkg.go.dev/badge/github.com/domonda/go-sqldb/mssqlconn.svg)](https://pkg.go.dev/github.com/domonda/go-sqldb/mssqlconn)

Package `mssqlconn` implements the [`github.com/domonda/go-sqldb`](../README.md) interfaces for Microsoft SQL Server using [`github.com/microsoft/go-mssqldb`](https://github.com/microsoft/go-mssqldb).

## Installation

```bash
go get github.com/domonda/go-sqldb/mssqlconn
```

## Connecting

Use `Connect` to open and ping a connection from an `sqldb.Config` (`MustConnect` panics on error):

```go
config := &sqldb.Config{
    Driver:   mssqlconn.Driver, // "sqlserver"
    Host:     "localhost",
    Port:     1433,
    User:     "sa",
    Password: "secret",
    Database: "mydb",
}
conn, err := mssqlconn.Connect(ctx, config)
if err != nil {
    panic(err)
}
defer conn.Close()
```

Extra connection parameters can be passed via `config.Extra` and are appended as URL query parameters:

```go
config.Extra = map[string]string{
    "encrypt": "disable",
}
```

## Pinned connections

The connection implements `sqldb.ConnPinner`. `Conn(ctx)` checks out one dedicated session from the pool (via `(*sql.DB).Conn`) and returns an `sqldb.PinnedConnection`. Every query runs on the same underlying `*sql.Conn` and `database/sql` does not reap checked-out sessions (`ConnMaxLifetime` / `ConnMaxIdleTime` do not apply), making it the right primitive for session-scoped state such as `sp_getapplock` application locks (`@LockOwner = 'Session'`), `SET` options, or `#temp` tables. `Close` returns the session to the pool without closing the underlying `*sql.DB`.

```go
pinned, err := sqldb.PinConn(ctx, conn)
if err != nil {
    return err
}
defer pinned.Close()

// Note: sp_getapplock reports timeout/cancel/deadlock via its return code (< 0),
// so check the return code (e.g. via DECLARE @rc int; EXEC @rc = sp_getapplock ...; SELECT @rc)
// when using a finite lock timeout.
if err := pinned.Exec(ctx, /*sql*/ `EXEC sp_getapplock @Resource = @p1, @LockMode = N'Exclusive', @LockOwner = N'Session'`, lockResource); err != nil {
    return err
}
defer func() {
    unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
    defer cancel()
    _ = pinned.Exec(unlockCtx, /*sql*/ `EXEC sp_releaseapplock @Resource = @p1, @LockOwner = N'Session'`, lockResource)
}()
// ... session-scoped work on pinned ...
```

A pinned connection is not itself a transaction (`Commit`/`Rollback` return `sqldb.ErrNotWithinTransaction`), but `Begin` starts a real transaction on the same pinned session. Only the pool-backed connection implements `ConnPinner`; `sqldb.PinConn` on an active transaction returns `sqldb.ErrWithinTransaction`. For callback-scoped usage with the `db` package, prefer `db.PinnedConn` / `db.PinnedConnResult`.

## Query builder

`QueryBuilder` implements `sqldb.QueryBuilder` and `sqldb.UpsertQueryBuilder`:

- Standard CRUD via embedded `sqldb.StdQueryBuilder`
- `Upsert` via `MERGE INTO ... WITH (HOLDLOCK) USING ... WHEN MATCHED THEN UPDATE ... WHEN NOT MATCHED THEN INSERT ...;`
- `InsertUnique` via `MERGE` with `WHEN NOT MATCHED THEN INSERT` (`ExecRowsAffected` reports `1` on insert and `0` on conflict)

It does not implement `sqldb.ReturningQueryBuilder`.

## Query formatting

`QueryFormatter` implements `sqldb.QueryFormatter` for SQL Server:

- Identifiers are validated against a conservative regex (max 128 characters per part) and bracket-quoted (`[identifier]`) by `EscapeIdentifier` when containing uppercase/special characters or T-SQL reserved words
- Placeholders use `@p1`, `@p2`, … syntax
- String literals use standard single-quote doubling
- Maximum query arguments: `2,100`

### Identifier escaping

`EscapeIdentifier` wraps identifiers in brackets when needed:

```go
mssqlconn.EscapeIdentifier("order")  // → [order]  (reserved word)
mssqlconn.EscapeIdentifier("name")   // → name     (safe, no quoting)
mssqlconn.EscapeIdentifier("my col") // → [my col] (contains space)
```

Schema-qualified table names (`schema.table`) are supported by `QueryFormatter.FormatTableName`.

## Error inspection

SQL Server errors are automatically wrapped into portable `sqldb` errors. Driver-specific helpers are also provided:

| Function                          | SQL Server Error | Description                                                   |
| --------------------------------- | ---------------- | ------------------------------------------------------------- |
| `IsNotNullViolation(err)`         | `515`            | `NULL` inserted into `NOT NULL` column                        |
| `IsForeignKeyViolation(err, ...)` | `547`            | Foreign key constraint violated (`"FOREIGN KEY"` in message)  |
| `IsCheckViolation(err)`           | `547`            | `CHECK` constraint violated (`"CHECK"` in message)            |
| `IsDeadlockDetected(err)`         | `1205`           | Transaction deadlock detected                                 |
| `IsUniqueViolation(err)`          | `2601`, `2627`   | Duplicate key (unique index or unique/primary key constraint) |

SQL Server error `50000` (`RAISERROR` / `THROW`) is wrapped as `sqldb.ErrRaisedException`.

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
if mssqlconn.IsUniqueViolation(err) {
    // handle duplicate key
}

var uniqueErr sqldb.ErrUniqueViolation
if errors.As(err, &uniqueErr) {
    fmt.Println("violated constraint:", uniqueErr.Constraint)
}
```

## Schema introspection

`mssqlconn` implements `sqldb.Information` against SQL Server's `sys.*` catalog views (which expose PK ordinal positions, FK column ordering, computed/identity flags, and routine parameters that `INFORMATION_SCHEMA` omits):

| Method             | Source                                                                                              |
| ------------------ | --------------------------------------------------------------------------------------------------- |
| `Schemas`          | `sys.schemas`, excluding `sys`, `INFORMATION_SCHEMA`, `guest`, and the `db_*` fixed role schemas    |
| `CurrentSchema`    | `SCHEMA_NAME()` — the user's default schema (typically `dbo`)                                       |
| `Tables` / `Views` | `sys.tables` / `sys.views` joined with `sys.schemas`                                                |
| `Columns`          | `sys.columns` joined with `sys.types`                                                               |
| `PrimaryKey`       | `sys.indexes` + `sys.index_columns`, ordered by `key_ordinal` (constraint-declaration order)        |
| `ForeignKeys`      | `sys.foreign_keys` + `sys.foreign_key_columns` with composite-FK column ordering preserved          |
| `Routines`         | `sys.objects` (types `FN`, `IF`, `TF`, `P`) + `sys.parameters` formatted as `schema.name(argtypes)` |
| `RoutineExists`    | Signature match when the argument contains `(`, otherwise name match in the resolved schema         |

SQL Server does not support routine overloading, so each routine name appears at most once. Note that SQL Server's `2,100` parameter limit (versus `65,535` on PostgreSQL, MySQL, and Oracle) governs batch sizes when building follow-up queries.

## Drop schema for testing

Three functions reset a test database to a clean state:

| Function        | Drops                                          |
| --------------- | ---------------------------------------------- |
| `DropAllTables` | All user tables (removes FK constraints first) |
| `DropAllTypes`  | All user-defined types                         |
| `DropAll`       | Tables then types (in dependency order)        |

Always use `DropAll` (or call `DropAllTables` before `DropAllTypes`) because types referenced by tables cannot be dropped while those tables exist.

### Example: test setup

```go
func TestMain(m *testing.M) {
    ctx := context.Background()
    config := &sqldb.Config{
        Driver:   mssqlconn.Driver,
        Host:     "localhost",
        Port:     1433,
        User:     "sa",
        Password: "secret",
        Database: "myapp_test",
    }
    conn, err := mssqlconn.Connect(ctx, config)
    if err != nil {
        log.Fatal(err)
    }
    db.SetConn(conn)

    if err := mssqlconn.DropAll(ctx, conn); err != nil {
        log.Fatal(err)
    }
    if err := db.Exec(ctx, mySchema); err != nil {
        log.Fatal(err)
    }

    m.Run()
}
```
