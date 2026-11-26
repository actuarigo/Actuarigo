package runner

import (
	"bytes"
	"context"
	"encoding/csv"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// storeRun runs o into out with the LCF store at st (any build may use
// it, unless dirty) and returns the lines projected (each engine run,
// engineRuns: read from no store, whatever the path), sorted, and the run
// log.
func storeRun(t *testing.T, o Options, out, st string, anyBuild bool) (projected []string, log string) {
	t.Helper()
	var b bytes.Buffer
	o.Out, o.Store, o.Log = out, st, &b
	lcfStoreAnyBuild = anyBuild
	var mu sync.Mutex
	engineRan = func(line string) { mu.Lock(); projected = append(projected, line); mu.Unlock() }
	defer func() { lcfStoreAnyBuild, engineRan = false, nil }()
	if err := Run(context.Background(), o); err != nil {
		t.Fatalf("%v\n%s", err, b.String())
	}
	sort.Strings(projected)
	return projected, b.String()
}

// storeOptions are the options of the golden run r (lineResultRuns).
func storeOptions(inputs, projection, financials, sensitivities string) Options {
	in := func(f string) string {
		if f == "" || f == "none" {
			return f
		}
		return filepath.Join(inputs, f)
	}
	return Options{Projection: in(projection), Reserves: in("reserves/reserves.yaml"),
		Nonforfeiture: in("nonforfeiture/preneed_us_snfl.yaml"), Financials: in(financials),
		Sensitivities: in(sensitivities), PolicySummary: true, LoadReport: true, Workers: 1, Batch: 100}
}

// reusedFlag is a manifest result's reused line.
var reusedFlag = regexp.MustCompile(`(?m)^(\s*)reused: (true|false)$`)

// sameTree fails unless the folders a and b hold the same files, at every
// depth, with the same bytes; run_inputs.csv is compared without its
// lcf_reused note rows and run_manifest.yaml without its results' reused
// flags.
func sameTree(t *testing.T, a, b string) {
	t.Helper()
	sameTreeKeys(t, a, b, false)
}

// manifestKey is a manifest result's key line.
var manifestKey = regexp.MustCompile(`(?m)^\s*key: [0-9a-f]{64}\n`)

// sameTreeKeys is sameTree; noKeys also leaves out run_manifest.yaml's
// result keys, for a run with no store against one with a store (a plain
// run with no store keys no result, VB01_11a).
func sameTreeKeys(t *testing.T, a, b string, noKeys bool) {
	t.Helper()
	files := func(root string) map[string][]byte {
		out := map[string][]byte{}
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			if d.Name() == "run_inputs.csv" {
				var keep []string
				for _, l := range strings.SplitAfter(string(data), "\n") {
					if !strings.HasPrefix(l, "lcf_reused,") {
						keep = append(keep, l)
					}
				}
				data = []byte(strings.Join(keep, ""))
			}
			if d.Name() == ManifestFile { // a result's reused flag (VB01_11a)
				data = reusedFlag.ReplaceAll(data, []byte("${1}reused: <flag>"))
				if noKeys {
					data = manifestKey.ReplaceAll(data, nil)
				}
			}
			out[rel] = data
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	fa, fb := files(a), files(b)
	for name, data := range fa {
		other, ok := fb[name]
		switch {
		case !ok:
			t.Errorf("%s only in %s", name, a)
		case !bytes.Equal(data, other):
			t.Errorf("%s differs", name)
		}
	}
	for name := range fb {
		if _, ok := fa[name]; !ok {
			t.Errorf("%s only in %s", name, b)
		}
	}
	if len(fa) == 0 {
		t.Errorf("%s: no files", a)
	}
}

// TestLCFStoreHitByteIdentical runs every golden run twice into two
// folders on one store: the second projects no line that the first stored
// and writes the same files, run_inputs.csv included but for its
// lcf_reused notes, one per line reused.
func TestLCFStoreHitByteIdentical(t *testing.T) {
	const inputs = "../../testdata/golden/inputs"
	for _, r := range lineResultRuns {
		t.Run(r.name, func(t *testing.T) {
			o := storeOptions(inputs, r.projection, r.financials, r.sensitivities)
			root := t.TempDir()
			st := filepath.Join(root, "store")
			first, _ := storeRun(t, o, filepath.Join(root, "a"), st, true)
			second, log := storeRun(t, o, filepath.Join(root, "b"), st, true)
			if len(second) != 0 {
				t.Errorf("the second run projected %v", second)
			}
			sameTree(t, filepath.Join(root, "a"), filepath.Join(root, "b"))
			ri, err := os.ReadFile(filepath.Join(root, "b", "run_inputs.csv"))
			if err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(string(ri), "\nlcf_reused,"); n != len(first) {
				t.Errorf("run_inputs.csv notes %d reuses, want %d", n, len(first))
			}
			// Each note: the line in the file column, the key's hash in the
			// sha256 column.
			rows, err := csv.NewReader(bytes.NewReader(ri)).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				if row[0] != "lcf_reused" {
					continue
				}
				if len(row) != 5 || !slices.Contains(first, row[1]) || row[2] != "" || row[3] != "" || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(row[4]) {
					t.Errorf("lcf_reused row %q: want lcf_reused,<line>,,,<key hash>", row)
				}
			}
			if len(first) == 0 {
				// Every line reads the asset pool's earned rate: the solve
				// projects them, never the store (projectStored).
				return
			}
			if !strings.Contains(log, "liability cash flows reused from an earlier run (stored ") {
				t.Errorf("the run log does not say a line was reused:\n%s", log)
			}
		})
	}
}

// The store's misses and hits: a table file used by one line changed
// re-projects that line only; another batch size re-projects every line;
// another worker count re-projects none.
func TestLCFStoreMisses(t *testing.T) {
	root := copyTree(t)
	o := storeOptions(filepath.Join(root, "testdata/golden/inputs"), "projection.yaml", "financials.yaml", "")
	st := filepath.Join(t.TempDir(), "store")
	out := filepath.Join(t.TempDir(), "out")
	all, _ := storeRun(t, o, out, st, true)
	if len(all) < 2 {
		t.Fatalf("the golden run has %d lines through the store", len(all))
	}

	w := o
	w.Workers = 3
	if got, _ := storeRun(t, w, out, st, true); len(got) != 0 {
		t.Errorf("another worker count re-projected %v", got)
	}
	b := o
	b.Batch = 50
	if got, _ := storeRun(t, b, filepath.Join(t.TempDir(), "batch"), st, true); !slices.Equal(got, all) {
		t.Errorf("another batch size re-projected %v, want every line %v", got, all)
	}

	// A table read by one line only.
	sh, lines, err := load(o, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	users := map[string][]string{}
	for _, l := range lines {
		pl, err := prepareLine(l, sh)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range pl.basis.InputFiles {
			if !slices.Contains(users[f.Path], l.Name) {
				users[f.Path] = append(users[f.Path], l.Name)
			}
		}
	}
	var table, line string
	for _, p := range sortedKeys(users) {
		if len(users[p]) == 1 && strings.HasSuffix(p, ".csv") {
			table, line = p, users[p][0]
			break
		}
	}
	if table == "" {
		t.Fatal("no table file read by one line only")
	}
	f, err := os.OpenFile(table, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("\n")
	f.Close()
	if got, _ := storeRun(t, o, out, st, true); !slices.Equal(got, []string{line}) {
		t.Errorf("after changing %s, re-projected %v, want [%s]", table, got, line)
	}

	// The files a line reads beside its basis (VB01_11a): a treaty's YRT
	// rate table and a nonforfeiture basis's mortality table re-project
	// the lines reading them.
	var yrt, nfTable string
	yrtUsers, nfUsers := map[string][]string{}, map[string][]string{}
	for _, l := range lines {
		for _, f := range sh.lineFiles(l.Name) {
			switch {
			case f.role == "table" && f.treaty:
				yrtUsers[f.path] = append(yrtUsers[f.path], l.Name)
			case f.role == "table":
				nfUsers[f.path] = append(nfUsers[f.path], l.Name)
			}
		}
	}
	for _, p := range sortedKeys(yrtUsers) {
		if strings.Contains(filepath.Base(p), "yrt") {
			yrt = p
			break
		}
	}
	if keys := sortedKeys(nfUsers); len(keys) > 0 {
		nfTable = keys[0]
	}
	if yrt == "" || nfTable == "" {
		t.Fatalf("no YRT rate table (%v) or nonforfeiture table (%v) in the golden run", yrtUsers, nfUsers)
	}
	for _, c := range []struct {
		what, path string
		users      []string
	}{{"a YRT rate table", yrt, yrtUsers[yrt]}, {"a nonforfeiture mortality table", nfTable, nfUsers[nfTable]}} {
		f, err := os.OpenFile(c.path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString("\n")
		f.Close()
		want := slices.Clone(c.users)
		slices.Sort(want)
		want = slices.Compact(want)
		if got, _ := storeRun(t, o, out, st, true); !slices.Equal(got, want) {
			t.Errorf("after changing %s (%s), re-projected %v, want %v", c.what, c.path, got, want)
		}
	}

	// A line's allowance_overrides on its treaty (in projection.yaml, VB01_11a
	// QA): other allowances re-project the line; the same again projects none.
	proj, err := os.ReadFile(o.Projection)
	if err != nil {
		t.Fatal(err)
	}
	overrides := func(rates string) {
		t.Helper()
		body := strings.Replace(string(proj), "    reinsurance: reinsurance_preneed.yaml\n",
			"    reinsurance:\n      - file: reinsurance_preneed.yaml\n        allowance_overrides:\n          coins_mp5_50: "+rates+"\n", 1)
		if body == string(proj) {
			t.Fatal("the golden preneed line names no reinsurance_preneed.yaml")
		}
		if err := os.WriteFile(o.Projection, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	overrides("[0.60, 0.10]")
	if got, _ := storeRun(t, o, out, st, true); !slices.Contains(got, "preneed") {
		t.Fatalf("adding allowance_overrides re-projected %v, want preneed among them", got)
	}
	if got, _ := storeRun(t, o, out, st, true); len(got) != 0 {
		t.Errorf("the same allowance_overrides re-projected %v", got)
	}
	overrides("[0.95, 0.50]")
	if got, _ := storeRun(t, o, out, st, true); !slices.Equal(got, []string{"preneed"}) {
		t.Errorf("changing allowance_overrides re-projected %v, want [preneed]", got)
	}
}

// A blocks.yaml that moves a line to another block (VB01_11a): the
// in-force reader keeps the rows of the line's block (SetBlock), so the
// line moved is projected again; the same structure again projects none.
func TestLCFStoreMissesBlock(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	line := func(name, product, inforce, basis string) string {
		return "  - name: " + name + "\n    product: " + product + "\n    inforce: " + filepath.Join(td, inforce) +
			"\n    inforce_layout: " + filepath.Join(td, "inforce", "actuarigo_standard.yaml") + "\n    assumptions: " + filepath.Join(td, basis) + "\n"
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		line("preneed", "preneed", "modelpoints.csv", "liability_assumptions.yaml") +
		line("whole_life", "whole_life", "modelpoints_wl.csv", "liability_assumptions_wl.yaml") +
		"structure: {entities: entities.yaml, blocks: blocks.yaml}\n"
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("projection.yaml", body)
	write("entities.yaml", "format_version: 1\nentities:\n  - {name: re_bm}\n")
	blocks := func(wl string) {
		write("blocks.yaml", "format_version: 1\nblocks:\n"+
			"  - {name: trad, entity: re_bm, fungibility: pooled, lines: [preneed"+map[bool]string{true: ", whole_life", false: ""}[wl == "trad"]+"]}\n"+
			"  - {name: wl, entity: re_bm, fungibility: standalone, lines: ["+map[bool]string{true: "whole_life", false: ""}[wl == "wl"]+"]}\n")
	}
	verifyInputs = false // run_inputs.csv does not record the structure files
	defer func() { verifyInputs = true }()
	o := Options{Projection: filepath.Join(dir, "projection.yaml"), Reserves: filepath.Join(td, "reserves/reserves.yaml"),
		Nonforfeiture: "none", Financials: "none", Workers: 1, Batch: 100}
	st, out := filepath.Join(dir, "store"), filepath.Join(dir, "out")
	blocks("wl")
	if got, _ := storeRun(t, o, out, st, true); !slices.Contains(got, "whole_life") {
		t.Fatalf("the first run projected %v", got)
	}
	if got, _ := storeRun(t, o, out, st, true); len(got) != 0 {
		t.Errorf("the same structure re-projected %v", got)
	}
	blocks("trad")
	if got, _ := storeRun(t, o, out, st, true); !slices.Contains(got, "whole_life") {
		t.Errorf("moving whole_life to block trad re-projected %v, want whole_life among them", got)
	}
	// Without structure, no block item: the key is as before VB01_11a.
	k, _ := lcfKeyOf(t, copyTree(t), "preneed", nil, 0)
	if strings.Contains(k.String(), "\nblock ") {
		t.Errorf("a model without structure lists a block:\n%s", k)
	}
}

func sortedKeys(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// A corrupted entry is a miss with a log line, never an error: the line is
// projected and stored again, and its outputs are as before.
func TestLCFStoreCorruptedEntry(t *testing.T) {
	o := storeOptions("../../testdata/golden/inputs", "projection.yaml", "financials.yaml", "")
	root := t.TempDir()
	st := filepath.Join(root, "store")
	storeRun(t, o, filepath.Join(root, "a"), st, true)
	var entry string
	filepath.WalkDir(filepath.Join(st, "lcf"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && entry == "" && strings.HasSuffix(p, ".gob.gz") {
			entry = p
		}
		return err
	})
	if entry == "" {
		t.Fatal("no entry stored")
	}
	data, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)/2] ^= 0xff
	if err := os.WriteFile(entry, data, 0o644); err != nil {
		t.Fatal(err)
	}
	got, log := storeRun(t, o, filepath.Join(root, "b"), st, true)
	if len(got) != 1 {
		t.Errorf("after corrupting one entry, re-projected %v, want one line", got)
	}
	if !strings.Contains(log, "could not be read") {
		t.Errorf("the run log does not say the entry could not be read:\n%s", log)
	}
	sameTree(t, filepath.Join(root, "a"), filepath.Join(root, "b"))
	if got, _ := storeRun(t, o, filepath.Join(root, "c"), st, true); len(got) != 0 {
		t.Errorf("the entry was not stored again: re-projected %v", got)
	}
}

// A build whose results could not be reproduced (the test binary records
// no VCS revision) writes nothing under the store and says so once, in the
// sentence for a build with no version stamp.
func TestLCFStoreDirtyBuild(t *testing.T) {
	o := storeOptions("../../testdata/golden/inputs", "projection.yaml", "financials.yaml", "")
	root := t.TempDir()
	st := filepath.Join(root, "store")
	_, log := storeRun(t, o, filepath.Join(root, "a"), st, false)
	if n := strings.Count(log, lcfNoStampBuild); n != 1 {
		t.Errorf("the run log says %d times that the store is off:\n%s", n, log)
	}
	if _, err := os.Stat(st); !os.IsNotExist(err) {
		t.Errorf("the store folder was written: %v", err)
	}
}

// Each kind of build has its own sentence: none for a clean revision.
func TestStoreOffSentence(t *testing.T) {
	for _, c := range []struct{ revision, want string }{
		{"", lcfNoStampBuild},
		{"+modified", lcfNoStampBuild},
		{"0123abcd+modified", lcfDirtyBuild},
		{"0123abcd", ""},
	} {
		if got := storeOffFor(c.revision); got != c.want {
			t.Errorf("revision %q: %q, want %q", c.revision, got, c.want)
		}
	}
}

// Entries from another build (their header) are not read; the run log says
// once that the store was built by an earlier version.
func TestLCFStoreEarlierVersion(t *testing.T) {
	o := storeOptions("../../testdata/golden/inputs", "projection.yaml", "financials.yaml", "")
	root := t.TempDir()
	st := filepath.Join(root, "store")
	all, _ := storeRun(t, o, filepath.Join(root, "a"), st, true)
	// Each entry moved to another key, with another build's header: what
	// an earlier version left.
	filepath.WalkDir(filepath.Join(st, "lcf"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(p, ".gob.gz") {
			return err
		}
		data, _ := os.ReadFile(p)
		data = append([]byte(lcfFormat+" engine=v0.0.1 revision=0123"), data[len(lcfHeader()):]...)
		os.Remove(p)
		return os.WriteFile(filepath.Join(filepath.Dir(p), strings.Repeat("0", 60)+filepath.Base(p)[60:]), data, 0o644)
	})
	got, log := storeRun(t, o, filepath.Join(root, "b"), st, true)
	if !slices.Equal(got, all) {
		t.Errorf("re-projected %v, want every line %v", got, all)
	}
	if n := strings.Count(log, lcfEarlierBuild); n != 1 {
		t.Errorf("the run log says %d times the store is an earlier version's:\n%s", n, log)
	}
	if _, log := storeRun(t, o, filepath.Join(root, "c"), st, true); strings.Contains(log, lcfEarlierBuild) {
		t.Errorf("the store holds this build's entries, and the log still says it is an earlier version's")
	}
}

// In a run of several scenarios, a line that reads no scenario is
// projected once, with or without a store; with one, a second run projects
// none of them.
func TestLCFStoreScenarios(t *testing.T) {
	o := storeOptions("../../testdata/golden/inputs", "projection.yaml", "financials.yaml", "")
	o.Scenarios = "1-2"
	count := func(st string) map[string]int {
		written := map[string]int{}
		lineWritten = func(pl *preparedLine, o Options, sh shared, dir string, lr *lineResult) error {
			written[pl.line.Name]++
			return nil
		}
		defer func() { lineWritten = nil }()
		storeRun(t, o, filepath.Join(t.TempDir(), "out"), st, true)
		return written
	}
	st := filepath.Join(t.TempDir(), "store")
	for _, s := range []string{"", st} {
		written := count(s)
		fixed := 0
		for name, n := range written {
			sh, lines, err := load(o, newRunInputs())
			if err != nil {
				t.Fatal(err)
			}
			for _, l := range lines {
				if l.Name != name {
					continue
				}
				pl, err := prepareLine(l, sh)
				if err != nil {
					t.Fatal(err)
				}
				if !readsScenarios(pl) {
					fixed++
					if n != 1 {
						t.Errorf("store %q: line %s reads no scenario and was projected %d times", s, name, n)
					}
				}
			}
		}
		if fixed == 0 {
			t.Fatalf("store %q: no line reading no scenario", s)
		}
	}
	got, _ := storeRun(t, o, filepath.Join(t.TempDir(), "again"), st, true)
	if len(got) != 0 {
		t.Errorf("the second run on the store projected %v", got)
	}
}

// load_report.csv's groups warning depends on the run's workers, which the
// key leaves out: a line written from a result stored by a run of one
// worker says what a projection by a run of several says.
func TestLCFStoreGroupsWarningWorkers(t *testing.T) {
	// With batch 1, a line of G ≥ 3 groups holds G + 2 aggregates with one
	// worker and more with several: a limit of 2(G + 2) warns only then.
	groupsLimitForTest = func(groups int) int { return 2 * (groups + 2) }
	defer func() { groupsLimitForTest = nil }()
	o := storeOptions("../../testdata/golden/inputs", "projection.yaml", "financials.yaml", "")
	o.Batch = 1
	root := t.TempDir()
	st := filepath.Join(root, "store")
	one, many := o, o
	one.Workers, many.Workers = 1, 8
	storeRun(t, one, filepath.Join(root, "one"), st, true)
	if got, _ := storeRun(t, many, filepath.Join(root, "hit"), st, true); len(got) != 0 {
		t.Fatalf("the run of several workers projected %v", got)
	}
	storeRun(t, many, filepath.Join(root, "projected"), "", true)

	reports, _ := filepath.Glob(filepath.Join(root, "projected", "*", "load_report.csv"))
	if len(reports) == 0 {
		t.Fatal("no load_report.csv written")
	}
	warned := 0
	for _, p := range reports {
		rel, _ := filepath.Rel(filepath.Join(root, "projected"), p)
		want, _ := os.ReadFile(p)
		got, err := os.ReadFile(filepath.Join(root, "hit", rel))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s from the store differs from the projection's:\n%s\nvs\n%s", rel, got, want)
		}
		if bytes.Contains(want, []byte("warning,groups,")) {
			warned++
			if before, _ := os.ReadFile(filepath.Join(root, "one", rel)); bytes.Contains(before, []byte("warning,groups,")) {
				t.Errorf("%s: one worker warns too, so the test does not reach the threshold", rel)
			}
		}
	}
	if warned == 0 {
		t.Fatal("no line's load report warns of its groups: the test does not reach the threshold")
	}
}

// logWarnings are the run log's warning and horizon lines, in order.
func logWarnings(log string) []string {
	var out []string
	for _, l := range strings.Split(log, "\n") {
		if strings.HasPrefix(l, "warning ") || strings.HasPrefix(l, "horizon ") {
			out = append(out, l)
		}
	}
	return out
}

// A line written from the store prints the warnings its projection prints:
// its header's (deprecated keys), those on the records as read and those
// worked out from its results (the horizon, clamped rates, ...).
func TestLCFStoreHitWarnings(t *testing.T) {
	const inputs = "../../testdata/golden/inputs"
	total := 0
	for _, r := range lineResultRuns {
		t.Run(r.name, func(t *testing.T) {
			o := storeOptions(inputs, r.projection, r.financials, r.sensitivities)
			root := t.TempDir()
			st := filepath.Join(root, "store")
			_, projected := storeRun(t, o, filepath.Join(root, "a"), st, true)
			_, reused := storeRun(t, o, filepath.Join(root, "b"), st, true)
			want, got := logWarnings(projected), logWarnings(reused)
			if !slices.Equal(got, want) {
				t.Errorf("warnings with a hit:\n%s\nwithout:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
			total += len(want)

		})
	}
	if total == 0 {
		t.Error("no golden run prints a warning: the test checks nothing")
	}
}

// The key's inputs are hashed, never located: the same inputs in two
// folders give the same keys, and a run on one copy reuses what a run on
// the other stored.
func TestLCFStoreLocationIndependent(t *testing.T) {
	a, b := copyTree(t), copyTree(t)
	for _, line := range []string{"preneed", "fda"} {
		ka, _ := lcfKeyOf(t, a, line, nil, 0)
		kb, _ := lcfKeyOf(t, b, line, nil, 0)
		if ka.Hash() != kb.Hash() {
			t.Errorf("%s: the key moved with the inputs' folder:\n%s\nvs\n%s", line, ka, kb)
		}
	}
	st := filepath.Join(t.TempDir(), "store")
	oa := storeOptions(filepath.Join(a, "testdata/golden/inputs"), "projection.yaml", "financials.yaml", "")
	ob := storeOptions(filepath.Join(b, "testdata/golden/inputs"), "projection.yaml", "financials.yaml", "")
	if all, _ := storeRun(t, oa, filepath.Join(t.TempDir(), "a"), st, true); len(all) == 0 {
		t.Fatal("the first run stored no line")
	}
	if got, _ := storeRun(t, ob, filepath.Join(t.TempDir(), "b"), st, true); len(got) != 0 {
		t.Errorf("the run on the other copy re-projected %v", got)
	}
}

// A run asking for monthly detail (-detail) neither reads nor writes the
// store: every line is projected, and nothing is stored. Its manifest's
// line results carry the keys a run without detail records, not reused
// (VB01_13a).
func TestLCFStoreDetail(t *testing.T) {
	o := storeOptions("../../testdata/golden/inputs", "projection.yaml", "financials.yaml", "")
	root := t.TempDir()
	st := filepath.Join(root, "store")
	entries := func() int {
		n := 0
		filepath.WalkDir(st, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				n++
			}
			return nil
		})
		return n
	}
	d := o
	d.Detail = "all"
	written := func(o Options, out string) (int, string) {
		n := 0
		lineWritten = func(*preparedLine, Options, shared, string, *lineResult) error { n++; return nil }
		defer func() { lineWritten = nil }()
		_, log := storeRun(t, o, out, st, true)
		return n, log
	}
	if n, _ := written(d, filepath.Join(root, "detail")); n == 0 {
		t.Fatal("the detail run projected no line")
	}
	if n := entries(); n != 0 {
		t.Errorf("the detail run wrote %d files under the store", n)
	}
	all, _ := written(o, filepath.Join(root, "stored"))
	before := entries()
	if before == 0 {
		t.Fatal("the run without detail stored nothing")
	}
	n, log := written(d, filepath.Join(root, "detail2"))
	if n != all {
		t.Errorf("the detail run on a full store projected %d lines, want %d", n, all)
	}
	if strings.Contains(log, "reused from") {
		t.Errorf("the detail run read the store:\n%s", log)
	}
	if after := entries(); after != before {
		t.Errorf("the detail run changed the store: %d files, was %d", after, before)
	}
	keys := func(dir string) map[string]ManifestResult {
		m, err := ReadManifest(dir)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]ManifestResult{}
		for _, r := range m.Results {
			if r.Kind == "lcf" {
				out[r.ID] = r
			}
		}
		return out
	}
	stored, detail := keys(filepath.Join(root, "stored")), keys(filepath.Join(root, "detail"))
	if len(stored) == 0 || len(detail) != len(stored) {
		t.Fatalf("line results: detail %d, stored %d", len(detail), len(stored))
	}
	for id, r := range stored {
		d := detail[id]
		if r.Key == "" || d.Key != r.Key || d.Reused {
			t.Errorf("%s: detail run key %q reused %v, the run without detail's %q", id, d.Key, d.Reused, r.Key)
		}
	}
}

// A run with no store keeps the in-memory store only when it can repeat a
// key (runRepeatsKeys, VB01_11a QA): with sensitivities, or more than one
// scenario. A plain run has none (sh.lcf nil), and its run_manifest.yaml
// keys no result.
func TestNoStorePlainRun(t *testing.T) {
	var set projection.Settings // names no scenarios
	for _, c := range []struct {
		name string
		o    Options
		want bool
	}{
		{"plain", Options{}, false},
		{"sensitivities", Options{Sensitivities: "sensitivities.yaml"}, true},
		{"sensitivities none", Options{Sensitivities: "none"}, false},
		{"scenarios all", Options{Scenarios: "all"}, true},
		{"scenarios 1-3", Options{Scenarios: "1-3"}, true},
		{"one scenario", Options{Scenarios: "2"}, false},
	} {
		if got := runRepeatsKeys(c.o, set); got != c.want {
			t.Errorf("%s: runRepeatsKeys %v, want %v", c.name, got, c.want)
		}
	}

	o := storeOptions("../../testdata/golden/inputs", "projection.yaml", "financials.yaml", "")
	o.Log = io.Discard
	sh, _, err := load(o, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	if s, err := openLCFStore("", o.Log, runRepeatsKeys(o, sh.settings)); err != nil || s != nil {
		t.Errorf("a plain run with no store has a store (%v, %v)", s, err)
	}
	if s, _ := openLCFStore("", o.Log, true); s == nil || s.disk != nil {
		t.Error("a run with no store that can repeat a key has no in-memory store")
	}
	out := filepath.Join(t.TempDir(), "out")
	storeRun(t, o, out, "", false)
	if m := mustReadFile(t, filepath.Join(out, ManifestFile)); manifestKey.MatchString(m) {
		t.Errorf("a plain run with no store keys its results:\n%s", m)
	}
}
