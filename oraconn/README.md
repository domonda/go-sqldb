# oraconn

[![Go Reference](https://pkg.go.dev/badge/github.com/domonda/go-sqldb/oraconn.svg)](https://pkg.go.dev/github.com/domonda/go-sqldb/oraconn)

Package `oraconn` implements the [`github.com/domonda/go-sqldb`](../README.md) interfaces for Oracle Database using [`github.com/sijms/go-ora/v2`](https://github.com/sijms/go-ora).

## Installation

```bash
go get github.com/domonda/go-sqldb/oraconn
```

## Connecting

Use `Connect` to open and ping a connection from an `sqldb.Config` (`MustConnect` panics on error):

```go
config := &sqldb.Config{
    Driver:   oraconn.Driver, // "oracle"
    Host:     "localhost",
    Port:     1521,
    User:     "myuser",
    Password: "secret",
    Database: "FREEPDB1", // Oracle service name
}

conn, err := oraconn.Connect(ctx, config, true)
if err != nil {
    panic(err)
}
defer conn.Close()
```

- `Database` is the Oracle service name.
- Extra driver parameters can be passed via `config.Extra`.
- `lowercaseColumns` controls whether column names returned by `Rows.Columns()` are lowercased. Oracle returns uppercase names for unquoted identifiers (e.g. `SELECT id` yields column `ID`), whereas Go `db` struct tags conventionally use lowercase. Pass `true` when scanning into structs with lowercase tags. Oracle SQL itself is case-insensitive for unquoted identifiers, so this only affects Go-side column matching.

## Pinned connections

The connection implements `sqldb.ConnPinner`. `Conn(ctx)` checks out one dedicated session from the pool (via `(*sql.DB).Conn`) and returns an `sqldb.PinnedConnection`. Every query runs on the same underlying `*sql.Conn` and `database/sql` does not reap checked-out sessions (`ConnMaxLifetime` / `ConnMaxIdleTime` do not apply), making it the right primitive for session-scoped state such as `DBMS_LOCK` user locks, `ALTER SESSION` settings, or global temporary table contents. `Close` returns the session to the pool without closing the underlying `*sql.DB`.

```go
pinned, err := sqldb.PinConn(ctx, conn)
if err != nil {
    return err
}
defer pinned.Close()
// ... session-scoped work on pinned ...
```

A pinned connection is not itself a transaction (`Commit`/`Rollback` return `sqldb.ErrNotWithinTransaction`), but `Begin` starts a real transaction on the same pinned session. Only the pool-backed connection implements `ConnPinner`; `sqldb.PinConn` on an active transaction returns `sqldb.ErrWithinTransaction`. For callback-scoped usage with the `db` package, prefer `db.PinnedConn` / `db.PinnedConnResult`.

## Query builder

`QueryBuilder` implements `sqldb.QueryBuilder` and `sqldb.UpsertQueryBuilder`:

- Standard CRUD via embedded `sqldb.StdQueryBuilder` (with `Update` overridden to reorder arguments for Oracle's positional `:N` binding)
- `Upsert` via Oracle `MERGE INTO ... USING (SELECT ... FROM DUAL) ...`
- `InsertUnique` via `MERGE` with only `WHEN NOT MATCHED THEN INSERT` (`ExecRowsAffected` reports `1` on insert and `0` on conflict)

`ReturningQueryBuilder` is not implemented because Oracle's `RETURNING ... INTO` syntax is incompatible with the row-returning interface.

## Query formatting

`QueryFormatter` implements `sqldb.QueryFormatter` for Oracle:

- Identifiers are validated against a conservative regex (max 128 characters per part) and double-quoted by `EscapeIdentifier` when containing uppercase/special characters or Oracle reserved words
- Placeholders use `:1`, `:2`, … syntax
- String literals use standard single-quote doubling
- Maximum query arguments: `65,535`

## Error inspection

Oracle `ORA-*` errors are automatically wrapped into portable `sqldb` errors. Driver-specific helpers are also provided where applicable:

| Oracle Error         | `sqldb` Error             | Helper Function                   |
| -------------------- | ------------------------- | --------------------------------- |
| `ORA-00001`          | `ErrUniqueViolation`      | `IsUniqueViolation(err)`          |
| `ORA-00060`          | `ErrDeadlock`             | `IsDeadlockDetected(err)`         |
| `ORA-01013`          | `ErrQueryCanceled`        | `IsQueryCanceled(err)`            |
| `ORA-01400`          | `ErrNotNullViolation`     | `IsNotNullViolation(err)`         |
| `ORA-02290`          | `ErrCheckViolation`       | `IsCheckViolation(err)`           |
| `ORA-02291`, `02292` | `ErrForeignKeyViolation`  | `IsForeignKeyViolation(err, ...)` |
| `ORA-08177`          | `ErrSerializationFailure` | — *(check with `errors.Is`)*      |
| `ORA-20000`–`20999`  | `ErrRaisedException`      | — *(check with `errors.As`)*      |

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
- [x] `ErrSerializationFailure`
- [x] `ErrQueryCanceled`
- [ ] `ErrNullValueNotAllowed`

## Schema introspection

`oraconn` implements `sqldb.Information` using Oracle's `ALL_*` data-dictionary views (Oracle does not expose `information_schema`). In Oracle a "schema" is a user, so `Schemas` returns user names:

| Method             | Source                                                                                                                           |
| ------------------ | -------------------------------------------------------------------------------------------------------------------------------- |
| `Schemas`          | `ALL_USERS WHERE oracle_maintained = 'N'` — excludes `SYS`, `SYSTEM`, GoldenGate users, and other Oracle-maintained users        |
| `CurrentSchema`    | `SYS_CONTEXT('USERENV','CURRENT_SCHEMA')`                                                                                        |
| `Tables` / `Views` | `ALL_TABLES` / `ALL_VIEWS`, restricted to non-Oracle-maintained owners                                                           |
| `Columns`          | `ALL_TAB_COLS` joined with `ALL_CONSTRAINTS` for primary-key and virtual/generated flags (`ColumnExists` uses `ALL_TAB_COLUMNS`) |
| `PrimaryKey`       | `ALL_CONSTRAINTS` + `ALL_CONS_COLUMNS`, ordered by `position` (constraint-declaration order)                                     |
| `ForeignKeys`      | `ALL_CONSTRAINTS` + `ALL_CONS_COLUMNS` with composite-FK column ordering preserved                                               |
| `Routines`         | `ALL_OBJECTS` + `ALL_ARGUMENTS` filtered to top-level `PROCEDURE` and `FUNCTION` objects                                         |
| `RoutineExists`    | Signature match when the argument contains `(`, otherwise name match in the resolved schema                                      |

**Oracle caveats:**

- **Case folding**: Oracle stores unquoted identifiers in uppercase (e.g. `CREATE TABLE foo` is stored as `FOO`). Compare names case-insensitively or pass uppercase identifiers (`conntest.InformationFeatures.CaseFoldsToUpper = true`).
- **`OnUpdate` is always `"NO ACTION"`**: Oracle does not support cascading updates, so `ForeignKeyInfo.OnUpdate` is always populated with `"NO ACTION"`.
- **Top-level routines only**: `Routines` returns standalone procedures and functions only; routines inside `PACKAGE` bodies are excluded because `schema.package.routine` does not fit the `schema.name(args)` format.

## Drop helpers for testing

Granular helpers drop each Oracle object kind; `DropAll` runs them in dependency order:

| Function                             | Drops                                                                               |
| ------------------------------------ | ----------------------------------------------------------------------------------- |
| `DropAllTables`                      | All user tables (drops foreign keys first)                                          |
| `DropAllTypes`                       | All user-defined types                                                              |
| `DropAllSequences`                   | All user sequences                                                                  |
| `DropAllViews`                       | All user views                                                                      |
| `DropAllSynonyms`                    | All user synonyms                                                                   |
| `DropAllProceduresFunctionsPackages` | All user procedures, functions, and packages                                        |
| `DropAll`                            | Synonyms, views, procedures/functions/packages, tables, types, sequences (in order) |

## Integration tests

Start the dockerized Oracle Free 23 instance (on port `1522`):

```bash
cd test
docker compose up -d
```

The compose file uses [`gvenzl/oracle-free:23-slim-faststart`](https://hub.docker.com/r/gvenzl/oracle-free), which ships a pre-initialized database for fast startup. The container is **ephemeral** (no volume mounted), so `docker compose down && docker compose up -d` yields a fresh instance; leaving it running between runs is safe because `TestMain` calls `DropAll` before tests.

Test tunings applied in `test/docker-compose.yml`:

- `shm_size: 1g` — Oracle requires more shared memory than Docker's 64 MB default
- `healthcheck.sh` — built-in readiness probe
- `initdb/00-tune-for-tests.sql` — disables recyclebin (faster DDL) and raises `PROCESSES` to `400` in SPFILE (applied on startup by `01-apply-spfile-changes.sql`) to handle `conntest` connection churn

Run the integration tests:

```bash
go test -v -count=1 -timeout 120s ./test/...
```
