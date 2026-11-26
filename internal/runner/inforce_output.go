package runner

// In-force roll-forward output: the exits every line's output files carry
// beside inforce_bom, deaths, lapses and expiries, after the columns every
// line has and before the account value roll-forward and the products' own
// (inforceColumns):
//
//	aggregate_cashflows.csv  maturities, maturity_count, ci_claimants
//	<id>_cashflows.csv       maturities, maturity_count, ci_claimants
//
// maturities is what is paid on maturity, inside surrenders (a universal
// life's account value, an endowment's maturity and survival benefits, a
// participating policy's PUA face and dividend values then, a term
// policy's return of premium at expiry, ETI pure endowments);
// maturity_count the policies maturing (an endowment's term end, a maturity
// age, a universal life's maturity; a term policy paid its premiums back is
// an expiry); ci_claimants the policies leaving on an accelerated CI claim
// (to the rider's residual group, rider_output.go, when it keeps a death
// benefit). With them the policies in force roll forward:
//
//	inforce_bom(t+1) = inforce_bom − deaths − lapses (ETI elections in them) − expiries
//	    − maturity_count − ci_claimants − annuitizations + new_issues (newbusiness_output.go)
//
// A payout annuity's contracts roll forward on inforce_bom +
// certain_inforce_bom + refund_inforce_bom, less contracts_ended_on_death
// and expiries (annuity_output.go): its deaths are per life.

import (
	"github.com/actuarigo/actuarigo/projection"
)

// inforceColumns are the in-force exit columns of a file (the aggregate
// cash flows or the detail), which every line has.
func inforceColumns(table outTable, o *outCtx) func(int) []string {
	switch table {
	case outCashFlows:
		return perMonth(o.res, o.months, []string{"maturities", "maturity_count", "ci_claimants"},
			func(g *projection.Aggregate, t int) []string {
				return []string{ff6(g.Maturities[t]), ff6(g.MaturityCount[t]), ff6(g.CIClaimants[t])}
			})
	case outDetail:
		return detail(o.flows, []string{"maturities", "maturity_count", "ci_claimants"}, func(c *projection.CashFlows, t int) []string {
			return []string{ff10(c.Maturities[t]), ff10(c.MaturityCount[t]), ff10(c.CIClaimants[t])}
		})
	}
	return nil
}
