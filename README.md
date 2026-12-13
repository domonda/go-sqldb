# go-sqldb

[![Go Reference](https://pkg.go.dev/badge/github.com/domonda/go-sqldb.svg)](https://pkg.go.dev/github.com/domonda/go-sqldb) [![Go Report Card](https://goreportcard.com/badge/github.com/domonda/go-sqldb)](https://goreportcard.com/report/github.com/domonda/go-sqldb) [![Go](https://github.com/domonda/go-sqldb/actions/workflows/go.yml/badge.svg)](https://github.com/domonda/go-sqldb/actions/workflows/go.yml) [![Go version](https://img.shields.io/github/go-mod/go-version/domonda/go-sqldb)](https://github.com/domonda/go-sqldb) [![license](https://img.shields.io/badge/license-MIT-red.svg?style=flat)](https://github.com/domonda/go-sqldb/blob/master/LICENSE)

**go-sqldb** is a driver-agnostic SQL database library for Go (1.26+) that pairs raw SQL with reflection-based struct mapping, context-carried transactions, portable error mapping, and native schema introspection across PostgreSQL, MySQL/MariaDB, SQL Server, SQLite, and Oracle.

## Installation

Install the core module together with the driver module(s) you need:

```bash
go get github.com/domonda/go-sqldb
go get github.com/domonda/go-sqldb/pqconn     # PostgreSQL
go get github.com/domonda/go-sqldb/mysqlconn  # MySQL / MariaDB
go get github.com/domonda/go-sqldb/mssqlconn  # Microsoft SQL Server
go get github.com/domonda/go-sqldb/sqliteconn # SQLite
go get github.com/domonda/go-sqldb/oraconn    # Oracle Database
```

## Table of contents

- [Philosophy](#philosophy)
- [Database drivers](#database-drivers)
  - [Feature matrix](#feature-matrix)
- [Usage](#usage)
  - [Creating a connection](#creating-a-connection)
  - [Struct field mapping](#struct-field-mapping)
  - [Column and struct field mismatch behavior](#column-and-struct-field-mismatch-behavior)
  - [Type wrappers](#type-wrappers)
  - [Exec and ExecRowsAffected](#exec-and-execrowsaffected)
  - [Querying a single row](#querying-a-single-row)
  - [Querying a single row by primary key](#querying-a-single-row-by-primary-key)
  - [Querying multiple rows](#querying-multiple-rows)
  - [Capping multi-row queries with `ContextWithMaxNumRows`](#capping-multi-row-queries-with-contextwithmaxnumrows)
  - [Per-row callbacks (`QueryCallback`, `QueryStructCallback`)](#per-row-callbacks-querycallback-querystructcallback)
  - [Insert](#insert)
  - [Update](#update)
  - [Upsert](#upsert)
  - [Delete](#delete)
  - [Query options](#query-options)
  - [Transactions](#transactions)
  - [Prepared statements](#prepared-statements)
  - [LISTEN/NOTIFY (PostgreSQL)](#listennotify-postgresql)
  - [Pinned connections (session-scoped state)](#pinned-connections-session-scoped-state)
- [Security model](#security-model)
  - [Raw SQL fragments](#raw-sql-fragments)
  - [Redacting secret arguments in logs and errors](#redacting-secret-arguments-in-logs-and-errors)
- [Query builders](#query-builders)
  - [`QueryBuilder` — standard SQL](#querybuilder--standard-sql)
  - [`UpsertQueryBuilder` — driver-specific upsert](#upsertquerybuilder--driver-specific-upsert)
  - [`ReturningQueryBuilder` — RETURNING clause](#returningquerybuilder--returning-clause)
  - [Configuring the query builder](#configuring-the-query-builder)
- [Generic errors](#generic-errors)
  - [Error mapping matrix](#error-mapping-matrix)
- [Schema introspection](#schema-introspection)
- [Low-level API](#low-level-api)
- [Internal caching and performance](#internal-caching-and-performance)
  - [Struct reflection and query caching](#struct-reflection-and-query-caching)
  - [Batch insert optimization (`InsertRowStructs`)](#batch-insert-optimization-insertrowstructs)
  - [Batch update, upsert, and delete (`UpdateRowStructs`, `UpsertRowStructs`, `DeleteRowStructs`)](#batch-update-upsert-and-delete-updaterowstructs-upsertrowstructs-deleterowstructs)
  - [Transaction nesting avoidance](#transaction-nesting-avoidance)
- [Testing](#testing)
  - [MockConn for unit tests](#mockconn-for-unit-tests)
  - [Integration tests](#integration-tests)
  - [Shared test suite (`conntest`)](#shared-test-suite-conntest)
- [History](#history)
- [Versioning](#versioning)
- [License](#license)

---

## Philosophy

- **SQL-first struct mapping**: Use reflection to map database rows to and from Go structs without hiding SQL behind a heavy ORM.
- **Composable transactions**: Run transactions inside callback functions that compose and nest cleanly.
- **Driver-agnostic**: Program against the common `Connection` interface and swap database drivers without rewriting business logic.
- **Context-carried state**: Pass connections and active transactions down call chains via `context.Context` using the [`db`](db/README.md) package.

---

## Database drivers

Each driver lives in its own Go module so applications only pull in the database driver they actually use.

| Database      | Package                                                                   | Documentation                                | Underlying driver                                                          |
| ------------- | ------------------------------------------------------------------------- | -------------------------------------------- | -------------------------------------------------------------------------- |
| PostgreSQL    | [`pqconn`](https://pkg.go.dev/github.com/domonda/go-sqldb/pqconn)         | [pqconn/README.md](pqconn/README.md)         | [github.com/lib/pq](https://github.com/lib/pq)                             |
| MySQL/MariaDB | [`mysqlconn`](https://pkg.go.dev/github.com/domonda/go-sqldb/mysqlconn)   | [mysqlconn/README.md](mysqlconn/README.md)   | [github.com/go-sql-driver/mysql](https://github.com/go-sql-driver/mysql)   |
| MS SQL Server | [`mssqlconn`](https://pkg.go.dev/github.com/domonda/go-sqldb/mssqlconn)   | [mssqlconn/README.md](mssqlconn/README.md)   | [github.com/microsoft/go-mssqldb](https://github.com/microsoft/go-mssqldb) |
| SQLite        | [`sqliteconn`](https://pkg.go.dev/github.com/domonda/go-sqldb/sqliteconn) | [sqliteconn/README.md](sqliteconn/README.md) | [zombiezen.com/go/sqlite](https://pkg.go.dev/zombiezen.com/go/sqlite)      |
| Oracle        | [`oraconn`](https://pkg.go.dev/github.com/domonda/go-sqldb/oraconn)       | [oraconn/README.md](oraconn/README.md)       | [github.com/sijms/go-ora/v2](https://github.com/sijms/go-ora)              |

### Feature matrix

| Feature                                  | `pqconn`                            | `mysqlconn`           | `mssqlconn`         | `sqliteconn`                                               | `oraconn`                           |
| ---------------------------------------- | ----------------------------------- | --------------------- | ------------------- | ---------------------------------------------------------- | ----------------------------------- |
| Underlying driver                        | `lib/pq`                            | `go-sql-driver/mysql` | `go-mssqldb`        | `zombiezen.com/go/sqlite`                                  | `go-ora/v2`                         |
| Placeholder style                        | `$1`, `$2`, …                       | `?`, `?`, …           | `@p1`, `@p2`, …     | `?1`, `?2`, …                                              | `:1`, `:2`, …                       |
| Max query arguments                      | 65,535                              | 65,535                | 2,100               | 32,766                                                     | 65,535                              |
| Identifier quoting                       | `"double quotes"`                   | `` `backticks` ``     | `[brackets]`        | `"double quotes"`                                          | `"double quotes"`                   |
| Default isolation level                  | Read Committed                      | Repeatable Read       | Read Committed      | Serializable                                               | Read Committed                      |
| `Connection`                             | yes                                 | yes                   | yes                 | yes                                                        | yes                                 |
| `ListenerConnection`                     | yes                                 | —                     | —                   | —                                                          | —                                   |
| `ConnPinner`                             | yes                                 | yes                   | yes                 | —                                                          | yes                                 |
| Transactions                             | yes                                 | yes                   | yes                 | yes                                                        | yes                                 |
| Nested `Begin` uses savepoint            | —                                   | —                     | —                   | yes                                                        | —                                   |
| `db.TransactionSavepoint`                | yes                                 | yes                   | —                   | yes                                                        | —                                   |
| Constraint error mapping                 | yes                                 | yes                   | yes                 | yes                                                        | yes                                 |
| Array column support                     | yes                                 | —                     | —                   | —                                                          | —                                   |
| JSON column type                         | `json`, `jsonb`                     | `json`                | —                   | `json`, `jsonb`                                            | `json`                              |
| Prepared statements                      | yes                                 | yes                   | yes                 | yes                                                        | yes                                 |
| `ExecRowsAffected`                       | yes                                 | yes                   | yes                 | yes                                                        | yes                                 |
| `QueryBuilder`                           | yes                                 | yes                   | yes                 | yes                                                        | yes                                 |
| `UpsertQueryBuilder`                     | yes                                 | yes                   | yes                 | yes                                                        | yes                                 |
| `ReturningQueryBuilder`                  | yes                                 | —                     | —                   | yes                                                        | —                                   |
| `Information.Schemas`                    | yes (`pg_namespace`)                | yes (databases)       | yes (`sys.schemas`) | attached DBs                                               | yes (`ALL_USERS`)                   |
| `Information.CurrentSchema`              | yes                                 | yes                   | yes                 | always `main`                                              | yes                                 |
| `Information.Tables` / `TableExists`     | yes                                 | yes                   | yes                 | yes                                                        | yes                                 |
| `Information.Views` / `ViewExists`       | yes                                 | yes                   | yes                 | yes                                                        | yes                                 |
| `Information.Columns` / `ColumnExists`   | yes                                 | yes                   | yes                 | yes (`PRAGMA`)                                             | yes                                 |
| `Information.PrimaryKey`                 | yes                                 | yes                   | yes                 | yes                                                        | yes                                 |
| `Information.ForeignKeys`                | yes                                 | yes                   | yes                 | yes ([caveats](sqliteconn/README.md#schema-introspection)) | yes (`OnUpdate` always `NO ACTION`) |
| `Information.Routines` / `RoutineExists` | yes (overloads as separate entries) | yes                   | yes                 | — (`ErrUnsupported`)                                       | yes (top-level only)                |

**Notes:**

- **Nested `Begin` uses savepoint**: Only `sqliteconn` turns nested `Begin` calls into SQL `SAVEPOINT` / `RELEASE` commands. All other real drivers open a separate transaction on the underlying pool.
- **`db.TransactionSavepoint`**: Issues standard SQL `SAVEPOINT` / `ROLLBACK TO` / `RELEASE SAVEPOINT` statements inside an active transaction (supported on PostgreSQL, MySQL/MariaDB, and SQLite; SQL Server uses `SAVE TRANSACTION` and Oracle does not support `RELEASE SAVEPOINT`).
- **`MockConn`**: In-memory mock for unit tests without a running database. Supports pre-registered results, custom callbacks, and full call recording.
- **`ErrConn`**: Dummy connection whose methods (except `Close`) return a stored error. Useful for testing error-handling paths and as the uninitialized default in `db`.

---

## Usage

The recommended entry point is [`github.com/domonda/go-sqldb/db`](https://pkg.go.dev/github.com/domonda/go-sqldb/db). Every function takes `ctx context.Context` first and resolves the connection automatically: first from `ctx` (such as a transaction injected by `db.Transaction` or a mock injected by `db.ContextWithConn`), falling back to the global connection set with `db.SetConn`.

See the [`db` package README](db/README.md) for the complete function reference.

### Creating a connection

```go
config := &sqldb.Config{
    Driver:   pqconn.Driver, // "postgres"
    Host:     "localhost",
    User:     "postgres",
    Database: "demo",
    Extra:    map[string]string{"sslmode": "disable"},
}

conn, err := pqconn.Connect(ctx, config)
if err != nil {
    panic(err)
}
defer conn.Close()

// Set as the global connection used by the db package
db.SetConn(conn)
```

### Struct field mapping

The default `StructReflector` maps exported struct fields to database columns via the `db` struct tag:

```go
type User struct {
    ID       uu.ID  `db:"id,primarykey"`
    Email    string `db:"email"`
    Name     string `db:"name"`
    Internal string `db:"-"` // ignored
}
```

Available tag options:

| Tag                           | Meaning                                                           |
| ----------------------------- | ----------------------------------------------------------------- |
| `db:"column_name"`            | Map field to `column_name`                                        |
| `db:"column_name,primarykey"` | Mark as primary key (required for update, upsert, delete)         |
| `db:"column_name,readonly"`   | Excluded automatically from INSERT, UPDATE, and UPSERT            |
| `db:"column_name,default"`    | Has a database default; can be skipped with `db.IgnoreHasDefault` |
| `db:"-"`                      | Ignore field entirely                                             |

For struct-based CRUD operations (`QueryRowStruct`, `InsertRowStruct`, `UpdateRowStruct`, `UpsertRowStruct`, `DeleteRowStruct`), embed `db.TableName` with a `db` tag specifying the target table:

```go
type User struct {
    db.TableName `db:"public.user"`

    ID        uu.ID     `db:"id,primarykey,default"`
    Email     string    `db:"email"`
    Name      string    `db:"name"`
    CreatedAt time.Time `db:"created_at,readonly,default"`
}
```

To customize tag names or map untagged fields automatically, configure a `TaggedStructReflector` globally or per context:

```go
reflector := &sqldb.TaggedStructReflector{
    NameTag:          "col",              // Use "col" tag instead of "db"
    Ignore:           "_ignore_",         // Ignore fields with this value
    PrimaryKey:       "pk",
    ReadOnly:         "readonly",
    Default:          "default",
    UntaggedNameFunc: sqldb.ToSnakeCase,  // Convert untagged fields to snake_case
}

// Set globally
db.SetStructReflector(reflector)

// Or override per context
ctx = db.ContextWithStructReflector(ctx, reflector)
```

### Column and struct field mismatch behavior

By default, result columns and mapped struct fields do not need to match one-to-one:

- **Fewer result columns than struct fields**: Unmatched struct fields are silently skipped and keep their existing values. You can run `SELECT col1, col2 FROM ...` into a 10-field struct and only `col1` and `col2` are populated.
- **Extra result columns not mapped on the struct**: Unmapped columns are silently discarded, making `SELECT *` safe with partial structs.

To turn either mismatch into an error, enable strict flags on `TaggedStructReflector`:

```go
reflector := sqldb.NewTaggedStructReflector()
reflector.FailOnUnmappedColumns = true      // Error on query columns missing from struct
reflector.FailOnUnmappedStructFields = true // Error on struct fields missing from query
db.SetStructReflector(reflector)
```

Enabling both flags enforces strict bidirectional matching between query results and Go structs.

### Type wrappers

A `TypeWrapper` customizes how Go types are read from and written to database columns via two methods:

- `WrapAsScanner(val reflect.Value) sql.Scanner` — called when scanning into a struct field.
- `WrapAsValuer(val reflect.Value) driver.Valuer` — called when extracting a struct field value for writing.

Both return `nil` if the wrapper does not handle the field's type, allowing multiple wrappers to be composed in order.

Register type wrappers when constructing a reflector or by setting `TypeWrappers`:

```go
reflector := sqldb.NewTaggedStructReflector(
    sqldb.MailAddressTypeWrapper{},
    myCustomTypeWrapper{},
)
db.SetStructReflector(reflector)
```

#### Built-in type wrappers

| Type wrapper             | Handles                         | Scanner behavior                                                 | Valuer behavior                     |
| ------------------------ | ------------------------------- | ---------------------------------------------------------------- | ----------------------------------- |
| `MailAddressTypeWrapper` | `mail.Address`, `*mail.Address` | Parses RFC 5322 address via `mail.ParseAddress`; NULL → zero/nil | `mail.Address.String()`; nil → NULL |

#### Driver-level wrapping

Some conversions are handled directly by the driver rather than `TypeWrapper`. For example, `pqconn` automatically wraps Go slices and arrays with `pq.Array()` for both query arguments and scan destinations, so PostgreSQL array columns work without a type wrapper. This applies to all slices and arrays except `[]byte` (which maps to strings/`bytea`) and types that already implement `driver.Valuer` or `sql.Scanner`.

#### Implementing a custom type wrapper

```go
type moneyTypeWrapper struct{}

func (moneyTypeWrapper) WrapAsScanner(val reflect.Value) sql.Scanner {
    if val.Type() != reflect.TypeFor[Money]() {
        return nil // not handled
    }
    return &moneyScanner{ptr: val.Addr().Interface().(*Money)}
}

func (moneyTypeWrapper) WrapAsValuer(val reflect.Value) driver.Valuer {
    if val.Type() != reflect.TypeFor[Money]() {
        return nil // not handled
    }
    return moneyValuer{val: val.Interface().(Money)}
}
```

### Exec and ExecRowsAffected

```go
err := db.Exec(ctx, `DELETE FROM public.user WHERE id = $1`, userID)

n, err := db.ExecRowsAffected(ctx,
    `UPDATE public.user SET name = $1 WHERE active = $2`,
    "Inactive", false,
)
fmt.Printf("%d rows updated\n", n)
```

### Querying a single row

```go
// Scan into a struct
user, err := db.QueryRowAs[User](ctx,
    `SELECT * FROM public.user WHERE id = $1`, userID,
)

// Scan a scalar value
count, err := db.QueryRowAs[int](ctx, `SELECT count(*) FROM public.user`)

// Return a default value instead of sql.ErrNoRows
user, err = db.QueryRowAsOr(ctx, defaultUser,
    `SELECT * FROM public.user WHERE id = $1`, userID,
)

// Scan 2 to 5 scalar columns without defining a struct (QueryRowAs2 .. QueryRowAs5)
name, email, err := db.QueryRowAs2[string, string](ctx,
    `SELECT name, email FROM public.user WHERE id = $1`, userID,
)

// Low-level: scan into individual variables
var (
    name  string
    email string
)
err = db.QueryRow(ctx,
    `SELECT name, email FROM public.user WHERE id = $1`, userID,
).Scan(&name, &email)

// Low-level: scan the whole row into a struct pointer variable
var user *User
err = db.QueryRow(ctx,
    `SELECT * FROM public.user WHERE id = $1`, userID,
).Scan(&user)
```

When `Scan` gets a single destination that is a pointer to a struct which does not
implement `sql.Scanner`, the result columns are scanned into the struct fields
instead of into one column value. A pointer to a struct pointer (`**User` as above)
works too: a nil struct pointer is allocated and only assigned after a successful
scan, while a non-nil one is scanned into in place without being reset first, so
struct fields without a corresponding result column keep their current values.

### Querying a single row by primary key

For structs that embed `db.TableName`:

```go
user, err := db.QueryRowStruct[User](ctx, userID)

// Return a default value instead of sql.ErrNoRows
user, err = db.QueryRowStructOr(ctx, defaultUser, userID)
```

### Querying multiple rows

```go
// Query into a slice of structs
users, err := db.QueryRowsAsSlice[User](ctx, `SELECT * FROM public.user`)

// Query a single column into a scalar slice
emails, err := db.QueryRowsAsSlice[string](ctx, `SELECT email FROM public.user`)
```

### Capping multi-row queries with `ContextWithMaxNumRows`

Every multi-row slice-returning function in `db` (`QueryRowsAsSlice`, `QueryRowsAsStrings`, `QueryRowsAsMapSlice`) honors an optional per-context row cap. Set a generous finite cap at a request or job boundary as an application-side safety net against unexpectedly huge result sets. (Keep using SQL `LIMIT` when business logic requires a specific limit.)

```go
// Apply a 1,000-row safety net for the whole request.
ctx = db.ContextWithMaxNumRows(ctx, 1000)

users, err := db.QueryRowsAsSlice[User](ctx, `SELECT * FROM public.user`)
if err != nil {
    var capped db.ErrMaxNumRowsExceeded
    if errors.As(err, &capped) {
        // users contains the first 1,000 rows scanned before the cap was hit.
        // Decide whether to consume the partial result or fail the operation.
    }
    return err
}
```

Row cap semantics:

- **`db.UnlimitedMaxNumRows`** (default; any negative integer): disables the cap.
- **`0`**: hard cap permitting no data rows. A non-empty result returns an empty slice and `db.ErrMaxNumRowsExceeded`; an empty result returns an empty slice and `nil`.
- **Positive `N`**: scans up to `N` rows. If the driver yields an `(N+1)`th row, scanning stops and returns the `N` scanned rows alongside a wrapped `db.ErrMaxNumRowsExceeded`.

The cap propagates through nested `Transaction` callbacks and helper functions. Wrap a child context with `ContextWithMaxNumRows` to tighten, loosen, or remove (`UnlimitedMaxNumRows`) the cap for a subtree.

### Per-row callbacks (`QueryCallback`, `QueryStructCallback`)

Stream rows one by one without buffering the full result set in memory:

```go
// Callback arguments are scanned from columns via reflection
err = db.QueryCallback(ctx,
    func(name, email string) {
        fmt.Printf("%q <%s>\n", name, email)
    },
    `SELECT name, email FROM public.user`,
)

// With context and error return
err = db.QueryCallback(ctx,
    func(ctx context.Context, user *User) error {
        return processUser(ctx, user)
    },
    `SELECT * FROM public.user`,
)

// Typed struct callback (generic, no reflection on the callback signature)
err = db.QueryStructCallback[User](ctx,
    func(user User) error {
        return processUser(ctx, user)
    },
    `SELECT * FROM public.user`,
)
```

### Insert

```go
// Insert a struct (table name from embedded db.TableName)
newUser := &User{Name: "Alice", Email: "alice@example.com"}
err = db.InsertRowStruct(ctx, newUser)

// Skip columns with database defaults
err = db.InsertRowStruct(ctx, newUser, db.IgnoreColumns("id", "created_at"))

// Insert using a values map
err = db.Insert(ctx, "public.user", db.Values{
    "name":  "Erik Unger",
    "email": "erik@example.com",
})

// Insert with RETURNING clause (PostgreSQL and SQLite)
var id uu.ID
err = db.InsertReturning(ctx, "public.user", db.Values{
    "name":  "Erik Unger",
    "email": "erik@example.com",
}, "id").Scan(&id)

// Insert or do nothing on conflict.
// Pass only the column list for conflictTarget (no ON CONFLICT / MERGE keyword).
inserted, err := db.InsertUnique(ctx, "public.user", db.Values{
    "email": "erik@example.com",
    "name":  "Erik Unger",
}, "email")

// Batch insert a slice of structs (multi-row INSERT; batches + transaction if exceeding MaxArgs)
err = db.InsertRowStructs(ctx, users)
```

### Update

```go
// Update with a values map and WHERE condition.
// Pass only the boolean expression for whereCondition (without the WHERE keyword).
err = db.Update(ctx, "public.user", db.Values{"name": "New Name"},
    `id = $1`, userID,
)

// Update using a struct (WHERE clause built from primarykey fields)
err = db.UpdateRowStruct(ctx, &user)

// Update only specific columns
err = db.UpdateRowStruct(ctx, &user, db.OnlyColumns("name", "email"))
```

### Upsert

Insert or update on primary key conflict:

```go
// Upsert a struct
err = db.UpsertRowStruct(ctx, &user)

// Upsert while skipping certain columns
err = db.UpsertRowStruct(ctx, &user, db.IgnoreColumns("created_at"))

// Batch upsert a slice of structs
err = db.UpsertRowStructs(ctx, users)
```

### Delete

Delete rows matching a struct's primary key fields (returns a wrapped `sql.ErrNoRows` if no row was affected):

```go
// Delete a single struct row by primary key
err = db.DeleteRowStruct(ctx, &user)

// Batch delete a slice of structs (within a transaction using a prepared statement)
err = db.DeleteRowStructs(ctx, users)
```

### Query options

Control which struct fields are included in insert, update, and upsert operations:

```go
// Filter by column name (in both db and sqldb packages)
db.InsertRowStruct(ctx, &user, db.IgnoreColumns("id", "created_at"))
db.UpdateRowStruct(ctx, &user, db.OnlyColumns("name", "email"))

// Built-in column filters (in both db and sqldb packages)
db.IgnoreHasDefault // Ignore columns with the "default" tag option
db.IgnorePrimaryKey // Ignore primary key columns
db.OnlyPrimaryKey   // Include only primary key columns
db.IgnoreReadOnly   // Ignore read-only columns (applied automatically for insert/update/upsert)

// Filter by Go struct field name (defined in the root sqldb package)
db.InsertRowStruct(ctx, &user, sqldb.IgnoreStructFields("Internal"))
db.UpdateRowStruct(ctx, &user, sqldb.OnlyStructFields("Name", "Email"))
```

### Transactions

Functions called inside a transaction callback automatically receive the transaction connection via `db.Conn(ctx)`—they do not need to know whether they are running in a transaction.

```go
func GetUserOrNil(ctx context.Context, userID uu.ID) (user *User, err error) {
    err = db.QueryRow(ctx,
        `SELECT * FROM public.user WHERE id = $1`, userID,
    ).Scan(&user)
    if err != nil {
        return nil, db.ReplaceErrNoRows(err, nil)
    }
    return user, nil
}

func CreateOrUpdateUser(ctx context.Context, userID uu.ID) error {
    // GetUserOrNil transparently uses the transaction connection
    return db.Transaction(ctx, func(ctx context.Context) error {
        user, err := GetUserOrNil(ctx, userID)
        if err != nil {
            return err
        }
        if user == nil {
            return db.InsertRowStruct(ctx, &User{ID: userID, Name: "New"})
        }
        return db.Exec(ctx, `UPDATE public.user SET name = $1 WHERE id = $2`, "Updated", userID)
    })
}
```

Transaction variants (each also has a `*Result[T]` variant returning `(T, error)`):

```go
// With explicit options
err = db.TransactionOpts(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable}, func(ctx context.Context) error { ... })

// Read-only
err = db.TransactionReadOnly(ctx, func(ctx context.Context) error { ... })

// Return a value from a transaction
user, err := db.TransactionResult[User](ctx, func(ctx context.Context) (User, error) { ... })

// Serializable isolation with automatic retry on serialization failure
err = db.SerializedTransaction(ctx, func(ctx context.Context) error { ... })

// Savepoints for nested partial rollback
err = db.TransactionSavepoint(ctx, func(ctx context.Context) error { ... })

// Force a new independent transaction even when already inside one
err = db.IsolatedTransaction(ctx, func(ctx context.Context) error { ... })

// Skip the transaction (useful for debugging)
err = db.DebugNoTransaction(ctx, func(ctx context.Context) error { ... })
```

### Prepared statements

```go
queryUser, closeStmt, err := db.QueryRowAsStmt[User](ctx, `SELECT * FROM public.user WHERE id = $1`)
if err != nil {
    return err
}
defer closeStmt()

user, err := queryUser(ctx, userID)
```

### LISTEN/NOTIFY (PostgreSQL)

```go
err = db.ListenOnChannel(ctx, "user_changes",
    func(channel, payload string) {
        fmt.Printf("Notification on %s: %s\n", channel, payload)
    },
    func(channel string) {
        fmt.Printf("Unlistened from %s\n", channel)
    },
)

// Later...
err = db.UnlistenChannel(ctx, "user_changes")
```

Calling `ListenOnChannel` multiple times for the same channel registers additional callbacks; callbacks run concurrently in separate goroutines and must be concurrency-safe. `UnlistenChannel` removes all callbacks for that channel. On connections that do not implement `ListenerConnection`, `ListenOnChannel` and `UnlistenChannel` return an error wrapping `errors.ErrUnsupported`. The `pqconn` listener automatically reconnects and resubscribes all channels after a connection drop.

### Pinned connections (session-scoped state)

Session-scoped state—PostgreSQL advisory locks (`pg_advisory_lock`), `SET SESSION` settings, temporary tables, or server-side session variables—lives on a single backend session. A pooled `*sql.DB` cannot preserve this state because consecutive statements may run on different sessions and idle sessions can be reaped by `ConnMaxLifetime` / `ConnMaxIdleTime`.

`ConnPinner` checks out one dedicated `*sql.Conn` and pins it for the lifetime of the returned `PinnedConnection`:

- Every statement runs on the same backend session, and `database/sql` does not reap checked-out sessions.
- `Close` returns the session to the pool (without closing the underlying `*sql.DB`).
- Implemented by `pqconn`, `mysqlconn`, `mssqlconn`, and `oraconn`. Not implemented by `sqliteconn` (which has no pool—its single connection is already one fixed session).

With the `db` package, use `db.PinnedConn` (or `db.PinnedConnResult[T]` to return a value). The session is returned to the pool when the callback exits, even on panic:

```go
err := db.PinnedConn(ctx, func(ctx context.Context) error {
    if err := db.Exec(ctx, /*sql*/ `SELECT pg_advisory_lock($1)`, lockID); err != nil {
        return err
    }
    defer func() {
        // Use a non-canceled context so the session lock is released even if ctx was canceled.
        unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
        defer cancel()
        _ = db.Exec(unlockCtx, /*sql*/ `SELECT pg_advisory_unlock($1)`, lockID)
    }()
    // ... work on the pinned session; a nested db.Transaction inherits it ...
    return nil
})
```

If `ctx` already holds an active transaction or an already-pinned connection, `db.PinnedConn` passes `ctx` through unchanged.

For lower-level use—or when the pinned session must outlive a single callback—call `sqldb.PinConn(ctx, conn)`:

```go
pinned, err := sqldb.PinConn(ctx, conn) // wraps errors.ErrUnsupported if unsupported
if err != nil {
    return err
}
defer pinned.Close() // returns the session to the pool

if err := pinned.Exec(ctx, /*sql*/ `SELECT pg_advisory_lock($1)`, lockID); err != nil {
    return err
}
defer func() {
    unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
    defer cancel()
    _ = pinned.Exec(unlockCtx, /*sql*/ `SELECT pg_advisory_unlock($1)`, lockID)
}()
// ... work relying on the advisory lock ...
```

A `PinnedConnection` is not itself a transaction (`Commit` and `Rollback` return `ErrNotWithinTransaction`), but `Begin` starts a real transaction on that pinned session so it inherits the session state. Transactions deliberately do **not** implement `ConnPinner`, so `sqldb.PinConn` on an active transaction returns `ErrWithinTransaction` instead of checking out an unrelated pool session.

---

## Security model

This library follows the same security model as Go's `database/sql`: SQL strings are trusted source written by the developer, and arguments passed separately are untrusted data bound through driver placeholders.

### Raw SQL fragments

Several functions accept **raw SQL fragments** alongside data arguments. These fragments are concatenated into the generated SQL verbatim and are **never** parameterized or validated. They **must** be static SQL written by the developer and **must never** include external input (HTTP request bodies, query parameters, headers, JSON payloads, filenames, externally populated database values, etc.).

| Parameter          | Functions                                                                                             | Meaning                                                                                                                                                                                                    |
| ------------------ | ----------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `query`            | `QueryRow*`, `QueryRows*`, `QueryCallback*`, `Exec*`                                                  | Full SQL statement.                                                                                                                                                                                        |
| `whereCondition`   | `StdQueryBuilder.Update`, `StdReturningQueryBuilder.UpdateReturning`, `Update`, `UpdateReturningRow*` | Boolean expression after `WHERE`. Do **not** include the `WHERE` keyword.                                                                                                                                  |
| `returningColumns` | `InsertReturning`, `UpdateReturning*`, `StdReturningQueryBuilder.*`                                   | Column or expression list after `RETURNING`. Do **not** include the `RETURNING` keyword.                                                                                                                   |
| `conflictTarget`   | `InsertUnique`, `InsertUniqueRowStruct`, `UpsertQueryBuilder.InsertUnique`                            | Comma-separated uniqueness columns. Each driver translates this to its own syntax (PG/SQLite `ON CONFLICT`, MySQL `ON DUPLICATE KEY UPDATE`, MSSQL/Oracle `MERGE`). Do **not** include any clause keyword. |

Always pass external input through the variadic `args` (or `whereArgs`) slice using the driver's placeholder syntax (`$1, $2, ...` for PostgreSQL, `?1, ?2, ...` for SQLite, `?` for MySQL, `@p1, @p2, ...` for SQL Server, `:1, :2, ...` for Oracle).

**SAFE:**

```go
err := db.Update(ctx, "public.user",
    db.Values{"name": newName},
    "id = $1 AND tenant_id = $2",
    userID, tenantID,
)
```

**UNSAFE — DO NOT DO THIS:**

```go
// SQL injection: filter is attacker-controlled
err := db.Update(ctx, "public.user",
    db.Values{"name": newName},
    filter,
)
```

Table and column names are validated by the `QueryFormatter`: every built-in formatter (standard, PostgreSQL, MySQL, MSSQL, SQLite, and Oracle) rejects identifiers that do not match a conservative regex and escapes them using the vendor's quoting rules. `Values` map keys and `db:"..."` struct tags become column identifiers and must also be static developer-chosen strings.

### Redacting secret arguments in logs and errors

When a query fails, `WrapErrorWithQuery` calls `FormatQuery` to include the SQL statement in the error message—which often ends up in logs. Three opt-in layers prevent secrets (passwords, API keys, tokens, PII) from leaking, each withholding more than the previous one:

| Layer                                            | Error message contains      |
| ------------------------------------------------ | --------------------------- |
| `sqldb.KeepSecret`                               | query, secret args redacted |
| `sqldb.ConnectionWithoutPlaceholderSubstitution` | query, args withheld        |
| `sqldb.ConnectionWithoutQueryInErrors`           | only the driver error       |

1. **`sqldb.KeepSecret` (recommended, per argument)**: Wrap sensitive arguments individually. `FormatValue` renders them as `'***REDACTED***'` in every formatted query—including inside `db.Transaction` and across driver wrappers—while the underlying `driver.Valuer` / `sql.Scanner` still passes the real value to the database.

   ```go
   err := db.Exec(ctx,
       /*sql*/ `UPDATE public.user SET password_hash = $1 WHERE id = $2`,
       sqldb.KeepSecret(passwordHash), // $1
       userID,                         // $2
   )
   // error message: ... from query: UPDATE public.user
   //                 SET password_hash = '***REDACTED***' WHERE id = '...'
   ```

   `sqldb.Secret` shares the same interface shape as [`errs.Secret`][go-errs-secret] from [github.com/domonda/go-errs](https://github.com/domonda/go-errs) (`Secret() any` and redacted `String()`), so `sqldb.KeepSecret` values work wherever `errs.Secret` is expected. Because `go-sqldb` does not import `go-errs`, this compatibility is by convention rather than compile-checked. Note that `errs.KeepSecret` values do not implement `driver.Valuer` / `sql.Scanner` and cannot be passed directly as query arguments—use `sqldb.KeepSecret` for database calls.

   [go-errs-secret]: https://pkg.go.dev/github.com/domonda/go-errs#Secret

2. **`sqldb.ConnectionWithoutPlaceholderSubstitution` (connection-wide)**: Wrap a `Connection` so placeholders stay literal in all formatted output. The wrapper persists across `Connection.Begin`, so transactions started from it inherit the same protection.

   ```go
   conn := pqconn.MustConnect(ctx, cfg)
   db.SetConn(sqldb.ConnectionWithoutPlaceholderSubstitution(conn))
   // errors now read: ... from query: UPDATE public.user
   //                  SET password_hash = $1 WHERE id = $2
   ```

3. **`sqldb.ConnectionWithoutQueryInErrors` (strictest, connection-wide)**: Wrap a `Connection` so errors carry neither the SQL statement nor its formatted arguments—only the underlying driver or operation error. Use it when even the statement text must not reach error messages or logs. Like `ConnectionWithoutPlaceholderSubstitution`, it persists across `Connection.Begin`.

   ```go
   conn := pqconn.MustConnect(ctx, cfg)
   db.SetConn(sqldb.ConnectionWithoutQueryInErrors(conn))
   // errors now read: ... pq: duplicate key value violates unique constraint ...
   ```

   The two connection wrappers can be combined in either order: `ConnectionWithoutPlaceholderSubstitution` forwards the `QueryInErrorsOmitter` decision of the connection it wraps.

   What the wrapper does not cover:

   - The driver's own error message is passed through unchanged and can contain argument values, for example MySQL's `Duplicate entry '<value>'` for a unique violation or PostgreSQL's invalid input syntax errors.
   - Schema introspection (`db.Tables`, `db.Columns` and the other `sqldb.Information` methods) runs its catalog queries on the unwrapped driver connection, so those errors still include the catalog query.
   - The `sqldb` functions decide by their `QueryFormatter` argument, so pass the wrapped connection as both the connection and the formatter, as the `db` package does.

> **Note:** Both connection wrappers wrap only the core `sqldb.Connection` interface, so optional driver interfaces (`QueryBuilder`, `UpsertQueryBuilder`, `ReturningQueryBuilder`, `ConnPinner`, `PinnedConnection`, `ListenerConnection`) are not forwarded through them. Without the driver's builder, `db` falls back to the global `StdReturningQueryBuilder`, which has no `Upsert`, so `db.UpsertRowStruct` fails, and `sqldb.PinConn` returns an error wrapping `errors.ErrUnsupported`. If you use `db` struct/upsert/update helpers with a wrapped connection, configure `db.SetQueryBuilder(...)` explicitly with your driver's builder—or prefer per-argument `sqldb.KeepSecret` instead.

To strip the query from an individual error instead of a whole connection, call `sqldb.UnwrapErrorWithQuery(err)` (mirrored as `db.UnwrapErrorWithQuery`). Errors without a query are returned unchanged, so it can be called unconditionally. It locates the query-wrapped error via `errors.AsType`, so it also strips queries from errors wrapped further with `%w`. Outer single-error wrappers around the query-wrapped error are discarded along with the query because their formatted message already embeds it; multi-errors that join it with independent errors (such as a failed transaction's `ROLLBACK` error) are rebuilt with `errors.Join` from their stripped branches so `errors.Is` still finds those sibling errors.

```go
err := db.Exec(ctx, /*sql*/ `INSERT INTO invoice (data) VALUES ($1)`, invoice)
if err != nil {
    log.Error(err)                      // full query for the operator
    return db.UnwrapErrorWithQuery(err) // no query for the caller
}
```

Custom `QueryFormatter` implementations must implement `SubstitutePlaceholders(query string, args []any) (string, error)`—most can delegate to `sqldb.SubstitutePlaceholders(f, query, args)`. On `StdQueryFormatter`, set `DisableSubstitutePlaceholders: true` to disable substitution without a wrapper.

A custom `QueryFormatter` opts out of query wrapping by implementing `sqldb.QueryInErrorsOmitter`, which is what all query functions consult via `sqldb.WrapErrorWithQueryIfConfigured`. `sqldb.WrapErrorWithQuery` itself always wraps, so call it directly to attach a query regardless of configuration.

---

## Query builders

SQL generation is split across three interfaces separating portable SQL from vendor-specific clauses:

### `QueryBuilder` — standard SQL

Implemented by all drivers via `StdQueryBuilder`:

- `QueryRowWithPK` — `SELECT * FROM ... WHERE pk = $1`
- `Insert`, `InsertRows` — `INSERT INTO ... VALUES (...)`
- `Update`, `UpdateColumns` — `UPDATE ... SET ... WHERE ...`
- `Delete` — `DELETE FROM ... WHERE ...`

`UpdateColumns` numbers placeholders sequentially: SET columns first, then WHERE (primary key) columns. `mysqlconn` and `oraconn` override `Update` to reorder arguments for their positional parameter binding.

### `UpsertQueryBuilder` — driver-specific upsert

Each driver provides its own upsert and insert-unique syntax:

| Driver     | Implementation            | Syntax                                                                                                          |
| ---------- | ------------------------- | --------------------------------------------------------------------------------------------------------------- |
| PostgreSQL | `pqconn.QueryBuilder`     | `INSERT ... ON CONFLICT (...) DO UPDATE SET col=$N` / `DO NOTHING`                                              |
| SQLite     | `sqliteconn.QueryBuilder` | `INSERT ... ON CONFLICT(...) DO UPDATE SET col=excluded.col` / `DO NOTHING`                                     |
| MySQL      | `mysqlconn.QueryBuilder`  | `INSERT ... ON DUPLICATE KEY UPDATE col=VALUES(col)` / `col = col` (no-op for `InsertUnique`)                   |
| MSSQL      | `mssqlconn.QueryBuilder`  | `MERGE INTO ... WITH (HOLDLOCK) USING ... WHEN MATCHED THEN UPDATE ... WHEN NOT MATCHED THEN INSERT ...;`       |
| Oracle     | `oraconn.QueryBuilder`    | `MERGE INTO ... USING (SELECT ... FROM DUAL) ... WHEN MATCHED THEN UPDATE ... WHEN NOT MATCHED THEN INSERT ...` |

All drivers implement `InsertUnique` using `ExecRowsAffected` to report whether a row was inserted (`1`) or skipped due to conflict (`0`).

### `ReturningQueryBuilder` — RETURNING clause

Supported by PostgreSQL and SQLite via `StdReturningQueryBuilder`:

- `InsertReturning` — `INSERT ... RETURNING ...`
- `UpdateReturning` — `UPDATE ... SET ... WHERE ... RETURNING ...`

MySQL, MSSQL, and Oracle query builders do not implement this interface. Functions accepting `ReturningQueryBuilder` will fail at compile time if passed an unsupported builder.

### Configuring the query builder

The `db` package resolves the query builder in this order:

1. Context override via `db.ContextWithQueryBuilder`
2. The connection returned by `db.Conn(ctx)` if it implements `QueryBuilder`
3. Global default set via `db.SetQueryBuilder` (defaults to `sqldb.StdReturningQueryBuilder{}`)

All five driver connections embed their own query builder, so `db.SetQueryBuilder` is rarely needed:

| Connection   | Embedded builder          | `UpsertQueryBuilder` | `ReturningQueryBuilder` |
| ------------ | ------------------------- | :------------------: | :---------------------: |
| `pqconn`     | `pqconn.QueryBuilder`     |         yes          |           yes           |
| `sqliteconn` | `sqliteconn.QueryBuilder` |         yes          |           yes           |
| `mysqlconn`  | `mysqlconn.QueryBuilder`  |         yes          |            no           |
| `mssqlconn`  | `mssqlconn.QueryBuilder`  |         yes          |            no           |
| `oraconn`    | `oraconn.QueryBuilder`    |         yes          |            no           |

---

## Generic errors

Drivers map database-specific error codes to portable error types and sentinels defined in the root `sqldb` package:

| Error                             | Kind / Field          | Inspection  | Description                                                                      |
| --------------------------------- | --------------------- | ----------- | -------------------------------------------------------------------------------- |
| `ErrIntegrityConstraintViolation` | struct (`Constraint`) | `errors.As` | Base constraint violation type; all 6 constraint subtypes below unwrap to it     |
| `ErrNotNullViolation`             | struct (`Constraint`) | `errors.As` | `NULL` inserted into a `NOT NULL` column                                         |
| `ErrUniqueViolation`              | struct (`Constraint`) | `errors.As` | Duplicate value for a unique key or primary key                                  |
| `ErrForeignKeyViolation`          | struct (`Constraint`) | `errors.As` | Referential integrity violation                                                  |
| `ErrCheckViolation`               | struct (`Constraint`) | `errors.As` | `CHECK` constraint violated                                                      |
| `ErrRestrictViolation`            | struct (`Constraint`) | `errors.As` | `RESTRICT` constraint violated (PostgreSQL)                                      |
| `ErrExclusionViolation`           | struct (`Constraint`) | `errors.As` | Exclusion constraint violated (PostgreSQL)                                       |
| `ErrRaisedException`              | struct (`Message`)    | `errors.As` | User-defined database exception (`RAISE` / `SIGNAL` / `RAISERROR` / `ORA-20xxx`) |
| `ErrDeadlock`                     | sentinel              | `errors.Is` | Deadlock detected between concurrent transactions (retry)                        |
| `ErrSerializationFailure`         | sentinel              | `errors.Is` | Transaction serialization conflict (retry)                                       |
| `ErrQueryCanceled`                | sentinel              | `errors.Is` | Query canceled (also matches `errors.Is(err, context.Canceled)`)                 |
| `ErrNullValueNotAllowed`          | sentinel              | `errors.Is` | Null value encountered where not permitted (PostgreSQL)                          |

The six specific **constraint violation** types (`ErrNotNullViolation`, `ErrUniqueViolation`, `ErrForeignKeyViolation`, `ErrCheckViolation`, `ErrRestrictViolation`, `ErrExclusionViolation`) all unwrap to `ErrIntegrityConstraintViolation`:

```go
// Catch any constraint violation and read the constraint name
var cv sqldb.ErrIntegrityConstraintViolation
if errors.As(err, &cv) {
    fmt.Println("constraint violated:", cv.Constraint)
}

// Catch a specific violation type
var uv sqldb.ErrUniqueViolation
if errors.As(err, &uv) {
    fmt.Println("unique constraint violated:", uv.Constraint)
}

// Check sentinel errors with errors.Is
if errors.Is(err, sqldb.ErrDeadlock) || errors.Is(err, sqldb.ErrSerializationFailure) {
    // retry transaction
}
```

### Error mapping matrix

| Error                               | `pqconn` | `mysqlconn` | `mssqlconn` | `sqliteconn` | `oraconn`  |
| ----------------------------------- | -------- | ----------- | ----------- | ------------ | ---------- |
| `ErrIntegrityConstraintViolation`\* | yes      | via unwrap  | via unwrap  | yes          | via unwrap |
| `ErrNotNullViolation`               | yes      | yes         | yes         | yes          | yes        |
| `ErrUniqueViolation`                | yes      | yes         | yes         | yes          | yes        |
| `ErrForeignKeyViolation`            | yes      | yes         | yes         | yes          | yes        |
| `ErrCheckViolation`                 | yes      | yes         | yes         | yes          | yes        |
| `ErrRestrictViolation`              | yes      | —           | —           | —            | —          |
| `ErrExclusionViolation`             | yes      | —           | —           | —            | —          |
| `ErrRaisedException`                | yes      | yes         | yes         | —            | yes        |
| `ErrDeadlock`                       | yes      | yes         | yes         | —            | yes        |
| `ErrSerializationFailure`           | yes      | —           | —           | —            | yes        |
| `ErrQueryCanceled`                  | yes      | —           | —           | —            | yes        |
| `ErrNullValueNotAllowed`            | yes      | —           | —           | —            | —          |

\*`pqconn` and `sqliteconn` also map generic/unspecified constraint violations directly to `ErrIntegrityConstraintViolation`. On all five drivers, `errors.As(err, &sqldb.ErrIntegrityConstraintViolation{})` matches whenever any specific constraint subtype is returned.

Driver packages also export driver-specific inspection helpers (such as `pqconn.IsInvalidTextRepresentation` or `sqliteconn.IsDatabaseLocked`). See each driver's README for the complete list.

---

## Schema introspection

Schema introspection is available at two layers:

### 1. Vendor-portable `sqldb.Information` (recommended)

Embedded directly in `sqldb.Connection` and wrapped as top-level `db.*` functions (`db.Schemas`, `db.CurrentSchema`, `db.Tables`, `db.TableExists`, `db.Views`, `db.ViewExists`, `db.Columns`, `db.ColumnExists`, `db.PrimaryKey`, `db.ForeignKeys`, `db.Routines`, `db.RoutineExists`).

Each driver queries its native catalog (`pg_catalog`, `information_schema`, `sys.*`, `sqlite_schema` + `PRAGMA`, or Oracle `ALL_*` views). Methods that do not apply to a vendor (such as `Routines` on SQLite) return `errors.ErrUnsupported`. Returned schema-qualified names are stable and can be passed directly back into other methods.

**Tables and views are strictly separated:**

- `Tables` / `TableExists` match only base tables; `Views` / `ViewExists` match only views.
- `PrimaryKey` and `ForeignKeys` target base tables only and return a wrapped `sql.ErrNoRows` if the relation does not exist **or** is a view.
- `Columns` and `ColumnExists` accept both tables and views, returning a wrapped `sql.ErrNoRows` only when no matching relation exists (`ColumnExists` returns `(false, nil)` when the relation exists but the column does not).

Use `errors.Is(err, sql.ErrNoRows)` to detect missing relations. Per-driver details and caveats live in each driver's README:

- [pqconn](pqconn/README.md#schema-introspection) — PostgreSQL via `pg_catalog`
- [mysqlconn](mysqlconn/README.md#schema-introspection) — MySQL/MariaDB via `information_schema`
- [mssqlconn](mssqlconn/README.md#schema-introspection) — SQL Server via `sys.*`
- [sqliteconn](sqliteconn/README.md#schema-introspection) — SQLite via `sqlite_schema` + `PRAGMA`
- [oraconn](oraconn/README.md#schema-introspection) — Oracle via `ALL_*` data-dictionary views

### 2. Raw ISO `information_schema` (`information/` subpackage)

The lower-level [`information`](https://pkg.go.dev/github.com/domonda/go-sqldb/information) package queries ISO/IEC 9075-11 `information_schema` views directly and returns typed Go structs (`Schema`, `Table`, `View`, `Column`, `KeyColumnUsage`, `Domain`, `CheckConstraints`) alongside helpers like `GetPrimaryKeyColumns` and `GetTableRowsWithPrimaryKey`.

Use it when you need raw catalog columns not exposed by `sqldb.Information` on PostgreSQL, MySQL, MariaDB, or SQL Server. SQLite and Oracle do not expose `information_schema`—use `sqldb.Information` for those drivers. See [information/README.md](information/README.md) for the full compatibility matrix.

---

## Low-level API

The root `sqldb` package provides the same operations as `db`, taking explicit `Connection`, `StructReflector`, `QueryBuilder`, and `QueryFormatter` parameters. Use this when managing multiple connections explicitly or building custom abstractions:

```go
user, err := sqldb.QueryRowAs[User](ctx, conn, reflector, conn, `SELECT * FROM public.user WHERE id = $1`, userID)

err = sqldb.InsertRowStruct(ctx, conn, reflector, queryBuilder, conn, &user)

err = sqldb.Transaction(ctx, conn, nil, func(tx sqldb.Connection) error {
    return tx.Exec(ctx, `UPDATE public.user SET name = $1 WHERE id = $2`, "Alice", userID)
})
```

Every driver `Connect` function returns a `Connection`, which already embeds `QueryFormatter` and `Information` (and implements the driver's `QueryBuilder` interfaces).

---

## Internal caching and performance

### Struct reflection and query caching

To avoid repeating reflection and SQL string construction on every call, `go-sqldb` caches metadata in concurrency-safe (`sync.RWMutex`) maps keyed by struct `reflect.Type`, `StructReflector`, `QueryBuilder`, and `QueryFormatter`:

- **Struct reflection**: Flattened field metadata (column names, flags, multi-level field indices for direct `reflect.Value.FieldByIndex` access).
- **INSERT queries**: Generated SQL and field indices (`InsertRowStruct`).
- **UPDATE queries**: Generated SQL and reordered field indices—non-PK columns first, then PK columns (`UpdateRowStruct`).
- **UPSERT queries**: Generated SQL and field indices (`UpsertRowStruct`).
- **DELETE queries**: Generated SQL and primary-key field indices (`DeleteRowStruct`).
- **`QueryRowStruct` queries**: Generated `SELECT` query and primary-key column count.

Query caches are bypassed when caller-provided `QueryOption` values are passed (because options like `IgnoreColumns` alter the included column set). Call `sqldb.ClearQueryCaches()` in tests or debugging to reset all caches.

### Batch insert optimization (`InsertRowStructs`)

`InsertRowStructs` adapts its execution strategy to the slice size and driver `MaxArgs()` limit (e.g. 65,535 on PostgreSQL, 2,100 on SQL Server):

1. **Single row**: Delegates to `InsertRowStruct` (uses the query cache).
2. **Single batch** (all rows fit within `MaxArgs()`): Executes a single multi-row `INSERT INTO ... VALUES (...), (...), ...` statement directly—no transaction, no prepared statement.
3. **Multiple batches**: Wraps all batches in a transaction with batch size `MaxArgs() / numColumns`.
   - **2+ full batches**: Prepares the full-batch statement once and reuses it across all full batches.
   - **1 full batch**: Executes directly without preparing.
   - **Remainder rows**: Executed as one smaller multi-row `INSERT`.

### Batch update, upsert, and delete (`UpdateRowStructs`, `UpsertRowStructs`, `DeleteRowStructs`)

All three batch helpers follow the same pattern:

- **Single row**: Delegates to the single-row counterpart (`UpdateRowStruct`, `UpsertRowStruct`, `DeleteRowStruct`) to avoid transaction and prepare overhead.
- **Multiple rows**: Wraps execution in a transaction for atomicity, prepares the statement once, and reuses it for every row.

### Transaction nesting avoidance

`Transaction` detects when the connection is already inside an active transaction and reuses it without starting a nested one. Batch helpers like `InsertRowStructs` benefit automatically—calling them inside an existing transaction adds no extra transaction setup or teardown. Use `IsolatedTransaction` when you explicitly need a separate transaction.

---

## Testing

### MockConn for unit tests

`MockConn` implements `ListenerConnection` and `QueryFormatter` entirely in memory for unit testing without a database.

#### Creating a MockConn and registering results

```go
// Create a MockConn with PostgreSQL-style $1, $2, ... placeholders.
// WithQueryResult returns a cloned MockConn so calls can be chained.
mockConn := sqldb.NewMockConn(sqldb.NewQueryFormatter("$")).
    WithQueryResult(
        []string{"id", "email", "name"},
        [][]driver.Value{
            {"550e8400-e29b-41d4-a716-446655440000", "alice@example.com", "Alice"},
        },
        `SELECT id, email, name FROM public.user WHERE id = $1`,
        "550e8400-e29b-41d4-a716-446655440000", // matches $1
    )
```

Additional builder methods:

- `WithNormalizeQuery(fn)` — normalize SQL whitespace before matching (e.g. `sqldb.NewQueryNormalizer()`).
- `WithQueryLog(w)` — write every executed SQL statement to an `io.Writer` for debugging.

Queries with no registered result return `Rows` whose error wraps `sql.ErrNoRows`.

#### Using MockConn with the `db` package

```go
func TestGetUser(t *testing.T) {
    mockConn := sqldb.NewMockConn(sqldb.NewQueryFormatter("$")).
        WithQueryResult(
            []string{"id", "email", "name"},
            [][]driver.Value{
                {"550e8400-e29b-41d4-a716-446655440000", "alice@example.com", "Alice"},
            },
            `SELECT id, email, name FROM public.user WHERE id = $1`,
            "550e8400-e29b-41d4-a716-446655440000",
        )

    ctx := db.ContextWithConn(t.Context(), mockConn)

    user, err := GetUser(ctx, uu.IDFrom("550e8400-e29b-41d4-a716-446655440000"))
    require.NoError(t, err)
    assert.Equal(t, "Alice", user.Name)
    assert.Equal(t, "alice@example.com", user.Email)
}
```

#### Customizing `Exec`, `Query`, and transactions

```go
// Override Exec behavior (defaults to returning ctx.Err())
mockConn.MockExec = func(ctx context.Context, query string, args ...any) error {
    if strings.Contains(query, "DELETE") {
        return errors.New("delete not allowed in test")
    }
    return nil
}

// Dynamic query responses (takes precedence over WithQueryResult when set)
mockConn.MockQuery = func(ctx context.Context, query string, args ...any) sqldb.Rows {
    if strings.Contains(query, "public.user") {
        return sqldb.NewMockRows("id", "name").WithRow("some-id", "Alice")
    }
    return sqldb.NewErrRows(sql.ErrNoRows)
}
```

Transactions work out of the box (`Begin` returns a copy of the `MockConn` with the transaction ID set; `Commit` and `Rollback` return `nil`):

```go
func TestWithTransaction(t *testing.T) {
    mockConn := sqldb.NewMockConn(sqldb.NewQueryFormatter("$")).
        WithQueryResult(
            []string{"count"},
            [][]driver.Value{{int64(42)}},
            `SELECT count(*) FROM public.user`,
        )

    ctx := db.ContextWithConn(t.Context(), mockConn)

    err := db.Transaction(ctx, func(ctx context.Context) error {
        count, err := db.QueryRowAs[int64](ctx, `SELECT count(*) FROM public.user`)
        require.NoError(t, err)
        assert.Equal(t, int64(42), count)
        return nil
    })
    require.NoError(t, err)
}
```

#### Inspecting recorded queries and logging SQL

```go
// Inspect all recorded queries, execs, and Information calls
require.Len(t, mockConn.Recordings.Queries, 1)
assert.Equal(t, `SELECT id FROM public.user WHERE email = $1`, mockConn.Recordings.Queries[0].Query)

require.Len(t, mockConn.Recordings.Execs, 1)
assert.Contains(t, mockConn.Recordings.Execs[0].Query, "UPDATE")

// Log executed SQL to a buffer
var buf strings.Builder
loggedMock := sqldb.NewMockConn(sqldb.NewQueryFormatter("$")).WithQueryLog(&buf)
// ... run code under test ...
t.Log("Executed SQL:\n" + buf.String())
```

### Integration tests

Integration tests run against dockerized databases on non-default host ports to avoid conflicting with local installations:

| Driver      | Database        | Port | Docker Compose                      |
| ----------- | --------------- | ---- | ----------------------------------- |
| `pqconn`    | PostgreSQL 17   | 5433 | `pqconn/test/docker-compose.yml`    |
| `mysqlconn` | MariaDB 11.7    | 3307 | `mysqlconn/test/docker-compose.yml` |
| `mssqlconn` | SQL Server 2022 | 1434 | `mssqlconn/test/docker-compose.yml` |
| `oraconn`   | Oracle Free 23  | 1522 | `oraconn/test/docker-compose.yml`   |

Start a test database and run the full workspace suite (build, `go vet`, `gosec`, and tests across every module):

```bash
docker compose -f pqconn/test/docker-compose.yml up -d
./test-workspace.sh
```

After changing a database version in `docker-compose.yml`, reset its data directory:

```bash
./pqconn/test/reset-postgres-data.sh
./mysqlconn/test/reset-mariadb-data.sh
./mssqlconn/test/reset-mssql-data.sh
# oraconn is ephemeral — use: docker compose -f oraconn/test/docker-compose.yml down
```

### Shared test suite (`conntest`)

The `conntest` package provides a shared, driver-agnostic integration test suite. Each driver calls `conntest.RunAll` with a `conntest.Config` describing its vendor differences:

```go
func TestConnectionSuite(t *testing.T) {
    conntest.RunAll(t, conntest.Config{
        NewConn:      connectPQ,             // factory that creates a real connection per test
        QueryBuilder: pqconn.QueryBuilder{}, // driver-specific query builder
        DDL: conntest.DDL{
            CreateSimpleTable:    `CREATE TABLE conntest_simple (id INTEGER PRIMARY KEY, val TEXT)`,
            CreateUpsertTable:    `CREATE TABLE conntest_upsert (id INTEGER PRIMARY KEY, name TEXT NOT NULL, score INTEGER NOT NULL DEFAULT 0)`,
            CreateReturningTable: `CREATE TABLE conntest_returning (id SERIAL PRIMARY KEY, name TEXT NOT NULL, score INTEGER NOT NULL DEFAULT 0)`,
        },
        DefaultIsolationLevel:        sql.LevelReadCommitted,
        DriverName:                   pqconn.Driver,
        DatabaseName:                 dbName,
        SupportsReadOnlyTransaction:  true,
        SupportsCustomIsolationLevel: true,
        ExecAfterClosedTxErrors:      true,
    })
}
```

Key `conntest.Config` fields:

| Field                          | Purpose                                                                                                            |
| ------------------------------ | ------------------------------------------------------------------------------------------------------------------ |
| `NewConn`                      | Factory returning a fresh `Connection` per test                                                                    |
| `QueryBuilder`                 | Driver-specific `QueryBuilder` for insert, update, delete, and upsert SQL                                          |
| `DDL`                          | Vendor-specific `CREATE TABLE` / `CREATE VIEW` statements                                                          |
| `DefaultIsolationLevel`        | Expected default isolation level (e.g. `sql.LevelReadCommitted` for PostgreSQL)                                    |
| `DriverName` / `DatabaseName`  | Expected `Config().Driver` and `Config().Database` values                                                          |
| `SelectOneQuery`               | SQL to select literal `1` (defaults to `SELECT 1`; Oracle uses `SELECT 1 FROM DUAL`)                               |
| `SupportsReadOnlyTransaction`  | Skip read-only write-rejection tests when unsupported                                                              |
| `SupportsCustomIsolationLevel` | Skip custom isolation-level tests when unsupported                                                                 |
| `ExecAfterClosedTxErrors`      | Whether executing on a committed/rolled-back transaction returns an error                                          |
| `Information`                  | `InformationFeatures` (`SupportsRoutines`, `CaseFoldsToUpper`, `SchemaIsAttachedDB`) for the `Information` subtest |

`RunAll` runs these subtest groups against the live database:

| Subtest         | Coverage                                                                                                                   |
| --------------- | -------------------------------------------------------------------------------------------------------------------------- |
| `Basic`         | Connection config, ping, `SELECT 1`                                                                                        |
| `Exec`          | `INSERT`, `UPDATE`, `DELETE`, rows affected                                                                                |
| `Query`         | Single row, multiple rows, scalar values, no-rows handling                                                                 |
| `Prepare`       | Prepared statements                                                                                                        |
| `Transaction`   | Commit, rollback, isolation levels, read-only transactions                                                                 |
| `QueryBuilder`  | Struct-based insert, update, delete via `QueryBuilder`                                                                     |
| `Upsert`        | Driver-specific upsert (`ON CONFLICT` / `MERGE` / `ON DUPLICATE KEY UPDATE`)                                               |
| `Returning`     | `INSERT` / `UPDATE ... RETURNING` (skipped when `CreateReturningTable` is empty)                                           |
| `QueryCallback` | Per-row callback queries                                                                                                   |
| `Batch`         | Bulk insert and upsert of struct slices                                                                                    |
| `MailAddress`   | Custom type wrapping with `MailAddressTypeWrapper`                                                                         |
| `Information`   | `sqldb.Information` catalog checks: schemas, tables, views, columns, generated flags, PK ordering, composite FKs, routines |

Each test creates a fresh connection via `NewConn` and cleans up its own tables, so adding a test to `conntest` automatically verifies all five drivers.

---

## History

This package began as an extension wrapper around [github.com/jmoiron/sqlx](https://github.com/jmoiron/sqlx) and evolved into a complete rewrite keeping the same philosophy of representing database rows as Go structs.

It has been used and refined in production for years at [domonda](https://domonda.com) with PostgreSQL ([github.com/lib/pq](https://github.com/lib/pq)).

---

## Versioning

Releases follow [Go module versioning](https://go.dev/ref/mod#versions) (`vMAJOR.MINOR.PATCH` per [semver](https://semver.org/spec/v2.0.0.html)). The current version is recorded in [`VERSION`](VERSION), and every release is documented in [`CHANGELOG.md`](CHANGELOG.md). Driver sub-modules are tagged as `<module>/vX.Y.Z` and released in lockstep with the root module.

## License

[MIT](LICENSE)
