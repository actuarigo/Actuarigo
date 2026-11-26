package projection

// Textbook life contingency functions reproduced by the engine, on the SOA
// Standard Ultimate Life Table (Makeham: A = 0.00022, B = 2.7 × 10⁻⁶,
// c = 1.124) at 5%, the table of the SOA's Long-Term Actuarial Mathematics
// exam (Dickson, Hardy and Waters, Actuarial Mathematics for Life Contingent
// Risks, Appendix D: ä₄₀ = 18.4578, A₄₀ = 0.12106; A⁽¹²⁾₄₀ and Ā₄₀ from the
// same functions under UDD, 0.123809 and 0.124061).

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// sultTable is the Standard Ultimate Life Table's annual q from age 0 to
// 130 (q is all but 1 at 130), as an ultimate-only table.
func sultTable(t testing.TB) *assumptions.SelectUltimateTable {
	t.Helper()
	const a, b, c = 0.00022, 2.7e-6, 1.124
	var sb strings.Builder
	sb.WriteString("attained_age,rate\n")
	for x := 0; x <= 130; x++ {
		p := math.Exp(-a - b*math.Pow(c, float64(x))*(c-1)/math.Log(c))
		sb.WriteString(strconv.Itoa(x) + "," + strconv.FormatFloat(1-p, 'g', -1, 64) + "\n")
	}
	tbl, err := assumptions.ReadSelectUltimateCSV("sult", strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

// sultPV projects a whole life policy issued at 40 (face 1, annual premium
// 1 for life) on the SULT at 5% with the given monthly conversion and τ,
// and returns the PVs at issue.
func sultPV(t *testing.T, monthly assumptions.MonthlyMethod, tau float64) PresentValues {
	t.Helper()
	b := basisWith(sultTable(t))
	b.DiscountRate, b.MortalityMonthly = 0.05, monthly
	mp := ModelPoint{ID: "x40", IssueAge: 40, Face: 1, PolicyCount: 1,
		PremiumMode: Annual, PayYears: 90, ModalPremium: 1}
	r, err := Project(mp, b, Config{Product: ProductWholeLife, HorizonMonths: 90 * 12, CashFlowTiming: &tau})
	if err != nil {
		t.Fatal(err)
	}
	return r.PV
}

func TestTextbookFunctions(t *testing.T) {
	relNear := func(got, want, rel float64) bool { return math.Abs(got/want-1) <= rel }
	// ä₄₀: annual premiums of 1, received at the start of each year (τ = 0).
	for _, m := range []assumptions.MonthlyMethod{assumptions.Exponential, assumptions.UDD} {
		if pv := sultPV(t, m, 0); !near(pv.Premiums, 18.457757, 1e-6) {
			t.Errorf("ä40 under %s: %.7f, want 18.457757", m, pv.Premiums)
		}
	}
	// A⁽¹²⁾₄₀: deaths paid at the end of the month of death (τ = 1), UDD.
	if pv := sultPV(t, assumptions.UDD, 1); !relNear(pv.DeathBenefits, 0.123809, 0.0005) {
		t.Errorf("A(12)40: %.6f, want 0.123809 within 0.05%%", pv.DeathBenefits)
	}
	// Ā₄₀: deaths paid mid-month (τ = 0.5), close to the moment of death.
	if pv := sultPV(t, assumptions.UDD, 0.5); !relNear(pv.DeathBenefits, 0.124061, 0.0005) {
		t.Errorf("Ā40: %.6f, want 0.124061 within 0.05%%", pv.DeathBenefits)
	}
}
