package aoc

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// twoGiven is what the acceptance model's scenario file test reads of one
// valuation's signed first close: every balance (each block's best estimate
// liability, lapse cost, risk margin and technical provisions), the SBA
// block's nine required values on the base and under both lapse stresses,
// and the binding scenario's number.
type twoGiven struct {
	values   map[string]float64
	required map[string][]float64
	binding  int
	names    []string
	info     []string
}

// EF2 §2: one close of the two-entity acceptance model run from a scenario
// file that is the program's own nine written out is identical to the
// built run. The first close builds the nine from the risk-free curve; its
// scenario set is taken as the close stored it, put beside a second copy
// of the model's curves file and named there (EF1c), and the same close is
// run again in that copy, on a run store of its own, so nothing is read
// back from the built run. Every balance, every scenario's required value
// (base and both lapse stresses) and the binding scenario are compared
// exactly. Company B's close is the one run: its SBA block's annuity is
// credited off each scenario's five-year rate, so its liabilities, and not
// only its assets, read the file.
func TestEBSTwoEntitiesScenarioFile(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	v := twoValuations[1]
	if v.name != "company_b_ebs" {
		t.Fatalf("the valuations have changed: %s", v.name)
	}
	const file = "market_shocks" // the name the close's set carries in its own description file
	run := func(given string) (twoGiven, string) {
		dir, m := twoEntities(t)
		if given != "" {
			for _, ext := range []string{".yaml", ".csv"} {
				copyFile(t, strings.TrimSuffix(given, ".yaml")+ext, filepath.Join(dir, "reporting/scenarios", file+ext))
			}
			market := filepath.Join(dir, "reporting/market.yaml")
			curves := ebsRead(t, market)
			if strings.Contains(curves, "shock_sets:") {
				t.Fatal("the model's curves file declares scenarios of its own")
			}
			write(t, market, curves+"shock_sets:\n  bma_sba: {file: scenarios/"+file+".yaml}\n")
		}
		f := twoFolder(t, m, v.name)
		p, res := twoClose(t, f, m, "2026-01-31", "")
		if len(res.Open) > 0 || len(res.Failed) > 0 {
			t.Fatalf("open %v failed %v", res.Open, res.Failed)
		}
		id := "ebs/bel_sba/block=" + v.sba
		out := twoGiven{required: map[string][]float64{}, info: closeInformation(t, p)}
		for name, node := range map[string]string{"base": id, "up": "ebs/lapse/stress=lapse_up/block=" + v.sba, "down": "ebs/lapse/stress=lapse_down/block=" + v.sba} {
			out.required[name] = slices.Clone(perScenario(t, res.Report, node))
		}
		solved := ebsResult(t, res.Report, id)
		out.binding, out.names = solved.Solve.Scenarios[solved.Solve.Binding.Scenario], solved.ScenarioNames
		set := ""
		if given == "" {
			set = setFiles(t, f, res.Report, "ebs/scenarios=market.shocks", file)
		}
		out.values = closeValues(t, "close", signClose(t, f, p))
		return out, set
	}

	built, set := run("")
	said := func(c twoGiven) bool {
		return slices.ContainsFunc(c.info, func(l string) bool { return strings.Contains(l, "scenarios read from") })
	}
	if said(built) || len(built.names) != 9 || built.names[0] != "(a) base" {
		t.Fatalf("the built close: scenarios %q\n%s", built.names, strings.Join(built.info, "\n"))
	}
	given, _ := run(set)
	// The second close read the file: it says so and names its scenarios by it.
	if !slices.Contains(given.info, "9 scenarios read from "+file+".csv.") || len(given.names) != 9 || given.names[0] != "scenario 1 of "+file+".csv" {
		t.Fatalf("the close on the file: scenarios %q\n%s", given.names, strings.Join(given.info, "\n"))
	}
	if !slices.Contains(given.info, unvetted) {
		t.Errorf("the unvetted note is gone:\n%s", strings.Join(given.info, "\n"))
	}

	for _, name := range []string{"bel", "lapc", "rm", "tp"} {
		for _, block := range []string{v.sba, v.standard} {
			if _, ok := built.values["close."+block+"."+name]; !ok && !(block == v.standard && name == "lapc") {
				t.Errorf("the built close has no %s for %s", name, block)
			}
		}
	}
	if !maps.Equal(given.values, built.values) {
		for _, k := range slices.Sorted(maps.Keys(built.values)) {
			if given.values[k] != built.values[k] {
				t.Errorf("%s: %.17g from the file, %.17g built", k, given.values[k], built.values[k])
			}
		}
		if len(given.values) != len(built.values) {
			t.Errorf("%d values from the file, %d built", len(given.values), len(built.values))
		}
	}
	for _, name := range []string{"base", "up", "down"} {
		if !slices.Equal(given.required[name], built.required[name]) {
			t.Errorf("%s: the nine required values from the file %v, built %v", name, given.required[name], built.required[name])
		}
	}
	if given.binding != built.binding {
		t.Errorf("binding scenario %d from the file, %d built", given.binding, built.binding)
	}
	var line []string
	for _, k := range slices.Sorted(maps.Keys(built.values)) {
		line = append(line, fmt.Sprintf("%s %.17g", strings.TrimPrefix(k, "close."), built.values[k]))
	}
	t.Logf("binding scenario %d; %s", built.binding, strings.Join(line, ", "))
}
