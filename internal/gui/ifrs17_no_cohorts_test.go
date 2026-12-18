package gui

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/actuarigo/actuarigo/regimes"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// TestIFRS17NoCohortsPage: an IFRS 17 close that forms no cohorts, for
// any cause (a mistake in the grouping's rules, a blank current discount
// curve, with one path or several, no contract in force; the cases of
// reporting/period's TestIFRS17NoCohortsOneLine), shows one line on the
// valuation's page and at the run's end, the close's requirements file's
// one line in the page's words: the blank curve's own sentence where the
// curve is blank (the Results note's line, linked to where it is
// entered), else the close's one sentence (under This run); the run's one
// thing not calculated, said once in its log, and once on the page. A
// close on several stochastic paths forms cohorts (forms): its run ends
// with nothing not calculated, and neither the page nor the log says the
// close formed no cohorts.
func TestIFRS17NoCohortsPage(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	const blankCurve = "Current discount curve is blank, so the contractual service margin and liability for remaining coverage are not calculated."
	for _, c := range []struct {
		name, groups       string
		multiPath, noCurve bool
		emptyInforce       bool
		noMarket, noScope  bool
		// line is the page's one line; inNote: the Results note's (a blank
		// input's, linked to where it is entered), else This run's.
		line   string
		inNote bool
		// forms: the close forms cohorts (no line).
		forms bool
	}{
		{name: "multi-path", multiPath: true, forms: true},
		{name: "from nowhere", groups: "{result: recognition, from: nowhere,", line: compile.IFRS17NoCohortsText},
		{name: "from base", groups: "{result: recognition, from: base,", line: compile.IFRS17NoCohortsText},
		{name: "scenario 5", groups: "{result: recognition, from: recognition, scenario: 5,", line: compile.IFRS17NoCohortsText},
		{name: "blank curve", noCurve: true, line: blankCurve, inNote: true},
		{name: "multi-path, blank curve", multiPath: true, noCurve: true, line: blankCurve, inNote: true},
		{name: "no curves file", noMarket: true, line: "No curves are given for this close, so the contractual service margin and liability for remaining coverage are not calculated.", inNote: true},
		{name: "empty in-force", emptyInforce: true, line: compile.IFRS17NoCohortsText},
		{name: "no contract in scope", noScope: true, line: compile.IFRS17NoCohortsText},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, dir := indexModelServer(t)
			edit := func(name, old, new string) {
				t.Helper()
				path := filepath.Join(dir, name)
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				next := strings.Replace(string(raw), old, new, 1)
				if next == string(raw) {
					t.Fatalf("%s: no %q", name, old)
				}
				if err := os.WriteFile(path, []byte(next), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if c.multiPath {
				if err := os.WriteFile(filepath.Join(dir, "market3.yaml"), []byte("format_version: 1\nvaluation_date: 2026-01-31\ncurves:\n"+
					"  - {name: ifrs_rf, source: synthetic fixture, values: {1m: 0.0300, 1y: 0.0320, 5y: 0.0360, 10y: 0.0400, 20y: 0.0430, 30y: 0.0440}}\n"+
					"shock_sets:\n  ifrs17_stochastic: {file: ../../interest_scenarios_3.yaml}\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				edit("valuations/ifrs17.yaml", "{market: ../../ifrs17/market/2026-01-31.yaml}", "{market: ../market3.yaml}")
			}
			if c.noCurve {
				edit("valuations/ifrs17.yaml", "current_curve: ifrs_rf", "current_curve: ~")
			}
			if c.noMarket {
				edit("valuations/ifrs17.yaml", "at_close:\n  2026-01-31: {market: ../../ifrs17/market/2026-01-31.yaml}\n", "")
			}
			if c.noScope {
				// The block moved to an entity the valuation does not value.
				edit("entities.yaml", "  - {name: co, year_end: 12-31}\n", "  - {name: co, year_end: 12-31}\n  - {name: other, year_end: 12-31}\n")
				edit("blocks.yaml", "entity: co,", "entity: other,")
				edit("segments.yaml", "entity: co,", "entity: other,")
				edit("valuations/ifrs17.yaml", "basis: ifrs17\n", "basis: ifrs17\nentities: [co]\n")
			}
			if c.emptyInforce {
				for _, f := range []string{"fia.csv", "fia_static.csv", "iul.csv"} {
					raw, err := os.ReadFile(filepath.Join(dir, f))
					if err != nil {
						t.Fatal(err)
					}
					header, _, _ := strings.Cut(string(raw), "\n")
					if err := os.WriteFile(filepath.Join(dir, f), []byte(header+"\n"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			if c.groups != "" {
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
						raw = []byte(strings.Replace(string(raw), "{result: recognition, from: recognition,", c.groups, 1))
					}
					swapped[p] = &fstest.MapFile{Data: raw}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				defer regimes.Swap(swapped)()
			}
			end := runValuationOf(t, s, "ifrs17")
			if c.forms {
				page := reportingOK(t, s, "GET", "/api/valuation?name=ifrs17&section=results", nil)
				raw, _ := json.Marshal(page["results"])
				if end.Error != "" || end.DoneNote != "" || strings.Contains(end.Log, compile.IFRS17NoCohortsText) || strings.Contains(string(raw), compile.IFRS17NoCohortsText) {
					t.Errorf("a close that forms cohorts: error %q, done %q, the no-cohorts sentence in the log %v, on the page %v",
						end.Error, end.DoneNote, strings.Contains(end.Log, compile.IFRS17NoCohortsText), strings.Contains(string(raw), compile.IFRS17NoCohortsText))
				}
				return
			}
			if end.Error != "" || end.DoneNote != "with 1 thing not calculated" {
				t.Errorf("the run's end: error %q, done %q", end.Error, end.DoneNote)
			}
			// The run's log says the line once, as the page does, its final
			// period too.
			if n := strings.Count(end.Log, c.line); n != 1 {
				t.Errorf("the run's log says %q %d times:\n%s", c.line, n, end.Log)
			}
			page := reportingOK(t, s, "GET", "/api/valuation?name=ifrs17&section=results", nil)
			raw, _ := json.Marshal(page["results"])
			var results struct {
				Missing []struct {
					Text string `json:"text"`
					Href string `json:"href"`
				} `json:"missing"`
				ThisRun []string `json:"this_run"`
			}
			if err := json.Unmarshal(raw, &results); err != nil {
				t.Fatal(err)
			}
			// The page says the line once: a blank input in the Results
			// note, linked to where it is entered; the close's sentence
			// under This run.
			var said []string
			for _, m := range results.Missing {
				said = append(said, m.Text)
				if m.Href == "" {
					t.Errorf("the note %q links nowhere", m.Text)
				}
			}
			for _, l := range results.ThisRun {
				if strings.Contains(l, "cohort") || strings.Contains(l, "not calculated") || strings.Contains(l, "could not") {
					said = append(said, l)
				}
			}
			if len(said) != 1 || said[0] != c.line {
				t.Fatalf("the page says %q, want the one line %q", said, c.line)
			}
			if c.inNote != (len(results.Missing) == 1) {
				t.Errorf("the line is in the Results note %v, want %v", len(results.Missing) == 1, c.inNote)
			}
		})
	}
}
