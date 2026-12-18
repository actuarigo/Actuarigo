package period

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// Whether a close reads the model's assets comes from its plans' steps
// (plan.ReadsHoldings): EBS and US statutory read holdings, IFRS 17 none.
func TestSelectionReadsAssetsFromPlans(t *testing.T) {
	store := t.TempDir()
	for basis, reads := range map[string]bool{"ebs": true, "us_stat": true, "ifrs17": false} {
		setup := reporting.Setup{Bases: []string{basis}}
		plans, err := compile.LoadPlans(setup, compile.StoreBuiltins(store))
		if err != nil {
			t.Fatalf("%s: %v", basis, err)
		}
		if got := plan.ReadsHoldings(plans); got != reads {
			t.Errorf("%s reads holdings: %v, want %v", basis, got, reads)
		}
		sel := Selection(projection.Settings{}, setup, plans)
		if got := sel != nil && sel.NoAssets; got == reads {
			t.Errorf("%s: selection %+v", basis, sel)
		}
	}
}

// On the starter model, holdings maturing by 2026-03-31 still stop the EBS
// and US statutory closes of that date, with the same message as before;
// the IFRS 17 valuation of the same model, which reads no assets, creates
// the close (page walk 2026-12-08, rank 5).
func TestMaturedHoldingsStopOnlyClosesReadingThem(t *testing.T) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	scratch := t.TempDir()
	if err := os.Symlink(filepath.Join(repo, "tables"), filepath.Join(scratch, "tables")); err != nil {
		t.Fatal(err)
	}
	model := filepath.Join(scratch, "examples", "starter", "model")
	if err := os.CopyFS(model, os.DirFS(filepath.Join(repo, "examples", "starter", "model"))); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(model, "config")
	projFile := filepath.Join(cfg, "projection.yaml")
	raw, err := os.ReadFile(projFile)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(raw), "valuations:", "valuations:\n  - {name: bermuda_ifrs17, file: bermuda/ifrs17.yaml}", 1)
	if err := os.WriteFile(projFile, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	ifrs17 := `format_version: 1
basis: ifrs17
entities: [bermuda]
first_valuation_date: 2025-12-31
horizon_years: 45
closes: ifrs17_closes
settings:
  current_curve: rf
at_close:
  2025-12-31: {market: market.yaml}
`
	if err := os.WriteFile(filepath.Join(cfg, "bermuda", "ifrs17.yaml"), []byte(ifrs17), 0o600); err != nil {
		t.Fatal(err)
	}
	m := Model{Projection: projFile, Financials: "none", Nonforfeiture: "none"}
	set, err := projection.LoadSettings(projFile)
	if err != nil {
		t.Fatal(err)
	}
	open := func(name string) *Folder {
		t.Helper()
		setup, err := LoadValuation(set, name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := Open(setup, projFile, Options{Version: "test", Workers: 2})
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	for _, name := range []string{"bermuda_ebs", "us_stat"} {
		_, err := open(name).New(m, "2026-03-31", "")
		if err == nil || !strings.Contains(err.Error(), "structure: the holdings do not load") || !strings.Contains(err.Error(), "on or before the valuation date") {
			t.Errorf("%s: a holding matured by the close date: %v", name, err)
		}
	}
	if _, err := open("bermuda_ifrs17").New(m, "2026-03-31", ""); err != nil {
		t.Errorf("IFRS 17, stopped by holdings it does not read: %v", err)
	}
}
