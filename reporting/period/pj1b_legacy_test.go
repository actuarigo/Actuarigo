package period

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// PJ1b §3, option (a): in a US statutory valuation the legacy formula
// reserve reads a product's statutory_basis, never its reserve_method. The
// coinsured whole life line with no statutory_basis and reserve_method:
// pv_cash_flows is not valued on the legacy reserve (left out as a product
// the chapter has no method for, nothing waiting on it), while its
// treaty's ceded reserve, which the valuation projects on the product's own
// method, is the present value one.
func TestUSStatLegacyIgnoresReserveMethod(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model, setup, _ := usStatFixture(t)
	raw, err := os.ReadFile(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	const was = "    reserve_method: us_stat\n    statutory_basis: ../../us_stat/fixture_basis.yaml\n    reinsurance: ../../us_stat/fixture_reinsurance_wl.yaml\n"
	if !strings.Contains(string(raw), was) {
		t.Fatal("the us_wl line's reserve keys not found in the fixture")
	}
	text := strings.Replace(string(raw), was, "    reserve_method: pv_cash_flows\n    reinsurance: ../../us_stat/fixture_reinsurance_wl.yaml\n", 1)
	if err := os.WriteFile(model.Projection, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}

	folder := open(t, setup, model)
	p, err := folder.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil || len(run.Failed) > 0 {
		t.Fatalf("run %+v %v", run, err)
	}
	for _, node := range []string{"us_stat/legacy.reserve_pre/block=life", "us_stat/legacy.credit/block=life", "us_stat/legacy.reserve/block=life"} {
		got := lineReserves(t, p.Dir, node)
		if v, ok := got["us_wl"]; ok {
			t.Errorf("%s values us_wl (%v) with no statutory_basis", node, v)
		}
		if _, ok := got["us_term"]; !ok {
			t.Errorf("%s lost the lines that have a statutory_basis: %v", node, got)
		}
	}
	// Left out as a product the legacy chapter has no method for: counted
	// as records not valued, nothing waits on it, and the block's legacy
	// balance is its other lines' sum.
	for _, s := range run.Open {
		if strings.Contains(s, "us_wl") || strings.Contains(s, "no legacy reserve basis") {
			t.Errorf("a requirement waits on us_wl: %s", s)
		}
	}
	req := readText(t, filepath.Join(p.Dir, "requirements.yaml"))
	if !strings.Contains(req, "whole life record") || !strings.Contains(req, "not valued: no legacy reserve basis is given.") {
		t.Errorf("requirements do not count us_wl's records as not valued:\n%s", req)
	}
	sum := 0.0
	for _, v := range lineReserves(t, p.Dir, "us_stat/legacy.reserve_pre/block=life") {
		sum += v
	}
	if got := scalar(t, p.Dir, "us_stat/legacy_reserve_pre/block=life"); !near(got, sum) || got == 0 {
		t.Errorf("the life block's legacy reserve %v, its valued lines' %v", got, sum)
	}

	// The treaty's ceded reserve: the valuation projects us_wl on its
	// reserve_method, as a projection does.
	project := func(o runner.Options) float64 {
		t.Helper()
		o.Projection, o.Nonforfeiture, o.Financials, o.Workers, o.Store = model.Projection, "none", "none", 1, t.TempDir()
		m, err := runner.LoadModel(o)
		if err != nil {
			t.Fatal(err)
		}
		v, err := m.ProjectLine(context.Background(), runner.LineRun{Line: "us_wl"})
		if err != nil {
			t.Fatal(err)
		}
		return v.Total().OpeningReserveCredit
	}
	valuation := project(runner.Options{Valuation: true, StatutoryValuation: true})
	projection := project(runner.Options{})
	if valuation != projection || valuation == 0 {
		t.Errorf("us_wl's ceded reserve in the valuation %v, in a projection on pv_cash_flows %v", valuation, projection)
	}
}
