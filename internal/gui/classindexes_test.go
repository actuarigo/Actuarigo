package gui

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
)

// The class page's fields offer the holdings indexes their loader declares
// (TB1b: declared once, on the class file's fields; TB1a's indexes): the
// per-holding rates read over a holding's life, and no other key.
func TestClassFieldIndexesMatchLoader(t *testing.T) {
	declared := assets.ClassKeyIndexes()
	if want := []string{"defaults.rate", "investment_expense", "prepayment.cpr"}; !slices.Equal(slices.Sorted(maps.Keys(declared)), want) {
		t.Fatalf("class keys with indexes %v, want %v", declared, want)
	}
	n := 0
	for _, f := range reflectFields(reflect.TypeOf(assets.ClassFileShape()), "") {
		if want := declared[f.Key]; !slices.Equal(f.Indexes, want) {
			t.Errorf("%s: indexes %v, the loader declares %v", f.Key, f.Indexes, want)
		}
		if len(f.Indexes) > 0 {
			n++
			if !slices.Equal(f.Indexes, assumptions.HoldingIndexes) {
				t.Errorf("%s: indexes %v, want every holding index", f.Key, f.Indexes)
			}
		}
	}
	if n != len(declared) {
		t.Errorf("%d class fields offer indexes, the loader declares %d", n, len(declared))
	}
}
