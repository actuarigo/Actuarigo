package assets

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Par calls (AM1b, owner decisions D1, D2, D3, D14, D17). A bond holdings
// row's call_date and call_price, or its rows in a bond_call_schedule file
// (step-down prices, one row per asset and date), make the bond callable:
// at load it gets a built CallRule (parCall), the one mechanism the Go
// hook uses too (hooks.go), so a bond with both a Go CallRule and call
// fields is an error.
//
// The call is tested in a month m that is one of the bond's coupon months,
// on or after call_date's month and before its final principal month (the
// last coupon is paid at maturity anyway): never in a month without a
// coupon, so a continuously callable bond is called on its next coupon
// date (a documented limitation; notice periods are ignored). After the
// month's coupon and scheduled principal, with P the call price in effect
// at m (the latest schedule row on or before m), the bond is called when
//
//	clean value = value(m, marketSpread(m), Par) − AccruedInterest > P × Par × (1 + threshold)
//
// the value of the remaining contractual (expected) flows on the scenario
// curve at m plus the bond's calibrated spread, as the market value is
// computed (not option-adjusted). threshold is the portfolio's holding
// rule calls.threshold, 0.01 when not given (D14): the user's assumption of
// how much more than the call price the bond must be worth for calling to
// pay the issuer (issuance costs, a refinancing hurdle).
//
// Market value, analytics and calibration ignore the call: they discount
// the contractual schedule to maturity. make_whole_spread loads and is
// ignored, with a load-report note (make-whole calls are not modelled).
// The legacy single-CSV holdings file takes none of these (D17).

// DefaultCallThreshold is calls.threshold when a portfolio's assumptions
// do not give it (D14): the user's assumption, documented as such.
const DefaultCallThreshold = 0.01

// maxCallPrice is the most a call price may be, per 1 of par.
const maxCallPrice = 2

// callTerms are a bond's call fields as loaded: read-only once the pool
// has loaded, and shared by every copy of the config.
type callTerms struct {
	// date is the first call date: call_date, or the schedule's first row's.
	date time.Time
	// steps are the prices from each date on, in date order: the row's
	// call_price from call_date, or the bond_call_schedule rows.
	steps []callStep
	// fromSchedule reports whether steps are a call schedule file's rows.
	fromSchedule bool
	// threshold is calls.threshold resolved for the holding.
	threshold float64
}

// callStep is a call price from a date on.
type callStep struct {
	date  time.Time
	price float64
	line  int // the schedule file's line, for a message; 0 for a holdings row
}

// readCallFields reads a bond row's call_date, call_price and
// make_whole_spread into b. A call_date with no call_price is checked once
// the portfolio's call schedule is known (attachCalls).
func readCallFields(b *Bond, get func(string) string, num func(string) float64, errs *errList) {
	if get("make_whole_spread") != "" {
		num("make_whole_spread") // finite, then ignored
		b.makeWhole = true
	}
	date, price := get("call_date"), get("call_price")
	if date == "" && price == "" {
		return
	}
	ct := &callTerms{threshold: DefaultCallThreshold}
	if date == "" {
		errs.addf("call_price is set without call_date: give the first date the issuer may call")
	} else if d, err := yamlx.ParseDate(date); err != nil {
		errs.addf("call_date %q must be YYYY-MM-DD", date)
	} else {
		ct.date = d
		if !b.Maturity.IsZero() && !d.Before(b.Maturity) {
			errs.addf("call_date %s must be before maturity_date %s", date, b.Maturity.Format(yamlx.DateLayout))
		}
	}
	if price != "" {
		p := num("call_price")
		if err := checkCallPrice("call_price", p); err != nil {
			*errs = append(*errs, err)
		}
		ct.steps = []callStep{{date: ct.date, price: p}}
	}
	b.call = ct
}

// checkCallPrice checks a call price per 1 of par.
func checkCallPrice(key string, p float64) error {
	if !(p > 0 && p <= maxCallPrice) {
		return fmt.Errorf("%s = %v must be above 0 and at most %d: a price per 1 of par (1.02 for 102)", key, p, maxCallPrice)
	}
	return nil
}

// callSchedule is a bond_call_schedule file as read: each asset's rows,
// in file order.
type callSchedule map[string][]callStep

// readCallSchedule reads a call schedule file through its layout: one row
// per asset and date. reject is as for ReadBondHoldings.
func readCallSchedule(r io.Reader, l *layout.Layout, reject func(layout.Rejection), stats *layout.ReadStats) (callSchedule, error) {
	cat := bondCallScheduleCatalogue
	if l.Catalogue() != cat {
		return nil, fmt.Errorf("layout %q (%s) is a %s layout, not a %s one", l.Name, l.SourceFile, l.Catalogue().RecordName(), RecordBondCallSchedule)
	}
	rd, err := layout.NewReader(r, l)
	if err != nil {
		return nil, err
	}
	out := callSchedule{}
	seen := map[string]int{} // asset and date -> line
	st, err := readRows(rd, func(row *layout.Row) error {
		get := func(name string) string { return row.Fields[cat.Field(name)] }
		var errs errList
		id := get("asset_id")
		if id == "" {
			errs.addf("asset_id is blank")
		}
		d, err := yamlx.ParseDate(get("call_date"))
		if err != nil {
			errs.addf("call_date %q must be YYYY-MM-DD", get("call_date"))
		}
		p, err := yamlx.ParseFinite(get("call_price"))
		if err != nil {
			errs.addf("call_price %q is not a %s", get("call_price"), yamlx.Number(err))
		} else if err := checkCallPrice("call_price", p); err != nil {
			errs = append(errs, err)
		}
		if err := errors.Join(errs...); err != nil {
			return fmt.Errorf("asset %s: %w", id, err)
		}
		key := id + "\x00" + d.Format(yamlx.DateLayout)
		if first, dup := seen[key]; dup {
			return fmt.Errorf("asset %s: call_date %s is given twice (line %d): one row per asset and date", id, d.Format(yamlx.DateLayout), first)
		}
		seen[key] = rd.Line()
		out[id] = append(out[id], callStep{date: d, price: p, line: rd.Line()})
		return nil
	}, reject)
	if err != nil {
		return nil, err
	}
	if stats != nil {
		*stats = st
	}
	if len(out) == 0 {
		if err := noRows(st, reject, "call schedule rows"); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// attachCalls gives each bond its call schedule rows and checks each
// bond's call fields against them: a bond with rows gives no call_price
// (and its call_date blank, or the first row's date); a bond with a
// call_date and no rows gives call_price; every row is before its bond's
// maturity. Rows for no bond of the portfolio are an error, or with
// rejectBond set (reject_rows) orphans, returned sorted for the load
// report. A bad bond is an error, or rejected with rejectBond.
func attachCalls(bonds []Bond, sched callSchedule, rejectBond func(*Bond, string)) (orphans []string, err error) {
	var errs []error
	used := map[string]bool{}
	fail := func(b *Bond, why string) {
		if rejectBond != nil {
			rejectBond(b, why)
			return
		}
		errs = append(errs, fmt.Errorf("asset %s: %s", b.ID, why))
	}
	for i := range bonds {
		b := &bonds[i]
		rows, has := sched[b.ID]
		if has {
			used[b.ID] = true
		}
		if b.ext != nil {
			if has {
				fail(b, "is an external asset, and the call schedule gives it rows: calls are for bond holdings")
			}
			continue
		}
		if b.Mortgage != nil {
			if has {
				fail(b, "is a mortgage loan, and the call schedule gives it rows: calls are for bond holdings (a loan's prepayment is AM2a's)")
			}
			continue
		}
		if b.Structured != nil {
			if has {
				fail(b, "is a structured holding, and the call schedule gives it rows: calls are for bond holdings (a tranche's expected call is its expected_call_date)")
			}
			continue
		}
		switch {
		case has && b.call != nil && b.call.steps != nil:
			fail(b, "gives call_price and has rows in the call schedule: give its prices in one of them")
			continue
		case has:
			rows = slices.Clone(rows)
			sort.SliceStable(rows, func(i, j int) bool { return rows[i].date.Before(rows[j].date) })
			if b.call != nil && !b.call.date.Equal(rows[0].date) {
				fail(b, fmt.Sprintf("call_date %s is not its first call schedule row's date, %s: leave call_date blank, or give the first row's date",
					b.call.date.Format(yamlx.DateLayout), rows[0].date.Format(yamlx.DateLayout)))
				continue
			}
			var late []string
			for _, r := range rows {
				if !r.date.Before(b.Maturity) {
					late = append(late, fmt.Sprintf("%s (line %d)", r.date.Format(yamlx.DateLayout), r.line))
				}
			}
			if len(late) > 0 {
				fail(b, fmt.Sprintf("call schedule dates %s are on or after its maturity_date %s", strings.Join(late, ", "), b.Maturity.Format(yamlx.DateLayout)))
				continue
			}
			threshold := DefaultCallThreshold
			if b.call != nil {
				threshold = b.call.threshold
			}
			b.call = &callTerms{date: rows[0].date, steps: rows, fromSchedule: true, threshold: threshold}
		case b.call != nil && b.call.steps == nil:
			fail(b, "gives call_date without call_price: give the call price per 1 of par (1.02 for 102), or its rows in a call schedule file")
		}
	}
	for id := range sched {
		if !used[id] {
			orphans = append(orphans, id)
		}
	}
	sort.Strings(orphans)
	if len(orphans) > 0 && rejectBond == nil {
		errs = append(errs, fmt.Errorf("call schedule rows of %s are for no bond holding of the portfolio: every asset_id in a call schedule must be a bond of its portfolio", listIDs(orphans)))
	}
	return orphans, errors.Join(errs...)
}

// makeWholeNote is the load-report note of a portfolio whose bonds give
// make_whole_spread, "" when none does.
func makeWholeNote(bonds []Bond) string {
	n := 0
	for i := range bonds {
		if bonds[i].makeWhole {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	what := "bonds give"
	if n == 1 {
		what = "bond gives"
	}
	return fmt.Sprintf("%d %s make_whole_spread; make-whole calls are not modelled (priced so that the issuer rarely gains by calling), so these bonds are projected without them", n, what)
}

// setCallPrices sets b.callPrices, the call price in effect at each of its
// coupon months (couponMonths), 0 where the call is not tested: before
// call_date's month and at maturity (the last coupon month). nil when the
// bond is not callable. A new slice each time, so a recalibrated copy of
// the config (ForScenario) never writes the one the others read.
func (b *Bond) setCallPrices(val time.Time) {
	b.callPrices = nil
	if b.call == nil {
		return
	}
	prices := make([]float64, len(b.couponMonths))
	steps := b.call.steps
	for i, m := range b.couponMonths[:len(b.couponMonths)-1] {
		for _, s := range steps {
			if monthOf(val, s.date) > m {
				break
			}
			prices[i] = s.price
		}
	}
	b.callPrices = prices
}

// Callable reports whether the bond has file-driven call terms (a
// call_date and call_price, or call schedule rows).
func (b *Bond) Callable() bool { return b.call != nil }

// parCall is the built CallRule of a bond with call terms (D1, D2): the
// call is tested in the coupon month the holding has just paid, before its
// final principal month, at the price in effect then; see the file
// comment. It reads only the holding and its bond, so every copy of a
// config shares it.
func parCall(month int, cv Curve, h *Holding) (bool, float64) {
	b := h.Bond
	i := h.next - 1 // the coupon just paid
	if i < 0 || i >= len(b.callPrices) || b.couponMonths[i] != month || month >= h.MaturityMonth() {
		return false, 0
	}
	p := b.callPrices[i]
	if p == 0 {
		return false, 0
	}
	clean := h.value(month, b.marketSpread(month), cv) - h.AccruedInterest
	return callPays(clean, p, h.Par, b.call.threshold), p
}

// callPays is the trigger: the clean value is more than the call price ×
// par × (1 + threshold), strictly.
func callPays(clean, price, par, threshold float64) bool {
	return clean > price*par*(1+threshold)
}

// ReadBondCallSchedule reads a call schedule file through its
// bond_call_schedule layout, checking its rows (the GUI's portfolio page):
// the asset IDs it gives prices for, sorted. reject is as for
// ReadBondHoldings. Whether each is a bond of the portfolio is the pool's
// check (attachCalls).
func ReadBondCallSchedule(r io.Reader, l *layout.Layout, reject func(layout.Rejection)) ([]string, error) {
	sch, err := readCallSchedule(r, l, reject, nil)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(sch))
	for id := range sch {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}
