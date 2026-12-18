package runner

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

// repairRestartStep includes all exported records, including surviving split
// groups, and their complete aggregate continuation. Months is absolute from
// the original valuation. PV scalars are deliberately excluded by monthlyDiff.
type repairRestartStep struct {
	Months  int
	Engine  *projection.Engine
	Records []projection.ModelPoint
	Total   *projection.Aggregate
	Detail  []projection.Result
}

// repairRestart uses the production snapshot writer and the ordinary public
// layout/reader, with basis and product checks, at every successive roll.
// Engine.Rolled preserves the original calendar/scenario/expense origin while
// the reader's valuation date advances to the actual future month end.
func repairRestart(t *testing.T, pl *preparedLine, sh shared, months ...int) []repairRestartStep {
	t.Helper()
	run := func(p *preparedLine, s shared) repairRestartStep {
		src, f, err := p.openInforce(s)
		if err != nil {
			t.Fatal(err)
		}
		var records []projection.ModelPoint
		for {
			mp, err := src.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				f.Close()
				t.Fatal(err)
			}
			records = append(records, mp)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		// The reader can reject individual rows; a restart must not silently lose them.
		if len(records) == 0 {
			t.Fatal("restart reader accepted no records")
		}
		var detail []projection.Result
		out, err := p.engine.Run(context.Background(), projection.NewSliceSource(records), projection.RunOptions{Workers: 1, BatchSize: 100, Detail: func(projection.ModelPoint) bool { return true }, OnDetail: func(r projection.Result) error { detail = append(detail, r); return nil }})
		if err != nil {
			t.Fatal(err)
		}
		return repairRestartStep{Engine: p.engine, Records: records, Total: out.Groups[projection.TotalGroup], Detail: detail}
	}
	steps := []repairRestartStep{run(pl, sh)}
	origin := sh.settings.ValuationDate
	previous := 0
	for _, month := range months {
		delta := month - previous
		dir := t.TempDir()
		// This is the same serializer invoked by public RollSnapshot, applied to
		// the already aligned engine on the second and subsequent rolls.
		if err := writeRolledInforce(pl, sh, delta, dir); err != nil {
			t.Fatalf("roll to %d: %v", month, err)
		}
		data, lay := rolledInforceFiles(delta)
		line := pl.line
		line.Inforce = filepath.Join(dir, line.Name, data)
		line.InforceLayout = filepath.Join(dir, line.Name, lay)
		future, err := pl.engine.Rolled(delta)
		if err != nil {
			t.Fatal(err)
		}
		// AddDate on month ends can spill into the following month: start at day1.
		date := time.Date(origin.Year(), origin.Month(), 1, 0, 0, 0, 0, origin.Location()).AddDate(0, month+1, 0).AddDate(0, 0, -1)
		sh.settings.ValuationDate = date
		next, err := prepareLine(line, sh)
		if err != nil {
			t.Fatal(err)
		}
		next.engine = future
		step := run(next, sh)
		step.Months = month
		if diff := monthlyDiff(steps[0].Total, step.Total, steps[0].Engine.Months(), month, 1e-9); diff != "" {
			t.Fatalf("restart at %d:\n%s", month, diff)
		}
		steps = append(steps, step)
		pl = next
		previous = month
	}
	return steps
}

// repairIndexedFixture freezes ordinary shipped fixture inputs in a temporary
// one-record run. The supplied strategy precedes the unchanged other strategies.
func repairIndexedFixture(t *testing.T, product, strategy string, overrides map[string]string) (*preparedLine, shared) {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	tables, err := filepath.Abs("../../tables")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(td, "liability_assumptions_"+product+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(raw), "../tables/", tables+"/")
	for _, f := range []string{"interest_scenarios_3.yaml", "interest_scenarios.yaml", "index_scenarios.yaml", "ul_coi_select_ultimate.csv", "ul_sc_per_1000.csv", "ulsg_coi.csv"} {
		text = strings.ReplaceAll(text, " "+f, " "+filepath.Join(td, f))
	}
	text = strings.Replace(text, "  strategies:\n", "  strategies:\n"+strategy, 1)
	dir := t.TempDir()
	basis := filepath.Join(dir, "basis.yaml")
	if err := os.WriteFile(basis, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(td, "modelpoints_"+product+".csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(f).ReadAll()
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{"id": "repair", "issue_date": "2025-01-01", "policy_count": "1", "account_value": "10000", "strategies": "STRESS", "strategy_values": "10000", "modal_premium": "0"}
	for k, v := range overrides {
		values[k] = v
	}
	for k, v := range values {
		found := false
		for i, h := range rows[0] {
			if h == k {
				rows[1][i] = v
				found = true
				break
			}
		}
		if !found {
			rows[0] = append(rows[0], k)
			rows[1] = append(rows[1], v)
		}
	}
	inforce := filepath.Join(dir, "inforce.csv")
	out, err := os.Create(inforce)
	if err != nil {
		t.Fatal(err)
	}
	w := csv.NewWriter(out)
	w.WriteAll(rows[:2])
	if err := w.Error(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	proj := fmt.Sprintf("valuation_date: 2025-12-31\nhorizon_years: 4\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n  - name: repair\n    product: %s\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n", product, inforce, filepath.Join(td, "inforce", "actuarigo_"+product+".yaml"), basis)
	path := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(path, []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
	sh, lines, err := load(Options{Projection: withFixtureScenarios(t, path), Nonforfeiture: "none", Financials: "none", Workers: 1, Batch: 100, Log: io.Discard}, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	pl, err := prepareLine(lines[0], sh)
	if err != nil {
		t.Fatal(err)
	}
	return pl, sh
}
