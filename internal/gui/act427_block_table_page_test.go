package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// ACT-427: the table page of a field writes one table as the field's whole
// value ({from_table: file}). Every assumption offered that page is tried
// with it through the loader, on a product that takes it: a setting whose
// value is a block of parts or a list of items, refused by the loader, must
// not offer the page (NoTablePage); and every block marked is one the loader
// refuses, or a rate whose floor a whole table would drop (kindVRate).
func TestTablePageOnlyWhereOneTableIsTheValue(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	fixtures := map[string]string{projection.ProductPreneed: "liability_assumptions.yaml"}
	for p, s := range map[string]string{projection.ProductWholeLife: "wl", projection.ProductTerm: "term", projection.ProductEndowment: "endowment", projection.ProductSPIA: "spia",
		projection.ProductFDA: "fda", projection.ProductFIA: "fia", projection.ProductUL: "ul", projection.ProductIUL: "iul", projection.ProductISWL: "iswl"} {
		fixtures[p] = "liability_assumptions_" + s + ".yaml"
	}
	dir := t.TempDir()
	for name, body := range map[string]string{"year.csv": "policy_year,rate\n1,0.01\n", "sex.csv": "sex,value\nM,1\nF,1\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// takes reports whether the loader reads a table as the key's whole value
	// on some product: any error but the ones that say its value is no table,
	// and a file that is not there not passed over in silence.
	refusals := []string{"this key's value is none of them", "cannot unmarshal", "takes a list", "must be a list", "unknown key", ".from_table takes ", `unknown field "from_table"`}
	takes := func(f assumptionField) (bool, string) {
		products := f.Products
		if len(products) == 0 {
			products = []string{projection.ProductWholeLife}
		}
		said := ""
		for _, p := range products {
			for _, csv := range []string{"none.csv", "year.csv", "sex.csv"} {
				keys := strings.Split(f.Key, ".")
				text := "format_version: 2\nextends: " + filepath.Join(td, fixtures[p]) + "\n"
				for i, k := range keys[:len(keys)-1] {
					text += strings.Repeat("  ", i) + k + ":\n"
				}
				text += strings.Repeat("  ", len(keys)-1) + keys[len(keys)-1] + ": {from_table: " + csv + "}\n"
				file := filepath.Join(dir, "try.yaml")
				if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
				_, err := assumptions.LoadBasis(file)
				if err == nil {
					return csv != "none.csv", "read with no error"
				}
				said = err.Error()
				refused := false
				for _, r := range refusals {
					refused = refused || strings.Contains(said, r)
				}
				if refused {
					return false, said
				}
				if csv != "none.csv" {
					return true, said
				}
			}
		}
		return false, said
	}
	offered, blocks := 0, 0
	for _, f := range liabilitySchema().Fields {
		if len(f.Products) > 0 && fixtures[f.Products[0]] == "" {
			t.Fatalf("%s: no fixture for %s", f.Key, f.Products[0])
		}
		ok, said := takes(f)
		switch {
		case f.NoTablePage:
			blocks++
			if ok && f.Kind != kindVRate {
				t.Errorf("%s (%s) is marked a block with no table page, but the loader takes a table as its value (%s)", f.Key, f.Kind, said)
			}
		case f.Kind == kindVNumber || f.Kind == kindVVector || f.Kind == kindVVectorEnding:
			offered++
			if !ok && !f.NoRecord {
				t.Errorf("%s (%s) offers a table page the loader does not take: %s", f.Key, f.Kind, said)
			}
		case !ok:
			// A path, a rate table or a list in the file is saved in its own
			// form, never {from_table}; a block or a list of items is not.
			_, form := dedicatedListOf(f.Key, f.Kind)
			if f.IsBlock && form == "" || len(f.Item) > 0 {
				t.Errorf("%s (%s) is a block whose whole table page would write one table over it: %s", f.Key, f.Kind, said)
			}
		}
	}
	if offered < 100 || blocks < 25 {
		t.Errorf("walked %d table inputs and %d blocks: the schema was not read", offered, blocks)
	}
	// A document's list, and a rate given as a block, the same.
	for kind, d := range documentSchemas {
		for _, f := range d.Fields {
			if (len(f.Item) > 0 || f.Kind == kindRateSource) && !f.NoTablePage {
				t.Errorf("%s %s (%s) offers the table page of its whole key", kind, f.Key, f.Kind)
			}
		}
	}
}
