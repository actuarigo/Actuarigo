package assumptions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A holdings field's text table along an index is read through the index
// schedule over its rows' positions: each holding's row gives its text
// (walk finding 97). Two indexes are refused in words, not a panic.
func TestHoldingFieldTextTableIndex(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "r.csv"), []byte("years_to_maturity,value\n20,A\n1,AA\n"), 0o644)
	r, err := NewHoldingFieldRules(map[string]any{"from_table": "r.csv"}, "rating", filepath.Join(dir, "bonds.yaml"), true)
	if err != nil {
		t.Fatal(err)
	}
	s, texts := r.scheduleText(Holding{})
	if s == nil || texts[int(s.Value(0))] != "AA" || texts[int(s.Value(19))] != "AA" || texts[int(s.Value(25))] != "A" {
		t.Fatalf("the schedule %+v over %v", s, texts)
	}
	if v, _ := r.HoldingText(Holding{}); v != "AA" {
		t.Errorf("the first row along the index reads %q", v)
	}
	os.WriteFile(filepath.Join(dir, "r2.csv"), []byte("years_to_maturity,loan_age,value\n1,0,AA\n20,0,A\n"), 0o644)
	_, err = NewHoldingFieldRules(map[string]any{"from_table": "r2.csv"}, "rating", filepath.Join(dir, "bonds.yaml"), true)
	if err == nil || !strings.Contains(err.Error(), "a table of text steps along one index: remove its loan age column") {
		t.Fatalf("two indexes: %v", err)
	}
}

// Every broken field of a holdings format is reported at once: a table
// that cannot be read, and two fields whose rules read each other.
func TestHoldingDerivedFieldsEveryError(t *testing.T) {
	dir := t.TempDir()
	specs := []DerivedSpec{
		{Num: 0, Field: "par", Spec: map[string]any{"from_table": "nope.csv"}},
		{Num: 1, Field: "rating", Spec: []any{map[string]any{"sector": "abs", "value": "AA"}, map[string]any{"value": "A"}}, Text: true},
		{Num: 2, Field: "asset_class", Spec: []any{map[string]any{"rating": "AAA", "value": "abs"}, map[string]any{"value": "other"}}, Text: true},
	}
	keys := map[string]string{"rating": "rating", "sector": "asset_class"}
	_, err := NewHoldingDerivedFields(specs, filepath.Join(dir, "f.yaml"), func(string) bool { return true }, "known", keys)
	if err == nil || !strings.Contains(err.Error(), "fields.par") || !strings.Contains(err.Error(), "read rating back") {
		t.Fatalf("got %v, want both the table and the loop", err)
	}
}

// A text in a number field's rules is said without the built YAML's place
// or the rule's key (walk finding 97).
func TestHoldingFieldRulesTextValue(t *testing.T) {
	_, err := NewHoldingFieldRules([]any{map[string]any{"grp": "G1", "value": "abc"}, map[string]any{"value": 1}}, "par", "bonds.yaml", false)
	t.Logf("%q", err)
	if err == nil || err.Error() != `fields.par: a rule's value takes a number, not "abc"` {
		t.Fatalf("got %v", err)
	}
}

// A number field's table along years to maturity is read: its schedule
// steps along the index, and the rule's own value is the first row's
// (walk finding 97). Every holding index is read; the WAL at valuation,
// which only a table read on its own takes, is refused in words.
func TestHoldingFieldNumberTableIndex(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "t.csv"), []byte("years_to_maturity,value\n1,1.01\n20,1.02\n"), 0o644)
	r, err := NewHoldingFieldRules(map[string]any{"from_table": "t.csv"}, "call_price", filepath.Join(dir, "bonds.yaml"), false)
	if err != nil {
		t.Fatal(err)
	}
	s := r.schedule(Holding{})
	if s == nil || s.Index != IndexYearsToMaturity || s.Value(0) != 1.01 || s.Value(19) != 1.01 || s.Value(25) != 1.02 {
		t.Fatalf("the schedule: %+v", s)
	}
	if v, _ := r.HoldingText(Holding{}); v != "1.01" {
		t.Errorf("the first row's value %q", v)
	}
	for _, ix := range HoldingIndexes { // every index the holdings' lookup reads
		os.WriteFile(filepath.Join(dir, "a.csv"), []byte(ix+",value\n1,1.01\n5,1.02\n"), 0o644)
		if ix == IndexTenor {
			os.WriteFile(filepath.Join(dir, "a.csv"), []byte(ix+",value\n1y,1.01\n5y,1.02\n"), 0o644)
		}
		r, err := NewHoldingFieldRules(map[string]any{"from_table": "a.csv"}, "call_price", filepath.Join(dir, "bonds.yaml"), false)
		if err != nil || r.schedule(Holding{}) == nil || r.schedule(Holding{}).Index != ix {
			t.Errorf("a table along %s: %v", ix, err)
		}
	}
	os.WriteFile(filepath.Join(dir, "w.csv"), []byte("wal_at_valuation,value\n0,1.01\n5,1.02\n"), 0o644)
	if _, err := NewHoldingFieldRules(map[string]any{"from_table": "w.csv"}, "call_price", filepath.Join(dir, "bonds.yaml"), false); err == nil || !strings.Contains(err.Error(), "does not read a table by wal at valuation") {
		t.Errorf("a table along the WAL at valuation: %v", err)
	}
}

// SetKey sets what field reads, for every holding key.
func TestHoldingSetKey(t *testing.T) {
	for _, k := range HoldingRuleKeys() {
		var h Holding
		if !h.SetKey(k, "X") || h.field(k) != "X" {
			t.Errorf("%s: set %v, read %q", k, h.SetKey(k, "X"), h.field(k))
		}
	}
	var h Holding
	if h.SetKey("grp", "X") {
		t.Error("an attribute set as a holding key")
	}
}

// A holdings format's field takes a rule's own table, as an asset file's
// inputs do; a rule with no value, or a table's missing row, is a blank cell.
func TestHoldingFieldRuleOwnTable(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "t.csv"), []byte("rating,value\nAAA,101\nBBB,99\n"), 0o644)
	r, err := NewHoldingFieldRules([]any{map[string]any{"rating": "A", "value": 100}, map[string]any{"kind": "bonds", "from_table": "t.csv"}, map[string]any{"value": nil}}, "call_price", filepath.Join(dir, "bonds.yaml"), false)
	if err != nil {
		t.Fatal(err)
	}
	for h, want := range map[[2]string]string{{"A", "bonds"}: "100", {"AAA", "bonds"}: "101", {"BBB", "bonds"}: "99", {"BB", "bonds"}: "", {"BBB", "mortgages"}: ""} {
		if got, err := r.HoldingText(Holding{Rating: h[0], Kind: h[1]}); err != nil || got != want {
			t.Errorf("%v: %q %v, want %q", h, got, err, want)
		}
	}
}
