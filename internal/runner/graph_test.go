package runner

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

func TestOnlyBaseProjectionFailureMarksBlock(t *testing.T) {
	m := graphModel(t)
	m.recordRefusals = &recordRefusals{}
	m.sh.scenario = 1
	failure := errors.New("test projection failure")
	for _, r := range []LineRun{
		{Line: "term", Sensitivity: "stress.yaml"},
		{Line: "term", Interest: "scenario-set.yaml"},
		{Line: "term", Scenario: 2},
		{Line: "term", ReserveBasis: "reserve.yaml"},
		{Line: "term", Gross: true},
	} {
		m.recordFailedLine(r, failure)
		if got := m.FailedBlocks(); len(got) != 0 {
			t.Fatalf("a variant marked the base block: %v", got)
		}
	}
	m.recordFailedLine(LineRun{Line: "term", Scenario: 1}, failure)
	block := m.Structure().BlockOf("term").Name
	if got := m.FailedBlocks()[block]; got != failure.Error() {
		t.Errorf("base block %s failure is %q, want %q", block, got, failure)
	}
}

// graphModel loads the golden main run as a graph model, with a store.
func graphModel(t *testing.T) *Model {
	t.Helper()
	o := storeOptions("../../testdata/golden/inputs", "projection.yaml", "financials.yaml", "")
	o.Store = t.TempDir()
	lcfStoreAnyBuild = true
	t.Cleanup(func() { lcfStoreAnyBuild = false })
	m, err := LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// TestScopedRunsSumToUnscoped splits the term line's records by issue date:
// the two scoped runs' totals sum to the unscoped run's (to rounding: the
// groups are summed in another order), their keys list the scope, and the
// unscoped key lists no scope (VB01_1c's key).
func TestScopedRunsSumToUnscoped(t *testing.T) {
	m := graphModel(t)
	ctx := context.Background()
	var cut time.Time
	var dates []time.Time
	if _, err := m.Records("term", func(mp *projection.ModelPoint) error { dates = append(dates, mp.IssueDate); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(dates) < 2 {
		t.Fatalf("%d term records", len(dates))
	}
	for _, d := range dates {
		if cut.IsZero() || d.After(cut) {
			cut = d
		}
	}
	before := func(mp *projection.ModelPoint) bool { return mp.IssueDate.Before(cut) }
	after := func(mp *projection.ModelPoint) bool { return !mp.IssueDate.Before(cut) }
	all, err := m.ProjectLine(ctx, LineRun{Line: "term"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := m.ProjectLine(ctx, LineRun{Line: "term", Filter: before, FilterHash: "before"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.ProjectLine(ctx, LineRun{Line: "term", Filter: after, FilterHash: "after"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Total().Records+b.Total().Records != all.Total().Records || a.Total().Records == 0 || b.Total().Records == 0 {
		t.Fatalf("records %d + %d, all %d", a.Total().Records, b.Total().Records, all.Total().Records)
	}
	// The term line reads no scenario (one projection), but the totals add
	// the plan codes' aggregates, and each scoped total adds another subset
	// of them: a sum in another order can move the last bits, so the check
	// is to 1e-12 relative, not to the bit.
	na, nb, n := a.NetCashFlows(), b.NetCashFlows(), all.NetCashFlows()
	for i := range n {
		if d := na[i] + nb[i] - n[i]; math.Abs(d) > 1e-12*math.Max(1, math.Abs(n[i])) {
			t.Fatalf("month %d: %v + %v != %v", i, na[i], nb[i], n[i])
		}
	}
	_, unscoped, err := m.LineKey(LineRun{Line: "term"})
	if err != nil {
		t.Fatal(err)
	}
	_, scoped, err := m.LineKey(LineRun{Line: "term", Filter: before, FilterHash: "before"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(unscoped, "\nscope ") || !strings.Contains(scoped, "\nscope before\n") {
		t.Errorf("unscoped key lists a scope or the scoped one does not:\n%s\n%s", unscoped, scoped)
	}
	if strings.Contains(unscoped, "reinsurance_run") {
		t.Error("a net run's key lists reinsurance_run")
	}
	if a.Rejected() != nil {
		t.Errorf("filtered records were rejected: %v", a.Rejected())
	}
	// The second time, from the store: nothing projected.
	runs := engineRuns.Load()
	if _, err := m.ProjectLine(ctx, LineRun{Line: "term", Filter: before, FilterHash: "before"}); err != nil {
		t.Fatal(err)
	}
	if engineRuns.Load() != runs {
		t.Error("a stored scoped run projected again")
	}
}

// TestGrossKey: a gross run's key differs from the net run's and says so.
func TestGrossKey(t *testing.T) {
	m := graphModel(t)
	net, _, err := m.LineKey(LineRun{Line: "preneed"})
	if err != nil {
		t.Fatal(err)
	}
	gross, listing, err := m.LineKey(LineRun{Line: "preneed", Gross: true})
	if err != nil {
		t.Fatal(err)
	}
	if net == gross || !strings.Contains(listing, "reinsurance_run gross") || !strings.Contains(listing, "reinsurance none") {
		t.Errorf("gross key %s (net %s):\n%s", gross, net, listing)
	}
	if _, _, err := m.LineKey(LineRun{Line: "preneed", Filter: func(*projection.ModelPoint) bool { return true }}); err == nil {
		t.Error("a filter without its hash was accepted")
	}
}

// TestRecordFilterNeedsHash: Run refuses a filter with no hash.
func TestRecordFilterNeedsHash(t *testing.T) {
	o := storeOptions("../../testdata/golden/inputs", "projection.yaml", "financials.yaml", "")
	o.RecordFilter = func(*projection.ModelPoint) bool { return true }
	if err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "hash") {
		t.Errorf("err = %v", err)
	}
}

// graphFile writes a test file under dir.
func graphFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestStressSharesSensitivityKey: a line run under a stress file (a
// sensitivities file of one sensitivity) has the key a command-line
// sensitivity run of the same file stores its result under, so the graph
// reads that entry and projects nothing; a line the stress does not change
// has the base run's key.
func TestStressSharesSensitivityKey(t *testing.T) {
	inputs, err := filepath.Abs("../../testdata/golden/inputs")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	graphFile(t, dir, "preneed_mort_up.yaml", "format_version: 2\nextends: "+filepath.Join(inputs, "preneed.yaml")+"\nmortality:\n  scalar: 1.10\n")
	stress := graphFile(t, dir, "mort_up.yaml", "format_version: 2\nsensitivities:\n  - name: mort_up\n    lines:\n      preneed: preneed_mort_up.yaml\n")
	lcfStoreAnyBuild = true
	t.Cleanup(func() { lcfStoreAnyBuild = false })
	store := t.TempDir()
	o := storeOptions(inputs, "projection.yaml", "financials.yaml", "")
	o.Store, o.Lines = store, "preneed,endowment"
	cli := o
	cli.Sensitivities, cli.Out = stress, t.TempDir()
	if err := Run(context.Background(), cli); err != nil {
		t.Fatal(err)
	}
	m, err := LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	runs := engineRuns.Load()
	v, err := m.ProjectLine(context.Background(), LineRun{Line: "preneed", Sensitivity: stress})
	if err != nil {
		t.Fatal(err)
	}
	if engineRuns.Load() != runs {
		t.Error("the stressed line projected again: its key is not the sensitivity run's")
	}
	base, _, err := m.LineKey(LineRun{Line: "preneed"})
	if err != nil {
		t.Fatal(err)
	}
	if v.Key == base {
		t.Error("the stressed line has the base key")
	}
	if ch, err := m.Changes(stress, "endowment"); err != nil || ch {
		t.Errorf("changes endowment: %v %v", ch, err)
	}
	eb, _, err := m.LineKey(LineRun{Line: "endowment"})
	if err != nil {
		t.Fatal(err)
	}
	es, _, err := m.LineKey(LineRun{Line: "endowment", Sensitivity: stress})
	if err != nil {
		t.Fatal(err)
	}
	if eb != es {
		t.Error("a line the stress does not change has another key than the base run's")
	}
	two := graphFile(t, dir, "two.yaml", "format_version: 2\nsensitivities:\n  - name: a\n    lines: {preneed: preneed_mort_up.yaml}\n  - name: b\n    lines: {preneed: preneed_mort_up.yaml}\n")
	if _, _, err := m.LineKey(LineRun{Line: "preneed", Sensitivity: two}); err == nil || !strings.Contains(err.Error(), "one sensitivity") {
		t.Errorf("a stress file of two sensitivities: %v", err)
	}
}

// TestReserveBasisOverride: a reserve basis override is in the key
// (reserve_override, listed only when set) and the line projects on it.
func TestReserveBasisOverride(t *testing.T) {
	m := graphModel(t)
	dir := t.TempDir()
	cv := graphFile(t, dir, "cash_value.yaml", "method: cash_value\n")
	_, plain, err := m.LineKey(LineRun{Line: "preneed"})
	if err != nil {
		t.Fatal(err)
	}
	_, over, err := m.LineKey(LineRun{Line: "preneed", ReserveBasis: cv})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain, "reserve_override") || !strings.Contains(over, "\nreserve_override ") {
		t.Errorf("listings:\n%s\n%s", plain, over)
	}
	a, err := m.ProjectLine(context.Background(), LineRun{Line: "preneed"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.ProjectLine(context.Background(), LineRun{Line: "preneed", ReserveBasis: cv})
	if err != nil {
		t.Fatal(err)
	}
	if a.Total().OpeningReserve == b.Total().OpeningReserve {
		t.Errorf("the override changed no reserve: %v", a.Total().OpeningReserve)
	}
	if !slices.Equal(a.NetCashFlows(), b.NetCashFlows()) {
		t.Error("a reserve basis moved the cash flows")
	}
}

// TestFilterBeforeChecks: in a scoped run, a record out of scope is passed
// over before the reader's checks: never rejected, and not counted as
// accepted in the load report.
func TestFilterBeforeChecks(t *testing.T) {
	dir := t.TempDir()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(td, "modelpoints_term.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimRight(string(src), "\n"), "\n")
	// A record the product check refuses (a face of 0 given: a blank one
	// runs, UI02_2a), out of the scope.
	bad := strings.Split(rows[1], ",")
	header := strings.Split(rows[0], ",")
	for i, h := range header {
		switch h {
		case "policy_id", "id":
			bad[i] = "OUT1"
		case "face", "face_amount":
			bad[i] = "0"
		}
	}
	inforce := graphFile(t, dir, "mp.csv", strings.Join(append(rows, strings.Join(bad, ",")), "\n")+"\n")
	proj := graphFile(t, dir, "projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\nlines_of_business:\n"+
		"  - name: term\n    product: term\n    inforce: "+inforce+"\n    inforce_layout: "+filepath.Join(td, "inforce", "actuarigo_standard.yaml")+
		"\n    assumptions: "+filepath.Join(td, "liability_assumptions_term.yaml")+"\n")
	o := Options{Projection: proj, Reserves: filepath.Join(td, "reserves", "reserves.yaml"), Nonforfeiture: "none", Financials: "none", Workers: 1, RejectRows: true, LoadReport: true}
	m, err := LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	all, err := m.ProjectLine(context.Background(), LineRun{Line: "term"})
	if err != nil {
		t.Fatal(err)
	}
	if all.Rejected() == nil {
		t.Fatal("the bad record is not rejected in the unscoped run")
	}
	keep := func(mp *projection.ModelPoint) bool { return mp.ID != "OUT1" }
	scoped, err := m.ProjectLine(context.Background(), LineRun{Line: "term", Filter: keep, FilterHash: "not OUT1"})
	if err != nil {
		t.Fatal(err)
	}
	if scoped.Rejected() != nil {
		t.Errorf("an out-of-scope record was rejected: %v", scoped.Rejected())
	}
	if scoped.Total().Records != all.Total().Records {
		t.Errorf("records %d, unscoped %d", scoped.Total().Records, all.Total().Records)
	}
	// Run stops on the bad row without reject_rows; scoped out, it does not.
	o.RejectRows = false
	m2, err := LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m2.ProjectLine(context.Background(), LineRun{Line: "term"}); err == nil {
		t.Fatal("the bad record did not stop the unscoped run")
	}
	if _, err := m2.ProjectLine(context.Background(), LineRun{Line: "term", Filter: keep, FilterHash: "not OUT1"}); err != nil {
		t.Errorf("an out-of-scope record stopped the scoped run: %v", err)
	}
}

// TestStressNIERCreditingLine is QA's repro (VB01_5a round 2): an FDA
// crediting the earned rate (renewal earned_rate: portfolio) on NIER
// financials (the golden financials, NIER 0.05) under a stress overriding
// the financials (NIER 0.03). A sensitivity run re-projects the line, so the
// stress changes it; its key carries its NIER path (lcfKey.Earned), so the
// stressed and base runs never share a key, and the graph's stressed value
// is the command line's sensitivity run's, read from its store entry.
func TestStressNIERCreditingLine(t *testing.T) {
	dir, err := filepath.Abs("../../testdata/earned_strong_feedback")
	if err != nil {
		t.Fatal(err)
	}
	fin, err := filepath.Abs("../../testdata/golden/inputs/financials.yaml")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	graphFile(t, tmp, "nier_down.yaml", "format_version: 2\nextends: "+fin+"\nnier: 0.03\n")
	stress := graphFile(t, tmp, "stress.yaml", "format_version: 2\nsensitivities:\n  - name: nier_down\n    financials: nier_down.yaml\n")
	lcfStoreAnyBuild = true
	t.Cleanup(func() { lcfStoreAnyBuild = false })
	o := Options{Projection: filepath.Join(dir, "projection.yaml"), Financials: fin, Reserves: "none", Nonforfeiture: "none",
		Store: t.TempDir(), Workers: 1, Batch: 100}
	cli := o
	cli.Sensitivities, cli.Out = stress, t.TempDir()
	if err := Run(context.Background(), cli); err != nil {
		t.Fatal(err)
	}
	pv := func(path string) float64 {
		t.Helper()
		return num(t, summaryRows(t, path)["ALL"]["pv_outgo_less_premiums"])
	}
	want := pv(filepath.Join(cli.Out, "sensitivities", "nier_down", "fda", "aggregate_summary.csv"))
	base := pv(filepath.Join(cli.Out, "fda", "aggregate_summary.csv"))
	if want == base {
		t.Fatalf("the NIER stress leaves pv_outgo_less_premiums at %v", base)
	}
	if math.Abs(want-64040779.15) > 0.01 {
		t.Errorf("the sensitivity run's pv_outgo_less_premiums %.2f, QA's run 64040779.15", want)
	}
	m, err := LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	if ch, err := m.Changes(stress, "fda"); err != nil || !ch {
		t.Fatalf("changes fda: %v %v, want true (the sensitivity run re-projects it)", ch, err)
	}
	bk, _, err := m.LineKey(LineRun{Line: "fda"})
	if err != nil {
		t.Fatal(err)
	}
	sk, listing, err := m.LineKey(LineRun{Line: "fda", Sensitivity: stress})
	if err != nil {
		t.Fatal(err)
	}
	if sk == bk {
		t.Fatalf("the stressed and base runs share a key:\n%s", listing)
	}
	runs := engineRuns.Load()
	sv, err := m.ProjectLine(context.Background(), LineRun{Line: "fda", Sensitivity: stress})
	if err != nil {
		t.Fatal(err)
	}
	if engineRuns.Load() != runs {
		t.Error("the stressed line projected again: its key is not the sensitivity run's")
	}
	if got := sv.Total().PV.OutgoLessPremiums(); math.Abs(got-want) > 1e-6*math.Abs(want) {
		t.Errorf("the graph's stressed pv_outgo_less_premiums %.2f, the sensitivity run's %.2f", got, want)
	}
	bv, err := m.ProjectLine(context.Background(), LineRun{Line: "fda"})
	if err != nil {
		t.Fatal(err)
	}
	if got := bv.Total().PV.OutgoLessPremiums(); math.Abs(got-base) > 1e-6*math.Abs(base) {
		t.Errorf("the graph's base pv_outgo_less_premiums %.2f, the base run's %.2f", got, base)
	}
}

// TestStressAnchoredLineTakesBaseFactors is QA's repro (VB01_5a round 2):
// a stressed line anchored to a ledger takes the base run's anchoring
// factors, as a command-line sensitivity run hands them over, so its key
// is the sensitivity run's (the graph reads the store, projecting nothing)
// and its opening reserves are the sensitivity run's.
func TestStressAnchoredLineTakesBaseFactors(t *testing.T) {
	dir := t.TempDir()
	basis := filepath.Join(td(t), "liability_assumptions_ledger.yaml")
	mortUp := graphFile(t, dir, "mort_up_10.yaml", "format_version: 2\n\nextends: "+basis+"\nbasis_name: \"preneed mort_up_10\"\nmortality:\n  scalar: 1.10\n")
	sens := graphFile(t, dir, "sens.yaml", "sensitivities:\n  - name: mort_up_10\n    lines:\n      preneed: "+mortUp+"\n")
	lcfStoreAnyBuild = true
	t.Cleanup(func() { lcfStoreAnyBuild = false })
	o := Options{Projection: ledgerProjectionOn(t, filepath.Join(td(t), "ledger_preneed.csv"), basis), Reserves: "../../testdata/reserves/pv_anchored.yaml",
		Nonforfeiture: "none", Financials: "../../testdata/financials.yaml", Workers: 1, Store: t.TempDir()}
	cli := o
	cli.Sensitivities, cli.Out = sens, t.TempDir()
	if err := Run(context.Background(), cli); err != nil {
		t.Fatal(err)
	}
	rows := summaryRows(t, filepath.Join(cli.Out, "sensitivities", "mort_up_10", "preneed", "aggregate_summary.csv"))
	m, err := LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	runs := engineRuns.Load()
	v, err := m.ProjectLine(context.Background(), LineRun{Line: "preneed", Sensitivity: sens})
	if err != nil {
		t.Fatal(err)
	}
	if engineRuns.Load() != runs {
		t.Error("the stressed anchored line projected: its key is not the sensitivity run's")
	}
	for g, want := range map[string]float64{"A1": 9914.69, "MP3": 1919.80, "SP": 1797.66} {
		cli := num(t, rows[g]["opening_reserve"])
		if math.Abs(cli-want) > 0.005 {
			t.Errorf("group %s: the sensitivity run's opening reserve %.2f, QA's %.2f", g, cli, want)
		}
		agg := v.Groups()[g]
		if agg == nil {
			t.Fatalf("group %s missing from the graph's value", g)
		}
		if got := agg.OpeningReserve; math.Abs(got-cli) > 1e-6*math.Max(1, math.Abs(cli)) {
			t.Errorf("group %s: the graph's opening reserve %v, the sensitivity run's %v", g, got, cli)
		}
	}
}

// TestInputFilesAreRunInputs: a model's InputFiles (a dry load, nothing
// projected) are the files a run of the same options lists in
// run_inputs.csv, as a reporting period snapshots them (VB01_6a).
func TestInputFilesAreRunInputs(t *testing.T) {
	o := storeOptions("../../testdata/golden/inputs", "projection.yaml", "financials.yaml", "")
	m, err := LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	files, err := m.InputFiles()
	if err != nil {
		t.Fatal(err)
	}
	dry := map[string]string{}
	for _, f := range files {
		dry[f.Path] = f.Role
	}
	o.Out = t.TempDir()
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(o.Out, "run_inputs.csv"))
	if err != nil {
		t.Fatal(err)
	}
	run := map[string]string{}
	for _, row := range strings.Split(strings.TrimSpace(string(raw)), "\n")[1:] {
		cols := strings.Split(row, ",")
		if len(cols) == 5 && cols[2] != "" {
			run[cols[1]] = cols[0]
		}
	}
	if len(run) < 5 {
		t.Fatalf("run_inputs.csv lists %d files", len(run))
	}
	for p, role := range run {
		if dry[p] != role {
			t.Errorf("run_inputs.csv lists %s (%s); InputFiles has %q", p, role, dry[p])
		}
	}
	for p, role := range dry {
		if run[p] == "" && role != "structure" {
			t.Errorf("InputFiles lists %s (%s); run_inputs.csv does not", p, role)
		}
	}
}

// RecordResults gives each record's policy_summary values from a seriatim
// projection: every record of the line once, a scoped run the same values
// for its records, and a column the file does not have an error (VB01_12c).
func TestRecordResults(t *testing.T) {
	m := graphModel(t)
	ctx := context.Background()
	var ids []string
	if _, err := m.Records("term", func(mp *projection.ModelPoint) error { ids = append(ids, mp.ID); return nil }); err != nil {
		t.Fatal(err)
	}
	cols := []string{"pv_outgo_less_premiums", "pv_premiums"}
	all, err := m.RecordResults(ctx, LineRun{Line: "term"}, cols)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cols {
		if len(all[c]) != len(ids) {
			t.Fatalf("%s: %d values for %d records", c, len(all[c]), len(ids))
		}
		for _, id := range ids {
			if all[c][id] == "" {
				t.Errorf("%s: no value for %s", c, id)
			}
		}
	}
	keep := ids[len(ids)-1]
	one, err := m.RecordResults(ctx, LineRun{Line: "term", Filter: func(mp *projection.ModelPoint) bool { return mp.ID == keep }, FilterHash: "one"}, cols[:1])
	if err != nil {
		t.Fatal(err)
	}
	if len(one[cols[0]]) != 1 || one[cols[0]][keep] != all[cols[0]][keep] {
		t.Errorf("scoped %v, unscoped %s", one, all[cols[0]][keep])
	}
	if _, err := m.RecordResults(ctx, LineRun{Line: "term"}, []string{"no_such_column"}); err == nil || !strings.Contains(err.Error(), "no column no_such_column") {
		t.Errorf("bad column: %v", err)
	}
}

// RecordValues hands each record's result to the caller in memory (US4):
// every record of the line once, in input order, each with the values the
// same seriatim projection writes in policy_summary.csv (RecordResults).
func TestRecordValues(t *testing.T) {
	m := graphModel(t)
	ctx := context.Background()
	var ids []string
	if _, err := m.Records("term", func(mp *projection.ModelPoint) error { ids = append(ids, mp.ID); return nil }); err != nil {
		t.Fatal(err)
	}
	want, err := m.RecordResults(ctx, LineRun{Line: "term"}, []string{"pv_premiums"})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	err = m.RecordValues(ctx, LineRun{Line: "term"}, func(r projection.RecordValues) error {
		got = append(got, r.ModelPointID)
		if s := strconv.FormatFloat(r.Summary.PV.Premiums, 'f', 6, 64); s != want["pv_premiums"][r.ModelPointID] {
			t.Errorf("%s: pv_premiums %s in memory, %s in policy_summary.csv", r.ModelPointID, s, want["pv_premiums"][r.ModelPointID])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, ids) {
		t.Errorf("records %v, want %v", got, ids)
	}
}
