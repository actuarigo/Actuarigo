package period

import (
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const vm20NonGuaranteedYRTElections = `format_version: 1
basis: us_stat
horizon_years: 15
closes: closes
us_stat:
  vm20:
    npr_rates: {series: ../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}}
    prudent_estimate: pe.yaml
    asset_rules: vm20_rules.yaml
    exclusion_groups: [{name: g, blocks: [tb, wb]}]
`

// ACT-403, VM-20 8.C.18 on real closes: blocks tb and wb in one exclusion
// test group whose treaty's rates are not guaranteed, term premiums × 1.25
// and 5% of the whole life policies, so that the categories' own
// deterministic reserves nearly cancel. Each category's reserve after
// reinsurance is its own before it less its credit.
func TestVM20NonGuaranteedYRTCloses(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	for _, c := range []struct {
		name, amounts string
		after         map[string]float64 // each category's reserve
		above         bool               // every category's modeled reserve is above its net premium reserve
	}{
		// By the net premium reserves after reinsurance, term held 31,519.41.
		{"no amounts", "", map[string]float64{"term": 31537.46, "all_other": 14634.66}, false},
		// By those after reinsurance throughout, term held 29,615.56.
		{"with PIMR", "    amounts: [{group: g, pimr: 5000}]\n", map[string]float64{"term": 29428.68, "all_other": 14634.66}, false},
		// The amount is the stochastic reserve's alone, which sets both
		// categories' reserves. Likewise term held 65,923.29, and all other,
		// which cedes nothing, 30,776.24.
		{"with an additional amount", "    amounts: [{group: g, additional_amount: 50000}]\n    elections: {run_set: false}\n", map[string]float64{"term": 68017.57, "all_other": 28681.96}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			model := vm20NonGuaranteedYRT(t, vm20NonGuaranteedYRTElections+c.amounts, "")
			_, p, run := firstClose(t, model, "us_stat")
			if len(run.Open) > 0 {
				t.Fatalf("open %v", run.Open)
			}
			after, before, credit, npr := map[string]float64{}, map[string]float64{}, map[string]float64{}, map[string]float64{}
			for _, r := range vm20Rows(t, p) {
				if r["group"] == "g" {
					cat := r["category"]
					npr[cat] += number(t, r["minimum_npr"])
					after[cat] += number(t, r["reserve"])
					before[cat] += number(t, r["reserve_pre_reinsurance"])
					credit[cat] += number(t, r["npr_pre_reinsurance"]) - number(t, r["minimum_npr"])
				}
			}
			for cat, want := range c.after {
				if c.above && !(after[cat] > npr[cat]+1) {
					t.Errorf("%s: reserve %.2f is only its net premium reserve", cat, after[cat])
				}
				if math.Abs(after[cat]-want) > 0.01 {
					t.Errorf("%s: reserve %.2f, want %.2f", cat, after[cat], want)
				}
				if math.Abs(after[cat]-(before[cat]-credit[cat])) > 0.01 {
					t.Errorf("%s: reserve %.2f, before reinsurance %.2f less its credit %.2f", cat, after[cat], before[cat], credit[cat])
				}
			}
			if credit["term"] < 1000 {
				t.Errorf("the term category's credit is %v", credit["term"])
			}
			notes := strings.Join(nodeOut(t, p.Dir, "us_stat/vm20.minimum").Notes, "\n")
			for _, want := range []string{"nearly cancel", "is allocated by net premium reserve before reinsurance", "have not been vetted"} {
				if !strings.Contains(notes, want) {
					t.Errorf("the notes do not say %q: %q", want, notes)
				}
			}
		})
	}
}

// The same group ceding to a guaranteed treaty too: its reserves after
// reinsurance would need that treaty's cash flows alone, so they are not
// computed, and the close says why.
func TestVM20NonGuaranteedYRTMixedTreaties(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model := vm20NonGuaranteedYRT(t, vm20NonGuaranteedYRTElections, `  - name: guaranteed
    form: yrt
    quota_share: 0.1
    layer_limit: 200000
    nar_basis: death_benefit
    rates:
      table: ../../yrt_rates_made_up.csv
      scalar: 1.00
`)
	_, _, run := firstClose(t, model, "us_stat")
	if open := strings.Join(run.Open, "\n"); !strings.Contains(open, "whose rates are not guaranteed and to treaty guaranteed") {
		t.Errorf("open: %s", open)
	}
}

// vm20NonGuaranteedYRT is the VM-20 fixture with the valuation as given,
// its treaty's rates not guaranteed (and more treaties, YAML), term
// premiums × 1.25 and 5% of the whole life policies.
func vm20NonGuaranteedYRT(t *testing.T, valuation, more string) Model {
	t.Helper()
	const term, wl, treaty = "../../us_stat/fixture_vm20_term.csv", "../../us_stat/fixture_vm20_wl.csv", "../../us_stat/fixture_vm20_reinsurance.yaml"
	model, dir := vm20Fixture(t, valuation)
	proj := readText(t, model.Projection)
	swap := func(name, body string) {
		edited := "edited_" + filepath.Base(name)
		write(t, filepath.Join(dir, edited), body)
		if strings.Count(proj, ": "+name+"\n") != 1 {
			t.Fatalf("the fixture's projection does not name %s once", name)
		}
		proj = strings.Replace(proj, ": "+name+"\n", ": "+edited+"\n", 1)
	}
	for name, edit := range map[string]struct {
		col int
		by  float64
	}{term: {10, 1.25}, wl: {7, 0.05}} {
		rows := strings.Split(strings.TrimSpace(readText(t, filepath.Join(dir, name))), "\n")
		for i := 1; i < len(rows); i++ {
			f := strings.Split(rows[i], ",")
			f[edit.col] = strconv.FormatFloat(edit.by*number(t, f[edit.col]), 'f', -1, 64)
			rows[i] = strings.Join(f, ",")
		}
		swap(name, strings.Join(rows, "\n")+"\n")
	}
	body := readText(t, filepath.Join(dir, treaty))
	body = strings.Replace(body, "    nar_basis: death_benefit\n", "    nar_basis: death_benefit\n    rates_not_guaranteed: true\n", 1)
	body = strings.Replace(body, "table: ../yrt_rates_made_up.csv", "table: ../../yrt_rates_made_up.csv", 1)
	if !strings.Contains(body, "rates_not_guaranteed") {
		t.Fatal("the treaty fixture moved")
	}
	swap(treaty, body+more)
	write(t, model.Projection, proj)
	return model
}
