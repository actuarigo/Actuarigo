package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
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
				b, err := loadFixture(t, p)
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

// resolvedDiff is the first place two policies' assumptions differ, "" for
// none: their values, not the rules they were resolved from (Varying) nor
// the files' names, and a long list (a table's) by its length.
func resolvedDiff(a, b *assumptions.PolicyBasis) string {
	seen := map[[2]uintptr]bool{}
	var walk func(a, b reflect.Value, at string) string
	walk = func(a, b reflect.Value, at string) string {
		if a.IsValid() != b.IsValid() || a.IsValid() && a.Type() != b.Type() {
			return at
		}
		if !a.IsValid() || strings.HasPrefix(a.Type().Name(), "Varying[") {
			return ""
		}
		differ := func(x, y any) string {
			if x == y {
				return ""
			}
			return fmt.Sprintf("%s is %v, %v left out", at, x, y)
		}
		switch a.Kind() {
		case reflect.Pointer:
			if a.IsNil() || b.IsNil() {
				return differ(a.IsNil(), b.IsNil())
			}
			if k := [2]uintptr{a.Pointer(), b.Pointer()}; !seen[k] {
				seen[k] = true
				return walk(a.Elem(), b.Elem(), at)
			}
		case reflect.Interface:
			return walk(a.Elem(), b.Elem(), at)
		case reflect.Struct:
			for i := range a.NumField() {
				if d := walk(a.Field(i), b.Field(i), at+"."+a.Type().Field(i).Name); d != "" {
					return d
				}
			}
		case reflect.Slice, reflect.Array:
			if a.Len() != b.Len() || a.Len() > 300 {
				return differ(a.Len(), b.Len())
			}
			for i := range a.Len() {
				if d := walk(a.Index(i), b.Index(i), fmt.Sprintf("%s[%d]", at, i)); d != "" {
					return d
				}
			}
		case reflect.Map:
			return differ(a.Len(), b.Len())
		case reflect.Func:
			return differ(a.IsNil(), b.IsNil())
		case reflect.Float64, reflect.Float32:
			return differ(a.Float(), b.Float())
		case reflect.Bool:
			return differ(a.Bool(), b.Bool())
		case reflect.String:
			if !strings.HasSuffix(a.String(), ".yaml") {
				return differ(a.String(), b.String())
			}
		default:
			if a.CanInt() {
				return differ(a.Int(), b.Int())
			}
			if a.CanUint() {
				return differ(a.Uint(), b.Uint())
			}
		}
		return ""
	}
	return walk(reflect.ValueOf(a), reflect.ValueOf(b), "")
}

// blankListsElsewhere are lists no fixture here takes as they stand (another
// method's, or needed where they are read): TestBlankRuleRunsAsLeftOut
// (internal/drift) runs them or names why none can.
var blankListsElsewhere = []string{"post_level_term.flat_multiple", "post_level_term.excess_lapse_reference",
	"premium.pct_by_policy_year", "dividends.terminal_bonus.per_1000_of_sa_by_policy_year"}

// A rule left blank (Any other on Default) loads as the page writes it, for
// every number and list by policy year a product's file takes, where the loader checks it
// (recordSetup): in the product's own file, in a file over it (a named
// sensitivity's) and in one laid over the line's (all_lines). A number the
// loader refuses when it is given cannot be what its blank is written as:
// redetermination.every_years is 0, no redetermination, only when left out.
// And its policies resolve to what they do with the key left out: a 0 can be
// a value of its own (a guaranteed maximum charge of 0), not the blank. (A
// redetermination's block is there for the other policies: its period is
// compared in TestBlankInWordsRunsAsLeftOut. The collateral's rate has no
// default to compare with.)
func TestBlankRuleLoads(t *testing.T) {
	t.Parallel()
	td := copyTree(t)
	write := func(name string, doc any) string {
		out, err := yaml.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(td, name)
		if err := os.WriteFile(p, out, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// resolve loads a file, with a layer over it when given, and gives what
	// one of the policies the blank rule matches resolves to.
	resolve := func(p, layer string) (*assumptions.PolicyBasis, error) {
		opts := fixtureOptions(t, p)
		if layer != "" {
			opts.Layers = []yamlx.Layer{{Path: layer}}
		}
		b, err := assumptions.LoadBasisWith(p, opts)
		if err != nil {
			return nil, err
		}
		pb, err := b.For(assumptions.Policy{Sex: assumptions.Male, IssueAge: 45, PlanCode: "X", UWClass: "standard", Smoker: assumptions.Nonsmoker})
		if err != nil && strings.Contains(err.Error(), "no rule matches") {
			t.Fatalf("%s: a policy it has no rule for: %v", p, err) // not a fixture to skip
		}
		return &pb, err
	}
	for _, f := range assumptionFields {
		if f.Kind != kindVNumber && !isVectorKind(f.Kind) || f.OmitDefault { // keys of a feature the loader does not take
			continue
		}
		one := f.Default
		if isVectorKind(f.Kind) {
			one = []any{0.01}
		} else if x, ok := recordOne[f.Key]; ok {
			one = x
		} else if one == nil {
			one = 0.0
		}
		text, err := emitField(f, []any{map[string]any{"when": map[string]any{"sex": "female"}, "value": one}, map[string]any{"when": map[string]any{}, "value": nil}}, "", "")
		if err != nil {
			t.Errorf("%s: %v", f.Key, err)
			continue
		}
		var written map[string]any
		if err := yaml.Unmarshal([]byte("k:"+text), &written); err != nil {
			t.Fatal(err)
		}
		tried := false
		for _, base := range recordBases {
			raw, err := os.ReadFile(filepath.Join(td, base))
			if err != nil {
				t.Fatal(err)
			}
			doc := func(v any) map[string]any {
				var d map[string]any
				if err := yaml.Unmarshal(raw, &d); err != nil {
					t.Fatal(err)
				}
				if setup := recordSetup[f.Key]; setup != nil {
					setup(d)
				}
				setRaw(d, f.Key, v)
				return d
			}
			file := write("blankrule.yaml", doc(one))
			if _, err := resolve(file, ""); err != nil {
				continue // the fixture does not take the key
			}
			// A list is compared with a rule given no value (value: ~): giving
			// one at all can turn on what the key left out does not (a load
			// split at target), whatever it gives these policies.
			var out any
			if isVectorKind(f.Kind) {
				out = []any{map[string]any{"sex": "female", "value": one}, map[string]any{"value": nil}}
			}
			left, err := resolve(write("blankrule_left_out.yaml", doc(out)), "")
			if err != nil {
				continue // nor the key left out (a grade-off's end age, its start age given)
			}
			tried = true
			child, over := map[string]any{"extends": "blankrule.yaml"}, map[string]any{}
			setRaw(child, f.Key, written["k"])
			setRaw(over, f.Key, written["k"])
			for how, files := range map[string][2]string{
				"product":     {write("blankrule_product.yaml", doc(written["k"]))},
				"sensitivity": {write("blankrule_child.yaml", child)},
				"all_lines":   {file, write("blankrule_over.yaml", over)},
			} {
				got, err := resolve(files[0], files[1])
				if err != nil {
					t.Errorf("%s in %s (%s), written%s: %v", f.Key, base, how, text, err)
					continue
				}
				if d := resolvedDiff(got, left); d != "" && !strings.HasSuffix(f.Key, ".redetermination.every_years") && f.Key != "policy_loans.credited_rate_on_collateral" {
					t.Errorf("%s in %s (%s), written%s: a policy resolves otherwise than with the key left out: %s", f.Key, base, how, text, d)
				}
			}
		}
		if !tried && !strings.HasPrefix(f.Key, "mortality.rated_age_grade_off.") && !slices.Contains(blankListsElsewhere, f.Key) { // a grade-off's ages go together
			t.Errorf("%s: no fixture loads it both given and left out", f.Key)
		}
	}
}
