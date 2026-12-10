//go:build !no_default_driver

package core

import "ganigeorgiev.com/pocketbase/dbx"

// DefaultDBConnect opens a PostgreSQL database and initializes its schema.
func DefaultDBConnect(databaseURL string) (*dbx.DB, error) {
	return openPostgres(databaseURL)
}
