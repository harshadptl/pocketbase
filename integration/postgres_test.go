package integration_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	validation "ganigeorgiev.com/pocketbase/ozzo-validation/v4"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	_ "ganigeorgiev.com/pocketbase/pocketbase/migrations"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/security"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
	"github.com/lib/pq"
)

// Every test owns two random schemas. Never run the upstream SQLite fixtures
// against a shared PostgreSQL database.
func newPostgresApp(t *testing.T) (*core.BaseApp, core.BaseAppConfig) {
	t.Helper()
	dsn := os.Getenv("POCKETBASE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set POCKETBASE_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "pb_test_" + strings.ToLower(security.RandomString(12))
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	config := core.BaseAppConfig{DataDir: t.TempDir(), DatabaseURL: u.String()}
	q.Set("search_path", schema+"_aux")
	u.RawQuery = q.Encode()
	config.AuxDatabaseURL = u.String()
	app := core.NewBaseApp(config)
	cleanupDB, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		app.ResetBootstrapState()
		for _, s := range []string{schema, schema + "_aux"} {
			if _, err := cleanupDB.Exec("DROP SCHEMA IF EXISTS " + pq.QuoteIdentifier(s) + " CASCADE"); err != nil {
				t.Error(err)
			}
		}
		cleanupDB.Close()
	})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	app.Settings().Logs.MaxDays = 0
	return app, config
}

func save(t *testing.T, app core.App, m core.Model) {
	t.Helper()
	if err := app.Save(m); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresLifecycle(t *testing.T) {
	app, config := newPostgresApp(t)
	collections, err := app.FindAllCollections()
	if err != nil || len(collections) != 6 {
		t.Fatalf("bootstrap collections: %d %v", len(collections), err)
	}
	for _, name := range []string{"data.db", "auxiliary.db"} {
		if _, err := os.Stat(config.DataDir + "/" + name); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("SQLite file created: %s", name)
		}
	}
	if !app.HasTable("_collections") || app.HasTable("_logs") || !app.AuxHasTable("_logs") || app.AuxHasTable("_collections") {
		t.Fatal("main and logs schemas are not isolated")
	}
	info, err := app.TableInfo("users")
	if err != nil || len(info) == 0 {
		t.Fatalf("TableInfo: %v", err)
	}
	pk := false
	for _, c := range info {
		if c.Name == "id" && c.PK == 1 {
			pk = true
		}
	}
	if !pk {
		t.Fatal("primary key metadata missing")
	}
	indexes, err := app.TableIndexes("users")
	if err != nil || len(indexes) != 2 {
		t.Fatalf("indexes: %v %v", indexes, err)
	}
	app.Settings().Meta.AppName = "Postgres test"
	if err := app.Save(app.Settings()); err != nil {
		t.Fatal(err)
	}
	if err := app.ResetBootstrapState(); err != nil {
		t.Fatal(err)
	}
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	if app.Settings().Meta.AppName != "Postgres test" {
		t.Fatal("settings did not persist")
	}
	if err := app.Vacuum(); err != nil {
		t.Fatal(err)
	}
	if err := app.AuxVacuum(); err != nil {
		t.Fatal(err)
	}
	if err := app.CreateBackup("test.zip"); !errors.Is(err, core.ErrPostgresBackupUnsupported) {
		t.Fatalf("backup: %v", err)
	}
	if err := app.RestoreBackup("test.zip"); !errors.Is(err, core.ErrPostgresBackupUnsupported) {
		t.Fatalf("restore: %v", err)
	}
}

func TestPostgresRecordsAndFilters(t *testing.T) {
	app, _ := newPostgresApp(t)
	groups := core.NewBaseCollection("Groups")
	groups.ListRule = types.Pointer("")
	groups.Fields.Add(&core.TextField{Name: "title"})
	save(t, app, groups)
	group := core.NewRecord(groups)
	group.Set("title", "Engineering")
	save(t, app, group)
	col := core.NewBaseCollection("Items")
	col.ListRule = types.Pointer("")
	col.Fields.Add(&core.TextField{Name: "title"}, &core.NumberField{Name: "score"}, &core.BoolField{Name: "active"}, &core.JSONField{Name: "meta"},
		&core.SelectField{Name: "tags", Values: []string{"red", "blue"}, MaxSelect: 2},
		&core.RelationField{Name: "groups", CollectionId: groups.Id, MaxSelect: 5},
		&core.GeoPointField{Name: "location"}, &core.AutodateField{Name: "created", OnCreate: true})
	col.AddIndex("idx_items_title", true, "title", "")
	save(t, app, col)
	r := core.NewRecord(col)
	r.Set("title", "Hello World")
	r.Set("score", 12)
	r.Set("active", true)
	r.Set("meta", `{"n":12,"ok":true,"nested":{"name":"Ada"},"arr":[2,3]}`)
	r.Set("tags", []string{"red", "blue"})
	r.Set("groups", []string{group.Id})
	r.Set("location", map[string]any{"lon": 1, "lat": 2})
	save(t, app, r)
	second := core.NewRecord(col)
	second.Set("title", "Other")
	second.Set("score", 2)
	save(t, app, second)
	duplicate := core.NewRecord(col)
	duplicate.Set("title", "Hello World")
	err := app.Save(duplicate)
	var valErr validation.Errors
	if !errors.As(err, &valErr) || valErr["title"] == nil {
		t.Fatalf("duplicate should be a field validation error: %v", err)
	}
	scenarios := []struct {
		filter string
		want   int
	}{
		{`title = "Hello World"`, 1}, {`title != "Other"`, 1}, {`title ~ "hello"`, 1}, {`score > 10`, 1}, {`active = true`, 1}, {`active != false`, 1},
		{`meta.n > 10`, 1}, {`meta.ok = true`, 1}, {`meta.nested.name = "Ada"`, 1}, {`meta.arr.0 = 2`, 1}, {`meta.missing = null`, 2},
		{`tags:length = 2`, 1}, {`tags:each ?= "blue"`, 1}, {`tags:each != "green"`, 2},
		{`groups.title = "Engineering"`, 1}, {`groups.id ?= "` + group.Id + `"`, 1}, {`groups:length > 0`, 1},
		{`geoDistance(location.lon, location.lat, 1, 2) < 1`, 1},
		{`strftime('%Y', created) = '` + types.NowDateTime().Time().Format("2006") + `'`, 2},
	}
	for _, s := range scenarios {
		t.Run(s.filter, func(t *testing.T) {
			records, err := app.FindRecordsByFilter(col, s.filter, "", 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			if len(records) != s.want {
				t.Fatalf("got %d, want %d", len(records), s.want)
			}
		})
	}
	found, err := app.FindRecordById(col, r.Id)
	if err != nil || found.GetFloat("score") != 12 || !found.GetBool("active") || len(found.GetStringSlice("tags")) != 2 {
		t.Fatalf("record roundtrip: %v %v", found, err)
	}
	found.Set("score", 15)
	save(t, app, found)
	if err := app.Delete(second); err != nil {
		t.Fatal(err)
	}
	if _, err := app.FindRecordById(col, second.Id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("deleted record: %v", err)
	}
}

func TestPostgresSchemaAndTransactions(t *testing.T) {
	app, _ := newPostgresApp(t)
	col := core.NewBaseCollection("Documents")
	col.Fields.Add(&core.TextField{Name: "title"}, &core.SelectField{Name: "choice", Values: []string{"a", "b"}, MaxSelect: 1})
	save(t, app, col)
	r := core.NewRecord(col)
	r.Set("title", "Initial")
	r.Set("choice", "a")
	save(t, app, r)
	sentinel := errors.New("rollback")
	err := app.RunInTransaction(func(tx core.App) error {
		rec, err := tx.FindRecordById(col, r.Id)
		if err != nil {
			return err
		}
		rec.Set("title", "Rolled back")
		if err := tx.Save(rec); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
	loaded, err := app.FindRecordById(col, r.Id)
	if err != nil || loaded.GetString("title") != "Initial" {
		t.Fatalf("rollback failed: %v", err)
	}
	col.Fields.GetByName("title").SetName("heading")
	col.Fields.Add(&core.NumberField{Name: "newNumber"})
	save(t, app, col)
	loaded, err = app.FindRecordById(col, r.Id)
	if err != nil || loaded.GetString("heading") != "Initial" {
		t.Fatalf("rename: %v", err)
	}
	// Ordinary dependent views (including transitive dependencies) survive
	// a single/multiple field conversion in dependency order.
	if _, err := app.DB().NewQuery(`CREATE VIEW "Choices" AS SELECT id, choice FROM "Documents";
        CREATE VIEW "NestedChoices" AS SELECT id, choice FROM "Choices"`).Execute(); err != nil {
		t.Fatal(err)
	}
	// Must reload: each update needs an independent original FieldsList.
	col, err = app.FindCollectionByNameOrId(col.Id)
	if err != nil {
		t.Fatal(err)
	}
	col.Fields.GetByName("choice").(*core.SelectField).MaxSelect = 2
	save(t, app, col)
	loaded, err = app.FindRecordById(col, r.Id)
	if err != nil || len(loaded.GetStringSlice("choice")) != 1 {
		t.Fatalf("single->multiple: %v", err)
	}
	col, _ = app.FindCollectionByNameOrId(col.Id)
	col.Fields.GetByName("choice").(*core.SelectField).MaxSelect = 1
	save(t, app, col)
	loaded, err = app.FindRecordById(col, r.Id)
	if err != nil || loaded.GetString("choice") != "a" {
		t.Fatalf("multiple->single: %v", err)
	}
	var viewCount int
	if err := app.DB().NewQuery(`SELECT count(*) FROM "NestedChoices" WHERE choice='a'`).Row(&viewCount); err != nil || viewCount != 1 {
		t.Fatalf("dependent view restoration: %v,%v", viewCount, err)
	}
	view := core.NewViewCollection("DocumentView")
	view.ViewQuery = `SELECT id, heading FROM "Documents"`
	save(t, app, view)
	records, err := app.FindRecordsByFilter(view, "", "", 0, 0)
	if err != nil || len(records) != 1 {
		t.Fatalf("view: %v", err)
	}
}

func TestPostgresHTTPAuthAndCRUD(t *testing.T) {
	app, _ := newPostgresApp(t)
	rt, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := rt.BuildMux()
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body, token string, status int) map[string]any {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", token)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s: status %d, want %d: %s", method, path, res.Code, status, res.Body.String())
		}
		result := map[string]any{}
		if res.Body.Len() > 0 {
			if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	request("POST", "/api/collections/users/records", `{"email":"user@example.com","password":"password123456","passwordConfirm":"password123456"}`, "", http.StatusOK)
	auth := request("POST", "/api/collections/users/auth-with-password", `{"identity":"user@example.com","password":"password123456"}`, "", http.StatusOK)
	token, _ := auth["token"].(string)
	if token == "" {
		t.Fatal("empty auth token")
	}
	request("POST", "/api/collections/users/auth-refresh", `{}`, token, http.StatusOK)
	request("GET", "/api/collections/users/records?filter="+url.QueryEscape(`verified = false`), "", token, http.StatusOK)
	request("POST", "/api/collections/users/auth-with-password", `{"identity":"user@example.com","password":"incorrect"}`, "", http.StatusBadRequest)
	request("POST", "/api/collections/users/records", `{"email":"user@example.com","password":"password123456","passwordConfirm":"password123456"}`, "", http.StatusBadRequest)
}

func TestPostgresConcurrentWritesAndLogs(t *testing.T) {
	app, _ := newPostgresApp(t)
	col := core.NewBaseCollection("Concurrent")
	col.Fields.Add(&core.NumberField{Name: "n"})
	save(t, app, col)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			r := core.NewRecord(col)
			r.Set("n", n)
			if err := app.Save(r); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	records, err := app.FindRecordsByFilter(col, "", "n", 0, 0)
	if err != nil || len(records) != 12 {
		t.Fatalf("concurrent writes: %d %v", len(records), err)
	}
	log := &core.Log{BaseModel: core.BaseModel{Id: core.GenerateDefaultRandomId()}, Created: types.NowDateTime(), Level: 2, Message: "PostgreSQL test", Data: types.JSONMap[any]{"n": 1}}
	if err := app.AuxSave(log); err != nil {
		t.Fatal(err)
	}
	stats, err := app.LogsStats(nil)
	if err != nil || len(stats) != 1 || stats[0].Total != 1 {
		t.Fatalf("log stats: %v %v", stats, err)
	}
	if err := app.AuxVacuum(); err != nil {
		t.Fatal(fmt.Errorf("vacuum: %w", err))
	}
}

func TestPostgresNestedTransactions(t *testing.T) {
	app, _ := newPostgresApp(t)
	c := core.NewBaseCollection("Transactions")
	c.Fields.Add(&core.TextField{Name: "value"})
	c.AddIndex("idx_tx_value", true, "value", "")
	save(t, app, c)
	var nestedResult, outerResult error
	rollback := errors.New("inner rollback")
	err := app.RunInTransaction(func(tx core.App) error {
		tx.TxInfo().OnComplete(func(err error) error { outerResult = err; return nil })
		r := core.NewRecord(c)
		r.Set("value", "first")
		if err := tx.Save(r); err != nil {
			return err
		}
		if err := tx.RunInTransaction(func(inner core.App) error {
			inner.TxInfo().OnComplete(func(err error) error { nestedResult = err; return nil })
			r := core.NewRecord(c)
			r.Set("value", "second")
			if err := inner.Save(r); err != nil {
				return err
			}
			return rollback
		}); !errors.Is(err, rollback) {
			return fmt.Errorf("nested rollback: %v", err)
		}
		// A SQL error in a savepoint must not poison the parent transaction.
		if err := tx.RunInTransaction(func(inner core.App) error {
			_, err := inner.DB().NewQuery(`INSERT INTO "Transactions" (id,value) VALUES ('invalid','first')`).Execute()
			return err
		}); err == nil {
			return errors.New("expected duplicate error")
		}
		r = core.NewRecord(c)
		r.Set("value", "third")
		return tx.Save(r)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(nestedResult, rollback) || outerResult != nil {
		t.Fatalf("callback results: %v, %v", nestedResult, outerResult)
	}
	if n, err := app.CountRecords(c); err != nil || n != 2 {
		t.Fatalf("nested count: %v,%v", n, err)
	}
}

func TestPostgresRelationSortingAndRules(t *testing.T) {
	app, _ := newPostgresApp(t)
	groups := core.NewBaseCollection("Teams")
	groups.Fields.Add(&core.TextField{Name: "title"}, &core.NumberField{Name: "rank"}, &core.BoolField{Name: "active"})
	save(t, app, groups)
	g1 := core.NewRecord(groups)
	g1.Set("title", "Alpha")
	g1.Set("rank", 2)
	save(t, app, g1)
	g2 := core.NewRecord(groups)
	g2.Set("title", "Zulu")
	g2.Set("rank", 10)
	g2.Set("active", true)
	save(t, app, g2)
	c := core.NewBaseCollection("Members")
	c.Fields.Add(&core.TextField{Name: "name"}, &core.RelationField{Name: "teams", CollectionId: groups.Id, MaxSelect: 10})
	c.ListRule = types.Pointer(`teams.rank > 0`)
	save(t, app, c)
	r := core.NewRecord(c)
	r.Set("name", "One")
	r.Set("teams", []string{g1.Id, g2.Id})
	save(t, app, r)
	r = core.NewRecord(c)
	r.Set("name", "Two")
	r.Set("teams", []string{g2.Id})
	save(t, app, r)
	for _, sort := range []string{"teams.title", "-teams.rank", "teams.active", "name", "@random"} {
		rows, err := app.FindRecordsByFilter(c, `teams.rank > 0`, sort, 10, 0)
		if err != nil {
			t.Fatalf("sort %s: %v", sort, err)
		}
		if len(rows) != 2 {
			t.Fatalf("sort %s: duplicate rows: %d", sort, len(rows))
		}
	}
	for _, filter := range []string{`teams.active = true`, `@collection.Teams:alias.rank ?= 2`, `teams.rank ?= 2`} {
		if strings.Contains(filter, "_via_") {
			continue
		}
		rows, err := app.FindRecordsByFilter(c, filter, "", 10, 0)
		if err != nil {
			t.Fatalf("filter %s: %v", filter, err)
		}
		if len(rows) == 0 {
			t.Fatalf("filter %s returned no rows", filter)
		}
	}
	router, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := router.BuildMux()
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/api/collections/Members/records?sort="+url.QueryEscape("teams.title"), nil))
	if response.Code != 400 {
		t.Fatalf("private related collection was exposed: %d: %s", response.Code, response.Body.String())
	}
	groups.ListRule = types.Pointer("")
	save(t, app, groups)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/api/collections/Members/records?sort="+url.QueryEscape("teams.title"), nil))
	if response.Code != 200 {
		t.Fatalf("relation rule: %d: %s", response.Code, response.Body.String())
	}
	var result struct {
		TotalItems int
		Items      []any
	}
	json.Unmarshal(response.Body.Bytes(), &result)
	if result.TotalItems != 2 || len(result.Items) != 2 {
		t.Fatalf("relation pagination: %s", response.Body.String())
	}
}

func TestPostgresCaseInsensitiveIndexes(t *testing.T) {
	app, _ := newPostgresApp(t)
	c := core.NewAuthCollection("Accounts")
	c.AddIndex("idx_accounts_email_ci", true, `email COLLATE "nocase"`, "email != ''")
	save(t, app, c)
	r := core.NewRecord(c)
	r.SetEmail("Case@Example.com")
	r.SetPassword("test_password_12345")
	save(t, app, r)
	found, err := app.FindAuthRecordByEmail(c, "CASE@EXAMPLE.COM")
	if err != nil || found.Id != r.Id {
		t.Fatalf("case-insensitive lookup: %v,%v", found, err)
	}
	r = core.NewRecord(c)
	r.SetEmail("case@example.com")
	r.SetPassword("test_password_12345")
	if err := app.Save(r); err == nil {
		t.Fatal("expected case-insensitive uniqueness error")
	}
}

func TestPostgresHelperEdgeCases(t *testing.T) {
	app, _ := newPostgresApp(t)
	var invalidDistance sql.NullFloat64
	if err := app.DB().NewQuery(`SELECT pb_geo_distance(NULL,1,2,3)`).Row(&invalidDistance); err != nil || invalidDistance.Valid {
		t.Fatalf("null coordinates: %v,%v", invalidDistance, err)
	}
	var formatted string
	if err := app.DB().NewQuery(`SELECT pb_strftime('%Y-%m-%d', '0', 'unixepoch')`).Row(&formatted); err != nil || formatted != "1970-01-01" {
		t.Fatalf("unix epoch: %s,%v", formatted, err)
	}
	if err := app.DB().NewQuery(`SELECT pb_strftime('%Y')`).Row(&formatted); err != nil || formatted != types.NowDateTime().Time().Format("2006") {
		t.Fatalf("date format only: %s,%v", formatted, err)
	}
}

func TestPostgresLongRelationAliases(t *testing.T) {
	app, _ := newPostgresApp(t)
	target := core.NewBaseCollection("Target" + strings.Repeat("t", 55))
	target.Fields.Add(&core.TextField{Name: "title"})
	save(t, app, target)
	a := core.NewRecord(target)
	a.Set("title", "A")
	save(t, app, a)
	b := core.NewRecord(target)
	b.Set("title", "B")
	save(t, app, b)
	relA, relB := "relation"+strings.Repeat("r", 50)+"a", "relation"+strings.Repeat("r", 50)+"b"
	source := core.NewBaseCollection("Source" + strings.Repeat("s", 55))
	source.Fields.Add(&core.RelationField{Name: relA, CollectionId: target.Id, MaxSelect: 2}, &core.RelationField{Name: relB, CollectionId: target.Id, MaxSelect: 2})
	save(t, app, source)
	r := core.NewRecord(source)
	r.Set(relA, []string{a.Id})
	r.Set(relB, []string{b.Id})
	save(t, app, r)
	found, err := app.FindRecordsByFilter(source, relA+`.title = 'A' && `+relB+`.title = 'B'`, relA+".title", 10, 0)
	if err != nil || len(found) != 1 {
		t.Fatalf("long relation path collision: %d,%v", len(found), err)
	}
}
