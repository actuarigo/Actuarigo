package gui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// ACT-487: what a page marks for a market value adjustment's choice the file
// leaves out (PartBlanks) is what each product's loader makes of a file
// without it.
func TestMVAPartBlanksAreTheLoaders(t *testing.T) {
	rates, err := scenarios.LoadInterestRates("../../testdata/interest_scenarios_3.yaml")
	if err != nil {
		t.Fatal(err)
	}
	levels, err := scenarios.LoadIndexLevels("../../testdata/index_scenarios.yaml")
	if err != nil {
		t.Fatal(err)
	}
	load := func(t *testing.T, parent, body string) *assumptions.Basis {
		t.Helper()
		from, err := filepath.Abs(filepath.Join("..", "..", "testdata", parent))
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(t.TempDir(), "mva.yaml")
		if err := os.WriteFile(p, []byte("format_version: 2\nextends: "+from+"\n"+body), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := assumptions.LoadBasisWith(p, assumptions.LoadOptions{InterestRates: &rates, IndexLevels: &levels})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	type varied = assumptions.Varying[*assumptions.AVMarketValueAdjustment]
	products := map[string]struct {
		parent, body string
		mva          func(*assumptions.Basis) varied
	}{
		"account_value.contract.market_value_adjustment": {"liability_assumptions_fda.yaml", "account_value:\n  contract:\n    ",
			func(b *assumptions.Basis) varied { return b.AccountValue.MVA }},
		"fixed_indexed_annuity.contract.market_value_adjustment": {"liability_assumptions_fia.yaml", "fixed_indexed_annuity:\n  contract:\n    ",
			func(b *assumptions.Basis) varied { return b.FixedIndexedAnnuity.MVA }},
		"interest_sensitive_whole_life.market_value_adjustment": {"iswl_mva.yaml", "interest_sensitive_whole_life:\n  ",
			func(b *assumptions.Basis) varied { return b.ISWL.MVA }},
	}
	seen := 0
	for _, f := range assumptionFields {
		if f.Kind != kindVMVA {
			continue
		}
		seen++
		t.Run(f.Key, func(t *testing.T) {
			p, ok := products[f.Key]
			if !ok {
				t.Fatal("a market value adjustment this test does not load: add it to products")
			}
			vs := p.mva(load(t, p.parent, p.body+"market_value_adjustment: {market_rate: {rate: 0.05}}\n")).Values()
			if len(vs) != 1 || vs[0] == nil {
				t.Fatalf("the loader gave %d adjustments", len(vs))
			}
			m := vs[0]
			for key, runs := range map[string]any{"formula": string(m.Formula), "limit_to_surrender_charge": m.LimitToSurrenderCharge, "renews": m.Renews} {
				if shows, ok := f.PartBlanks[key]; !ok || shows != runs {
					t.Errorf("%s left out: the page marks %v, the loader runs %v", key, shows, runs)
				}
			}
		})
	}
	if seen != len(products) {
		t.Errorf("%d market value adjustments in the field table, want %d", seen, len(products))
	}
}

// ACT-487: every yes/no of a rider (an income rider's, a benefit rider's) is
// marked, when the file leaves it out, as the loader has it: Yes where its
// field's Default is true, else No (itempage.js).
func TestRiderYesNoBlanksAreTheLoaders(t *testing.T) {
	glwb, err := assumptions.ReadGLWB([]byte("roll_up: {rate: 0.05}\n"), "glwb", "")
	if err != nil {
		t.Fatal(err)
	}
	rider, err := assumptions.ReadRider([]byte("name: CI\nkind: accelerated_ci\n"), 0)
	if err != nil {
		t.Fatal(err)
	}
	sch, err := schemaFor(docLiability) // the lists' item fields, as the page gets them
	if err != nil {
		t.Fatal(err)
	}
	income := map[string]bool{"roll_up.until_first_withdrawal": glwb.RollUp.UntilFirstWithdrawal, "ratchet_after_withdrawals": glwb.RatchetAfterWithdrawals}
	for list, runs := range map[string]map[string]bool{
		"account_value.contract.glwb":         income,
		"fixed_indexed_annuity.contract.glwb": income,
		"riders":                              {"residual_death_benefit": rider.ResidualDeathBenefit},
	} {
		i := slices.IndexFunc(sch.Fields, func(f assumptionField) bool { return f.Key == list })
		if i < 0 {
			t.Fatalf("no list %s", list)
		}
		f := sch.Fields[i]
		seen := 0
		for _, g := range f.Item {
			if g.Kind != kindBool {
				continue
			}
			seen++
			want, ok := runs[g.Key]
			if !ok {
				t.Errorf("%s: %s is a yes/no this test does not load: add it to runs", list, g.Key)
				continue
			}
			if marks, _ := g.Default.(bool); marks != want {
				t.Errorf("%s: %s left out: the page marks %v, the loader runs %v", list, g.Key, marks, want)
			}
		}
		if seen != len(runs) {
			t.Errorf("%s has %d yes/no fields, want %d", list, seen, len(runs))
		}
	}
}
