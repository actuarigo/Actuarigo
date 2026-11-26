package aoc

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/scenarios"
)

// curvePlan is ladderPlan on the snapshot's sloped curve: a curve-based
// BEL whose value moves when the curve rolls.
// With no structure, total is the PV itself (no entity to compose on).
const curvePlan = `format_version: 1
regime: t
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: base, kind: run}
  - {id: total, kind: derived, fn: pv_at_curve, of: [base], args: {curve: market.upward_test}}
movements:
  - {name: Expected roll-forward, row: expected_movement}
`

// holdingsChain is VB01_8a's fixture with statements on an asset pool of
// one portfolio (one holdings file read through a layout file, default
// scalars by projection year) and interest scenarios written from the
// market snapshot (WriteScenarioSet); upward is the current period's
// upward_test curve.
func holdingsChain(t *testing.T, upward string) *chain {
	t.Helper()
	return holdingsChainAt(t, upward, "", nil)
}

// holdingsChainAt is holdingsChain with the current period at date ("" for
// 2026-04-30) and the in-force records drop left out.
func holdingsChainAt(t *testing.T, upward, date string, drop []string) *chain {
	t.Helper()
	return holdingsChainWith(t, upward, date, drop, nil)
}

// holdingsChainWith is holdingsChainAt with the model's files in over
// replacing the fixture's (by path).
func holdingsChainWith(t *testing.T, upward, date string, drop []string, over map[string]string) *chain {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	read := func(p string) string {
		b, err := os.ReadFile(filepath.Join(td, p))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	snap, err := scenarios.LoadSnapshot(filepath.Join(td, "reporting", "market", "snapshot.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	sdir := t.TempDir()
	set, err := scenarios.WriteScenarioSet(snap, []string{"upward_test"}, 130, sdir, scenarios.SetOptions{Name: "rates"})
	if err != nil {
		t.Fatal(err)
	}
	slurp := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	files := map[string]string{
		"assets/holdings.csv": read("earned_portfolio/assets/holdings.csv"),
		"assets/layout.yaml":  read("earned_portfolio/formats/assets/starter_bonds.yaml"),
		"assets/portfolio.yaml": "# TEST FIXTURE (VB01_12b): made-up numbers.\nformat_version: 3\nratings: {scheme: letters}\ndefaults:\n  method: par_decrement\n",
		"assets/class.yaml": "# TEST FIXTURE (VB01_12b): made-up numbers.\nformat_version: 3\ninvestment_expense: 0.0010\n" +
			"defaults:\n  rate: 0.0020\n  scalar_by_projection_year: [1.0, 1.5, 1.2]\n",
		"financials.yaml":      "# TEST FIXTURE (VB01_12b): made-up numbers.\nformat_version: 3\ninvestment_income: asset_portfolio\nopening_assets: {scale_to: liabilities_plus_surplus}\ninitial_surplus: 25000\n",
		"scenarios/rates.yaml": slurp(set.Layout),
		"scenarios/rates.csv":  slurp(set.Data),
	}
	for k, v := range over {
		files[k] = v
	}
	return newChainWith(t, chainOpts{plan: curvePlan, files: files, financials: "financials.yaml", noStructure: true, date: date, drop: drop,
		projection: "scenarios: {interest: scenarios/rates.yaml, run: 1}\nasset_portfolios:\n  - name: main\n    assumptions: assets/portfolio.yaml\n    classes:\n      - {name: main, file: assets/holdings.csv, layout: assets/layout.yaml, assumptions: assets/class.yaml}\n",
		market: func(s string) string {
			return strings.Replace(s, "values: {1y: 0.02, 5y: 0.03, 10y: 0.04}", "values: "+upward, 1)
		}})
}

// blob is the bytes of a rung's file at path.
func blob(t *testing.T, base *Compiled, set InputSet, path string) []byte {
	t.Helper()
	e, ok := set.files[path]
	if !ok {
		t.Fatalf("no %s in the set", path)
	}
	r, err := base.st.Open(e.hash)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The expected rung rolls the holdings and the curve (VB01_12b): its
// holdings are RollSnapshot's, its market snapshot's curve is
// RollForward(t) of the prior's, its scenarios are written again from that
// curve; the holdings' layout moves with the holdings (experience_asset),
// not the in-force layouts; the expected value does not move when only the
// closing curve does (the economic rung carries it); the notes name every
// role.
func TestExpectedRollsHoldingsAndCurve(t *testing.T) {
	c := holdingsChain(t, "{1y: 0.025, 5y: 0.035, 10y: 0.045}")
	base, rungs, rep := c.ladder(t)
	exp := rung(t, rungs, Expected)
	for _, r := range rungs {
		if !r.Requirements.Empty() {
			t.Errorf("%s: requirements %v", r.Rung.Name, r.Requirements.Sentences())
		}
	}

	// The holdings: RollSnapshot's own, from the prior's inputs.
	pin, err := c.prior.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	pset, proot, err := setOf(pin)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := pset.materialise(base.st, filepath.Join(dir, "in")); err != nil {
		t.Fatal(err)
	}
	o := modelFiles(c.prior.Meta.Model, proot).at(filepath.Join(dir, "in"))
	o.Workers, o.Version = 1, "test"
	if err := runner.RollSnapshot(o, 3, filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	for path, file := range map[string]string{"model/assets/holdings.csv": "holdings_t3.csv", "model/assets/layout.yaml": "holdings_t3_layout.yaml"} {
		want, err := os.ReadFile(filepath.Join(dir, "out", "rolled", "assets", file))
		if err != nil {
			t.Fatal(err)
		}
		if got := blob(t, base, exp.Inputs, path); string(got) != string(want) {
			t.Errorf("expected's %s is not RollSnapshot's %s", path, file)
		}
		if roles := exp.Inputs.files[path].roles; len(roles) != 1 || roles[0] != "holdings" {
			t.Errorf("%s roles %v", path, roles)
		}
	}
	// experience_liability keeps the rolled holdings and their layout;
	// experience_asset takes the period's.
	el, ea := rung(t, rungs, ExperienceLiability), rung(t, rungs, ExperienceAsset)
	for _, p := range []string{"model/assets/holdings.csv", "model/assets/layout.yaml"} {
		if el.Inputs.files[p].hash != exp.Inputs.files[p].hash {
			t.Errorf("experience_liability changed %s", p)
		}
		if ea.Inputs.files[p].hash != base.inputs.files[p].hash {
			t.Errorf("experience_asset's %s is not the period's", p)
		}
	}

	// The curve: RollForward(3) of the prior's upward_test.
	md := t.TempDir()
	mp := filepath.Join(md, "snapshot.yaml")
	if err := os.WriteFile(mp, blob(t, base, exp.Inputs, "model/market/snapshot.yaml"), 0o644); err != nil {
		t.Fatal(err)
	}
	rs, err := scenarios.LoadSnapshot(mp)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := scenarios.LoadSnapshot(filepath.Join(dir, "in", "model", "market", "snapshot.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	pc, _ := ps.Curve("upward_test")
	spots, _ := pc.Spots()
	want := scenarios.RollForward(spots, 3)
	rc, err := rs.Curve("upward_test")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := rc.Spots()
	if len(got) != len(want) {
		t.Fatalf("rolled curve %d terms, want %d", len(got), len(want))
	}
	for m := range want {
		if got[m] != want[m] {
			t.Fatalf("rolled curve month %d: %v, RollForward %v", m, got[m], want[m])
		}
	}
	if rs.ValuationDate.Format("2006-01-02") != "2026-04-30" {
		t.Errorf("rolled snapshot dated %v", rs.ValuationDate)
	}
	// The scenarios: written again from the rolled curve.
	if h, ok := scenarios.ReadSetHeader(blob(t, base, exp.Inputs, "model/scenarios/rates.yaml")); !ok || h.Date != "2026-04-30" {
		t.Errorf("expected's scenarios are not written from the rolled snapshot: %+v %v", h, ok)
	}

	notes := strings.Join(exp.Notes, "\n")
	for _, w := range []string{
		"inforce, layout: lines term, term_b rolled 3 months to 2026-04-30",
		"input:market: model/market/snapshot.yaml's curves (flat_test, upward_test) rolled forward 3 months",
		"scenarios: model/scenarios/rates.yaml written again from the market snapshot's curves rolled forward 3 months",
		"holdings: model/assets/holdings.csv and its layout model/assets/layout.yaml replaced by the company's holdings at month 3",
		"cash: not applied: the model reads no cash file",
		"portfolio: model/assets/class.yaml's defaults.scalar_by_projection_year kept: a by-year vector shifts by whole years and month 3 is not one",
	} {
		if !strings.Contains(notes, w) {
			t.Errorf("expected notes have no %q:\n%s", w, notes)
		}
	}
	// Each rung changes only its own roles.
	for i := 1; i < len(rungs); i++ {
		for _, role := range Differs(rungs[i-1].Inputs, rungs[i].Inputs) {
			if !strings.Contains(strings.Join(func() []string {
				var s []string
				for _, r := range rungs[i].Rung.Changes {
					s = append(s, string(r))
				}
				return s
			}(), ","), string(role)) {
				t.Errorf("%s changes %s, not one of its roles %v", rungs[i].Rung.Name, role, rungs[i].Rung.Changes)
			}
		}
	}

	// Only the closing curve changes: the expected value is the same, the
	// economic rung carries the difference; closing is each base's.
	d := holdingsChain(t, "{1y: 0.03, 5y: 0.04, 10y: 0.05}")
	dbase, drungs, drep := d.ladder(t)
	if a, b := total(t, exp, rep), total(t, rung(t, drungs, Expected), drep); a != b {
		t.Errorf("expected %v and %v: it moves with the closing curve", a, b)
	}
	if a, b := total(t, rung(t, rungs, Closing), rep), total(t, rung(t, drungs, Closing), drep); a == b {
		t.Errorf("closing %v in both: the curve change did not move it", a)
	}
	_ = dbase
	if a, b := total(t, rung(t, rungs, Expected), rep), total(t, rung(t, rungs, ModelSetup), rep); a == b {
		t.Errorf("expected %v is model_setup's: the rolled curve and in-force moved nothing", a)
	}
}

// The period's run of the holdings fixture: the ladder reconciles
// (movements.csv written, closing the base to the bit, no residual: any
// defect would be a requirement).
func TestPeriodLadderRollsHoldings(t *testing.T) {
	c := holdingsChain(t, "{1y: 0.025, 5y: 0.035, 10y: 0.045}")
	f := ladderFolder(t, c)
	p, err := f.Get(c.current.Date)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("open %v failed %v", res.Open, res.Failed)
	}
	if _, err := os.Stat(filepath.Join(p.Dir, period.MovementsFile)); err != nil {
		t.Fatal(err)
	}
	// Every rung's notes are under its cost line in the run log.
	log, err := os.ReadFile(filepath.Join(p.Dir, period.RunLogFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{
		"  expected: 2 line projections",
		"    note: input:market: model/market/snapshot.yaml's curves (flat_test, upward_test) rolled forward 3 months to 2026-04-30",
		"    note: holdings: model/assets/holdings.csv and its layout model/assets/layout.yaml replaced by the company's holdings at month 3",
		"    note: 10 records issued after 2026-01-31 added to the rolled in-force",
	} {
		if !strings.Contains(string(log), w) {
			t.Errorf("run_log.txt has no %q:\n%s", w, log)
		}
	}
	if i, j := strings.Index(string(log), "  expected: "), strings.Index(string(log), "    note: input:market:"); i < 0 || j < i || strings.Contains(string(log)[i:j], "  new_business: ") {
		t.Errorf("the expected rung's notes are not under its cost line:\n%s", log)
	}
}

// A shift that happens (a year's roll: default scalars shifted a whole
// year): the expected rung reads the shifted portfolio file, non_economic,
// the assumption change, takes the period's back, so no role is left to
// other_endpoint.
func TestShiftedPortfolioMovesOnNonEconomic(t *testing.T) {
	c := holdingsChainAt(t, "{1y: 0.025, 5y: 0.035, 10y: 0.045}", "2027-01-31", []string{"T10_M55_A"})
	base, rungs, rep := c.ladder(t)
	const pf = "model/assets/class.yaml" // the class file holds the scalars (AC1)
	exp := rung(t, rungs, Expected)
	if !strings.Contains(strings.Join(exp.Notes, "\n"), "portfolio: "+pf+"'s defaults.scalar_by_projection_year shifted 1 years (month 12)") {
		t.Fatalf("expected notes:\n%s", strings.Join(exp.Notes, "\n"))
	}
	if exp.Inputs.files[pf].hash == base.inputs.files[pf].hash {
		t.Error("expected's portfolio file is the period's: not shifted")
	}
	ne := rung(t, rungs, NonEconomic)
	if ne.Inputs.files[pf].hash != base.inputs.files[pf].hash {
		t.Error("non_economic's portfolio file is not the period's")
	}
	var before RungGraph
	for i, r := range rungs {
		if r.Rung.Name == NonEconomic {
			before = rungs[i-1]
		}
	}
	if d := Differs(before.Inputs, ne.Inputs); !strings.Contains(fmt.Sprint(d), "portfolio") {
		t.Errorf("non_economic changes %v, not the portfolio", d)
	}
	if u := Unassigned(rungs); len(u) != 0 {
		t.Errorf("roles no rung changes: %v", u)
	}
	l, err := base.Ladder("t")
	if err != nil {
		t.Fatal(err)
	}
	m, err := BuildMovements(base, l, rungs, rep)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range m.Rows {
		if r.Row == RowOtherEndpoint {
			t.Errorf("an other_endpoint row: %+v", r)
		}
	}
	if len(m.Defects) != 0 {
		t.Errorf("defects %v", m.Defects)
	}
}

// Holdings with an external asset: they roll (VB01_13c), but the rolled
// external files are not mapped onto the model's, so the expected rung
// keeps the prior's holdings with a note naming why, and still computes.
func TestExpectedRefusedHoldings(t *testing.T) {
	td, err := filepath.Abs("../../testdata/assets")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"financials.yaml":       "# TEST FIXTURE (VB01_12b): made-up numbers.\nformat_version: 3\ninvestment_income: asset_portfolio\nopening_assets: {scale_to: liabilities_plus_surplus}\ninitial_surplus: 25000\n",
		"assets/portfolio.yaml": "# TEST FIXTURE (VB01_12b): made-up numbers.\nformat_version: 3\nratings: {scheme: letters}\ndefaults: {method: par_decrement}\n",
		"assets/class.yaml":     "# TEST FIXTURE (VB01_12b): made-up numbers.\nformat_version: 3\ninvestment_expense: 0.0010\ndefaults: {rate: 0.0020}\n",
	}
	for _, f := range []string{"asset_inforce_external.csv", "external_cashflows.csv", "interest_scenarios_trading.yaml", "interest_scenarios_trading.csv"} {
		b, err := os.ReadFile(filepath.Join(td, f))
		if err != nil {
			t.Fatal(err)
		}
		files["assets/"+f] = string(b)
	}
	c := newChainWith(t, chainOpts{plan: curvePlan, files: files, financials: "financials.yaml", noStructure: true,
		projection: "scenarios: {interest: assets/interest_scenarios_trading.yaml, run: 1}\nasset_portfolios:\n  - name: main\n" +
			"    classes:\n      - {name: main, file: assets/asset_inforce_external.csv, layout: builtin:legacy_holdings, assumptions: assets/class.yaml,\n" +
			"         cashflows: [{file: assets/external_cashflows.csv, layout: builtin:legacy_external_cashflows}]}\n" +
			"    assumptions: assets/portfolio.yaml\n"})
	_, rungs, rep := c.ladder(t)
	exp := rung(t, rungs, Expected)
	notes := strings.Join(exp.Notes, "\n")
	if !strings.Contains(notes, "holdings: kept the prior's model/assets/asset_inforce_external.csv: the pool reads external cash flows: the rolled external holdings and their cash flows (rolled/assets/external_*) are not mapped onto the model's files yet") {
		t.Errorf("expected notes:\n%s", notes)
	}
	if !strings.Contains(notes, "scenarios: model/assets/interest_scenarios_trading.yaml seen from month 3 (scenarios.InterestRates.Shift), not rolled from a curve: it is a scenario file") {
		t.Errorf("expected notes:\n%s", notes)
	}
	total(t, exp, rep) // computed
}

// AM4a: a sinking fund rolls as a principal schedule file beside the bond
// holdings, which the model's one holdings file cannot take: the expected
// rung keeps the prior's holdings, naming the rolled files.
func TestExpectedKeepsScheduledHoldings(t *testing.T) {
	c := holdingsChainWith(t, "{1y: 0.025, 5y: 0.035, 10y: 0.045}", "", nil, map[string]string{
		"assets/holdings.csv": "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,rating,sink_start_date,sink_amount,sink_frequency\n" +
			"S1,fixed,1000000,990000,985000,0.05,2,2034-06-30,A,2027-06-30,100000,1\n",
		"assets/layout.yaml": "name: Sinkers\nrecord: bond_holdings\nfile: {type: delimited, header: true}\nfields:\n" +
			"  asset_id: {column: asset_id}\n  coupon_type: {column: coupon_type}\n  par: {column: par}\n  book_value: {column: book_value}\n" +
			"  market_value: {column: market_value}\n  coupon_rate: {column: coupon_rate}\n  frequency: {column: frequency}\n" +
			"  maturity_date: {column: maturity_date}\n  rating: {column: rating}\n  sink_start_date: {column: sink_start_date}\n" +
			"  sink_amount: {column: sink_amount}\n  sink_frequency: {column: sink_frequency}\n",
	})
	_, rungs, _ := c.ladder(t)
	notes := strings.Join(rung(t, rungs, Expected).Notes, "\n")
	if !strings.Contains(notes, "holdings: kept the prior's model/assets/holdings.csv: the rolled holdings are in more than one file (bond_principal_schedule (principal_schedule_t3.csv) beside holdings_t3.csv)") {
		t.Errorf("expected notes:\n%s", notes)
	}
}

// shiftScalars shifts by whole years, exactly when t is whole years or the
// vector is constant after, and says what it did.
func TestShiftScalars(t *testing.T) {
	body := []byte("format_version: 3\ndefaults:\n  method: par_decrement\n  rate: 0.002\n  scalar_by_projection_year: [1.0, 1.5, 1.2]\n")
	for _, c := range []struct {
		t       int
		shifted string // the vector written, "" for none
		what    string
	}{
		{3, "", "kept: a by-year vector shifts by whole years and month 3 is not one"},
		{12, "[1.5, 1.2]", "shifted 1 years (month 12)"},
		{15, "[1.5, 1.2]", "shifted 1 years: a by-year vector shifts by whole years, so the 3 months past them are not shifted"},
		{27, "[1.2]", "shifted 2 years (month 27)"}, // constant from year 3
		{60, "[1.2]", "shifted 2 years (month 60)"},
	} {
		out, what, err := shiftScalars(body, c.t)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(what, c.what) {
			t.Errorf("t %d: %q, want %q", c.t, what, c.what)
		}
		if (out == nil) != (c.shifted == "") {
			t.Fatalf("t %d: shifted %s", c.t, out)
		}
		if out != nil {
			norm := strings.ReplaceAll(strings.ReplaceAll(string(out), "\n  - ", ","), "\n", "")
			if !strings.Contains(string(out), "scalar_by_projection_year") || !strings.Contains(norm, strings.Trim(strings.ReplaceAll(c.shifted, " ", ""), "[]")) {
				t.Errorf("t %d: %s", c.t, out)
			}
			if !strings.Contains(string(out), "method: par_decrement") {
				t.Errorf("t %d lost keys: %s", c.t, out)
			}
		}
	}
	if _, what, _ := shiftScalars([]byte("format_version: 3\ndefaults: {method: haircut}\n"), 3); what != "" {
		t.Errorf("no vector: %q", what)
	}
}
