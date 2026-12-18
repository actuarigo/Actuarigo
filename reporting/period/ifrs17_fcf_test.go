package period

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The IFRS 17 fulfillment cash flows (IF2b). The shipped plan values each
// group (IF2a, ifrs17_groups_test.go); these tests group by line in a plan
// of their own (ifrs17GroupsPlan, written into the temporary
// model only), with a second pass at a fixed curve standing in for the
// locked-in one.

// ifrs17GroupsPlan is the test plan: a group per line, its run, its
// components at the current curve plus the line's illiquidity premium and
// at a fixed curve (the locked-in stand-in), composed per entity.
const ifrs17GroupsPlan = `format_version: 1
regime: ifrs17
label: IFRS 17 (test groups)
vetting: {status: unvetted, note: "A test plan."}
settings:
  - {name: current_curve, kind: text, values_from: market.curves, label: Current discount curve}
  - {name: maintenance_expense_share, kind: rate, per: line, min: 0, max: 1, default: 1, label: Share of maintenance expenses that counts}
  - {name: acquisition_expense_share, kind: rate, per: line, min: 0, max: 1, default: 1, label: Share of acquisition expenses that counts}
  - {name: coverage_units_discount, kind: choice, values: [locked_in, none], default: locked_in, label: Coverage units discounted}
steps:
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: market, kind: snapshot, source: market, curves: [setting.current_curve], shock_sets: {ifrs17_stochastic: {curve: setting.current_curve, deterministic: forward}}}
  - {id: scope, kind: derived, fn: ifrs17_scope, of: [inforce]}
  - {id: groups, kind: derived, fn: group, of: [inforce], args: {rules: groups.yaml}}
  - {id: base, kind: run, per: "unit:groups", scenarios: market.ifrs17_stochastic}
  - {id: fcf_current, kind: derived, per: "unit:groups", fn: ifrs17_fcf, of: [base], args: {curve: market.setting.current_curve, spread: line.illiquidity_premium}}
  - {id: fcf_locked, kind: derived, per: "unit:groups", fn: ifrs17_fcf, of: [base], args: {curve: market.%s}}
  - {id: fcf_entity, kind: compose, per: entity, fn: sum, level: entity, of: [fcf_current]}
output: matrix
movements: []
`

// ifrs17GroupsRules groups each record by its line.
const ifrs17GroupsRules = `format_version: 1
units:
  name: ifrs17_line
  key:
    - {line: name}
`

// writeIFRS17GroupsPlan writes the test plan (locked: the stand-in curve)
// with the built-in's products table into dir/regimes/ifrs17_groups and
// points the valuation file at it, adding extra to the file.
func writeIFRS17GroupsPlan(t *testing.T, dir, valuation, locked, extra string) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	pdir := filepath.Join(dir, "regimes", "ifrs17_groups")
	write(t, filepath.Join(pdir, "plan.yaml"), fmt.Sprintf(ifrs17GroupsPlan, locked))
	write(t, filepath.Join(pdir, "groups.yaml"), ifrs17GroupsRules)
	write(t, filepath.Join(pdir, compile.IFRS17ProductsFile), readText(t, filepath.Join(repo, "regimes", "ifrs17", compile.IFRS17ProductsFile)))
	rel, err := filepath.Rel(filepath.Dir(valuation), pdir)
	if err != nil {
		t.Fatal(err)
	}
	raw := readText(t, valuation)
	lines := strings.Split(raw, "\n")
	for i, ln := range lines {
		if strings.HasPrefix(ln, "basis: ") {
			lines[i] = "basis: " + filepath.ToSlash(rel)
		}
	}
	write(t, valuation, strings.Join(lines, "\n")+extra)
}

// ifrs17Groups is an IFRS 17 fixture (sub as ifrs17Fixture's) valued by
// the test plan, and its folder.
func ifrs17Groups(t *testing.T, sub, locked, extra string) (Model, string) {
	t.Helper()
	model, _, dir := ifrs17Fixture(t, sub)
	writeIFRS17GroupsPlan(t, dir, filepath.Join(dir, "valuations", "ifrs17.yaml"), locked, extra)
	return model, dir
}

// curveSpots are a market file's curve's spots by month to months.
func curveSpots(t *testing.T, market, name string, months int) []float64 {
	t.Helper()
	snap, err := scenarios.LoadSnapshot(market)
	if err != nil {
		t.Fatal(err)
	}
	c, err := snap.Curve(name)
	if err != nil {
		t.Fatal(err)
	}
	spots, err := c.SpotsTo(months)
	if err != nil {
		t.Fatal(err)
	}
	return spots
}

// handDiscount is the factor of a flow paid at τ in month t, written out:
// D(m) = (1 + s(m) + spread)^(−m/12), the last spot repeating, and within
// the month D(t) × (D(t+1)/D(t))^τ.
func handDiscount(spots []float64, spread float64) func(t int, tau float64) float64 {
	D := func(m int) float64 { return math.Pow(1+spots[min(m, len(spots)-1)]+spread, -float64(m)/12) }
	return func(t int, tau float64) float64 { return D(t) * math.Pow(D(t+1)/D(t), tau) }
}

// handBasis is a line's basis as the hand calculation reads it.
type handBasis struct {
	maint, acq   float64
	ic, cu       string
	undiscounted bool
}

// handFCF is each component of an aggregate, by hand from its monthly
// columns and their timings: the spec's table (§1), the investment
// component (§2) and the coverage units (§3). The lapse at the horizon is
// paid at the end of the last month.
func handFCF(a *projection.Aggregate, d func(int, float64) float64, b handBasis) map[string]float64 {
	tm := a.Timing
	out := map[string]float64{}
	for t := range a.Len() {
		dividends, riderClaims, loanCash, survival := 0.0, 0.0, 0.0, 0.0
		if a.Par != nil {
			dividends = a.Par.DividendsCash[t]
		}
		if a.Riders != nil {
			riderClaims = a.Riders.Claims[t]
		}
		if a.Loans != nil {
			loanCash = a.LoanCash(t)
		}
		if a.Endowment != nil {
			survival = a.Endowment.SurvivalBenefits[t]
		}
		gross := a.DeathBenefits[t]*d(t, tm.DeathBenefits) + riderClaims*d(t, tm.DeathBenefits) + a.Surrenders[t]*d(t, tm.Surrenders) +
			a.AnnuityPayments[t]*d(t, tm.AnnuityPayments) + a.AnnuitizationAV[t]*d(t, tm.Annuitizations) + dividends*d(t, tm.Surrenders)
		ic := 0.0
		if b.ic != "none" {
			full := a.Surrenders[t] - a.PartialWithdrawals[t] - a.Maturities[t] - survival
			matured, died := a.Maturities[t], 0.0
			if a.AV != nil {
				matured, died = math.Min(matured, a.AV.MaturityAV[t]), math.Min(a.DeathBenefits[t], a.AV.DeathAV[t])
			}
			ic = (full+matured)*d(t, tm.Surrenders) + died*d(t, tm.DeathBenefits)
			if b.ic == "account_value" {
				ic += a.PartialWithdrawals[t]*d(t, tm.Surrenders) + a.AnnuitizationAV[t]*d(t, tm.Annuitizations)
			}
		}
		maintenance := a.Expenses[t] - a.AcqExpenses[t] - a.PremiumTax[t]
		out["premiums"] += a.Premiums[t] * d(t, tm.Premiums)
		out["claims"] += gross - ic
		out["investment_component"] += ic
		// Policy year 1 commission is an acquisition cash flow, in full
		// (IP1 §3; TestIFRS17CommissionYear1 splits it by hand).
		year1 := a.NetCommissionsYear1(t)
		out["expenses"] += b.maint*maintenance*d(t, tm.Maintenance) + a.PremiumTax[t]*d(t, tm.PremiumTax) + (a.NetCommissions(t)-year1)*d(t, tm.Commissions)
		out["acquisition"] += b.acq*a.AcqExpenses[t]*d(t, tm.Acquisition) + year1*d(t, tm.Commissions)
		out["not_attributable"] += (1-b.maint)*maintenance*d(t, tm.Maintenance) + (1-b.acq)*a.AcqExpenses[t]*d(t, tm.Acquisition)
		out["loans"] -= loanCash * d(t, tm.Surrenders)
		units := 0.0
		switch b.cu {
		case "death_benefit":
			units = a.DBInForce.DeathBenefitInForce[t] // the death benefit in force at the start
		case "annuity_payment":
			units = a.AnnuityPayments[t]
		case "account_value":
			units = a.AV.AccountValueBOM[t]
		case "policies":
			units = a.InForce[t]
		case "premium":
			units = a.Premiums[t]
		}
		if b.undiscounted {
			out["cu_future"] += units
		} else {
			out["cu_future"] += units * d(t, 0)
		}
	}
	if h, last := a.Horizon, a.Len()-1; h.Paid != 0 || h.Cash != 0 {
		move := d(last, 1) - d(last, tm.Surrenders)
		if b.ic != "none" {
			out["investment_component"] += h.Paid * move
			out["claims"] += h.Cash * move
		} else {
			out["claims"] += (h.Paid + h.Cash) * move
		}
		out["loans"] -= h.LoanNetting * move
	}
	out["outflows"] = out["claims"] + out["investment_component"] + out["expenses"] + out["acquisition"]
	out["fcf_pv"] = out["outflows"] - out["premiums"] + out["loans"]
	return out
}

// near reports whether two amounts agree to the cent (relative for large
// coverage unit sums).
func nearCent(a, b float64) bool { return math.Abs(a-b) <= math.Max(0.005, 1e-12*math.Abs(b)) }

// checkComponents compares a step's parts for a unit with the hand values.
func checkComponents(t *testing.T, dir, node string, want map[string]float64) {
	t.Helper()
	for _, c := range compile.IFRS17Components {
		if got := scalar(t, dir, node+"/"+c); !nearCent(got, want[c]) {
			t.Errorf("%s.%s = %.6f, by hand %.6f", node, c, got, want[c])
		}
	}
	if got := scalar(t, dir, node); !nearCent(got, want["fcf_pv"]) {
		t.Errorf("%s = %.6f, by hand fcf_pv %.6f", node, got, want["fcf_pv"])
	}
}

// unitAggregate is a unit's line's total aggregate on the close's base run.
func unitAggregate(t *testing.T, run *RunResult, basis, line string) *projection.Aggregate {
	t.Helper()
	r := reportResult(t, run.Report, basis+"/base/unit="+line)
	vs := r.Lines[line]
	if len(vs) != 1 {
		t.Fatalf("%s: %d projections, want 1", line, len(vs))
	}
	return vs[0].Total()
}

// basisOf is a line's hand basis from the built-in products table.
var productBasis = map[string]handBasis{
	"term": {1, 1, "none", "death_benefit", false}, "whole_life": {1, 1, "cash_value", "death_benefit", false},
	"spia": {1, 1, "none", "annuity_payment", false},
}

func TestIFRS17FCFHand(t *testing.T) {
	// The payout case first (D1): the group's premiums are 0 after the
	// close, its claims the annuity payments, no investment component, its
	// expenses the maintenance expense and its coverage units the payment
	// in force by month, each written out.
	t.Run("payout", func(t *testing.T) {
		model, dir := ifrs17Groups(t, "payout", "other", "")
		_, p, run := ifrs17Close(t, model)
		if len(run.Open) > 0 || len(run.Failed) > 0 {
			t.Fatalf("open %v failed %v", run.Open, run.Failed)
		}
		a := unitAggregate(t, run, "ifrs17", "spia")
		n := a.Len()
		market := filepath.Join(dir, "..", "market", "2026-01-31.yaml")
		for _, pass := range []struct{ step, curve string }{{"fcf_current", "ifrs_rf"}, {"fcf_locked", "other"}} {
			spots := curveSpots(t, market, pass.curve, 45*12)
			D := func(m int) float64 { return math.Pow(1+spots[min(m, len(spots)-1)], -float64(m)/12) }
			tm := a.Timing
			var premiums, claims, expenses, acquisition, units float64
			for m := range n {
				at := func(tau float64) float64 { return D(m) * math.Pow(D(m+1)/D(m), tau) }
				premiums += a.Premiums[m] * at(tm.Premiums)
				claims += a.AnnuityPayments[m]*at(tm.AnnuityPayments) + a.DeathBenefits[m]*at(tm.DeathBenefits) + a.Surrenders[m]*at(tm.Surrenders)
				year1 := a.NetCommissionsYear1(m)
				expenses += (a.Expenses[m]-a.AcqExpenses[m]-a.PremiumTax[m])*at(tm.Maintenance) + a.PremiumTax[m]*at(tm.PremiumTax) + (a.NetCommissions(m)-year1)*at(tm.Commissions)
				acquisition += a.AcqExpenses[m]*at(tm.Acquisition) + year1*at(tm.Commissions)
				units += a.AnnuityPayments[m] * D(m)
			}
			if premiums != 0 {
				t.Errorf("%s: premiums after the close %.2f, want 0", pass.step, premiums)
			}
			if claims <= 0 || expenses <= 0 {
				t.Errorf("%s: claims %.2f expenses %.2f", pass.step, claims, expenses)
			}
			node := "ifrs17/" + pass.step + "/unit=spia"
			checkComponents(t, p.Dir, node, map[string]float64{"premiums": premiums, "claims": claims, "investment_component": 0, "expenses": expenses,
				"acquisition": acquisition, "not_attributable": 0, "loans": 0, "outflows": claims + expenses + acquisition,
				"fcf_pv": claims + expenses + acquisition - premiums, "cu_future": units})
			// The first 12 months' amounts, undiscounted.
			r := reportResult(t, run.Report, node+"/claims")
			if len(r.MonthlyPath) != 13 || r.MonthlyPath[0] != 0 {
				t.Fatalf("%s claims path %v", pass.step, r.MonthlyPath)
			}
			for m := range 12 {
				if want := a.AnnuityPayments[m] + a.DeathBenefits[m] + a.Surrenders[m]; !nearCent(r.MonthlyPath[m+1], want) {
					t.Errorf("%s claims month %d: %.2f, want %.2f", pass.step, m+1, r.MonthlyPath[m+1], want)
				}
			}
			cu := reportResult(t, run.Report, node+"/cu_future")
			for m := range 12 {
				if !nearCent(cu.MonthlyPath[m+1], a.AnnuityPayments[m]) {
					t.Errorf("%s coverage units month %d: %.2f, want the payment %.2f", pass.step, m+1, cu.MonthlyPath[m+1], a.AnnuityPayments[m])
				}
			}
		}
		if got, want := scalar(t, p.Dir, "ifrs17/fcf_entity/entity=payout_co"), scalar(t, p.Dir, "ifrs17/fcf_current/unit=spia"); got != want {
			t.Errorf("the entity's fulfillment cash flows %.2f, the group's %.2f", got, want)
		}
	})
	// Then a group of each product of the mixed fixture, at both curves.
	t.Run("mixed", func(t *testing.T) {
		model, dir := ifrs17Groups(t, "", "other", "")
		_, p, run := ifrs17Close(t, model)
		if len(run.Open) > 0 || len(run.Failed) > 0 {
			t.Fatalf("open %v failed %v", run.Open, run.Failed)
		}
		market := filepath.Join(dir, "market", "2026-01-31.yaml")
		products := map[string]string{"term": "term", "wl": "whole_life", "spia": "spia", "term_coins": "term"}
		for _, line := range slices.Sorted(func(yield func(string) bool) {
			for l := range products {
				if !yield(l) {
					return
				}
			}
		}) {
			a := unitAggregate(t, run, "ifrs17", line)
			for _, pass := range []struct{ step, curve string }{{"fcf_current", "ifrs_rf"}, {"fcf_locked", "other"}} {
				d := handDiscount(curveSpots(t, market, pass.curve, 15*12), 0)
				checkComponents(t, p.Dir, "ifrs17/"+pass.step+"/unit="+line, handFCF(a, d, productBasis[products[line]]))
			}
		}
	})
}

// For every product the engine has (the all-products fixture's lines,
// read only), the components and the expenses not attributable add up to
// the PV of the net cash flow at the same discount, to the cent, the
// hedge apart, with the shares blank and at 0.6; and the close's group
// values are the function's.
func TestIFRS17ComponentsSumToPVNet(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model, dir := allProducts(t)
	valuation := filepath.Join(dir, "valuation.yaml")
	write(t, valuation, "format_version: 1\nbasis: ifrs17\nentities: [co]\nhorizon_years: 3\ncloses: closes\nsettings: {current_curve: rf}\n"+
		"at_close:\n  2026-01-31: {market: ../us_stat_two_entities/market/2026-01-31.yaml}\n")
	writeIFRS17GroupsPlan(t, dir, valuation, "rf", "")
	_, p, run := ifrs17Close(t, model)
	if len(run.Failed) > 0 {
		t.Fatalf("failed %v", run.Failed)
	}
	products, err := compile.LoadIFRS17Products(filepath.Join(dir, "regimes", "ifrs17_groups", compile.IFRS17ProductsFile))
	if err != nil {
		t.Fatal(err)
	}
	settings, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	spots := curveSpots(t, filepath.Join(dir, "..", "us_stat_two_entities", "market", "2026-01-31.yaml"), "rf", 36)
	checked := 0
	for _, l := range settings.Lines {
		a := unitAggregate(t, run, "ifrs17", l.Name)
		pr := products[string(l.Product)]
		d, err := compile.TimedCurveDiscount(spots, 0, a.Len())
		if err != nil {
			t.Fatal(err)
		}
		net, err := a.PVNetAt(d)
		if err != nil {
			t.Fatal(err)
		}
		for _, share := range []float64{1, 0.6} {
			v, err := compile.IFRS17FCF(a, d, compile.IFRS17Basis{MaintenanceShare: share, AcquisitionShare: share, InvestmentComponent: pr.InvestmentComponent, CoverageUnits: pr.CoverageUnits})
			if err != nil {
				t.Fatal(err)
			}
			if got := v.FCF() + v.NotAttributable - v.Hedge; math.Abs(got+net) > 0.005 {
				t.Errorf("%s (%s), shares %v: components %.4f + not attributable %.4f − hedge %.4f = %.4f, −PV of the net cash flow %.4f",
					l.Name, l.Product, share, v.FCF(), v.NotAttributable, v.Hedge, got, -net)
			}
			if share == 1 {
				if got := scalar(t, p.Dir, "ifrs17/fcf_locked/unit="+l.Name); !nearCent(got, v.FCF()) {
					t.Errorf("%s: the close's group value %.4f, the function's %.4f", l.Name, got, v.FCF())
				}
			}
		}
		checked++
	}
	if checked < 18 {
		t.Errorf("%d lines checked", checked)
	}
}

// The two passes read the same projections: the run nodes' keys do not
// change with the locked-in stand-in's curve, nor with an expense share;
// a change of the current curve re-runs the interest-reading lines' runs
// (through the forward path) only, never the term group's.
func TestIFRS17TwoCurvesOneProjection(t *testing.T) {
	keys := func(t *testing.T, locked, extra string, market func(dir string)) map[string]string {
		t.Helper()
		model, dir := ifrs17Groups(t, "", locked, extra)
		if market != nil {
			market(dir)
		}
		_, _, run := ifrs17Close(t, model)
		if len(run.Open) > 0 || len(run.Failed) > 0 {
			t.Fatalf("open %v failed %v", run.Open, run.Failed)
		}
		out := map[string]string{}
		for _, n := range run.Report.Nodes {
			if strings.HasPrefix(n.ID, "lcf/") {
				out[n.ID] = string(n.Key)
			}
		}
		for _, line := range []string{"term", "wl", "spia", "term_coins"} {
			for _, step := range []string{"fcf_current", "fcf_locked"} {
				id := "ifrs17/" + step + "/unit=" + line
				deps := run.Report.Dependencies(id)
				if !slices.ContainsFunc(deps, func(d string) bool { return d == "ifrs17/base/unit="+line }) {
					t.Errorf("%s reads %v, not its group's run", id, deps)
				}
			}
		}
		if len(out) == 0 {
			t.Fatal("no projection nodes")
		}
		return out
	}
	base := keys(t, "other", "", nil)
	if other := keys(t, "ifrs_rf", "", nil); !mapsEqual(base, other) {
		t.Errorf("the locked-in stand-in's curve changed a projection: %v, %v", base, other)
	}
	if shared := keys(t, "other", "", func(dir string) {
		path := filepath.Join(dir, "valuations", "ifrs17.yaml")
		write(t, path, strings.Replace(readText(t, path), "settings:\n", "settings:\n  acquisition_expense_share: 0.5\n", 1))
	}); !mapsEqual(base, shared) {
		t.Errorf("an expense share changed a projection")
	}
	// The current curve moved: the term lines read no interest.
	moved := keys(t, "other", "", func(dir string) {
		path := filepath.Join(dir, "market", "2026-01-31.yaml")
		write(t, path, strings.Replace(readText(t, path), "1m: 0.0300, 1y: 0.0320", "1m: 0.0310, 1y: 0.0330", 1))
	})
	for id, k := range base {
		if strings.HasPrefix(id, "lcf/term") && moved[id] != k {
			t.Errorf("%s re-ran when the current curve moved", id)
		}
	}
}

// mapsEqual reports whether two maps of keys are equal.
func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// A whole life group's investment component is the cash value paid to the
// policies that leave, by hand (full surrenders whole, maturities whole);
// a term group's is 0. The mixed fixture's whole life has no cash value
// basis, so the all-products fixture's whole life line is read, on the
// test nonforfeiture basis (and its preneed line).
func TestIFRS17InvestmentComponent(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	model, dir := allProducts(t)
	model.Nonforfeiture = filepath.Join(repo, "testdata", "nonforfeiture", "preneed_us_snfl.yaml")
	valuation := filepath.Join(dir, "valuation.yaml")
	write(t, valuation, "format_version: 1\nbasis: ifrs17\nentities: [co]\nhorizon_years: 3\ncloses: closes\nsettings: {current_curve: rf}\n"+
		"at_close:\n  2026-01-31: {market: ../us_stat_two_entities/market/2026-01-31.yaml}\n")
	writeIFRS17GroupsPlan(t, dir, valuation, "rf", "")
	_, _, run := ifrs17Close(t, model)
	paid := map[string]float64{}
	for _, line := range []string{"wl", "preneed"} {
		a := unitAggregate(t, run, "ifrs17", line)
		r := reportResult(t, run.Report, "ifrs17/fcf_current/unit="+line+"/investment_component")
		for m := range 12 {
			want := a.Surrenders[m] - a.PartialWithdrawals[m] // full surrenders and maturities, whole
			paid[line] += want
			if !nearCent(r.MonthlyPath[m+1], want) {
				t.Errorf("%s month %d: investment component %.2f, the cash value paid on exit %.2f", line, m+1, r.MonthlyPath[m+1], want)
			}
		}
	}
	if paid["wl"] <= 0 {
		t.Errorf("the whole life line pays no cash value in its first year: %v", paid)
	}
	term := reportResult(t, run.Report, "ifrs17/fcf_current/unit=term/investment_component")
	if term.Scalars[0].Value != 0 || slices.ContainsFunc(term.MonthlyPath, func(x float64) bool { return x != 0 }) {
		t.Errorf("term's investment component %v %v", term.Scalars[0].Value, term.MonthlyPath)
	}
}

// A term group's future coverage units are its face in force by month (each
// record's policies in force times its face, with or without expected
// deaths: at the valuation date every record's face × policy count),
// discounted at the curve by hand, and their plain sum under
// coverage_units_discount: none.
func TestIFRS17CoverageUnits(t *testing.T) {
	for _, tc := range []struct {
		extra        string
		undiscounted bool
	}{{"", false}, {"  coverage_units_discount: none\n", true}} {
		model, dir := ifrs17Groups(t, "", "other", "")
		if tc.extra != "" {
			path := filepath.Join(dir, "valuations", "ifrs17.yaml")
			write(t, path, strings.Replace(readText(t, path), "settings:\n", "settings:\n"+tc.extra, 1))
		}
		_, p, run := ifrs17Close(t, model)
		a := unitAggregate(t, run, "ifrs17", "term")
		spots := curveSpots(t, filepath.Join(dir, "market", "2026-01-31.yaml"), "other", 15*12)
		header, rows, ids := inforceRows(t, filepath.Join(dir, "inforce", "term.csv"))
		opening := 0.0
		for _, id := range ids {
			face, err1 := strconv.ParseFloat(column(t, header, rows[id], "face"), 64)
			count, err2 := strconv.ParseFloat(column(t, header, rows[id], "policy_count"), 64)
			if err1 != nil || err2 != nil {
				t.Fatalf("%s: face or policy count: %v %v", id, err1, err2)
			}
			opening += face * count
		}
		if got := a.DBInForce.DeathBenefitInForce[0]; math.Abs(got-opening) > 1e-6 {
			t.Errorf("term's face in force at the valuation date %.2f, by hand %.2f", got, opening)
		}
		want := 0.0
		for m := range a.Len() {
			units := a.DBInForce.DeathBenefitInForce[m] // level term: the face in force
			if !tc.undiscounted {
				units *= math.Pow(1+spots[m], -float64(m)/12)
			}
			want += units
		}
		if got := scalar(t, p.Dir, "ifrs17/fcf_locked/unit=term/cu_future"); !nearCent(got, want) || want <= 0 {
			t.Errorf("undiscounted %v: term's future coverage units %.2f, by hand %.2f", tc.undiscounted, got, want)
		}
	}
}

// With a file of three scenarios the close gives under ifrs17_stochastic,
// each component is the mean of the three single-scenario values.
func TestIFRS17StochasticMean(t *testing.T) {
	model, dir := ifrs17Groups(t, "", "other", "")
	writeThree(t, dir)
	_, p, run := ifrs17Close(t, model)
	if len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("open %v failed %v", run.Open, run.Failed)
	}
	r := reportResult(t, run.Report, "ifrs17/base/unit=wl")
	vs := r.Lines["wl"]
	if len(vs) != 3 {
		t.Fatalf("whole life projected on %d scenarios, want 3", len(vs))
	}
	d := handDiscount(curveSpots(t, filepath.Join(dir, "market", "2026-01-31.yaml"), "ifrs_rf", 15*12), 0)
	mean := map[string]float64{}
	for _, v := range vs {
		for k, x := range handFCF(v.Total(), d, productBasis["whole_life"]) {
			mean[k] += x / 3
		}
	}
	checkComponents(t, p.Dir, "ifrs17/fcf_current/unit=wl", mean)
}

// writeThree writes a three-scenario interest file and names it in the
// close's market file under ifrs17_stochastic.
func writeThree(t *testing.T, dir string) {
	t.Helper()
	writePaths(t, dir, "three", "1,0,0.03,0.03,0.03\n2,0,0.04,0.045,0.05\n3,0,0.05,0.055,0.06\n")
}

// writePaths writes an interest scenario file (name, its rows: scenario,
// time, then the 3m, 5y and 10y rates) and names it in the close's market
// file under ifrs17_stochastic.
func writePaths(t *testing.T, dir, name, rows string) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	layout := readText(t, filepath.Join(repo, "testdata", "interest_scenarios.yaml"))
	layout = strings.Replace(layout, "path: interest_scenarios.csv", "path: "+name+".csv", 1)
	if !strings.Contains(layout, "path: "+name+".csv") {
		t.Fatal("the scenario file's description names its data another way")
	}
	scen := filepath.Join(dir, "market", "scenarios")
	write(t, filepath.Join(scen, name+".yaml"), layout)
	write(t, filepath.Join(scen, name+".csv"), "scenario,time,3m,5y,10y\n"+rows)
	path := filepath.Join(dir, "market", "2026-01-31.yaml")
	write(t, path, readText(t, path)+"shock_sets:\n  ifrs17_stochastic: {file: scenarios/"+name+".yaml}\n")
}

// On the payout case a maintenance share of 0.6 lowers expenses by 40% of
// the maintenance expense's PV, by hand, and leaves premium tax and
// commissions whole; the run nodes' keys are the same with and without
// the share (nothing projected again).
func TestIFRS17ExpenseShares(t *testing.T) {
	run := func(t *testing.T, extra string) (*Period, *RunResult, string) {
		model, dir := ifrs17Groups(t, "payout", "other", "")
		if extra != "" {
			path := filepath.Join(dir, "valuations", "ifrs17.yaml")
			write(t, path, strings.Replace(readText(t, path), "settings:\n", "settings:\n"+extra, 1))
		}
		_, p, r := ifrs17Close(t, model)
		if len(r.Open) > 0 || len(r.Failed) > 0 {
			t.Fatalf("open %v failed %v", r.Open, r.Failed)
		}
		return p, r, dir
	}
	p1, r1, dir := run(t, "")
	p6, r6, _ := run(t, "  maintenance_expense_share: 0.6\n")
	a := unitAggregate(t, r1, "ifrs17", "spia")
	spots := curveSpots(t, filepath.Join(dir, "..", "market", "2026-01-31.yaml"), "ifrs_rf", 45*12)
	D := func(m int) float64 { return math.Pow(1+spots[min(m, len(spots)-1)], -float64(m)/12) }
	maintenance := 0.0
	for m := range a.Len() {
		maintenance += (a.Expenses[m] - a.AcqExpenses[m] - a.PremiumTax[m]) * D(m) * math.Pow(D(m+1)/D(m), a.Timing.Maintenance)
	}
	e1, e6 := scalar(t, p1.Dir, "ifrs17/fcf_current/unit=spia/expenses"), scalar(t, p6.Dir, "ifrs17/fcf_current/unit=spia/expenses")
	if maintenance <= 0 || !nearCent(e1-e6, 0.4*maintenance) {
		t.Errorf("expenses %.2f at 0.6, %.2f whole: lowered %.2f, by hand 40%% of %.2f = %.2f", e6, e1, e1-e6, maintenance, 0.4*maintenance)
	}
	if na := scalar(t, p6.Dir, "ifrs17/fcf_current/unit=spia/not_attributable"); !nearCent(na, 0.4*maintenance) {
		t.Errorf("not attributable %.2f, by hand %.2f", na, 0.4*maintenance)
	}
	text := compile.IFRS17NotAttributableText("spia", scalar(t, p6.Dir, "ifrs17/fcf_current/unit=spia/not_attributable"))
	if !slices.Contains(ifrs17Requirements(t, p6).Information, text) {
		t.Errorf("the close does not say %q: %q", text, ifrs17Requirements(t, p6).Information)
	}
	for _, n := range r1.Report.Nodes {
		if !strings.HasPrefix(n.ID, "lcf/") && !strings.Contains(n.ID, "/base/") {
			continue
		}
		o, ok := r6.Report.Node(n.ID)
		if !ok || o.Key != n.Key {
			t.Errorf("%s: key %s without the share, %s with it", n.ID, n.Key, o.Key)
		}
	}
}
