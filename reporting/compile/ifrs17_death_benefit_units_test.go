package compile

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// TestIFRS17DeathBenefitUnitsInForce: death-benefit coverage units are the
// death benefit in force each month, with or without expected deaths
// (owner, 2026-12-10). A group of 2 policies of 1,000 each: 2 in force in
// month 0 (no deaths), 1.5 in month 1 (0.5 die, paying 500), 1 in month 2
// (no deaths). The death benefit in force is 2 × 1,000 = 2,000, 1.5 × 1,000
// = 1,500 and 1 × 1,000 = 1,000. Discounted at 1% a month from the start of
// each month:
//
//	2,000 + 1,500 / 1.01 + 1,000 / 1.01² = 2,000 + 1,485.148515 + 980.296049
//	                                     = 4,465.444564
//
// (the replaced rule, zero before the first death, gave 0 in month 0:
// 2,465.444564). Month 0's undiscounted path value is 2,000.
func TestIFRS17DeathBenefitUnitsInForce(t *testing.T) {
	a := projection.NewAggregate(3)
	copy(a.InForce, []float64{2, 1.5, 1})
	copy(a.Deaths, []float64{0, 0.5, 0})
	copy(a.DeathBenefits, []float64{0, 500, 0})
	a.DBInForce = &projection.DeathBenefitInForceAggregate{DeathBenefitInForce: []float64{2000, 1500, 1000}}
	d := func(t int, tau float64) float64 { return math.Pow(1.01, -(float64(t) + tau)) }
	v, err := IFRS17FCF(a, d, IFRS17Basis{MaintenanceShare: 1, AcquisitionShare: 1, InvestmentComponent: "none", CoverageUnits: "death_benefit"})
	if err != nil {
		t.Fatal(err)
	}
	if want := 4465.444564; math.Abs(v.CoverageUnits-want) > 1e-6 {
		t.Errorf("coverage units %.6f, want %.6f", v.CoverageUnits, want)
	}
	if got := v.Paths[IFRS17CoverageUnitsFuture][0]; got != 2000 {
		t.Errorf("month 0's coverage units %v, want 2000", got)
	}
	// An aggregate with policies in force that did not total the death
	// benefit in force is an error, never no cover.
	a.DBInForce = nil
	if _, err := IFRS17FCF(a, d, IFRS17Basis{InvestmentComponent: "none", CoverageUnits: "death_benefit"}); err == nil ||
		!strings.Contains(err.Error(), "death benefit in force") {
		t.Errorf("without the death benefit in force: error %v", err)
	}
}
