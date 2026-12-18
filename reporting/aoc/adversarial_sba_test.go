//go:build audit

package aoc

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
)

func TestAuditSBA07SamePathScenarioCSV(t *testing.T) {
	was := runner.StoreAnyBuild(true)
	defer runner.StoreAnyBuild(was)
	f, model, dir := ebsChain(t, false)
	market := filepath.Join(dir, "reporting/market.yaml")
	data := filepath.Join(dir, "reporting/audit.csv")
	write(t, filepath.Join(dir, "reporting/audit.yaml"), "name: audit\nfile: {path: audit.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors: [{tenor: 1y, column: 1y}, {tenor: 10y, column: 10y}]\n")
	write(t, market, ebsRead(t, market)+"shock_sets:\n  bma_sba: {file: audit.yaml}\n")
	update := func(r float64) { write(t, data, fmt.Sprintf("scenario,time,1y,10y\n1,0,%g,%g\n", r, r)) }
	update(.01)
	ctx := context.Background()
	jan, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jan.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if err := jan.Sign("audit"); err != nil {
		t.Fatal(err)
	}
	update(.08)
	apr, err := f.New(model, "2026-04-30", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	run, err := apr.Run(ctx)
	if err != nil || len(run.Failed) > 0 {
		t.Fatalf("April %+v %v", run, err)
	}
	const sba = "ebs/bel_sba/block=deal_7"
	val := func(id string) float64 {
		r := ebsResult(t, run.Report, id)
		if r.NotComputed != "" || len(r.Scalars) == 0 {
			t.Fatalf("%s: %+v", id, r)
		}
		return r.Scalars[0].Value
	}
	pre, risk, closing := val("aoc/ebs/"+NonEconomic+"/"+sba), val("aoc/ebs/"+EconomicRiskFree+"/"+sba), val(sba)
	if math.Abs(risk-pre) < .01 && math.Abs(closing-pre) > .01 {
		t.Errorf("same-path +700bps change missing on risk-free rung: before %.5f, risk-free %.5f, close %.5f", pre, risk, closing)
	}
}
func TestAuditSBA14SwitchToStandard(t *testing.T) {
	was := runner.StoreAnyBuild(true)
	defer runner.StoreAnyBuild(was)
	f, model, dir := ebsChain(t, false)
	ctx := context.Background()
	jan, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := jan.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	lc := ebsResult(t, run.Report, "ebs/lapc/block=deal_7")
	if len(lc.Scalars) == 0 || lc.Scalars[0].Value == 0 {
		t.Fatal("nonzero opening lapse-cost control missing")
	}
	if err := jan.Sign("audit"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "reporting/setup.yaml")
	write(t, path, strings.Replace(ebsRead(t, path), "bel_method: {default: standard, blocks: {deal_7: sba}}", "bel_method: standard", 1))
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	f, err = period.Open(setup, model.Projection, period.Options{Version: "test", Workers: 1, Ladder: Runner{}})
	if err != nil {
		t.Fatal(err)
	}
	apr, err := f.New(model, "2026-04-30", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	run, err = apr.Run(ctx)
	if err != nil || len(run.Failed) > 0 {
		t.Fatalf("April %+v %v", run, err)
	}
	close := ebsResult(t, run.Report, "ebs/bel/block=deal_7")
	if len(close.Scalars) == 0 {
		t.Fatal("standard BEL missing")
	}
	if err := apr.Sign("audit"); err != nil {
		t.Errorf("cannot sign after approach switch: %v, open=%+v", err, run.Open)
	}
}

// At the dependency layer, linked market scenario content at an existing
// path must move with the close's bma_sba declaration even when the YAML's
// bytes do not change.
func TestAuditSBA07SamePathScenarioInput(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	save := func(s string) store.Hash {
		h, err := put(st, []byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	market := save("valuation_date: 2026-01-31\ncurves:\n  - {name: rf, values: {1y: 0.01, 10y: 0.02}}\nshock_sets:\n  bma_sba: {file: scenarios/layout.yaml}\n")
	layout := save("name: given\nfile: {path: rates.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors: [{tenor: 1y, column: 1y}]\n")
	old, new := save("scenario,time,1y\n1,0,0.01\n"), save("scenario,time,1y\n1,0,0.08\n")
	mk := func(h store.Hash) InputSet {
		return InputSet{files: map[string]entry{
			"market.yaml":           {hash: market, roles: []string{period.RoleInput + "market"}},
			"scenarios/layout.yaml": {hash: layout, roles: []string{period.RoleNamed}},
			"scenarios/rates.csv":   {hash: h, roles: []string{period.RoleNamed}},
		}}
	}
	got, _, err := economicMarket(st, mk(old), mk(new), []string{"rf"}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if h := got.files["scenarios/rates.csv"].hash; h != new {
		t.Errorf("same-path data hash %s kept on risk-free row, expected closing %s (opening %s)", h, new, old)
	}
}
