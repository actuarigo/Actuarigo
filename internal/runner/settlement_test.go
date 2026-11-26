package runner

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestSettlementDetailsAndGrouping(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Projection: filepath.Join(td, "projection_structured_settlement.yaml"),
		Reserves: filepath.Join(td, "reserves/reserves.yaml"), Nonforfeiture: "none", Financials: "none",
		Detail: "SS001", PolicySummary: true, Workers: 1, Log: io.Discard, Out: t.TempDir()}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(o.Out, "structured_settlements", "SS001*_cashflows.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 4 {
		t.Fatalf("got %d detail files for four records sharing SS001: %v", len(files), files)
	}
	for _, p := range files {
		rows := readCSV(t, p)
		age := slices.Index(rows[0], "mortality_age")
		rating := slices.Index(rows[0], "remaining_age_rating")
		trueAge := slices.Index(rows[0], "attained_age")
		if age < 0 || rating < 0 || rows[1][age] != "85" || rows[1][trueAge] != "80" {
			t.Fatalf("missing or wrong rating audit in %s: %v", p, rows[0])
		}
	}
	ps := readCSV(t, filepath.Join(o.Out, "structured_settlements", "policy_summary.csv"))
	if len(ps) != 6 {
		t.Fatalf("got %d summary rows, want five independent records", len(ps)-1)
	}
	base := readCSV(t, filepath.Join(o.Out, "aggregate_cashflows.csv"))
	o.Seriatim, o.Out = true, t.TempDir()
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	serial := readCSV(t, filepath.Join(o.Out, "aggregate_cashflows.csv"))
	if len(base) != len(serial) {
		t.Fatal("grouped and seriatim row counts differ")
	}
	for row := range base {
		if !slices.Equal(base[row], serial[row]) {
			t.Fatalf("grouped and seriatim differ at row %d", row)
		}
	}
}

func settlementOptions(t *testing.T) Options {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	return Options{Projection: filepath.Join(td, "projection_structured_settlement.yaml"),
		Reserves: filepath.Join(td, "reserves/reserves.yaml"), Nonforfeiture: "none", Financials: "none",
		Workers: 1, Log: io.Discard, Out: t.TempDir()}
}

func TestSettlementReportingRequiresUniqueIDs(t *testing.T) {
	o := settlementOptions(t)
	m, err := LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	called := false
	_, err = m.Records("structured_settlements", func(*projection.ModelPoint) error { called = true; return nil })
	if err == nil || !strings.Contains(err.Error(), "allow_duplicate_ids") || called {
		t.Fatalf("reporting enumeration must refuse before any assignment: called=%v err=%v", called, err)
	}
	_, err = m.RecordResults(context.Background(), LineRun{Line: "structured_settlements"}, []string{"opening_reserve"})
	if err == nil || !strings.Contains(err.Error(), "allow_duplicate_ids") {
		t.Fatalf("reporting result lookup accepted repeated-ID line: %v", err)
	}
	for _, reject := range []bool{false, true} {
		o.RejectRows = reject
		m, err := LoadModel(o)
		if err != nil {
			t.Fatal(err)
		}
		_, err = m.ProjectLine(context.Background(), LineRun{Line: "structured_settlements",
			Filter: func(*projection.ModelPoint) bool { return true }, FilterHash: "all-records"})
		if err == nil || !strings.Contains(err.Error(), "scope filters") {
			t.Fatalf("reject_rows=%v: scoped projection accepted repeated-ID line: %v", reject, err)
		}
		o.unitRules = unitRulesFile(t, "units:\n  name: issue_year\n  key:\n    - {issue_year: calendar}\n")
		if err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "reporting unit rules") {
			t.Fatalf("reject_rows=%v: unit grouping accepted repeated-ID line: %v", reject, err)
		}
		o.unitRules = nil
	}
}

// A large repeated-ID line needs detail only for the four selected streams.
// Its old bound (all records in two batches) exceeds this memory limit.
func TestSettlementSelectedDetailMemory(t *testing.T) {
	o := settlementOptions(t)
	td := filepath.Dir(o.Projection)
	data, err := os.ReadFile(filepath.Join(td, "structured_settlement/inforce.csv"))
	if err != nil {
		t.Fatal(err)
	}
	var csv strings.Builder
	csv.Write(data)
	row := strings.Split(strings.TrimSpace(string(data)), "\n")[1]
	for i := 0; i < 2000; i++ {
		csv.WriteString(strings.Replace(row, "SS001,", fmt.Sprintf("other%d,", i), 1) + "\n")
	}
	input := filepath.Join(t.TempDir(), "inforce.csv")
	if err := os.WriteFile(input, []byte(csv.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	model := fmt.Sprintf("valuation_date: 2026-01-31\nhorizon_years: 15\ntime_step: monthly\nlines_of_business:\n  - name: structured_settlements\n    product: spia\n    allow_duplicate_ids: true\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n", input,
		filepath.Join(td, "structured_settlement/layout.yaml"), filepath.Join(td, "structured_settlement/assumptions.yaml"))
	o.Projection = filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(o.Projection, []byte(model), 0o644); err != nil {
		t.Fatal(err)
	}
	sh, lines, err := load(o, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	pl, err := prepareLine(lines[0], sh)
	if err != nil {
		t.Fatal(err)
	}
	total, selected, err := pl.detailRecordCounts(sh, detailFilter("SS001"), false)
	if err != nil || total != 2005 || selected != 4 {
		t.Fatalf("detail counts %d / %d, want 2005 / 4: %v", total, selected, err)
	}
	defer projection.SetInFlightLimitForTest(8 << 20)()
	o.Batch = 1000
	if err := pl.engine.CheckInFlight(1, o.Batch, projection.RunOptions{Detail: detailFilter("SS001"), Records: total}); err == nil {
		t.Fatal("fixture must exceed the limit without selected-stream counting")
	}
	for _, id := range []string{"SS001", "absent"} {
		o.Detail, o.Out = id, t.TempDir()
		if err := Run(context.Background(), o); err != nil {
			t.Fatalf("detail %s: %v", id, err)
		}
		files, err := filepath.Glob(filepath.Join(o.Out, "structured_settlements", "SS001*_cashflows.csv"))
		if err != nil || id == "SS001" && len(files) != 4 || id == "absent" && len(files) != 0 {
			t.Fatalf("detail %s: %v files: %v", id, len(files), err)
		}
	}
}

func TestSettlementDuplicateModeCacheKey(t *testing.T) {
	o := settlementOptions(t)
	sh, lines, err := load(o, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	pl, err := prepareLine(lines[0], sh)
	if err != nil {
		t.Fatal(err)
	}
	optIn, err := pl.lcfKey(o, sh, "none", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	pl.line.AllowDuplicateIDs = false
	unique, err := pl.lcfKey(o, sh, "none", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if optIn.Hash() == unique.Hash() {
		t.Fatal("duplicate-ID acceptance mode must distinguish cached projections")
	}
}

func TestSettlementSourceRowOrdinal(t *testing.T) {
	o := settlementOptions(t)
	td := filepath.Dir(o.Projection)
	data, err := os.ReadFile(filepath.Join(td, "structured_settlement/inforce.csv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	var csv strings.Builder
	csv.WriteString("preamble\n" + lines[0] + ",memo\n\n  \n")
	for i, row := range lines[1:] {
		fmt.Fprintf(&csv, "%s,\"stream %d\ncontinued\"\n\n", row, i)
	}
	p := filepath.Join(t.TempDir(), "inforce.csv")
	if err := os.WriteFile(p, []byte(csv.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	lay, err := projection.LoadInforceLayout(filepath.Join(td, "structured_settlement/layout.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	lay.SkipRows = 1
	ir, err := projection.NewInforceReader(strings.NewReader(csv.String()), lay)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.SetProduct(projection.ProductSPIA); err != nil {
		t.Fatal(err)
	}
	if err := ir.SetAllowDuplicateIDs(true); err != nil {
		t.Fatal(err)
	}
	_, rows, ordinals, err := readRawRowsNumbered(p, lay.Layout, &rolledHeld{})
	if err != nil {
		t.Fatal(err)
	}
	for i, ordinal := range ordinals {
		mp, err := ir.Next()
		if err != nil {
			t.Fatal(err)
		}
		if ordinal != i+2 || mp.SourceRow != ordinal || rows[i][len(rows[i])-1] != fmt.Sprintf("stream %d\ncontinued", i) {
			t.Fatalf("stream %d lost original ordinal/memo: source=%d raw=%d row=%v", i, mp.SourceRow, ordinal, rows[i])
		}
	}
	if len(rows) != 5 {
		t.Fatalf("got %d source rows", len(rows))
	}
}

func TestSettlementRolledIdentity(t *testing.T) {
	l := goldenLine(t, "projection_structured_settlement.yaml", "structured_settlements")
	n := l.pl.engine.Months()
	for _, m := range []int{1, 37, 61, 121} {
		rolled, kept, refused := rollLine(t, l, m)
		if len(refused) > 0 {
			t.Fatalf("month %d refused: %v", m, refused)
		}
		base, _ := project(t, l.pl.engine, kept, false)
		e, err := l.pl.engine.Rolled(m)
		if err != nil {
			t.Fatal(err)
		}
		after, _ := project(t, e, rolled, false)
		if d := monthlyDiff(base, after, n, m, 1e-10); d != "" {
			t.Fatalf("month %d: %s", m, d)
		}
	}
}

func TestSettlementRolledFiles(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	o := Options{Projection: filepath.Join(td, "projection_structured_settlement.yaml"),
		Reserves: filepath.Join(td, "reserves/reserves.yaml"), Nonforfeiture: "none", Financials: "none", Workers: 1, Log: io.Discard}
	out := t.TempDir()
	if err := RollSnapshot(o, 12, out); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(out, "rolled", "structured_settlements", "inforce_t12.csv")
	rows := readCSV(t, p)
	if len(rows) != 6 {
		t.Fatalf("rolled file has %d records, want 5", len(rows)-1)
	}
	amount := slices.Index(rows[0], "annuity_payment")
	seen := map[float64]bool{}
	for _, row := range rows[1:] {
		v, err := strconv.ParseFloat(row[amount], 64)
		if err != nil {
			t.Fatal(err)
		}
		seen[v] = true
	}
	for _, v := range []float64{50000, 40000, 1000, 2000, 25000} {
		if !seen[v] {
			t.Errorf("rolled source record with benefit %v was lost or replaced", v)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "rolled", "structured_settlements", "inforce_t12_layout.yaml")); err != nil {
		t.Fatal(err)
	}
}
