package compile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

// The named shock sets fixture (VB01_12f): one curve, five shocks, a static
// set of three of them, a graded set from a made-up definition, and ny7
// with its shipped definition.
var shockSetsMarket, _ = filepath.Abs("../../testdata/reporting/market/shock_sets.yaml")

func shockSetsInputs(t *testing.T) Inputs {
	return Inputs{Files: map[string][]string{"market": {shockSetsMarket}}, ScenarioSets: t.TempDir()}
}

// setFile is the one file a set's base name was written as.
func setFile(t *testing.T, dir, base, ext string) string {
	t.Helper()
	f, _ := filepath.Glob(filepath.Join(dir, "*", base+ext))
	if len(f) != 1 {
		t.Fatalf("%s%s: %v", base, ext, f)
	}
	return f[0]
}

// scenarioRows are a set CSV's rows by scenario number, the number cut off.
func scenarioRows(t *testing.T, path string) map[string][]string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n")[1:] {
		k, rest, _ := strings.Cut(l, ",")
		out[k] = append(out[k], rest)
	}
	return out
}

// A static set of 3 named shocks out of 5: 4 scenarios (the held-level
// base, then the shocks in the declared order), each matching 11c's
// single-shock build.
func TestShockSetStatic(t *testing.T) {
	m := setsModel(t, "", 0)
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: s
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: three, kind: run, scenarios: market.three}
  - {id: rf, kind: run, scenarios: market.rf}
  - {id: s1, kind: run, scenarios: market.s1}
  - {id: s3, kind: run, scenarios: market.s3}
  - {id: s5, kind: run, scenarios: market.s5}
`))
	in := shockSetsInputs(t)
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, in)
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	var fda []string
	for _, n := range g.Nodes() {
		if strings.HasPrefix(n.ID, "lcf/fda/") && strings.HasSuffix(n.ID, "/set=market.three") {
			fda = append(fda, n.ID)
		}
	}
	if len(fda) != 4 {
		t.Errorf("LCF nodes on the set: %v", fda)
	}
	set := scenarioRows(t, setFile(t, in.ScenarioSets, "market_three", ".csv"))
	if len(set) != 4 {
		t.Fatalf("the set has %d scenarios", len(set))
	}
	for k, single := range []string{"market_rf", "market_s3", "market_s1", "market_s5"} {
		one := scenarioRows(t, setFile(t, in.ScenarioSets, single, ".csv"))["1"]
		if got := set[string(rune('1'+k))]; !slices.Equal(got, one) {
			t.Errorf("scenario %d is not %s's single build", k+1, single)
		}
	}
	if slices.Equal(set["2"], set["3"]) {
		t.Error("the fixture's shocks give the same rates")
	}
}

// A graded set from a fixture definition: the CSV is what actuarigo
// generate writes with the same definition and starting curve, byte for
// byte, and the layout differs only in its header comment (which names the
// config and the date there; the set's names its inputs only, as its key
// does). Each scenario is an LCF node.
func TestShockSetGraded(t *testing.T) {
	m := setsModel(t, "", 0)
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: s
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: graded, kind: run, scenarios: market.graded}
`))
	in := shockSetsInputs(t)
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, in)
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	var fda []string
	for _, n := range g.Nodes() {
		if strings.HasPrefix(n.ID, "lcf/fda/") && strings.HasSuffix(n.ID, "/set=market.graded") {
			fda = append(fda, n.ID)
		}
	}
	if len(fda) != 4 {
		t.Errorf("LCF nodes on the set: %v", fda)
	}
	// actuarigo generate on the same definition and starting curve.
	dir := t.TempDir()
	def := filepath.Join(filepath.Dir(shockSetsMarket), "graded_definition.yaml")
	cfg := write(t, dir, "gen.yaml", "format_version: 1\ngenerator: deterministic\nmonths: 120\nvaluation_date: 2026-01-31\n"+
		"starting_curve: {values: {3m: 0.028, 1y: 0.03, 5y: 0.035, 10y: 0.04}}\ndeterministic: {definition: "+def+"}\noutput: {interest: out/graded.yaml}\n")
	c, err := generate.Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := generate.Run(context.Background(), c, generate.Options{}); err != nil {
		t.Fatal(err)
	}
	want, _ := os.ReadFile(filepath.Join(dir, "out", "graded.csv"))
	got, _ := os.ReadFile(setFile(t, in.ScenarioSets, "market_graded", ".csv"))
	if len(want) == 0 || !bytes.Equal(got, want) {
		t.Errorf("the set's CSV (%d bytes) is not actuarigo generate's (%d bytes)", len(got), len(want))
	}
	body := func(path string) string {
		raw, _ := os.ReadFile(path)
		var keep []string
		for _, l := range strings.Split(string(raw), "\n") {
			if !strings.HasPrefix(l, "#") && !strings.HasPrefix(l, "name:") && !strings.HasPrefix(l, "  path:") {
				keep = append(keep, l)
			}
		}
		return strings.Join(keep, "\n")
	}
	layout := setFile(t, in.ScenarioSets, "market_graded", ".yaml")
	if b, w := body(layout), body(filepath.Join(dir, "out", "graded.yaml")); b != w {
		t.Errorf("layouts differ:\n%s\n---\n%s", b, w)
	}
	if raw, _ := os.ReadFile(layout); strings.Contains(string(raw), "generated:") {
		t.Errorf("the set's layout carries a generation date:\n%s", raw)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range rep.Nodes {
		if n.State != rungraph.Done {
			t.Errorf("%s: %s %s", n.ID, n.State, n.Error)
		}
	}
	// The key changes with the definition file's content.
	key := func(in Inputs) string {
		g, _, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, in)
		if err != nil {
			t.Fatal(err)
		}
		n, _ := nodeByID(g, "s/scenarios=market.graded")
		return string(n.Key)
	}
	k1 := key(shockSetsInputs(t))
	mdir := t.TempDir()
	snap, _ := os.ReadFile(shockSetsMarket)
	defRaw, _ := os.ReadFile(def)
	write(t, mdir, "shock_sets.yaml", string(snap))
	write(t, mdir, "graded_definition.yaml", string(defRaw))
	if k := key(Inputs{Files: map[string][]string{"market": {filepath.Join(mdir, "shock_sets.yaml")}}, ScenarioSets: t.TempDir()}); k != k1 {
		t.Errorf("the same snapshot and definition give another key")
	}
	write(t, mdir, "graded_definition.yaml", strings.Replace(string(defRaw), "0.005", "0.006", 1))
	if k := key(Inputs{Files: map[string][]string{"market": {filepath.Join(mdir, "shock_sets.yaml")}}, ScenarioSets: t.TempDir()}); k == k1 {
		t.Errorf("a changed definition keeps the key")
	}
}

// The shipped NY7 set builds without a user definition. Only the unknown
// set should produce a requirement listing the snapshot's sets.
func TestShockSetRequirements(t *testing.T) {
	m := setsModel(t, "", 0)
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: s
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: ny7, kind: run, scenarios: market.ny7}
  - {id: bma, kind: run, scenarios: market.bma_sba_9}
`))
	_, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, shockSetsInputs(t))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"scenario set market.bma_sba_9: bma_sba_9 is neither a curve, a shock nor a shock set of the market snapshot shock_sets.yaml (shock sets: graded, ny7, three, three_no_base)": "s/bma",
	}
	if len(req.Inputs) != len(want) {
		t.Errorf("requirements %v", req.Sentences())
	}
	for _, in := range req.Inputs {
		if id, ok := want[in.What]; !ok || !slices.Equal(in.Nodes, []string{id}) {
			t.Errorf("requirement %q lists %v", in.What, in.Nodes)
		}
	}
}

// A snapshot step's shocks: <set> makes <step>.shocks that set; with no
// shock_sets: in the snapshot, <step>.shocks keeps 11c's meaning (each base
// curve held level, then its shocks), whatever shocks: says; a shocks: the
// snapshot does not define is a requirement listing its sets.
func TestShockSetStepShocks(t *testing.T) {
	m := setsModel(t, "", 0)
	nodes := func(market, step string) ([]string, *Requirements) {
		p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: s\nsteps:\n  - "+step+"\n  - {id: base, kind: run, scenarios: market.shocks}\n"))
		g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Files: map[string][]string{"market": {market}}, ScenarioSets: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, n := range g.Nodes() {
			if strings.HasPrefix(n.ID, "lcf/fda/") && strings.HasSuffix(n.ID, "/set=market.shocks") {
				out = append(out, n.ID)
			}
		}
		return out, &req
	}
	if got, req := nodes(shockSetsMarket, "{id: market, kind: snapshot, source: market, shocks: three_no_base}"); len(got) != 3 || !req.Empty() {
		t.Errorf("shocks: three_no_base: %v %v", got, req.Sentences())
	}
	if got, req := nodes(shockSetsMarket, "{id: market, kind: snapshot, source: market, shocks: three}"); len(got) != 4 || !req.Empty() {
		t.Errorf("shocks: three: %v %v", got, req.Sentences())
	}
	// No shocks: on the step: 11c's meaning on the same snapshot (rf and its five shocks).
	if got, req := nodes(shockSetsMarket, "{id: market, kind: snapshot, source: market}"); len(got) != 6 || !req.Empty() {
		t.Errorf("no shocks: %v %v", got, req.Sentences())
	}
	// No shock_sets: in the snapshot: 11c's meaning (rf, up, down); the
	// shocks: that does nothing there is named (VB01_11d, keyChecks).
	if got, req := nodes(shocksMarket, "{id: market, kind: snapshot, source: market, shocks: bma_sba_9}"); len(got) != 3 || len(req.Inputs) != 0 || len(req.Missing) != 1 ||
		req.Missing[0].Kind != KindPlanKey || !strings.HasPrefix(req.Missing[0].Name, "shocks: bma_sba_9 (the market snapshot has no shock_sets") {
		t.Errorf("11c's snapshot: %v %v", got, req.Sentences())
	}
	_, req := nodes(shockSetsMarket, "{id: market, kind: snapshot, source: market, shocks: bma_sba_9}")
	if len(req.Inputs) != 1 || req.Inputs[0].What != "scenario set market.shocks: the market step's shocks: bma_sba_9 is not a shock set of the market snapshot shock_sets.yaml (shock sets: graded, ny7, three, three_no_base)" {
		t.Errorf("unknown shocks: %v", req.Sentences())
	}
}

// VB03_1a: the shipped SBA alias builds nine forward-rolled scenarios;
// par yields are a requirement naming the snapshot's curve, not a panic.
func TestBMASBAShockSet(t *testing.T) {
	m := setsModel(t, "", 0)
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: s
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: bma, kind: run, scenarios: market.bma_sba_9}
`))
	for _, par := range []bool{false, true} {
		raw := `format_version: 1
valuation_date: 2026-01-31
curves:
  - name: synthetic_spots
    values: {1y: 0.03, 5y: 0.035, 10y: 0.04}
`
		if par {
			raw += "    rates: {type: par, compounding: annual}\n"
		}
		raw += "shock_sets:\n  bma_sba_9: {curve: synthetic_spots, deterministic: bma_sba}\n"
		market := write(t, t.TempDir(), "market.yaml", raw)
		in := Inputs{Files: map[string][]string{"market": {market}}, ScenarioSets: t.TempDir()}
		_, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, in)
		if err != nil {
			t.Fatal(err)
		}
		if par {
			if len(req.Inputs) != 1 || !strings.Contains(req.Inputs[0].What, "curve synthetic_spots: bma_sba needs spot rates, not par yields") {
				t.Fatalf("par requirements: %v", req.Sentences())
			}
			continue
		}
		if !req.Empty() {
			t.Fatalf("requirements: %v", req.Sentences())
		}
		if rows := scenarioRows(t, setFile(t, in.ScenarioSets, "market_bma_sba_9", ".csv")); len(rows) != 9 {
			t.Fatalf("%d SBA scenarios", len(rows))
		}
		rawHeader, err := os.ReadFile(setFile(t, in.ScenarioSets, "market_bma_sba_9", ".yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(rawHeader, []byte(yamlx.UnvettedNote)) {
			t.Fatal("missing unvetted notice")
		}
	}
}

// EB1a: a market step declares the set itself, on the curve a setting
// names; a curves file holding only curves runs it, the same nine
// scenarios as the snapshot's declaration gave. A set of the same name in
// the snapshot file is not used, and the run says so in one information line.
func TestStepShockSets(t *testing.T) {
	m := setsModel(t, "", 0)
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: s
settings:
  - {name: curve, kind: text, values_from: market.curves}
steps:
  - {id: market, kind: snapshot, source: market, curves: [setting.curve], shock_sets: {bma_sba: {curve: setting.curve, deterministic: bma_sba}}, shocks: bma_sba}
  - {id: bma, kind: run, scenarios: market.shocks}
`))
	curves := "format_version: 1\nvaluation_date: 2026-01-31\ncurves:\n  - name: synthetic_spots\n    values: {1y: 0.03, 5y: 0.035, 10y: 0.04}\n"
	setup := reporting.Setup{Settings: map[string]map[string]any{"s": {"curve": "synthetic_spots"}}}
	run := func(market string) (Inputs, Requirements, *rungraph.Report) {
		t.Helper()
		in := Inputs{Files: map[string][]string{"market": {write(t, t.TempDir(), "market.yaml", market)}}, ScenarioSets: t.TempDir()}
		g, req, err := Compile(setup, []*plan.Plan{p}, m, in)
		if err != nil {
			t.Fatal(err)
		}
		rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return in, req, rep
	}
	in, req, rep := run(curves)
	if !req.Empty() || len(req.Missing) > 0 {
		t.Fatalf("requirements: %v %v", req.Sentences(), req.Missing)
	}
	own := scenarioRows(t, setFile(t, in.ScenarioSets, "market_shocks", ".csv"))
	if len(own) != 9 {
		t.Fatalf("%d SBA scenarios", len(own))
	}
	if info := withoutHorizon(RunInformation(rep)); len(info) != 0 {
		t.Fatalf("information %v", info)
	}
	in, req, rep = run(curves + "shock_sets:\n  bma_sba: {curve: synthetic_spots, deterministic: bma_sba}\n")
	if !req.Empty() {
		t.Fatalf("requirements: %v", req.Sentences())
	}
	declared := scenarioRows(t, setFile(t, in.ScenarioSets, "market_shocks", ".csv"))
	for k, row := range own {
		if !slices.Equal(row, declared[k]) {
			t.Fatalf("scenario %s differs: %v vs %v", k, row, declared[k])
		}
	}
	if info := withoutHorizon(RunInformation(rep)); len(info) != 1 || !strings.Contains(info[0], "the market snapshot's shock set bma_sba is not used") {
		t.Fatalf("information %v", info)
	}
	if _, err := plan.LoadWith(write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: s\nsteps:\n  - {id: h, kind: snapshot, source: holdings, shock_sets: {x: {curve: c, deterministic: bma_sba}}}\n"), registry(t)); err == nil || !strings.Contains(err.Error(), "market snapshot's own") {
		t.Fatalf("shock_sets off a market step: %v", err)
	}
}

// EB2b §2: <market step>.forward.<curve> is one scenario, the curve rolled
// forward on its own forwards: the generators' forward generator with no
// shift, the file actuarigo generate writes; after month 0 (the starting
// curve as quoted there, its forward quoted back here) it is the path the
// nine-scenario set's scenario 1 follows. Its key is not the held-level
// curve's.
func TestForwardScenarioSet(t *testing.T) {
	m := setsModel(t, "", 0)
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: s
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: fwd, kind: run, scenarios: market.forward.synthetic_spots}
  - {id: level, kind: run, scenarios: market.synthetic_spots}
  - {id: bma, kind: run, scenarios: market.bma_sba_9}
`))
	market := write(t, t.TempDir(), "market.yaml", `format_version: 1
valuation_date: 2026-01-31
curves:
  - name: synthetic_spots
    values: {1y: 0.03, 5y: 0.035, 10y: 0.04}
shock_sets:
  bma_sba_9: {curve: synthetic_spots, deterministic: bma_sba}
`)
	in := Inputs{Files: map[string][]string{"market": {market}}, ScenarioSets: t.TempDir()}
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, in)
	if err != nil {
		t.Fatal(err)
	}
	if !req.Empty() {
		t.Fatalf("requirements: %v", req.Sentences())
	}
	fwd := scenarioRows(t, setFile(t, in.ScenarioSets, "market_forward_synthetic_spots", ".csv"))
	bma := scenarioRows(t, setFile(t, in.ScenarioSets, "market_bma_sba_9", ".csv"))
	if len(fwd) != 1 || len(fwd["1"]) < 2 || len(fwd["1"]) != len(bma["1"]) {
		t.Fatalf("forward set: %d scenarios", len(fwd))
	}
	if !slices.Equal(fwd["1"][1:], bma["1"][1:]) {
		t.Fatal("the forward set is not scenario 1's path after month 0")
	}
	dir := t.TempDir()
	cfg := write(t, dir, "gen.yaml", "format_version: 1\ngenerator: forward\nmonths: "+strconv.Itoa(len(fwd["1"])-1)+"\nvaluation_date: 2026-01-31\n"+
		"starting_curve: {values: {1y: 0.03, 5y: 0.035, 10y: 0.04}}\nforward: {shifts: [0]}\noutput: {interest: out/fwd.yaml}\n")
	c, err := generate.Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := generate.Run(context.Background(), c, generate.Options{}); err != nil {
		t.Fatal(err)
	}
	want, _ := os.ReadFile(filepath.Join(dir, "out", "fwd.csv"))
	got, _ := os.ReadFile(setFile(t, in.ScenarioSets, "market_forward_synthetic_spots", ".csv"))
	if len(want) == 0 || !bytes.Equal(got, want) {
		t.Error("the forward set's CSV is not actuarigo generate's forward generator's")
	}
	keys := map[string]string{}
	for _, n := range g.Nodes() {
		if strings.Contains(n.ID, "/scenarios=market.") {
			keys[n.ID] = string(n.Key)
		}
	}
	if k1, k2 := keys["s/scenarios=market.forward.synthetic_spots"], keys["s/scenarios=market.synthetic_spots"]; k1 == "" || k1 == k2 {
		t.Fatalf("set keys %v", keys)
	}
}

// EF1c: a scenario file the curves file gives under the name of a set the
// market step builds is the set, every scenario as given, nothing written;
// the run says how many were read. A file that cannot be found is the
// compile's error where a run has a folder for its sets; a page's compile
// (no folder) keeps the built set's requirement and reads no file.
func TestStepShockSetFromFile(t *testing.T) {
	m := setsModel(t, "", 0)
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: s
settings:
  - {name: curve, kind: text, values_from: market.curves}
steps:
  - {id: market, kind: snapshot, source: market, curves: [setting.curve], shock_sets: {bma_sba: {curve: setting.curve, deterministic: bma_sba}}, shocks: bma_sba}
  - {id: bma, kind: run, scenarios: market.shocks}
`))
	setup := reporting.Setup{Settings: map[string]map[string]any{"s": {"curve": "synthetic_spots"}}}
	dir := t.TempDir()
	market := write(t, dir, "market.yaml", "format_version: 1\nvaluation_date: 2026-01-31\ncurves:\n  - name: synthetic_spots\n    values: {1y: 0.03, 5y: 0.035, 10y: 0.04}\nshock_sets:\n  bma_sba: {file: given.yaml}\n")
	in := Inputs{Files: map[string][]string{"market": {market}}, ScenarioSets: t.TempDir()}
	if _, _, err := Compile(setup, []*plan.Plan{p}, m, in); err == nil || !strings.Contains(err.Error(), "given.yaml cannot be found") {
		t.Fatalf("a missing scenario file: %v", err)
	}
	_, req, err := Compile(setup, []*plan.Plan{p}, m, Inputs{Files: in.Files})
	if err != nil || !strings.Contains(strings.Join(req.Sentences(), "\n"), "no folder to write scenario sets in") {
		t.Fatalf("a compile with no folder for sets: %v %v", req.Sentences(), err)
	}
	write(t, dir, "given.yaml", "file: {path: given.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 1y, column: 1y}\n  - {tenor: 5y, column: 5y}\n  - {tenor: 10y, column: 10y}\n")
	write(t, dir, "given.csv", "scenario,time,1y,5y,10y\n1,0,0.03,0.035,0.04\n2,0,0.02,0.025,0.03\n2,12,0.025,0.03,0.035\n")
	g, req, err := Compile(setup, []*plan.Plan{p}, m, in)
	if err != nil || !req.Empty() {
		t.Fatalf("requirements %v, %v", req.Sentences(), err)
	}
	n := 0
	for _, x := range g.Nodes() {
		if strings.HasPrefix(x.ID, "lcf/fda/") && strings.HasSuffix(x.ID, "/set=market.shocks") {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d LCF nodes on the file's scenarios, want 2", n)
	}
	if written, _ := filepath.Glob(filepath.Join(in.ScenarioSets, "*", "*")); len(written) != 0 {
		t.Errorf("a set was written beside the file: %v", written)
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if info := withoutHorizon(RunInformation(rep)); !slices.Equal(info, []string{"2 scenarios read from given.csv."}) {
		t.Errorf("information %q", info)
	}
	// One scenario is said as one.
	write(t, dir, "given.csv", "scenario,time,1y,5y,10y\n1,0,0.03,0.035,0.04\n")
	if g, _, err = Compile(setup, []*plan.Plan{p}, m, Inputs{Files: in.Files, ScenarioSets: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if rep, err = g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil); err != nil {
		t.Fatal(err)
	}
	if info := withoutHorizon(RunInformation(rep)); !slices.Equal(info, []string{"1 scenario read from given.csv."}) {
		t.Errorf("information %q", info)
	}
}

func TestNY7SnapshotReplay(t *testing.T) {
	m := setsModel(t, "", 0)
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: s
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: ny7, kind: run, scenarios: market.ny7}
`))
	const snapshot = `format_version: 1
valuation_date: 2026-01-31
curves:
  - name: rf
    values: {3m: 0.028, 1y: 0.03, 5y: 0.035, 10y: 0.04}
shock_sets:
  ny7: {curve: rf, deterministic: ny7%s}
`
	type result struct{ key, layout, csv string }
	reopen := func(def string) result {
		t.Helper()
		dir := t.TempDir()
		override, digest := "", "none"
		if def != "" {
			override = ", definition: override.yaml"
			write(t, dir, "override.yaml", def)
			digest = fmt.Sprintf("%x", sha256.Sum256([]byte(def)))
		}
		market := write(t, dir, "market.yaml", fmt.Sprintf(snapshot, override))
		in := Inputs{Files: map[string][]string{"market": {market}}, ScenarioSets: t.TempDir()}
		g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, in)
		if err != nil || !req.Empty() {
			t.Fatalf("compile: %v %v", err, req.Sentences())
		}
		n, ok := nodeByID(g, "s/scenarios=market.ny7")
		if !ok || len(n.Key) == 0 {
			t.Fatal("missing NY7 key")
		}
		read := func(ext string) string {
			raw, err := os.ReadFile(setFile(t, in.ScenarioSets, "market_ny7", ext))
			if err != nil || len(raw) == 0 {
				t.Fatalf("read %s: %v", ext, err)
			}
			return string(raw)
		}
		r := result{string(n.Key), read(".yaml"), read(".csv")}
		if !strings.Contains(r.layout, "# definition sha256: "+digest+"\n") {
			t.Fatalf("definition provenance: %s", r.layout)
		}
		return r
	}
	shipped := reopen("")
	if shipped != reopen("") || !strings.Contains(shipped.layout, yamlx.UnvettedNote) || !strings.Contains(shipped.layout, "7 scenarios, months 0 to 120") || !strings.Contains(shipped.csv, "\n6,60,-0.022") {
		t.Fatalf("shipped replay: %s", shipped.layout)
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(shockSetsMarket), "graded_definition.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	custom := reopen(string(raw))
	changed := reopen(strings.Replace(string(raw), "0.01", "0.02", 1))
	if custom != reopen(string(raw)) || custom.key == shipped.key || custom.csv == shipped.csv || custom.key == changed.key || custom.csv == changed.csv {
		t.Fatal("NY7 override did not replay or track definition content")
	}
}
