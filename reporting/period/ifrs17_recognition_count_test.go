package period

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
)

// K72 (ACT-214): on a close over several scenario paths, the information
// line on the onerous test counts on the scenarios only the contracts it
// projected on each of them. The expected counts here are built apart from
// the compiler: the contracts recognized are the in-force rows issued in
// the close's month (the first close, 2026-01-31: older ones start fresh),
// read from the fixture's files, and a line is projected on the scenarios
// when the close's run graph (_graph.yaml) holds its projection on more
// than one scenario (lcf/<line>/scenario=k), as it ran.

// recognizedByLine are the fixture's (dir) in-force rows issued in
// January 2026, by line (the in-force file's base name).
func recognizedByLine(t *testing.T, dir string) map[string]int {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "inforce", "*.csv"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, path := range files {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := csv.NewReader(f).ReadAll()
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		col := slices.Index(rows[0], "issue_date")
		if col < 0 {
			t.Fatalf("%s: no issue_date", path)
		}
		line := strings.TrimSuffix(filepath.Base(path), ".csv")
		for _, r := range rows[1:] {
			if strings.HasPrefix(r[col], "2026-01-") {
				out[line]++
			}
		}
	}
	return out
}

// graphScenarios are the scenario numbers each line was projected on, from
// the close's run graph as written.
func graphScenarios(t *testing.T, p *Period) map[string][]string {
	t.Helper()
	g, err := DecodeDisplayGraph([]byte(readText(t, filepath.Join(p.Dir, ResultsFolder, DisplayGraphFile))))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`^lcf/([^/]+)/scenario=(\d+)(/|$)`)
	out := map[string][]string{}
	for _, n := range g.Nodes {
		if m := re.FindStringSubmatch(n.ID); m != nil && !slices.Contains(out[m[1]], m[2]) {
			out[m[1]] = append(out[m[1]], m[2])
		}
	}
	return out
}

// moveIssues rewrites the fixture's in-force rows issued in January 2026
// to January 2025 (so they start fresh at the first close), except the
// records keep names.
func moveIssues(t *testing.T, dir string, keep ...string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "inforce", "*.csv"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		lines := strings.SplitAfter(readText(t, path), "\n")
		for i, l := range lines {
			if id, _, _ := strings.Cut(l, ","); i > 0 && !slices.Contains(keep, id) {
				lines[i] = strings.Replace(l, ",2026-01-", ",2025-01-", 1)
			}
		}
		write(t, path, strings.Join(lines, ""))
	}
}

// costLines are a close's information lines on the onerous test.
func costLines(info []string) []string {
	return slices.DeleteFunc(slices.Clone(info), func(s string) bool { return !strings.Contains(s, "projected once more") })
}

func TestIFRS17RecognitionCountK72(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	for _, c := range []struct {
		name  string
		fda   bool     // add the FDA line (F01, reads the scenarios)
		paths int      // 3: writeThree; 1: one path; 0: the model's own
		keep  []string // nil: the fixture's dates; else every January 2026 row but these moved to 2025
		// The independent expectation: contracts recognized, of them on
		// the scenarios, and the scenarios.
		n, onPaths, scen int
		want             string // "" for no line
	}{
		{name: "original 21 on 3 paths", fda: true, paths: 3, n: 21, onPaths: 1, scen: 3,
			want: "IFRS 17: 21 contracts recognized at this close were projected once more to test whether they are onerous: 1 on each of the close's 3 scenarios, and 20 once, as their lines read no scenarios."},
		{name: "mixed, one once", fda: true, paths: 3, keep: []string{"F01", "T05"}, n: 2, onPaths: 1, scen: 3,
			want: "IFRS 17: 2 contracts recognized at this close were projected once more to test whether they are onerous: 1 on each of the close's 3 scenarios, and 1 once, as its line reads no scenarios."},
		{name: "all on the scenarios", fda: true, paths: 3, keep: []string{"F01"}, n: 1, onPaths: 1, scen: 3,
			want: "IFRS 17: 1 contract recognized at this close was projected once more on each of the close's 3 scenarios to test whether it is onerous."},
		{name: "none on the scenarios", paths: 3, n: 20, onPaths: 0, scen: 1,
			want: "IFRS 17: 20 contracts recognized at this close were projected once more to test whether they are onerous."},
		{name: "none on the scenarios, one contract", paths: 3, keep: []string{"W05"}, n: 1, onPaths: 0, scen: 1,
			want: "IFRS 17: 1 contract recognized at this close was projected once more to test whether it is onerous."},
		{name: "none recognized", fda: true, paths: 3, keep: []string{}, n: 0, onPaths: 0, scen: 3},
		{name: "mixed on one path", fda: true, paths: 1, n: 21, onPaths: 0, scen: 1,
			want: "IFRS 17: 21 contracts recognized at this close were projected once more to test whether they are onerous."},
	} {
		t.Run(c.name, func(t *testing.T) {
			model, _, dir := ifrs17Fixture(t, "")
			if c.fda {
				ifrs17AddFDA(t, dir)
			}
			switch c.paths {
			case 3:
				writeThree(t, dir)
			case 1:
				writePaths(t, dir, "one", "1,0,0.03,0.035,0.04\n")
			}
			if c.keep != nil {
				moveIssues(t, dir, c.keep...)
			}
			_, p, run := ifrs17Close(t, model)
			if len(run.Open) > 0 || len(run.Failed) > 0 {
				t.Fatalf("open %v failed %v", run.Open, run.Failed)
			}
			// The expectation from the inputs and the graph as run.
			recognized, ran := recognizedByLine(t, dir), graphScenarios(t, p)
			n, onPaths, scen := 0, 0, 1
			for line, k := range recognized {
				if len(ran[line]) == 0 {
					t.Fatalf("line %s: %d recognized and no projection in the graph (%v)", line, k, ran)
				}
				n += k
				if len(ran[line]) > 1 {
					onPaths += k
				}
			}
			for _, s := range ran {
				scen = max(scen, len(s))
			}
			if n != c.n || onPaths != c.onPaths || scen != c.scen {
				t.Fatalf("inputs and graph give %d recognized, %d on %d scenarios (by line %v, graph %v), the case expects %d, %d on %d",
					n, onPaths, scen, recognized, ran, c.n, c.onPaths, c.scen)
			}
			got := costLines(ifrs17Requirements(t, p).Information)
			var want []string
			if c.want != "" {
				want = []string{c.want}
				if f := compile.RecognitionCostScenariosText(n, onPaths, scen); f != c.want {
					t.Errorf("the text for the observed counts %q, the case's %q", f, c.want)
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("information %q, want %q", got, want)
			}
		})
	}
}

// TestIFRS17RecognitionCountReopenK72: a signed close re-opened keeps the
// line it was signed with (requirements.yaml is not rewritten), and the
// close run again writes the same line.
func TestIFRS17RecognitionCountReopenK72(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	const want = "IFRS 17: 21 contracts recognized at this close were projected once more to test whether they are onerous: 1 on each of the close's 3 scenarios, and 20 once, as their lines read no scenarios."
	model, _, dir := ifrs17Fixture(t, "")
	ifrs17AddFDA(t, dir)
	writeThree(t, dir)
	f, p, run := ifrs17Close(t, model)
	if len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("open %v failed %v", run.Open, run.Failed)
	}
	if got := costLines(ifrs17Requirements(t, p).Information); !slices.Equal(got, []string{want}) {
		t.Fatalf("first run: %q", got)
	}
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
	p2, err := f.Reopen("2026-01-31", "K72 regression")
	if err != nil {
		t.Fatal(err)
	}
	if got := costLines(ifrs17Requirements(t, p2).Information); !slices.Equal(got, []string{want}) {
		t.Errorf("re-opened: %q, want %q", got, want)
	}
	if _, err := p2.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := costLines(ifrs17Requirements(t, p2).Information); !slices.Equal(got, []string{want}) {
		t.Errorf("re-opened and run again: %q, want %q", got, want)
	}
}
