package runner

// UL guaranteed maximum charge output: the columns a UL or IUL line whose
// basis sets coi.guaranteed_table or any charges.guaranteed key adds to the
// output files, after every other column, through one function
// (capColumns). A file gets them only when it holds such a policy, and only
// the columns of the charges with a maximum, so other lines' files are
// unchanged:
//
//	aggregate_cashflows.csv  coi_charges_guaranteed, policy_fees_guaranteed, per_1000_charges_guaranteed,
//	                         me_fees_guaranteed, front_end_loads_guaranteed, charges_capped_inforce
//	<id>_cashflows.csv       the same *_guaranteed columns, charges_capped
//
// Each *_guaranteed column is what the guaranteed maximum would have charged
// that month on the same base as the charge taken (coi_charges,
// policy_fees, per_1000_charges, me_fees, the % of account value part only,
// and front_end_loads, the premium load and per premium charge), all
// policies: static amounts on the projected bases, with no lapse or premium
// response, before any cut when the account value runs out
// (projection/ulcaps.go). charges_capped is 1 in a month a charge was cut
// to its maximum (the current charge strictly above it), else 0;
// charges_capped_inforce the policies in force at the start of the month
// with one cut.

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// capCols are the *_guaranteed columns, each with the charges whose
// maximum it reports and its column of ChargeCapFlows.
var capCols = []struct {
	name string
	set  assumptions.ChargeMaximum
	col  func(c *projection.ChargeCapFlows) []float64
}{
	{"coi_charges_guaranteed", assumptions.MaxCOI, func(c *projection.ChargeCapFlows) []float64 { return c.COI }},
	{"policy_fees_guaranteed", assumptions.MaxPolicyFee, func(c *projection.ChargeCapFlows) []float64 { return c.PolicyFees }},
	{"per_1000_charges_guaranteed", assumptions.MaxPer1000, func(c *projection.ChargeCapFlows) []float64 { return c.Per1000 }},
	{"me_fees_guaranteed", assumptions.MaxPctOfAV, func(c *projection.ChargeCapFlows) []float64 { return c.MEFees }},
	{"front_end_loads_guaranteed", assumptions.MaxPremiumLoad | assumptions.MaxPerPremiumCharge, func(c *projection.ChargeCapFlows) []float64 { return c.FrontEndLoads }},
}

// capColumns are the guaranteed maximum columns of a file; nil when it
// holds no policy with a maximum.
func capColumns(table outTable, o *outCtx) func(int) []string {
	switch table {
	case outCashFlows:
		var set assumptions.ChargeMaximum
		for _, g := range o.res.Groups {
			if g.Caps != nil {
				set |= g.Caps.Set
			}
		}
		names, cols := capNames(set, "charges_capped_inforce")
		return aggMonthly(o.res, o.months, func(a *projection.Aggregate) *projection.ChargeCapFlows { return a.Caps }, names,
			func(c *projection.ChargeCapFlows, t int) []string {
				row := make([]string, 0, len(names))
				for _, k := range cols {
					row = append(row, ff6(capCols[k].col(c)[t]))
				}
				return append(row, ff6(c.CappedInForce[t]))
			})
	case outDetail:
		c := o.flows.Caps
		if c == nil {
			return nil
		}
		names, cols := capNames(c.Set, "charges_capped")
		return detail(c, names, func(c *projection.ChargeCapFlows, t int) []string {
			row := make([]string, 0, len(names))
			for _, k := range cols {
				row = append(row, ff10(capCols[k].col(c)[t]))
			}
			capped := 0.0
			if c.CappedInForce[t] > 0 {
				capped = 1
			}
			return append(row, fixed(capped, 0))
		})
	}
	return nil
}

// capNames are the column names for the charges with a maximum in set, and
// last, and the capCols they read.
func capNames(set assumptions.ChargeMaximum, last string) (names []string, cols []int) {
	for k, c := range capCols {
		if set&c.set != 0 {
			names, cols = append(names, c.name), append(cols, k)
		}
	}
	return append(names, last), cols
}
