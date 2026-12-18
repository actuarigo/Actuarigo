package runner

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// writeAssetOutputs writes the asset portfolio's files into a company
// folder, when the statements take investment income from an asset
// portfolio (the company total's statement carries its projection):
//
//	asset_cashflows.csv     month by month: balances at the end of the month
//	                        (month 0: the valuation date), the month's asset
//	                        cash flows, income, trades and the liability cash
//	                        flow; earned_rate annualized; unrealized_gains =
//	                        market value − book value
//	asset_trades.csv        one row per trade
//	asset_holdings_eoy.csv  the holdings at the valuation date and each year-end
//	alm_metrics.csv         at the same dates: asset (holdings + cash) and
//	                        liability PV, duration, convexity, dollar duration
//	                        (PV × duration), key-rate durations by tenor, the
//	                        gaps (asset − liability) in years and in dollars,
//	                        and the cash flow gaps by term bucket; a duration
//	                        is blank when its PV is not positive
//
// With external assets (assets.yaml's external_cashflows),
// asset_holdings_eoy.csv gains source (bond or external) and alm_metrics.csv
// external_pv, external_duration (the external holdings' cash flow duration)
// and external_vendor_duration (their vendor_duration weighted by PV, at the
// valuation date, when every one gives it).
//
// With external assets whose cash flow file maps the principal split or
// recovery, asset_cashflows.csv gains prepayment (the prepaid part of
// principal, which stays the total) and recovery (cash received on
// defaulted par) after principal; with an external asset whose principal
// adds up to more than its opening par (within 0.01%), principal_rounding
// (the overage, income) after them. With balances in the cash flow file
// (par_balance, book_value_balance, market_value_balance), the folder also
// gets external_reconciliation.csv: one row per asset, scenario and month
// the file gives a balance in, with the file's balance, the engine's at the
// end of the month, the difference (engine − file) and the relative
// difference (over the file's balance; over the asset's opening par where
// that is 0), for par, book value and market value (blank where the file
// gives none); log gets a line for each asset whose par or book value is
// more than 0.1% apart (assets.Result.ReconciliationNotes).
//
// With asset classes (an asset_class on some holding or template),
// asset_cashflows.csv gains book_value_<class> and market_value_<class> for
// each class, and asset_holdings_eoy.csv asset_class. The classes are the
// eight labels before AM0b (treasury, agency, municipal, corporate,
// private, mbs, mortgage, other) always, and a later label (cmbs, clo, abs,
// private_credit) only when some holding or template carries it: the
// simpler of AM0b's two rules, so that every shipped line writes the same
// columns as before (assets.Config.reportedClasses; assets.Sum keeps the
// assets.AssetClasses order across segments).
//
// With a statement_schedule on some holding's row, asset_holdings_eoy.csv
// gains statement_schedule after asset_class (a bond left blank D, an
// external asset left blank blank); with none, the file is as before.
//
// asset_holdings_eoy.csv ends with portfolio: the portfolio holding the
// asset, reinvestment for a
// bond the strategy bought. With more than one portfolio,
// asset_cashflows.csv ends with book_value_<portfolio> and
// market_value_<portfolio> for each, then for reinvestment. A pool (the
// model's portfolios) also writes asset_load_report.csv and, with
// rejected rows, asset_rejected_records.csv (portfolios.go).
//
// With more than one asset segment (structure, VB01_4e) the files are the
// segments' projections summed (assets.Sum), asset_holdings_eoy.csv ends
// with segment, and each segment's own files are in assets/<segment>/
// (with its load_report.csv when scale_to scaled it).
//
// With opening_assets.scale_to, the folder also gets load_report.csv
// (section, key, value, as a line's): assets, opening_asset_scale, the
// factor the holdings were scaled by.
func writeAssetOutputs(dir string, sts []*financials.Statement, cfg *financials.Config, log io.Writer) error {
	var st *financials.Statement
	for _, s := range sts {
		if s.Group == projection.TotalGroup && s.Portfolio != nil {
			st = s
		}
	}
	if st == nil {
		return nil
	}
	if err := writeAssetLoadReport(dir, cfg); err != nil {
		return err
	}
	if st.OpeningAssetScale != 0 {
		if err := writeScaleReport(dir, cfg.Assets.ScaleTo, st.OpeningAssetScale); err != nil {
			return err
		}
	}
	if len(st.Segments) <= 1 {
		return writeAssetFiles(dir, st.PeriodStart, st.Portfolio, assetShapeOf(cfg.Assets), log)
	}
	// More than one segment (VB01_4e): the company files are the
	// segments' sum, holdings with their segment, and each segment's
	// files are in assets/<segment>/.
	shape := assetShape{segment: true, tenors: cfg.Assets.TenorLabels()}
	for _, g := range st.Segments {
		shape.external = shape.external || g.Assets.External != nil
		shape.classes = shape.classes || g.Assets.HasAssetClass
		shape.schedule = shape.schedule || g.Assets.HasStatementSchedule
		shape.scheduled = shape.scheduled || g.Assets.HasScheduledHoldings()
	}
	if err := writeAssetFiles(dir, st.PeriodStart, st.Portfolio, shape, log); err != nil {
		return err
	}
	for _, g := range st.Segments {
		sub := filepath.Join(dir, "assets", g.Name)
		if err := os.MkdirAll(sub, 0o755); err != nil {
			return err
		}
		if g.OpeningScale != 0 {
			if err := writeScaleReport(sub, g.Assets.ScaleTo, g.OpeningScale); err != nil {
				return err
			}
		}
		if err := writeAssetFiles(sub, st.PeriodStart, g.Result, assetShapeOf(g.Assets), log); err != nil {
			return fmt.Errorf("segment %s: %w", g.Name, err)
		}
	}
	return nil
}

// writeScaleReport writes load_report.csv for opening_assets.scale_to: the
// target and the factor the holdings were scaled by.
func writeScaleReport(dir, scaleTo string, scale float64) error {
	return writeCSV(filepath.Join(dir, "load_report.csv"), []string{"section", "key", "value"}, func(w *csv.Writer) error {
		w.Write([]string{"assets", "scale_to", scaleTo})
		w.Write([]string{"assets", "opening_asset_scale", ff10(scale)})
		return nil
	})
}

// assetShape is what decides the asset files' optional columns: external
// assets, asset classes, the curve's tenors, and (a company result summed
// from more than one segment) the holdings' segment.
type assetShape struct {
	external, classes, segment bool
	schedule                   bool // some holding's row gives statement_schedule
	// scheduled: some holding is not a plain bullet bond or an external
	// asset (assets.Config.HasScheduledHoldings): the holdings' trace
	// columns (AM4a).
	scheduled bool
	tenors    []string
}

// assetShapeOf is the shape of a config's files.
func assetShapeOf(a *assets.Config) assetShape {
	return assetShape{external: a.External != nil, classes: a.HasAssetClass, schedule: a.HasStatementSchedule, scheduled: a.HasScheduledHoldings(), tenors: a.TenorLabels()}
}

// traceColumns are a holding's trace columns in asset_holdings_eoy.csv
// (AM4a): record, shape, rating_scale, structure, collateral,
// property_type, ltv, dscr (blank where they do not apply),
// final_principal_date, wal_years (blank with no principal left),
// extended and callable (1 or 0).
func traceColumns(h assets.HoldingRow, fr func(float64) string) []string {
	label := func(x float64) string {
		if x == 0 {
			return ""
		}
		return fr(x)
	}
	flag := func(on bool) string {
		if on {
			return "1"
		}
		return "0"
	}
	tr := h.Trace
	if tr == nil {
		tr = &assets.HoldingTrace{} // not traced: blank
	}
	wal := ""
	if tr.HasWAL {
		wal = fr(tr.WAL)
	}
	final := ""
	if !tr.FinalPrincipal.IsZero() {
		final = tr.FinalPrincipal.Format(yamlx.DateLayout)
	}
	return []string{tr.Record, tr.Shape, tr.RatingScale, h.Structure, h.Collateral, h.PropertyType, label(h.LTV), label(h.DSCR),
		final, wal, flag(tr.Extended), flag(h.Callable)}
}

// writeAssetFiles writes asset_cashflows.csv, asset_trades.csv,
// external_reconciliation.csv (with balances), asset_holdings_eoy.csv and
// alm_metrics.csv for the projection r into dir (see writeAssetOutputs),
// periodStarts being the statements' months.
func writeAssetFiles(dir string, periodStarts []time.Time, r *assets.Result, shape assetShape, log io.Writer) error {
	ff, fr := ff6, ff10
	date := func(t time.Time) string { return t.Format(yamlx.DateLayout) }
	valuation := periodStarts[0].AddDate(0, 0, -1)
	asOf := func(month int) string {
		if month == 0 {
			return date(valuation)
		}
		return date(projection.AddMonths(periodStarts[0], month).AddDate(0, 0, -1))
	}
	write := func(name string, head []string, rows func(w *csv.Writer)) error {
		return writeCSV(filepath.Join(dir, name), head, func(w *csv.Writer) error { rows(w); return nil })
	}

	cfHead := []string{"month", "as_of", "par_eom", "book_value_eom", "accrued_eom", "market_value_eom", "cash_eom",
		"coupons", "principal"}
	split, recovery, rounding := r.Prepayment != nil, r.Recovery != nil, r.PrincipalRounding != nil
	called, penalties, extended := r.CalledPrincipal != nil, r.PrepaymentPenalties != nil, r.ExtendedBalance != nil
	// scheduled_principal (AM4a): principal less prepayment and called
	// principal, when the split is written for some holding's feature.
	scheduled := called || penalties || extended || r.LoanPrepayment
	if scheduled {
		cfHead = append(cfHead, "scheduled_principal")
	}
	if split {
		cfHead = append(cfHead, "prepayment")
	}
	if called {
		cfHead = append(cfHead, "called_principal")
	}
	if penalties {
		cfHead = append(cfHead, "prepayment_penalties")
	}
	if called {
		cfHead = append(cfHead, "call_gains")
	}
	extBalance := -1 // extended_balance_eom's column
	if extended {
		cfHead = append(cfHead, "extended_principal", "extended_balance_eom")
		extBalance = len(cfHead) - 1
	}
	if recovery {
		cfHead = append(cfHead, "recovery")
	}
	if rounding {
		cfHead = append(cfHead, "principal_rounding")
	}
	cfHead = append(cfHead, "default_losses", "interest_income", "amortization", "investment_expenses", "cash_interest", "borrowing_cost",
		"purchases_par", "sales_proceeds", "realized_gains", "transaction_costs", "net_investment_income", "liability_cash_flow",
		"earned_rate", "unrealized_gains")
	for _, cv := range r.ByClass {
		cfHead = append(cfHead, "book_value_"+cv.Class, "market_value_"+cv.Class)
	}
	for _, cv := range r.ByPortfolio {
		cfHead = append(cfHead, "book_value_"+cv.Class, "market_value_"+cv.Class)
	}
	err := write(assetCashFlowsFile, cfHead, func(w *csv.Writer) {
		row := []string{"0", asOf(0), ff(r.OpeningPar), ff(r.OpeningBookValue), ff(r.OpeningAccruedInterest), ff(r.OpeningMarketValue), ff(r.OpeningCash)}
		for range len(cfHead) - len(row) - 1 - 2*len(r.OpeningByClass) - 2*len(r.OpeningByPortfolio) {
			row = append(row, ff(0))
		}
		row = append(row, ff(r.OpeningMarketValue-r.OpeningBookValue))
		if extBalance >= 0 {
			row[extBalance] = ff(r.OpeningExtendedBalance) // a balance, not a flow
		}
		for _, cv := range r.OpeningByClass {
			row = append(row, ff(cv.BookValue[0]), ff(cv.MarketValue[0]))
		}
		for _, cv := range r.OpeningByPortfolio {
			row = append(row, ff(cv.BookValue[0]), ff(cv.MarketValue[0]))
		}
		w.Write(row)
		for t := 0; t < r.Len(); t++ {
			row := []string{strconv.Itoa(t + 1), asOf(t + 1), ff(r.Par[t]), ff(r.BookValue[t]), ff(r.AccruedInterest[t]), ff(r.MarketValue[t]), ff(r.Cash[t]),
				ff(r.Coupons[t]), ff(r.Principal[t])}
			if scheduled {
				sp := r.Principal[t]
				if split {
					sp -= r.Prepayment[t]
				}
				if called {
					sp -= r.CalledPrincipal[t]
				}
				row = append(row, ff(sp))
			}
			if split {
				row = append(row, ff(r.Prepayment[t]))
			}
			if called {
				row = append(row, ff(r.CalledPrincipal[t]))
			}
			if penalties {
				row = append(row, ff(r.PrepaymentPenalties[t]))
			}
			if called {
				row = append(row, ff(r.CallGains[t]))
			}
			if extended {
				row = append(row, ff(r.ExtendedPrincipal[t]), ff(r.ExtendedBalance[t]))
			}
			if recovery {
				row = append(row, ff(r.Recovery[t]))
			}
			if rounding {
				row = append(row, ff(r.PrincipalRounding[t]))
			}
			row = append(row, ff(r.DefaultLosses[t]), ff(r.InterestIncome[t]), ff(r.Amortization[t]), ff(r.InvestmentExpenses[t]),
				ff(r.CashInterest[t]), ff(r.BorrowingCost[t]), ff(r.Purchases[t]), ff(r.SalesProceeds[t]), ff(r.RealizedGains[t]), ff(r.TransactionCosts[t]),
				ff(r.NetInvestmentIncome[t]), ff(r.LiabilityCashFlow[t]), fr(math.Pow(1+r.EarnedRate(t), 12)-1), ff(r.MarketValue[t]-r.BookValue[t]))
			for _, cv := range r.ByClass {
				row = append(row, ff(cv.BookValue[t]), ff(cv.MarketValue[t]))
			}
			for _, cv := range r.ByPortfolio {
				row = append(row, ff(cv.BookValue[t]), ff(cv.MarketValue[t]))
			}
			w.Write(row)
		}
	})
	if err != nil {
		return err
	}

	err = write("asset_trades.csv", []string{"month", "as_of", "kind", "holding", "template", "par", "price", "book_value", "accrued_interest",
		"proceeds", "realized_gain", "costs", "reason"}, func(w *csv.Writer) {
		for _, tr := range r.Trades {
			w.Write([]string{strconv.Itoa(tr.Month), asOf(tr.Month), tr.Kind, tr.Holding, tr.Template, ff(tr.Par), fr(tr.Price), ff(tr.BookValue),
				ff(tr.Accrued), ff(tr.Proceeds), ff(tr.RealizedGain), ff(tr.Costs), tr.Reason})
		}
	})
	if err != nil {
		return err
	}

	if r.Reconciliation != nil {
		head := []string{"asset_id", "scenario", "month", "as_of"}
		for _, m := range assets.BalanceNames {
			head = append(head, m+"_file", m+"_engine", m+"_difference", m+"_relative_difference")
		}
		err = write("external_reconciliation.csv", head, func(w *csv.Writer) {
			for i := range r.Reconciliation {
				rc := &r.Reconciliation[i]
				row := []string{rc.AssetID, strconv.Itoa(rc.Scenario), strconv.Itoa(rc.Month), asOf(rc.Month)}
				for m := range assets.BalanceNames {
					if !rc.Given[m] {
						row = append(row, "", "", "", "")
						continue
					}
					row = append(row, ff(rc.File[m]), ff(rc.Engine[m]), ff(rc.Difference(m)), fr(rc.Relative(m)))
				}
				w.Write(row)
			}
		})
		if err != nil {
			return err
		}
		for _, note := range r.ReconciliationNotes() {
			fmt.Fprintf(log, "warning     assets: %s\n", note)
		}
	}

	external := shape.external
	holdHead := []string{"month", "as_of", "asset_id", "template", "rating", "par", "book_value", "accrued_interest", "market_value", "maturity_date"}
	if external {
		holdHead = append(holdHead, "source")
	}
	classes := shape.classes
	if classes {
		holdHead = append(holdHead, "asset_class")
	}
	if shape.schedule {
		holdHead = append(holdHead, "statement_schedule")
	}
	if shape.scheduled {
		holdHead = append(holdHead, "record", "shape", "rating_scale", "structure", "collateral", "property_type", "ltv", "dscr",
			"final_principal_date", "wal_years", "extended", "callable")
	}
	holdHead = append(holdHead, "portfolio")
	if shape.segment {
		holdHead = append(holdHead, "segment")
	}
	err = write("asset_holdings_eoy.csv", holdHead, func(w *csv.Writer) {
		for _, sn := range r.Snapshots {
			for _, h := range sn.Holdings {
				row := []string{strconv.Itoa(sn.Month), asOf(sn.Month), h.ID, h.Template, h.Rating, ff(h.Par), ff(h.BookValue), ff(h.AccruedInterest),
					ff(h.MarketValue), date(h.Maturity)}
				if external {
					row = append(row, h.Source)
				}
				if classes {
					row = append(row, h.AssetClass)
				}
				if shape.schedule {
					row = append(row, h.StatementSchedule)
				}
				if shape.scheduled {
					row = append(row, traceColumns(h, fr)...)
				}
				row = append(row, h.Portfolio)
				if shape.segment {
					row = append(row, h.Segment)
				}
				w.Write(row)
			}
		}
	})
	if err != nil {
		return err
	}

	tenors := shape.tenors
	head := []string{"month", "as_of", "asset_pv", "liability_pv", "asset_duration", "liability_duration", "duration_gap", "asset_convexity", "liability_convexity",
		"asset_dollar_duration", "liability_dollar_duration", "dollar_duration_gap"}
	for _, kind := range []string{"asset_krd_", "liability_krd_", "krd_gap_", "dollar_krd_gap_"} {
		for _, t := range tenors {
			head = append(head, kind+t)
		}
	}
	lo := 0
	for _, y := range assets.CashFlowGapBuckets {
		head = append(head, fmt.Sprintf("cf_gap_%d_%dy", lo, y))
		lo = y
	}
	head = append(head, fmt.Sprintf("cf_gap_over_%dy", lo))
	if external {
		head = append(head, "external_pv", "external_duration", "external_vendor_duration")
	}
	return write("alm_metrics.csv", head, func(w *csv.Writer) {
		for _, sn := range r.Snapshots {
			a, l := sn.ALM.Assets, sn.ALM.Liabilities
			opt := func(ok bool, x float64) string {
				if !ok {
					return ""
				}
				return fr(x)
			}
			gap, gok := sn.ALM.DurationGap()
			row := []string{strconv.Itoa(sn.Month), asOf(sn.Month), ff(a.PV), ff(l.PV), opt(a.Defined(), a.Duration), opt(l.Defined(), l.Duration),
				opt(gok, gap), opt(a.Defined(), a.Convexity), opt(l.Defined(), l.Convexity),
				ff(a.DollarDuration), ff(l.DollarDuration), ff(sn.ALM.DollarDurationGap())}
			for i := range tenors {
				row = append(row, opt(a.Defined(), a.KRD[i]))
			}
			for i := range tenors {
				row = append(row, opt(l.Defined(), l.KRD[i]))
			}
			for i := range tenors {
				row = append(row, opt(gok, a.KRD[i]-l.KRD[i]))
			}
			for i := range tenors {
				row = append(row, ff(a.DollarKRD[i]-l.DollarKRD[i]))
			}
			for _, g := range sn.ALM.CashFlowGaps {
				row = append(row, ff(g))
			}
			if x := sn.ALM.External; external && x == nil {
				row = append(row, ff(0), "", "")
			} else if external {
				row = append(row, ff(x.PV), opt(x.Defined(), x.Duration), opt(x.HasVendor, x.VendorDuration))
			}
			w.Write(row)
		}
	})
}
