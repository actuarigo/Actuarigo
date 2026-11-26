package compile

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The GOES sets fixture (US1a §4): the reserved names on the made-up GOES
// files, which start on 30 Nov 2026 (the date in their names, OT1e); the
// model's close is 31 Jan 2026.
var goesSetsMarket, _ = filepath.Abs("../../testdata/reporting/market/goes_sets.yaml")

const goesPlan = `format_version: 1
regime: s
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: ex, kind: run, scenarios: market.vm20_exclusion}
  - {id: dr, kind: run, scenarios: market.vm20_deterministic}
  - {id: sr, kind: run, scenarios: market.vm20_stochastic}
  - {id: alone, kind: run, scenarios: market.twelve_alone}
`

// Each reserved name resolves to its GOES set: the 16 numbered as App1.F
// numbers them, vm20_deterministic scenario 12 of them (the file of
// scenario 12 alone the same), the stochastic set's 3; each scenario an LCF
// node; the run says once that the scenarios start on another date than
// the close's.
func TestGOESSets(t *testing.T) {
	m := setsModel(t, "", 0)
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", goesPlan))
	in := Inputs{Files: map[string][]string{"market": {goesSetsMarket}}, ScenarioSets: t.TempDir()}
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, in)
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	count := func(set string) int {
		n := 0
		for _, x := range g.Nodes() {
			if strings.HasPrefix(x.ID, "lcf/fda/") && strings.HasSuffix(x.ID, "/set=market."+set) {
				n++
			}
		}
		return n
	}
	for set, want := range map[string]int{"vm20_exclusion": 16, "vm20_deterministic": 1, "vm20_stochastic": 3, "twelve_alone": 1} {
		if got := count(set); got != want {
			t.Errorf("%s: %d LCF nodes, want %d", set, got, want)
		}
	}
	load := func(base string) scenarios.InterestRates {
		r, err := scenarios.LoadInterestRates(setFile(t, in.ScenarioSets, base, ".yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	ex, dr, alone := load("market_vm20_exclusion"), load("market_vm20_deterministic"), load("market_twelve_alone")
	if len(ex.Scenarios) != 16 || len(dr.Scenarios) != 1 {
		t.Fatalf("%d and %d scenarios", len(ex.Scenarios), len(dr.Scenarios))
	}
	for m := range ex.Scenarios[11].Rates {
		if !slices.Equal(dr.Scenarios[0].Rates[m], ex.Scenarios[11].Rates[m]) || !slices.Equal(alone.Scenarios[0].Rates[m], ex.Scenarios[11].Rates[m]) {
			t.Errorf("month %d: vm20_deterministic is not scenario 12 of the exclusion set", m)
		}
	}
	if slices.Equal(ex.Scenarios[10].Rates[3], ex.Scenarios[11].Rates[3]) {
		t.Error("the fixture's scenarios 11 and 12 give the same rates")
	}
	// The stochastic set says its layout is assumed; the exclusion-test
	// set, checked against a published sample, does not.
	raw, _ := os.ReadFile(setFile(t, in.ScenarioSets, "market_vm20_stochastic", ".yaml"))
	if !strings.Contains(string(raw), "the stochastic file is assumed to have the same columns") || strings.Contains(string(raw), "generated:") {
		t.Errorf("the stochastic set's layout header:\n%s", raw)
	}
	raw, _ = os.ReadFile(setFile(t, in.ScenarioSets, "market_vm20_exclusion", ".yaml"))
	if strings.Contains(string(raw), "assumed") || !strings.Contains(string(raw), "the scenarios start on 2026-11-30") {
		t.Errorf("the exclusion-test set's layout header:\n%s", raw)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"The GOES scenarios start on 30 Nov 2026; this close is at 31 Jan 2026."}
	if info := withoutHorizon(RunInformation(rep)); !slices.Equal(info, want) {
		t.Errorf("information %q, want %q once", info, want)
	}

	// The key covers the file's content.
	key := func(market string) string {
		g, _, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Files: map[string][]string{"market": {market}}, ScenarioSets: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		n, _ := nodeByID(g, "s/scenarios=market.vm20_stochastic")
		return string(n.Key)
	}
	dir := t.TempDir()
	snap, _ := os.ReadFile(goesSetsMarket)
	csv, _ := os.ReadFile("../../testdata/generate/goes_stochastic_20261130.csv")
	for _, f := range []string{"goes_exclusion_test_20261130.csv", "goes_scenario_12_20261130.csv"} {
		b, _ := os.ReadFile("../../testdata/generate/" + f)
		write(t, dir, f, string(b))
	}
	local := write(t, dir, "goes_sets.yaml", strings.ReplaceAll(string(snap), "../../generate/", ""))
	write(t, dir, "goes_stochastic_20261130.csv", string(csv))
	k1 := key(local)
	if k1 != key(goesSetsMarket) {
		t.Error("the same file elsewhere gives another key")
	}
	write(t, dir, "goes_stochastic_20261130.csv", strings.Replace(string(csv), "0.041000", "0.041500", 1))
	if key(local) == k1 {
		t.Error("a changed GOES file keeps the key")
	}
	write(t, dir, "goes_stochastic_20261130.csv", string(csv))

	// The start date (OT1e): the date in the file's name; a typed
	// start_date overrides it (and is in the key); on the close's own date,
	// no line; with neither, the set is not built and the close says why.
	plan1 := load2(t, "format_version: 1\nregime: s\nsteps:\n  - {id: market, kind: snapshot, source: market}\n  - {id: sr, kind: run, scenarios: market.vm20_stochastic}\n")
	stochastic := "vm20_stochastic: {goes: {file: goes_stochastic_20261130.csv, set: stochastic}}"
	if !strings.Contains(strings.ReplaceAll(string(snap), "../../generate/", ""), stochastic) {
		t.Fatalf("the fixture's stochastic set is not %q", stochastic)
	}
	info := func(file, set string) ([]string, []string, string) {
		t.Helper()
		write(t, dir, file, string(csv))
		market := write(t, dir, "dated.yaml", strings.Replace(strings.ReplaceAll(string(snap), "../../generate/", ""), stochastic, set, 1))
		g2, req, err := Compile(reporting.Setup{}, []*plan.Plan{plan1}, m, Inputs{Files: map[string][]string{"market": {market}}, ScenarioSets: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		rep2, err := g2.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		k := ""
		if n, ok := nodeByID(g2, "s/scenarios=market.vm20_stochastic"); ok {
			k = string(n.Key)
		}
		return withoutHorizon(RunInformation(rep2)), req.Sentences(), k
	}
	lines, _, kName := info("goes_stochastic_20261130.csv", stochastic)
	if !slices.Equal(lines, want) || kName != k1 {
		t.Errorf("the date in the name: information %q", lines)
	}
	if lines, _, _ := info("goes_stochastic_20260131.csv", "vm20_stochastic: {goes: {file: goes_stochastic_20260131.csv}}"); len(lines) != 0 {
		t.Errorf("information %q on the close's date", lines)
	}
	lines, _, kTyped := info("goes_stochastic_20261130.csv", "vm20_stochastic: {goes: {file: goes_stochastic_20261130.csv, start_date: 2026-10-31}}")
	if typed := []string{"The GOES scenarios start on 31 Oct 2026; this close is at 31 Jan 2026."}; !slices.Equal(lines, typed) {
		t.Errorf("a typed start date: information %q, want %q", lines, typed)
	}
	if kTyped == k1 || kTyped == "" {
		t.Error("a typed start date keeps the key")
	}
	if lines, _, _ := info("stochastic.csv", "vm20_stochastic: {goes: {file: stochastic.csv, start_date: 2026-01-31}}"); len(lines) != 0 {
		t.Errorf("a typed start date on a file with no date in its name: information %q", lines)
	}
	_, reqs, _ := info("stochastic.csv", "vm20_stochastic: {goes: {file: stochastic.csv}}")
	if s := strings.Join(reqs, "\n"); !strings.Contains(s, "market.vm20_stochastic is not built: The GOES file stochastic.csv has no date in its name (such as 20261031) and no start date is typed, so nothing is imported or written.") {
		t.Errorf("no start date: requirements %q", s)
	}
}

func load2(t *testing.T, text string) *plan.Plan {
	return load(t, registry(t), write(t, t.TempDir(), "plan.yaml", text))
}

// A plan naming a reserved set the snapshot does not define is the
// existing requirement naming the set.
func TestGOESSetMissing(t *testing.T) {
	m := setsModel(t, "", 0)
	p := load2(t, "format_version: 1\nregime: s\nsteps:\n  - {id: market, kind: snapshot, source: market}\n  - {id: dr, kind: run, scenarios: market.vm20_deterministic}\n")
	_, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Files: map[string][]string{"market": {shockSetsMarket}}, ScenarioSets: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if s := strings.Join(req.Sentences(), "\n"); !strings.Contains(s, "vm20_deterministic") {
		t.Errorf("requirements %q", s)
	}
}

// A GOES set with no file behind it (a reserved name alone in the
// snapshot) is the requirement naming the set, not a refusal.
func TestGOESSetNoFile(t *testing.T) {
	m := setsModel(t, "", 0)
	dir := t.TempDir()
	market := write(t, dir, "m.yaml", "format_version: 1\nvaluation_date: 2026-01-31\ncurves:\n  - {name: rf, values: {1y: 0.03}}\nshock_sets:\n  vm20_exclusion: {}\n")
	p := load2(t, "format_version: 1\nregime: s\nsteps:\n  - {id: market, kind: snapshot, source: market}\n  - {id: ex, kind: run, scenarios: market.vm20_exclusion}\n")
	_, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Files: map[string][]string{"market": {market}}, ScenarioSets: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if s := strings.Join(req.Sentences(), "\n"); !strings.Contains(s, "market.vm20_exclusion is not built: the market snapshot names no GOES file for it") {
		t.Errorf("requirements %q", s)
	}
}
