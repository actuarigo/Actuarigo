package period

import (
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// vm20SplitClose is a close of the VM-20 fixture (15 years) with the
// chapter's elections as given (YAML under us_stat: vm20:) and the records
// of an in-force file, by its name in the projection, changed by edit.
func vm20SplitClose(t *testing.T, elections string, edit map[string]func(i int, f []string)) *Period {
	t.Helper()
	model, dir := vm20Fixture(t, `format_version: 1
basis: us_stat
horizon_years: 15
closes: closes
us_stat:
  vm20:
    npr_rates: {series: ../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}}
    prudent_estimate: pe.yaml
    asset_rules: vm20_rules.yaml
`+elections)
	proj := readText(t, model.Projection)
	for name, change := range edit {
		rows := strings.Split(strings.TrimSpace(readText(t, filepath.Join(dir, name))), "\n")
		for i := 1; i < len(rows); i++ {
			f := strings.Split(rows[i], ",")
			change(i-1, f)
			rows[i] = strings.Join(f, ",")
		}
		edited := "edited_" + filepath.Base(name)
		write(t, filepath.Join(dir, edited), strings.Join(rows, "\n")+"\n")
		if strings.Count(proj, "inforce: "+name+"\n") != 1 {
			t.Fatalf("the fixture's projection does not name %s once", name)
		}
		proj = strings.Replace(proj, "inforce: "+name+"\n", "inforce: "+edited+"\n", 1)
	}
	write(t, model.Projection, proj)
	_, p, run := firstClose(t, model, "us_stat")
	if len(run.Open) > 0 {
		t.Fatalf("open %v", run.Open)
	}
	return p
}

// scaled multiplies a record's modal premium.
func scaled(t *testing.T, f []string, by float64) {
	t.Helper()
	x, err := strconv.ParseFloat(f[10], 64)
	if err != nil {
		t.Fatal(err)
	}
	f[10] = strconv.FormatFloat(by*x, 'f', 2, 64)
}

// ACT-352, ACT-403: the rules a VM-20 reserve solved for mixed blocks is
// allocated by (splitByOwn), each on a real close: the parts, the published
// reserves, and what the result and the close say.
func TestVM20SplitCloses(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	const (
		term = "../../us_stat/fixture_vm20_term.csv"
		wlU  = "wl_ul_block.csv"
		wl   = "../../us_stat/fixture_vm20_wl.csv"

		cancel   = "have opposite signs and nearly cancel"
		opposite = "sum to an amount of the opposite sign to the "
	)
	// Block ub's premiums are paid up to the first month, so its own
	// stochastic reserve falls below zero as they grow (by); block wb has
	// deaths early, with no premium, and a surplus late, so its own is above
	// zero at another date than the subgroup's.
	pool := func(by float64) map[string]func(int, []string) {
		return map[string]func(int, []string){
			wlU: func(i int, f []string) {
				f[4], f[9] = []string{"2021-02-01", "2022-02-01"}[i], []string{"6", "5"}[i]
				scaled(t, f, by)
			},
			wl: func(i int, f []string) {
				f[4] = "2025-06-01"
				scaled(t, f, 4)
				if i == 0 {
					f[3], f[10] = "75", "0.00"
				}
			},
		}
	}
	const (
		subgroup = "    subgroups: [{name: s, blocks: [ub, wb]}]\n    elections: {run_set: false}\n"
		shareOf  = "us_stat/vm20.sr/unit=%/all_other/pool=s/all_other/block=%"
	)
	for _, c := range []struct {
		name, elections string
		edit            map[string]func(int, []string)
		values          map[string]float64 // node → value
		said            []string           // the close's line, in parts
		note            string             // the node whose note says it too
	}{
		{"categories that nearly cancel",
			"    exclusion_groups: [{name: g, blocks: [ub]}]\n",
			map[string]func(int, []string){wlU: func(i int, f []string) { f[7] = []string{"56", "37"}[i] }},
			// In proportion the whole life category held 3,816,581.12.
			map[string]float64{"us_stat/vm20.minimum.all_other": 543963.77, "us_stat/vm20.minimum.ulsg": 1432143.62},
			[]string{"Group g: its categories' own deterministic reserves " + cancel, "is allocated by net premium reserve"}, "us_stat/vm20.minimum"},
		{"categories with the opposite sign to the group's",
			"    exclusion_groups: [{name: g, blocks: [tb, wb]}]\n",
			map[string]func(int, []string){
				term: func(_ int, f []string) { scaled(t, f, 1.22) },
				wl:   func(_ int, f []string) { scaled(t, f, 0.346) },
			},
			// In proportion the parts were −734.51 and 967.31; they are 2,917.91
			// and −2,685.11, all under the net premium reserves
			// (TestVM20SplitByOwn has these figures).
			map[string]float64{"us_stat/vm20.dr_max/unit=g": 232.80,
				"us_stat/vm20.dr_category_max/unit=g/term": 2882.56, "us_stat/vm20.dr_category_max/unit=g/all_other": -3796.17,
				"us_stat/reserve/block=tb": 9312.06, "us_stat/reserve/block=wb": 292693.20},
			[]string{"Group g: its categories' own deterministic reserves " + opposite + "group's", "is allocated by net premium reserve"}, "us_stat/vm20.minimum"},
		{"blocks that nearly cancel", subgroup, pool(3.7),
			// In equal shares block wb took −60,196.17 and held 8,839.66.
			map[string]float64{strings.ReplaceAll(shareOf, "%", "ub"): -298677.12, strings.ReplaceAll(shareOf, "%", "wb"): 58520.02,
				"us_stat/reserve/block=wb": 58520.02},
			[]string{"block wb is valued in subgroup s with ub", "allocated by net premium reserve: the blocks' own " + cancel}, strings.ReplaceAll(shareOf, "%", "wb")},
		{"blocks with the opposite sign to the subgroup's", subgroup, pool(3),
			// In proportion block wb took −171,376.77 and held 8,839.66.
			map[string]float64{strings.ReplaceAll(shareOf, "%", "ub"): -240166.24, strings.ReplaceAll(shareOf, "%", "wb"): 58488.80,
				"us_stat/reserve/block=wb": 58488.80},
			[]string{"block wb is valued in subgroup s with ub", "allocated by net premium reserve: the blocks' own " + opposite + "subgroup's"}, strings.ReplaceAll(shareOf, "%", "wb")},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := vm20SplitClose(t, c.elections, c.edit)
			for id, want := range c.values {
				got := math.NaN()
				node, cat, byCat := strings.Cut(id, "minimum.")
				if byCat {
					got = 0
					for _, r := range vm20Rows(t, p) {
						if r["group"] == "g" && r["category"] == cat {
							got += number(t, r["reserve"])
						}
					}
				} else {
					got = scalar(t, p.Dir, node)
				}
				if math.Abs(got-want) > 0.01 {
					t.Errorf("%s: %v, want %v", id, got, want)
				}
			}
			says := func(s string) bool { return strings.Contains(s, c.said[0]) && strings.Contains(s, c.said[1]) }
			info := false
			for _, s := range informationLines(t, p) {
				info = info || says(s)
			}
			if !info {
				t.Errorf("the close's information does not say %q", c.said)
			}
			if notes := strings.Join(nodeOut(t, p.Dir, c.note).Notes, "\n"); !says(notes) || !strings.Contains(notes, "have not been vetted") {
				t.Errorf("%s: its notes do not say %q and that it is not vetted: %q", c.note, c.said, notes)
			}
		})
	}
}
