package compile

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// splitOf is vm20Group on a group of two categories with the net premium
// reserves npr, the group's deterministic reserve dr and the categories'
// own: each category's reserve and its part of dr, and what the close says.
func splitOf(t *testing.T, npr, own [2]float64, dr float64) (reserve, part [2]float64, info []string) {
	t.Helper()
	scalar := func(v float64) *Result { return &Result{Scalars: []runner.Scalar{{Value: v}}} }
	in := rungraph.Inputs{
		"npr":            &Result{Records: []RecordValue{{Line: "u", Value: npr[0], Gross: npr[0]}, {Line: "w", Value: npr[1], Gross: npr[1]}}},
		"dr":             scalar(dr),
		"dr/unit=g/ulsg": scalar(own[0]), "dr/unit=g/all_other": scalar(own[1]),
	}
	same := func(s string) string { return s }
	parts, _, info, why := vm20Group(in, same, same, "g", VM20Post, map[string]string{"u": "ulsg", "w": "all_other"}, []string{"npr"}, []string{"dr"}, nil, []string{"dr/unit=g/ulsg", "dr/unit=g/all_other"}, nil, reporting.GroupAmounts{}, nil)
	if why != "" || len(parts) != 2 {
		t.Fatalf("%q %+v", why, parts)
	}
	for _, p := range parts {
		i := slices.Index([]string{"ulsg", "all_other"}, p.Category)
		reserve[i], part[i] = p.Reserve, p.DR
	}
	return reserve, part, info
}

// ACT-352: the group's deterministic reserve among its categories, by hand.
// It goes in proportion to their own (VM-20 4.C), whatever their signs,
// unless these nearly cancel or sum to the opposite sign to the group's
// (ACT-403): then each category keeps its own, the difference goes by NPR,
// and the close says so.
func TestVM20SplitByOwn(t *testing.T) {
	for _, c := range []struct {
		name               string
		npr, own           [2]float64
		dr                 float64
		wantPart, wantHeld [2]float64
		said               bool
	}{
		{"one sign", [2]float64{300, 100}, [2]float64{1000, 500}, 3000, [2]float64{2000, 1000}, [2]float64{2000, 1000}, false},
		{"both negative", [2]float64{300, 100}, [2]float64{-1000, -500}, -3000, [2]float64{-2000, -1000}, [2]float64{300, 100}, false},
		{"both zero", [2]float64{300, 100}, [2]float64{0, 0}, 800, [2]float64{600, 200}, [2]float64{600, 200}, false},
		{"opposite, stable", [2]float64{300, 100}, [2]float64{1000, -400}, 900, [2]float64{1500, -600}, [2]float64{1500, 100}, false},
		{"opposite, summing to the group's", [2]float64{300, 100}, [2]float64{1000, -400}, 600, [2]float64{1000, -400}, [2]float64{1000, 100}, false},
		{"opposite, a negative sum", [2]float64{300, 100}, [2]float64{400, -1000}, -900, [2]float64{600, -1500}, [2]float64{600, 100}, false},
		// ACT-403: the proportion would turn the categories' signs around.
		{"a negative sum, the group's above zero", [2]float64{300, 100}, [2]float64{400, -1000}, 900, [2]float64{1525, -625}, [2]float64{1525, 100}, true},
		{"a sum above zero, the group's below", [2]float64{300, 100}, [2]float64{1000, -400}, -200, [2]float64{400, -600}, [2]float64{400, 100}, true},
		{"both above zero, the group's below", [2]float64{300, 100}, [2]float64{1000, 500}, -300, [2]float64{-350, 50}, [2]float64{300, 100}, true},
		// As solved in reporting/period, TestVM20SplitCloses.
		{"a real close", [2]float64{9312.06, 292693.20}, [2]float64{2882.56, -3796.17}, 232.80, [2]float64{2917.91, -2685.11}, [2]float64{9312.06, 292693.20}, true},
		{"the same, NPRs zero", [2]float64{0, 0}, [2]float64{1000, 500}, -300, [2]float64{100, -400}, [2]float64{100, 0}, true},
		{"a sum above zero, the group's zero", [2]float64{300, 100}, [2]float64{1000, -400}, 0, [2]float64{0, 0}, [2]float64{300, 100}, false},
		{"opposite, nearly zero", [2]float64{300, 100}, [2]float64{1000, -999}, 41, [2]float64{1030, -989}, [2]float64{1030, 100}, true},
		{"opposite, a sum just below zero", [2]float64{300, 100}, [2]float64{999, -1000}, 39, [2]float64{1029, -990}, [2]float64{1029, 100}, true},
		{"opposite, exactly zero", [2]float64{300, 100}, [2]float64{1000, -1000}, 40, [2]float64{1030, -990}, [2]float64{1030, 100}, true},
		// The threshold: a sum of 10% of the sizes is in proportion.
		{"at the threshold", [2]float64{300, 100}, [2]float64{550, -450}, 200, [2]float64{1100, -900}, [2]float64{1100, 100}, false},
		{"just over it", [2]float64{300, 100}, [2]float64{550.01, -449.99}, 200, [2]float64{1099.80, -899.80}, [2]float64{1099.80, 100}, false},
		{"just under it", [2]float64{300, 100}, [2]float64{549.99, -450.01}, 200, [2]float64{625.005, -425.005}, [2]float64{625.005, 100}, true},
		{"at the threshold, a negative sum", [2]float64{300, 100}, [2]float64{450, -550}, -200, [2]float64{900, -1100}, [2]float64{900, 100}, false},
		{"just under it, a negative sum", [2]float64{300, 100}, [2]float64{450.01, -549.99}, -200, [2]float64{374.995, -574.995}, [2]float64{374.995, 100}, true},
		// NPRs that are no share: the difference in equal parts.
		{"NPRs zero", [2]float64{0, 0}, [2]float64{100, -95}, 35, [2]float64{115, -80}, [2]float64{115, 0}, true},
		{"NPRs of opposite signs", [2]float64{100, -99.99}, [2]float64{100, -95}, 35, [2]float64{115, -80}, [2]float64{115, -80}, true},
		// As solved on the VM-20 fixture with 56 and 37 whole life policies:
		// in proportion, All Other took 3,816,581.
		{"fixture", [2]float64{1432143.62, 543963.77}, [2]float64{955817.4482, -953847.9546}, -7880.4302,
			[2]float64{948678.92, -956559.35}, [2]float64{1432143.62, 543963.77}, true},
		// The made-up case of the option table: 2,453,054.68 in all.
		{"made-up", [2]float64{1432143.62, 543963.77}, [2]float64{2000000, -900000}, 1050000,
			[2]float64{1909090.91, -859090.91}, [2]float64{1909090.91, 543963.77}, false},
	} {
		held, part, info := splitOf(t, c.npr, c.own, c.dr)
		for i := range 2 {
			if math.Abs(part[i]-c.wantPart[i]) > 0.01 || math.Abs(held[i]-c.wantHeld[i]) > 0.01 {
				t.Errorf("%s: category %d takes %v and holds %v, want %v and %v", c.name, i, part[i], held[i], c.wantPart[i], c.wantHeld[i])
			}
		}
		if (len(info) == 1 && (strings.Contains(info[0], "have opposite signs and nearly cancel (") ||
			strings.Contains(info[0], "sum to an amount of the opposite sign to the group's ("))) != c.said || len(info) > 1 {
			t.Errorf("%s: the close says %q", c.name, info)
			continue
		}
		if equal := !(c.npr[0]+c.npr[1] > 0) || c.npr[1] < 0; c.said && strings.Contains(info[0], "is allocated equally, as their net premium reserves") != equal {
			t.Errorf("%s: NPRs %v: the close says %q", c.name, c.npr, info)
		}
	}
}

// Whatever the own reserves, the parts sum to the total and none is more
// than 5.5 times it plus, where each keeps its own, its own and the
// difference; at the threshold a part steps by at most 5.5 times the
// difference between the total and the sum.
func TestVM20SplitBounds(t *testing.T) {
	const total = 5000.0
	weights := []float64{0.75, 0.25}
	for _, sum := range []float64{1e6, 1e5, 1e3, 1, 1e-6, 0, -1e-6, -1, -1e3, -1e5, -1e6} {
		own := []float64{1e6, sum - 1e6}
		parts, rule := splitByOwn(total, own, weights)
		kept := rule.kept()
		if d := math.Abs(sumValues(parts) - total); d > 1e-6 {
			t.Errorf("sum %v: the parts sum to %v", sum, sumValues(parts))
		}
		for i := range parts {
			bound, off := 5.5*total, math.Abs(parts[i])
			if kept {
				bound, off = math.Abs(total-sum), math.Abs(parts[i]-own[i])
			}
			if off > bound+1e-6 {
				t.Errorf("sum %v (kept %v): part %d is %v, its own %v", sum, kept, i, parts[i], own[i])
			}
		}
	}
	for _, sign := range []float64{1, -1} {
		at := []float64{sign * 550, sign * -450}
		under := []float64{sign * (550 - 1e-9), sign * (-450 - 1e-9)}
		total := sign * total
		over, r1 := splitByOwn(total, at, weights)
		below, r2 := splitByOwn(total, under, weights)
		if r1 != splitProportion || r2 != splitNearlyCancel {
			t.Fatalf("sign %v: rule %v at the threshold and %v under it", sign, r1, r2)
		}
		diff := math.Abs(total - sign*100)
		for i, want := range []float64{(5.5 - 0.75) * diff, (4.5 + 0.25) * diff} {
			if step := math.Abs(over[i] - below[i]); math.Abs(step-want) > 1e-3 || step > 5.5*diff {
				t.Errorf("sign %v: part %d steps by %v, want %v", sign, i, step, want)
			}
		}
	}
}

// vm20ModelWL is the VM-20 fixture with the whole life line of block ub
// changed by edit (a record's fields, by its place).
func vm20ModelWL(t *testing.T, edit func(i int, record []string)) *runner.Model {
	t.Helper()
	return vm20ModelWith(t, "wl_ul_block.csv", edit)
}

// vm20ModelWith is the VM-20 fixture with the records of the in-force file
// name (as its projection names it) changed by edit.
func vm20ModelWith(t *testing.T, name string, edit func(i int, record []string)) *runner.Model {
	t.Helper()
	read := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(vm20Dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	rows := strings.Split(strings.TrimSpace(read(name)), "\n")
	for i := 1; i < len(rows); i++ {
		f := strings.Split(rows[i], ",")
		edit(i-1, f)
		rows[i] = strings.Join(f, ",")
	}
	dir := t.TempDir()
	inforce := write(t, dir, "inforce.csv", strings.Join(rows, "\n")+"\n")
	abs, err := filepath.Abs(vm20Dir)
	if err != nil {
		t.Fatal(err)
	}
	body := regexp.MustCompile(`: ([\w./]+\.(?:yaml|csv))`).ReplaceAllStringFunc(read("projection.yaml"), func(m string) string {
		if m == ": "+name {
			return ": " + inforce
		}
		return ": " + filepath.Join(abs, strings.TrimPrefix(m, ": "))
	})
	m, err := runner.LoadModel(runner.Options{Projection: write(t, dir, "projection.yaml", body), Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// ACT-352 on real solves: 56 and 37 whole life policies beside the ULSG
// line in one exclusion test group. The categories' own deterministic
// reserves are about 955,817 and −953,848; in proportion to them the whole
// life category held 3,816,581 on a net premium reserve of 543,964.
func TestVM20SplitOppositeSignsReal(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	m := vm20ModelWL(t, func(i int, f []string) { f[7] = []string{"56", "37"}[i] })
	_, req, rep := vm20Run(t, vm20Setup(t, func(c *reporting.ChapterChoices) {
		c.ExclusionGroups = []reporting.BlockGroup{{Name: "g_ub", Blocks: []string{"ub"}}}
	}), m)
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	for _, step := range []string{"minimum", "minimum_gross"} {
		_, parts := vm20GroupOf(t, rep, step, "g_ub")
		if len(parts) != 2 {
			t.Fatalf("%s: parts %+v", step, parts)
		}
		for _, p := range parts {
			if p.Excess != 0 || p.Reserve != p.NPR {
				t.Errorf("%s, %s: reserve %v on a net premium reserve of %v", step, p.Category, p.Reserve, p.NPR)
			}
		}
	}
	if !slices.ContainsFunc(RunInformation(rep), func(s string) bool {
		return strings.HasPrefix(s, "Group g_ub: its categories' own deterministic reserves have opposite signs and nearly cancel (")
	}) {
		t.Errorf("the close does not say so: %q", RunInformation(rep))
	}
}

// ACT-352 on the VM-20 fixture as it is, its term and whole life blocks in
// one exclusion test group: own deterministic reserves of about 38,330 and
// −515,631, a negative sum, for which the group's was split equally and the
// term category held only its net premium reserve, 9,312.06. They do not
// nearly cancel, so the group's goes in proportion: term holds 40,866.34,
// near the 41,101.97 block tb holds with no group elected.
func TestVM20SplitNegativeSumReal(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	_, req, rep := vm20Run(t, vm20Setup(t, func(c *reporting.ChapterChoices) {
		c.Tests = map[string]bool{"run_det": false}
		c.ExclusionGroups = []reporting.BlockGroup{{Name: "g", Blocks: []string{"tb", "wb"}}}
	}), vm20Model(t))
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	_, parts := vm20GroupOf(t, rep, "minimum", "g")
	want := map[string]float64{"term": 40866.34, "all_other": 292693.20}
	if len(parts) != 2 {
		t.Fatalf("parts %+v", parts)
	}
	for _, p := range parts {
		if math.Abs(p.Reserve-want[p.Category]) > 0.01 {
			t.Errorf("%s: reserve %v, want %v", p.Category, p.Reserve, want[p.Category])
		}
	}
}

// ACT-352: the same group with the term records' premiums tripled: both
// categories' own deterministic reserves are negative, and the group's
// −789,876 is in proportion to them, where it was −394,938 each.
func TestVM20SplitAllNegativeReal(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	m := vm20ModelWith(t, "../../us_stat/fixture_vm20_term.csv", func(_ int, f []string) {
		x, err := strconv.ParseFloat(f[10], 64) // modal_premium
		if err != nil {
			t.Fatal(err)
		}
		f[10] = strconv.FormatFloat(3*x, 'f', 2, 64)
	})
	_, req, rep := vm20Run(t, vm20Setup(t, func(c *reporting.ChapterChoices) {
		c.Tests = map[string]bool{"run_det": false}
		c.ExclusionGroups = []reporting.BlockGroup{{Name: "g", Blocks: []string{"tb", "wb"}}}
	}), m)
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	_, parts := vm20GroupOf(t, rep, "minimum", "g")
	want := map[string]float64{"term": -272676.40, "all_other": -517200.01}
	if len(parts) != 2 {
		t.Fatalf("parts %+v", parts)
	}
	for _, p := range parts {
		if math.Abs(p.DR-want[p.Category]) > 0.01 || p.Excess != 0 {
			t.Errorf("%s: takes %v with an excess of %v, want %v and none", p.Category, p.DR, p.Excess, want[p.Category])
		}
	}
}

// ACT-352 on real solves, the stochastic reserve of a subgroup over blocks
// ub and wb: ub's whole life premiums fall in the first month, so its own
// reserve is about −4,383 and wb's 4,384; in proportion to them ub held
// 25,508,190 on a net premium reserve of 21,578.
func TestVM20PoolOppositeSignsReal(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	m := vm20ModelWL(t, func(i int, f []string) {
		f[4], f[7] = []string{"2021-02-01", "2023-02-01"}[i], []string{"2.6574245113247947", "1.7716163408831964"}[i]
	})
	_, req, rep := vm20Run(t, vm20Setup(t, func(c *reporting.ChapterChoices) {
		c.Tests, c.AltDemonstrated, c.PrudentEstimate = map[string]bool{"run_set": false}, true, ""
		c.Subgroups = []reporting.BlockGroup{{Name: "srpool", Blocks: []string{"ub", "wb"}}}
	}), m)
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	total := vm20Value(t, rep, "us_stat/vm20.sr/pool=srpool/all_other")
	sum := 0.0
	for _, block := range []string{"ub", "wb"} {
		sum += vm20Value(t, rep, "us_stat/vm20.sr/unit="+block+"/all_other/pool=srpool/all_other/block="+block)
		_, parts := vm20GroupOf(t, rep, "minimum", block+"/all_other")
		if len(parts) != 1 || parts[0].Excess != 0 || math.Abs(parts[0].SR) > 10000 {
			t.Errorf("%s: %+v", block, parts)
		} else if block == "ub" && math.Abs(parts[0].Reserve-21578.33) > 0.01 {
			t.Errorf("ub: reserve %v, want 21,578.33", parts[0].Reserve)
		}
	}
	if math.Abs(sum-total) > 1e-6 {
		t.Errorf("the blocks' parts sum to %v, the subgroup's reserve is %v", sum, total)
	}
	if !slices.ContainsFunc(RunInformation(rep), func(s string) bool {
		return strings.Contains(s, "the blocks' own have opposite signs and nearly cancel")
	}) {
		t.Errorf("the close does not say so: %q", RunInformation(rep))
	}
}

// ACT-352, the blocks' parts of a subgroup's stochastic reserve by hand:
// the same rule as the categories' (splitByOwn), the difference by the
// blocks' net premium reserves (ACT-403), read over each part's own records
// and before reinsurance for a gross step. Each block's kept scenarios have its part as their CTE.
func TestVM20PoolShares(t *testing.T) {
	for _, c := range []struct {
		name  string
		npr   [2]float64
		own   [2]float64
		total float64
		want  [2]float64
		said  string
	}{
		{"one sign", [2]float64{300, 100}, [2]float64{1000, 500}, 3000, [2]float64{2000, 1000}, ""},
		{"both negative", [2]float64{300, 100}, [2]float64{-1000, -500}, -3000, [2]float64{-2000, -1000}, ""},
		{"both negative, the subgroup's above zero", [2]float64{300, 100}, [2]float64{-1000, -500}, 300, [2]float64{350, -50}, "opposite sign to the subgroup's"},
		{"a negative sum, the subgroup's above zero", [2]float64{300, 100}, [2]float64{400, -1000}, 900, [2]float64{1525, -625}, "opposite sign to the subgroup's"},
		{"both zero", [2]float64{300, 100}, [2]float64{0, 0}, 800, [2]float64{600, 200}, ""},
		{"both zero, NPRs zero", [2]float64{0, 0}, [2]float64{0, 0}, 800, [2]float64{400, 400}, ""},
		{"opposite, stable", [2]float64{300, 100}, [2]float64{1000, -400}, 900, [2]float64{1500, -600}, ""},
		{"opposite, a negative sum", [2]float64{300, 100}, [2]float64{400, -1000}, -900, [2]float64{600, -1500}, ""},
		{"at the threshold", [2]float64{300, 100}, [2]float64{550, -450}, 200, [2]float64{1100, -900}, ""},
		{"just under it", [2]float64{300, 100}, [2]float64{549.99, -450.01}, 200, [2]float64{625.005, -425.005}, "nearly cancel"},
		{"exactly zero", [2]float64{300, 100}, [2]float64{1000, -1000}, 40, [2]float64{1030, -990}, "nearly cancel"},
		{"nearly cancel, NPRs zero", [2]float64{0, 0}, [2]float64{1000, -1000}, 40, [2]float64{1020, -980}, "nearly cancel"},
		{"nearly cancel, NPRs of opposite signs", [2]float64{100, -99.99}, [2]float64{1000, -1000}, 40, [2]float64{1020, -980}, "nearly cancel"},
	} {
		var segs [][]assets.ScenarioReserve
		for _, own := range c.own { // two scenarios about own; CTE 0 is their mean
			segs = append(segs, []assets.ScenarioReserve{{Reserve: own - 10, Unfloored: own - 10}, {Reserve: own + 10, Unfloored: own + 10}})
		}
		in := rungraph.Inputs{"pool": &Result{
			Scalars: []runner.Scalar{{Value: c.total}},
			Solve:   &runner.SolveOutcome{SetResult: assets.SetResult{SegmentReserves: segs}},
		}}
		// The NPR step's records: each part's own, before reinsurance, beside
		// one no part holds.
		npr := &Result{Records: []RecordValue{{Line: "l", ID: "other", Gross: 9e9, Value: 9e9}}}
		for i, id := range []string{"a", "b"} {
			npr.Records = append(npr.Records, RecordValue{Line: "l", ID: id, Gross: c.npr[i], Value: 7e9, DPA: 5})
		}
		in["npr"] = npr
		parts := []poolPart{}
		for _, id := range []string{"a", "b"} {
			parts = append(parts, poolPart{unit: id, block: id, br: solveBlockRun{upperIDs: []string{"npr"}, records: map[string]map[string]bool{"l": {id: true}}}})
		}
		fs := &fstep{id: "vm20.sr", modeled: &modeled{keep: true}, s: &plan.Step{Run: &plan.RunStep{Reinsurance: "gross", Solve: &plan.Solve{Statistic: assets.StatisticCTE}}}}
		for i, want := range c.want {
			out, err := (&compiler{}).poolShareNode(fs, "g", "pool", parts, i, "id", nil).Run(context.Background(), in)
			if err != nil {
				t.Fatal(err)
			}
			r := out.(*Result)
			if got := r.Scalars[0].Value; math.Abs(got-want) > 0.01 {
				t.Errorf("%s: block %d takes %v, want %v", c.name, i, got, want)
			}
			if said := strings.Join(r.Information, "\n"); (said != "") != (c.said != "") || !strings.Contains(said, c.said) {
				t.Errorf("%s: the close says %q", c.name, r.Information)
			}
			mean := 0.0
			for _, x := range r.ScenarioScalars {
				if strings.HasSuffix(x.Name, KeptReserve) {
					mean += x.Value / 2
				}
			}
			if math.Abs(mean-want) > 0.01 {
				t.Errorf("%s: block %d's kept scenarios average %v, want %v", c.name, i, mean, want)
			}
		}
	}
}
