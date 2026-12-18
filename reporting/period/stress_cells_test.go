package period

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
)

// cellsPlan is a test plan over the IFRS 17 fixture: a base run per block,
// a run of two assumption cells (declared stresses, each with a shock per
// entity) over the lines whose per-line method is stressed, and each read
// by pv_at_curve: the cell's own lines as <step>.<cell>.
const cellsPlan = `format_version: 1
regime: ifrs17
label: Cells (test)
vetting: {status: unvetted, note: "A test plan."}
stresses:
  - {name: lapse_up, shock_setting: lapse_shock, change: {target: lapse.scalar, operator: times, direction: up}}
  - {name: mortality_up, shock_setting: mortality_shock, change: {target: mortality.scalar, operator: times, direction: up}}
settings:
  - {name: current_curve, kind: text, values_from: market.curves, label: Current discount curve}
  - {name: lapse_shock, kind: rate, per: entity, min: 0, label: Lapse shock}
  - {name: mortality_shock, kind: rate, per: entity, min: 0, label: Mortality shock}
  - {name: method, kind: choice, per: line, values: [stressed, supplied], default: stressed, label: Method}
steps:
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: market, kind: snapshot, source: market, curves: [setting.current_curve]}
  - {id: base, kind: run, per: block}
  - {id: stressed, kind: run, per: block, assumption_cells: [lapse_up, mortality_up], scope: {line_setting: {method: stressed}}}
  - {id: pv_base, kind: derived, per: block, fn: pv_at_curve, of: [base], args: {curve: market.setting.current_curve}}
  - {id: pv_lapse, kind: derived, per: block, fn: pv_at_curve, of: [stressed.lapse_up], args: {curve: market.setting.current_curve}}
  - {id: pv_mortality, kind: derived, per: block, fn: pv_at_curve, of: [stressed.mortality_up], args: {curve: market.setting.current_curve}}
output: matrix
movements: []
`

// cellsModel is an IFRS 17 fixture (sub as ifrs17Fixture's) valued by the
// cells plan with the valuation file's settings extra.
func cellsModel(t *testing.T, sub, extra string) Model {
	t.Helper()
	model, _, dir := ifrs17Fixture(t, sub)
	pdir := filepath.Join(dir, "regimes", "cells")
	write(t, filepath.Join(pdir, "plan.yaml"), cellsPlan)
	valuation := filepath.Join(dir, "valuations", "ifrs17.yaml")
	rel, err := filepath.Rel(filepath.Dir(valuation), pdir)
	if err != nil {
		t.Fatal(err)
	}
	raw := strings.Replace(readText(t, valuation), "basis: ifrs17", "basis: "+filepath.ToSlash(rel), 1)
	raw = strings.Replace(raw, "settings:\n", "settings:\n"+extra, 1)
	if i := strings.Index(raw, "\nifrs17:"); i >= 0 {
		raw = raw[:i+1] // the built-in's own key goes with it
	}
	write(t, valuation, raw)
	return model
}

// runLCFKeys are a run's projection nodes' keys.
func runLCFKeys(run *RunResult) map[string]bool {
	out := map[string]bool{}
	for _, n := range run.Report.Nodes {
		if strings.HasPrefix(n.ID, "lcf/") {
			out[string(n.Key)] = true
		}
	}
	return out
}

// A run's assumption cells with no solve are read one at a time
// (<step>.<cell>): a cell's declared stress takes its shock at the block's
// entity; a stress no line of the block takes (a payout annuity's lapses)
// and a stress with no shock project nothing more, their lines the base
// run's by key; a scope by a per-line setting leaves a line out of the
// cells' runs (IF2c §0.2, §2.1).
func TestStressCellsRead(t *testing.T) {
	t.Run("payout", func(t *testing.T) {
		_, _, base := ifrs17Close(t, cellsModel(t, "payout", ""))
		model := cellsModel(t, "payout", "  lapse_shock: 0.5\n")
		_, p, run := ifrs17Close(t, model)
		if len(run.Open) > 0 || len(run.Failed) > 0 {
			t.Fatalf("open %v failed %v", run.Open, run.Failed)
		}
		pv := scalar(t, p.Dir, "ifrs17/pv_base/block=payout")
		for _, cell := range []string{"pv_lapse", "pv_mortality"} {
			if got := scalar(t, p.Dir, "ifrs17/"+cell+"/block=payout"); got != pv {
				t.Errorf("%s %.2f, the base's %.2f", cell, got, pv)
			}
		}
		if got, want := runLCFKeys(run), runLCFKeys(base); len(got) != len(want) {
			t.Errorf("%d projections with the lapse shock, %d without: a stress the line does not take projected again", len(got), len(want))
		}
	})
	t.Run("mixed", func(t *testing.T) {
		model := cellsModel(t, "", "  lapse_shock: {entities: {ifrs_co: 0.5}}\n  method: {lines: {spia: supplied}}\n")
		_, p, run := ifrs17Close(t, model)
		if len(run.Open) > 0 || len(run.Failed) > 0 {
			t.Fatalf("open %v failed %v", run.Open, run.Failed)
		}
		base := scalar(t, p.Dir, "ifrs17/pv_base/block=general")
		lapse := scalar(t, p.Dir, "ifrs17/pv_lapse/block=general")
		mortality := scalar(t, p.Dir, "ifrs17/pv_mortality/block=general")
		if lapse == mortality {
			t.Errorf("the lapse cell %.2f is the unstressed cell's", lapse)
		}
		// The spia line is out of the cells' runs: the unstressed cell is
		// the base less the spia line.
		cell := reportResult(t, run.Report, "ifrs17/stressed/stress=mortality_up/block=general")
		if _, ok := cell.Lines["spia"]; ok {
			t.Errorf("the spia line (method supplied) is in the cells' runs")
		}
		for _, l := range []string{"term", "wl"} {
			if _, ok := cell.Lines[l]; !ok {
				t.Errorf("line %s is not in the cells' runs", l)
			}
		}
		if math.Abs(base-mortality) < 0.005 {
			t.Errorf("the cells' run %.2f keeps the spia line (the base %.2f)", mortality, base)
		}
	})
}
