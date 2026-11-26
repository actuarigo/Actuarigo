package gui

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// A table file's Value is a flat rate (UI03): a number in place of the
// file name, written as a YAML number (never a quoted path) and read back
// as one; a table's in-force codes may name a flat rate or a file.
func TestEmitFlatRateTable(t *testing.T) {
	dir := filepath.FromSlash("/data/cfg")
	for key, rules := range map[string]string{
		"mortality.table":                                `[{"when": {}, "value": 0.002}]`,
		"universal_life.coi.table":                       `[{"when": {}, "value": "1.25"}]`,
		"dividends.scale.table":                          `[{"when": {}, "value": 3}]`,
		"universal_life.surrender_charge_per_1000.table": `[{"when": {}, "value": 40}]`,
	} {
		f, ok := fieldByKey(key)
		if !ok {
			t.Fatalf("no field %s", key)
		}
		var v any
		if err := json.Unmarshal([]byte(rules), &v); err != nil {
			t.Fatal(err)
		}
		got, err := emitField(f, v, dir, "  ")
		if err != nil || strings.ContainsAny(got, `"'/`) || strings.TrimSpace(got) == "" {
			t.Errorf("%s: %q (%v), want a bare number", key, got, err)
		}
	}
	f, _ := fieldByKey("mortality.table")
	var v any
	_ = json.Unmarshal([]byte(`[{"when": {}, "raw": {"from_inforce": "uw", "codes": {"GI": 0.01, "SI": "tables/si.csv"}}}]`), &v)
	got, err := emitField(f, v, dir, "  ")
	if err != nil || !strings.Contains(got, "GI: 0.01") || !strings.Contains(got, "tables/si.csv") || !strings.Contains(got, "from_inforce: uw") {
		t.Errorf("codes: %q (%v)", got, err)
	}
	ap, _ := fieldByKey("account_value.contract.annuitization_purchase.mortality")
	if got, err := emitField(ap, []any{map[string]any{"when": map[string]any{}, "value": 0.004}}, dir, "  "); err != nil || got != " 0.004" {
		t.Errorf("annuitization purchase mortality: %q (%v)", got, err)
	}
	read, err := parseAssumptions([]byte("mortality:\n  table: 0.002\n"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(read["mortality.table"])
	if !strings.Contains(string(b), "0.002") {
		t.Errorf("read back: %s", b)
	}
	t.Logf("read back: %s", b)
}
