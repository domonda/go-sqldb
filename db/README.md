# db

[![Go Reference](https://pkg.go.dev/badge/github.com/domonda/go-sqldb/db.svg)](https://pkg.go.dev/github.com/domonda/go-sqldb/db)

Package `db` provides high-level database operations backed by a global connection with `context.Context` overrides. It is the recommended entry point for working with [`go-sqldb`](../README.md).

## Table of contents

- [Connection resolution](#connection-resolution)
- [Usage guide](#usage-guide)
  - [Startup](#startup)
  - [Struct-based operations](#struct-based-operations)
  - [Transactions](#transactions)
  - [Pinned connections](#pinned-connections)
  - [Multi-column queries](#multi-column-queries)
  - [Query builder and struct reflector](#query-builder-and-struct-reflector)
  - [Mock connections for tests](#mock-connections-for-tests)
  - [Schema introspection](#schema-introspection)
- [Function reference](#function-reference)
  - [Setup and connection management](#setup-and-connection-management)
  - [Query — single row](#query--single-row)
  - [Query — multiple rows](#query--multiple-rows)
  - [Scan converters](#scan-converters)
  - [Exec](#exec)
  - [Insert](#insert)
  - [Update](#update)
  - [Delete](#delete)
  - [Upsert](#upsert)
  - [Query options and aliases](#query-options-and-aliases)
  - [Transactions](#transactions-1)
  - [Transaction utilities](#transaction-utilities)
  - [Pinned connections](#pinned-connections-1)
  - [Schema introspection](#schema-introspection-1)
  - [Listen/Notify](#listennotify)
  - [Errors](#errors)
  - [Other](#other)

---

## Connection resolution

Every function in this package takes `ctx context.Context` as its first argument and resolves the database connection in this order:

1. **Context connection** — set via `ContextWithConn(ctx, conn)` (for example, a transaction or a `MockConn`).
2. **Global connection** — set once at startup via `SetConn(conn)`.

Business logic never needs to accept a connection parameter explicitly. Functions simply call `db.QueryRowAs[T](ctx, ...)` and transparently use the global connection, active transaction, pinned session, or test mock.

---

## Usage guide

### Startup

Using the PostgreSQL `pqconn` driver:

```go
conn, err := pqconn.Connect(ctx, config)
if err != nil {
    panic(err)
}
defer conn.Close()

db.SetConn(conn)
```

### Struct-based operations

Embed `db.TableName` with a `db` tag to declare the target table, and tag struct fields with column names and options (`,primarykey`, `,default`, `,readonly`):

```go
type User struct {
    db.TableName `db:"public.user"`

    ID        uu.ID     `db:"id,primarykey"`
    Email     string    `db:"email"`
    Name      string    `db:"name"`
    CreatedAt time.Time `db:"created_at,default"`
}
```

Insert a row and query it back by primary key:

```go
userID := uu.IDv4()

err := db.InsertRowStruct(ctx,
    &User{
        ID:    userID,
        Email: "alice@example.com",
        Name:  "Alice",
    },
    db.IgnoreHasDefault, // skip zero CreatedAt so the database default applies
)
if err != nil {
    return err
}

// user.CreatedAt now contains the database-generated default value
user, err := db.QueryRowStruct[User](ctx, userID)
if err != nil {
    return err
}
```

### Transactions

`db.Transaction` runs a callback inside a database transaction. Inside the callback, `ctx` carries the transaction connection so every nested `db.*` call participates automatically:

```go
err := db.Transaction(ctx, func(ctx context.Context) error {
    user, err := db.QueryRowAs[User](ctx, `SELECT * FROM public.user WHERE id = $1`, id)
    if err != nil {
        return err
    }
    return db.Exec(ctx, `UPDATE public.user SET last_login = now() WHERE id = $1`, user.ID)
})
```

Nested `Transaction` calls reuse the parent transaction (no extra `BEGIN`/`COMMIT`). Use `IsolatedTransaction` to force a new transaction even when already inside one, or `TransactionSavepoint` for nested partial rollbacks.

### Pinned connections

`db.PinnedConn` checks out one dedicated session from the pool for the duration of a callback so session-scoped state (PostgreSQL `pg_advisory_lock`, `SET SESSION ...`, temporary tables) stays on one backend. The session is returned to the pool when the callback exits, even on panic:

```go
err := db.PinnedConn(ctx, func(ctx context.Context) error {
    if err := db.Exec(ctx, `SELECT pg_advisory_lock($1)`, lockID); err != nil {
        return err
    }
    defer func() {
        unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
        defer cancel()
        _ = db.Exec(unlockCtx, `SELECT pg_advisory_unlock($1)`, lockID)
    }()
    // ... work on the pinned session; a nested db.Transaction inherits it ...
    return nil
})
```

An active transaction or already-pinned connection is passed through unchanged (both are already bound to one session). Use `db.PinnedConnResult[T]` to return a value. Outside a transaction, `db.PinnedConn` returns an error wrapping `errors.ErrUnsupported` on `sqliteconn` (which has no pool).

### Multi-column queries

When a query returns 2 to 5 scalar columns, use `QueryRowAs2` through `QueryRowAs5` to scan them directly into typed variables without defining a struct:

```go
id, name, active, err := db.QueryRowAs3[int, string, bool](ctx,
    `SELECT id, name, active FROM public.user WHERE id = $1`, userID,
)
if err != nil {
    return err
}
```

### Query builder and struct reflector

Alongside the connection, `db` manages two additional components with the same global-plus-context pattern:

- **`QueryBuilder`** generates SQL for struct-based CRUD operations. The global default is `sqldb.StdReturningQueryBuilder{}`. Driver connections automatically provide their own `QueryBuilder` (including `UpsertQueryBuilder` for upserts). Resolution order:
  1. Context override via `ContextWithQueryBuilder`
  2. The connection returned by `Conn(ctx)` if it implements `sqldb.QueryBuilder`
  3. Global default set via `SetQueryBuilder`

- **`StructReflector`** maps Go struct fields to database columns. The global default is `sqldb.NewTaggedStructReflector()` (using the `db` tag). Resolution order:
  1. Context override via `ContextWithStructReflector`
  2. Global default set via `SetStructReflector`

Most applications can rely on the defaults. Override them when you need a custom SQL dialect or non-default struct tags:

```go
reflector := &sqldb.TaggedStructReflector{
    NameTag:          "col",
    Ignore:           "-",
    PrimaryKey:       "pk",
    ReadOnly:         "readonly",
    Default:          "default",
    UntaggedNameFunc: sqldb.ToSnakeCase,
}
db.SetStructReflector(reflector)

// Or override per request via context
ctx = db.ContextWithStructReflector(ctx, reflector)
```

### Mock connections for tests

Inject a `sqldb.MockConn` via `db.ContextWithConn` to unit-test database code without a running database:

```go
func TestGetUser(t *testing.T) {
    mockConn := sqldb.NewMockConn(sqldb.NewQueryFormatter("$")).
        WithQueryResult(
            []string{"id", "email", "name"},
            [][]driver.Value{{"some-id", "alice@example.com", "Alice"}},
            `SELECT * FROM public.user WHERE id = $1`,
            "some-id",
        )

    ctx := db.ContextWithConn(t.Context(), mockConn)

    user, err := GetUser(ctx, "some-id")
    require.NoError(t, err)
    assert.Equal(t, "Alice", user.Name)
}
```

### Schema introspection

`db` wraps the `sqldb.Information` interface with top-level `ctx`-first helpers:

```go
tables, err := db.Tables(ctx)
exists, err := db.TableExists(ctx, "public.user")
cols,   err := db.Columns(ctx, "public.user")
pk,     err := db.PrimaryKey(ctx, "public.user")
fks,    err := db.ForeignKeys(ctx, "public.order")
```

Each helper resolves the connection from `ctx` just like every other `db.*` call, so introspection inside a transaction uses the transaction connection automatically. See [Schema introspection](../README.md#schema-introspection) for full semantics and per-driver caveats.

---

## Function reference

### Setup and connection management

| Function / Constant                                   | Description                                                                                                          |
| ----------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------- |
| `SetConn(conn)`                                       | Set the global connection                                                                                            |
| `Conn(ctx) sqldb.Connection`                          | Get the connection from context or global                                                                            |
| `ContextWithConn(ctx, conn) context.Context`          | Override connection in context                                                                                       |
| `ContextWithGlobalConn(ctx) context.Context`          | Explicitly bind the global connection in context                                                                     |
| `Close() error`                                       | Close the global connection                                                                                          |
| `SetQueryBuilder(qb)`                                 | Set the global query builder                                                                                         |
| `QueryBuilder(ctx) sqldb.QueryBuilder`                | Get the query builder from context, connection, or global                                                            |
| `ContextWithQueryBuilder(ctx, qb) context.Context`    | Override query builder in context                                                                                    |
| `SetStructReflector(sr)`                              | Set the global struct reflector                                                                                      |
| `StructReflector(ctx) sqldb.StructReflector`          | Get the struct reflector from context or global                                                                      |
| `ContextWithStructReflector(ctx, sr) context.Context` | Override struct reflector in context                                                                                 |
| `ContextWithMaxNumRows(ctx, n) context.Context`       | Cap rows scanned by `QueryRows*` calls on this context (`UnlimitedMaxNumRows` = unlimited, `0` = hard cap of 0 rows) |
| `MaxNumRowsFromContext(ctx) int`                      | Read the current row cap from context (`UnlimitedMaxNumRows` if unset)                                               |
| `UnlimitedMaxNumRows`                                 | Constant (`-1`) disabling the per-context row cap                                                                    |
| `ErrMaxNumRowsExceeded`                               | Error type alias returned alongside partial results when a `QueryRows*` call exceeds the row cap                     |

### Query — single row

| Function                                                                           | Description                                                                           |
| ---------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| `QueryRow(ctx, query, args...) *sqldb.Row`                                         | Query a single row for manual `Scan`                                                  |
| `QueryRowAs[T](ctx, query, args...) (T, error)`                                    | Query a single row into a scalar value or struct                                      |
| `QueryRowAs2[T0, T1](ctx, query, args...) (T0, T1, error)`                         | Query a single row into 2 typed values                                                |
| `QueryRowAs3[T0, T1, T2](ctx, query, args...) (T0, T1, T2, error)`                 | Query a single row into 3 typed values                                                |
| `QueryRowAs4[T0, T1, T2, T3](ctx, query, args...) (T0, T1, T2, T3, error)`         | Query a single row into 4 typed values                                                |
| `QueryRowAs5[T0, T1, T2, T3, T4](ctx, query, args...) (T0, T1, T2, T3, T4, error)` | Query a single row into 5 typed values                                                |
| `QueryRowAsOr[T](ctx, defaultVal, query, args...) (T, error)`                      | Like `QueryRowAs` but returns `defaultVal` instead of `sql.ErrNoRows`                 |
| `QueryRowAsStmt[T](ctx, query) (func, closeStmt, error)`                           | Prepared statement returning a reusable single-row query function                     |
| `QueryRowStruct[S](ctx, pkValue, pkValues...) (S, error)`                          | Query a struct by primary key                                                         |
| `QueryRowStructOr[S](ctx, defaultVal, pkValue, pkValues...) (S, error)`            | Like `QueryRowStruct` but returns `defaultVal` instead of `sql.ErrNoRows`             |
| `QueryRowAsMap[K, V](ctx, query, args...) (map[K]V, error)`                        | Query a single row into a map                                                         |
| `QueryRowAsStrings(ctx, query, args...) ([]string, error)`                         | Query a single row as a slice of strings                                              |
| `QueryRowAsStringsWithHeader(ctx, query, args...) ([][]string, error)`             | Query a single row as `[][]string` (`rows[0]` = column names, `rows[1]` = row values) |

### Query — multiple rows

All multi-row slice-returning functions honor the per-context row cap set with `ContextWithMaxNumRows`. A negative value (default, `db.UnlimitedMaxNumRows`) disables the cap; `0` permits no data rows; a positive `N` caps at `N` rows and returns the scanned rows together with `db.ErrMaxNumRowsExceeded` if more rows exist. On any error (context cancellation, scan failure, or `rows.Err()`), the rows scanned before the error are returned alongside the wrapped error.

```go
// Cap a request handler to at most 1,000 rows across all db.QueryRows* calls.
ctx = db.ContextWithMaxNumRows(ctx, 1000)

users, err := db.QueryRowsAsSlice[User](ctx, `SELECT * FROM public.user`)
if err != nil {
    var capped db.ErrMaxNumRowsExceeded
    if errors.As(err, &capped) {
        // users contains the first 1,000 rows; decide how to proceed
    }
    return err
}
```

| Function                                                                        | Description                                                                                                           |
| ------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| `QueryRowsAsSlice[T](ctx, query, args...) ([]T, error)`                         | Query rows into a slice of scalars or structs; honors context row cap                                                 |
| `QueryRowsAsStrings(ctx, query, args...) ([][]string, error)`                   | Query rows as string slices (`rows[0]` = header); context row cap counts data rows only                               |
| `QueryRowsAsMapSlice(ctx, converter, query, args...) ([]map[string]any, error)` | Query rows as maps keyed by column name; `converter` may be `nil` or a `ScanConverters` slice; honors context row cap |
| `QueryCallback(ctx, callback, query, args...) error`                            | Invoke a reflection-matched callback function for each row                                                            |
| `QueryStructCallback[S](ctx, callback, query, args...) error`                   | Invoke a typed `func(S) error` callback for each row                                                                  |

### Scan converters

Scan converters transform raw `driver.Value` values during scanning so driver-specific types can be normalized before reaching application code or a JSON encoder. `QueryRowsAsMapSlice`, `Row.ScanMap`, and `Row.ScanValues` accept a converter (use `ScanConverters` to chain several). All identifiers below are aliased from `sqldb`.

| Identifier                                          | Description                                                                                           |
| --------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| `ScanConverter`                                     | Interface with `ConvertValue(driver.Value) (any, bool)`                                               |
| `ScanConverterFunc`                                 | Function adapter implementing `ScanConverter`                                                         |
| `ScanConverters`                                    | Slice of `ScanConverter` tried in order                                                               |
| `ScanConvertValueOrUnchanged(value, converters...)` | Apply the first matching converter or return `value` unchanged                                        |
| `BytesToStringScanConverter(hexPrefix)`             | `[]byte` → string (valid UTF-8 passthrough, otherwise `hexPrefix + uppercase hex`, e.g. `\xDEADBEEF`) |
| `TimeToStringScanConverter(layout)`                 | `time.Time` → formatted string using the given layout                                                 |

```go
rows, err := db.QueryRowsAsMapSlice(ctx,
    db.ScanConverters{
        db.BytesToStringScanConverter(`\x`),
        db.TimeToStringScanConverter(time.DateTime),
    },
    `SELECT id, name, data, created_at FROM public.event`,
)
```

### Exec

| Function                                                    | Description                                                         |
| ----------------------------------------------------------- | ------------------------------------------------------------------- |
| `Exec(ctx, query, args...) error`                           | Execute a statement without returning rows                          |
| `ExecRowsAffected(ctx, query, args...) (int64, error)`      | Execute a statement and return the number of affected rows          |
| `ExecStmt(ctx, query) (func, closeStmt, error)`             | Prepared statement returning a reusable `Exec` function             |
| `ExecRowsAffectedStmt(ctx, query) (func, closeStmt, error)` | Prepared statement returning a reusable `ExecRowsAffected` function |

### Insert

| Function                                                                          | Description                                                                                                                                             |
| --------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Insert(ctx, table, values) error`                                                | Insert a row from a `Values` map                                                                                                                        |
| `InsertUnique(ctx, table, values, conflictTarget) (bool, error)`                  | Insert with conflict handling; `conflictTarget` is a static comma-separated column list (no `ON CONFLICT` / `MERGE` keyword). Returns whether inserted. |
| `InsertReturning(ctx, table, values, returningColumns) *sqldb.Row`                | Insert with `RETURNING`; `returningColumns` is a static column/expression list without the `RETURNING` keyword (requires `ReturningQueryBuilder`)       |
| `InsertRowStruct(ctx, rowStruct, options...) error`                               | Insert a struct                                                                                                                                         |
| `InsertRowStructStmt[S](ctx, options...) (func, closeStmt, error)`                | Prepared statement for inserting structs                                                                                                                |
| `InsertUniqueRowStruct(ctx, rowStruct, conflictTarget, options...) (bool, error)` | Insert a struct with conflict handling (`conflictTarget` = comma-separated column list only, no clause keyword)                                         |
| `InsertRowStructs[S](ctx, rowStructs, options...) error`                          | Batch insert a slice of structs                                                                                                                         |

### Update

| Function                                                                                        | Description                                                                                                                                  |
| ----------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| `Update(ctx, table, values, whereCondition, args...) error`                                     | Update rows from a `Values` map; `whereCondition` is the static boolean expression after `WHERE` (without the keyword). Pass data in `args`. |
| `UpdateReturningRow(ctx, table, values, returningColumns, whereCondition, args...) *sqldb.Row`  | Update and return a single `RETURNING` row (requires `ReturningQueryBuilder`; omit `RETURNING` and `WHERE` keywords)                         |
| `UpdateReturningRows(ctx, table, values, returningColumns, whereCondition, args...) sqldb.Rows` | Update and return multiple `RETURNING` rows (requires `ReturningQueryBuilder`; omit `RETURNING` and `WHERE` keywords)                        |
| `UpdateRowStruct(ctx, rowStruct, options...) error`                                             | Update a row from a struct (`WHERE` built from primary key fields)                                                                           |
| `UpdateRowStructStmt[S](ctx, options...) (func, closeStmt, error)`                              | Prepared statement for updating structs                                                                                                      |
| `UpdateRowStructs[S](ctx, rowStructs, options...) error`                                        | Batch update a slice of structs                                                                                                              |

### Delete

| Function                                               | Description                                                                                         |
| ------------------------------------------------------ | --------------------------------------------------------------------------------------------------- |
| `DeleteRowStruct(ctx, rowStruct) error`                | Delete a row matching a struct's primary key; returns wrapped `sql.ErrNoRows` if no row affected    |
| `DeleteRowStructStmt[S](ctx) (func, closeStmt, error)` | Prepared statement for deleting structs; `deleteFunc` returns wrapped `sql.ErrNoRows` if 0 affected |
| `DeleteRowStructs[S](ctx, rowStructs) error`           | Batch delete a slice of structs; returns wrapped `sql.ErrNoRows` if any struct has no matching row  |

### Upsert

| Function                                                           | Description                                       |
| ------------------------------------------------------------------ | ------------------------------------------------- |
| `UpsertRowStruct(ctx, rowStruct, options...) error`                | Insert or update a struct on primary key conflict |
| `UpsertRowStructStmt[S](ctx, options...) (func, closeStmt, error)` | Prepared statement for upserting structs          |
| `UpsertRowStructs[S](ctx, rowStructs, options...) error`           | Batch upsert a slice of structs                   |

### Query options and aliases

All identifiers below are re-exported from `sqldb` so common callers do not need to import both packages. (Struct-field-name filters `sqldb.IgnoreStructFields` and `sqldb.OnlyStructFields` live in the root `sqldb` package.)

| Identifier                                    | Description                                                    |
| --------------------------------------------- | -------------------------------------------------------------- |
| `TableName`                                   | Struct field embedded to declare the table name via a `db` tag |
| `Values`                                      | Map of column names to values (`map[string]any`)               |
| `QueryOption`                                 | Base interface for struct query options                        |
| `ColumnInfo`                                  | Column metadata struct                                         |
| `ColumnFilter`                                | `QueryOption` interface deciding whether a column is ignored   |
| `IgnoreColumnFunc`                            | Function adapter implementing `ColumnFilter`                   |
| `QueryOptionsIgnoreColumn(column, opts) bool` | Reports whether any `ColumnFilter` in `opts` ignores `column`  |
| `IgnoreColumns(names...) IgnoreColumnFunc`    | Ignore the named columns                                       |
| `OnlyColumns(names...) IgnoreColumnFunc`      | Include only the named columns                                 |
| `IgnoreHasDefault`                            | Ignore columns tagged with `,default`                          |
| `IgnorePrimaryKey`                            | Ignore columns tagged with `,primarykey`                       |
| `IgnoreReadOnly`                              | Ignore columns tagged with `,readonly`                         |
| `OnlyPrimaryKey`                              | Include only primary key columns                               |

### Transactions

| Function                                                               | Description                                               |
| ---------------------------------------------------------------------- | --------------------------------------------------------- |
| `Transaction(ctx, txFunc) error`                                       | Execute within a transaction (reuses parent if nested)    |
| `TransactionResult[T](ctx, txFunc) (T, error)`                         | Transaction returning a value                             |
| `TransactionOpts(ctx, opts, txFunc) error`                             | Transaction with explicit `*sql.TxOptions`                |
| `TransactionOptsResult[T](ctx, opts, txFunc) (T, error)`               | Transaction with options returning a value                |
| `TransactionReadOnly(ctx, txFunc) error`                               | Read-only transaction                                     |
| `TransactionReadOnlyResult[T](ctx, txFunc) (T, error)`                 | Read-only transaction returning a value                   |
| `IsolatedTransaction(ctx, txFunc) error`                               | Always starts a new transaction, even when already in one |
| `IsolatedTransactionResult[T](ctx, txFunc) (T, error)`                 | Isolated transaction returning a value                    |
| `SerializedTransaction(ctx, txFunc) error`                             | Serializable isolation with automatic retry on conflict   |
| `SerializedTransactionResult[T](ctx, txFunc) (T, error)`               | Serialized transaction returning a value                  |
| `TransactionSavepoint(ctx, txFunc) error`                              | Savepoint for nested partial rollback in a transaction    |
| `TransactionSavepointResult[T](ctx, txFunc) (T, error)`                | Savepoint transaction returning a value                   |
| `OptionalTransaction(ctx, useTransaction, txFunc) error`               | Conditionally wrap in a transaction                       |
| `OptionalTransactionResult[T](ctx, useTransaction, txFunc) (T, error)` | Conditional transaction returning a value                 |
| `DebugNoTransaction(ctx, txFunc) error`                                | Execute without a transaction (for debugging)             |
| `DebugNoTransactionResult[T](ctx, txFunc) (T, error)`                  | No-transaction debug wrapper returning a value            |

### Transaction utilities

| Function / Variable                                 | Description                                                                    |
| --------------------------------------------------- | ------------------------------------------------------------------------------ |
| `IsTransaction(ctx) bool`                           | Reports whether `ctx` carries an active transaction                            |
| `IsSerializedTransaction(ctx) bool`                 | Reports whether `ctx` is inside a `SerializedTransaction`                      |
| `SerializedTransactionRetries`                      | Package variable controlling retry attempts for `SerializedTransaction` (`10`) |
| `ValidateWithinTransaction(ctx) error`              | Returns `sqldb.ErrNotWithinTransaction` if not in a transaction                |
| `ValidateNotWithinTransaction(ctx) error`           | Returns `sqldb.ErrWithinTransaction` if in a transaction                       |
| `ContextWithoutTransactions(ctx) context.Context`   | Disables transaction handling for this context                                 |
| `IsContextWithoutTransactions(ctx) bool`            | Reports whether transactions are disabled on this context                      |
| `ContextWithSavepointFunc(ctx, fn) context.Context` | Injects a custom savepoint-naming function (useful for deterministic tests)    |

### Pinned connections

| Function                                          | Description                                                                                                                                |
| ------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| `PinnedConn(ctx, pinnedFunc) error`               | Run a callback on one dedicated session (e.g. for `pg_advisory_lock`); passes an active transaction or pinned connection through unchanged |
| `PinnedConnResult[T](ctx, pinnedFunc) (T, error)` | Pinned-session callback returning a value                                                                                                  |

### Schema introspection

Thin wrappers over `sqldb.Information` resolving the connection from `ctx`. Vendor-specific catalog sources and caveats are documented in each driver's README.

| Function                                                  | Description                                                                     |
| --------------------------------------------------------- | ------------------------------------------------------------------------------- |
| `Schemas(ctx) ([]string, error)`                          | Schemas (or databases, on MySQL/MariaDB) visible to the connected user          |
| `CurrentSchema(ctx) (string, error)`                      | Current default schema used to resolve unqualified identifiers                  |
| `Tables(ctx, schema...) ([]string, error)`                | Schema-qualified base table names, optionally filtered by schema                |
| `TableExists(ctx, table) (bool, error)`                   | Reports whether a base table with the given name exists                         |
| `Views(ctx, schema...) ([]string, error)`                 | Schema-qualified view names, optionally filtered by schema                      |
| `ViewExists(ctx, view) (bool, error)`                     | Reports whether a view with the given name exists                               |
| `Columns(ctx, tableOrView) ([]ColumnInfo, error)`         | Column metadata for a table or view in catalog order                            |
| `ColumnExists(ctx, tableOrView, column) (bool, error)`    | Reports whether a column exists on the given table or view                      |
| `PrimaryKey(ctx, table) ([]string, error)`                | Primary key column names in constraint-declaration order                        |
| `ForeignKeys(ctx, table) ([]sqldb.ForeignKeyInfo, error)` | Foreign key constraints declared on the given table                             |
| `Routines(ctx, schema...) ([]string, error)`              | Schema-qualified `name(argtypes)` signatures of stored functions and procedures |
| `RoutineExists(ctx, routine) (bool, error)`               | Matches by signature (when containing parentheses) or by name (without)         |

### Listen/Notify

| Function                                                    | Description                                                               |
| ----------------------------------------------------------- | ------------------------------------------------------------------------- |
| `ListenOnChannel(ctx, channel, onNotify, onUnlisten) error` | Subscribe to PostgreSQL `NOTIFY` (`errors.ErrUnsupported` if unsupported) |
| `UnlistenChannel(ctx, channel) error`                       | Unsubscribe from a channel (`errors.ErrUnsupported` if unsupported)       |
| `IsListeningOnChannel(ctx, channel) bool`                   | Reports whether listening on a channel (`false` if unsupported)           |

### Errors

| Function                                   | Description                                                    |
| ------------------------------------------ | -------------------------------------------------------------- |
| `ReplaceErrNoRows(err, replacement) error` | Replace `sql.ErrNoRows` with a custom error or `nil`           |
| `IsOtherThanErrNoRows(err) bool`           | Reports whether `err` is non-nil and does not wrap `ErrNoRows` |
| `UnwrapErrorWithQuery(err) error`          | Strip query wrapping from `err` while keeping sibling errors   |

### Other

| Function                                                      | Description                                                 |
| ------------------------------------------------------------- | ----------------------------------------------------------- |
| `CurrentTimestamp(ctx) time.Time`                             | Return the current database timestamp                       |
| `Prepare(ctx, query) (sqldb.Stmt, error)`                     | Prepare a statement with query-error wrapping               |
| `NewMockConn(ctx) *sqldb.MockConn`                            | Create a `MockConn` using the context's `QueryFormatter`    |
| `NewMockStructRows[S](ctx, rows...) *sqldb.MockStructRows[S]` | Create mock rows from structs using the context's reflector |
