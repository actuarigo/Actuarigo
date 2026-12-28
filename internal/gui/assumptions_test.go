package gui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/goccy/go-yaml"
)

// Every shipped assumptions file, read into the form and written back out,
// must load to the same basis. Also covers a post-level-term block and an
// improvement that varies by rule, which the shipped test files lack.
func TestAssumptionsRoundTrip(t *testing.T) {
	files, _ := filepath.Glob("../../testdata/liability_assumptions*.yaml")
	if len(files) == 0 {
		t.Fatal("no test files")
	}
	cases := map[string]string{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if yamlx.HasExtends(raw) {
			continue // an override file: TestRoundTripEveryFixture
		}
		cases[filepath.Base(f)] = string(raw)
	}
	term := cases["liability_assumptions_term.yaml"]
	cases["term with PLT and varying improvement"] = strings.Replace(term, `  improvement:
    rate: 0.01
    type: generational
    base_year: 2015`, `  improvement:
    - {smoker: smoker, value: {rate: 0.005, type: static, base_year: 2012, last_year: 2030}}
    - {value: {rate: 0.01, type: generational, base_year: 2015}}`, 1) + `
post_level_term:
  art_premium_per_1000:
    - {sex: male, value: {start_age: 40, rates: [3.0, 3.27, 3.56]}}
    - {sex: female, value: {start_age: 41, rates: [2.4, 2.62]}}
  shock_lapse_per_jump_ratio: 0.03
  shock_lapse_max:
    - {uw_class: [preferred, super_preferred], value: 0.95}
    - {value: 0.9}
  deterioration_effectiveness: 1.0
`
	cases["term with an improvement last year"] = strings.Replace(term, "    base_year: 2015\n", "    base_year: 2015\n    last_year: 2040\n", 1)
	if !strings.Contains(cases["term with an improvement last year"], "last_year") {
		t.Fatal("test setup: improvement base_year not found in the term file")
	}
	cases["every optional key"] = strings.Replace(strings.Replace(cases["term with PLT and varying improvement"],
		"rpu_election:", `lapse_scalar:
  - {plan: T10, value: 1.2}
  - {value: 1.0}
lapse_additive: 0.005
paid_up_lapse_scalar: 0.9
paid_up_lapse_additive: 0
lapse_monthly_conversion: udd
rpu_election:`, 1),
		"  deterioration_effectiveness: 1.0\n", "  deterioration_effectiveness: 1.0\n  jump_ratio_lapse: every_jump\n", 1) +
		"" // mortality options are added below
	cases["every optional key"] = strings.Replace(cases["every optional key"], "  improvement:\n", "  additive: 0.0005\n  monthly_conversion: udd\n  improvement:\n", 1)
	for _, k := range []string{"lapse_monthly_conversion: udd", "jump_ratio_lapse: every_jump", "monthly_conversion: udd\n  improvement"} {
		if !strings.Contains(cases["every optional key"], k) {
			t.Fatalf("test setup: %q not added", k)
		}
	}
	if !strings.Contains(cases["term with PLT and varying improvement"], "smoker: smoker") {
		t.Fatal("test setup: improvement block not found in the term file")
	}
	cases["whole life with cash values"] = cases["liability_assumptions_wl.yaml"] + `
cash_values:
  - {plan: WL, value: {greatest_of: [{nonforfeiture_minimum: {}}, {least_of: [{pct_of_face: {label: "table A", by_policy_year: [0, 0.02, 0.05], interpolate: true}}, {pct_of_face: {by_policy_year: [0.5]}}]}]}}
  - {value: {nonforfeiture_minimum: {label: minimum}}}
`
	cases["term with a death benefit"] = cases["liability_assumptions_term.yaml"] + `
death_benefit:
  - {plan: T10, value: {face_by_policy_year: [1, 0.9, 0.75]}}
  - {value: {face_growth: {basis: simple, step: annual, to_policy_year: 10, max_multiple: 1.5}}}
`
	fda := cases["liability_assumptions_fda.yaml"]
	crediting := `  crediting:
    guarantee_months: 12                         # a rate declared each policy year
    stub:    {rate: 0.0425}                      # the rest of the current year
    issue:   {rate: 0.0450}                      # new contracts' first year
    renewal: {tenor: 5y, scalar: 1.0, spread: -0.0100}
    floor: 0.01                                  # guaranteed minimum rate
    ceiling: 0.20
`
	if !strings.Contains(fda, crediting) {
		t.Fatal("test setup: crediting block not found in the FDA file")
	}
	// The fixture's own free withdrawal (the loader's old blank, written in
	// it) gives way to the varied one below.
	cases["FDA with crediting by plan, MVA, dynamic lapse and free withdrawal"] = strings.Replace(strings.Replace(fda, "    free_withdrawal: 0.10\n", "", 1), crediting, `  crediting:
    - {plan: SPDA5, value: {guarantee_months: 60, stub: {rate: 0.05}, issue: {rate: 0.0525}, renewal: {tenor: 5y, spread: -0.01}, floor: 0.01}}
    - {value: {guarantee_months: 12, stub: {tenor: 3m}, issue: {tenor: 3m, spread: 0.005}, renewal: {tenor: 5y, scalar: 0.9}, floor: 0.01, ceiling: 0.08}}
  free_withdrawal:
    - {plan: SPDA5, value: 0.05}
    - {value: 0.12}
  market_value_adjustment:
    - {plan: SPDA5, value: {formula: linear, limit_to_surrender_charge: true, period_months: 60, renews: true, market_rate: {tenor: 5y}, floor: -0.1, cap: 0.1}}
    - {value: {period_months: 12, market_rate: {rate: 0.04}}}
`, 1) + `
dynamic_lapse:
  market_rate: {tenor: 5y, scalar: 1.0, spread: -0.01}
  sensitivity: 10
  floor: 0.5
  cap: 3.0
`
	cases["FDA credited at the earned rate"] = strings.Replace(fda, crediting, `  crediting:
    guarantee_months: 12
    stub:    {rate: 0.04}
    issue:   {earned_rate: {portfolio: ALL, income: gross}}
    renewal: {earned_rate: portfolio, scalar: 0.9, spread: -0.005}
    floor: 0.01
`, 1)
	corridorCSV := filepath.Join(t.TempDir(), "corridor.csv")
	os.WriteFile(corridorCSV, []byte("attained_age,rate\n0,2.5\n1,2.5\n2,2.43\n"), 0o644)
	if !strings.Contains(cases["liability_assumptions_ul.yaml"], "  corridor: gpt\n") {
		t.Fatal("test setup: corridor not found in the UL file")
	}
	cases["UL with a corridor table"] = strings.Replace(cases["liability_assumptions_ul.yaml"], "  corridor: gpt\n", "  corridor: "+filepath.ToSlash(corridorCSV)+"\n", 1)
	cases["UL with no corridor"] = strings.Replace(cases["liability_assumptions_ul.yaml"], "  corridor: gpt\n", "  corridor: none\n", 1)
	par := cases["liability_assumptions_wl_par.yaml"]
	if !strings.Contains(par, "  pua_cash_value_rate: {table: par/pua_cash_value_rate.csv}") {
		t.Fatal("test setup: pua_cash_value_rate not found in the par file")
	}
	cases["par with every switch"] = strings.Replace(par, "  pua_cash_value_rate: {table: par/pua_cash_value_rate.csv}", `  pua_cash_value_rate:
    table:
      - {plan: PARSP, value: par/pua_purchase_rate.csv}
      - {value: par/pua_cash_value_rate.csv}
  pua_scale_by: issue_age_duration
  pua_purchase_age: last
  terminal_dividend_scalar:
    - {plan: PARTD, value: 0.5}
    - {value: 1.0}
  terminal_dividend_on_maturity: true
  premium_credit_on_exit: next_anniversary
  premium_reduction_without_premiums: pua
  anniversary_exits_get_dividend: true
  post_mortem_dividend: pro_rata`, 1)
	cases["par reversionary bonus, super compound"] = cases["liability_assumptions_wl.yaml"] + `
dividends:
  method: reversionary_bonus
  bonus:
    kind: super_compound
    rate_by_policy_year:
      - {plan: WL, value: [0.01, 0.015]}
      - {value: [0.015]}
    rate_on_bonuses_by_policy_year: [0.04]
    first_bonus_year: 2
    interim_bonus: none
    cash_value_rate: {table: par/bonus_cv_attained.csv}
    bonuses_on_paid_up: false
  terminal_bonus:
    pct_of_total_by_policy_year: [0, 0.05]
    on: [death, surrender]
    from_year: 2
`
	cases["par reversionary bonus, simple in cash"] = cases["liability_assumptions_endowment.yaml"] + `
dividends:
  method: reversionary_bonus
  bonus:
    kind: simple
    rate_by_policy_year: [0.045]
    cash_value_rate: {table: par/bonus_cv_years.csv}
  cash_bonus: true
`
	tables, _ := filepath.Abs("../../tables")
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			// Table paths absolute, as the file picker gives them.
			raw = strings.ReplaceAll(raw, "../tables/", filepath.ToSlash(tables)+"/")
			raw = strings.ReplaceAll(raw, "interest_scenarios: interest_scenarios.yaml", "interest_scenarios: "+filepath.ToSlash(filepath.Join(tables, "../testdata/interest_scenarios.yaml")))
			for _, f := range []string{"interest_scenarios: interest_scenarios_3.yaml", "index_scenarios: index_scenarios.yaml"} { // the FIA fixture's
				key, file, _ := strings.Cut(f, ": ")
				raw = strings.ReplaceAll(raw, f, key+": "+filepath.ToSlash(filepath.Join(tables, "../testdata", file)))
			}
			raw = strings.ReplaceAll(raw, "table: ul_", "table: "+filepath.ToSlash(filepath.Join(tables, "../testdata"))+"/ul_")     // the UL fixture's tables
			raw = strings.ReplaceAll(raw, "table: ulsg_", "table: "+filepath.ToSlash(filepath.Join(tables, "../testdata"))+"/ulsg_") // the ULSG fixture's
			raw = strings.ReplaceAll(raw, "table: par/", "table: "+filepath.ToSlash(filepath.Join(tables, "../testdata/par"))+"/")   // the par fixture's tables
			raw = strings.ReplaceAll(raw, "value: par/", "value: "+filepath.ToSlash(filepath.Join(tables, "../testdata/par"))+"/")
			dir := t.TempDir()
			src := filepath.Join(dir, "src.yaml")
			os.WriteFile(src, []byte(raw), 0o644)
			values, err := parseAssumptions([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			outDir := filepath.Join(dir, "sub")
			os.Mkdir(outDir, 0o755)
			text, err := emitAssumptions(viaJSON(t, values), outDir)
			if err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(outDir, "out.yaml")
			os.WriteFile(out, text, 0o644)
			want, err := loadFixture(t, src)
			if err != nil {
				t.Fatal(err)
			}
			got, err := loadFixture(t, out)
			if err != nil {
				t.Fatalf("%v\n%s", err, text)
			}
			sameBasis(t, want, got, string(text))
			if strings.HasPrefix(name, "liability_assumptions_ul") || strings.HasPrefix(name, "UL ") || strings.Contains(name, "par") {
				sameKeys(t, raw, src, string(text), out)
			}
			if strings.Contains(string(text), "value: "+filepath.ToSlash(tables)) {
				t.Errorf("paths should be written relative to the file:\n%s", text)
			}
		})
	}
}

func TestEmitRules(t *testing.T) {
	values := viaJSON(t, defaultAssumptions())
	values["basis_name"] = "x"
	values["mortality.table"] = []any{map[string]any{"when": map[string]any{}, "value": "t.csv"}}
	values["eti_mortality_scalar"] = []any{
		map[string]any{"when": map[string]any{"sex": "male", "issue_age": []any{0.0, 59.0}, "plan": []any{"A1", "A2"}}, "value": 0.5},
		map[string]any{"when": map[string]any{"uw_class": []any{"preferred"}, "smoker": "nonsmoker", "cohort": []any{"2020"}}, "value": 0.4},
		map[string]any{"when": map[string]any{}, "value": 0.3},
	}
	text, err := emitAssumptions(values, "/x")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"\neti_mortality_scalar:\n  - {sex: male, issue_age: [0, 59], plan: [A1, A2], value: 0.5}\n",
		"  - {uw_class: preferred, smoker: nonsmoker, cohort: \"2020\", value: 0.4}\n  - {value: 0.3}\n",
		"\n  rates_by_policy_year: []\n",
		"\nexpenses:\n",
		"  items: []\n",
		"  improvement:\n    rate: 0\n    type: generational\n    base_year: 2015\n",
	} {
		if !strings.Contains(string(text), want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(string(text), "post_level_term") {
		t.Errorf("the post-level-term block is off, so it should be left out:\n%s", text)
	}
	// Defaulted keys are written with their defaults.
	for _, want := range []string{"  additive: 0\n", "\n  scalar: 1\n", "\n  additive: 0\n", "  monthly_conversion: exponential\n"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("missing default %q in\n%s", want, text)
		}
	}

	// Half a post-level-term block is written as it is: its blank keys load
	// as none (UI02_2a), never an error.
	values["post_level_term.shock_lapse_max"] = []any{map[string]any{"when": map[string]any{}, "value": 0.9}}
	if text, err := emitAssumptions(values, "/x"); err != nil || !strings.Contains(string(text), "shock_lapse_max: 0.9") {
		t.Errorf("a partial post-level-term block: %v\n%s", err, text)
	}
}

func viaJSON(t *testing.T, v map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// A file saved for each product type loads: the post-level-term block is kept
// only for term, and assumptions hidden for a type are written with defaults
// that suit it (no lapse for a SPIA).
func TestSaveForProductDropsOtherProductsAssumptions(t *testing.T) {
	values := viaJSON(t, defaultAssumptions())
	values["basis_name"] = "x"
	tables, _ := filepath.Abs("../../tables")
	values["mortality.table"] = []any{map[string]any{"when": map[string]any{}, "value": filepath.Join(tables, "USA_Mortality", "2015_preneed_basic_alb.csv")}}
	for _, f := range assumptionFields {
		if f.Group == optionalPLTKeys {
			if strings.HasPrefix(f.Kind, "v_") {
				values[f.Key] = []any{map[string]any{"when": map[string]any{}, "value": f.Default}}
			} else {
				values[f.Key] = f.Default
			}
		}
	}
	values["post_level_term.art_premium_per_1000"] = []any{map[string]any{"when": map[string]any{}, "value": map[string]any{"start_age": 40.0, "rates": []any{3.0, 3.5}}}}
	values["death_benefit"] = []any{map[string]any{"when": map[string]any{}, "value": map[string]any{
		"face_growth": map[string]any{"basis": "simple", "step": "annual", "to_policy_year": 5.0, "max_multiple": 0.0}}}}
	values["cash_values"] = []any{map[string]any{"when": map[string]any{}, "value": map[string]any{
		"greatest_of": []any{map[string]any{"nonforfeiture_minimum": map[string]any{}}, map[string]any{"pct_of_face": map[string]any{"by_policy_year": []any{0.0, 0.03}, "interpolate": true}}}}}}
	coi, err := filepath.Abs("../../testdata/ul_coi_select_ultimate.csv")
	if err != nil {
		t.Fatal(err)
	}
	coiPick := []any{map[string]any{"when": map[string]any{}, "value": coi}}

	cases := map[string]bool{"": true} // product type -> post_level_term kept
	for _, p := range projection.ProductTypes {
		cases[p] = p == projection.ProductTerm
	}
	for product, wantPLT := range cases {
		t.Run(product, func(t *testing.T) {
			v := viaJSON(t, values)
			if product != "" {
				// Every product's own blocks are in the values, so saving
				// for one product must drop the others'.
				for _, f := range assumptionFields {
					if f.Group == fdaKeys || f.Group == fiaKeys || f.Group == ulKeys || f.Group == iswlKeys || f.Group == iulKeys {
						v[f.Key] = viaJSON(t, map[string]any{"x": defaultValue(f)})["x"]
					}
				}
				sc := filepath.Join(t.TempDir(), "sc.csv")
				os.WriteFile(sc, []byte("issue_age,policy_year,rate\n0,1,10\n0,2,5\n"), 0o644)
				v["universal_life.coi.table"] = coiPick
				v["universal_life.surrender_charge_per_1000.table"] = []any{map[string]any{"when": map[string]any{}, "value": sc}}
				pua := filepath.Join(t.TempDir(), "pua.csv")
				os.WriteFile(pua, []byte("attained_age,rate\n0,0.2\n1,0.9\n"), 0o644)
				v["interest_sensitive_whole_life.coi.table"] = coiPick
				v["interest_sensitive_whole_life.pua_purchase_rate.table"] = []any{map[string]any{"when": map[string]any{}, "value": pua}}
				v["indexed_universal_life.coi.table"] = coiPick
				v["indexed_universal_life.surrender_charge_per_1000.table"] = v["universal_life.surrender_charge_per_1000.table"]
			}
			forProduct(v, product)
			text, err := emitAssumptions(v, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(string(text), "post_level_term:"); got != wantPLT {
				t.Fatalf("post_level_term written = %v, want %v:\n%s", got, wantPLT, text)
			}
			path := filepath.Join(t.TempDir(), "a.yaml")
			os.WriteFile(path, text, 0o644)
			b, err := assumptions.LoadBasis(path)
			if err != nil {
				t.Fatalf("%v\n%s", err, text)
			}
			if (b.PostLevelTerm != nil) != wantPLT {
				t.Fatalf("loaded post-level term = %v, want %v", b.PostLevelTerm != nil, wantPLT)
			}
			// Cash values and face patterns are kept for the life products
			// only; an FDA (and only an FDA) gets its account_value block.
			pb, err := b.For(assumptions.Policy{IssueAge: 65, PlanCode: "X"})
			if err != nil {
				t.Fatal(err)
			}
			life := product == "" || slices.Contains(projection.ProductsTaking("cash_values"), product)
			if wantCV := life; (pb.CashValues != nil) != wantCV || wantCV && len(pb.CashValues.Of) != 2 {
				t.Fatalf("cash values %+v, want them = %v:\n%s", pb.CashValues, wantCV, text)
			}
			if wantDB := life; (pb.DeathBenefit != nil) != wantDB || wantDB && (!pb.DeathBenefit.Simple || pb.DeathBenefit.ToPolicyYear != 5) {
				t.Fatalf("death benefit %+v, want it = %v:\n%s", pb.DeathBenefit, wantDB, text)
			}
			if wantUL := product == projection.ProductUL; (b.UniversalLife != nil) != wantUL || strings.Contains(string(text), "\nuniversal_life:") != wantUL {
				t.Fatalf("universal_life loaded = %v, want %v:\n%s", b.UniversalLife != nil, wantUL, text)
			}
			if product == projection.ProductUL {
				for _, block := range []string{"account_value", "post_level_term", "cash_values"} {
					if strings.Contains(string(text), "\n"+block+":") {
						t.Fatalf("a UL file should not have %s:\n%s", block, text)
					}
				}
			}
			if wantIUL := product == projection.ProductIUL; (b.IndexedUniversalLife != nil) != wantIUL {
				t.Fatalf("indexed_universal_life loaded = %v, want %v:\n%s", b.IndexedUniversalLife != nil, wantIUL, text)
			}
			if wantAV := product == projection.ProductFDA; (b.AccountValue != nil) != wantAV {
				t.Fatalf("account_value loaded = %v, want %v:\n%s", b.AccountValue != nil, wantAV, text)
			}
			if product == projection.ProductFDA && (pb.ETIElection != 0 || !pb.PaidUpLapse.None() ||
				pb.AccountValue.Crediting.GuaranteeMonths != 12 || len(pb.AccountValue.SurrenderCharge) != 7) {
				t.Fatalf("an FDA file should start from the account_value defaults, with no extended term:\n%s", text)
			}
			// A SPIA cannot lapse: its file must give every policy no lapse.
			if product == projection.ProductSPIA {
				pb, err := b.For(assumptions.Policy{IssueAge: 65, PlanCode: "SPIA"})
				if err != nil {
					t.Fatal(err)
				}
				if !pb.Lapse.None() || !pb.PaidUpLapse.None() || pb.ETIElection != 0 || pb.CommissionRate(2) != 0 {
					t.Fatalf("a SPIA file should have no lapse, extended term or trail commission:\n%s", text)
				}
			}
		})
	}
}

// sameBasis checks two bases give every policy the same assumptions. The form
// writes defaulted keys out explicitly (lapse.scalar: 1, say), so the loaded
// structs can differ in which keys the file named while the rates agree; this
// compares what each policy in a grid of characteristics resolves to.
func sameBasis(t *testing.T, want, got *assumptions.Basis, text string) {
	t.Helper()
	if want.Name != got.Name || want.DiscountRate != got.DiscountRate || want.ExpenseInflationRate() != got.ExpenseInflationRate() ||
		(want.PostLevelTerm == nil) != (got.PostLevelTerm == nil) {
		t.Fatalf("bases differ after the round trip\n%s", text)
	}
	n := 0
	for _, sex := range []assumptions.Sex{assumptions.Male, assumptions.Female} {
		for _, age := range []int{0, 25, 39, 40, 54, 55, 70, 90} {
			for _, plan := range []string{"T10", "T20", "T30", "A1", "WL", "SPDA5", "X"} {
				for _, class := range []assumptions.UWClass{"", assumptions.Preferred, assumptions.Standard} {
					for _, smoker := range []assumptions.SmokerStatus{"", assumptions.Smoker, assumptions.Nonsmoker} {
						for _, cohort := range []string{"", "test"} {
							p := assumptions.Policy{Sex: sex, IssueAge: age, PlanCode: plan, UWClass: class, Smoker: smoker, Cohort: cohort}
							w, werr := want.For(p)
							g, gerr := got.For(p)
							if (werr == nil) != (gerr == nil) || !reflect.DeepEqual(w, g) {
								t.Fatalf("%v: assumptions differ after the round trip\nwant %+v (%v)\ngot  %+v (%v)\n%s", p, w, werr, g, gerr, text)
							}
							n++
						}
					}
				}
			}
		}
	}
	if n == 0 {
		t.Fatal("no policies compared")
	}
}

// A defaulted key the file leaves out opens at its default, so the form needs
// no "use this assumption" switch; inside post_level_term only when the file
// has that block.
func TestParseFillsDefaults(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"lapse.scalar", "mortality.additive", "post_level_term.jump_ratio_lapse"} {
		if strings.Contains(string(raw), strings.TrimPrefix(key, "mortality.")+":") {
			t.Fatalf("test setup: the file already has %s", key)
		}
	}
	v, err := parseAssumptions(raw)
	if err != nil {
		t.Fatal(err)
	}
	check := func(key string, want any) {
		t.Helper()
		got := v[key]
		if rules, ok := got.([]rule); ok && len(rules) == 1 && len(rules[0].When) == 0 {
			got = rules[0].Value
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %#v, want %#v", key, got, want)
		}
	}
	check("lapse.scalar", 1.0)
	check("lapse.additive", 0.0)
	check("paid_up_lapse.scalar", 1.0)
	check("mortality.additive", 0.0)
	check("mortality.monthly_conversion", "exponential")
	check("post_level_term.jump_ratio_lapse", nil) // no post_level_term block

	v, err = parseAssumptions([]byte(string(raw) + "post_level_term:\n  shock_lapse_max: 0.9\n"))
	if err != nil {
		t.Fatal(err)
	}
	check("post_level_term.jump_ratio_lapse", "first_jump")
}

// sameKeys checks a file written by the form has every key of the source
// file with the same value (paths compared after resolving them against
// their file): the form reproduces the file key for key. It may add keys the
// source leaves at their defaults.
func sameKeys(t *testing.T, srcText, srcPath, outText, outPath string) {
	t.Helper()
	flat := func(text, path string) map[string]any {
		var doc map[string]any
		if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
			t.Fatal(err)
		}
		out := map[string]any{}
		var walk func(prefix string, v any)
		walk = func(prefix string, v any) {
			if m, ok := v.(map[string]any); ok && prefix != "mortality.improvement" {
				for k, x := range m {
					walk(strings.TrimPrefix(prefix+"."+k, "."), x)
				}
				return
			}
			out[prefix] = v
		}
		walk("", doc)
		for _, f := range assumptionFields {
			if items, ok := out[f.Key].([]any); ok && len(f.ListPaths) > 0 {
				for _, item := range items {
					for _, lp := range f.ListPaths { // the map holding the path, then its key
						parts := strings.Split(lp, ".")
						m, _ := item.(map[string]any)
						for _, p := range parts[:len(parts)-1] {
							m, _ = m[p].(map[string]any)
						}
						if m != nil {
							resolvePaths(m, parts[len(parts)-1], path)
						}
					}
				}
			}
			if f.Kind != kindPath && f.Kind != kindVPath && f.Kind != kindCorridor {
				continue
			}
			resolvePaths(out, f.Key, path)
		}
		return out
	}
	src, got := flat(srcText, srcPath), flat(outText, outPath)
	if len(src) == 0 {
		t.Fatal("no keys in the source")
	}
	dropped := map[string]bool{} // reduced paid-up's keys at none: left out (OmitDefault)
	for _, f := range assumptionFields {
		dropped[f.Key] = f.OmitDefault
	}
	for k, want := range src {
		if g, ok := got[k]; !ok {
			if !dropped[k] {
				t.Errorf("key %s is missing from the written file", k)
			}
		} else if !reflect.DeepEqual(norm(want), norm(g)) {
			t.Errorf("key %s = %v, want %v", k, g, want)
		}
	}
}

// resolvePaths makes the path (or a varies-by rule's path) at key absolute.
func resolvePaths(m map[string]any, key, file string) {
	abs := func(v any) any {
		s, ok := v.(string)
		if !ok || s == "" || s == "gpt" || s == "none" || filepath.IsAbs(s) {
			return v
		}
		return filepath.Join(filepath.Dir(file), s)
	}
	switch v := m[key].(type) {
	case string:
		m[key] = abs(v)
	case []any:
		for _, r := range v {
			if rm, ok := r.(map[string]any); ok {
				rm["value"] = abs(rm["value"])
			}
		}
	}
}

// norm makes numbers comparable whatever type the decoder gave them.
func norm(v any) any {
	if b, ok := v.(bool); ok { // the form writes a yes/no choice as "true" or "false", which the loader reads the same
		return fmt.Sprint(b)
	}
	b, _ := json.Marshal(v)
	var out any
	json.Unmarshal(b, &out)
	return out
}

// A corridor is gpt, none, or a CSV path written relative to the file.
func TestEmitCorridor(t *testing.T) {
	f := assumptionField{Key: "universal_life.corridor", Kind: kindCorridor}
	for _, c := range []struct {
		in   any
		want string
	}{
		{"gpt", " gpt"}, {"NONE", " none"}, {filepath.FromSlash("/data/cfg/tables/corridor.csv"), " tables/corridor.csv"}, {"rel/c.csv", " rel/c.csv"},
	} {
		got, err := emitField(f, c.in, filepath.FromSlash("/data/cfg"), "  ")
		if err != nil || got != c.want {
			t.Errorf("%v: got %q (%v), want %q", c.in, got, err, c.want)
		}
	}
	for _, bad := range []any{"", nil, "  "} {
		if _, err := emitField(f, bad, "/x", ""); err == nil {
			t.Errorf("%q: expected an error", bad)
		}
	}
	v, err := parseAssumptions([]byte("universal_life:\n  corridor: tables/corridor.csv\n"))
	if err != nil || v["universal_life.corridor"] != "tables/corridor.csv" {
		t.Fatalf("parse: %v, %v", v["universal_life.corridor"], err)
	}
}

// The lists that may be saved empty: an endowment's survival benefits, the
// expense and commission items, and riders and secondary guarantees (a
// feature on with none yet: ACT-207). An empty FIA strategy list is
// refused, so a save cannot quietly drop them.
func TestEmitEmptyList(t *testing.T) {
	empty := []any{map[string]any{"when": map[string]any{}, "value": []any{}}}
	may := []string{"endowment.survival_benefits", expenseItemsKey, commissionItemsKey, "riders", "universal_life.secondary_guarantees", "indexed_universal_life.secondary_guarantees"}
	seen := 0
	for _, f := range assumptionFields {
		if f.Kind != kindVItemList {
			continue
		}
		seen++
		got, err := emitField(f, empty, "/x", "  ")
		switch {
		case slices.Contains(may, f.Key):
			if err != nil || got != " []" {
				t.Errorf("%s: got %q (%v), want []", f.Key, got, err)
			}
		default:
			if err == nil {
				t.Errorf("%s: an empty list was saved as %q", f.Key, got)
			}
		}
		if f.EmptyList != slices.Contains(may, f.Key) {
			t.Errorf("%s: EmptyList = %v", f.Key, f.EmptyList)
		}
	}
	if seen < 3 {
		t.Fatalf("%d list fields, want survival benefits, FIA strategies and secondary guarantees", seen)
	}
}

// A participating loan has no collateral account: the form leaves the
// collateral's rate out of the file (the loader rejects it), and writes a
// charged rate by policy year in place of the single one.
func TestEmitParticipatingLoans(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/liability_assumptions_ulsg_loans.yaml")
	if err != nil {
		t.Fatal(err)
	}
	values, err := parseAssumptions(raw)
	if err != nil {
		t.Fatal(err)
	}
	values["policy_loans.type"] = "participating"
	values["policy_loans.charged_rate"] = nil
	values["policy_loans.charged_rate_by_policy_year"] = []any{0.06, 0.06, 0.06, 0.06, 0.06, 0.015}
	text, err := emitAssumptions(values, "/x")
	if err != nil {
		t.Fatal(err)
	}
	s := string(text)
	if strings.Contains(s, "credited_rate_on_collateral") || strings.Contains(s, "charged_rate:") ||
		!strings.Contains(s, "  type: participating\n") || !strings.Contains(s, "  charged_rate_by_policy_year: [0.06, 0.06, 0.06, 0.06, 0.06, 0.015]\n") {
		t.Errorf("policy loans block:\n%s", s[strings.Index(s, "policy_loans:"):])
	}
}
