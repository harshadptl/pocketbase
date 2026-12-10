package dbutils_test

import (
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/tools/dbutils"
)

func TestJSONEach(t *testing.T) {
	result := dbutils.JSONEach("a.b")

	expected := "pb_each([[a.b]]::text)"

	if result != expected {
		t.Fatalf("Expected\n%v\ngot\n%v", expected, result)
	}
}

func TestJSONArrayLength(t *testing.T) {
	result := dbutils.JSONArrayLength("a.b")

	expected := "jsonb_array_length(pb_array([[a.b]]::text))"

	if result != expected {
		t.Fatalf("Expected\n%v\ngot\n%v", expected, result)
	}
}

func TestJSONExtract(t *testing.T) {
	scenarios := []struct {
		name     string
		column   string
		path     string
		expected string
	}{
		{
			"empty path",
			"a.b",
			"",
			"(pb_json([[a.b]]::text) #>> ARRAY[]::text[])",
		},
		{
			"starting with array index",
			"a.b",
			"[1].a[2]",
			"(pb_json([[a.b]]::text) #>> ARRAY['1','a','2']::text[])",
		},
		{
			"starting with key",
			"a.b",
			"a.b[2].c",
			"(pb_json([[a.b]]::text) #>> ARRAY['a','b','2','c']::text[])",
		},
	}

	for _, s := range scenarios {
		t.Run(s.name, func(t *testing.T) {
			result := dbutils.JSONExtract(s.column, s.path)

			if result != s.expected {
				t.Fatalf("Expected\n%v\ngot\n%v", s.expected, result)
			}
		})
	}
}
