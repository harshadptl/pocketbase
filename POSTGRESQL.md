# PostgreSQL backend (fresh installations)

This checkout is a **PostgreSQL-only PocketBase fork**, not an upstream-supported
backend configuration. It is intended for fresh installations. Existing SQLite
databases, SQLite SQL migrations, and SQLite ZIP backups are **not migrated**.

**Status:** the application builds and the dedicated PostgreSQL tests pass on
PostgreSQL 17. This is a substantial backend change, not a production-readiness
certification or a claim that every upstream PocketBase test passes.

## Start locally

Requirements: Go 1.27+, PostgreSQL 16+ built with ICU (tested with the official
PostgreSQL 17 Docker image). Node.js is only needed when rebuilding the admin UI.
PostgreSQL must already have a database and a login role that can create schemas,
tables, views, indexes, collations, and functions in that database.

For a disposable local server:

```sh
docker run --name pocketbase-postgres \
  -e POSTGRES_USER=pocketbase \
  -e POSTGRES_PASSWORD=local-development-only \
  -e POSTGRES_DB=pocketbase \
  -p 127.0.0.1:5432:5432 \
  -v pocketbase-postgres:/var/lib/postgresql/data \
  -d postgres:17
```

In bash/zsh:

```sh
export POCKETBASE_DATABASE_URL='postgres://pocketbase:local-development-only@127.0.0.1:5432/pocketbase?sslmode=disable'
go run ./examples/base serve
```

In fish:

```fish
set -gx POCKETBASE_DATABASE_URL 'postgres://pocketbase:local-development-only@127.0.0.1:5432/pocketbase?sslmode=disable'
go run ./examples/base serve
```

Open `http://127.0.0.1:8090/_/` to finish installation. To provision a superuser
noninteractively, run the usual `superuser upsert EMAIL PASSWORD` command with the
same database URL and data directory. Do not use the example password or disable
TLS for a remote/production connection; use `sslmode=verify-full` and configure
trusted certificates. Keep connection URLs out of version control.

There is no SQLite fallback. Omitting the database URL fails bootstrap with a
configuration error. Startup creates these schemas inside the existing database:

- `pb_data`: collections, users, records, settings, and main migration history.
- `pb_aux`: logs and auxiliary migration history.

`--dir` still selects the local file-storage/runtime directory. It does **not**
select a database. Two instances with different `--dir` but the same URL share
one database; use distinct schemas/databases for independent installations.
No `data.db` or `auxiliary.db` is created or read.

## Configuration

The environment variable `POCKETBASE_DATABASE_URL` supplies the main database.
`POCKETBASE_AUX_DATABASE_URL` optionally supplies a different database for logs.
Only `postgres://` and `postgresql://` URL DSNs are supported.

Use the `search_path` URL parameter to choose one lowercase schema identifier
(maximum 63 bytes); multiple schemas in a search path are deliberately rejected.
For example, `...?sslmode=verify-full&search_path=myapp` uses `myapp` for main
storage. Without an explicit auxiliary URL, the auxiliary schema becomes
`myapp_aux` on the same server/database. The special default `pb_data` maps to
`pb_aux`. To use a long main schema name that cannot accept the `_aux` suffix,
set an explicit auxiliary URL with its own schema.

Go applications may configure the same values explicitly (these override env):

```go
app := pocketbase.NewWithConfig(pocketbase.Config{
    DatabaseURL:    os.Getenv("APP_DATABASE_URL"),
    AuxDatabaseURL: os.Getenv("APP_LOG_DATABASE_URL"), // optional
})
```

`core.BaseAppConfig` exposes the same fields. Custom `DBConnect` functions now
receive a **PostgreSQL URL**, not a SQLite file path. All connections use UTC.

Read and write accessors share one `database/sql` pool per schema (default maximum
20 main connections, 5 auxiliary connections). Configure `DataMaxOpenConns`,
`DataMaxIdleConns`, `AuxMaxOpenConns`, and `AuxMaxIdleConns` with the server's total
connection budget in mind, including other application instances and maintenance.
Nested transactions use savepoints. Serialization/deadlock errors are returned;
retry a whole transaction at the application boundary, not individual statements.

## SQL and compatibility differences

- JSON and multiple-value fields use `JSONB`; booleans use `BOOLEAN`. Date fields
  retain PocketBase's UTC text format for API compatibility.
- Use PostgreSQL SQL in custom queries, view definitions, indexes, and migrations.
  Quote identifiers with double quotes (especially mixed-case names), and strings
  with single quotes. SQLite PRAGMAs, `sqlite_schema`, backtick SQL, implicit
  numeric/boolean casts, and SQLite JSON/aggregate functions are not supported.
- Collection/field/index identifiers are limited to 63 bytes. PostgreSQL tracks
  view dependencies: incompatible renames/drops may require updating or removing
  dependent views first. Single/multiple-field conversions recreate dependent
  ordinary views transactionally; custom materialized views are not managed.
- Filters use PostgreSQL null/type semantics where needed; JSON scalar filters
  are normalized by schema-local helpers. `~` / `!~` use `ILIKE` / `NOT ILIKE`.
  Explicitly use `true`/`false` and numeric literals for typed fields.
- The legacy `@rowid` sort is an alias for `id`, **not insertion order**. Prefer
  `-created,-id` when a collection has a created timestamp. The admin UI falls
  back to deterministic ID ordering. PostgreSQL's normal null ordering applies.
- Related sorts pick the first related value in the requested order per record,
  and group duplicate joined rows before pagination.
- `strftime` filter calls use a PostgreSQL helper covering common date formats,
  UTC/unixepoch/Julian inputs, start-of-period and interval modifiers. It is not
  a complete SQLite date engine; unsupported formats/modifiers return NULL.
- Historical SQLite upgrade migrations have been removed from this fresh-install
  fork. Do not point it at an existing installation's database.
- This change does not add multi-instance deployment/coordination guarantees.
  File storage, caches, migrations, and realtime behavior still require normal
  PocketBase deployment planning.

## Backup and restore

**The built-in ZIP backup/restore actions deliberately return an error.** A ZIP of
`pb_data` no longer contains the database. Backup hooks can supply a custom
strategy; the default must not silently produce an incomplete backup. Leave
PocketBase's scheduled ZIP backups disabled.

Use PostgreSQL tooling and back up file storage separately. For a consistent
application-level backup, stop PocketBase (or otherwise coordinate writes), take
`pg_dump --format=custom` of its database, and copy the matching local storage
(or back up your configured object-storage bucket). Store secrets/encryption keys
securely with your recovery plan. Protect logs separately if using another DB.

Restore into an empty database using `pg_restore`, restore the corresponding
files and secrets, then start PocketBase. Test this procedure before relying on
it. Server-side autovacuum is normally sufficient; the maintenance API now runs
`VACUUM ANALYZE` only on tables in the selected schema, outside a transaction.

## Verification

Use a dedicated disposable test database. Tests create random schemas and drop
only those schemas on cleanup. Never set the test URL to a live database.

```sh
export POCKETBASE_TEST_DATABASE_URL='postgres://pocketbase:local-development-only@127.0.0.1:5432/pocketbase_test?sslmode=disable'
go test -race ./integration ./tools/search ./tools/dbutils
go build ./...
go test ./... -run '^$'  # compile all test packages; does not run them
```

Create `pocketbase_test` first. Database-backed tests in these dedicated suites
skip when the test URL is unset. The integration suite covers bootstrap/schema
isolation, restart persistence, CRUD, HTTP password auth, JSON/array/relation/geo/
date filters, relation sorting and permission rules, schema changes, views,
case-insensitive indexes, rollback/savepoints, concurrent writes, and logs.

**The remainder of the upstream test suite still contains SQLite snapshot
fixtures and SQLite-specific assertions. `go test ./...` is not a passing
PostgreSQL acceptance suite yet.** The shared fixture helper requires the explicit
test URL and isolates schemas to avoid touching a real installation, but it does
not convert those fixtures. Further fixture conversion and feature validation
are required before treating this fork as a fully verified production replacement.

`go vet ./...` currently reports an existing test-only warning in
`tools/router/unmarshal_request_data_test.go` (a JSON tag on an unexported field).
That unrelated fixture was left unchanged.

To rebuild the checked-in admin bundle after frontend changes:

```sh
cd ui
npm ci
npm run build
```
