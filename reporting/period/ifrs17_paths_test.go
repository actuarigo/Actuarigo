package period

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
)

// ifrs17IndexLine is one indexed product of the IFRS 17 index tests, its
// files under testdata.
type ifrs17IndexLine struct {
	name, product, inforce, layout, assumptions string
	records                                     int
}

var (
	// The FIA of check/independent_expenses.py.
	ifrs17IndexFIA = ifrs17IndexLine{"ec_fia", "fia", "modelpoints_ec_fia.csv", "inforce/actuarigo_fia.yaml", "ec_expenses_fia.yaml", 5}
	ifrs17IndexIUL = ifrs17IndexLine{"iul", "iul", "modelpoints_iul.csv", "inforce/actuarigo_iul.yaml", "liability_assumptions_iul.yaml", 0}
)

// ifrs17IndexModel is a model of one indexed product closed under IFRS 17
// at 2026-01-31, in a temporary tree whose testdata is the repository's
// (linked). With onePath its projection names one interest and one index
// path (scenario 1 of testdata/index_scenarios), else three of each; the
// close's discount curve is one path either way. empty leaves the
// in-force file its header only. chosen names the projection's index set
// on the valuation too (its Scenarios and rates page), else it is blank.
func ifrs17IndexModel(t *testing.T, l ifrs17IndexLine, onePath, empty bool, chosen ...bool) Model {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(filepath.Join(repo, "tables"), filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(repo, "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	td := filepath.Join(root, "testdata")
	if err := os.MkdirAll(td, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if err := os.Symlink(filepath.Join(repo, "testdata", e.Name()), filepath.Join(td, e.Name())); err != nil {
			t.Fatal(err)
		}
	}
	m := filepath.Join(td, "ifrs17_index")
	interest, index := "../interest_scenarios_3.yaml", "../index_scenarios.yaml"
	if onePath {
		interest, index = "../interest_scenarios.yaml", "one.yaml"
		raw := readText(t, filepath.Join(repo, "testdata", "index_scenarios.yaml"))
		write(t, filepath.Join(m, "one.yaml"), strings.Replace(raw, "path: index_scenarios.csv", "path: one.csv", 1))
		var rows []string
		for i, r := range strings.Split(readText(t, filepath.Join(repo, "testdata", "index_scenarios.csv")), "\n") {
			if i == 0 || strings.HasPrefix(r, "1,") {
				rows = append(rows, r)
			}
		}
		write(t, filepath.Join(m, "one.csv"), strings.Join(rows, "\n")+"\n")
	}
	chosenIndex := ""
	if len(chosen) > 0 && chosen[0] {
		chosenIndex = ", index_scenarios: ../" + index // the valuations folder is one down
	}
	inforce := "../" + l.inforce
	if empty {
		header, _, _ := strings.Cut(readText(t, filepath.Join(repo, "testdata", l.inforce)), "\n")
		write(t, filepath.Join(m, "inforce.csv"), header+"\n")
		inforce = "inforce.csv"
	}
	proj := write(t, filepath.Join(m, "projection.yaml"), "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\n"+
		"scenarios: {interest: "+interest+", index: "+index+", run: 1}\n"+
		"valuations: [{name: ifrs17, file: valuations/ifrs17.yaml}]\nstructure: {entities: entities.yaml, blocks: blocks.yaml}\n"+
		"lines_of_business:\n  - {name: "+l.name+", product: "+l.product+", inforce: "+inforce+", inforce_layout: ../"+l.layout+", assumptions: ../"+l.assumptions+"}\n")
	write(t, filepath.Join(m, "entities.yaml"), "format_version: 1\nentities:\n  - {name: co, year_end: 12-31}\n")
	write(t, filepath.Join(m, "blocks.yaml"), "format_version: 1\nblocks:\n  - {name: blk, entity: co, fungibility: pooled, lines: ["+l.name+"]}\n")
	write(t, filepath.Join(m, "valuations", "ifrs17.yaml"), "format_version: 1\nbasis: ifrs17\nhorizon_years: 50\ncloses: closes\nsettings:\n  current_curve: ifrs_rf\n"+
		"at_close:\n  2026-01-31: {market: ../../reporting/ifrs17/market/2026-01-31.yaml"+chosenIndex+"}\nifrs17:\n  lines:\n    "+l.name+": {}\n")
	return Model{Projection: proj, Nonforfeiture: "none", Financials: "none"}
}

// ifrs17IndexRun creates the model's 2026-01-31 close and runs it: the
// close, its run and the error that stopped it.
func ifrs17IndexRun(t *testing.T, model Model) (*Period, *RunResult, error) {
	t.Helper()
	f := open(t, ifrs17Setup(t, model), model)
	p, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	return p, res, err
}

// TestIFRS17IndexPathsStop: the report's FIA fixture and an indexed
// universal life: its three index paths named
// on the valuation, closed on a discount curve of one path, stop before
// the close runs, naming the set chosen (owner, 2026-12-13). With the
// valuation's row blank the same model closes flat and groups every
// record: the model's own index set is never read.
func TestIFRS17IndexPathsStop(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	for _, l := range []ifrs17IndexLine{ifrs17IndexFIA, ifrs17IndexIUL} {
		t.Run(l.product, func(t *testing.T) {
			_, _, err := ifrs17IndexRun(t, ifrs17IndexModel(t, l, false, false, true))
			want := compile.IndexPathsText("index_scenarios", 3, 1)
			if err == nil || err.Error() != want {
				t.Fatalf("the close: %v, want the stop %q", err, want)
			}
		})
	}
	want := "The index scenario set index_scenarios has 3 paths and this close's scenarios have 1 path. " +
		"On Scenarios and rates, choose an index scenario set with 1 path under Index scenarios, or leave it blank for a flat index."
	if got := compile.IndexPathsText("index_scenarios", 3, 1); got != want {
		t.Errorf("the stop reads %q, want %q", got, want)
	}
	p, res, err := ifrs17IndexRun(t, ifrs17IndexModel(t, ifrs17IndexFIA, false, false))
	if err != nil {
		t.Fatalf("blank: %v", err)
	}
	if len(res.Open) > 0 || len(res.Failed) > 0 {
		t.Fatalf("blank: open %q, failed %q", res.Open, res.Failed)
	}
	if rows := csvFileRows(t, filepath.Join(p.Dir, "groups.csv")); len(rows) != ifrs17IndexFIA.records {
		t.Errorf("blank: %d records in cohorts, want %d", len(rows), ifrs17IndexFIA.records)
	}
}

// TestIFRS17IndexOnePath: the same FIA with one interest and one index
// path closes and puts each of its five records in a cohort, with nothing
// open.
func TestIFRS17IndexOnePath(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	p, res, err := ifrs17IndexRun(t, ifrs17IndexModel(t, ifrs17IndexFIA, true, false))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) > 0 || len(res.Failed) > 0 {
		t.Fatalf("open %q, failed %q", res.Open, res.Failed)
	}
	rows := csvFileRows(t, filepath.Join(p.Dir, "groups.csv"))
	if len(rows) != ifrs17IndexFIA.records {
		t.Fatalf("%d records in cohorts, want %d: %v", len(rows), ifrs17IndexFIA.records, rows)
	}
	for _, r := range rows {
		if r["line"] != "ec_fia" || r["unit"] == "" {
			t.Errorf("a record with no cohort: %v", r)
		}
	}
}

// TestIFRS17NoCohorts: a close that forms no cohorts for another reason
// (its product has no contract in force) says so in one plain sentence,
// in the place of the balances its cohorts would have written: never a
// blank reason, never the contractual service margin's missing balance,
// and not again among its information lines.
func TestIFRS17NoCohorts(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	p, res, err := ifrs17IndexRun(t, ifrs17IndexModel(t, ifrs17IndexFIA, true, true))
	if err != nil {
		t.Fatal(err)
	}
	said := 0
	for _, s := range res.Open {
		if strings.Contains(s, compile.IFRS17NoCohortsText) {
			said++
		}
		if strings.Contains(s, "not computed:  ") || strings.HasSuffix(s, "not computed: ") || strings.Contains(s, "is not a scalar") || strings.Contains(s, "csm") {
			t.Errorf("open: %q", s)
		}
	}
	if said != 1 {
		t.Errorf("the close says it formed no cohorts %d times, want once: %q", said, res.Open)
	}
	// Said once, on the open list: never again among the information
	// lines (owner, 2026-12-14).
	if n := strings.Count(strings.Join(ifrs17Requirements(t, p).Information, "\n"), compile.IFRS17NoCohortsText); n != 0 {
		t.Errorf("the close's notes say again it formed no cohorts, %d times", n)
	}
	if rows := csvFileRows(t, filepath.Join(p.Dir, "groups.csv")); len(rows) != 0 {
		t.Errorf("cohorts with no in-force: %v", rows)
	}
}
