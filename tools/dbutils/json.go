package dbutils

import (
	"fmt"
	"strings"
)

// JSONEach normalizes single and multiple PocketBase values and exposes a text
// value column, suitable for relation ids and multi-select comparisons.
func JSONEach(column string) string {
	return fmt.Sprintf(`pb_each([[%s]]::text)`, column)
}

// JSONArrayLength returns zero for null/empty single fields.
func JSONArrayLength(column string) string {
	return fmt.Sprintf(`jsonb_array_length(pb_array([[%s]]::text))`, column)
}

// JSONExtract extracts a JSON path as text. Callers cast numeric comparisons
// explicitly because PostgreSQL (unlike SQLite) has static expression types.
func JSONExtract(column string, path string) string {
	parts := jsonPathParts(path)
	for i := range parts {
		parts[i] = "'" + strings.ReplaceAll(parts[i], "'", "''") + "'"
	}
	return fmt.Sprintf(`(pb_json([[%s]]::text) #>> ARRAY[%s]::text[])`, column, strings.Join(parts, ","))
}

func jsonPathParts(path string) []string {
	path = strings.TrimPrefix(path, ".")
	path = strings.ReplaceAll(path, "[", ".")
	path = strings.ReplaceAll(path, "]", "")
	path = strings.TrimPrefix(path, ".")
	if path == "" {
		return nil
	}
	return strings.Split(path, ".")
}
