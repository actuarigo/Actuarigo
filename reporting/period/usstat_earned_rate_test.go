package period

import (
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// earnedRateIUL and earnedRateFDA credit the asset portfolio's earned rate
// on the fixture's iul line (its fixed account) and fda line (its renewal
// rate), on financials that project the asset portfolios.
func earnedRateIUL(t *testing.T, m *Model, dir string) {
	creditEarnedRate(t, m, dir, "fixture_iul_assumptions.yaml", "declared_rate_by_policy_year: [0.035]", "declared_rate_by_policy_year: {earned_rate: portfolio, target_spread: 0.01}")
}

func earnedRateFDA(t *testing.T, m *Model, dir string) {
	creditEarnedRate(t, m, dir, "d1_fda.yaml", "renewal: {rate: 0.01}", "renewal: {earned_rate: portfolio, spread: -0.01}")
}

func creditEarnedRate(t *testing.T, m *Model, dir, name, from, to string) {
	t.Helper()
	m.Financials = write(t, filepath.Join(dir, "financials.yaml"), "format_version: 3\ninvestment_income: asset_portfolio\ninitial_surplus: 0\n")
	raw := readText(t, filepath.Join(dir, "../../us_stat", name))
	edited := strings.Replace(raw, from, to, 1)
	if edited == raw {
		t.Fatalf("%s has no %q", name, from)
	}
	// The copy sits one folder deeper than the original.
	edited = strings.NewReplacer("../../tables", "../../../tables", ": ../ul_", ": ../../ul_").Replace(edited)
	write(t, filepath.Join(dir, name), edited)
	write(t, m.Projection, strings.Replace(readText(t, m.Projection), "../../us_stat/"+name, name, 1))
}

// closeEngineWords are words of the engine's, never a page's.
var closeEngineWords = regexp.MustCompile(`node|solve|formula_reserve|scope|filter|earned_rate|engine|lcf|unit=|block=`)

// TestUSStatEarnedRateLine (ACT-353): a line crediting the asset
// portfolio's earned rate leaves its own block not valued, said once in
// plain words; nothing fails, and every other block has the unedited
// fixture's values. The entity's reserve is not computed without it. An
// elected exclusion test group or subgroup of its block withholds the
// group's other blocks' VM-20 reserves with it (their legacy reserves stand).
func TestUSStatEarnedRateLine(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	m, _ := allProducts(t)
	_, base, _ := firstClose(t, m, "us_stat_all")
	const (
		iulText = "us_stat: not computed: Block iul is not valued: its line iul credits the asset portfolio's earned rate, and a US statutory close does not value such a line"
		fdaText = "us_stat: not computed: Block fda is not valued: its line fda credits the asset portfolio's earned rate, and a US statutory close does not value such a line"
	)
	elect := func(key, blocks string) func(*testing.T, *Model, string) {
		return func(t *testing.T, m *Model, dir string) {
			earnedRateIUL(t, m, dir)
			v := filepath.Join(dir, "valuation.yaml")
			write(t, v, strings.Replace(readText(t, v), "  vm20:\n", "  vm20:\n    "+key+": [{name: g1, blocks: ["+blocks+"]}]\n", 1))
		}
	}
	grouped := func(block string) string {
		return "us_stat: not computed: Block " + block + "'s VM-20 reserve is not calculated: it is calculated together with block iul's (exclusion test group g1), and block iul is not valued"
	}
	for _, tc := range []struct {
		name string
		edit func(*testing.T, *Model, string)
		// block is the one not valued; with, the blocks with no VM-20
		// reserve without it. noVM20: the entity has no VM-20 figure (its
		// VM-20 business is not all valued).
		block  string
		with   []string
		noVM20 bool
		open   []string
	}{
		{"VM-20 chapter", earnedRateIUL, "iul", nil, true, []string{iulText}},
		{"legacy chapter", earnedRateFDA, "fda", nil, false, []string{fdaText}},
		{"exclusion test group", elect("exclusion_groups", "term, iul"), "iul", []string{"term"}, true, []string{iulText,
			"us_stat: not computed: Block term's VM-20 reserve is not calculated: it is calculated together with block iul's (exclusion test group g1), and block iul is not valued"}},
		{"subgroup", elect("subgroups", "term, iul"), "iul", []string{"term"}, true, []string{iulText,
			"us_stat: not computed: Block term's VM-20 reserve is not calculated: it is calculated together with block iul's (subgroup g1), and block iul is not valued"}},
		{"every VM-20 block", elect("exclusion_groups", "term, wl, ul, iul, iswl"), "iul", []string{"term", "wl", "ul", "iswl"}, true, []string{iulText,
			grouped("iswl"), grouped("term"), grouped("ul"), grouped("wl")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, dir := allProducts(t)
			tc.edit(t, &m, dir)
			_, p, res := firstClose(t, m, "us_stat_all") // no node fails
			open, want := slices.Sorted(slices.Values(res.Open)), slices.Sorted(slices.Values(tc.open))
			if !slices.Equal(open, want) {
				t.Errorf("open requirements:\n%s\nwant\n%s", strings.Join(open, "\n"), strings.Join(want, "\n"))
			}
			for _, line := range open {
				if w := closeEngineWords.FindString(strings.TrimPrefix(line, "us_stat: ")); w != "" {
					t.Errorf("%q in %q", w, line)
				}
			}
			for block := range allProductsBlocks {
				for _, step := range []string{"legacy_reserve_pre", "legacy_credit", "legacy_reserve", "vm20_block_pre", "vm20_reserve", "reserve_pre", "reserve"} {
					node := "us_stat/" + step + "/block=" + block
					want, err := readNode(base.Dir, node)
					if err != nil {
						continue // the block has no record in the chapter
					}
					missing, reason := block == tc.block, "Block "+block+" is not valued"
					if slices.Contains(tc.with, block) && !strings.HasPrefix(step, "legacy_") {
						missing, reason = true, "Block "+block+"'s VM-20 reserve is not calculated"
					}
					checkReserveNode(t, node, nodeOut(t, p.Dir, node), want, missing, reason)
				}
			}
			for _, node := range []string{"us_stat/reserve_entity/entity=co", "us_stat/reserve_pre_entity/entity=co"} {
				if got := nodeOut(t, p.Dir, node); !strings.HasPrefix(got.NotComputed, "not computed: Block ") {
					t.Errorf("%s: %+v, want not computed", node, got)
				}
			}
			checkVM20Entity(t, p, base, tc.noVM20)
			// Each record's VM-20 reserve is the unedited fixture's too.
			reserves := func(p *Period) map[string]string {
				out := map[string]string{}
				for _, r := range vm20Rows(t, p) {
					if r["block"] != tc.block && !slices.Contains(tc.with, r["block"]) {
						out[r["block"]+"/"+r["policy"]] = r["reserve"] + " " + r["reserve_pre_reinsurance"]
					}
				}
				return out
			}
			if len(tc.with) == 4 {
				if _, err := os.Stat(filepath.Join(p.Dir, compile.VM20ReservesFile)); err == nil {
					t.Error("records are written with no VM-20 block valued")
				}
				return
			}
			got, all := reserves(p), reserves(base)
			for id, want := range all {
				if got[id] != want {
					t.Errorf("record %s: %q, want %q", id, got[id], want)
				}
			}
			if len(all) == 0 || len(got) != len(all) {
				t.Errorf("%d VM-20 records, want %d", len(got), len(all))
			}
		})
	}
}

// checkVM20Entity holds the entity's VM-20 figures (the allocation's and the
// balances written from them) to the baseline's, or, missing, to none of
// them and the reason: a sum over the blocks valued is not the entity's.
func checkVM20Entity(t *testing.T, p, base *Period, missing bool) {
	t.Helper()
	entity := func(node *rungraph.NodeOutput) map[string]float64 {
		out := map[string]float64{}
		for _, s := range node.Scalars {
			if s.Owner == "co" {
				out[s.Name] = s.Value
			}
		}
		return out
	}
	for _, node := range []string{"us_stat/vm20.allocation", "us_stat/vm20.close"} {
		all := entity(nodeOut(t, base.Dir, node))
		if len(all) < 8 {
			t.Fatalf("%s: the unedited fixture's figures %v", node, all)
		}
		if missing {
			all = map[string]float64{}
		}
		got := nodeOut(t, p.Dir, node)
		if x := entity(got); !maps.Equal(x, all) {
			t.Errorf("%s: the entity's figures %v, want %v", node, x, all)
		}
		if missing && strings.HasSuffix(node, ".close") && !strings.HasPrefix(got.NotComputed, "not computed: Block ") {
			t.Errorf("%s: %+v, want its reason", node, got)
		}
	}
	rows, err := ReadBalances(filepath.Join(p.Dir, balancesRun))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if missing && r.Block == "" && strings.HasPrefix(r.Name, "vm20_") {
			t.Errorf("the balances have %s %v", r.Name, r.Value)
		}
	}
}

// checkReserveNode holds a node to the baseline's value, or, missing, to
// no value and the reason.
func checkReserveNode(t *testing.T, node string, got, base *rungraph.NodeOutput, missing bool, reason string) {
	t.Helper()
	if missing {
		if !strings.HasPrefix(got.NotComputed, "not computed: "+reason) {
			t.Errorf("%s: %+v, want not computed: %s", node, got, reason)
		}
		return
	}
	if len(base.Scalars) != 1 || math.IsNaN(base.Scalars[0].Value) || got.NotComputed != "" || len(got.Scalars) != 1 || got.Scalars[0].Value != base.Scalars[0].Value {
		t.Errorf("%s: %+v, want %+v", node, got, base)
	}
}
