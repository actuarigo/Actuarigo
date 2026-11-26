package projection

import "testing"

// Every catalogue field is a column of the built-in standard layout, named
// as the field, so a new field is in it.
func TestStandardLayoutCoversCatalogue(t *testing.T) {
	l, err := LoadInforceLayout(BuiltinStandardLayout)
	if err != nil {
		t.Fatal(err)
	}
	if !l.Standard() || l.FixedWidth || !l.Header {
		t.Fatalf("layout %+v", l)
	}
	cols := map[string]string{}
	for _, m := range l.Mappings() {
		cols[m.Field] = m.Column
	}
	for _, f := range FieldNames() {
		if cols[f] != f {
			t.Errorf("field %s: column %q", f, cols[f])
		}
	}
}
