package runner

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol*math.Max(1, math.Abs(b)) }

// handResult is a line's aggregates by hand: two groups and ALL over three
// months.
func handResult() projection.RunResult {
	res := projection.RunResult{Groups: map[string]*projection.Aggregate{}}
	for k, v := range map[string][]float64{"A": {200, 210, 190, 150}, "B": {50, 40, 30, 20}} {
		g := projection.NewAggregate(3)
		g.OpeningReserve = v[0]
		copy(g.Reserves, v[1:])
		g.Premiums[0], g.OpeningCashValue = 7, 3
		res.Groups[k] = g
	}
	all := projection.NewAggregate(3)
	all.Merge(res.Groups["A"])
	all.Merge(res.Groups["B"])
	res.Groups[projection.TotalGroup] = all
	return res
}

func ledgerOf(t *testing.T, body string) *Ledger {
	t.Helper()
	p := filepath.Join(t.TempDir(), "ledger.csv")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := LoadLedger(p)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// The factor is the ledger reserve over the projected opening reserve; it
// scales the group's whole path and opening reserve, ALL is the sum of
// the scaled groups, and nothing else moves.
func TestAnchorReserves(t *testing.T) {
	res := handResult()
	led := ledgerOf(t, "group,reserve\nA,240\nB,45\nC,999\n")
	factors, err := anchorReserves(&res, led, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if factors["A"] != 1.2 || factors["B"] != 0.9 || len(factors) != 2 {
		t.Fatalf("factors %v, want A 1.2, B 0.9 (C, in the ledger only, is not a projection group)", factors)
	}
	a, b, all := res.Groups["A"], res.Groups["B"], res.Groups[projection.TotalGroup]
	if !near(a.OpeningReserve, 240, 1e-15) || !near(b.OpeningReserve, 45, 1e-15) || !near(a.Reserves[2], 180, 1e-15) || !near(b.Reserves[0], 36, 1e-15) {
		t.Fatalf("scaled: A %v %v, B %v %v", a.OpeningReserve, a.Reserves, b.OpeningReserve, b.Reserves)
	}
	if all.OpeningReserve != a.OpeningReserve+b.OpeningReserve {
		t.Fatalf("ALL opening %v, want the sum of the groups", all.OpeningReserve)
	}
	for k := range all.Reserves {
		if all.Reserves[k] != a.Reserves[k]+b.Reserves[k] {
			t.Fatalf("ALL month %d reserve %v, want the sum of the groups %v", k, all.Reserves[k], a.Reserves[k]+b.Reserves[k])
		}
	}
	if all.Premiums[0] != 14 || all.OpeningCashValue != 6 || a.OpeningCashValue != 3 {
		t.Fatal("anchoring moved something other than the reserves")
	}

	// Given factors (a base run's) are applied as they are.
	res = handResult()
	if _, err := anchorReserves(&res, led, false, map[string]float64{"A": 2, "B": 1}); err != nil {
		t.Fatal(err)
	}
	if res.Groups["A"].OpeningReserve != 400 || res.Groups[projection.TotalGroup].OpeningReserve != 450 {
		t.Fatalf("base factors: A %v, ALL %v", res.Groups["A"].OpeningReserve, res.Groups[projection.TotalGroup].OpeningReserve)
	}
	if _, err := anchorReserves(&res, led, false, map[string]float64{"A": 2}); err == nil || !strings.Contains(err.Error(), `group "B" is not in the base run`) {
		t.Fatalf("a group the base run lacks: %v", err)
	}
}

// A group the ledger lacks is an error, unless anchor_missing_groups:
// unscaled leaves it at a factor of 1; a projected reserve of 0 or less
// cannot be scaled to a nonzero ledger.
func TestAnchorMissingAndBadGroups(t *testing.T) {
	res := handResult()
	led := ledgerOf(t, "group,reserve,face\nA,240,1\nB,,2\n") // B has no reserve
	if _, err := anchorReserves(&res, led, false, nil); err == nil || !strings.Contains(err.Error(), `group "B" is in the projection but has no reserve in the ledger`) {
		t.Fatalf("missing group: %v", err)
	}
	factors, err := anchorReserves(&res, led, true, nil)
	if err != nil || factors["B"] != 1 || res.Groups["B"].OpeningReserve != 50 || res.Groups[projection.TotalGroup].OpeningReserve != 290 {
		t.Fatalf("unscaled: factors %v, err %v", factors, err)
	}

	res = handResult()
	res.Groups["B"].OpeningReserve = 0
	if _, err := anchorReserves(&res, ledgerOf(t, "group,reserve\nA,1\nB,45\n"), false, nil); err == nil || !strings.Contains(err.Error(), `group "B" has a projected opening reserve of 0.000000`) {
		t.Fatalf("zero projection: %v", err)
	}
	factors, err = anchorReserves(&res, ledgerOf(t, "group,reserve\nA,1\nB,0\n"), false, nil)
	if err != nil || factors["B"] != 1 {
		t.Fatalf("0 on 0: factors %v, err %v", factors, err)
	}
	if _, err := anchorReserves(&res, ledgerOf(t, "group,reserve\nA,-5\nB,0\n"), false, nil); err == nil || !strings.Contains(err.Error(), "negative ledger reserve") {
		t.Fatalf("negative ledger: %v", err)
	}
}

func TestLoadLedger(t *testing.T) {
	l := ledgerOf(t, "\ufeffGroup, reserve ,policies\nA1,100.5,3\nB2,,4\n")
	if v, ok := l.Value("A1", ledgerReserve); !ok || v != 100.5 {
		t.Fatalf("A1 reserve %v %v", v, ok)
	}
	if _, ok := l.Value("B2", ledgerReserve); ok || !l.HasGroup("B2") || l.HasGroup("C") {
		t.Fatal("blank cell or missing group read as given")
	}
	if !l.Has[ledgerReserve] || !l.Has[ledgerPolicies] || l.Has[ledgerFace] || !slices.Equal(l.Groups, []string{"A1", "B2"}) {
		t.Fatalf("columns %v, groups %v", l.Has, l.Groups)
	}
	dir := t.TempDir()
	for body, want := range map[string]string{
		"":                                    "the file is empty",
		"reserve\n1\n":                        `missing required column "group"`,
		"group,reserves\nA,1\n":               `unknown column "reserves"`,
		"group,face,face\nA,1,2\n":            `column "face" is given twice`,
		"group,face\nA,\"1,000\"\n":           `face "1,000" is not a number`,
		"group,face\nA,5%\n":                  `face "5%" is not a number`,
		"group,face\nA,1\nA,2\n":              `line 3: group "A" is given twice`,
		"group,face\n ,1\n":                   "line 2: group is blank",
		"group,face\nA,1,2\n":                 "wrong number of fields",
		"group,reserve,cash_value\nA,NaN,1\n": `reserve "NaN" is not a finite number`,
	} {
		p := filepath.Join(dir, "l.csv")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadLedger(p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", body, err, want)
		}
	}
}

// basisAt writes, into a temporary folder, a basis that extends base (a
// path) at discount rate rate: the pv_cash_flows reserve is at the line's
// rate, and a ledger or hand figure made at another rate keeps its rate.
func basisAt(t *testing.T, base string, rate float64) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "basis_at.yaml")
	if err := os.WriteFile(p, []byte(fmt.Sprintf("format_version: 2\n\nextends: %s\ndiscount_rate: %v\n", base, rate)), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// ledgerProjection writes a projection YAML with the preneed line, its
// ledger given (or not), into a temporary folder.
func ledgerProjection(t *testing.T, ledger string) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	return ledgerProjectionOn(t, ledger, filepath.Join(td, "liability_assumptions.yaml"))
}

// anchoredProjection is ledgerProjection with the line at 4%, the rate
// ledger_preneed.csv's reserves were set against
// (liability_assumptions_ledger.yaml).
func anchoredProjection(t *testing.T, ledger string) string {
	t.Helper()
	return ledgerProjectionOn(t, ledger, filepath.Join(td(t), "liability_assumptions_ledger.yaml"))
}

// ledgerProjectionOn is ledgerProjection on the assumptions file given.
func ledgerProjectionOn(t *testing.T, ledger, assumptions string) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: preneed\n    product: preneed\n" +
		"    inforce: " + filepath.Join(td, "modelpoints.csv") + "\n" +
		"    inforce_layout: " + filepath.Join(td, "inforce/actuarigo_standard.yaml") + "\n" +
		"    assumptions: " + assumptions + "\n"
	if ledger != "" {
		body += "    ledger: " + ledger + "\n"
	}
	p := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// summaryRows reads aggregate_summary.csv as maps by group.
func summaryRows(t *testing.T, path string) map[string]map[string]string {
	t.Helper()
	rows := readCSV(t, path)
	out := map[string]map[string]string{}
	for _, r := range rows[1:] {
		m := map[string]string{}
		for i, h := range rows[0] {
			m[h] = r[i]
		}
		out[r[0]] = m
	}
	return out
}

func num(t *testing.T, s string) float64 {
	t.Helper()
	x, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// The preneed line anchored to its ledger: each group opens at its ledger
// reserve, the summaries say so, per-policy reserves stay unscaled, and
// the statements balance on the anchored reserves.
func TestRunAnchored(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	base := Options{Projection: anchoredProjection(t, filepath.Join(td, "ledger_preneed.csv")), Reserves: "../../testdata/reserves/reserves.yaml",
		Nonforfeiture: "none", Financials: "../../testdata/financials.yaml", PolicySummary: true, Workers: 1}
	plain := base
	plain.Out = t.TempDir()
	if err := Run(context.Background(), plain); err != nil {
		t.Fatal(err)
	}
	anch := base
	anch.Reserves, anch.Out = "../../testdata/reserves/pv_anchored.yaml", t.TempDir()
	if err := Check(anch); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), anch); err != nil {
		t.Fatal(err)
	}

	before := summaryRows(t, filepath.Join(plain.Out, "preneed", "aggregate_summary.csv"))
	after := summaryRows(t, filepath.Join(anch.Out, "preneed", "aggregate_summary.csv"))
	if _, ok := before["A1"]["reserve_factor"]; ok {
		t.Fatal("an unanchored run writes the anchoring columns")
	}
	led, _ := LoadLedger(filepath.Join(td, "ledger_preneed.csv"))
	sum := 0.0
	for g, r := range after {
		if g == projection.TotalLabel {
			continue
		}
		want, _ := led.Value(g, ledgerReserve)
		open, unanch, f := num(t, r["opening_reserve"]), num(t, r["opening_reserve_unanchored"]), num(t, r["reserve_factor"])
		// The factor is written to 16 digits, the unanchored reserve to 6
		// decimals: their ratio agrees to that rounding.
		if !near(open, want, 1e-9) || unanch != num(t, before[g]["opening_reserve"]) || !near(f, want/unanch, 1e-8) || r["reserve_anchor"] != "ledger" {
			t.Errorf("group %s: opening %v (ledger %v), unanchored %v, factor %v, anchor %q", g, open, want, unanch, f, r["reserve_anchor"])
		}
		if r["pv_death_benefits"] != before[g]["pv_death_benefits"] || r["opening_cash_value"] != before[g]["opening_cash_value"] {
			t.Errorf("group %s: anchoring moved a PV or the cash value", g)
		}
		sum += open
	}
	if all := after[projection.TotalLabel]; !near(num(t, all["opening_reserve"]), sum, 1e-12) || all["reserve_factor"] != "" || all["reserve_anchor"] != "ledger" {
		t.Errorf("ALL: %v, want opening %v and no factor", all, sum)
	}
	company := summaryRows(t, filepath.Join(anch.Out, "aggregate_summary.csv"))
	if c := company["preneed"]; c["opening_reserve"] != after[projection.TotalLabel]["opening_reserve"] ||
		c["opening_reserve_unanchored"] != before[projection.TotalLabel]["opening_reserve"] || c["reserve_anchor"] != "ledger" {
		t.Errorf("company row %v", c)
	}

	// Per-policy reserves are the projection's own.
	pa, pb := readCSV(t, filepath.Join(plain.Out, "preneed", "policy_summary.csv")), readCSV(t, filepath.Join(anch.Out, "preneed", "policy_summary.csv"))
	if !slices.EqualFunc(pa, pb, slices.Equal) {
		t.Error("policy_summary.csv differs between the anchored and unanchored runs")
	}

	// The month-end reserves of each group are scaled by its factor.
	cfA, cfB := readCSV(t, filepath.Join(plain.Out, "preneed", "aggregate_cashflows.csv")), readCSV(t, filepath.Join(anch.Out, "preneed", "aggregate_cashflows.csv"))
	col := slices.Index(cfA[0], "reserve_eom")
	for i := 1; i < len(cfA); i++ {
		g := cfA[i][0]
		if g == projection.TotalLabel {
			continue
		}
		f := num(t, after[g]["reserve_factor"])
		if math.Abs(num(t, cfB[i][col])-f*num(t, cfA[i][col])) > 1e-6*(1+f) { // to the files' 6 decimals
			t.Fatalf("group %s month %s: reserve %s, want %v × %s", g, cfA[i][1], cfB[i][col], f, cfA[i][col])
		}
	}

	// Statements: assets = reserves + surplus every month, on the anchored
	// reserves, and the opening balance sheet holds the ledger reserve.
	for _, dir := range []string{anch.Out, filepath.Join(anch.Out, "preneed")} {
		bs := readCSV(t, filepath.Join(dir, "balance_sheet_monthly.csv"))
		for _, r := range bs[1:] {
			if a, l, s := num(t, r[3]), num(t, r[5]), num(t, r[6]); math.Abs(a-l-s) > 2e-6 {
				t.Fatalf("%s %s month %s: assets %v, liabilities %v + surplus %v", dir, r[0], r[1], a, l, s)
			}
			if r[0] == projection.TotalLabel && r[1] == "0" && r[4] != after[projection.TotalLabel]["opening_reserve"] {
				t.Fatalf("opening reserves %s, want the anchored %s", r[4], after[projection.TotalLabel]["opening_reserve"])
			}
		}
	}
}

// Anchoring is checked before anything is projected: a basis that anchors
// needs the line to have a ledger with a reserve column, and only
// pv_cash_flows anchors.
func TestAnchorLoadErrors(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, c := range []struct {
		ledger, reserves, want string
	}{
		{"", "../../testdata/reserves/pv_anchored.yaml", "anchors to the ledger (anchor: ledger), but the line has no ledger"},
		{write("noreserve.csv", "group,face\nA1,1\n"), "../../testdata/reserves/pv_anchored.yaml", "has no reserve column"},
		{filepath.Join(td, "ledger_preneed.csv"), write("av.yaml", "method: account_value\nanchor: ledger\n"), `method account_value takes no "anchor"`},
		{write("bad.csv", "group,booked\nA1,1\n"), "../../testdata/reserves/reserves.yaml", `unknown column "booked"`},
	} {
		o := Options{Projection: ledgerProjection(t, c.ledger), Reserves: c.reserves, Nonforfeiture: "none", Financials: "none"}
		if err := Check(o); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("ledger %q, reserves %s: got %v, want %q", c.ledger, c.reserves, err, c.want)
		}
	}
}

// In a multi-scenario run the factors are worked out once, on the first
// scenario, and applied in every scenario, so the scenarios' anchored
// openings differ just as their projected ones do.
func TestAnchorScenariosReuseBaseFactor(t *testing.T) {
	proj := writeScenarioProjection(t, "fda_three_scenarios.yaml")
	body, err := os.ReadFile(proj)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	led := filepath.Join(dir, "ledger_fda.csv")
	if err := os.WriteFile(led, []byte("group,reserve\nSPDA5,100000\nSPDA7,200000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Only the FDA line has a ledger and anchors; whole life keeps the
	// run's unanchored PV reserve.
	text := strings.Replace(string(body), "fda_three_scenarios.yaml\n", "fda_three_scenarios.yaml\n    reserves: "+filepath.Join(td(t), "reserves/pv_anchored.yaml")+"\n    ledger: "+led+"\n", 1)
	if err := os.WriteFile(proj, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	o := Options{Projection: proj, Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none", Financials: "../../testdata/financials.yaml",
		Scenarios: "1-2", Out: t.TempDir(), Workers: 1}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	s1 := summaryRows(t, filepath.Join(o.Out, "scenario_1", "fda1", "aggregate_summary.csv"))
	s2 := summaryRows(t, filepath.Join(o.Out, "scenario_2", "fda1", "aggregate_summary.csv"))
	for _, g := range []string{"SPDA5", "SPDA7"} {
		u1, u2 := num(t, s1[g]["opening_reserve_unanchored"]), num(t, s2[g]["opening_reserve_unanchored"])
		if u1 == u2 {
			t.Fatalf("group %s: the scenarios' projected openings are the same (%v), so the test shows nothing", g, u1)
		}
		f := num(t, s1[g]["reserve_factor"])
		if s2[g]["reserve_factor"] != s1[g]["reserve_factor"] {
			t.Errorf("group %s: factor %s in scenario 1, %s in scenario 2; want one factor", g, s1[g]["reserve_factor"], s2[g]["reserve_factor"])
		}
		if !near(num(t, s2[g]["opening_reserve"]), f*u2, 1e-9) || !near(num(t, s1[g]["opening_reserve"]), f*u1, 1e-9) {
			t.Errorf("group %s: anchored openings %s, %s; want the factor %v times %v, %v", g, s1[g]["opening_reserve"], s2[g]["opening_reserve"], f, u1, u2)
		}
	}
	if !near(num(t, s1["SPDA5"]["opening_reserve"]), 100000, 1e-9) {
		t.Errorf("scenario 1 SPDA5 opens at %s, want the ledger 100000", s1["SPDA5"]["opening_reserve"])
	}
	wl := summaryRows(t, filepath.Join(o.Out, "whole_life", "aggregate_summary.csv"))
	if _, ok := wl[projection.TotalLabel]["reserve_factor"]; ok {
		t.Error("the whole life line, which does not anchor, has anchoring columns")
	}
	company := summaryRows(t, filepath.Join(o.Out, "scenario_2", "aggregate_summary.csv"))
	if company["fda1"]["reserve_anchor"] != "ledger" || company["whole_life"]["reserve_anchor"] != "" ||
		company["whole_life"]["opening_reserve_unanchored"] != company["whole_life"]["opening_reserve"] {
		t.Errorf("company rows %v", company)
	}
	// Each scenario's company folder has its reconciliation, by line: only
	// the line with a ledger.
	_, rec := reconRows(t, filepath.Join(o.Out, "scenario_2", "opening_reconciliation.csv"))
	if len(rec) != 2 || rec["fda1"]["reserve_anchored"] != company["fda1"]["opening_reserve"] || rec["fda1"]["reserve_ledger"] != "300000.000000" {
		t.Errorf("scenario 2 reconciliation %v", rec)
	}
}

func td(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// A sensitivity applies the base run's factors, so its anchored opening
// moves from the ledger by exactly what the projection moves.
func TestAnchorSensitivityReusesBaseFactor(t *testing.T) {
	dir := t.TempDir()
	// The sensitivity's override extends the line's basis, at 4% as the
	// ledger is.
	basis := filepath.Join(td(t), "liability_assumptions_ledger.yaml")
	mortUp := filepath.Join(dir, "mort_up_10.yaml")
	if err := os.WriteFile(mortUp, []byte("format_version: 2\n\nextends: "+basis+"\nbasis_name: \"preneed mort_up_10\"\nmortality:\n  scalar: 1.10\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sens := filepath.Join(dir, "sens.yaml")
	body := "sensitivities:\n  - name: mort_up_10\n    lines:\n      preneed: " + mortUp + "\n"
	if err := os.WriteFile(sens, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	o := Options{Projection: ledgerProjectionOn(t, filepath.Join(td(t), "ledger_preneed.csv"), basis), Reserves: "../../testdata/reserves/pv_anchored.yaml",
		Nonforfeiture: "none", Financials: "../../testdata/financials.yaml", Sensitivities: sens, Out: t.TempDir(), Workers: 1}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	base := summaryRows(t, filepath.Join(o.Out, "preneed", "aggregate_summary.csv"))
	mort := summaryRows(t, filepath.Join(o.Out, "sensitivities", "mort_up_10", "preneed", "aggregate_summary.csv"))
	for _, g := range []string{"A1", "MP3", "SP"} {
		if base[g]["reserve_factor"] != mort[g]["reserve_factor"] {
			t.Errorf("group %s: factor %s in the base run, %s in the sensitivity", g, base[g]["reserve_factor"], mort[g]["reserve_factor"])
		}
		u := num(t, mort[g]["opening_reserve_unanchored"])
		if u == num(t, base[g]["opening_reserve_unanchored"]) {
			t.Fatalf("group %s: mortality up 10%% leaves the projected opening at %v", g, u)
		}
		if !near(num(t, mort[g]["opening_reserve"]), num(t, base[g]["reserve_factor"])*u, 1e-9) {
			t.Errorf("group %s: sensitivity opening %s, want the base factor × %v", g, mort[g]["opening_reserve"], u)
		}
	}
}

// On a reinsured line, the ceded reserves, the reserve credit and the modco
// adjustment are shares of the reserve, so they scale by the group's factor
// with it, by treaty and in total; ALL is the sum of the scaled groups.
func TestAnchorCededReserves(t *testing.T) {
	res := projection.RunResult{Groups: map[string]*projection.Aggregate{}}
	for k, v := range map[string][]float64{"A": {200, 210, 190, 150}, "B": {50, 40, 30, 20}} {
		g := projection.NewAggregate(3)
		g.OpeningReserve = v[0]
		copy(g.Reserves, v[1:])
		z := func() []float64 { return make([]float64, 3) }
		g.ByTreaty = []*projection.TreatyAggregate{{Name: "m", Premiums: z(), Allowances: z(), DeathBenefits: z(), Surrenders: z(), PartialWithdrawals: z(),
			AnnuityPayments: z(), Annuitizations: z(), Maturities: z(), RiderClaims: z(), NAR: z(), YRTPremiums: z(), ReserveBOM: z(), ReserveEOM: z(), ModcoAdjustment: z(),
			RecapturePayment: z(), InitialPremium: z(), CedingCommission: z()}}
		ta := g.ByTreaty[0]
		g.OpeningCededReserve, g.OpeningReserveCredit, ta.OpeningCededReserve = v[0]/2, v[0]/4, v[0]/2
		for m := range 3 {
			g.CededReserves[m], g.ReserveCredit[m], g.ModcoAdjustment[m] = v[m+1]/2, v[m+1]/4, v[m+1]/100
			ta.ReserveEOM[m], ta.ModcoAdjustment[m] = v[m+1]/2, v[m+1]/100
		}
		g.PV.ModcoAdjustment = v[0] / 10
		res.Groups[k] = g
	}
	all := projection.NewAggregate(3)
	all.Merge(res.Groups["A"])
	all.Merge(res.Groups["B"])
	res.Groups[projection.TotalGroup] = all
	if _, err := anchorReserves(&res, ledgerOf(t, "group,reserve\nA,240\nB,45\n"), false, nil); err != nil {
		t.Fatal(err)
	}
	a, b, tot := res.Groups["A"], res.Groups["B"], res.Groups[projection.TotalGroup]
	if !near(a.CededReserves[0], 1.2*105, 1e-12) || !near(b.ReserveCredit[2], 0.9*5, 1e-12) || !near(a.ModcoAdjustment[1], 1.2*1.9, 1e-12) ||
		!near(a.OpeningCededReserve, 120, 1e-12) || !near(b.PV.ModcoAdjustment, 4.5, 1e-12) || !near(a.ByTreaty[0].ReserveEOM[0], 1.2*105, 1e-12) {
		t.Fatalf("group A %+v", a)
	}
	for m := range 3 {
		if !near(tot.CededReserves[m], a.CededReserves[m]+b.CededReserves[m], 1e-12) || !near(tot.ModcoAdjustment[m], a.ModcoAdjustment[m]+b.ModcoAdjustment[m], 1e-12) ||
			!near(tot.ByTreaty[0].ReserveEOM[m], a.ByTreaty[0].ReserveEOM[m]+b.ByTreaty[0].ReserveEOM[m], 1e-12) {
			t.Fatalf("ALL month %d is not the sum of the scaled groups", m)
		}
	}
	if !near(tot.OpeningReserveCredit, a.OpeningReserveCredit+b.OpeningReserveCredit, 1e-12) || !near(tot.PV.ModcoAdjustment, 24+4.5, 1e-12) {
		t.Fatalf("ALL opening credit %v, PV modco %v", tot.OpeningReserveCredit, tot.PV.ModcoAdjustment)
	}
}
