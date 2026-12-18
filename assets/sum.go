package assets

import (
	"cmp"
	"slices"
)

// Sum is the results of several projections over the same months added
// together (VB01_4e: the company's asset results are its segments'
// results summed). The monthly columns and opening balances are summed;
// trades and external reconciliation rows are concatenated (trades in
// month order, stable); each snapshot's holdings are concatenated and its
// cash summed, and its ALM metrics combined: present values, dollar
// durations and cash flow gaps added, durations, convexities and key-rate
// durations the present-value-weighted averages. By-class and
// by-portfolio values are summed by name, in the order the names first
// appear. With one result, Sum returns it itself.
func Sum(rs ...*Result) *Result {
	switch len(rs) {
	case 0:
		return nil
	case 1:
		return rs[0]
	}
	n := rs[0].Len()
	out := &Result{}
	cols := func(r *Result) []*[]float64 {
		return []*[]float64{&r.Par, &r.BookValue, &r.AccruedInterest, &r.MarketValue, &r.Cash, &r.Coupons, &r.Principal,
			&r.InterestIncome, &r.Amortization, &r.InvestmentExpenses, &r.DefaultLosses, &r.CashInterest, &r.BorrowingCost,
			&r.NetInvestmentIncome, &r.LiabilityCashFlow, &r.Purchases, &r.SalesProceeds, &r.RealizedGains, &r.RecognizedGains,
			&r.TransactionCosts}
	}
	dst := cols(out)
	for _, d := range dst {
		*d = make([]float64, n)
	}
	for _, r := range rs {
		if r.Prepayment != nil && out.Prepayment == nil {
			out.Prepayment = make([]float64, n)
		}
		if r.Recovery != nil && out.Recovery == nil {
			out.Recovery = make([]float64, n)
		}
		if r.PrincipalRounding != nil && out.PrincipalRounding == nil {
			out.PrincipalRounding = make([]float64, n)
		}
		if r.PrepaymentPenalties != nil && out.PrepaymentPenalties == nil {
			out.PrepaymentPenalties = make([]float64, n)
		}
		if r.BeyondLimit != nil && out.BeyondLimit == nil {
			out.BeyondLimit = make([]float64, n)
		}
		if r.CalledPrincipal != nil && out.CalledPrincipal == nil {
			out.CalledPrincipal, out.CallGains = make([]float64, n), make([]float64, n)
		}
		if r.ExtendedBalance != nil && out.ExtendedBalance == nil {
			out.ExtendedBalance, out.ExtendedPrincipal = make([]float64, n), make([]float64, n)
		}
	}
	for _, r := range rs {
		for k, src := range cols(r) {
			addInto(*dst[k], *src)
		}
		addInto(out.Prepayment, r.Prepayment)
		addInto(out.Recovery, r.Recovery)
		addInto(out.PrincipalRounding, r.PrincipalRounding)
		addInto(out.PrepaymentPenalties, r.PrepaymentPenalties)
		addInto(out.BeyondLimit, r.BeyondLimit)
		addInto(out.CalledPrincipal, r.CalledPrincipal)
		addInto(out.CallGains, r.CallGains)
		addInto(out.ExtendedBalance, r.ExtendedBalance)
		addInto(out.ExtendedPrincipal, r.ExtendedPrincipal)
		out.OpeningExtendedBalance += r.OpeningExtendedBalance
		out.LoanPrepayment = out.LoanPrepayment || r.LoanPrepayment
		out.Trades = append(out.Trades, r.Trades...)
		out.Reconciliation = append(out.Reconciliation, r.Reconciliation...)
		out.CashEarns = out.CashEarns || r.CashEarns
		out.OpeningPar += r.OpeningPar
		out.OpeningBookValue += r.OpeningBookValue
		out.OpeningAccruedInterest += r.OpeningAccruedInterest
		out.OpeningMarketValue += r.OpeningMarketValue
		out.OpeningCash += r.OpeningCash
		out.ByClass = sumClasses(out.ByClass, r.ByClass, n)
		out.OpeningByClass = sumClasses(out.OpeningByClass, r.OpeningByClass, 1)
		out.ByPortfolio = sumClasses(out.ByPortfolio, r.ByPortfolio, n)
		out.OpeningByPortfolio = sumClasses(out.OpeningByPortfolio, r.OpeningByPortfolio, 1)
	}
	// Segments may report different classes (a later label only where in
	// use, Config.reportedClasses): the sum keeps AssetClasses order, other
	// last.
	byClassOrder := func(a, b ClassValues) int {
		return cmp.Compare(slices.Index(AssetClasses, a.Class), slices.Index(AssetClasses, b.Class))
	}
	slices.SortStableFunc(out.ByClass, byClassOrder)
	slices.SortStableFunc(out.OpeningByClass, byClassOrder)
	slices.SortStableFunc(out.Trades, func(a, b Trade) int { return cmp.Compare(a.Month, b.Month) })
	for i := range rs[0].Snapshots {
		sn := Snapshot{Month: rs[0].Snapshots[i].Month, val: rs[0].Snapshots[i].val}
		var alms []ALM
		for _, r := range rs {
			if i >= len(r.Snapshots) {
				continue
			}
			s := r.Snapshots[i]
			sn.Holdings = append(sn.Holdings, s.Holdings...)
			sn.Cash += s.Cash
			alms = append(alms, s.ALM)
		}
		sn.ALM = sumALM(alms)
		out.Snapshots = append(out.Snapshots, sn)
	}
	return out
}

// addInto adds src into dst, element by element (nothing when either is nil).
func addInto(dst, src []float64) {
	if dst == nil {
		return
	}
	for t := range min(len(dst), len(src)) {
		dst[t] += src[t]
	}
}

// sumClasses adds add's values into to's by name, appending a name to has
// not seen yet (n values each).
func sumClasses(to, add []ClassValues, n int) []ClassValues {
	for _, cv := range add {
		k := slices.IndexFunc(to, func(c ClassValues) bool { return c.Class == cv.Class })
		if k < 0 {
			to = append(to, ClassValues{Class: cv.Class, BookValue: make([]float64, n), MarketValue: make([]float64, n)})
			k = len(to) - 1
		}
		addInto(to[k].BookValue, cv.BookValue)
		addInto(to[k].MarketValue, cv.MarketValue)
	}
	return to
}

// sumALM combines the ALM metrics of several portfolios at one date.
func sumALM(as []ALM) ALM {
	var out ALM
	var assets, liabs []Analytics
	var ext []*ExternalALM
	for _, a := range as {
		assets, liabs = append(assets, a.Assets), append(liabs, a.Liabilities)
		if a.External != nil {
			ext = append(ext, a.External)
		}
		if out.CashFlowGaps == nil && a.CashFlowGaps != nil {
			out.CashFlowGaps = make([]float64, len(a.CashFlowGaps))
		}
		addInto(out.CashFlowGaps, a.CashFlowGaps)
	}
	out.Assets, out.Liabilities = sumAnalytics(assets), sumAnalytics(liabs)
	if len(ext) > 0 {
		var an []Analytics
		every := true
		vendor := 0.0
		for _, x := range ext {
			an = append(an, x.Analytics)
			every = every && x.HasVendor
			vendor += x.PV * x.VendorDuration
		}
		e := &ExternalALM{Analytics: sumAnalytics(an), HasVendor: every}
		if every && e.PV > 0 {
			e.VendorDuration = vendor / e.PV
		}
		out.External = e
	}
	return out
}

// sumAnalytics adds present values and dollar durations; duration,
// convexity and key-rate durations are the present-value-weighted averages
// (0 when the summed present value is not positive: Defined is false).
func sumAnalytics(as []Analytics) Analytics {
	var out Analytics
	conv := 0.0
	var krd []float64
	for _, a := range as {
		out.PV += a.PV
		out.DollarDuration += a.DollarDuration
		conv += a.PV * a.Convexity
		if a.DollarKRD != nil && out.DollarKRD == nil {
			out.DollarKRD = make([]float64, len(a.DollarKRD))
		}
		addInto(out.DollarKRD, a.DollarKRD)
		if a.KRD != nil && krd == nil {
			krd = make([]float64, len(a.KRD))
		}
		for k := range min(len(krd), len(a.KRD)) {
			krd[k] += a.PV * a.KRD[k]
		}
	}
	if krd != nil {
		out.KRD = make([]float64, len(krd))
	}
	if out.PV > 0 {
		out.Duration = out.DollarDuration / out.PV
		out.Convexity = conv / out.PV
		for k := range krd {
			out.KRD[k] = krd[k] / out.PV
		}
	}
	return out
}
