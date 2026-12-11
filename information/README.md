# information

[![Go Reference](https://pkg.go.dev/badge/github.com/domonda/go-sqldb/information.svg)](https://pkg.go.dev/github.com/domonda/go-sqldb/information)

Package `information` provides typed structs and helper functions for querying ISO/IEC 9075-11 `information_schema` views directly: schemas, tables, views, columns, key column usage, primary keys, domains, and check constraints.

> **Looking for portable schema introspection across all five drivers (including SQLite and Oracle)?**
> Use the higher-level `sqldb.Information` interface embedded in every `sqldb.Connection` (and wrapped by `db.Tables`, `db.Columns`, `db.PrimaryKey`, `db.ForeignKeys`, etc.). See [Schema introspection](../README.md#schema-introspection).

The struct tags and queries in this package were originally written against PostgreSQL. Because real-world `information_schema` support varies across vendors, the sections below document where this package works cleanly, where ISO extension fields scan as empty/nil, and where it cannot be used.

## Vendor support for `information_schema`

| Vendor                   | `information_schema` available? | Notes                                                                                     |
| ------------------------ | ------------------------------- | ----------------------------------------------------------------------------------------- |
| PostgreSQL 9+            | Yes (full)                      | Reference implementation. All struct fields are populated.                                |
| MySQL 8.0+               | Yes (partial)                   | Different `data_type` spelling; `table_catalog` is always `'def'`; no `domains` view.     |
| MariaDB 10.11+           | Yes (partial)                   | Adds `domains` view; otherwise behaves like MySQL.                                        |
| SQL Server 2016+ (T-SQL) | Yes (partial)                   | ISO subset only; many extension columns are absent. Use `sys.*` for complete metadata.    |
| SQLite                   | No                              | Uses `sqlite_schema` and `PRAGMA` instead. Use `sqldb.Information` (`sqliteconn`).        |
| Oracle                   | No                              | Uses `USER_*`/`ALL_*`/`DBA_*` data-dictionary views. Use `sqldb.Information` (`oraconn`). |

## View / struct compatibility

`✓` = view exists with the queried columns. `partial` = view exists, but some struct fields scan as zero/nil. `✗` = view does not exist.

| Struct (`information_schema` view)                   | PostgreSQL | MySQL 8.0+  | MariaDB 10.11+ | SQL Server | SQLite | Oracle |
| ---------------------------------------------------- | ---------- | ----------- | -------------- | ---------- | ------ | ------ |
| `Schema` (`schemata`)                                | ✓          | partial     | partial        | partial    | ✗      | ✗      |
| `Table` (`tables`)                                   | ✓          | partial     | partial        | partial    | ✗      | ✗      |
| `View` (`views`)                                     | ✓          | partial     | partial        | partial    | ✗      | ✗      |
| `Column` (`columns`)                                 | ✓          | partial     | partial        | partial    | ✗      | ✗      |
| `KeyColumnUsage` (`key_column_usage`)                | ✓          | ✓           | ✓              | ✓          | ✗      | ✗      |
| `Domain` (`domains`)                                 | ✓          | ✗           | ✓              | ✗          | ✗      | ✗      |
| `CheckConstraints` (`check_constraints`)             | ✓          | ✓ (8.0.16+) | ✓              | ✓          | ✗      | ✗      |
| `table_constraints` (used by `GetPrimaryKeyColumns`) | ✓          | ✓           | ✓              | ✓          | ✗      | ✗      |

### `Column` field differences across vendors

`Column` (mapping `information_schema.columns`) has the most vendor variation. Selecting `*` against MySQL, MariaDB, or SQL Server populates only the columns that vendor exposes; unexposed fields scan as empty `String`, `false`, or `nil` `*int`.

| `Column` field                                              | PostgreSQL                                                          | MySQL / MariaDB                       | SQL Server                                 |
| ----------------------------------------------------------- | ------------------------------------------------------------------- | ------------------------------------- | ------------------------------------------ |
| `TableCatalog`                                              | database name                                                       | always `'def'`                        | database name                              |
| `IsNullable`                                                | `'YES'` / `'NO'`                                                    | `'YES'` / `'NO'`                      | `'YES'` / `'NO'`                           |
| `DataType`                                                  | `integer`, `character varying`, `jsonb`, `timestamp with time zone` | `int`, `varchar`, `json`, `timestamp` | `int`, `nvarchar`, `datetime2`, …          |
| `CharacterSetName` / `CollationName`                        | populated for char types                                            | populated for char types              | populated for char types                   |
| `CharacterSetCatalog`/`Schema`, `CollationCatalog`/`Schema` | populated for char types                                            | not populated                         | populated for char types                   |
| `Domain*`                                                   | populated                                                           | not populated                         | populated for alias types                  |
| `UDT*`                                                      | populated                                                           | not populated                         | not populated                              |
| `Scope*`, `MaximumCardinality`, `DTDIdentifier`             | populated                                                           | not populated                         | not populated                              |
| `IsIdentity`, `Identity*`                                   | populated (PG 10+)                                                  | not populated                         | not populated (use `sys.identity_columns`) |
| `IsGenerated`                                               | populated                                                           | not populated                         | not populated                              |
| `GenerationExpression`                                      | populated                                                           | populated                             | not populated                              |
| `IsSelfReferencing`                                         | populated                                                           | not populated                         | not populated                              |
| `IsUpdatable`                                               | populated                                                           | not populated                         | not populated                              |

### Helper-function compatibility

| Function                       | Supported vendors         | Caveats                                                                                                                                                                   |
| ------------------------------ | ------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GetTable`                     | PG, MySQL, MariaDB, MSSQL | Matches base tables **and** views (check `Table.TableType` to distinguish). Pass catalog `"def"` on MySQL/MariaDB. Several extension fields scan empty on non-PG vendors. |
| `TableExists`                  | PG, MySQL, MariaDB, MSSQL | Returns `true` for base tables **and** views (per SQL standard). Unqualified names match across all schemas.                                                              |
| `GetAllTables`                 | PG, MySQL, MariaDB, MSSQL | Includes views and any other relation kinds the vendor exposes via `information_schema.tables`. Same struct-field caveats as `GetTable`.                                  |
| `ColumnExists`                 | PG, MySQL, MariaDB, MSSQL | Matches columns of base tables **and** views (per SQL standard). Unqualified names match across all schemas.                                                              |
| `GetPrimaryKeyColumns`         | PG, MySQL, MariaDB, MSSQL | `PrimaryKeyColumn.Table` is composed in Go as `"schema.table"`.                                                                                                           |
| `GetPrimaryKeyColumnsOfType`   | PG, MySQL, MariaDB, MSSQL | `pkType` must match the vendor's `data_type` spelling (e.g. `"integer"` vs `"int"`).                                                                                      |
| `GetTableRowsWithPrimaryKey`   | All vendors               | No `information_schema` reference; identifiers and placeholders are formatted per driver. Requires `pkCols` populated for the target vendor.                              |
| `RenderUUIDPrimaryKeyRefsHTML` | PG (and MariaDB 10.7+)    | Filters `data_type = 'uuid'`; other vendors use different type names (e.g. `uniqueidentifier` on SQL Server) and return no rows.                                          |

### Tables vs. views

Per ISO/IEC 9075-11, `information_schema.tables` and `information_schema.columns` include rows for both base tables and views. To restrict to base tables only, filter on `Table.TableType == "BASE TABLE"` (or use `sqldb.Information.Tables` / `TableExists`, which separate tables from views).

Per-vendor `table_type` values verified against live servers:

| Vendor     | `table_type` values                                                              |
| ---------- | -------------------------------------------------------------------------------- |
| PostgreSQL | `BASE TABLE`, `VIEW`, `FOREIGN`, `LOCAL TEMPORARY`                               |
| MySQL      | `BASE TABLE`, `VIEW`, `SYSTEM VIEW`                                              |
| MariaDB    | `BASE TABLE`, `VIEW`, `SYSTEM VIEW`, `SEQUENCE`, `TEMPORARY`, `SYSTEM VERSIONED` |
| SQL Server | `BASE TABLE`, `VIEW`                                                             |

## Portability mechanics

Queries in this package use dialect-neutral primitives so the same Go call emits vendor-correct SQL:

1. **Placeholders**: Built via `conn.FormatPlaceholder(i)`, producing `$1`/`$2`/… on PostgreSQL, `?` on MySQL/MariaDB, `?1`/`?2`/… on SQLite, `@p1`/`@p2`/… on SQL Server, and `:1`/`:2`/… on Oracle.
2. **String concatenation**: `primarykeys.go` returns schema and table name as separate columns and joins them in Go (`Schema + "." + TableName`), avoiding the `||` vs `CONCAT()` dialect split.
3. **Portable `EXISTS`**: `TableExists`, `ColumnExists`, and the foreign-key flag in `GetPrimaryKeyColumns` use `CASE WHEN EXISTS(...) THEN 1 ELSE 0 END` (SQL Server forbids bare `EXISTS` in a `SELECT` list), scanned as `int` and converted to `bool` in Go.
4. **No `"public"` default**: Passing an unqualified name to `TableExists` or `ColumnExists` does not constrain `table_schema`; it matches across all schemas in the database.
5. **Identifier quoting**: `GetTableRowsWithPrimaryKey` formats `col.Table` and `col.Column` through `conn.FormatTableName` and `conn.FormatColumnName` so each driver applies its own validation and quoting rules.
6. **Type literals**: `data_type` filters (`GetPrimaryKeyColumnsOfType`, `RenderUUIDPrimaryKeyRefsHTML`) remain vendor-specific strings (`"uuid"` on PostgreSQL, `"uniqueidentifier"` on SQL Server, etc.).

## Limitations

1. **SQLite and Oracle**: Neither exposes `information_schema`, so every helper except `GetTableRowsWithPrimaryKey` fails on those drivers. Use `sqldb.Information` instead.
2. **Sparsely populated structs**: `Table`, `Column`, `View`, `Schema`, and `Domain` keep the full ISO column list; fields absent from a vendor's view scan as zero/nil.
3. **Vendor-specific `data_type` spellings**: Callers of `GetPrimaryKeyColumnsOfType` must pass the target vendor's exact `information_schema.columns.data_type` spelling.
4. **`RenderUUIDPrimaryKeyRefsHTML`**: Hard-codes `data_type = 'uuid'`, matching PostgreSQL and MariaDB 10.7+ only.

## Tests

Each supported vendor has an integration-test module running against a live dockerized server:

| Module                                  | Vendor     | Compose file                        |
| --------------------------------------- | ---------- | ----------------------------------- |
| `information/postgres_information_test` | PostgreSQL | `pqconn/test/docker-compose.yml`    |
| `information/mysql_information_test`    | MariaDB    | `mysqlconn/test/docker-compose.yml` |
| `information/mssql_information_test`    | SQL Server | `mssqlconn/test/docker-compose.yml` |

`./test-workspace.sh` from the repository root runs all three. The MariaDB and SQL Server tests share the compose services used by `mysqlconn/test/` and `mssqlconn/test/` and prefix their tables with `info_test_` to avoid collisions.
