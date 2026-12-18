package period

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/actuarigo/actuarigo/regimes"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// indexFixture is testdata/reporting/index_scenarios in a temporary tree
// (testdata, the curves files it reads and tables linked; the fixture
// copied, so a test may change it): one indexed annuity (fia), one annuity
// crediting from returns by policy year only (fia_static) and one indexed
// universal life (iul), valued by three valuations (ifrs17, ebs, us_stat);
// the model's own file names model_index.yaml. Its folder.
func indexFixture(t *testing.T) string {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	link := func(from, to string) {
		if err := os.Symlink(from, to); err != nil {
			t.Fatal(err)
		}
	}
	link(filepath.Join(repo, "tables"), filepath.Join(root, "tables"))
	entries, err := os.ReadDir(filepath.Join(repo, "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "testdata", "reporting"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "reporting" {
			link(filepath.Join(repo, "testdata", e.Name()), filepath.Join(root, "testdata", e.Name()))
		}
	}
	for _, d := range []string{"ebs", "ifrs17"} {
		link(filepath.Join(repo, "testdata", "reporting", d), filepath.Join(root, "testdata", "reporting", d))
	}
	dir := filepath.Join(root, "testdata", "reporting", "index_scenarios")
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(repo, "testdata", "reporting", "index_scenarios"))); err != nil {
		t.Fatal(err)
	}
	return dir
}

// chooseIndex names the index scenario set file (a file of the fixture;
// "" leaves the row blank) on valuation's 2026-01-31 close, as its
// Scenarios and rates page saves it.
func chooseIndex(t *testing.T, dir, valuation, file string) {
	t.Helper()
	if file == "" {
		return
	}
	path := filepath.Join(dir, "valuations", valuation+".yaml")
	raw := readText(t, path)
	if strings.Contains(raw, "at_close:") {
		raw = strings.Replace(raw, "  2026-01-31: {", "  2026-01-31: {index_scenarios: ../"+file+", ", 1)
	} else {
		raw += "at_close:\n  2026-01-31: {index_scenarios: ../" + file + "}\n"
	}
	write(t, path, raw)
}

// indexClose is valuation's 2026-01-31 close of the fixture at dir, run:
// the close and its run, or the error that stopped it.
func indexClose(t *testing.T, dir, valuation string) (*Period, *RunResult, error) {
	t.Helper()
	model := Model{Projection: filepath.Join(dir, "projection.yaml"), Nonforfeiture: "none", Financials: "none"}
	settings, err := compile.ModelSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(settings, valuation)
	if err != nil {
		t.Fatal(err)
	}
	f := open(t, setup, model)
	p, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	return p, res, err
}

var digestLine = regexp.MustCompile(`^line (\S+) scenario \d+: result digest sha256 ([0-9a-f]+)$`)

// lineDigests are the close's projected lines' result digests, by line:
// each digest its runs give (an IFRS 17 cohort's run each).
func lineDigests(t *testing.T, p *Period) map[string][]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(p.Dir, ResultsFolder, "lcf__*.scalars.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, f := range files {
		for _, l := range strings.Split(readText(t, f), "\n") {
			l = strings.Trim(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "- ")), `"`)
			if m := digestLine.FindStringSubmatch(l); m != nil && !slices.Contains(out[m[1]], m[2]) {
				out[m[1]] = append(out[m[1]], m[2])
			}
		}
	}
	for k := range out {
		slices.Sort(out[k])
	}
	return out
}

// TestValuationIndexByBasis: on each basis, a close's indexed products
// credit from the index scenario set its valuation names, never from the
// model's own file (owner, 2026-12-13). The model's file names
// model_index.yaml throughout, and a close never reads or keeps it.
//   - blank: a flat index, as a close naming a set of constant levels
//     (index_flat), so not the model's;
//   - named (index_up): not flat;
//   - named without an index a strategy names (index_sp_only, no NDX):
//     those strategies flat, said once in the close's notes;
//   - the model's file naming another set (index_up) and the valuation
//     index_flat: flat.
//
// The annuity crediting from returns by policy year (fia_static) is the
// same whatever is named. TestValuationIndexCredits (internal/runner)
// shows each named set credits as a projection run on it.
func TestValuationIndexByBasis(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	for _, basis := range []string{"ifrs17", "ebs", "us_stat"} {
		t.Run(basis, func(t *testing.T) {
			run := func(chosen string, edit func(dir string)) (*Period, map[string][]string) {
				t.Helper()
				dir := indexFixture(t)
				if edit != nil {
					edit(dir)
				}
				chooseIndex(t, dir, basis, chosen)
				p, res, err := indexClose(t, dir, basis)
				if err != nil {
					t.Fatalf("naming %q: %v", chosen, err)
				}
				if len(res.Failed) > 0 {
					t.Fatalf("naming %q: failed %q", chosen, res.Failed)
				}
				if in := readText(t, filepath.Join(p.Dir, "inputs.csv")); strings.Contains(in, "model_index") {
					t.Errorf("naming %q: the close keeps the model's own index file:\n%s", chosen, in)
				}
				return p, lineDigests(t, p)
			}
			_, blank := run("", nil)
			if len(blank["fia"]) == 0 || len(blank["iul"]) == 0 {
				t.Fatalf("the close projects no indexed product: %v", blank)
			}
			_, flat := run("index_flat.yaml", nil)
			_, up := run("index_up.yaml", nil)
			sp, spOnly := run("index_sp_only.yaml", nil)
			_, otherModel := run("index_flat.yaml", func(dir string) {
				path := filepath.Join(dir, "projection.yaml")
				write(t, path, strings.Replace(readText(t, path), "index: model_index.yaml", "index: index_up.yaml", 1))
			})
			for _, line := range []string{"fia", "iul"} {
				if !slices.Equal(blank[line], flat[line]) {
					t.Errorf("%s: blank credits %v, not as the flat set %v", line, blank[line], flat[line])
				}
				if slices.Equal(blank[line], up[line]) {
					t.Errorf("%s: naming index_up credits as blank", line)
				}
				if !slices.Equal(otherModel[line], flat[line]) {
					t.Errorf("%s: with the model's file naming index_up, the valuation's index_flat is not what is credited", line)
				}
			}
			if slices.Equal(spOnly["fia"], up["fia"]) || slices.Equal(spOnly["fia"], blank["fia"]) {
				t.Errorf("fia naming index_sp_only: its NDX strategy should run flat and its SP500 ones not")
			}
			if b, u := blank["fia_static"], up["fia_static"]; !slices.Equal(b, u) {
				t.Errorf("fia_static (returns by policy year) moved with the set named: %v, %v", b, u)
			}
			want := compile.IndexMissingText("index_sp_only", []string{"NDX"})
			if n := strings.Count(strings.Join(ifrs17Requirements(t, sp).Information, "\n"), want); n != 1 {
				t.Errorf("the close says %q %d times, want once", want, n)
			}
		})
	}
}

// TestValuationIndexPathsStop: a named set whose paths do not match the
// close's scenarios stops the close before it runs, in plain words naming
// the set (owner, 2026-12-13): the EBS close runs on the model's one
// interest path, the set named has three.
func TestValuationIndexPathsStop(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	for _, basis := range []string{"ifrs17", "ebs", "us_stat"} {
		dir := indexFixture(t)
		chooseIndex(t, dir, basis, "index_three.yaml")
		_, _, err := indexClose(t, dir, basis)
		if want := compile.IndexPathsText("index_three", 3, 1); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want the stop %q", basis, err, want)
		}
	}
}

// TestNoValuationReadsModelIndex: no valuation basis, present or new, reads
// the index scenarios the model's own file names (owner, 2026-12-13):
// every built-in basis (regimes.Names, so a new one is covered as it is
// added) closes the fixture, whose model names model_index.yaml, with that
// file's levels unreadable; a basis whose runs, setup or snapshot read
// the model's index file stops on it. None keeps it in its inputs, and an
// indexed product's credits are those of a flat index.
func TestNoValuationReadsModelIndex(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	for _, basis := range regimes.Names() {
		t.Run(basis, func(t *testing.T) {
			dir := indexFixture(t)
			write(t, filepath.Join(dir, "model_index.csv"), "not,an,index,file\n")
			if _, err := os.Stat(filepath.Join(dir, "valuations", basis+".yaml")); err != nil {
				// A basis the fixture names no valuation of: one with
				// nothing given beside it.
				write(t, filepath.Join(dir, "valuations", basis+".yaml"), "format_version: 1\nbasis: "+basis+"\nhorizon_years: 15\ncloses: closes/"+basis+"\n")
				path := filepath.Join(dir, "projection.yaml")
				write(t, path, strings.Replace(readText(t, path), "valuations:\n", "valuations:\n  - {name: "+basis+", file: valuations/"+basis+".yaml}\n", 1))
			}
			p, res, err := indexClose(t, dir, basis)
			if err != nil {
				t.Fatalf("the close reads the model's own index file: %v", err)
			}
			if len(res.Failed) > 0 {
				t.Fatalf("failed %q", res.Failed)
			}
			if in := readText(t, filepath.Join(p.Dir, "inputs.csv")); strings.Contains(in, "model_index") {
				t.Errorf("the close keeps the model's own index file:\n%s", in)
			}
		})
	}
}

// TestValuationIndexPathsNotRead: a named set whose paths are not the
// close's stops nothing when no product the close values credits from an
// index on the scenarios (owner, 2026-12-14): the set is not read. The
// fixture's annuity crediting from returns by policy year alone, with
// index_three (three paths, the close's scenarios one) named on each
// basis: the close runs and credits as with the row blank.
func TestValuationIndexPathsNotRead(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	staticOnly := func(dir string) {
		path := filepath.Join(dir, "projection.yaml")
		raw := readText(t, path)
		head, _, _ := strings.Cut(raw, "lines_of_business:\n")
		write(t, path, head+"lines_of_business:\n  - {name: fia_static, product: fia, inforce: fia_static.csv, inforce_layout: ../../inforce/actuarigo_fia.yaml, assumptions: fia_static.yaml}\n")
		write(t, filepath.Join(dir, "blocks.yaml"), "format_version: 1\nblocks:\n  - {name: blk, entity: co, fungibility: pooled, lines: [fia_static]}\n")
	}
	for _, basis := range []string{"ifrs17", "ebs", "us_stat"} {
		digests := map[string]map[string][]string{}
		for _, chosen := range []string{"", "index_three.yaml"} {
			dir := indexFixture(t)
			staticOnly(dir)
			chooseIndex(t, dir, basis, chosen)
			p, res, err := indexClose(t, dir, basis)
			if err != nil {
				t.Fatalf("%s naming %q: %v", basis, chosen, err)
			}
			if len(res.Failed) > 0 {
				t.Fatalf("%s naming %q: failed %q", basis, chosen, res.Failed)
			}
			digests[chosen] = lineDigests(t, p)
		}
		if !reflect.DeepEqual(digests[""], digests["index_three.yaml"]) {
			t.Errorf("%s: naming index_three credits %v, not as blank %v", basis, digests["index_three.yaml"], digests[""])
		}
	}
}

// ifrs17NoCohortsCases are IFRS 17 closes of the index fixture that form
// no cohorts, each for its own cause (owner, 2026-12-14): set prepares
// the fixture's copy (dir) and returns the program's files swapped for the
// case, if it swaps them (regimes.Swap); blank is the valuation's input
// the case leaves blank ("" for none).
var ifrs17NoCohortsCases = []struct {
	name, groups, blank string
	multiPath, noCurve  bool
	emptyInforce        bool
	noMarket, noScope   bool
	// line is the one line, after "ifrs17: ".
	line string
}{
	{name: "from nowhere", groups: "{result: recognition, from: nowhere,", line: compile.IFRS17NoCohortsText},
	{name: "from base", groups: "{result: recognition, from: base,", line: compile.IFRS17NoCohortsText},
	{name: "scenario 5", groups: "{result: recognition, from: recognition, scenario: 5,", line: compile.IFRS17NoCohortsText},
	{name: "blank curve", noCurve: true, blank: "current_curve", line: ifrs17BlankCurveLine},
	{name: "multi-path, blank curve", multiPath: true, noCurve: true, blank: "current_curve", line: ifrs17BlankCurveLine},
	{name: "no curves file", noMarket: true, line: "No curves are given for this close, so the contractual service margin and liability for remaining coverage are not calculated."},
	{name: "empty in-force", emptyInforce: true, line: compile.IFRS17NoCohortsText},
	{name: "no contract in scope", noScope: true, line: compile.IFRS17NoCohortsText},
}

// ifrs17BlankCurveLine is the blank current discount curve's sentence, as
// the page says it.
const ifrs17BlankCurveLine = "Current discount curve is blank, so the contractual service margin and liability for remaining coverage are not calculated."

// engineWords are what the one line never holds: a step list, a key
// (underscore-joined) or a node's id, an engine lead.
var engineWords = regexp.MustCompile(`\(\w+,|\(\w+\)$|\w_\w|ifrs17/|not computed`)

// ifrs17NoCohortsFixture is the index fixture changed for the case, and
// the program's files swapped for it (restore puts them back).
func ifrs17NoCohortsFixture(t *testing.T, groups string, multiPath, noCurve, emptyInforce, noMarket, noScope bool) (dir string, restore func()) {
	t.Helper()
	dir = indexFixture(t)
	path := filepath.Join(dir, "valuations", "ifrs17.yaml")
	if noMarket {
		write(t, path, strings.Replace(readText(t, path), "at_close:\n  2026-01-31: {market: ../../ifrs17/market/2026-01-31.yaml}\n", "", 1))
	}
	if noScope {
		// The block moved to an entity the valuation does not value: its
		// own entity holds no contract.
		write(t, filepath.Join(dir, "entities.yaml"), "format_version: 1\nentities:\n  - {name: co, year_end: 12-31}\n  - {name: other, year_end: 12-31}\n")
		write(t, filepath.Join(dir, "blocks.yaml"), strings.Replace(readText(t, filepath.Join(dir, "blocks.yaml")), "entity: co,", "entity: other,", 1))
		write(t, path, strings.Replace(readText(t, path), "basis: ifrs17\n", "basis: ifrs17\nentities: [co]\n", 1))
	}
	if multiPath {
		write(t, filepath.Join(dir, "market3.yaml"), "format_version: 1\nvaluation_date: 2026-01-31\ncurves:\n"+
			"  - {name: ifrs_rf, source: synthetic fixture, values: {1m: 0.0300, 1y: 0.0320, 5y: 0.0360, 10y: 0.0400, 20y: 0.0430, 30y: 0.0440}}\n"+
			"shock_sets:\n  ifrs17_stochastic: {file: ../../interest_scenarios_3.yaml}\n")
		write(t, path, strings.Replace(readText(t, path), "{market: ../../ifrs17/market/2026-01-31.yaml}", "{market: ../market3.yaml}", 1))
	}
	if noCurve {
		write(t, path, strings.Replace(readText(t, path), "current_curve: ifrs_rf", "current_curve: ~", 1))
	}
	if emptyInforce {
		for _, f := range []string{"fia.csv", "fia_static.csv", "iul.csv"} {
			header, _, _ := strings.Cut(readText(t, filepath.Join(dir, f)), "\n")
			write(t, filepath.Join(dir, f), header+"\n")
		}
	}
	restore = func() {}
	if groups != "" {
		repo, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		swapped := fstest.MapFS{}
		root := filepath.Join(repo, "regimes")
		if err := fs.WalkDir(os.DirFS(root), ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			raw, err := os.ReadFile(filepath.Join(root, p))
			if err != nil {
				return err
			}
			if p == "ifrs17/groups.yaml" {
				next := strings.Replace(string(raw), "{result: recognition, from: recognition,", groups, 1)
				if next == string(raw) {
					t.Fatal("groups.yaml no longer reads recognition from recognition")
				}
				raw = []byte(next)
			}
			swapped[p] = &fstest.MapFile{Data: raw}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		restore = regimes.Swap(swapped)
	}
	return dir, restore
}

// TestIFRS17NoCohortsOneLine: an IFRS 17 close that forms no cohorts, for
// any cause (ifrs17NoCohortsCases: a mistake in the grouping's rules, a
// blank curve, with one path or several, no contract in force), ends in one
// line on its open and failed lists (requirements.yaml, the run's
// result), never a step's engine words, a "run: not computed" lead or a
// node's id, and never said again under information. The line is the
// blank input's own requirement where the case leaves one of the
// valuation's inputs blank, in the page's words, else the close's one
// sentence, IFRS17NoCohortsText; never a step list or a key.
func TestIFRS17NoCohortsOneLine(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	for _, c := range ifrs17NoCohortsCases {
		t.Run(c.name, func(t *testing.T) {
			dir, restore := ifrs17NoCohortsFixture(t, c.groups, c.multiPath, c.noCurve, c.emptyInforce, c.noMarket, c.noScope)
			defer restore()
			p, res, err := indexClose(t, dir, "ifrs17")
			if err != nil {
				t.Fatal(err)
			}
			lines := append(slices.Clone(res.Open), res.Failed...)
			if len(lines) != 1 {
				t.Fatalf("open and failed: %q, want one line", lines)
			}
			line := lines[0]
			if want := "ifrs17: " + c.line; line != want {
				t.Errorf("the line %q, want %q", line, want)
			}
			if m := engineWords.FindString(line); m != "" {
				t.Errorf("the line %q has engine words (%q)", line, m)
			}
			entries, err := p.RequirementEntries()
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if e.Category == "information" && strings.Contains(e.Text, compile.IFRS17NoCohortsText) {
					t.Errorf("said again under information: %q", e.Text)
				}
				if e.Category != "information" && e.Text != line {
					t.Errorf("the file's %s line %q is not the run's %q", e.Category, e.Text, line)
				}
			}
			if c.blank != "" && !slices.ContainsFunc(entries, func(e RequirementEntry) bool {
				return e.Category == "open" && e.Kind == "setting" && e.Ref == c.blank
			}) {
				t.Errorf("the line does not name the blank %s for the page to link to: %+v", c.blank, entries)
			}
		})
	}
}
