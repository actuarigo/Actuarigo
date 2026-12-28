package period

import (
	"bytes"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
)

// IFRS 17 on a close whose curves file gives a stochastic scenario file
// of several paths (owner, 2026-12-14): the close forms the cohorts a
// one-path close forms, each record's recognition ratio taken on its
// present values' means over the paths, and every amount is the mean over
// the paths: N identical paths give the one path's figures exactly.

// ifrs17AddFDA adds a fixed deferred annuity line to the mixed IFRS 17
// fixture (dir) in its general block: one contract, F01, issued on
// 2026-01-15 for a single premium of 100,000 paid before the close, on the
// three-scenario test annuity (credited from its second year at the
// scenario's 5-year rate less 1%, floored at 1%), so its cash flows, and
// its recognition ratio, move with the path.
func ifrs17AddFDA(t *testing.T, dir string) {
	t.Helper()
	path := filepath.Join(dir, "projection.yaml")
	write(t, path, readText(t, path)+"  - name: fda\n    product: fda\n    inforce: inforce/fda.csv\n    inforce_layout: ../../inforce/actuarigo_fda.yaml\n    assumptions: ../../fda_three_scenarios.yaml\n")
	write(t, filepath.Join(dir, "inforce", "fda.csv"), "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,cohort\n"+
		"F01,SPDA7,F,60,2026-01-15,1,single,1,100000.00,100000.00,,ifrs\n")
	blocks := filepath.Join(dir, "blocks.yaml")
	raw := readText(t, blocks)
	next := strings.Replace(raw, "lines: [term, wl, spia]", "lines: [term, wl, spia, fda]", 1)
	if next == raw {
		t.Fatal("the fixture's general block no longer lists term, wl and spia")
	}
	write(t, blocks, next)
}

// ifrs17PathRows are n copies of one path (rates rising from 3%, 3.5%
// and 4% at 3 months, 5 and 10 years to 5%, 5.5% and 6% after two years),
// as writePaths takes them.
func ifrs17PathRows(n int) string {
	var b strings.Builder
	for k := 1; k <= n; k++ {
		s := strconv.Itoa(k)
		b.WriteString(s + ",0,0.03,0.035,0.04\n" + s + ",12,0.04,0.045,0.05\n" + s + ",24,0.05,0.055,0.06\n")
	}
	return b.String()
}

// closeFigures are a close's files of figures, by path in its folder: its
// cohorts (groups.csv), balances, statements, reconciliation and
// disclosures, and each result's scalars, information and monthly paths,
// with each node's key left out (a key names the scenario file, whose
// paths differ) and the recognition cost line read without its count of
// scenarios. Left out too: the projection runs' own results, which list
// each path's projection (lcf__*, and the base run step's per path), the
// scenario file's own nodes, the run graph (_graph.yaml: the keys), and the
// files that name the folder or the run (inputs, period, runtime, log,
// requirements).
func closeFigures(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	scenarios := regexp.MustCompile(`(: \d+)? on each of the close's \d+ scenarios(, and \d+ once, as (their lines read|its line reads) no scenarios)?`)
	out := map[string][]byte{}
	if err := fs.WalkDir(os.DirFS(dir), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		switch {
		case strings.HasPrefix(p, ResultsFolder+"/lcf__"), strings.HasPrefix(p, ResultsFolder+"/ifrs17__base__"),
			strings.HasPrefix(p, ResultsFolder+"/scenario_sets__"), strings.HasPrefix(p, ResultsFolder+"/ifrs17__scenarios-"),
			filepath.Base(p) == "_graph.yaml",
			slices.Contains([]string{"inputs.csv", "period.yaml", "_runtime.yaml", "run_log.txt", RequirementsFile}, p):
			return nil
		}
		raw, err := os.ReadFile(filepath.Join(dir, p))
		if err != nil {
			return err
		}
		lines := strings.SplitAfter(string(raw), "\n")
		lines = slices.DeleteFunc(lines, func(l string) bool { return strings.HasPrefix(l, "key: ") })
		out[p] = []byte(scenarios.ReplaceAllString(strings.Join(lines, ""), ""))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestIFRS17IdenticalPathsExact: a close on 3 or 7 identical paths writes
// the one-path close's figures bit for bit: the same cohorts, and every
// result, balance and statement line the same file (a mean taken as a sum
// of x ÷ n would move about a fifth to a half of them in the last digit).
func TestIFRS17IdenticalPathsExact(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	close := func(n int) (map[string][]byte, map[string]string) {
		model, _, dir := ifrs17Fixture(t, "")
		ifrs17AddFDA(t, dir)
		writePaths(t, dir, "paths", ifrs17PathRows(n))
		_, p, run := ifrs17Close(t, model)
		if len(run.Open) > 0 || len(run.Failed) > 0 {
			t.Fatalf("%d paths: open %v failed %v", n, run.Open, run.Failed)
		}
		return closeFigures(t, p.Dir), ifrs17GroupsOf(t, p)
	}
	one, groups := close(1)
	for _, f := range []string{GroupsFile, "ifrs17_cohorts.csv", "ifrs17_statement.csv", "ifrs17_reconciliation.csv", "ifrs17_disclosures.csv"} {
		if _, ok := one[f]; !ok {
			t.Fatalf("the one-path close wrote no %s: the comparison would miss it", f)
		}
	}
	if len(one) < 1000 {
		t.Fatalf("the one-path close wrote %d files of figures: the case compares too little", len(one))
	}
	if len(groups) == 0 || groups["fda/F01"] == "" {
		t.Fatalf("the one-path close formed no cohort for F01: %v", groups)
	}
	for _, n := range []int{3, 7} {
		got, g := close(n)
		if !mapsEqual(g, groups) {
			t.Errorf("%d identical paths: cohorts %v, the one path's %v", n, g, groups)
		}
		for _, p := range slices.Sorted(maps.Keys(one)) {
			if raw, ok := got[p]; !ok {
				t.Errorf("%d identical paths: no %s", n, p)
			} else if !bytes.Equal(raw, one[p]) {
				t.Errorf("%d identical paths: %s differs from the one path's", n, p)
			}
		}
		for p := range got {
			if _, ok := one[p]; !ok {
				t.Errorf("%d identical paths: %s, which the one-path close does not write", n, p)
			}
		}
	}
}

// ifrs17FDAHandPaths are F01's (ifrs17AddFDA) present values by hand on
// each of the three paths of writeThree (flat 3%; 4%, 4.5%, 5%; 5%, 5.5%,
// 6% at 3 months, 5 and 10 years), from each path's own projection of the
// record alone in its unit (the test plan: a group per line), discounted at
// the close's curve (handDiscount, handFCF), and the close's fulfillment
// cash flows of that unit.
func ifrs17FDAHandPaths(t *testing.T) ([]map[string]float64, *Period) {
	t.Helper()
	model, dir := ifrs17Groups(t, "", "ifrs_rf", "")
	ifrs17AddFDA(t, dir)
	writeThree(t, dir)
	_, p, run := ifrs17Close(t, model)
	if len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("open %v failed %v", run.Open, run.Failed)
	}
	vs := reportResult(t, run.Report, "ifrs17/base/unit=fda").Lines["fda"]
	if len(vs) != 3 {
		t.Fatalf("the annuity projected on %d paths, want 3", len(vs))
	}
	d := handDiscount(curveSpots(t, filepath.Join(dir, "market", "2026-01-31.yaml"), "ifrs_rf", 15*12), 0)
	var out []map[string]float64
	for _, v := range vs {
		out = append(out, handFCF(v.Total(), d, handBasis{1, 1, "account_value", "account_value", false}))
	}
	return out, p
}

// TestIFRS17MultiPathMeanByHand: on three distinct paths F01's cohort is
// the band of its ratio on the mean present values, by hand, and its
// unit's fulfillment cash flows are the mean of the paths' by hand. F01
// paid its 100,000 single premium before the close and has no future
// premiums and no risk adjustment load, so its ratio is
// (mean PV of outflows − 100,000) ÷ 100,000. Its paths' ratios rise with
// the rates (about −0.287, −0.221 and −0.174; the mean's about −0.227): at
// a no-significant-risk margin of 0.25 path 1 alone would be no
// significant risk and the mean is other, at 0.2 the mean is no
// significant risk and path 3 alone would be other, so the cohort is the
// mean's, never one path's.
func TestIFRS17MultiPathMeanByHand(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	paths, p := ifrs17FDAHandPaths(t)
	const paid = 100000.0
	mean := map[string]float64{}
	var ratios []float64
	for _, h := range paths {
		for k, x := range h {
			mean[k] += x / 3
		}
		if h["premiums"] != 0 {
			t.Fatalf("F01 has future premiums %v: the case needs none", h["premiums"])
		}
		ratios = append(ratios, (h["fcf_pv"]-paid)/paid)
	}
	// The amounts by hand (the split of the account value paid between
	// claims and investment component is not the hand basis's for an
	// annuity: their sum, the outflows, is).
	for _, c := range []string{"premiums", "expenses", "acquisition", "outflows"} {
		if got := scalar(t, p.Dir, "ifrs17/fcf_current/unit=fda/"+c); !nearCent(got, mean[c]) {
			t.Errorf("fcf_current unit=fda %s = %.6f, by hand the mean %.6f", c, got, mean[c])
		}
	}
	if got := scalar(t, p.Dir, "ifrs17/fcf_current/unit=fda"); !nearCent(got, mean["fcf_pv"]) {
		t.Errorf("fcf_current unit=fda = %.6f, by hand the mean %.6f", got, mean["fcf_pv"])
	}
	ratio := (mean["fcf_pv"] - paid) / paid
	if !(ratios[0] < -0.25 && -0.25 < ratio && ratio < -0.2 && -0.2 < ratios[2]) {
		t.Fatalf("hand ratios: paths %v, mean %v: the margins 0.25 and 0.2 no longer split them", ratios, ratio)
	}
	for _, c := range []struct {
		margin float64
		want   string
	}{{0.25, "other"}, {0.2, "no_significant_risk"}} {
		model, _, dir := ifrs17Fixture(t, "")
		ifrs17AddFDA(t, dir)
		writeThree(t, dir)
		vpath := filepath.Join(dir, "valuations", "ifrs17.yaml")
		write(t, vpath, strings.Replace(readText(t, vpath), "ifrs17:\n", "ifrs17:\n  groups: {no_significant_risk_margin: "+strconv.FormatFloat(c.margin, 'g', -1, 64)+"}\n", 1))
		_, cp, run := ifrs17Close(t, model)
		if len(run.Open) > 0 || len(run.Failed) > 0 {
			t.Fatalf("margin %v: open %v failed %v", c.margin, run.Open, run.Failed)
		}
		if want, got := "general/fda/2026/"+c.want+"/ifrs_co", ifrs17GroupsOf(t, cp)["fda/F01"]; got != want {
			t.Errorf("margin %v (hand ratio of the means %.6f, paths %.6f): F01 in %q, want %q", c.margin, ratio, ratios, got, want)
		}
		// F01 is projected once more on each path, the 20 other contracts
		// recognized (lines reading no scenarios) once (K72).
		if info := ifrs17Requirements(t, cp).Information; !slices.Contains(info, compile.RecognitionCostScenariosText(21, 1, 3)) {
			t.Errorf("margin %v: no line %q in %q", c.margin, compile.RecognitionCostScenariosText(21, 1, 3), info)
		}
	}
}

// TestIFRS17MultiPathCohorts: the index fixture's close on three stochastic
// paths (the multi-path case the no-cohorts cases had) forms cohorts, the
// one-path close's, with nothing open or failed and no no-cohorts
// sentence.
func TestIFRS17MultiPathCohorts(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	groups := map[bool]map[string]string{}
	for _, multi := range []bool{false, true} {
		dir, restore := ifrs17NoCohortsFixture(t, "", multi, false, false, false, false)
		p, res, err := indexClose(t, dir, "ifrs17")
		restore()
		if err != nil {
			t.Fatal(err)
		}
		if lines := append(slices.Clone(res.Open), res.Failed...); len(lines) > 0 {
			t.Errorf("multi-path %v: open and failed %q, want none", multi, lines)
		}
		groups[multi] = ifrs17GroupsOf(t, p)
		info := ifrs17Requirements(t, p).Information
		if slices.ContainsFunc(info, func(s string) bool { return strings.Contains(s, compile.IFRS17NoCohortsText) }) {
			t.Errorf("multi-path %v: the no-cohorts sentence in %q", multi, info)
		}
	}
	if len(groups[false]) == 0 {
		t.Fatal("the one-path close formed no cohorts")
	}
	if !mapsEqual(groups[true], groups[false]) {
		t.Errorf("three paths: cohorts %v, the one-path close's %v", groups[true], groups[false])
	}
}
