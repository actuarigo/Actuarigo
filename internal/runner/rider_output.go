package runner

// Rider output: the columns riders add to the output files, after every
// other column (an ISWL's included). A file gets them only when it holds a
// policy with riders, so other lines' files are unchanged:
//
//	aggregate_cashflows.csv  rider_premiums, rider_death_claims, rider_claims,
//	                         ci_claims, residual_inforce_bom, ceded_rider_claims
//	aggregate_summary.csv    pv_rider_premiums, pv_rider_death_claims,
//	                         pv_rider_claims, pv_ceded_rider_claims
//	<id>_cashflows.csv       the aggregate's first five, then for each rider the
//	                         record attaches, in order, <NAME>_premiums,
//	                         <NAME>_claims, <NAME>_inforce_bom and (a term
//	                         rider on a secondary life)
//	                         <NAME>_secondary_lives_bom
//
// rider_premiums are inside premiums and rider_death_claims (accidental
// death and term riders) inside death_benefits; rider_claims are the living
// claims (claim cost riders, waiver of premium among them, and accelerated
// CI), outgo of their own, which net_cash_flow includes; ci_claims are the
// accelerated CI part of rider_claims. residual_inforce_bom is the
// accelerated CI claimants continuing on the residual face (their death
// benefits are inside death_benefits). ceded_rider_claims are the living
// claims coinsurance and modco cede (in the recoveries, and so in
// net_cash_flow_after_reinsurance). The PVs are to the projection start,
// the premiums at the premiums' timing and the claims at the death
// benefits'.

import (
	"slices"

	"github.com/actuarigo/actuarigo/projection"
)

var riderAggregateHeader = []string{"rider_premiums", "rider_death_claims", "rider_claims", "ci_claims", "residual_inforce_bom"}

// riderColumns are the rider columns of a file; nil when it holds no policy
// with riders.
func riderColumns(table outTable, o *outCtx) func(int) []string {
	switch table {
	case outCashFlows:
		return aggMonthly(o.res, o.months, withRiders, append(slices.Clone(riderAggregateHeader), "ceded_rider_claims"),
			func(a *projection.Aggregate, t int) []string {
				r := a.Riders
				return []string{ff6(r.Premiums[t]), ff6(r.DeathClaims[t]), ff6(r.Claims[t]), ff6(r.CIClaims[t]), ff6(r.ResidualInForce[t]), ff6(a.CededRiderClaims[t])}
			})
	case outSummary:
		return aggSummary(o.res, withRiders,
			[]string{"pv_rider_premiums", "pv_rider_death_claims", "pv_rider_claims", "pv_ceded_rider_claims"},
			func(a *projection.Aggregate) []string {
				r := a.Riders
				return []string{ff6(r.PVPremiums), ff6(r.PVDeathClaims), ff6(r.PVClaims), ff6(a.PV.Ceded.RiderClaims)}
			})
	case outDetail:
		r := o.flows.Riders
		if r == nil {
			return nil
		}
		return detail(r, riderDetailHeader(o, r), riderDetailRow)
	}
	return nil
}

// withRiders is an aggregate holding policies with riders, or nil.
func withRiders(a *projection.Aggregate) *projection.Aggregate {
	if a.Riders == nil {
		return nil
	}
	return a
}

// riderDetailHeader is the detail's rider columns: the aggregate's, then
// each rider's.
func riderDetailHeader(o *outCtx, r *projection.RiderFlows) []string {
	head := append([]string(nil), riderAggregateHeader...)
	for _, col := range r.ByRider {
		head = o.appendNamedColumns(head, "rider_", col.Name+"_premiums", col.Name+"_claims", col.Name+"_inforce_bom")
		if col.Secondary {
			head = o.appendNamedColumns(head, "rider_", col.Name+"_secondary_lives_bom")
		}
	}
	return head
}

// riderDetailRow is month t of the detail's rider columns.
func riderDetailRow(r *projection.RiderFlows, t int) []string {
	row := []string{ff10(r.Premiums[t]), ff10(r.DeathClaims[t]), ff10(r.Claims[t]), ff10(r.CIClaims[t]), ff10(r.ResidualInForce[t])}
	for _, col := range r.ByRider {
		row = append(row, ff10(col.Premiums[t]), ff10(col.Claims[t]), ff10(col.InForce[t]))
		if col.Secondary {
			row = append(row, ff10(col.SecondaryLives[t]))
		}
	}
	return row
}
