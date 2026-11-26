package runner

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pvReserve is the reserve method name pv_cash_flows writes at a rate.
const pvReserve = "PV of future net cash flows at "

// checkReserveIsPV checks each policy's opening pv_cash_flows reserve is
// its pv_outgo_less_premiums, to the written figures' rounding, and that
// its reserve_method is want; it returns the opening reserves by policy.
func checkReserveIsPV(t *testing.T, path, want string) map[string]float64 {
	t.Helper()
	tb := readOut(t, path)
	out := map[string]float64{}
	for r := range tb.rows {
		if m := tb.str(r, "reserve_method"); m != want {
			t.Errorf("%s row %d: reserve_method %q, want %q", path, r+1, m, want)
		}
		pv, res := tb.num(r, "pv_outgo_less_premiums"), tb.num(r, "opening_reserve")
		if math.Abs(pv-res) > max(1e-9*math.Abs(res), 2e-6) {
			t.Errorf("%s row %d: opening reserve %.6f, pv_outgo_less_premiums %.6f", path, r+1, res, pv)
		}
		out[tb.rows[r][0]] = res
	}
	if len(out) == 0 {
		t.Fatalf("%s: no policies", path)
	}
	return out
}

// Every line with a pv_cash_flows reserve, of every product the stress run
// holds, opens at its pv_outgo_less_premiums per policy: the reserve is at
// the line's own discount_rate.
func TestPVReserveIsPVOutgo(t *testing.T) {
	out := stressOutputs(t)
	n := 0
	for _, line := range stressLines(t, out) {
		path := filepath.Join(out, line, "policy_summary.csv")
		tb := readOut(t, path)
		if len(tb.rows) == 0 || !strings.HasPrefix(tb.str(0, "reserve_method"), pvReserve) {
			continue
		}
		checkReserveIsPV(t, path, tb.str(0, "reserve_method"))
		n++
	}
	if n < 20 {
		t.Fatalf("%d stress lines hold a pv_cash_flows reserve", n)
	}
}

// Two lines at 4% and 5% share one reserve file: each line's reserve is at
// its own rate, the run log names both, and ALL's label is by line.
func TestPVReserveSharedFileByLine(t *testing.T) {
	td := td(t)
	base := filepath.Join(td, "liability_assumptions.yaml") // 5%
	dir := t.TempDir()
	line := func(name, assumptions string) string {
		return "  - {name: " + name + ", product: preneed, inforce: " + filepath.Join(td, "modelpoints.csv") + ", inforce_layout: " +
			filepath.Join(td, "inforce/actuarigo_standard.yaml") + ", assumptions: " + assumptions + "}\n"
	}
	proj := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"+
		line("at4", basisAt(t, base, 0.04))+line("at5", base)), 0o644); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	o := Options{Projection: proj, Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none", Financials: "../../testdata/financials.yaml",
		Out: filepath.Join(dir, "out"), PolicySummary: true, Workers: 1, Log: &log}
	runOK(t, o)
	at4 := checkReserveIsPV(t, filepath.Join(o.Out, "at4", "policy_summary.csv"), pvReserve+"4%")
	at5 := checkReserveIsPV(t, filepath.Join(o.Out, "at5", "policy_summary.csv"), pvReserve+"5%")
	for id, r := range at4 {
		if r == at5[id] {
			t.Errorf("policy %s: the same opening reserve %v at 4%% and 5%%", id, r)
		}
	}
	for _, want := range []string{"reserves    " + pvReserve + "4%  (", "reserves    " + pvReserve + "5%  (", "reserves by line (at4: " + pvReserve + "4%; at5: " + pvReserve + "5%)"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the run log has no %q:\n%s", want, log.String())
		}
	}
	all := summaryRows(t, filepath.Join(o.Out, "aggregate_summary.csv"))
	if got := all["ALL"]["reserve_basis"]; got != "(by line)" {
		t.Errorf("company ALL reserve_basis %q, want (by line)", got)
	}
	if got := summaryRows(t, filepath.Join(o.Out, "at4", "aggregate_summary.csv"))["ALL"]["reserve_basis"]; got != pvReserve+"4%" {
		t.Errorf("line at4 reserve_basis %q", got)
	}
}

// A sensitivity that moves a line's discount_rate moves its reserve with
// it: the sensitivity's reserve is at the sensitivity's rate.
func TestPVReserveFollowsSensitivityRate(t *testing.T) {
	td := td(t)
	dir := t.TempDir()
	up := filepath.Join(dir, "disc_up_50bp.yaml")
	if err := os.WriteFile(up, []byte("format_version: 2\n\nextends: "+filepath.Join(td, "liability_assumptions.yaml")+"\nbasis_name: \"preneed disc_up_50bp\"\ndiscount_rate: 0.055\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sens := filepath.Join(dir, "sens.yaml")
	if err := os.WriteFile(sens, []byte("sensitivities:\n  - name: disc_up_50bp\n    lines:\n      preneed: "+up+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	o := Options{Projection: ledgerProjection(t, ""), Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none", Financials: "../../testdata/financials.yaml",
		Sensitivities: sens, Out: filepath.Join(dir, "out"), PolicySummary: true, Workers: 1, Log: &log}
	runOK(t, o)
	base := checkReserveIsPV(t, filepath.Join(o.Out, "preneed", "policy_summary.csv"), pvReserve+"5%")
	moved := checkReserveIsPV(t, filepath.Join(o.Out, "sensitivities", "disc_up_50bp", "preneed", "policy_summary.csv"), pvReserve+"5.5%")
	for id, r := range base {
		if r == moved[id] {
			t.Errorf("policy %s: discount_rate +0.5%% leaves the opening reserve at %v", id, r)
		}
	}
	if got := summaryRows(t, filepath.Join(o.Out, "sensitivities", "disc_up_50bp", "aggregate_summary.csv"))["ALL"]["reserve_basis"]; got != pvReserve+"5.5%" {
		t.Errorf("the sensitivity's company reserve_basis %q, want at 5.5%%", got)
	}
}
