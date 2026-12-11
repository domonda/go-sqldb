# sqliteconn

[![Go Reference](https://pkg.go.dev/badge/github.com/domonda/go-sqldb/sqliteconn.svg)](https://pkg.go.dev/github.com/domonda/go-sqldb/sqliteconn)

Package `sqliteconn` implements the [`github.com/domonda/go-sqldb`](../README.md) interfaces for SQLite using [`zombiezen.com/go/sqlite`](https://zombiezen.com/go/sqlite) natively (without `database/sql`).

## Installation

```bash
go get github.com/domonda/go-sqldb/sqliteconn
```

## Connecting

Use `Connect` to open a SQLite database from an `sqldb.Config` (`MustConnect` panics on error):

```go
config := &sqldb.Config{
    Driver:   sqliteconn.Driver, // "sqlite"
    Database: "myapp.db",
}

conn, err := sqliteconn.Connect(ctx, config)
if err != nil {
    panic(err)
}
defer conn.Close()

db.SetConn(conn)
```

For an in-memory database, set `Database: ":memory:"`. For read-only access, set `ReadOnly: true`.

### Automatic `PRAGMA` settings

`Connect` configures the connection automatically:

- `PRAGMA foreign_keys = ON` — enforces foreign key constraints
- `PRAGMA journal_mode = WAL` — enables Write-Ahead Logging for concurrent readers and writers (skipped when `Config.ReadOnly` is `true`)
- `PRAGMA busy_timeout = 5000` — waits up to 5 seconds (`sqliteconn.DefaultBusyTimeoutMs`) on lock contention before returning `SQLITE_BUSY`; override with `Config.Extra["busy_timeout"]` as a non-negative millisecond integer (`"0"` restores SQLite's native fail-fast behavior)
- `PRAGMA query_only = ON` — set when `Config.ReadOnly` is `true`

```go
config := &sqldb.Config{
    Driver:   sqliteconn.Driver,
    Database: "myapp.db",
    Extra:    map[string]string{"busy_timeout": "10000"}, // wait up to 10s on lock contention
}
```

## Process concurrency

The same database file can be opened from multiple OS processes simultaneously. Coordination is handled by SQLite's standard VFS file locks (`fcntl` on Unix, `LockFileEx` on Windows), which `modernc.org/sqlite` (underneath `zombiezen.com/go/sqlite`) implements faithfully.

What `Connect` handles for you:

- **WAL mode is enabled** (for read/write connections): readers never block writers and writers never block readers—only writers serialize against each other. The `<db>-wal` and `<db>-shm` sidecar files live next to the database file, so all participating processes need read/write access to that directory.
- **`busy_timeout = 5000` is enabled**: contended writers wait up to 5 seconds instead of immediately failing with `SQLITE_BUSY`. Tune via `Config.Extra["busy_timeout"]` (set `"0"` for fail-fast behavior in tests).

Important operational details:

- **Transaction mode and write contention**: `Begin` issues `BEGIN DEFERRED` by default and upgrades to `BEGIN IMMEDIATE` when `sql.TxOptions.Isolation >= sql.LevelReadCommitted`. A deferred transaction that reads first and later writes can fail with `SQLITE_BUSY_SNAPSHOT` if another process committed in between—and `busy_timeout` does **not** retry `SQLITE_BUSY_SNAPSHOT`. For write-heavy multi-process workloads, pass `&sql.TxOptions{Isolation: sql.LevelSerializable}` (or any level `>= sql.LevelReadCommitted`) to acquire the write lock up front with `BEGIN IMMEDIATE`.
- **No shared-cache**: `OpenSharedCache` is not enabled (upstream SQLite recommends WAL over shared-cache).
- **Local filesystems only**: WAL relies on shared-memory (`mmap`) coordination via the `-shm` file and is **not safe on NFS or other network filesystems**.
- **Single writer at a time**: WAL permits concurrent readers, while writers still queue one at a time across processes.
- **Detecting lock timeouts**: When `busy_timeout` expires (or is set to `0`), errors match `sqliteconn.IsDatabaseLocked(err)`.

## Query builder

`QueryBuilder` implements `sqldb.QueryBuilder`, `sqldb.UpsertQueryBuilder`, and `sqldb.ReturningQueryBuilder`:

- Standard CRUD and `RETURNING` via embedded `sqldb.StdReturningQueryBuilder`
- `Upsert` via `INSERT ... ON CONFLICT(...) DO UPDATE SET col=excluded.col`
- `InsertUnique` via `INSERT ... ON CONFLICT (...) DO NOTHING`

## Query formatting

`QueryFormatter` implements `sqldb.QueryFormatter` for SQLite:

- Identifiers are validated against a conservative regex (max 128 characters per part) and double-quoted by `EscapeIdentifier` (doubling embedded `"` characters)
- Placeholders use `?1`, `?2`, … numbered parameters (allowing query builders to reference arguments by index regardless of clause order; SQLite also accepts plain `?` in hand-written queries)
- String literals use standard single-quote doubling
- Maximum query arguments: `32,766`

## Error inspection

SQLite constraint errors are automatically wrapped into portable `sqldb` errors. Driver-specific helpers check SQLite error codes directly:

| Function                     | SQLite Condition                      | Description                           |
| ---------------------------- | ------------------------------------- | ------------------------------------- |
| `IsConstraintViolation(err)` | `SQLITE_CONSTRAINT`                   | Any integrity constraint violation    |
| `IsUniqueViolation(err)`     | `SQLITE_CONSTRAINT` (`"unique"`)      | Unique or primary key violation       |
| `IsForeignKeyViolation(err)` | `SQLITE_CONSTRAINT` (`"foreign key"`) | Foreign key constraint violation      |
| `IsNotNullViolation(err)`    | `SQLITE_CONSTRAINT` (`"not null"`)    | `NOT NULL` constraint violation       |
| `IsCheckViolation(err)`      | `SQLITE_CONSTRAINT` (`"check"`)       | `CHECK` constraint violation          |
| `IsDatabaseLocked(err)`      | `SQLITE_LOCKED` / `SQLITE_BUSY`       | Database locked or `busy_timeout` hit |

`SQLITE_INTERRUPT` is wrapped with `context.Canceled`.

### Generic `sqldb` errors

- [x] `ErrIntegrityConstraintViolation`
- [x] `ErrNotNullViolation`
- [x] `ErrUniqueViolation`
- [x] `ErrForeignKeyViolation`
- [x] `ErrCheckViolation`
- [ ] `ErrRestrictViolation`
- [ ] `ErrExclusionViolation`
- [ ] `ErrRaisedException`
- [ ] `ErrDeadlock`
- [ ] `ErrSerializationFailure`
- [ ] `ErrQueryCanceled`
- [ ] `ErrNullValueNotAllowed`

```go
err := conn.Exec(ctx, /*sql*/ `INSERT INTO users (id, name) VALUES (?1, ?2)`, 1, "Alice")
if sqliteconn.IsUniqueViolation(err) {
    // handle unique constraint violation
}
if sqliteconn.IsDatabaseLocked(err) {
    // handle database locked / busy_timeout exhausted
}
```

## Schema introspection

`sqliteconn` implements `sqldb.Information` using `sqlite_schema` and SQLite `PRAGMA` statements. SQLite has no schemas inside a database—what it calls a "schema" is an attached database (`main`, `temp`, and any `ATTACH DATABASE` names):

| Method             | Source                                                                                        |
| ------------------ | --------------------------------------------------------------------------------------------- |
| `Schemas`          | `PRAGMA database_list` — attached databases (`main`, plus `temp` and any `ATTACH`ed names)    |
| `CurrentSchema`    | Always `"main"`                                                                               |
| `Tables` / `Views` | `<dbname>.sqlite_schema` filtered by `type` (one query per attached database)                 |
| `Columns`          | `PRAGMA table_xinfo(...)` — works for tables, views, and generated columns                    |
| `PrimaryKey`       | `PRAGMA table_info(...)` filtered on `pk > 0`, ordered by `pk` (constraint-declaration order) |
| `ForeignKeys`      | `PRAGMA foreign_key_list(...)` — composite FKs reassembled from per-column rows by `id`       |
| `Routines`         | Returns `errors.ErrUnsupported` (SQLite has no stored procedures or functions)                |
| `RoutineExists`    | Returns `errors.ErrUnsupported`                                                               |

**SQLite caveats:**

- **Synthetic FK names**: SQLite does not store FK constraint names in its catalog, so `ForeignKeyInfo.Name` is synthesized as `fk_<id>` using SQLite's `PRAGMA foreign_key_list` `id`.
- **FK metadata vs. enforcement**: `PRAGMA foreign_key_list` always returns declared FKs; `PRAGMA foreign_keys = ON` (enabled by `Connect`) controls runtime enforcement.
- **Referential actions**: `OnUpdate` and `OnDelete` are normalized to standard SQL spellings (`NO ACTION`, `RESTRICT`, `CASCADE`, `SET NULL`, `SET DEFAULT`).

## Drop tables for testing

`DropAllTables` disables foreign key enforcement, drops all user tables (excluding `sqlite_*` internal tables), and re-enables foreign keys:

```go
err := sqliteconn.DropAllTables(ctx, conn)
```

## Limitations and notes

- **Single-goroutine connection**: `sqliteconn` wraps a single unpooled `*sqlite.Conn` without internal synchronization. Do not share one `sqliteconn` connection concurrently across goroutines (for example via a global `db.SetConn(conn)` in a concurrent server) without external synchronization or per-worker connections.
- **Default isolation level**: `sql.LevelSerializable`.
- **Nested transactions**: Nested `Begin` calls automatically translate into `SAVEPOINT` / `RELEASE` / `ROLLBACK TO` commands.
- **No LISTEN/NOTIFY**: `sqliteconn` does not implement `sqldb.ListenerConnection`. Calling `db.ListenOnChannel` or `db.UnlistenChannel` returns `errors.ErrUnsupported` (and `db.IsListeningOnChannel` returns `false`).
- **No pinned connections**: `sqliteconn` does not implement `sqldb.ConnPinner` because there is no connection pool—the single underlying connection is already one fixed session. `sqldb.PinConn` returns an error wrapping `errors.ErrUnsupported`, as does `db.PinnedConn` outside a transaction (inside an existing transaction, `db.PinnedConn` runs the callback unchanged).
