package projection

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A flat rate in place of a table file (UI03: mortality.table: 0.003)
// projects exactly as the CSV file holding that rate at every age and
// policy year: UL's mortality, COI rates and surrender charge, every
// column of every policy bit for bit.
func TestFlatRateTableProjectsAsItsCSV(t *testing.T) {
	base, err := filepath.Abs("../testdata/liability_assumptions_ul.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ageCSV := func(name, rate string) string {
		var b strings.Builder
		b.WriteString("attained_age,rate\n")
		for age := 0; age <= 120; age++ {
			fmt.Fprintf(&b, "%d,%s\n", age, rate)
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	over := func(name, mort, coi, sc string) string {
		body := fmt.Sprintf("extends: %s\nmortality:\n  table: %s\nuniversal_life:\n  coi:\n    table: %s\n  surrender_charge_per_1000:\n    table: %s\n", base, mort, coi, sc)
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	flat := over("flat.yaml", "0.003", "0.9", "35")
	scCSV := func(name, rate string) string { // a standard table (TB5): issue ages 0 to 120, policy years 1 to 121
		var b strings.Builder
		b.WriteString("issue_age,policy_year,rate\n")
		for age := 0; age <= 120; age++ {
			for y := 1; y <= 121; y++ {
				fmt.Fprintf(&b, "%d,%d,%s\n", age, y, rate)
			}
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	file := over("file.yaml", ageCSV("q.csv", "0.003"), ageCSV("coi.csv", "0.9"), scCSV("sc.csv", "35"))
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	engine := func(path string) *Engine {
		b, err := assumptions.LoadBasis(path)
		if err != nil {
			t.Fatal(err)
		}
		e, err := NewEngine(b, s.Config(Line{Product: ProductUL}))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	ef, ec, shipped := engine(flat), engine(file), engine(base)
	mps := readFile(t, ProductUL, "../testdata/inforce/actuarigo_ul.yaml", "../testdata/modelpoints_ul.csv")
	if len(mps) > 20 {
		mps = mps[:20]
	}
	moved := false
	for _, mp := range mps {
		a, errA := ef.Project(mp)
		b, errB := ec.Project(mp)
		if errA != nil || errB != nil {
			t.Fatalf("%s: %v %v", mp.ID, errA, errB)
		}
		// The summary names the table: the flat rate as written, the file
		// by its path.
		if a.Summary.MortalityTable != "0.003" {
			t.Errorf("%s: the summary names the table %q, want 0.003", mp.ID, a.Summary.MortalityTable)
		}
		a.Summary.MortalityTable = b.Summary.MortalityTable
		// The policy's basis it carries names its tables too.
		a.Summary.UniversalLife, b.Summary.UniversalLife = nil, nil
		if d := bitDiff(reflect.ValueOf(a.Summary), reflect.ValueOf(b.Summary), "Summary"); d != "" {
			t.Errorf("%s: the flat rates project differently from their CSV files: %s", mp.ID, d)
		}
		if d := bitDiff(reflect.ValueOf(a.Flows), reflect.ValueOf(b.Flows), "CashFlows"); d != "" {
			t.Errorf("%s: the flat rates project differently from their CSV files: %s", mp.ID, d)
		}
		if c, err := shipped.Project(mp); err == nil && bitDiff(reflect.ValueOf(a.Flows), reflect.ValueOf(c.Flows), "CashFlows") != "" {
			moved = true
		}
	}
	if !moved {
		t.Error("the flat rates project as the shipped tables do: the test reads no flat rate")
	}
}
