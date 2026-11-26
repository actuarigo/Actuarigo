package reserves

// Published-example regression tests of the US SNFL nonforfeiture module.
// Sources, as the whole life review (specs/wl_review_fixes.md) cites them:
//   - Fassel, Transactions of the Society of Actuaries 10 (1958), SOA
//     library file tsa58v10n2824: 20-payment life issued at 35, 1941 CSO at
//     2½%, curtate; the extended term periods 16y 74d, 23y 70d,
//     27y 8d, 30y 102d and 32y 174d (the last four are years 10, 15, 18
//     and 19, whose net level reserves buy them; the first, about year 5,
//     is on the paper's own cash value), and
//     year 20's paid-up cash value 1000 A55, which buys cover to the
//     table's end.
//   - TSA 1959: 48 net premiums on
//     the 1958 CSO male table at 2½% (curtate, annual premiums, no expense
//     allowance).
//   - Fraser: net premium 39.09 and net level reserves at durations 5 to
//     40; CRVM reserves 114, 253, 383, … 843 (us_stat's CRVM,
//     us_stat_life.go; the plan is Appendix A L7's).
//   - a published juvenile whole life illustration and a published graded
//     whole life illustration, on the 2017 CSO composite (SOA table
//     3284) and 2001 CSO male composite (SOA table 1514) tables.
// The figures and tables of TSA 1959, Fraser's net level reserves and the
// two whole life illustrations are not in the repository yet
// (testdata/snfl_examples/README.md), so their sub-tests are skipped.
//
// These check the method's arithmetic against published numbers, not its
// fitness for a state's law: the module stays labelled unvetted.

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// curtateBasis is the shipped SNFL test basis on table at rate, with curtate
// deaths, the annual premium annuity and no expense allowance: the
// published examples' basis.
func curtateBasis(t *testing.T, table, rate string) *USSNFL {
	t.Helper()
	return nfWith(t, table,
		"interest_rate: 0.045", "interest_rate: "+rate,
		"pct_of_average_amount: 0.01", "pct_of_average_amount: 0",
		"pct_of_nonforfeiture_premium: 1.25", "pct_of_nonforfeiture_premium: 0",
		"cash_values_from_policy_month: 0", "cash_values_from_policy_month: 0\ndeath_benefit_timing: end_of_policy_year\npremium_annuity: annual")
}

// etiPeriod is the extended term period a net cash value buys at policy
// month k per unit of amount, with the term NSP interpolated linearly
// within each policy year, as the paper does: whole years and days (the
// fraction of a year × 365, rounded up). toEnd reports cover to the end.
func etiPeriod(eti projection.ETIValues, k int, value float64) (years, days int, toEnd bool) {
	prev := 0.0
	for y := 1; k+12*y <= eti.End(); y++ {
		nsp := eti.TermNSP(k, 12*y)
		if nsp >= value {
			f := (value - prev) / (nsp - prev)
			return y - 1, int(math.Ceil(f * 365)), false
		}
		prev = nsp
	}
	return 0, 0, true
}

func TestSNFLPublishedExamples(t *testing.T) {
	t.Run("Fassel extended term periods", func(t *testing.T) {
		r := curtateBasis(t, "../testdata/snfl_examples/1941_cso_davis_anb.csv", "0.025")
		mp := issued(projection.ModelPoint{PremiumMode: projection.Annual, PayYears: 20, ModalPremium: 30, IssueAge: 35})
		s := projection.NonforfeitureSchedule{CashValue: make([]float64, 241), WantETI: true}
		if err := r.PolicyValues(&mp, &s); err != nil {
			t.Fatal(err)
		}
		// Years 10 to 19's cash values are the net level reserves, and buy
		// the published periods. Year 5's printed cash value (about 129.87)
		// is below the net level reserve (138.43), so it is the paper's own.
		for _, c := range []struct{ year, years, days int }{{10, 23, 70}, {15, 27, 8}, {18, 30, 102}, {19, 32, 174}} {
			k := 12 * c.year
			y, d, end := etiPeriod(s.ETI, k, s.CashValue[k]/1000)
			if end || y != c.years || math.Abs(float64(d-c.days)) > 1 {
				t.Errorf("year %d: cash value %.2f buys %dy %dd, published %dy %dd", c.year, s.CashValue[k], y, d, c.years, c.days)
			}
		}
		// Year 20: paid up, the cash value is 1000 A55, the NSP of term to
		// the table's end, so cover runs to the end.
		if full := 1000 * s.ETI.TermNSP(240, s.ETI.End()-240); math.Abs(s.CashValue[240]-full) > 1e-9 {
			t.Errorf("year 20: cash value %v, 1000 A55 %v", s.CashValue[240], full)
		}
		// The table ends with q = 1: a pure endowment at its end is worth
		// nothing, exactly.
		if pe := s.ETI.EndowmentNSP(240); pe != 0 {
			t.Errorf("pure endowment at the table's end: NSP %v, want 0", pe)
		}
	})
	t.Run("Fassel year 5", func(t *testing.T) {
		t.Skip("needs the paper's printed year 5 cash value (16y 74d); not in the repository")
	})
	t.Run("TSA 1959 net premiums", func(t *testing.T) {
		t.Skip("needs the 48 published net premiums (1958 CSO male, 2½%); not in the repository")
	})
	// Fraser's plan, identified by Appendix A L7: 1958 CSO male ANB at 3%,
	// ordinary life issued at 55, curtate (us_stat's net premium method,
	// us_stat_life.go).
	t.Run("Fraser net premium and net level reserves", func(t *testing.T) {
		c := fraserCRVM(t, "net_level")
		if math.Abs(c.lv.P-39.09) > 0.005 {
			t.Errorf("net premium %.6f, published 39.09", c.lv.P)
		}
		t.Run("published net level reserves", func(t *testing.T) {
			t.Skip("needs Fraser's published net level reserves at durations 5 to 40; not in the repository")
		})
	})
	t.Run("Fraser CRVM reserves", func(t *testing.T) {
		c := fraserCRVM(t, "crvm")
		for year, published := range map[int]float64{5: 114, 10: 253, 15: 383, 40: 843} {
			if got := c.v[12*year]; math.Abs(got-published) > 0.5 {
				t.Errorf("CRVM reserve at %d: %.4f, published %.0f", year, got, published)
			}
		}
	})
	t.Run("published juvenile whole life", func(t *testing.T) {
		t.Skip("needs the juvenile whole life illustration and SOA table 3284; not in the repository")
	})
	t.Run("published graded whole life", func(t *testing.T) {
		t.Skip("needs the graded whole life illustration and SOA table 1514; not in the repository")
	})
}
