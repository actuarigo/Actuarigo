package runner

import (
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

type basisLabels struct {
	reserve, reserveSHA, nonforf, nonforfSHA string
	reinsurance, reinsuranceSHA              string // the reinsurance file, or "none"
}

// basisLookup is a group's basis: its own in basisOf, else fallback.
func basisLookup(basisOf map[string]*assumptions.Basis, fallback *assumptions.Basis) func(group string) *assumptions.Basis {
	return func(group string) *assumptions.Basis {
		if b := basisOf[group]; b != nil {
			return b
		}
		return fallback
	}
}

// writeAggregates writes aggregate_cashflows.csv and aggregate_summary.csv.
// extra are columns added at the end of aggregate_summary.csv's own (before
// the features') when some run feature asks for them (anchoring, rejected
// rows); nil by default, so a run without them writes the file as before.
func writeAggregates(dir string, res projection.RunResult, months int, basisFor func(group string) *assumptions.Basis, s projection.Settings, labelsFor func(group string) basisLabels, extra func(int) []string) error {
	ff := ff6
	o := &outCtx{res: res, months: months, valuation: s.ValuationDate}

	f, err := createOutput(filepath.Join(dir, aggregateCashFlowsFile))
	if err != nil {
		return err
	}
	if err := writeAggregateCashFlows(f, o, s); err != nil {
		f.Abort()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}

	f, err = createOutput(filepath.Join(dir, "aggregate_summary.csv"))
	if err != nil {
		return err
	}
	// After the columns below: the reversionary bonuses' (par_output.go), extra, the features'
	// (featureOutputs), then the scenario files' and the basis format version, last.
	w := newFIACSV(f, joinCols(bonusSummaryCols(res), extra, featureCols(outSummary, o), scenarioFileCols(res, basisFor, s), formatVersionCols(res, basisFor)))
	w.Write(append([]string{"group"}, aggregateSummaryCols...))
	for _, k := range res.GroupKeys() {
		g, lb, b := res.Groups[k], labelsFor(k), basisFor(k)
		w.Write(append([]string{projection.GroupLabel(k)}, summaryRow(aggregateSummaryCols, g, func(name string) string {
			switch name {
			case "valuation_date":
				if s.ValuationDate.IsZero() {
					return "" // no valuation date (a model that has none, MF1a)
				}
				return s.ValuationDate.Format(yamlx.DateLayout)
			case "horizon_years":
				return strconv.Itoa(s.HorizonYears)
			case "basis_name":
				return b.Name
			case "basis_sha256":
				return b.SourceSHA256
			case "projection_sha256":
				return s.SourceSHA256
			case "reserve_basis":
				return lb.reserve
			case "reserve_sha256":
				return lb.reserveSHA
			case "nonforfeiture_basis":
				return lb.nonforf
			case "nonforfeiture_sha256":
				return lb.nonforfSHA
			case "basis_sources":
				return strings.Join(b.SourceFiles, ";")
			case "pv_ceded_premiums":
				return ff(g.PV.Ceded.Premiums)
			case "pv_allowances":
				return ff(g.PV.Ceded.Expenses)
			case "pv_ceded_death_benefits":
				return ff(g.PV.Ceded.DeathBenefits)
			case "pv_ceded_surrenders":
				return ff(g.PV.Ceded.Surrenders)
			case "pv_ceded_annuity_payments":
				return ff(g.PV.Ceded.AnnuityPayments)
			case "pv_ceded_annuitizations":
				return ff(g.PV.Ceded.Annuitizations)
			case "pv_yrt_premiums":
				return ff(g.PV.YRTPremiums)
			case "pv_modco_adjustment":
				return ff(g.PV.ModcoAdjustment)
			case "pv_net_premiums":
				return ff(g.PV.Premiums - g.PV.Ceded.Premiums - g.PV.YRTPremiums)
			case "pv_net_death_benefits":
				return ff(g.PV.Net().DeathBenefits)
			case "pv_net_surrenders":
				return ff(g.PV.Net().Surrenders)
			case "pv_net_annuity_payments":
				return ff(g.PV.Net().AnnuityPayments)
			case "pv_net_annuitizations":
				return ff(g.PV.Net().Annuitizations)
			case "pv_net_expenses":
				return ff(g.PV.Net().Expenses)
			case "opening_ceded_reserve":
				return ff(g.OpeningCededReserve)
			case "reinsurance_basis":
				return lb.reinsurance
			case "reinsurance_sha256":
				return lb.reinsuranceSHA
			case "pv_dividends_paid":
				return pvDividendsPaid(g)
			}
			panic("runner: aggregate_summary.csv has no column " + name)
		})...))
	}
	return flushClose(w.Writer, f)
}

// writeAggregateCashFlows writes aggregate_cashflows.csv's content to f:
// every group's monthly aggregates (o.res, o.months), the header first. A
// node's monthly file (WriteMonthly) writes the same bytes, gzipped.
func writeAggregateCashFlows(f io.Writer, o *outCtx, s projection.Settings) error {
	res, months := o.res, o.months
	starts := make([]string, months)
	for t := range starts {
		starts[t] = projection.AddMonths(s.ValuationDate.AddDate(0, 0, 1), t).Format(yamlx.DateLayout)
	}
	ff := ff6
	// With treaty settlements, before net_cash_flow_after_reinsurance (which
	// holds them, so it foots from this file): the recapture payments, then
	// the initial premiums and ceding commissions, as reinsurance_cashflows.csv
	// writes them.
	recaptures, inception := res.Groups[projection.TotalGroup].Recaptures, res.Groups[projection.TotalGroup].Inception
	settlementHead := []string{}
	if recaptures {
		settlementHead = append(settlementHead, "recapture_payment")
	}
	if inception {
		settlementHead = append(settlementHead, "initial_premium", "ceding_commission")
	}
	// After the columns below: the payout annuity's (annuity_output.go) and the participating
	// columns (par_output.go), the in-force exits (inforce_output.go), the account value
	// roll-forward (av_output.go), then the features' (featureOutputs).
	header := append([]string{"group", "month", "period_start", "inforce_bom", "deaths", "lapses",
		"premiums", "death_benefits", "expenses", "net_cash_flow", "reserve_eom",
		"surrenders", "expiries", "commissions", "acquisition_expenses", "shock_lapses",
		"annuity_payments", "certain_inforce_bom", "premium_tax", "partial_withdrawals", "account_value_eom", "annuitizations", "annuitization_av",
		"ceded_premiums", "allowances", "ceded_death_benefits", "ceded_surrenders", "ceded_annuity_payments", "ceded_annuitizations", "yrt_premiums", "modco_adjustment",
		"ceded_reserves", "net_premiums", "net_death_benefits", "net_surrenders", "reserve_net_of_all_reinsurance", "modco_reserve_held",
		"reserve_net_of_coinsurance"},
		append(settlementHead, "net_cash_flow_after_reinsurance")...)
	w := newMonthlyCSV(f, outCashFlows, o, header, annuityCashFlowCols(res, months), parCashFlowCols(res, months),
		inforceColumns(outCashFlows, o), avColumns(outCashFlows, o))
	w.Write(nil)
	settlements := func(g *projection.Aggregate, t int) []string {
		var out []string
		if recaptures {
			out = append(out, ff(g.RecapturePayments[t]))
		}
		if inception {
			out = append(out, ff(g.InitialPremiums[t]), ff(g.CedingCommissions[t]))
		}
		return out
	}
	for _, k := range res.GroupKeys() {
		g := res.Groups[k]
		for t := 0; t < g.Len(); t++ {
			// The net cash flows include cash dividends, which
			// Aggregate.Net (the statements') leaves out.
			w.Write(append([]string{projection.GroupLabel(k), strconv.Itoa(t + 1), starts[t], ff(g.InForce[t]), ff(g.Deaths[t]), ff(g.Lapses[t]),
				ff(g.Premiums[t]), ff(g.DeathBenefits[t]), ff(g.Expenses[t]), ff(g.Net(t) - g.CashDividends(t)), ff(g.Reserves[t]),
				ff(g.Surrenders[t]), ff(g.Expiries[t]),
				ff(g.Commissions[t]), ff(g.AcqExpenses[t]), ff(g.ShockLapses[t]),
				ff(g.AnnuityPayments[t]), ff(g.CertainInForce[t]), ff(g.PremiumTax[t]), ff(g.PartialWithdrawals[t]), ff(g.AccountValue[t]),
				ff(g.Annuitizations[t]), ff(g.AnnuitizationAV[t]),
				ff(g.CededPremiums[t]), ff(g.Allowances[t]), ff(g.CededDeathBenefits[t]), ff(g.CededSurrenders[t]), ff(g.CededAnnuityPayments[t]),
				ff(g.CededAnnuitizations[t]), ff(g.YRTPremiums[t]), ff(g.ModcoAdjustment[t]), ff(g.CededReserves[t]),
				ff(g.Premiums[t] - g.CededPremiums[t] - g.YRTPremiums[t]), ff(g.DeathBenefits[t] - g.CededDeathBenefits[t]),
				ff(g.Surrenders[t] - g.CededSurrenders[t]), ff(g.ReservesNetOfCeded(t)), ff(g.ModcoReserveHeld(t)), ff(g.ReserveNetOfCoinsurance(t))},
				append(settlements(g, t), ff(g.NetCashFlowAfterReinsurance(t)-g.CashDividends(t)))...))
		}
	}
	w.Flush()
	return w.Error()
}

// aggregateSummaryCols are aggregate_summary.csv's columns after group,
// before those added for a run's features: the summary measures
// (summarymeasures.go) and the file's own (the run's labels, and the
// reinsurance detail).
var aggregateSummaryCols = []string{"records", "policies", "pv_premiums", "pv_death_benefits", "pv_expenses",
	"pv_total_outgo", "pv_outgo_less_premiums", "end_inforce", "horizon_inforce", "horizon_account_value", "opening_reserve",
	"valuation_date", "horizon_years", "basis_name", "basis_sha256", "projection_sha256", "reserve_basis", "reserve_sha256",
	"pv_surrenders", "opening_cash_value", "nonforfeiture_basis", "nonforfeiture_sha256", "pv_commissions",
	"pv_annuity_payments", "pv_annuitizations", "basis_sources",
	"pv_ceded_premiums", "pv_allowances", "pv_ceded_death_benefits", "pv_ceded_surrenders", "pv_ceded_annuity_payments", "pv_ceded_annuitizations",
	"pv_yrt_premiums", "pv_modco_adjustment", "pv_net_premiums", "pv_net_death_benefits", "pv_net_surrenders", "pv_net_annuity_payments", "pv_net_annuitizations",
	"pv_net_expenses", "pv_net_after_reinsurance", "opening_ceded_reserve", "opening_reserve_net_of_all_reinsurance", "reinsurance_basis", "reinsurance_sha256", "pv_dividends_paid",
	"pv_new_loans", "pv_loan_netting", "pv_loan_write_off", "opening_reserve_net_of_coinsurance"}

// scenarioFileCols are aggregate_summary.csv's last two columns
// (scenarioFiles), one row per group in GroupKeys order after the header.
func scenarioFileCols(res projection.RunResult, basisFor func(group string) *assumptions.Basis, s projection.Settings) func(int) []string {
	keys := res.GroupKeys()
	return func(n int) []string {
		if n == 0 {
			return []string{"scenario_interest_file", "scenario_index_file"}
		}
		interest, index := scenarioFiles(basisFor(keys[n-1]), s)
		return []string{interest, index}
	}
}

// formatVersionCols is aggregate_summary.csv's last column: the format
// version of the group's liability assumptions file, blank for a group with
// no file of its own (the company total).
func formatVersionCols(res projection.RunResult, basisFor func(group string) *assumptions.Basis) func(int) []string {
	keys := res.GroupKeys()
	return func(n int) []string {
		if n == 0 {
			return []string{"basis_format_version"}
		}
		if b := basisFor(keys[n-1]); b != nil && b.FormatVersion > 0 {
			return []string{strconv.Itoa(b.FormatVersion)}
		}
		return []string{""}
	}
}

// scenarioFiles are aggregate_summary.csv's last two columns for a group:
// the basenames of the interest rate and index scenario files its basis
// reads, blank for none. A group with no basis of its own (the company
// total) has the projection's files, blank when it names none.
func scenarioFiles(b *assumptions.Basis, s projection.Settings) (interest, index string) {
	base := func(p string) string {
		if p == "" {
			return ""
		}
		return filepath.Base(p)
	}
	if b == nil || b.SourceFile == "" {
		if s.InterestRates != nil {
			interest = s.InterestRates.LayoutFile
		}
		if s.IndexLevels != nil {
			index = s.IndexLevels.LayoutFile
		}
		return base(interest), base(index)
	}
	if r, _ := b.InterestScenarios(); r != nil {
		interest = r.LayoutFile
	}
	if l, _ := b.IndexScenarios(); l != nil {
		index = l.LayoutFile
	}
	return base(interest), base(index)
}
