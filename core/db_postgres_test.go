package core

import (
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestPostgresDatabaseURL(t *testing.T) {
	t.Setenv("POCKETBASE_DATABASE_URL", "")
	if _, err := postgresDatabaseURL("", "POCKETBASE_DATABASE_URL", "pb_data"); err == nil {
		t.Fatal("missing URL accepted")
	}
	for _, dsn := range []string{"file:data.db", "postgres://host/db?search_path=x,y", "postgres://host/db?search_path=Bad", "postgres://host/db?search_path=" + strings.Repeat("a", 64)} {
		if _, err := postgresDatabaseURL(dsn, "POCKETBASE_DATABASE_URL", "pb_data"); err == nil {
			t.Fatalf("invalid URL accepted: %s", dsn)
		}
	}
	t.Setenv("POCKETBASE_DATABASE_URL", "postgres://env/db?sslmode=verify-full")
	dsn, err := postgresDatabaseURL("", "POCKETBASE_DATABASE_URL", "pb_data")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(dsn)
	if u.Host != "env" || u.Query().Get("search_path") != "pb_data" || u.Query().Get("sslmode") != "verify-full" || u.Query().Get("timezone") != "UTC" {
		t.Fatalf("wrong normalized URL: %s", dsn)
	}
	dsn, err = postgresDatabaseURL("postgresql://explicit/db?search_path=myapp", "POCKETBASE_DATABASE_URL", "pb_data")
	if err != nil {
		t.Fatal(err)
	}
	u, _ = url.Parse(dsn)
	if u.Host != "explicit" || u.Query().Get("search_path") != "myapp" {
		t.Fatalf("config precedence: %s", dsn)
	}
}

func TestPostgresAuxDatabaseURL(t *testing.T) {
	t.Setenv("POCKETBASE_DATABASE_URL", "postgres://main/db")
	t.Setenv("POCKETBASE_AUX_DATABASE_URL", "")
	for _, s := range []struct{ main, aux, schema, host string }{
		{"", "", "pb_aux", "main"},
		{"postgres://custom/db?search_path=myapp", "", "myapp_aux", "custom"},
		{"", "postgres://logs/db?search_path=mylogs", "mylogs", "logs"},
	} {
		dsn, err := postgresAuxDatabaseURL(s.main, s.aux)
		if err != nil {
			t.Fatal(err)
		}
		u, _ := url.Parse(dsn)
		if u.Host != s.host || u.Query().Get("search_path") != s.schema {
			t.Fatalf("auxiliary inheritance: %s", dsn)
		}
	}
	t.Setenv("POCKETBASE_AUX_DATABASE_URL", "postgres://other/db")
	dsn, err := postgresAuxDatabaseURL("", "")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(dsn)
	if u.Host != "other" || u.Query().Get("search_path") != "pb_aux" {
		t.Fatalf("auxiliary environment: %s", dsn)
	}
}

func TestPostgresBootstrapRequiresURL(t *testing.T) {
	t.Setenv("POCKETBASE_DATABASE_URL", "")
	t.Setenv("POCKETBASE_AUX_DATABASE_URL", "")
	dir := t.TempDir()
	app := NewBaseApp(BaseAppConfig{DataDir: dir})
	if err := app.Bootstrap(); err == nil || !strings.Contains(err.Error(), "POCKETBASE_DATABASE_URL") {
		t.Fatalf("expected configuration error, got %v", err)
	}
	if app.IsBootstrapped() {
		t.Fatal("failed bootstrap still has open databases")
	}
	for _, name := range []string{"data.db", "auxiliary.db"} {
		if _, err := os.Stat(dir + "/" + name); !os.IsNotExist(err) {
			t.Fatalf("unexpected database file: %s", name)
		}
	}
}

func TestPostgresQueryAlias(t *testing.T) {
	short := "normal_alias"
	if postgresQueryAlias(short) != short {
		t.Fatal("short alias changed")
	}
	prefix := strings.Repeat("a", 100)
	a, b := postgresQueryAlias(prefix+"a"), postgresQueryAlias(prefix+"b")
	if a == b || len(a) > 63 || len(b) > 63 || a != postgresQueryAlias(prefix+"a") {
		t.Fatalf("invalid aliases: %s,%s", a, b)
	}
}
