package runner

// The summary measures: the one list of the measures of a group's results
// that the summary files (aggregate_summary.csv, scenario_summary.csv,
// sensitivity_summary.csv) show. Each file selects its columns from it by
// name, so a measure has one name and one value in every file.

import (
	"slices"
	"strconv"

	"github.com/actuarigo/actuarigo/projection"
)

// summaryMeasure is a measure of a group's results, as a summary file
// writes it.
type summaryMeasure struct {
	name  string
	value func(g *projection.Aggregate) string
	// num is the measure as a number, nil for one that is not a money
	// amount kept as a float (records).
	num func(g *projection.Aggregate) float64
}

// numMeasure is a measure name that is a number f, written to 6 decimals.
func numMeasure(name string, f func(g *projection.Aggregate) float64) summaryMeasure {
	return summaryMeasure{name: name, value: func(g *projection.Aggregate) string { return ff6(f(g)) }, num: f}
}

// summaryMeasures are the measures, in table order: the order a file adds
// the ones it does not have of its own.
var summaryMeasures = []summaryMeasure{
	{name: "records", value: func(g *projection.Aggregate) string { return strconv.Itoa(g.Records) }},
	numMeasure("policies", func(g *projection.Aggregate) float64 { return g.Policies }),
	numMeasure("pv_premiums", func(g *projection.Aggregate) float64 { return g.PV.Premiums }),
	numMeasure("pv_death_benefits", func(g *projection.Aggregate) float64 { return g.PV.DeathBenefits }),
	numMeasure("pv_surrenders", func(g *projection.Aggregate) float64 { return g.PV.Surrenders }),
	numMeasure("pv_annuity_payments", func(g *projection.Aggregate) float64 { return g.PV.AnnuityPayments }),
	numMeasure("pv_annuitizations", func(g *projection.Aggregate) float64 { return g.PV.Annuitizations }),
	numMeasure("pv_expenses", func(g *projection.Aggregate) float64 { return g.PV.Expenses }),
	numMeasure("pv_commissions", func(g *projection.Aggregate) float64 { return g.PV.Commissions }),
	numMeasure("pv_option_budget", pvOptionBudget),
	numMeasure("pv_total_outgo", func(g *projection.Aggregate) float64 { return g.PV.Total() }),
	numMeasure("pv_outgo_less_premiums", func(g *projection.Aggregate) float64 { return g.PV.OutgoLessPremiums() }),
	numMeasure("end_inforce", func(g *projection.Aggregate) float64 { return g.EndInForce }),
	numMeasure("horizon_inforce", func(g *projection.Aggregate) float64 { return g.Horizon.InForce }),
	numMeasure("horizon_account_value", func(g *projection.Aggregate) float64 { return g.Horizon.Value }),
	numMeasure("opening_reserve", func(g *projection.Aggregate) float64 { return g.OpeningReserve }),
	numMeasure("opening_cash_value", func(g *projection.Aggregate) float64 { return g.OpeningCashValue }),
	numMeasure("pv_net_after_reinsurance", func(g *projection.Aggregate) float64 { return g.PV.NetOutgoLessPremiums() }),
	numMeasure("opening_reserve_net_of_all_reinsurance", func(g *projection.Aggregate) float64 { return g.OpeningNetReserve() }),
	numMeasure("pv_new_loans", func(g *projection.Aggregate) float64 { return g.PV.NewLoans }),
	numMeasure("pv_loan_netting", func(g *projection.Aggregate) float64 { return g.PV.LoanNetting }),
	numMeasure("pv_loan_write_off", func(g *projection.Aggregate) float64 { return g.PV.LoanWriteOff }),
	numMeasure("pv_guarantee_cost", func(g *projection.Aggregate) float64 { return g.SG.PVCost() }),
	numMeasure("end_guaranteed_zero_av_inforce", func(g *projection.Aggregate) float64 { return g.SG.EndGuaranteedZeroAV() }),
	numMeasure("opening_reserve_net_of_coinsurance", func(g *projection.Aggregate) float64 { return g.OpeningReserveNetOfCoinsurance() }),
	// With commission chargebacks only (chargeback_output.go).
	numMeasure("pv_commission_chargebacks", func(g *projection.Aggregate) float64 { return g.PV.CommissionChargebacks }),
	numMeasure("pv_commissions_net", func(g *projection.Aggregate) float64 { return g.PV.NetCommissions() }),
}

// measures are the named measures, in the order given; a name not in the
// table panics (a programming error, which every summary test meets).
func measures(names ...string) []summaryMeasure {
	out := make([]summaryMeasure, len(names))
	for i, n := range names {
		j := slices.IndexFunc(summaryMeasures, func(m summaryMeasure) bool { return m.name == n })
		if j < 0 {
			panic("runner: no summary measure " + n)
		}
		out[i] = summaryMeasures[j]
	}
	return out
}

// measureNames are the measures' names, for a header.
func measureNames(ms []summaryMeasure) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.name
	}
	return out
}

// measureValues are the measures' values for group g.
func measureValues(ms []summaryMeasure, g *projection.Aggregate) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.value(g)
	}
	return out
}

// summaryRow is a summary file's row for group g over the columns cols: a
// measure's value for a column named in the table, own(name) for a column
// of the file's own.
func summaryRow(cols []string, g *projection.Aggregate, own func(name string) string) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		if j := slices.IndexFunc(summaryMeasures, func(m summaryMeasure) bool { return m.name == c }); j >= 0 {
			out[i] = summaryMeasures[j].value(g)
		} else {
			out[i] = own(c)
		}
	}
	return out
}
