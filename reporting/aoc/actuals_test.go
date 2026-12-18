package aoc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// actualsRungs are the rungs the test reader reads the actuals on, in
// ladder order; those before experience_liability read no actuals.
var actualsRungs = []string{Opening, ModelSetup, Expected, NewBusiness, ExperienceLiability, NonEconomic, Economic}

// On the ladder of a second close, every rung before experience_liability
// reads no actuals, the opening rung included (the prior close's are its own
// period's, the period's not yet in): a reader of actuals@<rung> gets an
// absent read, not a zero. From experience_liability on, the rungs read the
// period's file; with no file for the close, every rung's read is absent
// (IF1c).
func TestActualsOnTheLadder(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	for _, withFile := range []bool{true, false} {
		t.Run(fmt.Sprintf("file=%v", withFile), func(t *testing.T) { actualsOnTheLadder(t, withFile) })
	}
}

func actualsOnTheLadder(t *testing.T, withFile bool) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	m := filepath.Join(root, "testdata", "reporting", "thin_slice")
	if err := os.CopyFS(m, os.DirFS(filepath.Join(repo, "testdata", "reporting", "thin_slice"))); err != nil {
		t.Fatal(err)
	}
	copyFile(t, filepath.Join(repo, "tables", "USA_Mortality", "2015_preneed_basic_alb.csv"), filepath.Join(root, "tables", "USA_Mortality", "2015_preneed_basic_alb.csv"))
	fx := filepath.Join(repo, "testdata", "reporting", "actuals")
	rep := filepath.Join(m, "reporting")
	planBody, err := os.ReadFile(filepath.Join(fx, "plan", "plan.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// A test-only reader of the actuals on every rung, which takes absent
	// reads (IF1b), and a movement so the close runs its ladder.
	var seen [][]compile.Read
	undo, err := compile.RegisterReadsFunction(compile.ReadsFunction{Spec: plan.FuncSpec{Name: "actuals_seen", TakesAbsent: true}, Run: func(reads []compile.Read, _ map[string]any) (float64, error) {
		seen = append(seen, reads)
		return 0, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(undo)
	var refs []string
	for _, r := range actualsRungs {
		refs = append(refs, "actuals@"+r)
	}
	planText := strings.Replace(string(planBody), "regime: act\n", "regime: act\nladder: in_close\n", 1) +
		// The close's own actuals, read last, key the reader on this close's
		// file: the first close had one, so the reader runs again here.
		"  - {id: seen, kind: compose, fn: actuals_seen, level: entity, of: [" + strings.Join(refs, ", ") + ", actuals]}\n" +
		"movements:\n  - {name: Expected roll-forward, row: expected_movement}\n"
	write(t, filepath.Join(rep, "plan", "plan.yaml"), planText)
	for _, f := range []string{"actuals_2026-01-31.csv", "actuals_2026-04-30.csv"} {
		copyFile(t, filepath.Join(fx, f), filepath.Join(rep, f))
	}
	raw, err := os.ReadFile(filepath.Join(fx, "setup.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	setupText := string(raw)
	if withFile {
		setupText += "  2026-04-30:\n    actuals: actuals_2026-04-30.csv\n"
	}
	write(t, filepath.Join(rep, "setup.yaml"), setupText)
	proj := filepath.Join(m, "projection.yaml")
	set, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, proj, period.Options{Version: "test", Workers: 1, Ladder: Runner{}})
	if err != nil {
		t.Fatal(err)
	}
	model := period.Model{Projection: proj, Nonforfeiture: "none", Financials: "none"}
	p1, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	runSign(t, p1)
	seen = nil // the first close has no analysis of change: every read is absent
	p2, err := f.New(model, "2026-04-30", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p2.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) == 0 {
		out, _ := res.Report.Output("act/seen")
		t.Fatalf("the reader was never run: act/seen %+v; open %v failed %v", out, res.Open, res.Failed)
	}
	for _, reads := range seen {
		if len(reads) != len(actualsRungs)+1 {
			t.Fatalf("the reader was handed %d reads, want %d", len(reads), len(actualsRungs)+1)
		}
		for i, r := range reads[:len(actualsRungs)] {
			early := i < 4 // opening, model_setup, expected, new_business
			if early || !withFile {
				if r.Absent == "" || r.Value != 0 || r.Result != nil {
					t.Errorf("%s: %+v, want an absent read", r.Ref, r)
				}
				continue
			}
			if r.Absent != "" || r.Result == nil || len(r.Result.Scalars) != 3 || r.Value != 1100+4800+75 {
				t.Errorf("%s: %+v, want the file's three values", r.Ref, r)
			}
		}
	}
	scalars := func(id string) map[string]float64 {
		t.Helper()
		out, ok := res.Report.Output(id)
		if !ok {
			var ids []string
			for _, n := range res.Report.Nodes {
				ids = append(ids, n.ID+fmt.Sprint(n.Aliases))
			}
			t.Fatalf("no output %s; nodes %v", id, ids)
		}
		r, ok := out.(*compile.Result)
		if !ok {
			t.Fatalf("%s: %T", id, out)
		}
		got := map[string]float64{}
		for _, s := range r.Scalars {
			got[s.Level.String()+":"+s.Owner+":"+s.Name] = s.Value
		}
		return got
	}
	for _, rung := range []string{ModelSetup, Expected, NewBusiness} {
		if got := scalars("aoc/act/" + rung + "/act/actuals"); len(got) != 0 {
			t.Errorf("the %s rung reads actuals %v", rung, got)
		}
	}
	want := map[string]float64{"line:term:actuals.premiums": 1100, "line:wl:actuals.premiums": 4800, "line:wl:actuals.expenses": 75}
	if !withFile {
		want = map[string]float64{}
	}
	for _, id := range []string{"aoc/act/" + ExperienceLiability + "/act/actuals", "aoc/act/" + NonEconomic + "/act/actuals", "act/actuals"} {
		got := scalars(id)
		if len(got) != len(want) {
			t.Errorf("%s: %v, want %v", id, got, want)
			continue
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: %s = %v, want %v", id, k, got[k], v)
			}
		}
	}
}
