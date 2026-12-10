package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"time"
	"unicode/utf8"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/dbutils"
	"github.com/lib/pq"
)

var postgresSchemaPattern = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// postgresDatabaseURL requires an explicit server URL. There is deliberately no
// SQLite fallback. Each pool has its own search_path, including new connections.
func postgresDatabaseURL(value, env, schema string) (string, error) {
	if value == "" {
		value = os.Getenv(env)
	}
	if value == "" {
		return "", fmt.Errorf("PostgreSQL is required: set %s or DatabaseURL", env)
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return "", errors.New("database connection must be a postgres:// or postgresql:// URL")
	}
	q := u.Query()
	// Explicit search_path permits multiple isolated installations in one server.
	if q.Get("search_path") == "" {
		q.Set("search_path", schema)
	}
	if !postgresSchemaPattern.MatchString(q.Get("search_path")) {
		return "", errors.New("search_path must be a single lowercase PostgreSQL schema identifier (max 63 bytes)")
	}
	q.Set("timezone", "UTC")
	q.Set("standard_conforming_strings", "on")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Inherit the main server, not its search_path. Custom main schemas get a
// matching auxiliary schema so different installations remain isolated.
func postgresAuxDatabaseURL(mainURL, auxURL string) (string, error) {
	if auxURL == "" {
		auxURL = os.Getenv("POCKETBASE_AUX_DATABASE_URL")
	}
	if auxURL != "" {
		return postgresDatabaseURL(auxURL, "POCKETBASE_AUX_DATABASE_URL", "pb_aux")
	}
	if mainURL == "" {
		mainURL = os.Getenv("POCKETBASE_DATABASE_URL")
	}
	mainURL, err := postgresDatabaseURL(mainURL, "POCKETBASE_DATABASE_URL", "pb_data")
	if err != nil {
		return "", err
	}
	u, _ := url.Parse(mainURL)
	q := u.Query()
	schema := q.Get("search_path")
	if schema == "pb_data" {
		schema = "pb_aux"
	} else {
		schema += "_aux"
	}
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return postgresDatabaseURL(u.String(), "POCKETBASE_DATABASE_URL", schema)
}

func openPostgres(databaseURL string) (*dbx.DB, error) {
	u, err := url.Parse(databaseURL)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL URL")
	}
	schema := u.Query().Get("search_path")
	if !postgresSchemaPattern.MatchString(schema) {
		return nil, errors.New("invalid PostgreSQL search_path")
	}
	db, err := dbx.Open("postgres", databaseURL)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err = db.DB().PingContext(ctx); err == nil {
		_, err = db.DB().ExecContext(ctx, "CREATE SCHEMA IF NOT EXISTS "+pq.QuoteIdentifier(schema))
	}
	if err == nil {
		_, err = db.DB().ExecContext(ctx, dbutils.PostgreSQLFunctions)
	}
	if err != nil {
		db.Close()
		// Avoid exposing connection URLs/passwords in startup errors.
		return nil, fmt.Errorf("initialize PostgreSQL schema %q: %w", schema, err)
	}
	return db, nil
}

// PostgreSQL truncates identifiers at 63 bytes. Hash generated aliases instead
// of letting long relation paths silently collide after truncation.
func postgresQueryAlias(value string) string {
	if len(value) <= 63 {
		return value
	}
	hash := sha256.Sum256([]byte(value))
	prefix := value[:42]
	for !utf8.ValidString(prefix) {
		prefix = prefix[:len(prefix)-1]
	}
	return prefix + "_" + hex.EncodeToString(hash[:10])
}
