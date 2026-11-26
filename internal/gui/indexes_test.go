package gui

import (
	"reflect"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The indexes a field offers are the ones its loader declares (TB1a §3:
// declared once, on the loader's field): a field offering an index its
// loader does not declare fails, and so does an over-time key whose field
// offers none.
func TestFieldIndexesMatchLoader(t *testing.T) {
	declared := assumptions.OverTimeKeys()
	n := 0
	for _, f := range assumptionFields {
		want, overTime := declared[f.Key]
		for _, ix := range f.Indexes {
			if !slices.Contains(want, ix) {
				t.Errorf("%s offers the index %s, which its loader does not declare (%v)", f.Key, ix, want)
			}
		}
		if overTime && !slices.Equal(f.Indexes, want) {
			t.Errorf("%s: indexes %v, the loader declares %v", f.Key, f.Indexes, want)
		}
		if overTime {
			n++
		}
	}
	if n < 20 {
		t.Errorf("only %d over-time fields matched the loader's keys", n)
	}
	// A list item's fields (documents.go) read their field's tag.
	for list, shape := range assumptions.FileShapes() {
		for _, f := range reflectFields(reflect.TypeOf(shape), "") {
			want := declared[list+"."+f.Key]
			if !slices.Equal(f.Indexes, want) {
				t.Errorf("%s.%s: indexes %v, the loader declares %v", list, f.Key, f.Indexes, want)
			}
		}
	}
	if f, _ := fieldByKey("lapse.rates_by_policy_year"); !slices.Equal(f.Indexes, assumptions.PolicyTableIndexes()) { // every policy index (TG1a)
		t.Errorf("lapse rates: %v", f.Indexes)
	}
}
