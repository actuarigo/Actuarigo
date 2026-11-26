package projection

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A product file with every formerly required key left out loads, its
// product's block blank (ProductBlocks), and a record giving only its
// identity fields projects a month (a face or annuity payment left blank
// is 0; an FIA's strategies left blank hold its account value in the
// basis' fixed strategy): nothing is required (UI02_2a, the project rules "Nothing is
// required, nothing nags"). The blank meanings are checked key by key in
// assumptions' TestBlankKeysLoadAsNone; here the whole product runs.
func TestBlankProductRunsOneMonth(t *testing.T) {
	dir := t.TempDir()
	basisPath := filepath.Join(dir, "blank.yaml")
	if err := os.WriteFile(basisPath, []byte("basis_name: blank\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const identity = "name: blank\nfile: {type: delimited, header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n" +
		"  issue_age: {column: age}\n  issue_date: {column: date, date_format: YYYY-MM-DD}\n"
	valuation := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	for _, p := range []string{ProductTerm, ProductWholeLife, ProductPreneed, ProductEndowment, ProductSPIA, ProductFDA, ProductUL, ProductISWL, ProductFIA} {
		t.Run(p, func(t *testing.T) {
			path := basisPath
			if p == ProductFIA { // an index strategy, then a fixed one with every key blank: a rate of 0
				path = filepath.Join(dir, "fia.yaml")
				if err := os.WriteFile(path, []byte("basis_name: blank\nfixed_indexed_annuity:\n  strategies: [{name: IDX, method: cap}, {name: FIXED}]\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			b, err := assumptions.LoadBasisWith(path, assumptions.LoadOptions{Blocks: ProductBlocks(p),
				Check: func(b *assumptions.Basis) error { return CheckBasis(p, b) }})
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			layout, rows := identity, "id,sex,age,date\nA,M,50,2020-01-01\n"
			ir, err := NewInforceReader(strings.NewReader(rows), parseLayout(t, layout))
			if err != nil {
				t.Fatal(err)
			}
			ir.SetBasis(b)
			ir.SetValuationDate(valuation)
			if err := ir.SetProduct(p); err != nil {
				t.Fatalf("product: %v", err)
			}
			mp, err := ir.Next()
			if err != nil {
				t.Fatalf("record: %v", err)
			}
			if p == ProductFIA && (len(mp.FIA.Strategies) != 1 || mp.FIA.Strategies[0] != "FIXED" || len(mp.FIA.PremiumAllocation) != 1 || mp.FIA.PremiumAllocation[0] != 1) {
				t.Errorf("strategies %v, allocation %v: want all in the basis' fixed strategy", mp.FIA.Strategies, mp.FIA.PremiumAllocation)
			}
			if mp.PolicyCount != 1 || mp.Face != 0 || mp.Annuity.Payment != 0 {
				t.Errorf("policies per record %v, want 1 (blank)", mp.PolicyCount)
			}
			res, err := Project(mp, b, Config{Product: p, HorizonMonths: 1, ValuationDate: valuation})
			if err != nil {
				t.Fatalf("project: %v", err)
			}
			if res.Flows.Deaths == nil || res.Flows.Deaths[0] != 0 { // no mortality table: no deaths
				t.Errorf("deaths %v, want 0 (no mortality table)", res.Flows.Deaths)
			}
			if pv := res.PV.NetOutgoLessPremiums(); math.IsNaN(pv) || math.IsInf(pv, 0) {
				t.Errorf("net PV %v: a blank is never a NaN", pv)
			}
		})
	}
}

// An FIA record leaving its strategies blank on a basis with no fixed
// strategy holds all its account value in a fixed account crediting the
// blank declared rate, 0 (decided 2026-11-05): never refused,
// whether the basis has no strategy or only index strategies (one of them
// named as the fixed account would be: the fixed account takes a number).
func TestBlankFIAStrategiesNoFixedStrategy(t *testing.T) {
	valuation := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct{ basis, want string }{
		{"basis_name: blank\n", assumptions.BlankFixedName},
		{"basis_name: blank\nfixed_indexed_annuity:\n  strategies: [{name: fixed_account, method: cap}]\n", assumptions.BlankFixedName + "_2"},
	} {
		path := filepath.Join(t.TempDir(), "fia.yaml")
		if err := os.WriteFile(path, []byte(c.basis), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := assumptions.LoadBasisWith(path, assumptions.LoadOptions{Blocks: ProductBlocks(ProductFIA)})
		if err != nil {
			t.Fatal(err)
		}
		l := parseLayout(t, "name: blank\nfile: {type: delimited, header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n"+
			"  issue_age: {column: age}\n  issue_date: {column: date, date_format: YYYY-MM-DD}\n  account_value: {column: av}\n")
		ir, err := NewInforceReader(strings.NewReader("id,sex,age,date,av\nA,M,50,2020-01-01,1000\n"), l)
		if err != nil {
			t.Fatal(err)
		}
		ir.SetBasis(b)
		ir.SetValuationDate(valuation)
		if err := ir.SetProduct(ProductFIA); err != nil {
			t.Fatal(err)
		}
		mp, err := ir.Next()
		if err != nil {
			t.Fatalf("%q: refused: %v", c.basis, err)
		}
		if len(mp.FIA.Strategies) != 1 || mp.FIA.Strategies[0] != c.want || mp.FIA.Values[0] != 1000 {
			t.Errorf("%q: strategies %v %v, want all in %s", c.basis, mp.FIA.Strategies, mp.FIA.Values, c.want)
		}
		if got := ir.BlankFields(); len(got) != 1 || got[0].Label != "Index strategies" || !strings.Contains(got[0].Blank, "fixed account") {
			t.Errorf("%q: run log %+v, want one warning for the strategies", c.basis, got)
		}
		res, err := Project(mp, b, Config{Product: ProductFIA, HorizonMonths: 2, ValuationDate: valuation})
		if err != nil {
			t.Fatalf("%q: project: %v", c.basis, err)
		}
		if av := res.Flows.AccountValue; av[0] != 1000 || av[1] != 1000 { // credited 0, no charges
			t.Errorf("%q: account value %v, want 1000 (a rate of 0)", c.basis, av)
		}
	}
}

// A record leaving sex, issue age or issue date blank, or a layout mapping
// none of them, runs at their blank meaning: male, 0, 2000-01-01, with one
// run-log warning per field (decided 2026-11-05).
func TestBlankIdentityFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "blank.yaml")
	if err := os.WriteFile(path, []byte("basis_name: blank\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasisWith(path, assumptions.LoadOptions{Blocks: ProductBlocks(ProductTerm)})
	if err != nil {
		t.Fatal(err)
	}
	valuation := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct{ layout, rows string }{
		{"  sex: {column: sex}\n  issue_age: {column: age}\n  issue_date: {column: date, date_format: YYYY-MM-DD}\n", "id,sex,age,date\nA,,,\nB,,,\n"},
		{"", "id\nA\nB\n"},
	} {
		l := parseLayout(t, "name: blank\nfile: {type: delimited, header: true}\nfields:\n  id: {column: id}\n"+c.layout)
		ir, err := NewInforceReader(strings.NewReader(c.rows), l)
		if err != nil {
			t.Fatal(err)
		}
		ir.SetBasis(b)
		ir.SetValuationDate(valuation)
		if err := ir.SetProduct(ProductTerm); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			mp, err := ir.Next()
			if err != nil {
				t.Fatalf("%q: refused: %v", c.layout, err)
			}
			if mp.Sex != assumptions.Male || mp.IssueAge != 0 || !mp.IssueDate.Equal(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)) {
				t.Errorf("%q: sex %v, issue age %d, issue date %v; want male, 0, 2000-01-01", c.layout, mp.Sex, mp.IssueAge, mp.IssueDate)
			}
			if _, err := Project(mp, b, Config{Product: ProductTerm, HorizonMonths: 1, ValuationDate: valuation}); err != nil {
				t.Fatalf("%q: project: %v", c.layout, err)
			}
		}
		got := ir.BlankFields()
		want := []BlankField{{"Sex", "male", 2}, {"Issue age", "0", 2}, {"Issue date", "2000-01-01", 2}}
		if len(got) < 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
			t.Errorf("%q: run log %+v, want %+v first", c.layout, got, want)
		}
	}
}
