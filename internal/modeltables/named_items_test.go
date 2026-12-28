package modeltables

import (
	"path/filepath"
	"testing"
)

// A table in an item a sensitivity replaces by name is the list's, under
// the list's key, as in a plain list.
func TestDocTableLinksNamedItems(t *testing.T) {
	doc := map[string]any{"expenses": map[string]any{"items": map[string]any{"replace_by_name": []any{
		map[string]any{"name": "A", "rate_by_policy_year": map[string]any{"from_table": "a.csv"}},
	}}}}
	got := DocTableLinks(doc, "", "/m/sens")
	if len(got) != 1 || got[0].Key != "expenses.items.rate_by_policy_year" || got[0].Path != filepath.Clean("/m/sens/a.csv") {
		t.Fatalf("%+v", got)
	}
}
