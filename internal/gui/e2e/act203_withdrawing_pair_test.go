//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// act203Projection is a fixed indexed annuity with a lifetime income
// rider whose policies hold two strategies, some already withdrawing.
const act203Projection = `valuation_date: 2026-01-31
horizon_years: 20
time_step: monthly
scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}
lines_of_business:
  - {name: fia, product: fia, inforce: two.csv, inforce_layout: inforce/two.yaml, assumptions: fia_glwb.yaml, reserve_method: pv_cash_flows}
`

// GLWB withdrawing values (ACT-203, K45): Value takes the pair, one entry
// per account, and runs as the same pair read from a column; Table and
// Varies by, which no format takes for a list, are not offered.
func TestGLWBWithdrawingValuesPair(t *testing.T) {
	e := newEnvWith(t, act203Projection)
	raw, _ := os.ReadFile(filepath.Join(e.td, "modelpoints_fia_glwb.csv"))
	data := ""
	for i, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		switch {
		case i == 0:
			data = l + ",wd_n,wd_base,wd_pay,wd_vals,wd_reached,wd_min\n"
		case strings.HasPrefix(l, "ROLLUP_F58,") || strings.HasPrefix(l, "RATCHET_F62,"):
			data += l + ",5,114000,5000,60000|45000,0.2,80000\n"
		}
	}
	os.WriteFile(filepath.Join(e.td, "two.csv"), []byte(data), 0o644)
	std, _ := os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_fia_glwb.yaml"))
	format := filepath.Join(e.td, "inforce", "two.yaml")
	mapped := strings.TrimRight(string(std), "\n") + "\n  glwb_withdrawing_policies: {column: wd_n}\n  glwb_withdrawing_base: {column: wd_base}\n  glwb_withdrawing_amount: {column: wd_pay}\n  glwb_withdrawing_values: {column: wd_vals}\n  glwb_utilization_reached: {column: wd_reached}\n  glwb_withdrawing_minimum_cash_value: {column: wd_min}\n"
	os.WriteFile(format, []byte(mapped), 0o644)
	out := t.TempDir()
	proj := filepath.Join(e.td, "e2e_projection.yaml")
	if err := e.act112Run(proj, "fia", "", filepath.Join(out, "column")); err != nil {
		t.Fatal(err)
	}

	const page, key = "/product/fia/riders", "glwb_withdrawing_values"
	e.listSources(page, key)
	// One number with a thousands comma is not two accounts' values.
	e.listValue(page, key, format, "60,000", "60000", "60000")
	e.listValue(page, key, format, "60000|", "60000|45000", "60000|45000")
	for _, mp := range policiesOf(t, format, filepath.Join(e.td, "two.csv")) {
		if w := mp.AccountValue.GLWB.Withdrawing; w == nil || !reflect.DeepEqual(w.Values, []float64{60000, 45000}) {
			t.Errorf("%s reads %+v", mp.ID, w)
		}
	}
	e.noErrors("GLWB withdrawing values")
	if err := e.act112Run(proj, "fia", "", filepath.Join(out, "value")); err != nil {
		t.Fatal(err)
	}
	if d := act112SameOutputs(t, filepath.Join(out, "column"), filepath.Join(out, "value")); d != "" {
		t.Errorf("the pair typed does not run as the pair in the file:\n%s", d)
	}
}
