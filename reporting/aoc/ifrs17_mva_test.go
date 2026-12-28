package aoc

import (
	"fmt"
	"math"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// The market value adjustment paid on surrender, through real closes: a
// multi-year guaranteed annuity cohort of two records, no deaths, no
// expenses, maturing at 65, 12% lapses, a 5% surrender charge and an adjustment against a
// flat 3%. "gain" is credited 5%, so its adjustment is positive; "loss" is
// credited 1%, so its adjustment is negative. Every value is made up.

const (
	mvaD1 = "2026-01-31"
	mvaD2 = "2026-04-30"
)

// mvaByHand works the quarter after mvaD1 out by hand, undiscounted: the
// surrenders of each record before any adjustment (account value less
// charge), and the adjustments paid on them, positive and negative apart.
// Issued 2025-07-01, both are 7 months old at mvaD1, with a 60-month
// adjustment period; surrenders are paid mid-month.
func mvaByHand() (before, gains, losses float64) {
	w := 1 - math.Pow(1-0.12, 1.0/12)
	for _, credited := range []float64{0.05, 0.01} {
		lives := 100.0
		for m := range 3 {
			av := 10000 * math.Pow(1+credited, (float64(m)+0.5)/12)
			adj := math.Pow((1+credited)/1.03, (60-7-float64(m)-0.5)/12) - 1
			out := lives * w * av
			before += out * 0.95
			gains += out * max(adj, 0)
			losses += out * min(adj, 0)
			lives *= 1 - w
		}
	}
	return before, gains, losses
}

func mvaModel(t *testing.T, component string) *csmChain {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"projection.yaml": "valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\ncash_flow_timing: 0.5\n" +
			"valuations: [{name: ifrs17, file: valuations/ifrs17.yaml}]\nstructure: {entities: entities.yaml, blocks: blocks.yaml}\n" +
			"lines_of_business:\n  - {name: myga, product: fda, inforce: inforce.csv, inforce_layout: layout.yaml, assumptions: myga.yaml}\n",
		"entities.yaml": "format_version: 1\nentities: [{name: co, year_end: 12-31}]\n",
		"blocks.yaml":   "blocks:\n  - {name: annuities, entity: co, fungibility: pooled, lines: [myga]}\n",
		"layout.yaml": "name: myga\nfile: {type: delimited, delimiter: ',', header: true}\nfields:\n" +
			"  id: {column: id}\n  plan_code: {value: MYGA5}\n  sex: {value: M}\n  issue_age: {value: 60}\n" +
			"  issue_date: {column: issue_date, date_format: YYYY-MM-DD}\n  face: {value: 0}\n  policy_count: {column: policy_count}\n" +
			"  premium_mode: {value: single}\n  pay_years: {value: 1}\n  modal_premium: {value: 9800}\n" +
			"  account_value: {column: account_value}\n  credited_rate: {column: credited_rate}\n",
		"inforce.csv": "id,issue_date,policy_count,account_value,credited_rate\ngain,2025-07-01,100,10000,0.05\nloss,2025-07-01,100,10000,0.01\n",
		"mort.csv":    "sex,issue_age,policy_year,rate\nM,60,1,0\n",
		"myga.yaml": "format_version: 2\ndiscount_rate: 0.03\nmaturity_age: 65\nmortality: {table: mort.csv}\nlapse: {rates_by_policy_year: [0.12]}\n" +
			"account_value:\n  premium_type: single\n  crediting:\n    guarantee_months: 60\n    stub: {rate: 0.03}\n    issue: {rate: 0.03}\n    renewal: {rate: 0.03}\n" +
			"  contract:\n    surrender_charge_by_policy_year: [0.05]\n" +
			"    market_value_adjustment: {period_months: 60, renews: false, market_rate: {rate: 0.03}}\n",
		"valuations/ifrs17.yaml": "basis: ifrs17\nfirst_valuation_date: 2026-01-31\nhorizon_years: 5\ncloses: closes\nsettings: {current_curve: rf}\n" + component +
			"at_close:\n  2026-01-31: {market: ../market/2026-01-31.yaml}\n  2026-04-30: {market: ../market/2026-04-30.yaml, actuals: ../actuals.csv}\n",
		"market/2026-01-31.yaml": "format_version: 1\nvaluation_date: 2026-01-31\ncurves:\n  - {name: rf, values: {1m: 0.03, 1y: 0.03}}\n",
		"market/2026-04-30.yaml": "format_version: 1\nvaluation_date: 2026-04-30\ncurves:\n  - {name: rf, values: {1m: 0.03, 1y: 0.03}}\n",
		"actuals.csv":            "line,cohort,item,amount\n",
	} {
		write(t, filepath.Join(dir, name), body)
	}
	return ifrsTwoChain(t, dir, period.Model{Projection: filepath.Join(dir, "projection.yaml"), Nonforfeiture: "none", Financials: "none"}, "ifrs17", "")
}

// mvaCloses runs both closes, the second on the first's records carried a
// quarter, and gives the cohort's figures at the second, its liability for
// remaining coverage and investment components paid among them.
func mvaCloses(t *testing.T, component, actuals string) map[string]float64 {
	t.Helper()
	c := mvaModel(t, component)
	c.closes(t, csmClose{date: mvaD1}, csmClose{date: mvaD2, edit: func(t *testing.T, dir string) {
		lives := 100 * math.Pow(1-0.12, 0.25)
		write(t, filepath.Join(dir, "inforce.csv"), fmt.Sprintf("id,issue_date,policy_count,account_value,credited_rate\ngain,2025-07-01,%.12f,%.12f,0.05\nloss,2025-07-01,%[1].12f,%[3].12f,0.01\n",
			lives, 10000*math.Pow(1.05, 0.25), 10000*math.Pow(1.01, 0.25)))
		write(t, filepath.Join(dir, "actuals.csv"), "line,cohort,item,amount\n"+actuals)
	}})
	rows := ifrsGroupRows(t, c.ps[1])
	if len(rows) != 1 {
		t.Fatalf("%d cohorts, want the one", len(rows))
	}
	out := map[string]float64{}
	for _, m := range rows {
		for k, v := range m {
			out[k] = v
		}
	}
	for _, r := range csvRows(t, filepath.Join(c.ps[1].Dir, compile.IFRS17ReconciliationFile)) {
		if r["level"] == compile.IFRS17LevelCohort && r["table"] == compile.IFRS17Reconcile100 && r["row"] == compile.RowInvCompPaid {
			out["investment components paid"] = -num(t, r["liability_for_incurred_claims"])
		}
	}
	// The cohort holds a margin: revenue without its release is the claims
	// expected.
	out["revenue before the release"] = out["insurance_revenue"] - out["release"]
	return out
}

func checkMVA(t *testing.T, got, want map[string]float64) {
	t.Helper()
	for k, w := range want {
		if g, ok := got[k]; !ok || math.Abs(g-w) > 0.005 {
			t.Errorf("%s %.4f, want %.4f", k, g, w)
		}
	}
}

// TestIFRS17PositiveMVAIsAClaim: the record with a positive adjustment has
// it in insurance revenue and insurance service expenses; the record with
// a negative one has the lower amount paid as its investment component,
// and does not net the other's. The liability is the same as with the
// whole surrender an investment component (the choice of the cash value).
func TestIFRS17PositiveMVAIsAClaim(t *testing.T) {
	before, gains, losses := mvaByHand()
	if gains < 100 || losses > -100 {
		t.Fatalf("adjustments %.2f and %.2f: the case tests neither sign", gains, losses)
	}
	got := mvaCloses(t, "", "")
	checkMVA(t, got, map[string]float64{
		"revenue before the release": gains, "insurance_service_expenses": gains,
		"investment components paid": before + losses, "investment_component_experience": 0, "loss_component": 0,
	})
	whole := mvaCloses(t, "ifrs17: {lines: {myga: {investment_component: cash_value}}}\n", "")
	checkMVA(t, whole, map[string]float64{
		"revenue before the release": 0, "insurance_service_expenses": 0, "investment components paid": before + gains + losses,
	})
	for _, k := range []string{"lrc", "release", "csm", "fcf_current", "risk_adjustment"} {
		a, okA := got[k]
		b, okB := whole[k]
		if okA != okB || math.Abs(a-b) > 1e-6 {
			t.Errorf("%s %.6f, with the surrender whole %.6f", k, a, b)
		}
	}
	if got["lrc"] <= 0 || got["csm"] <= 0 {
		t.Errorf("the liability for remaining coverage is %.2f and the margin %.2f: the case compares nothing", got["lrc"], got["csm"])
	}
}

// TestIFRS17MVAActuals: actuals equal to the expected amounts, the positive
// adjustment in claims and left out of investment_components, move nothing.
// Left in, the investment components are above those expected by it, and
// the difference goes to the future service (B96(c)).
func TestIFRS17MVAActuals(t *testing.T) {
	before, gains, losses := mvaByHand()
	paid := before + gains + losses
	rows := func(component float64) string {
		return fmt.Sprintf("myga,,claims,%.8f\nmyga,,investment_components,%.8f\n", paid, component)
	}
	checkMVA(t, mvaCloses(t, "", rows(paid-gains)), map[string]float64{
		"revenue before the release": gains, "insurance_service_expenses": gains, "investment_component_experience": 0,
	})
	checkMVA(t, mvaCloses(t, "", rows(paid)), map[string]float64{
		"revenue before the release": gains, "insurance_service_expenses": 0, "investment_component_experience": -gains,
	})
}
