package compile

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditIFRS17MYGAPositiveMVAInvestmentComponent(t *testing.T) {
	a := projection.NewAggregate(1)
	a.InForce[0], a.Lapses[0] = 1, 1
	a.Surrenders[0] = 98
	a.AV = &projection.AVAggregate{
		AccountValueBOM:  []float64{100},
		DeathAV:          []float64{0},
		MaturityAV:       []float64{0},
		SurrenderAV:      []float64{100},
		SurrenderCharges: []float64{10},
		MVA:              []float64{8},
	}
	a.DeathCash = &projection.DeathCashAggregate{DeathCashValue: []float64{0}, SurrenderMVAGains: []float64{8}} // the run's per-record figure
	fcf, err := IFRS17FCF(a, func(int, float64) float64 { return 1 }, IFRS17Basis{
		InvestmentComponent: "account_value",
		CoverageUnits:       "account_value",
		MaintenanceShare:    1,
		AcquisitionShare:    1,
	})
	if err != nil {
		t.Fatal(err)
	}
	// With 100 of account value, a 10 surrender charge and an 8 positive
	// market value adjustment, the payment is 98. The documented account
	// value default is the account value less surrender charges, capped at
	// what is paid: min(100 - 10, 98) = 90, leaving 8 of claims. Total
	// future cash flows are still 98. This checks the documented default,
	// not the Standard's choice of investment component for this contract.
	if fcf.InvestmentComponent != 90 || fcf.Claims != 8 || fcf.FCF() != 98 {
		t.Fatalf("investment component %.2f, claims %.2f, total %.2f; want 90.00, 8.00, 98.00", fcf.InvestmentComponent, fcf.Claims, fcf.FCF())
	}
}

// Two records surrender in one month: one paid 98 (100 less a 10 charge
// plus an 8 adjustment), one 85 (100 less 10 less 5). The 8 is a claim; the
// second's investment component is the 85 paid. The group's net adjustment,
// 3, is not the claim. Partial withdrawals stay whole. Where the line's
// choice is the cash value the surrenders are whole, and with none all is
// a claim.
func TestIFRS17SurrenderMVAByChoice(t *testing.T) {
	a := projection.NewAggregate(1)
	a.InForce[0], a.Lapses[0] = 2, 2
	a.Surrenders[0], a.PartialWithdrawals[0] = 98+85+20, 20
	a.AV = &projection.AVAggregate{
		AccountValueBOM: []float64{220}, DeathAV: []float64{0}, MaturityAV: []float64{0},
		SurrenderAV: []float64{200}, SurrenderCharges: []float64{20}, MVA: []float64{3},
	}
	a.DeathCash = &projection.DeathCashAggregate{DeathCashValue: []float64{0}, SurrenderMVAGains: []float64{8}}
	for choice, claims := range map[string]float64{"account_value": 8, "cash_value": 20, "none": 203} {
		v, err := IFRS17FCF(a, func(int, float64) float64 { return 1 }, IFRS17Basis{InvestmentComponent: choice})
		if err != nil {
			t.Fatal(err)
		}
		if v.Claims != claims || v.InvestmentComponent != 203-claims {
			t.Errorf("%s: claims %.2f, investment component %.2f; want %.2f, %.2f", choice, v.Claims, v.InvestmentComponent, claims, 203-claims)
		}
	}
}

// Finding 15 through the engine: one contract of 100 surrenders in the
// first month, at a 10 charge with an 8 positive adjustment (its floor and
// cap hold it at 8%). The run's own aggregate, asked for the totals an IFRS
// 17 close asks for, splits the 98 paid into 90 and 8. The aggregate of a
// run not asked for them is refused, not read as no adjustment.
func TestAuditIFRS17MYGAPositiveMVAFromProjection(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"mort.csv": "sex,issue_age,policy_year,rate\nM,60,1,0\n",
		"myga.yaml": "format_version: 2\ndiscount_rate: 0\nmortality: {table: mort.csv}\nlapse: {rates_by_policy_year: [1.0]}\n" +
			"account_value:\n  premium_type: single\n  crediting:\n    guarantee_months: 60\n    stub: {rate: 0}\n    issue: {rate: 0}\n    renewal: {rate: 0}\n" +
			"  contract:\n    surrender_charge_by_policy_year: [0.10]\n" +
			"    market_value_adjustment: {period_months: 60, market_rate: {rate: 0}, floor: 0.08, cap: 0.08}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b, err := assumptions.LoadBasis(filepath.Join(dir, "myga.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	point := projection.ModelPoint{ID: "myga", IssueAge: 60, PolicyCount: 1, PremiumMode: projection.Single, PayYears: 1, ModalPremium: 100,
		DurationMonths: 6, AccountValue: projection.AccountValueTerms{Value: 100}}
	split := func(asked bool) (IFRS17Values, error) {
		e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductFDA, HorizonMonths: 1})
		if err != nil {
			t.Fatal(err)
		}
		e.SetDeathCashValue(asked)
		res, err := e.Run(context.Background(), projection.NewSliceSource([]projection.ModelPoint{point}), projection.RunOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return IFRS17FCF(res.Groups[projection.TotalGroup], func(int, float64) float64 { return 1 }, IFRS17Basis{InvestmentComponent: "account_value"})
	}
	v, err := split(true)
	if err != nil {
		t.Fatal(err)
	}
	near := func(x, want float64) bool { return math.Abs(x-want) < 1e-9 }
	if !near(v.InvestmentComponent, 90) || !near(v.Claims, 8) || !near(v.FCF(), 98) {
		t.Errorf("investment component %.4f, claims %.4f, total %.4f; want 90, 8, 98", v.InvestmentComponent, v.Claims, v.FCF())
	}
	if _, err := split(false); !errors.Is(err, errNoSurrenderMVA) {
		t.Errorf("a run that did not total the adjustments: %v, want %v", err, errNoSurrenderMVA)
	}
}
