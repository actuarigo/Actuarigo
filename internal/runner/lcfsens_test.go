package runner

import (
	"context"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// TestLCFStoreEarnedPassesReplay runs the earned rate fixture (lines
// reading the asset pool's earned rate) twice on one store, in a single
// run and on three scenarios: each pass of the solve is keyed by its path
// (VB01_3a), so the second run replays the whole solve from the store and
// projects nothing, and its folder is the first's, earned_rate_solve.csv
// included, and a run with no store writes the same.
func TestLCFStoreEarnedPassesReplay(t *testing.T) {
	for _, c := range []struct{ name, scenarios string }{{"single", ""}, {"scenarios", "1-3"}} {
		t.Run(c.name, func(t *testing.T) {
			dir := earnedModel(t, map[string]string{"assets/interest_scenarios.csv": threeScenarios(t)})
			o := earnedOptions(dir, "")
			o.Scenarios = c.scenarios
			root := t.TempDir()
			st := filepath.Join(root, "store")
			first, _ := storeRun(t, o, filepath.Join(root, "a"), st, true)
			if len(first) == 0 {
				t.Fatal("the first run projected nothing")
			}
			second, log := storeRun(t, o, filepath.Join(root, "b"), st, true)
			if len(second) != 0 {
				t.Errorf("the second run projected %v", second)
			}
			if !strings.Contains(log, "liability cash flows reused from an earlier run") {
				t.Errorf("the run log does not say a line was reused:\n%s", log)
			}
			if _, err := os.Stat(filepath.Join(root, "b", earnedSolveFile)); err != nil {
				t.Errorf("no %s: %v", earnedSolveFile, err)
			}
			sameTree(t, filepath.Join(root, "a"), filepath.Join(root, "b"))
			storeRun(t, o, filepath.Join(root, "off"), "", true) // no store: the same files (a single run keys no result)
			sameTreeKeys(t, filepath.Join(root, "off"), filepath.Join(root, "b"), true)
		})
	}
}

// TestSensitivityKeysMatchRules: the lines a sensitivity projects are
// those whose LCF key it changes (senskeys.go); the rules that chose them
// before (the lines named, every line under all_lines, the lines crediting
// the earned rate under a financials override, the pool's readers when
// anything changes) must name the same lines on the golden sensitivities
// and the shipped sensitivities of the test projection (the NIER down
// 100bp among them). A difference is a rule's bug, reported, not fixed
// here: the key decides.
func TestSensitivityKeysMatchRules(t *testing.T) {
	const golden = "../../testdata/golden/inputs"
	cases := []struct {
		name string
		o    Options
	}{
		{"golden", storeOptions(golden, "projection_par.yaml", "none", "sensitivities.yaml")},
		{"testdata", sensOptions(t)},
	}
	cases[1].o.Sensitivities = "../../testdata/sensitivities.yaml"
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := c.o
			o.Log = io.Discard
			sh, lines, err := load(o, newRunInputs())
			if err != nil {
				t.Fatal(err)
			}
			sens, err := prepareSensitivities(o, sh, lines)
			if err != nil {
				t.Fatal(err)
			}
			if len(sens) == 0 {
				t.Fatal("no sensitivity")
			}
			for _, sr := range sens {
				keyed := slices.Sorted(maps.Keys(sr.project))
				rules := slices.Sorted(maps.Keys(sr.rules))
				if !slices.Equal(keyed, rules) {
					t.Errorf("sensitivity %s: the keys project %v, the rules %v", sr.Name, keyed, rules)
				}
				if len(keyed) == 0 && sr.finCfg == nil {
					t.Errorf("sensitivity %s projects no line", sr.Name)
				}
			}
		})
	}
}

// An all_lines file with a key some lines' products do not take: each such
// line's key is the base's, so the sensitivity projects the others alone
// and reuses those (the rules projected every line).
func TestAllLinesKeyNotTakenReuses(t *testing.T) {
	dir := t.TempDir()
	all := filepath.Join(dir, "all_pul.yaml")
	sens := filepath.Join(dir, "sensitivities.yaml")
	os.WriteFile(all, []byte("format_version: 2\npaid_up_lapse:\n  scalar: 1.10\n"), 0o644)
	os.WriteFile(sens, []byte("sensitivities:\n  - name: pul\n    all_lines: all_pul.yaml\n"), 0o644)
	o := sensOptions(t)
	o.Projection, o.Sensitivities, o.Log = withFixtureScenarios(t, absProjection(t, nil)), sens, io.Discard
	sh, lines, err := load(o, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	srs, err := prepareSensitivities(o, sh, lines)
	if err != nil {
		t.Fatal(err)
	}
	sr := srs[0]
	if len(sr.rules) != len(lines) {
		t.Errorf("the rules project %d lines, want every line (%d)", len(sr.rules), len(lines))
	}
	if len(sr.project) == 0 || len(sr.project) == len(lines) {
		t.Errorf("the keys project %v of %d lines: want the lines taking the key only", slices.Sorted(maps.Keys(sr.project)), len(lines))
	}
	for name := range sr.project {
		if sr.reason[name] != reasonOverlay {
			t.Errorf("line %s projected (%s), want %s", name, sr.reason[name], reasonOverlay)
		}
	}
}

// With a disk store, the line results a multi-scenario run keeps for its
// sensitivities are the store's, kept by key (keptStored): a run the
// in-flight limit refuses without a store (checkKept) runs with one, and
// writes what a run with the limit raised writes.
func TestKeptResultsFromStore(t *testing.T) {
	o, n := keptFixture(t)
	root := t.TempDir()
	storeRun(t, o, filepath.Join(root, "raised"), "", true)

	restore := projection.SetInFlightLimitForTest(keptNeed(t, o, n) - 1)
	defer restore()
	o.Out, o.Log = filepath.Join(root, "refused"), io.Discard
	if err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "the sensitivities reuse every scenario's line results") {
		t.Fatalf("with no store, the run should be refused for its kept results: %v", err)
	}
	reads := 0
	keptRead = func(*lcfStore, store.Hash, string) { reads++ }
	defer func() { keptRead = nil }()
	storeRun(t, o, filepath.Join(root, "stored"), filepath.Join(root, "store"), true)
	if reads == 0 {
		t.Error("no kept result was read back from the store")
	}
	sameTree(t, filepath.Join(root, "raised"), filepath.Join(root, "stored"))
	// Warm: every line read from the store, the same files.
	if projected, _ := storeRun(t, o, filepath.Join(root, "warm"), filepath.Join(root, "store"), true); len(projected) != 0 {
		t.Errorf("the warm run projected %v", projected)
	}
	sameTree(t, filepath.Join(root, "raised"), filepath.Join(root, "warm"))
}

// lineOverlay.Hash is the keys and values an overlay applies to a line:
// two all_lines files laying the same values (in another order, another
// file) hash the same, so two sensitivities share the line's result; a
// file applying nothing to the line is "none", the base's; another value
// hashes otherwise.
func TestOverlayHash(t *testing.T) {
	dir := t.TempDir()
	file := func(name, body string) *allLinesFile {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte("format_version: 2\n"+body), 0o644)
		a, err := readAllLines(p, nil)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	hash := func(a *allLinesFile, product string) string {
		ov := lineOverlay{layers: []yamlx.Layer{a.layer(projection.Line{Product: product}, &overLines{}, nil)}, notApplied: a.notApplied(product), allLines: a}
		h, err := ov.Hash()
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	a := file("a.yaml", "lapse:\n  scalar: 1.1\npaid_up_lapse:\n  scalar: 1.1\n")
	b := file("b.yaml", "paid_up_lapse:\n  scalar: 1.1\nlapse:\n  scalar: 1.1\n")
	c := file("c.yaml", "lapse:\n  scalar: 1.2\npaid_up_lapse:\n  scalar: 1.1\n")
	pul := file("pul.yaml", "paid_up_lapse:\n  scalar: 1.1\n")
	if hash(a, "whole_life") != hash(b, "whole_life") {
		t.Error("the same keys and values in another file hash otherwise")
	}
	if hash(a, "whole_life") == hash(c, "whole_life") {
		t.Error("another value hashes the same")
	}
	if h := hash(pul, "fda"); h != "none" {
		t.Errorf("a file applying nothing to the line hashes %s, want none", h)
	}
	if hash(a, "fda") == hash(a, "whole_life") {
		t.Error("the keys a product does not take are in the hash")
	}
}

// keptFixture is a multi-scenario run with sensitivities (twelve
// scenarios: the three of interest_scenarios_3.csv, four times), whose
// results kept for the sensitivities outweigh what one projection holds.
func keptFixture(t *testing.T) (Options, int) {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	// Twelve scenarios (the three of interest_scenarios_3.csv, four times):
	// the results kept for them outweigh what one projection holds.
	const n = 12
	csv := "scenario,time,3m,5y,10y\n"
	for k := 1; k <= n; k++ {
		r := strconv.Itoa(k)
		switch k % 3 {
		case 1:
			csv += r + ",0,0.05,0.05,0.05\n"
		case 2:
			csv += r + ",0,0.05,0.05,0.05\n" + r + ",12,0.07,0.07,0.07\n"
		case 0:
			csv += r + ",0,0.05,0.05,0.05\n" + r + ",12,0.03,0.03,0.03\n"
		}
	}
	os.WriteFile(filepath.Join(dir, "rates.csv"), []byte(csv), 0o644)
	os.WriteFile(filepath.Join(dir, "rates.yaml"), []byte(strings.Replace(mustReadFile(t, td+"/interest_scenarios_3.yaml"), "interest_scenarios_3.csv", filepath.Join(dir, "rates.csv"), 1)), 0o644)
	os.WriteFile(filepath.Join(dir, "fda.yaml"), []byte("extends: "+td+"/fda_three_scenarios.yaml\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "fda_lapse.yaml"), []byte("extends: "+filepath.Join(dir, "fda.yaml")+"\nbasis_name: fda lapse_down\nlapse_scalar: 0.8\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "sens.yaml"), []byte("sensitivities:\n  - name: fda_lapse\n    lines: {fda1: fda_lapse.yaml}\n  - name: wl_only\n    lines: {whole_life: "+td+"/sens/whole_life_lapse_down_20.yaml}\n"), 0o644)
	// The projection names the twelve scenarios.
	proj := withScenarios(t, writeScenarioProjection(t, filepath.Join(dir, "fda.yaml")), "scenarios: {interest: "+filepath.Join(dir, "rates.yaml")+", run: 1}\n")
	return Options{Projection: proj, Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Scenarios: "all", Sensitivities: filepath.Join(dir, "sens.yaml"), Workers: 1}, n
}

// keptNeed is what checkKept counts for o's lines on n scenarios kept in
// memory.
func keptNeed(t *testing.T, o Options, n int) int64 {
	t.Helper()
	sh, lines, err := load(o, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	var pls []*preparedLine
	for _, l := range lines {
		pl, err := prepareLine(l, sh)
		if err != nil {
			t.Fatal(err)
		}
		pls = append(pls, pl)
	}
	need, _ := checkKept(n, pls, false)
	return need
}

// With a disk store, a line result the store could not take (a failed
// write) is kept in memory: counted against the in-flight limit as it is
// kept (keyless), so a run whose writes all fail is refused with
// checkKept's error under the lowered limit, and runs under the limit
// raised, writing what a run with no store writes.
func TestKeptKeylessCounted(t *testing.T) {
	o, n := keptFixture(t)
	root := t.TempDir()
	storeRun(t, o, filepath.Join(root, "off"), "", true)
	lcfWriteFails = func(string) bool { return true }
	defer func() { lcfWriteFails = nil }()
	storeRun(t, o, filepath.Join(root, "failing"), filepath.Join(root, "store_raised"), true)
	sameTree(t, filepath.Join(root, "off"), filepath.Join(root, "failing"))

	restore := projection.SetInFlightLimitForTest(keptNeed(t, o, n) - 1)
	defer restore()
	o.Out, o.Store, o.Log = filepath.Join(root, "refused"), filepath.Join(root, "store_lowered"), io.Discard
	lcfStoreAnyBuild = true
	defer func() { lcfStoreAnyBuild = false }()
	if err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "the sensitivities reuse every scenario's line results") {
		t.Fatalf("with every write to the store failing, the run should be refused for its kept results: %v", err)
	}
}

// A line result kept by key that cannot be read back when a sensitivity
// reuses it (its entry removed from the store mid-run, or corrupted) is a
// miss, logged: the sensitivity projects the line again, and writes what a
// run with no store writes.
func TestKeptEntryUnreadable(t *testing.T) {
	o, n := keptFixture(t)
	root := t.TempDir()
	storeRun(t, o, filepath.Join(root, "off"), "", true)
	restore := projection.SetInFlightLimitForTest(keptNeed(t, o, n) - 1)
	defer restore()
	var lost []string
	keptRead = func(s *lcfStore, h store.Hash, line string) {
		if len(lost) < 2 && !slices.Contains(lost, line) {
			lost = append(lost, line)
			s.forget(h)
			if len(lost) == 1 {
				os.Remove(s.entryPath(h))
			} else {
				os.WriteFile(s.entryPath(h), []byte("not an entry"), 0o644) // corrupted
			}
		}
	}
	defer func() { keptRead = nil }()
	_, log := storeRun(t, o, filepath.Join(root, "stored"), filepath.Join(root, "store"), true)
	if len(lost) == 0 {
		t.Fatal("no kept result was read back from the store")
	}
	for _, line := range lost {
		if !strings.Contains(log, "warning     "+line+": its base result kept in the result store could not be read back") {
			t.Errorf("the run log does not say %s was projected again:\n%s", line, log)
		}
	}
	sameTree(t, filepath.Join(root, "off"), filepath.Join(root, "stored"))
}

// Two sensitivities laying the same all-lines values: the second reuses
// the first's results from the store, and each line's load_report.csv says
// its own sensitivity's keys not applied, as with no store.
func TestAllLinesSharedNotAppliedRows(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"all_a.yaml", "all_b.yaml"} {
		os.WriteFile(filepath.Join(dir, f), []byte("format_version: 2\nlapse:\n  scalar: 1.10\npaid_up_lapse:\n  scalar: 1.10\n"), 0o644)
	}
	sens := filepath.Join(dir, "sensitivities.yaml")
	os.WriteFile(sens, []byte("sensitivities:\n  - name: s1\n    all_lines: all_a.yaml\n  - name: s2\n    all_lines: all_b.yaml\n"), 0o644)
	o := sensOptions(t)
	o.Projection, o.Sensitivities, o.LoadReport, o.Workers = withFixtureScenarios(t, absProjection(t, nil)), sens, true, 1
	root := t.TempDir()
	storeRun(t, o, filepath.Join(root, "off"), "", true)
	projected, _ := storeRun(t, o, filepath.Join(root, "on"), filepath.Join(root, "store"), true)
	count := map[string]int{}
	for _, l := range projected {
		count[l]++
	}
	for l, c := range count {
		if c > 2 { // the base run and s1; s2 reuses s1's
			t.Errorf("line %s projected %d times: s2 did not reuse s1's results", l, c)
		}
	}
	sameTree(t, filepath.Join(root, "off", "sensitivities"), filepath.Join(root, "on", "sensitivities"))
	reports, _ := filepath.Glob(filepath.Join(root, "on", "sensitivities", "s2", "*", "load_report.csv"))
	found := false
	for _, p := range reports {
		text := mustReadFile(t, p)
		if strings.Contains(text, "s1: not applied") {
			t.Errorf("%s holds s1's not-applied rows", p)
		}
		found = found || strings.Contains(text, "s2: not applied")
	}
	if !found {
		t.Error("no load_report.csv of s2 says a key not applied")
	}
}

// An all_lines sensitivity with a key the products of the lines checked do
// not take (paid_up_lapse: readAllLines refuses a key no line in the run
// takes, so the run's whole_life line takes it and is projected): each of
// the other lines keeps the base run's key and is reused, logged "reused",
// and, with a store or without (the in-memory store, VB01_11a), gets its
// folder under sensitivities/<s>/ back, written from the base's result
// without projecting it: the base's files, its load report with a "not
// applied" row.
func TestAllLinesKeyNotTakenEveryLineHits(t *testing.T) {
	dir := t.TempDir()
	all := filepath.Join(dir, "all_pul.yaml")
	sens := filepath.Join(dir, "sensitivities.yaml")
	os.WriteFile(all, []byte("format_version: 2\npaid_up_lapse:\n  scalar: 1.10\n"), 0o644)
	os.WriteFile(sens, []byte("sensitivities:\n  - name: pul\n    all_lines: all_pul.yaml\n"), 0o644)
	o := sensOptions(t)
	o.Projection, o.Sensitivities, o.Workers = withFixtureScenarios(t, absProjection(t, nil)), sens, 1
	a, err := readAllLines(all, nil)
	if err != nil {
		t.Fatal(err)
	}
	sh, lines, err := load(o, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	srs, err := prepareSensitivities(o, sh, lines)
	if err != nil {
		t.Fatal(err)
	}
	var checked []string // the lines whose product takes no key of the file
	for _, l := range lines {
		if len(a.notApplied(l.Product)) > 0 {
			checked = append(checked, l.Name)
		}
	}
	if len(checked) == 0 || len(checked) == len(lines) {
		t.Fatalf("the fixture's lines not taking the key: %v of %d", checked, len(lines))
	}
	for _, name := range checked {
		if _, ok := srs[0].project[name]; ok {
			t.Errorf("line %s is projected (%s): its key is the base's", name, srs[0].reason[name])
		}
	}
	for _, st := range []string{filepath.Join(t.TempDir(), "store"), ""} {
		out := filepath.Join(t.TempDir(), "out")
		projected, log := storeRun(t, o, out, st, true)
		for _, name := range checked {
			if !strings.Contains(log, "line        "+name+"  reused\n") {
				t.Errorf("store %q: the run log does not say %s is reused:\n%s", st, name, log)
			}
			if n := countOf(projected, name); n != 1 {
				t.Errorf("store %q: line %s projected %d times, want once (the base run)", st, name, n)
			}
			sameLineFolder(t, filepath.Join(out, name), filepath.Join(out, "sensitivities", "pul", name),
				"pul: not applied to "+name)
		}
	}
}

// countOf is how many times s is in list.
func countOf(list []string, s string) int {
	n := 0
	for _, x := range list {
		if x == s {
			n++
		}
	}
	return n
}

// sameLineFolder fails unless the sensitivity's folder of a line holds the
// base's files with the same bytes, as on main before VB01_3a, but: its
// load_report.csv, the base's with a sensitivity warning row saying
// notApplied; aggregate_summary.csv, whose basis is the sensitivity's
// (its name ends +<sensitivity>, its files hold the all-lines file); and
// financial_statements.xlsx, which labels that basis.
func sameLineFolder(t *testing.T, base, sens, notApplied string) {
	t.Helper()
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadDir(sens)
	if err != nil {
		t.Fatalf("no sensitivity folder: %v", err)
	}
	if len(got) != len(entries) {
		t.Errorf("%s holds %d files, the base %d", sens, len(got), len(entries))
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		switch e.Name() {
		case "load_report.csv":
		case "financial_statements.xlsx":
			continue
		case "aggregate_summary.csv":
			ignore := []string{"basis_name", "basis_sha256", "basis_sources", "basis_format_version"}
			if x, y := rowsWithout(t, filepath.Join(base, e.Name()), ignore...), rowsWithout(t, filepath.Join(sens, e.Name()), ignore...); !reflect.DeepEqual(x, y) {
				t.Errorf("%s/aggregate_summary.csv differs from the base's beyond its basis", sens)
			}
			continue
		default:
			sameFile(t, filepath.Join(base, e.Name()), filepath.Join(sens, e.Name()))
			continue
		}
		b, s := mustReadFile(t, filepath.Join(base, e.Name())), mustReadFile(t, filepath.Join(sens, e.Name()))
		row := "warning,sensitivity," + notApplied
		if !strings.Contains(s, row) {
			t.Errorf("%s: no row %q:\n%s", sens, row, s)
		}
		var kept []string
		for _, l := range strings.SplitAfter(s, "\n") {
			if !strings.HasPrefix(l, "warning,sensitivity,") {
				kept = append(kept, l)
			}
		}
		if strings.Join(kept, "") != b {
			t.Errorf("%s/load_report.csv is not the base's but for its not-applied rows:\n%s\nbase:\n%s", sens, s, b)
		}
	}
}

// With no store (VB01_11a), the run's in-memory store still dedups by key:
// two sensitivities laying the same values over a line project it once
// between them (engineRuns), and their outputs are as with a disk store.
func TestNoStoreSharedOverlayProjectsOnce(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"all_a.yaml", "all_b.yaml"} {
		os.WriteFile(filepath.Join(dir, f), []byte("format_version: 2\nlapse:\n  scalar: 1.10\npaid_up_lapse:\n  scalar: 1.10\n"), 0o644)
	}
	sens := filepath.Join(dir, "sensitivities.yaml")
	os.WriteFile(sens, []byte("sensitivities:\n  - name: s1\n    all_lines: all_a.yaml\n  - name: s2\n    all_lines: all_b.yaml\n"), 0o644)
	o := sensOptions(t)
	o.Projection, o.Sensitivities, o.LoadReport, o.Workers = withFixtureScenarios(t, absProjection(t, nil)), sens, true, 1
	root := t.TempDir()
	projected, log := storeRun(t, o, filepath.Join(root, "off"), "", false)
	count := map[string]int{}
	for _, l := range projected {
		count[l]++
	}
	twice := 0
	for l, c := range count {
		if c > 2 { // the base run and s1; s2 reuses s1's
			t.Errorf("line %s projected %d times with no store: s2 did not reuse s1's results", l, c)
		}
		if c == 2 {
			twice++
		}
	}
	if twice == 0 {
		t.Errorf("no line projected by s1: %v\n%s", count, log)
	}
	// The reuse is said to be from this run, not from an earlier one.
	if !strings.Contains(log, ": liability cash flows reused from earlier in this run\n") || strings.Contains(log, "reused from an earlier run") {
		t.Errorf("the run log should say the results were reused from earlier in this run:\n%s", log)
	}
	storeRun(t, o, filepath.Join(root, "on"), filepath.Join(root, "store"), true)
	// A second run on the store reuses them from an earlier run.
	if _, warm := storeRun(t, o, filepath.Join(root, "warm"), filepath.Join(root, "store"), true); !strings.Contains(warm, "reused from an earlier run (stored ") {
		t.Errorf("the warm run log should say the results were reused from an earlier run:\n%s", warm)
	}
	sameTree(t, filepath.Join(root, "off", "sensitivities"), filepath.Join(root, "on", "sensitivities"))
}

// run_manifest.yaml's line results carry their LCF key and whether they
// were reused (VB01_11a): a cold run projects every line (reused false), a
// second run on the warm store reuses each under the same key, and
// Manifest.Hashes returns the keys, so retention keeps their entries.
func TestManifestRecordsKeys(t *testing.T) {
	o := storeOptions("../../testdata/golden/inputs", "projection.yaml", "financials.yaml", "")
	root := t.TempDir()
	st := filepath.Join(root, "store")
	read := func(out string) map[string]ManifestResult {
		t.Helper()
		m, err := ReadManifest(out)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]ManifestResult{}
		hashes := m.Hashes()
		for _, r := range m.Results {
			if r.Kind != "lcf" {
				if r.Key != "" || r.Reused {
					t.Errorf("%s: a company result has key %q, reused %v", r.ID, r.Key, r.Reused)
				}
				continue
			}
			if len(r.Key) != 64 {
				t.Errorf("%s: key %q", r.ID, r.Key)
			} else if !slices.Contains(hashes, store.Hash(r.Key)) {
				t.Errorf("%s: Hashes leaves out its key", r.ID)
			}
			got[r.ID] = r
		}
		if len(got) == 0 {
			t.Fatal("no line result")
		}
		return got
	}
	storeRun(t, o, filepath.Join(root, "cold"), st, true)
	cold := read(filepath.Join(root, "cold"))
	for id, r := range cold {
		if r.Reused {
			t.Errorf("cold run: %s reused", id)
		}
	}
	storeRun(t, o, filepath.Join(root, "warm"), st, true)
	for id, r := range read(filepath.Join(root, "warm")) {
		if !r.Reused {
			t.Errorf("warm run: %s not reused", id)
		}
		if r.Key != cold[id].Key {
			t.Errorf("warm run: %s key %s, the cold run's %s", id, r.Key, cold[id].Key)
		}
	}
}
