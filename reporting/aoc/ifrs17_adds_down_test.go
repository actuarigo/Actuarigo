package aoc

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// ifrs17ClosesDir holds the frozen close files the pages' add-down test
// reads (internal/gui TestIFRS17ReconciliationsAddDown; its README.md).
const ifrs17ClosesDir = "../../testdata/reporting/ifrs17_closes"

// ifrs17CloseFiles are the close's files the IFRS 17 pages read.
var ifrs17CloseFiles = []string{compile.IFRS17StatementFile, compile.IFRS17ReconciliationFile, compile.IFRS17GroupsFile, compile.IFRS17DisclosuresFile}

// reconciliationAddsDown checks both reconciliations of a close's
// ifrs17_reconciliation.csv add down: for every table, level and group
// (entity, block, product, issue year, profitability, coverage), in every
// amount column, the opening plus every row is the closing, to the cent.
// Every row of the file is a row that adds (none is a part of another:
// no "Of which" row).
func reconciliationAddsDown(t *testing.T, where, path string) {
	t.Helper()
	cols := map[string][]string{
		compile.IFRS17Reconcile100: {"lrc_excluding_loss_component", "loss_component", "liability_for_incurred_claims"},
		compile.IFRS17Reconcile101: {"pv_future_cash_flows", "risk_adjustment", "csm"},
	}
	type group struct {
		sum, closing []float64
		opened, shut bool
	}
	groups := map[string]*group{}
	var order []string
	for _, r := range csvRows(t, path) {
		cs, ok := cols[r["table"]]
		if !ok {
			continue
		}
		if strings.HasPrefix(r["row"], "Of which") {
			t.Errorf("%s: the file has an of-which row %q", where, r["row"])
		}
		k := strings.Join([]string{r["table"], r["level"], r["entity"], r["block"], r["product"], r["issue_year"], r["profitability"], r["coverage"]}, "|")
		g := groups[k]
		if g == nil {
			g = &group{sum: make([]float64, len(cs)), closing: make([]float64, len(cs))}
			groups[k] = g
			order = append(order, k)
		}
		for j, c := range cs {
			x := 0.0
			if v := strings.TrimSpace(r[c]); v != "" {
				var err error
				if x, err = yamlx.ParseFinite(v); err != nil {
					t.Fatalf("%s %s %q %s: %v", where, k, r["row"], c, err)
				}
			}
			switch r["row"] {
			case compile.RowClosing:
				g.closing[j] = x
			default:
				g.sum[j] += x
			}
		}
		switch r["row"] {
		case compile.RowOpening:
			g.opened = true
		case compile.RowClosing:
			g.shut = true
		}
	}
	if len(order) == 0 {
		t.Fatalf("%s: no reconciliation rows", where)
	}
	for _, k := range order {
		g := groups[k]
		if !g.opened || !g.shut {
			t.Errorf("%s %s: opening %v, closing %v", where, k, g.opened, g.shut)
		}
		for j := range g.sum {
			if math.Abs(g.sum[j]-g.closing[j]) > 0.005 {
				t.Errorf("%s %s column %d: opening plus the rows %.6f, the closing %.6f", where, k, j, g.sum[j], g.closing[j])
			}
		}
	}
}

// recordCloses copies each close's files the pages read into
// testdata/reporting/ifrs17_closes/<chain>/<date>/ (IFRS17_CLOSES_RECORD=1).
func recordCloses(t *testing.T, chain string, ps []*period.Period) {
	t.Helper()
	if os.Getenv("IFRS17_CLOSES_RECORD") != "1" {
		return
	}
	for _, p := range ps {
		to := filepath.Join(ifrs17ClosesDir, chain, p.Date)
		if err := os.MkdirAll(to, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, f := range ifrs17CloseFiles {
			raw, err := os.ReadFile(filepath.Join(p.Dir, f))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(to, f), raw, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// TestIFRS17ReconciliationsAddDown: the IFRS 17 fixtures' chains (the
// mixed case's four closes, the payout case's three, the two-entity model's
// December and March entities) and the starter's two frozen closes write
// reconciliations that add down from the opening to the closing in every
// column at every level, every row a row that adds. IFRS17_CLOSES_RECORD=1
// freezes the chains' close files for the pages' test.
func TestIFRS17ReconciliationsAddDown(t *testing.T) {
	chains := map[string][]*period.Period{"mixed": mixedStatements(t).ps, "payout": payoutStatements(t).ps}
	if !testing.Short() {
		two := ifrsTwoAcceptance(t)
		chains["two_entities_dec"], chains["two_entities_mar"] = two.dec.ps, two.mar.ps
	}
	for chain, ps := range chains {
		for _, p := range ps {
			reconciliationAddsDown(t, chain+" "+p.Date, filepath.Join(p.Dir, compile.IFRS17ReconciliationFile))
		}
		recordCloses(t, chain, ps)
	}
	starter, err := filepath.Glob(filepath.Join(ifrs17ClosesDir, "starter", "*", compile.IFRS17ReconciliationFile))
	if err != nil || len(starter) != 2 {
		t.Fatalf("the starter's frozen closes: %v %v", starter, err)
	}
	for _, f := range starter {
		reconciliationAddsDown(t, "starter "+filepath.Base(filepath.Dir(f)), f)
	}
}
