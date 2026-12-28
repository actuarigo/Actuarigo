package aoc

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// Investment components repaid that no cohort forecast (B96(c)), each
// through real closes of testdata/reporting/ifrs17_repayment. The whole
// life and joining figures are check/replication/ifrs17/whole_life_cash.py's
// (--unexpected, --joiners), which reads nothing the program wrote.

// repaymentModel is a copy of a case of the fixture and its chain.
func repaymentModel(t *testing.T, name string) *csmChain {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", "reporting", "ifrs17_repayment", name))); err != nil {
		t.Fatal(err)
	}
	return ifrsTwoChain(t, dir, period.Model{Projection: filepath.Join(dir, "projection.yaml"), Nonforfeiture: "none", Financials: "none"}, "ifrs17", "")
}

// inforceOf makes the case's in-force file the date's, with more records.
func inforceOf(t *testing.T, dir, date, more string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "inforce", date+".csv"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "inforce.csv"), string(raw)+more)
}

// repaymentClose is a close on the date's in-force file, with more records
// and, given, its actuals rows.
func repaymentClose(date, more, actuals string) csmClose {
	return csmClose{date: date, edit: func(t *testing.T, dir string) {
		inforceOf(t, dir, date, more)
		if actuals != "" {
			write(t, filepath.Join(dir, "actuals.csv"), "line,cohort,item,amount\n"+actuals)
		}
	}}
}

// cohortFigures are a close's figures of its cohort of the profitability:
// ifrs17_cohorts.csv's, with the claims (the reconciliation's incurred
// claims and expenses) and its rows of the liability for remaining
// coverage under their names.
func cohortFigures(t *testing.T, p *period.Period, profitability string) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17GroupsFile)) {
		if r["profitability"] != profitability {
			continue
		}
		for _, k := range []string{"csm", "loss_component", "lrc", "insurance_revenue", "insurance_service_expenses"} {
			out[k] = num(t, r[k])
		}
		for _, k := range compile.IFRS17CSMParts[2:] {
			out[k] = num(t, r[k])
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s: no %s cohort", p.Date, profitability)
	}
	for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17ReconciliationFile)) {
		if r["level"] != compile.IFRS17LevelCohort || r["profitability"] != profitability || r["table"] != compile.IFRS17Reconcile100 {
			continue
		}
		out["lrc: "+r["row"]] = num(t, r["lrc_excluding_loss_component"]) + num(t, r["loss_component"])
		out["lic: "+r["row"]] = num(t, r["liability_for_incurred_claims"])
	}
	return out
}

// checkFigures compares the close's figures with those wanted, to the cent.
func checkFigures(t *testing.T, at string, got, want map[string]float64) {
	t.Helper()
	for k, w := range want {
		g, ok := got[k]
		if !ok || math.Abs(g-w) > 0.0051 {
			t.Errorf("%s: %s %.2f, want %.2f", at, k, g, w)
		}
	}
}

const (
	repaymentD1 = "2026-01-31"
	repaymentD2 = "2026-04-30"
	repaymentD3 = "2026-07-31"
	// 30 policies issued in April into the existing cohort, one premium of
	// 1,400 each paid: 42,000 of the line's 420,000.
	repaymentJoiners = "joiner,M,40,2026-04-01,10000,30,monthly,2,1400,,0\n"
)

// TestIFRS17RepaymentMovement: a whole life cohort's 2,000 of cash value
// repaid that it did not forecast lowers the margin before its release
// (B96(c), 44(c), (e)) and is no insurance claim (84, 85): every movement
// of the margin and of the liability from the opening to the closing.
func TestIFRS17RepaymentMovement(t *testing.T) {
	c := repaymentModel(t, "whole_life")
	c.closes(t, repaymentClose(repaymentD1, "", ""), repaymentClose(repaymentD2, "", ""))
	checkFigures(t, repaymentD1, cohortFigures(t, c.ps[0], "Other"), map[string]float64{"csm": 1945108.10, "loss_component": 0, "lrc": 140000})
	got := cohortFigures(t, c.ps[1], "Other")
	checkFigures(t, repaymentD2, got, map[string]float64{
		// The margin: 1,945,108.10 at the opening.
		"accretion": 19165.94, "new": 0, "experience": 0, "non_economic": 0, "premium_experience": 0,
		"investment_component_experience": -2000, "release": 291315.64, "csm": 1670958.40,
		"loss_component": 0, "loss_on_onerous": 0, "lc_reversal": 0, "lc_allocation": 0,
		"insurance_revenue": 323440.03, "insurance_service_expenses": 31453.07, "lrc": 233125.91,
		// The liability: the principal leaves it and is no revenue.
		"lrc: " + compile.RowOpening: 140000, "lrc: " + compile.RowRevenue: -323440.03, "lrc: " + compile.RowInvComponents: -2000,
		"lrc: " + compile.RowClosing:  233125.91,
		"lic: " + compile.RowIncurred: 31453.07, "lic: " + compile.RowInvComponents: 2000,
		"lic: " + compile.RowClaimsPaid: -31453.07, "lic: " + compile.RowInvCompPaid: -2000, "lic: " + compile.RowClosing: 0,
	})
	if f := got["release"] / (got["release"] + got["csm"]); math.Abs(f-0.148458185) > 1e-9 {
		t.Errorf("release fraction %.9f, want 0.148458185", f)
	}
	checkRollForward(t, repaymentD2, 1945108.10, 0, got)
}

// checkRollForward adds the margin, the loss component and both
// liabilities from the opening to the closing.
func checkRollForward(t *testing.T, at string, csm, lc float64, got map[string]float64) {
	t.Helper()
	for _, k := range []string{"new", "accretion", "model_setup", "experience", "non_economic", "premium_experience", "investment_component_experience", "loss_on_onerous"} {
		csm += got[k]
	}
	csm -= got["lc_reversal"] + got["release"]
	lc += got["loss_on_onerous"] - got["lc_reversal"] - got["lc_allocation"]
	sums := map[string]float64{}
	for k, v := range got {
		if side, row, ok := strings.Cut(k, ": "); ok && row != compile.RowClosing {
			sums[side] += v
		}
	}
	checkFigures(t, at+" added up", map[string]float64{"csm": csm, "loss_component": lc, "lrc": sums["lrc"], "lic": sums["lic"]},
		map[string]float64{"csm": got["csm"], "loss_component": got["loss_component"], "lrc": got["lrc"], "lic": got["lic: "+compile.RowClosing]})
}

// TestIFRS17RepaymentOnerous: an onerous universal life cohort's 1,000
// repaid that it did not forecast has no margin to lower: insurance claims
// fall by it and the loss component rises by it (48 to 52), so the close's
// totals stand, and the next close allocates 395.07 more of the loss
// component. Against the same closes with the 1,000 given as claims. The
// case has no account value: it tests the mechanics, not whether such a
// payment is an investment component.
func TestIFRS17RepaymentOnerous(t *testing.T) {
	const claims = "guaranteed,,claims,32123.31911322843\n"
	run := func(actuals string) *csmChain {
		c := repaymentModel(t, "universal_life")
		c.closes(t, repaymentClose(repaymentD1, "", ""), repaymentClose(repaymentD2, "", actuals), csmClose{date: repaymentD3, edit: func(t *testing.T, dir string) {
			inforceOf(t, dir, repaymentD3, "")
			replaceIn(t, filepath.Join(dir, "guaranteed.yaml"), "- 0.12", "- 0.2")
		}})
		return c
	}
	with, without := run(claims+"guaranteed,,investment_components,1000\n"), run(claims+"guaranteed,,investment_components,0\n")
	figures := func(c *csmChain, k int) map[string]float64 { return cohortFigures(t, c.ps[k], "Onerous") }
	april, july := figures(with, 1), figures(with, 2)
	checkFigures(t, repaymentD2, april, map[string]float64{
		"csm": 0, "release": 0, "investment_component_experience": -1000, "loss_on_onerous": 1000, "lc_allocation": 38728.63, "loss_component": 93042.49,
		"insurance_revenue": 57.47, "insurance_service_expenses": -6311.59, "lrc": 92413.64,
		"lic: " + compile.RowClaimsPaid: -31123.32, "lic: " + compile.RowInvCompPaid: -1000, "lrc: " + compile.RowInvComponents: -1000,
	})
	checkFigures(t, repaymentD3, july, map[string]float64{
		"csm": 0, "loss_on_onerous": 0, "lc_allocation": 36758.69, "loss_component": 55420.89,
		"insurance_revenue": -135.59, "insurance_service_expenses": -8149.81, "lrc": 55423.49,
	})
	opening := figures(with, 0)["loss_component"]
	checkRollForward(t, repaymentD2, 0, opening, april)
	checkRollForward(t, repaymentD3, 0, april["loss_component"], july)
	for k, moved := range []map[string]float64{1: {
		"investment_component_experience": -1000, "loss_on_onerous": 1000, "loss_component": 1000,
		"lic: " + compile.RowClaimsPaid: 1000, "lic: " + compile.RowInvCompPaid: -1000,
		"lic: " + compile.RowIncurred: -1000, "lic: " + compile.RowInvComponents: 1000,
		"lrc: " + compile.RowOnerous: 1000, "lrc: " + compile.RowInvComponents: -1000,
	}, 2: {
		"lc_allocation": 395.07, "lc_allocation_ra": july["lc_allocation_ra"] - figures(without, 2)["lc_allocation_ra"],
		"loss_component": 604.93, "insurance_revenue": -395.07, "insurance_service_expenses": -395.07,
		"lrc: " + compile.RowRevenue: 395.07, "lrc: " + compile.RowLCAllocation: -395.07,
	}} {
		if k == 0 {
			continue
		}
		a, b := figures(with, k), figures(without, k)
		for name, x := range a {
			if d := x - b[name]; math.Abs(d-moved[name]) > 0.0051 {
				t.Errorf("%s: the repayment moves %s by %.2f, want %.2f", with.ps[k].Date, name, d, moved[name])
			}
		}
	}
}

// TestIFRS17RepaymentWithJoiners: contracts joining a cohort take the same
// part of a line's claims as of the investment components in them. The
// quarter's 2,000 of claims is all principal: no insurance claim, the same
// figures whether the actuals are the line's or the cohort's. (With only the
// others' principal taken out of claims, service expenses are -200.00; with
// none taken out, 1,800.00.)
func TestIFRS17RepaymentWithJoiners(t *testing.T) {
	const cohort = "plain/whole_life/2026/other/co"
	for _, by := range []string{"", cohort} {
		t.Run(map[string]string{"": "line", cohort: "cohort"}[by], func(t *testing.T) {
			c := repaymentModel(t, "whole_life")
			c.closes(t, repaymentClose(repaymentD1, "", ""), repaymentClose(repaymentD2, repaymentJoiners,
				fmt.Sprintf("plain,%s,premiums,420000\nplain,%[1]s,claims,2000\nplain,%[1]s,investment_components,2000\n", by)))
			got := cohortFigures(t, c.ps[1], "Other")
			checkFigures(t, repaymentD2, got, map[string]float64{
				"insurance_service_expenses": 0, "insurance_revenue": 319144.18, "csm": 2221221.38, "lrc": 241856.46, "loss_component": 0,
				"accretion": 19165.94, "release": 287019.79, "loss_on_onerous": 0, "lc_allocation": 0,
				"lrc: " + compile.RowOpening: 140000, "lrc: " + compile.RowPremiums: 420000, "lrc: " + compile.RowClosing: 241856.46,
			})
			checkRollForward(t, repaymentD2, 1945108.10, 0, got)
			// The line's row and the cohort's place the same amounts between
			// the contracts joining and the others differently; the sums agree.
			checkFigures(t, repaymentD2+" both", map[string]float64{
				"margin":         got["new"] + got["investment_component_experience"] + got["premium_experience"],
				"principal paid": got["lrc: "+compile.RowInvCompPaid] + got["lic: "+compile.RowInvCompPaid],
				"claims paid":    got["lrc: "+compile.RowClaimsPaid] + got["lic: "+compile.RowClaimsPaid],
			}, map[string]float64{"margin": 583532.43 - 2000 - 37565.30, "principal paid": -2000, "claims paid": 0})
		})
	}
}

// TestIFRS17RepaymentWithJoinersForecast: the same where the cohort did
// forecast repayments: the joining contracts take a tenth of the claims
// and a tenth of the principal in them, so the cohort's insurance claims
// are nine tenths of the line's.
func TestIFRS17RepaymentWithJoinersForecast(t *testing.T) {
	c := repaymentModel(t, "whole_life")
	replaceIn(t, filepath.Join(c.dir, "plain.yaml"), "rates_by_policy_year: [0]", "rates_by_policy_year: [0.24]")
	c.closes(t, repaymentClose(repaymentD1, "", ""), repaymentClose(repaymentD2, repaymentJoiners,
		"plain,,premiums,420000\nplain,,claims,40000\nplain,,investment_components,39000\n"))
	got := cohortFigures(t, c.ps[1], "Other")
	expected := -got["investment_component_experience"] // actual less expected
	expected = 0.9*39000 - expected
	if expected <= 0 {
		t.Fatalf("the cohort forecast %.2f of investment components: the case tests nothing", expected)
	}
	checkFigures(t, repaymentD2, got, map[string]float64{
		"insurance_service_expenses": 900, "lic: " + compile.RowClaimsPaid: -900, "lic: " + compile.RowInvCompPaid: -35100,
		"lrc: " + compile.RowClaimsPaid: -100, "lrc: " + compile.RowInvCompPaid: -3900,
	})
}

// TestIFRS17RepaymentBesideNewCohort: a line's sole cohort recognized
// before the close owns the repayment although the line's new contracts
// form a cohort of their own; those take their share, by premiums, of the
// claims and of the principal alike.
func TestIFRS17RepaymentBesideNewCohort(t *testing.T) {
	c := repaymentModel(t, "whole_life")
	// Premiums of 400 a month: onerous, so a cohort of its own.
	c.closes(t, repaymentClose(repaymentD1, "", ""), repaymentClose(repaymentD2, "low,M,40,2026-04-01,10000,105,monthly,2,400,,0\n",
		"plain,,premiums,420000\nplain,,claims,2000\nplain,,investment_components,2000\n"))
	old, fresh := cohortFigures(t, c.ps[1], "Other"), cohortFigures(t, c.ps[1], "Onerous")
	checkFigures(t, repaymentD2+" the cohort recognized before", old, map[string]float64{
		"investment_component_experience": -1800, "lic: " + compile.RowClaimsPaid: 0, "lic: " + compile.RowInvCompPaid: -1800, "insurance_service_expenses": 0,
	})
	checkFigures(t, repaymentD2+" the new cohort", fresh, map[string]float64{
		"lrc: " + compile.RowClaimsPaid: 0, "lrc: " + compile.RowInvCompPaid: -200, "lrc: " + compile.RowPremiums: 42000,
	})
}

// openClose runs a close after its edits and signs nothing: its open items.
func openClose(t *testing.T, c *csmChain, cl csmClose) (*period.Period, []string) {
	t.Helper()
	setValuationDate(t, c.dir, cl.date)
	cl.edit(t, c.dir)
	p, err := c.f.New(c.model, cl.date, c.ps[len(c.ps)-1].Date)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Failed) > 0 {
		t.Fatalf("close %s: failed %v", p.Date, res.Failed)
	}
	return p, res.Open
}

const (
	// 100 policies issued a year earlier: a second cohort of the product.
	repaymentOlder = "older,M,40,2025-03-01,10000,100,monthly,2,1400,,0\n"
	cohort2025     = "plain/whole_life/2025/other/co"
	cohort2026     = "plain/whole_life/2026/other/co"
)

// TestIFRS17RepaymentSeveralCohorts: an investment component repaid that
// none of a product's two cohorts forecast has no cohort to go to. The
// close says so once, shows it in insurance claims and is not signed; with
// the actuals by cohort it signs, and that cohort's margin takes it.
func TestIFRS17RepaymentSeveralCohorts(t *testing.T) {
	const claims = 63000.0
	first := repaymentClose(repaymentD1, repaymentOlder, "")
	c := repaymentModel(t, "whole_life")
	c.close(t, first)
	p, open := openClose(t, c, repaymentClose(repaymentD2, repaymentOlder, fmt.Sprintf("plain,,claims,%.0f\nplain,,investment_components,2000\n", claims)))
	if want := []string{"ifrs17: " + compile.IFRS17UnallocatedRepaymentText("plain", 2000, 2)}; !slices.Equal(open, want) {
		t.Errorf("open items %q, want %q", open, want)
	}
	if err := p.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "sign-off waits") {
		t.Errorf("the close signs: %v", err)
	}
	gr, expenses := ifrsGroupRows(t, p), 0.0
	for _, u := range []string{cohort2025, cohort2026} {
		expenses += gr[u]["insurance_service_expenses"]
		if x := gr[u]["investment_component_experience"]; x != 0 {
			t.Errorf("%s: its margin takes %.2f of the repayment", u, x)
		}
	}
	if !csmNear(expenses, claims) {
		t.Errorf("insurance claims %.2f, want the whole %.2f", expenses, claims)
	}

	c = repaymentModel(t, "whole_life")
	c.closes(t, first, repaymentClose(repaymentD2, repaymentOlder,
		fmt.Sprintf("plain,%s,claims,31500\nplain,%s,claims,31500\nplain,%[1]s,investment_components,2000\nplain,%[2]s,investment_components,0\n", cohort2025, cohort2026)))
	gr = ifrsGroupRows(t, c.ps[1])
	for u, want := range map[string]float64{cohort2025: -2000, cohort2026: 0} {
		checkFigures(t, u, gr[u], map[string]float64{"investment_component_experience": want, "insurance_service_expenses": 31500 + want})
	}
}

// surrendersModel is repaymentModel's whole life case with surrenders, so
// that its cohorts forecast investment components.
func surrendersModel(t *testing.T) *csmChain {
	t.Helper()
	c := repaymentModel(t, "whole_life")
	replaceIn(t, filepath.Join(c.dir, "plain.yaml"), "rates_by_policy_year: [0]", "rates_by_policy_year: [0.24]")
	return c
}

// expectedOf are the insurance claims and the investment components a
// cohort's prior close expects over the quarter.
func expectedOf(t *testing.T, p *period.Period, unit string) (claims, components float64) {
	t.Helper()
	at := "ifrs17/fcf_locked/unit=" + unit + "/"
	return sumPath(path(t, p, at+compile.IFRS17Claims), 3), sumPath(path(t, p, at+compile.IFRS17InvestmentComponent), 3)
}

// TestIFRS17OneWeight: two cohorts share a product's claims and its
// investment components, both given, by one weight, the claims each expected
// with the components in them (owner, 2026-12-24). Neither is below zero
// unless the product is. What each expected of its components does not weigh,
// so a cohort differs from its forecast also where the product does not.
func TestIFRS17OneWeight(t *testing.T) {
	for _, tc := range []struct {
		name               string
		claims, components float64
		want               map[string]map[string]float64
	}{
		{"as expected", 79796.93, 18292.40, nil},
		{"claims above", 100000, 99000, nil},
		{"claims equal", 99000, 99000, map[string]map[string]float64{
			cohort2025: {"insurance_service_expenses": 0, "investment_component_experience": -41909.65, "csm": 429122.45},
			cohort2026: {"insurance_service_expenses": 0, "investment_component_experience": -38797.95, "csm": 1393473.74}}},
		{"a cent below", 98999.99, 99000, nil},
		{"far below", 10000, 80000, nil},
		{"no claims", 0, 2000, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := surrendersModel(t)
			c.close(t, repaymentClose(repaymentD1, repaymentOlder, ""))
			p, open := openClose(t, c, repaymentClose(repaymentD2, repaymentOlder, fmt.Sprintf("plain,,claims,%.2f\nplain,,investment_components,%.2f\n", tc.claims, tc.components)))
			gr, gross, sum := ifrsGroupRows(t, p), 0.0, 0.0
			for _, u := range []string{cohort2025, cohort2026} {
				a, b := expectedOf(t, c.ps[0], u)
				gross += a + b
				sum += gr[u]["insurance_service_expenses"]
			}
			for _, u := range []string{cohort2025, cohort2026} {
				a, b := expectedOf(t, c.ps[0], u)
				w := (a + b) / gross
				checkFigures(t, u, gr[u], map[string]float64{"insurance_service_expenses": w * (tc.claims - tc.components), "investment_component_experience": b - w*tc.components})
				checkFigures(t, u, gr[u], tc.want[u])
			}
			if math.Abs(sum-(tc.claims-tc.components)) > 1e-5 {
				t.Errorf("the cohorts' insurance claims add to %.6f, the product's are %.6f", sum, tc.claims-tc.components)
			}
			var want []string
			if tc.claims < tc.components {
				want = []string{"ifrs17: " + compile.IFRS17ComponentsAboveClaimsText("plain", tc.claims, tc.components)}
			}
			if !slices.Equal(open, want) {
				t.Errorf("open items %q, want %q", open, want)
			}
			if err := p.Sign("A. Actuary"); (err == nil) != (want == nil) {
				t.Errorf("sign-off: %v", err)
			}
		})
	}
}

// savingsModel is universal life with an account value and surrender charges
// that run off over five years, one cohort for each issue year: the older
// ones expect mostly investment components.
func savingsModel(t *testing.T, years ...int) *csmChain {
	t.Helper()
	c := repaymentModel(t, "universal_life")
	f := filepath.Join(c.dir, "guaranteed.yaml")
	replaceIn(t, f, "  - 0.12\n", "  - 0.12\n  - 0.10\n  - 0.08\n  - 0.06\n  - 0.20\n  - 0.15\n")
	replaceIn(t, f, "maturity_age: 41", "maturity_age: 100")
	replaceIn(t, f, "- 0.25", "- 0.05")
	replaceIn(t, f, "    issue:\n      rate: 0\n    renewal:\n      rate: 0", "    issue:\n      rate: 0.03\n    renewal:\n      rate: 0.03")
	mortality, coi, surrender := "sex,issue_age,policy_year,rate\n", "issue_age,policy_year,rate\n", "issue_age,policy_year,rate\n"
	for y := 1; y <= 62; y++ {
		mortality += fmt.Sprintf("M,40,%d,%.6f\n", y, 0.002+0.0004*float64(y))
		coi += fmt.Sprintf("40,%d,%.6f\n", y, 0.0025+0.0004*float64(y))
		surrender += fmt.Sprintf("40,%d,%d\n", y, max(0, 40-8*y))
	}
	write(t, filepath.Join(c.dir, "mort.csv"), mortality)
	write(t, filepath.Join(c.dir, "coi.csv"), coi)
	write(t, filepath.Join(c.dir, "surrender.csv"), surrender)
	records := "id,plan_code,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,credited_rate,db_option,loan_balance,loan_rate,premiums_paid\n"
	for i, y := range years {
		records += fmt.Sprintf("u%d,AUD,M,40,%d-03-01,100000,%d,monthly,60,300,%d,0.03,A,0,0,%d\n", y, y, 100+20*i, 3000+(2025-y)*9000, (2026-y)*3600)
	}
	write(t, filepath.Join(c.dir, "inforce.csv"), records)
	return ifrsTwoChain(t, c.dir, c.model, "ifrs17", "")
}

// TestIFRS17OneWeightSavings: the one weight on universal life, where the
// cohorts expect very different parts of their claims to be investment
// components. The limitation in figures: with actuals as expected each
// cohort still differs from its forecast. 5% above, the 2021 cohort goes from
// a margin to a loss component, and the product's result is not what weighing
// the components by their own forecast gave (52,522.36).
func TestIFRS17OneWeightSavings(t *testing.T) {
	for _, tc := range []struct {
		name          string
		years         []int
		times         float64
		claims, comps []float64 // insurance claims; investment component experience
		margin        []float64 // the margin, or less the loss component
		result        float64   // the product's insurance service result
	}{
		{"two cohorts as expected", []int{2025, 2021}, 1, []float64{540.02, 13599.46}, []float64{-6002.10, 6002.10}, []float64{231643.15, 5471.27}, 63400.53},
		{"two cohorts, 2021 becomes onerous", []int{2025, 2021}, 1.05, []float64{567.02, 14279.44}, []float64{-6421.68, -4564.38}, []float64{231311.03, -3626.31}, 57510.88},
		{"five cohorts as expected", []int{2025, 2024, 2023, 2022, 2021}, 1, []float64{623.49, 2638.34, 4264.22, 15264.37, 23552.49}, []float64{-5918.62, -5511.46, -5319.83, 4593.47, 12156.44},
			[]float64{231709.23, 201861.73, 192368.71, 10125.83, 10692.80}, 172341.72},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := savingsModel(t, tc.years...)
			at := func(date, actuals string) csmClose {
				return csmClose{date: date, edit: func(t *testing.T, dir string) {
					write(t, filepath.Join(dir, "actuals.csv"), "line,cohort,item,amount\n"+actuals)
				}}
			}
			c.close(t, at(repaymentD1, ""))
			unit := func(y int) string { return fmt.Sprintf("guaranteed/ul/%d/other/life_co", y) }
			claims, comps := 0.0, 0.0
			for _, y := range tc.years {
				a, b := expectedOf(t, c.ps[0], unit(y))
				claims, comps = claims+a, comps+b
			}
			p, open := openClose(t, c, at(repaymentD2, fmt.Sprintf("guaranteed,,claims,%.2f\nguaranteed,,investment_components,%.2f\nguaranteed,,expenses,0\nguaranteed,,acquisition,0\n", tc.times*(claims+comps), tc.times*comps)))
			paid := map[string]float64{}
			for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17ReconciliationFile)) {
				if r["level"] == compile.IFRS17LevelCohort && r["table"] == compile.IFRS17Reconcile100 && r["row"] == compile.RowClaimsPaid {
					paid[r["issue_year"]] -= num(t, r["liability_for_incurred_claims"])
				}
			}
			gr, result := ifrsGroupRows(t, p), 0.0
			for i, y := range tc.years {
				r := gr[unit(y)]
				result += r["insurance_revenue"] - r["insurance_service_expenses"]
				checkFigures(t, unit(y), map[string]float64{"insurance claims": paid[fmt.Sprint(y)], "experience": r["investment_component_experience"], "margin": r["csm"] - r["loss_component"]},
					map[string]float64{"insurance claims": tc.claims[i], "experience": tc.comps[i], "margin": tc.margin[i]})
			}
			checkFigures(t, "the product", map[string]float64{"insurance service result": result}, map[string]float64{"insurance service result": tc.result})
			if err := p.Sign("A. Actuary"); err != nil || len(open) != 0 {
				t.Errorf("the close does not sign: %v, open items %q", err, open)
			}
		})
	}
}

// TestIFRS17OneWeightWithJoiners: contracts joining one of two cohorts take
// their part of the premiums, 42,000 of 840,000, of both rows first. The two
// cohorts share the rest of both by one weight.
func TestIFRS17OneWeightWithJoiners(t *testing.T) {
	c := surrendersModel(t)
	c.close(t, repaymentClose(repaymentD1, repaymentOlder, ""))
	p, _ := openClose(t, c, repaymentClose(repaymentD2, repaymentOlder+repaymentJoiners, "plain,,premiums,840000\nplain,,claims,40000\nplain,,investment_components,39000\n"))
	gr, gross := ifrsGroupRows(t, p), 0.0
	for _, u := range []string{cohort2025, cohort2026} {
		a, b := expectedOf(t, c.ps[0], u)
		gross += a + b
	}
	for _, u := range []string{cohort2025, cohort2026} {
		a, b := expectedOf(t, c.ps[0], u)
		w := 0.95 * (a + b) / gross
		checkFigures(t, u, gr[u], map[string]float64{"insurance_service_expenses": w * 1000, "investment_component_experience": b - w*39000})
	}
}

// TestIFRS17NegativeClaimsWait: a cohort given its own investment components
// beside a share of the product's claims can have more of them than claims,
// though the product does not. The close names it and is not signed.
func TestIFRS17NegativeClaimsWait(t *testing.T) {
	c := surrendersModel(t)
	c.close(t, repaymentClose(repaymentD1, repaymentOlder, ""))
	p, open := openClose(t, c, repaymentClose(repaymentD2, repaymentOlder,
		"plain,,claims,99000\nplain,"+cohort2025+",investment_components,84490.33\nplain,"+cohort2026+",investment_components,14509.67\n"))
	gr := ifrsGroupRows(t, p)
	checkFigures(t, cohort2025, gr[cohort2025], map[string]float64{"insurance_service_expenses": -26969.26})
	checkFigures(t, cohort2026, gr[cohort2026], map[string]float64{"insurance_service_expenses": 26969.26})
	if want := []string{"ifrs17: " + compile.IFRS17NegativeClaimsText(compile.GroupLabelWords(cohort2025), 57521.07, 84490.33, false)}; !slices.Equal(open, want) {
		t.Errorf("open items %q, want %q", open, want)
	}
	if err := p.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "sign-off waits") {
		t.Errorf("the close signs: %v", err)
	}
}

// TestIFRS17TwoProductsOneCohort: a cohort over two products. One product's
// surplus of claims hides nothing: each product's rows are shared by one
// weight, and rows with more components than claims are said of their own
// product though the cohorts are above zero.
func TestIFRS17TwoProductsOneCohort(t *testing.T) {
	for _, tc := range []struct {
		name, claims string
		want         float64 // the two cohorts' insurance claims
		open         []string
	}{
		{"within the claims", "99000", 200000, nil},
		{"above the claims", "98000", 199000, []string{"ifrs17: " + compile.IFRS17ComponentsAboveClaimsText("second", 98000, 99000)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := repaymentModel(t, "whole_life")
			raw, err := os.ReadFile(filepath.Join(c.dir, "plain.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(c.dir, "second.yaml"), strings.Replace(string(raw), "rates_by_policy_year: [0]", "rates_by_policy_year: [0.24]", 1))
			replaceIn(t, filepath.Join(c.dir, "blocks.yaml"), "lines: [plain]", "lines: [plain, second]")
			const line = "- {name: plain, product: whole_life, inforce: inforce.csv, inforce_layout: layout.yaml, assumptions: plain.yaml}"
			replaceIn(t, filepath.Join(c.dir, "projection.yaml"), line, line+"\n  "+strings.NewReplacer("plain", "second", "inforce.csv", "second.csv").Replace(line))
			c = ifrsTwoChain(t, c.dir, c.model, "ifrs17", "")
			two := func(date, actuals string) csmClose {
				cl := repaymentClose(date, repaymentOlder, actuals)
				first := cl.edit
				cl.edit = func(t *testing.T, dir string) {
					first(t, dir)
					raw, err := os.ReadFile(filepath.Join(dir, "inforce.csv"))
					if err != nil {
						t.Fatal(err)
					}
					write(t, filepath.Join(dir, "second.csv"), strings.NewReplacer("\nnew,", "\nnew_b,", "\nolder,", "\nolder_b,").Replace(string(raw)))
				}
				return cl
			}
			c.close(t, two(repaymentD1, ""))
			p, open := openClose(t, c, two(repaymentD2, "plain,,claims,200000\nplain,,investment_components,0\nsecond,,claims,"+tc.claims+"\nsecond,,investment_components,99000\n"))
			sum := 0.0
			for u, r := range ifrsGroupRows(t, p) {
				x := r["insurance_service_expenses"]
				if sum += x; x < 0 {
					t.Errorf("%s: insurance claims %.2f", u, x)
				}
			}
			if !csmNear(sum, tc.want) {
				t.Errorf("insurance claims %.2f, want %.2f", sum, tc.want)
			}
			if !slices.Equal(open, tc.open) {
				t.Errorf("open items %q, want %q", open, tc.open)
			}
		})
	}
}

// TestIFRS17ZeroClaims: investment components given with the claims left
// blank are the whole of the claims (owner, 2026-12-24): the close is the one
// given claims of the same amount, in every figure, says so in its one note
// and signs. A cohort whose own rows are both blank keeps what it expected.
func TestIFRS17ZeroClaims(t *testing.T) {
	both := func(rows string) string { return rows + strings.ReplaceAll(rows, "investment_components", "claims") }
	const premiums = "plain,,premiums,420000\n"
	for _, tc := range []struct {
		name, more, joiners, rows, premiums string
		of                                  []string
		want                                map[string]float64 // insurance claims by cohort
	}{
		{"one cohort, the product's", "", "", "plain,,investment_components,99000\n", "", []string{"plain"}, map[string]float64{cohort2026: 0}},
		{"one cohort, its own", "", "", "plain," + cohort2026 + ",investment_components,2000\n", "", []string{compile.GroupLabelWords(cohort2026)}, map[string]float64{cohort2026: 0}},
		{"two cohorts, the product's", repaymentOlder, "", "plain,,investment_components,99000\n", "", []string{"plain"}, map[string]float64{cohort2025: 0, cohort2026: 0}},
		{"two cohorts, their own", repaymentOlder, "", "plain," + cohort2025 + ",investment_components,60000\nplain," + cohort2026 + ",investment_components,39000\n", "",
			[]string{compile.GroupLabelWords(cohort2025), compile.GroupLabelWords(cohort2026)}, map[string]float64{cohort2025: 0, cohort2026: 0}},
		{"one of two cohorts", repaymentOlder, "", "plain," + cohort2025 + ",investment_components,60000\n", "", []string{compile.GroupLabelWords(cohort2025)}, map[string]float64{cohort2025: 0, cohort2026: 30752.26}},
		{"components of zero", "", "", "plain,,investment_components,0\n", "", []string{"plain"}, map[string]float64{cohort2026: 0}},
		{"contracts joining", "", repaymentJoiners, "plain,,investment_components,40000\n", premiums, []string{"plain"}, map[string]float64{cohort2026: 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := func(actuals string) (*period.Period, []string) {
				c := surrendersModel(t)
				c.close(t, repaymentClose(repaymentD1, tc.more, ""))
				return openClose(t, c, repaymentClose(repaymentD2, tc.more+tc.joiners, tc.premiums+actuals))
			}
			p, open := run(tc.rows)
			q, _ := run(both(tc.rows))
			gr, given := ifrsGroupRows(t, p), ifrsGroupRows(t, q)
			for u, w := range tc.want {
				checkFigures(t, u, gr[u], map[string]float64{"insurance_service_expenses": w})
				checkFigures(t, u+" with the claims given", given[u], gr[u])
			}
			notes := zeroNotes(t, p)
			want := compile.IFRS17ZeroClaimsText(tc.of...)
			if tc.more != "" && tc.of[0] == "plain" {
				want += " " + compile.IFRS17SharedByWeightText(false, "plain")
			}
			if len(notes) != 1 || !strings.HasSuffix(notes[0], "; expected amounts are used. "+want) {
				t.Errorf("notes %q, want one that ends %q", notes, want)
			}
			if err := p.Sign("A. Actuary"); err != nil || len(open) != 0 {
				t.Errorf("the close does not sign: %v, open items %q", err, open)
			}
		})
	}
}

// zeroNotes are the close's lines on amounts taken as expected, on claims
// taken as zero and on amounts shared by one weight.
func zeroNotes(t *testing.T, p *period.Period) []string {
	t.Helper()
	req, err := p.ReadRequirements(period.ReadbackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var notes []string
	for _, s := range req.Information {
		if compile.IFRS17ExpectedLine.MatchString(s) || strings.Contains(s, "taken as zero") || strings.Contains(s, "are shared among") {
			notes = append(notes, s)
		}
	}
	return notes
}

// TestIFRS17ZeroClaimsUnallocated: claims left blank beside components that
// none of two cohorts expected. The components show in insurance claims and
// hold sign-off, so no note says that the claims are zero.
func TestIFRS17ZeroClaimsUnallocated(t *testing.T) {
	c := repaymentModel(t, "whole_life")
	c.close(t, repaymentClose(repaymentD1, repaymentOlder, ""))
	p, open := openClose(t, c, repaymentClose(repaymentD2, repaymentOlder, "plain,,investment_components,2000\n"))
	gr := ifrsGroupRows(t, p)
	for _, u := range []string{cohort2025, cohort2026} {
		checkFigures(t, u, gr[u], map[string]float64{"insurance_service_expenses": 1000, "investment_component_experience": 0})
	}
	if want := []string{"ifrs17: " + compile.IFRS17UnallocatedRepaymentText("plain", 2000, 2)}; !slices.Equal(open, want) {
		t.Errorf("open items %q, want %q", open, want)
	}
	if notes := zeroNotes(t, p); len(notes) != 1 || strings.Contains(notes[0], "zero") {
		t.Errorf("notes %q, want the one on expected amounts alone", notes)
	}
}

// TestIFRS17ZeroClaimsMisnamed: investment components for a cohort the close
// does not have are the product's, and the close says so. They do not take
// the claims left blank as zero: a mistyped name keeps the claims expected.
func TestIFRS17ZeroClaimsMisnamed(t *testing.T) {
	const typo = "Whole life 2015 · Other"
	for _, tc := range []struct {
		name, rows string
		line       int
		want       map[string]float64
	}{
		{"the only row", "plain," + typo + ",investment_components,60000\n", 2, map[string]float64{cohort2025: 11502.43, cohort2026: 8294.50}},
		{"beside another cohort's rows", "plain," + cohort2025 + ",claims,40000\nplain," + cohort2025 + ",investment_components,15000\nplain," + typo + ",investment_components,3000\n", 4,
			map[string]float64{cohort2025: 25000, cohort2026: 32176.30}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := surrendersModel(t)
			c.close(t, repaymentClose(repaymentD1, repaymentOlder, ""))
			p, open := openClose(t, c, repaymentClose(repaymentD2, repaymentOlder, tc.rows))
			gr := ifrsGroupRows(t, p)
			for u, w := range tc.want {
				checkFigures(t, u, gr[u], map[string]float64{"insurance_service_expenses": w})
			}
			req, err := p.ReadRequirements(period.ReadbackOptions{})
			if err != nil {
				t.Fatal(err)
			}
			said := fmt.Sprintf("Actuals: cohort %s of product plain (line %d) is not a cohort of this close; its amounts are kept against product plain as a whole.", typo, tc.line)
			if !slices.Contains(req.Information, said) || strings.Contains(strings.Join(req.Information, "\n"), "taken as zero") {
				t.Errorf("information %q, want %q and no claims taken as zero", req.Information, said)
			}
			if err := p.Sign("A. Actuary"); err != nil || len(open) != 0 {
				t.Errorf("the close does not sign: %v, open items %q", err, open)
			}
		})
	}
}

// TestIFRS17SharedNote: the close says that a product's claims and
// investment components are shared among its cohorts by the claims each
// expected, in its one note, and only where several share them.
func TestIFRS17SharedNote(t *testing.T) {
	const both = "plain,,claims,100000\nplain,,investment_components,20000\n"
	const expected = "No actual premiums, expenses, or insurance acquisition cash flows are given for plain; expected amounts are used."
	for _, tc := range []struct {
		name, more, rows string
		forecast         bool
		want             string
	}{
		{"both given", repaymentOlder, both, true, expected + " " + compile.IFRS17SharedByWeightText(true, "plain")},
		{"every item given", repaymentOlder, both + "plain,,premiums,840000\nplain,,expenses,0\nplain,,acquisition,0\n", true, compile.IFRS17SharedByWeightText(true, "plain")},
		{"a sole cohort", "", both, true, expected},
		{"components blank", repaymentOlder, "plain,,claims,100000\n", true, "No actual premiums, investment components, expenses, or insurance acquisition cash flows are given for plain; expected amounts are used."},
		{"unallocated", repaymentOlder, both, false, expected},
		{"by cohort", repaymentOlder, "plain," + cohort2025 + ",claims,50000\nplain," + cohort2026 + ",claims,50000\nplain," + cohort2025 + ",investment_components,10000\nplain," + cohort2026 + ",investment_components,10000\n", true, expected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := repaymentModel(t, "whole_life")
			if tc.forecast {
				c = surrendersModel(t)
			}
			c.close(t, repaymentClose(repaymentD1, tc.more, ""))
			p, _ := openClose(t, c, repaymentClose(repaymentD2, tc.more, tc.rows))
			if notes := zeroNotes(t, p); !slices.Equal(notes, []string{tc.want}) {
				t.Errorf("notes %q, want %q", notes, tc.want)
			}
		})
	}
}

// TestIFRS17ZeroClaimsNote: the note where every other item is given stands
// alone, names the one cohort whose claims are blank where another has its
// own, and is said once at a close whose cohorts are all new.
func TestIFRS17ZeroClaimsNote(t *testing.T) {
	const others = "plain,,premiums,840000\nplain,,expenses,0\nplain,,acquisition,0\n"
	for _, tc := range []struct{ name, first, second, want string }{
		{"every other item given", "", others + "plain,,investment_components,20000\n", compile.IFRS17ZeroClaimsText("plain")},
		{"another cohort's claims given", "", others + "plain," + cohort2025 + ",claims,50000\nplain,,investment_components,20000\n", compile.IFRS17ZeroClaimsText(compile.GroupLabelWords(cohort2026))},
		{"a first close", others + "plain,,investment_components,20000\n", "", compile.IFRS17ZeroClaimsText("plain")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := surrendersModel(t)
			var p *period.Period
			if tc.first != "" {
				cl := repaymentClose(repaymentD1, "", tc.first)
				replaceIn(t, filepath.Join(c.dir, "valuations", "ifrs17.yaml"), "2026-01-31: {market: ../market/2026-01-31.yaml}", "2026-01-31: {market: ../market/2026-01-31.yaml, actuals: ../actuals.csv}")
				c.close(t, cl)
				p = c.ps[0]
			} else {
				c.close(t, repaymentClose(repaymentD1, repaymentOlder, ""))
				p, _ = openClose(t, c, repaymentClose(repaymentD2, repaymentOlder, tc.second))
			}
			if tc.first == "" {
				tc.want += " " + compile.IFRS17SharedByWeightText(false, "plain")
			}
			if notes := zeroNotes(t, p); !slices.Equal(notes, []string{tc.want}) {
				t.Errorf("notes %q, want %q", notes, tc.want)
			}
		})
	}
}

// TestIFRS17ComponentsAboveClaims: actuals that give more investment
// components than the claims containing them hold sign-off, whether both are
// the product's, both a cohort's or one of each (85; owner, 2026-12-24). The
// close runs, and its figures are the file's. Components within the claims,
// up to all of them, sign, and so do components of 0, a net reversal's
// claims too, as a blank does where none were expected.
func TestIFRS17ComponentsAboveClaims(t *testing.T) {
	product := func(claims, components string) string {
		return "plain,,claims," + claims + "\nplain,,investment_components," + components + "\n"
	}
	above := func(of string, claims, components float64) string {
		return compile.IFRS17ComponentsAboveClaimsText(of, claims, components)
	}
	for _, tc := range []struct {
		name, more, actuals, cohort string
		want                        float64
		open                        string // "": signs
	}{
		{"the product's rows", "", product("1000", "2000"), cohort2026, -1000, above("plain", 1000, 2000)},
		{"the cohort's rows", "", "plain," + cohort2026 + ",claims,1000\nplain," + cohort2026 + ",investment_components,2000\n", cohort2026, -1000, above(compile.GroupLabelWords(cohort2026), 1000, 2000)},
		{"the product's claims, the cohort's components", "", "plain,,claims,1000\nplain," + cohort2026 + ",investment_components,2000\n", cohort2026, -1000, compile.IFRS17NegativeClaimsText(compile.GroupLabelWords(cohort2026), 1000, 2000, true)},
		{"claims blank", "", "plain,,investment_components,99000\n", cohort2026, 0, ""},
		{"claims of zero", "", product("0", "2000"), cohort2026, -2000, above("plain", 0, 2000)},
		{"a cent above", "", product("1999.99", "2000"), cohort2026, -0.01, above("plain", 1999.99, 2000)},
		{"one of two cohorts", repaymentOlder, "plain," + cohort2025 + ",claims,1000\nplain," + cohort2026 + ",claims,31500\nplain," + cohort2025 + ",investment_components,5000\nplain," + cohort2026 + ",investment_components,0\n", cohort2025, -4000, above(compile.GroupLabelWords(cohort2025), 1000, 5000)},
		{"a net reversal with principal", "", product("-500", "100"), cohort2026, -600, above("plain", -500, 100)},
		{"a net reversal, no principal", "", product("-500", "0"), cohort2026, -500, ""},
		{"a net reversal, principal blank", "", "plain,,claims,-500\n", cohort2026, -500, ""},
		{"a net reversal by cohort", "", "plain," + cohort2026 + ",claims,-500\nplain," + cohort2026 + ",investment_components,0\n", cohort2026, -500, ""},
		{"a net reversal two cohorts share", repaymentOlder, product("-500", "0"), cohort2025, -250, ""},
		{"nothing paid", "", product("0", "0"), cohort2026, 0, ""},
		{"all principal", "", product("2000", "2000"), cohort2026, 0, ""},
		{"within the claims", "", product("3000", "2000"), cohort2026, 1000, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := repaymentModel(t, "whole_life")
			c.close(t, repaymentClose(repaymentD1, tc.more, ""))
			p, open := openClose(t, c, repaymentClose(repaymentD2, tc.more, tc.actuals))
			checkFigures(t, tc.cohort, ifrsGroupRows(t, p)[tc.cohort], map[string]float64{"insurance_service_expenses": tc.want})
			err := p.Sign("A. Actuary")
			if tc.open == "" {
				if err != nil || len(open) != 0 {
					t.Errorf("the close does not sign: %v, open items %q", err, open)
				}
				return
			}
			if want := []string{"ifrs17: " + tc.open}; !slices.Equal(open, want) {
				t.Errorf("open items %q, want %q", open, want)
			}
			if err == nil || !strings.Contains(err.Error(), "sign-off waits") {
				t.Errorf("the close signs: %v", err)
			}
		})
	}
}

// TestIFRS17HeldCloseFigures: holding sign-off changes no figure. A held
// close and one that signs, the same but for more claims, differ in nothing
// but the insurance claims: the whole of each cohort's figures and of the
// reconciliations.
func TestIFRS17HeldCloseFigures(t *testing.T) {
	for _, tc := range []struct {
		name, more, lapse  string
		held, signs, comps float64
	}{
		{"one cohort, components above claims", "", "0", 1000, 3000, 2000},
		{"two cohorts, the product's components above its claims", repaymentOlder, "0.24", 98000, 200000, 99000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := func(claims float64, held bool) (map[string]map[string]float64, []map[string]string) {
				c := repaymentModel(t, "whole_life")
				if tc.lapse != "0" {
					replaceIn(t, filepath.Join(c.dir, "plain.yaml"), "rates_by_policy_year: [0]", "rates_by_policy_year: ["+tc.lapse+"]")
				}
				c.close(t, repaymentClose(repaymentD1, tc.more, ""))
				p, open := openClose(t, c, repaymentClose(repaymentD2, tc.more, fmt.Sprintf("plain,,claims,%.2f\nplain,,investment_components,%.2f\n", claims, tc.comps)))
				if (len(open) > 0) != held {
					t.Fatalf("claims of %.2f: open items %q", claims, open)
				}
				return ifrsGroupRows(t, p), csvRows(t, filepath.Join(p.Dir, compile.IFRS17ReconciliationFile))
			}
			held, heldRows := run(tc.held, true)
			signs, signsRows := run(tc.signs, false)
			moved := 0.0
			for u, r := range signs {
				moved += r["insurance_service_expenses"] - held[u]["insurance_service_expenses"]
				for k, x := range r {
					if k != "insurance_service_expenses" && math.Abs(x-held[u][k]) > 1e-5 {
						t.Errorf("%s: %s %.6f held, %.6f signed", u, k, held[u][k], x)
					}
				}
			}
			if math.Abs(moved-(tc.signs-tc.held)) > 1e-5 {
				t.Errorf("insurance claims differ by %.6f, the actuals by %.2f", moved, tc.signs-tc.held)
			}
			if len(heldRows) != len(signsRows) {
				t.Fatalf("%d and %d rows of the reconciliations", len(heldRows), len(signsRows))
			}
			for i, r := range signsRows {
				// The claims are incurred and paid in the period, and are
				// experience and a cash flow of paragraph 101's: each pair
				// nets out, so the closing rows do not differ.
				if slices.Contains([]string{compile.RowClaimsPaid, compile.RowIncurred, compile.RowExperience, compile.RowCashFlows}, r["row"]) {
					continue
				}
				for k, x := range r {
					if x != heldRows[i][k] {
						t.Errorf("reconciliation row %q of %s: %s %s held, %s signed", r["row"], r["level"], k, heldRows[i][k], x)
					}
				}
			}
		})
	}
}

// TestIFRS17BlankComponentsNote: a product's claims by product and its
// investment components left blank take the components each of its cohorts
// expected out of its share of the claims. The cohort that leaves below zero
// is named in the close's one note, the close signs, and no figure is another than with
// the expected components given by cohort. Nothing is said where no cohort is
// below zero, or where one cohort takes the whole row.
func TestIFRS17BlankComponentsNote(t *testing.T) {
	const noted = "Insurance claims are below zero for "
	const expectedNote = "No actual premiums, investment components, expenses, or insurance acquisition cash flows are given for plain; expected amounts are used."
	for _, tc := range []struct {
		name, records, claims string
		want                  map[string]float64 // insurance claims by cohort
		below                 []string
	}{
		{"one below", repaymentOlder, "20000", map[string]float64{cohort2025: -3991.00, cohort2026: 5698.60}, []string{cohort2025}},
		{"both below", repaymentOlder, "1000", nil, []string{cohort2025, cohort2026}},
		{"none below", repaymentOlder, "200000", nil, nil},
		{"one cohort", "", "1000", map[string]float64{cohort2026: -1680.98}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := repaymentModel(t, "whole_life")
			replaceIn(t, filepath.Join(c.dir, "plain.yaml"), "rates_by_policy_year: [0]", "rates_by_policy_year: [0.24]")
			c.closes(t, repaymentClose(repaymentD1, tc.records, ""), repaymentClose(repaymentD2, tc.records, "plain,,claims,"+tc.claims+"\n"))
			p := c.ps[1]
			gr := ifrsGroupRows(t, p)
			for u, w := range tc.want {
				checkFigures(t, u, gr[u], map[string]float64{"insurance_service_expenses": w})
			}
			if tc.want != nil {
				// The components expected, given by cohort: the same close.
				given := "plain,,claims," + tc.claims + "\n"
				for u := range tc.want {
					given += fmt.Sprintf("plain,%s,investment_components,%.9f\n", u, sumPath(path(t, c.ps[0], "ifrs17/fcf_locked/unit="+u+"/"+compile.IFRS17InvestmentComponent), 3))
				}
				e := repaymentModel(t, "whole_life")
				replaceIn(t, filepath.Join(e.dir, "plain.yaml"), "rates_by_policy_year: [0]", "rates_by_policy_year: [0.24]")
				e.close(t, repaymentClose(repaymentD1, tc.records, ""))
				q, _ := openClose(t, e, repaymentClose(repaymentD2, tc.records, given))
				gs := ifrsGroupRows(t, q)
				for u := range tc.want {
					checkFigures(t, u+" with the components given", gs[u], gr[u])
				}
			}
			req, err := p.ReadRequirements(period.ReadbackOptions{})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			want := []string{expectedNote}
			for _, s := range req.Information {
				if strings.Contains(s, noted) || compile.IFRS17ExpectedLine.MatchString(s) {
					got = append(got, s)
				}
			}
			if len(tc.below) > 0 {
				words := make([]string, len(tc.below))
				for i, u := range tc.below {
					words[i] = compile.GroupLabelWords(u)
				}
				want[0] += " " + compile.IFRS17BlankComponentsText(words...)
			}
			if !slices.Equal(got, want) {
				t.Errorf("notes %q, want %q", got, want)
			}
		})
	}
}

// TestIFRS17RepaymentPayableThenPaid pins a limitation. B96(c) compares the
// investment component that became payable in the period. A close takes the
// actuals' investment components as that, and has no row for one payable
// and not yet paid. Of 2,000 payable in April and paid in July:
//   - given in April, April's margin takes it, and July gives nothing. Every
//     April figure is right but one: the 2,000 still owed is missing from
//     the liability for incurred claims and shows as paid;
//   - given in July, and in April as an outstanding claim, April's service
//     expenses are 2,000 too high and its margin 1,703.08 too high. July's
//     service expenses are 2,000 too low, and its closing margin is still
//     233.24 too low: April released on the wrong margin.
func TestIFRS17RepaymentPayableThenPaid(t *testing.T) {
	blockExpenses := func(p *period.Period) float64 {
		for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17StatementFile)) {
			if r["row"] == compile.IFRS17LevelBlock {
				return num(t, r["insurance_service_expenses"])
			}
		}
		t.Fatalf("%s: no block row", p.Date)
		return 0
	}
	const april = 31453.07188309866 // the insurance claims expected, taken as paid
	run := func(aprilRows string, julyMore float64, julyRows string) (service, margin, closing [2]float64, owed float64) {
		c := repaymentModel(t, "whole_life")
		c.closes(t, repaymentClose(repaymentD1, "", ""), repaymentClose(repaymentD2, "", aprilRows))
		july := sumPath(path(t, c.ps[1], "ifrs17/fcf_locked/unit="+cohort2026+"/claims"), 3)
		c.close(t, repaymentClose(repaymentD3, "", fmt.Sprintf("plain,,claims,%.6f\n", july+julyMore)+julyRows))
		for k := range service {
			f := cohortFigures(t, c.ps[k+1], "Other")
			service[k], margin[k], closing[k] = blockExpenses(c.ps[k+1]), f["investment_component_experience"], f["csm"]
		}
		for _, r := range csvRows(t, filepath.Join(c.ps[1].Dir, compile.IFRS17ReconciliationFile)) {
			if r["level"] == compile.IFRS17LevelBlock && r["table"] == compile.IFRS17Reconcile100 && r["row"] == compile.RowClosing {
				owed = num(t, r["liability_for_incurred_claims"])
			}
		}
		service[1] -= july // against the claims expected
		service[0] -= april
		return service, margin, closing, owed
	}
	near := func(a, b [2]float64) bool { return math.Abs(a[0]-b[0]) < 0.0051 && math.Abs(a[1]-b[1]) < 0.0051 }
	service, margin, closing, owed := run(fmt.Sprintf("plain,,claims,%.8f\nplain,,investment_components,2000\n", april+2000), 0, "plain,,investment_components,0\n")
	if !near(service, [2]float64{}) || !near(margin, [2]float64{-2000, 0}) || !near(closing, [2]float64{1670958.40, 1404959.14}) || owed != 0 {
		t.Errorf("given when payable: service expenses above the claims %.2f, margin takes %.2f and closes at %.2f, owed %.2f; want none, -2000 then 0, 1670958.40 then 1404959.14, 0", service, margin, closing, owed)
	}
	service, margin, closing, owed = run(fmt.Sprintf("plain,,claims,%.8f\nplain,,investment_components,0\nplain,,outstanding_claims,2000\n", april), 2000, "plain,,investment_components,2000\n")
	if !near(service, [2]float64{2000, -2000}) || !near(margin, [2]float64{0, -2000}) || !near(closing, [2]float64{1672661.48, 1404725.90}) || !csmNear(owed, 2000) {
		t.Errorf("given when paid: service expenses above the claims %.2f, margin takes %.2f and closes at %.2f, owed %.2f; want 2000 then -2000, 0 then -2000, 1672661.48 then 1404725.90, 2000", service, margin, closing, owed)
	}
}
