package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/goccy/go-yaml"
)

// recordBases are fixtures, one or more per product, a number assumption
// is set in to see whether the loader reads it per record.
var recordBases = []string{
	"liability_assumptions.yaml", "liability_assumptions_term.yaml", "liability_assumptions_term_plt.yaml", "liability_assumptions_term_plt_every_jump.yaml", "liability_assumptions_wl.yaml",
	"liability_assumptions_wl_par.yaml", "liability_assumptions_endowment.yaml", "liability_assumptions_spia.yaml",
	"liability_assumptions_fda.yaml", "liability_assumptions_fia.yaml", "liability_assumptions_ul.yaml",
	"liability_assumptions_ulsg_loans.yaml", "liability_assumptions_iul.yaml", "liability_assumptions_iswl.yaml",
	"liability_assumptions_term_rates.yaml", "bonus_wl.yaml",
}

// recordSetup readies a fixture for a key it does not take as it stands:
// the shock lapse by formula replaces the post-level term's table (and its
// total_year basis, which the formula does not take).
var recordSetup = map[string]func(doc map[string]any){
	"post_level_term.shock_lapse_per_jump_ratio":   pltFormula,
	"post_level_term.shock_lapse_max":              pltFormula,
	"universal_life.deficit_interest_rate":         deficitCharges("universal_life"),
	"indexed_universal_life.deficit_interest_rate": deficitCharges("indexed_universal_life"),
	// The interest adjustment's scale rate needs its dividend rate.
	"dividends.interest_adjustment.scale_rate": func(doc map[string]any) {
		if d, ok := doc["dividends"].(map[string]any); ok {
			d["interest_adjustment"] = map[string]any{"dividend_rate": 0.05}
		}
	},
}

// deficitCharges runs a deficit at zero account value in the block (the
// deficit rate's condition), when the fixture has the block.
func deficitCharges(block string) func(doc map[string]any) {
	return func(doc map[string]any) {
		if b, ok := doc[block].(map[string]any); ok {
			b["zero_av_charges"] = "deficit"
		}
	}
}

// recordOne is the number a key is tried at when its field has no
// default and 0 is not a value the loader takes (a period of years).
var recordOne = map[string]float64{}

// The deferred annuity contract's keys that live in a block the fixture
// does not have: the Model 805 options and the annuity purchase basis,
// each set up around the key (a Model 805 rate for a redetermination, a
// table for a purchase basis, a maturity for the present value test).
func init() {
	const table = "../tables/USA_Mortality/2012_iam_period_anb.csv"
	for _, block := range []string{"account_value", "fixed_indexed_annuity"} {
		mcv := block + ".contract.minimum_cash_value."
		recordSetup[mcv+"redetermination.every_years"] = func(doc map[string]any) {
			setRaw(doc, mcv+"rate", map[string]any{"model805": map[string]any{"cmt": 0.04, "floor": 0.0015}})
			setRaw(doc, mcv+"redetermination.cmt_series", "cmt.csv")
		}
		recordOne[mcv+"redetermination.every_years"] = 5
		for _, k := range []string{"maturity_income.rate", "maturity_income.maturity_years"} {
			recordSetup[mcv+k] = func(doc map[string]any) {
				setRaw(doc, mcv+"maturity_income.mortality", table)
				setRaw(doc, mcv+"maturity_income.rate", 0.015)
			}
		}
	}
	mcv := "account_value.contract.minimum_cash_value."
	recordOne[mcv+"present_value_test.maturity_years"] = 10
	recordSetup[mcv+"present_value_test.max_rate_over_contract"] = func(doc map[string]any) {
		setRaw(doc, mcv+"present_value_test.maturity_years", 10.0)
	}
	recordSetup["account_value.contract.annuitization_purchase.rate"] = func(doc map[string]any) {
		setRaw(doc, "account_value.contract.annuitization_purchase.mortality", table)
	}
	// The grade-off's ages go together (UI03: each per policy).
	const grade = "mortality.rated_age_grade_off."
	recordOne[grade+"start_age"], recordOne[grade+"end_age"] = 80.0, 90.0
	recordSetup[grade+"start_age"] = func(doc map[string]any) { setRaw(doc, grade+"end_age", 90.0) }
	recordSetup[grade+"end_age"] = func(doc map[string]any) { setRaw(doc, grade+"start_age", 80.0) }
}

func pltFormula(doc map[string]any) {
	if plt, ok := doc["post_level_term"].(map[string]any); ok {
		delete(plt, "shock_lapse_by_jump_ratio")
		delete(plt, "shock_lapse_basis")
		plt["shock_lapse_per_jump_ratio"], plt["shock_lapse_max"] = 0.03, 0.9
	}
}

// Every number assumption (v_number) may be read per record from the
// in-force file ({from_inforce: a, default: d}: the page's From the
// in-force file view) unless its row says noRecord: the fields the loader
// refuses that form for, in a fixture that loads the key as one number,
// are exactly the noRecord rows.
func TestNoRecordFields(t *testing.T) {
	td := copyTree(t)
	var refused, tried []string
	for _, f := range assumptionFields {
		if f.Kind != kindVNumber || f.OmitDefault { // reduced paid-up's keys load at none only
			continue
		}
		one := f.Default
		if x, ok := recordOne[f.Key]; ok {
			one = x
		} else if one == nil {
			one = 0.0
		}
		for _, base := range recordBases {
			raw, err := os.ReadFile(filepath.Join(td, base))
			if err != nil {
				t.Fatal(err)
			}
			// load loads the fixture with the key set to v: the loader's
			// error, and a policy's (one whose attribute holds the number).
			load := func(v any) (loadErr, forErr error) {
				var doc map[string]any
				if err := yaml.Unmarshal(raw, &doc); err != nil {
					t.Fatal(err)
				}
				if setup := recordSetup[f.Key]; setup != nil {
					setup(doc)
				}
				setRaw(doc, f.Key, v)
				out, err := yaml.Marshal(doc)
				if err != nil {
					t.Fatal(err)
				}
				p := filepath.Join(td, "norecord.yaml")
				if err := os.WriteFile(p, out, 0o644); err != nil {
					t.Fatal(err)
				}
				b, err := assumptions.LoadBasis(p)
				if err != nil {
					return err, nil
				}
				_, err = b.For(assumptions.Policy{Sex: assumptions.Male, IssueAge: 45, PlanCode: "X", Attrs: map[string]string{"x": fmt.Sprint(one)}})
				return nil, err
			}
			loadErr, forErr := load(one)
			if loadErr != nil {
				continue // the fixture does not take the key as one number
			}
			if !slices.Contains(tried, f.Key) {
				tried = append(tried, f.Key)
			}
			// Read per record, the key loads, and a policy that resolved
			// with the number resolves with the attribute.
			l, p := load(map[string]any{"from_inforce": "x", "default": one})
			if l != nil || forErr == nil && p != nil {
				t.Logf("%s in %s: %v%v", f.Key, base, l, p)
				if !slices.Contains(refused, f.Key) {
					refused = append(refused, f.Key)
				}
			}
		}
	}
	for _, f := range assumptionFields {
		if f.Kind != kindVNumber || f.OmitDefault { // reduced paid-up's keys load at none only
			continue
		}
		if !slices.Contains(tried, f.Key) {
			t.Errorf("%s: no fixture loads it as one number; add one to recordBases", f.Key)
			continue
		}
		if r := slices.Contains(refused, f.Key); r != f.NoRecord {
			t.Errorf("%s: the loader refuses from_inforce = %v, but noRecord = %v", f.Key, r, f.NoRecord)
		}
	}
}
