package core

import (
	"database/sql"
	"fmt"

	"ganigeorgiev.com/pocketbase/dbx"
)

// TableColumns returns all column names of a single table by its name.
func (app *BaseApp) TableColumns(tableName string) ([]string, error) {
	columns := []string{}

	err := app.ConcurrentDB().NewQuery(`SELECT a.attname
        FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE n.nspname = current_schema() AND c.relname = {:tableName}
          AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum`).
		Bind(dbx.Params{"tableName": tableName}).Column(&columns)

	return columns, err
}

type TableInfoRow struct {
	// the `db:"pk"` tag has special semantic so we cannot rename
	// the original field without specifying a custom mapper
	PK int

	Index        int            `db:"cid"`
	Name         string         `db:"name"`
	Type         string         `db:"type"`
	NotNull      bool           `db:"notnull"`
	DefaultValue sql.NullString `db:"dflt_value"`
}

// TableInfo returns PostgreSQL column, default, and primary-key metadata.
func (app *BaseApp) TableInfo(tableName string) ([]*TableInfoRow, error) {
	info := []*TableInfoRow{}

	err := app.ConcurrentDB().NewQuery(`
        SELECT a.attnum - 1 AS cid, a.attname AS name,
               format_type(a.atttypid, a.atttypmod) AS type,
               a.attnotnull::int AS "notnull", pg_get_expr(d.adbin, d.adrelid) AS dflt_value,
               CASE WHEN EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = c.oid
                                  AND i.indisprimary AND a.attnum = ANY(i.indkey)) THEN 1 ELSE 0 END AS pk
        FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
        JOIN pg_attribute a ON a.attrelid = c.oid
        LEFT JOIN pg_attrdef d ON d.adrelid = c.oid AND d.adnum = a.attnum
        WHERE n.nspname = current_schema() AND c.relname = {:tableName}
          AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum`).
		Bind(dbx.Params{"tableName": tableName}).All(&info)
	if err != nil {
		return nil, err
	}

	// A missing table has no visible catalog columns.
	if len(info) == 0 {
		return nil, fmt.Errorf("empty table info probably due to invalid or missing table %s", tableName)
	}

	return info, nil
}

// TableIndexes returns a name grouped map with all non empty index of the specified table.
//
// Note: This method doesn't return an error on nonexisting table.
func (app *BaseApp) TableIndexes(tableName string) (map[string]string, error) {
	indexes := []struct {
		Name string
		Sql  string
	}{}

	err := app.ConcurrentDB().NewQuery(`SELECT indexname AS name, indexdef AS sql
        FROM pg_indexes WHERE schemaname = current_schema() AND tablename = {:tableName}
        AND indexname NOT IN (SELECT conname FROM pg_constraint WHERE contype = 'p'
            AND conrelid = to_regclass(quote_ident(current_schema()) || '.' || quote_ident({:tableName})))`).
		Bind(dbx.Params{"tableName": tableName}).All(&indexes)
	if err != nil {
		return nil, err
	}

	result := make(map[string]string, len(indexes))

	for _, idx := range indexes {
		result[idx.Name] = idx.Sql
	}

	return result, nil
}

// DeleteTable drops the specified table.
//
// This method is a no-op if a table with the provided name doesn't exist.
//
// NB! Be aware that this method is vulnerable to SQL injection and the
// "dangerousTableName" argument must come only from trusted input!
func (app *BaseApp) DeleteTable(dangerousTableName string) error {
	_, err := app.NonconcurrentDB().NewQuery(fmt.Sprintf(
		"DROP TABLE IF EXISTS {{%s}}",
		dangerousTableName,
	)).Execute()

	return err
}

// HasTable checks if a table (or view) with the provided name exists (case insensitive).
// in the main PostgreSQL schema.
func (app *BaseApp) HasTable(tableName string) bool {
	return app.hasTable(app.ConcurrentDB(), tableName)
}

// AuxHasTable checks if a table (or view) with the provided name exists (case insensitive)
// in the auixiliary.db.
func (app *BaseApp) AuxHasTable(tableName string) bool {
	return app.hasTable(app.AuxConcurrentDB(), tableName)
}

func (app *BaseApp) hasTable(db dbx.Builder, tableName string) bool {
	var exists int

	err := db.NewQuery(`SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE n.nspname = current_schema() AND lower(c.relname) = lower({:tableName})
          AND c.relkind IN ('r', 'p', 'v', 'm') LIMIT 1`).
		Bind(dbx.Params{"tableName": tableName}).Row(&exists)

	return err == nil && exists > 0
}

// Vacuum runs VACUUM ANALYZE on the main schema tables outside a transaction.
func (app *BaseApp) Vacuum() error {
	return app.vacuum(app.NonconcurrentDB())
}

// AuxVacuum runs VACUUM ANALYZE on the auxiliary schema tables outside a transaction.
func (app *BaseApp) AuxVacuum() error {
	return app.vacuum(app.AuxNonconcurrentDB())
}

func (app *BaseApp) vacuum(db dbx.Builder) error {
	if _, ok := db.Unwrap().(*dbx.Tx); ok {
		return fmt.Errorf("VACUUM cannot run inside a PostgreSQL transaction")
	}
	var tables []string
	if err := db.NewQuery(`SELECT tablename FROM pg_tables WHERE schemaname = current_schema()`).Column(&tables); err != nil {
		return err
	}
	for _, table := range tables {
		if _, err := db.NewQuery("VACUUM ANALYZE " + db.QuoteSimpleTableName(table)).Execute(); err != nil {
			return err
		}
	}
	return nil
}
