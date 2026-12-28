package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ACT-427: the server's own guard. Posted directly, for every block and list
// of the liability schema: a save giving it one table as its value, in each
// form a page sends, is refused in plain words with nothing written, on a
// product's file and on a sensitivity's; and so is the table's own file.
func TestServerRefusesOneTableOverABlock(t *testing.T) {
	s := (&Server{})
	dir := t.TempDir()
	product := filepath.Join(dir, "p.yaml")
	base, err := filepath.Abs("../../testdata/liability_assumptions_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const table = "tables/t.csv"
	raw := map[string]any{"from_table": table}
	blocks := 0
	for _, f := range liabilitySchema().Fields {
		if !f.NoTablePage {
			continue
		}
		blocks++
		new := filepath.Join(dir, "tables", "new.csv")
		if _, err := s.tableWrite(postTable(t, tableWriteReq{Path: new, Key: f.Key, Header: []string{"rate"}, Rows: [][]string{{"0.0123"}}})); err == nil || !strings.Contains(err.Error(), "one table cannot take its place") {
			t.Errorf("%s: a new table for the whole block: %v", f.Key, err)
		}
		if _, err := os.Stat(filepath.Dir(new)); err == nil {
			t.Fatalf("%s: a refused table left its file or folder", f.Key)
		}
		if f.Kind == kindVRate {
			continue // the loader reads a rate from a table; its parts have their own places
		}
		for _, sens := range []bool{false, true} {
			text := "format_version: 2\nextends: " + base + "\n"
			if err := os.WriteFile(product, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			for form, v := range map[string]any{"a rule": []any{map[string]any{"when": map[string]any{}, "raw": raw}}, "the mapping": raw,
				"a rule's value": []any{map[string]any{"when": map[string]any{}, "value": raw}}, "an item": []any{raw}} {
				req := docReq{Kind: docLiability, Path: product, Product: "fda", Values: map[string]any{f.Key: v}, Extends: base, Overrides: []string{f.Key}}
				if !sens {
					req.Extends, req.Overrides = "", nil
				}
				out := s.save(req)
				said := strings.Join(out["errors"].([]string), " ")
				if out["saved"] != false || !strings.Contains(said, "one table cannot take its place") {
					t.Errorf("%s as %s (sensitivity %v): saved %v, %q", f.Key, form, sens, out["saved"], said)
				}
				if got, _ := os.ReadFile(product); string(got) != text {
					t.Fatalf("%s as %s (sensitivity %v): a refused save wrote the file:\n%s", f.Key, form, sens, got)
				}
			}
		}
	}
	if blocks < 25 {
		t.Errorf("%d blocks tried", blocks)
	}
}

// A table is written for no key a document does not have (an FDA's MVA parts
// were posted as cap, floor and market_rate.spread); every key that has a
// table page keeps it.
func TestTableWriteKeys(t *testing.T) {
	for _, k := range []string{"cap", "floor", "market_rate.spread", "nothing", ""} {
		if tableKeyRefusal(k, false) == nil || tableKeyRefusal(k, true) == nil {
			t.Errorf("%q: a table may be written for it", k)
		}
	}
	keys := []string{"treaty.rates", "riders[0].claim_rate.table", "expenses.items[2].rate", "account_value.crediting.renewal.spread", "mortality.improvement.scale", "nier"}
	for _, f := range liabilitySchema().Fields {
		if !f.NoTablePage {
			keys = append(keys, f.Key)
		}
	}
	for _, d := range documentSchemas {
		for _, f := range d.Fields {
			keys = append(keys, f.Key)
		}
	}
	for _, h := range valuationHomes {
		if h.Kind == vkTable {
			keys = append(keys, h.Key)
		}
	}
	for _, k := range keys {
		if err := tableKeyRefusal(k, false); err != nil {
			t.Errorf("%s: %v", k, err)
		}
	}
	if err := tableKeyRefusal("riders", true); err != nil {
		t.Errorf("a rider's own file from the Tables page: %v", err)
	}
}

// A file that already holds one table as a block (saved so by an earlier
// version) can still be saved: the page puts the setting right.
func TestHeldWholeTableStillSaves(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "p.yaml")
	base, _ := filepath.Abs("../../testdata/liability_assumptions_fda.yaml")
	if err := os.WriteFile(p, []byte("format_version: 2\nextends: "+base+"\nmortality:\n  improvement: {from_table: tables/t.csv}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	v := []any{map[string]any{"when": map[string]any{}, "raw": map[string]any{"from_table": "tables/t.csv"}}}
	if err := (&Server{}).wholeTableRefusal(docReq{Kind: docLiability, Path: p, Values: map[string]any{"mortality.improvement": v}}); err != nil {
		t.Errorf("a save beside a setting the file already holds so: %v", err)
	}
}

func postTable(t *testing.T, req tableWriteReq) *http.Request {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return httptest.NewRequest("POST", "/api/table/write", bytes.NewReader(body))
}

// A block inside a block, or an item, given one table by a direct post: the
// table's key is not refused for a nested block (tableKeyRefusal knows the
// settings' own keys and their items), and no page leads to one; a save that
// names it is never silent: the loader's reason is given.
func TestNestedBlockOnOneTableIsSaid(t *testing.T) {
	for _, k := range []string{"expenses.items[0]", "riders[2]", "account_value.crediting[1]"} {
		if tableKeyRefusal(k, false) == nil {
			t.Errorf("%s: a new table may be written for a whole item", k)
		}
	}
	table := map[string]any{"from_table": "t.csv"}
	for _, c := range []struct {
		name, file, product, key string
		value                    any
		saved                    bool // saved, and said not to load
	}{
		{"a crediting's renewal", "liability_assumptions_fda.yaml", "fda", "account_value.crediting", []any{map[string]any{"when": map[string]any{}, "value": map[string]any{"method": "portfolio", "renewal": table}}}, false},
		{"a market value adjustment's rate", "liability_assumptions_fda.yaml", "fda", "account_value.contract.market_value_adjustment", []any{map[string]any{"when": map[string]any{}, "value": map[string]any{"formula": "standard", "market_rate": table}}}, false},
		{"a rider's claim rate", "riders_term.yaml", "term", "riders", []any{map[string]any{"name": "ADB", "kind": "accidental_death", "claim_rate": []any{map[string]any{"when": map[string]any{}, "raw": table}}}}, true},
	} {
		dir := t.TempDir()
		base, err := filepath.Abs("../../testdata/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "p.yaml")
		text := "format_version: 2\nextends: " + base + "\n"
		os.WriteFile(path, []byte(text), 0o644)
		os.WriteFile(filepath.Join(dir, "t.csv"), []byte("value\n0.01\n"), 0o644)
		out := (&Server{}).save(docReq{Kind: docLiability, Path: path, Product: c.product, Values: map[string]any{c.key: c.value}, Extends: base, Overrides: []string{c.key}})
		got, _ := os.ReadFile(path)
		if errs, _ := out["errors"].([]string); len(errs) == 0 {
			t.Errorf("%s on one table: nothing is said (saved %v)\n%s", c.name, out["saved"], got)
		} else {
			t.Logf("%s: saved %v: %v", c.name, out["saved"], errs)
		}
		if out["saved"] != c.saved || !c.saved && string(got) != text {
			t.Errorf("%s on one table: saved %v, want %v; the file:\n%s", c.name, out["saved"], c.saved, got)
		}
	}
}
