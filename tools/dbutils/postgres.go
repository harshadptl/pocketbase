package dbutils

import _ "embed"

// PostgreSQLFunctions defines the schema-local helpers used by PocketBase's
// JSON, array, date, and case-insensitive filters. Run it with the installation's
// search_path before applying migrations. Requires PostgreSQL 16+ with ICU.
//
//go:embed postgres.sql
var PostgreSQLFunctions string
