package projection

import (
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// collateralCase is an IUL with a fixed and an index strategy (credit 0, so
// the index strategy moves only by its premiums, deductions, loans and the
// fixed_first transfers) and standard loans at 20% a year, under a charge
// source and a collateral_from ("" leaves it out).
func collateralCase(t *testing.T, charges assumptions.ChargeSource, from assumptions.ChargeSource) Result {
	t.Helper()
	b := iulFromUL(withLoans(ulTestBasis(t, 0.002, 0), []float64{0.2}, 0.9, 0.06, ptr(0.04)), fixedStrategy("FIX", 0.04), specifiedStrategy("IDX", 12, 0))
	b.IndexedUniversalLife.ChargeSource = charges
	b.PolicyLoans.CollateralFrom = from
	mp := ulPoint(30, 18000)
	mp.FIA = FIATerms{Strategies: []string{"FIX", "IDX"}, Values: []float64{9000, 9000}, PremiumAllocation: []float64{0.5, 0.5}}
	return projectIUL(t, mp, b, 24)
}

// idxFall is the index strategy's fall per policy in month m (its value at
// the end of month m − 1 less at the end of month m, per policy in force
// at the start of m; the deaths, at 0.2% a year, move it little).
func idxFall(r Result, m int) float64 {
	av := r.Flows.FIA.Strategies[1].AV
	return (av[m-1] - av[m]) / r.Flows.InForce[m]
}

// policy_loans.collateral_from: left out, the loans' collateral comes from
// where the charge source takes the deductions, as before the key (bit for
// bit the same as naming that source); pro_rata under fixed_first charges
// takes it from every strategy in proportion, so the index strategy falls
// by about what it falls under pro_rata charges (the deductions, about a
// tenth of the loan, are what differ), where fixed_first leaves the index
// strategy all but untouched by the loans.
func TestIULCollateralFrom(t *testing.T) {
	for _, src := range []assumptions.ChargeSource{assumptions.ChargeProRata, assumptions.ChargeFixedFirst} {
		def, named := collateralCase(t, src, ""), collateralCase(t, src, src)
		sameColumns(t, &def.Flows, &named.Flows)
	}
	pro := collateralCase(t, assumptions.ChargeProRata, "")
	mixed := collateralCase(t, assumptions.ChargeFixedFirst, assumptions.ChargeProRata)
	first := collateralCase(t, assumptions.ChargeFixedFirst, "")
	loansFirst := collateralCase(t, assumptions.ChargeProRata, assumptions.ChargeFixedFirst)
	for m := 1; m < 24; m++ {
		loan := pro.Flows.Loans.NewLoans[m] / pro.Flows.InForce[m]
		if loan < 250 {
			t.Fatalf("month %d: a new loan of %v per policy: no loans to test", m+1, loan)
		}
		p, x, f, lf := idxFall(pro, m), idxFall(mixed, m), idxFall(first, m), idxFall(loansFirst, m)
		if p < 0 {
			continue // an annual premium month: the strategy grows
		}
		// The index strategy's share of the loan, about half: under pro_rata
		// collateral as under pro_rata charges, but for its share of the
		// deductions (about 15% of its fall), which fixed_first charges spare
		// it.
		if x >= p || x < 0.8*p || p < 0.4*loan {
			t.Errorf("month %d: the index strategy falls %v (fixed_first charges, pro_rata collateral), %v (pro_rata), on a loan of %v", m+1, x, p, loan)
		}
		// From the fixed strategy first, the loans and (fixed_first) the
		// deductions leave the index strategy: it falls by its share of the
		// deductions alone under pro_rata charges (well under a quarter of
		// its fall with the loan), and by its deaths only (0.2% a year of
		// its value) under fixed_first.
		if f > 0.02*p || lf > 0.25*p || lf < 0.5*(p-x) {
			t.Errorf("month %d: the index strategy falls %v (fixed_first), %v (pro_rata charges, fixed_first collateral); %v and %v (pro_rata and fixed_first charges, pro_rata collateral)", m+1, f, lf, p, x)
		}
	}
	// The collateral is the same wherever it comes from.
	for m := range 24 {
		for _, r := range []Result{mixed, first, loansFirst} {
			if got, want := r.Flows.Loans.BalanceEOM[m], pro.Flows.Loans.BalanceEOM[m]; !near(got, want, 0.01*want) {
				t.Fatalf("month %d: loan balance %v, want about %v", m+1, got, want)
			}
		}
	}
}
