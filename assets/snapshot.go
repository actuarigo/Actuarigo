package assets

import (
	"fmt"
	"slices"
	"time"
)

// Snapshot is the portfolio at the end of a month Options.SnapshotMonths
// asks for (0 for the valuation date): its holdings and the ALM metrics.
type Snapshot struct {
	Month    int
	Holdings []HoldingRow
	Cash     float64
	ALM      ALM
	// val is the projection's valuation date: month u ends on
	// monthEnd(val, u) (the rolled snapshot's dates, AM4a).
	val time.Time
}

// HoldingRow is one live holding in a snapshot.
type HoldingRow struct {
	ID, Template, Rating string
	AssetClass           string // Bond.Class: other when blank
	Source               string // SourceBond or SourceExternal
	Portfolio            string // Bond.Portfolio: reinvestment for a bought bond
	StatementSchedule    string // Bond.StatementSchedule: D for a bond left blank, "" for an external asset left blank
	// Segment is the bond's reserved segment column (Bond.Segment, VB01_2c;
	// read back by the rolled snapshot, VB01_3e) or, on a company result
	// summed from more than one segment, the structure's segment the
	// holding's projection is of (VB01_4e, financials/segments.go).
	Segment                                      string
	Par, BookValue, AccruedInterest, MarketValue float64
	Maturity                                     time.Time
	// The static fields a holdings row is read back with (the rolled
	// snapshot, rolled.go): the bond's, a purchase's from its template
	// (the bond bought from it).
	Floating    bool
	CouponRate  float64
	Frequency   int
	Index       string
	Spread      float64
	Cap, Floor  *float64
	DefaultRate float64
	HasDefault  bool
	SBACategory SBACategory // optional eligibility tag, packed in existing padding
	// PeriodCoupon is a floater's coupon rate for the coupon period in
	// progress after the snapshot (set at its last reset; VB01_4d, the
	// rolled snapshot's coupon_rate for it); 0 for a fixed bond.
	PeriodCoupon float64
	// Survival is the survival from defaults since purchase at the
	// snapshot: what defaults.method haircut has cut each payment to
	// (VB01_4d, the rolled snapshot's default_survival).
	Survival float64
	// Callable reports whether a call rule applies: call terms from its
	// files (Bond.Callable, AM1b) or a Go CallRule.
	Callable bool
	// Trace is the holding's trace fields (AM4a, asset_holdings_eoy.csv);
	// nil unless the projection traces its snapshots (a pool with a
	// scheduled holding, or a segment's) or the holding has an event step.
	Trace *HoldingTrace
	// Mortgage reports a commercial mortgage loan (Bond.Mortgage); its
	// labels PropertyType, LTV and DSCR ("" and 0 when blank) are read by
	// no calculation (AM1c).
	Mortgage     bool
	PropertyType string
	LTV, DSCR    float64
	// Structure is a structured holding's structure (cmbs, clo, abs;
	// Bond.Structured), "" for any other; WindowStart its window start
	// date and LegalFinal its legal final date (an extension ends on or
	// before it; zero when blank), AM2c; Collateral an ABS tranche's
	// collateral label, "" for any other (read by no calculation, AM3c).
	Structure               string
	WindowStart, LegalFinal time.Time
	Collateral              string
	// WAC reports a CMBS tranche of coupon_type wac (StructuredTerms.WAC,
	// AM3a): projected as fixed, so the rolled snapshot (AM4a) writes wac
	// back.
	WAC bool
	// ext is an external asset's cash flows on the projection's scenario
	// (Holding.External), which the rolled snapshot writes from the month
	// on (rolled.go, VB01_13c); nil for a bond.
	ext *ExternalAsset
}

// HoldingTrace is a snapshot row's trace fields (AM4a): Record is the
// holding's kind (Bond.Kind: bonds, mortgages, structured, external);
// Shape its principal shape (bullet, schedule, level_payment, window; ""
// for an external asset); RatingScale the scale its rating is on
// (letters, naic or cm; "" with no ratings.scheme); FinalPrincipal the
// date of its current final principal month (after an extension, the new
// one; Holding.MaturityMonth); WAL the weighted average life in years of
// its remaining expected principal from the snapshot (its schedule and
// deterministic prepayment, no calls or defaults; an external asset's
// remaining vendor principal), HasWAL false when none is left; Extended
// reports a holding in balloon extension.
type HoldingTrace struct {
	Record, Shape, RatingScale string
	FinalPrincipal             time.Time
	WAL                        float64
	HasWAL, Extended           bool
	// roll is what the rolled snapshot writes a scheduled, callable,
	// mortgage or structured holding back from (rolled.go, AM4a); nil for
	// a bullet bond and an external asset.
	roll *rollState
}

// rollOf is h's rollState, nil when it has none.
func (h *HoldingRow) rollOf() *rollState {
	if h.Trace == nil {
		return nil
	}
	return h.Trace.roll
}

// rollState is a holding's state at a snapshot that its row's static
// fields do not carry (AM4a): its current Bond (after an extension, the
// extended clone; read-only), and its step's projection shares from the
// month after the snapshot (rest[i] repaid at the end of month month+i+1,
// of the par then outstanding; the step's slices are never written in
// place, so a sub-slice is safe), the final principal month, and whether
// it has extended.
type rollState struct {
	bond     *Bond
	rest     []float64
	final    int
	extended bool
}

// ALM holds the analytics of the assets (holdings plus cash) and of the
// liability outgo still to come, on the curve at the snapshot's month, and
// the cash flow gaps (asset cash flows plus liability net cash flows by
// CashFlowGapBuckets, undiscounted).
type ALM struct {
	Assets, Liabilities Analytics
	CashFlowGaps        []float64
	External            *ExternalALM // the external holdings alone, or nil with none live (external.go)
}

// DurationGap is the asset duration less the liability duration, and false
// when either is undefined.
func (a ALM) DurationGap() (float64, bool) {
	if !a.Assets.Defined() || !a.Liabilities.Defined() {
		return 0, false
	}
	return a.Assets.Duration - a.Liabilities.Duration, true
}

// DollarDurationGap is the asset dollar duration less the liability dollar
// duration, PV_A × D_A − PV_L × D_L: the value the assets gain over the
// liabilities when rates fall by one unit. It is the gap the matching hooks
// close (strategy_hooks.go), and is defined whatever the PVs.
func (a ALM) DollarDurationGap() float64 {
	return a.Assets.DollarDuration - a.Liabilities.DollarDuration
}

// snapshot records the state at the end of month (time index month−1);
// with trace, each row's trace fields too (Holding.trace). A holding with
// an event step is always traced: the rolled snapshot reads its state.
func snapshot(month int, s *State, cv Curve, liab []float64, c *Config, trace bool) Snapshot {
	sn := Snapshot{Month: month, Cash: s.Cash, val: c.ValuationDate}
	for i := range s.Holdings {
		h := &s.Holdings[i]
		if !h.open() {
			continue
		}
		b := h.Bond
		src := SourceBond
		if h.External != nil {
			src = SourceExternal
		}
		sn.Holdings = append(sn.Holdings, HoldingRow{ID: b.ID, Template: b.Template, Rating: b.Rating, AssetClass: b.Class(), Source: src, Portfolio: b.Portfolio, StatementSchedule: b.StatementSchedule, Par: h.Par, BookValue: h.BookValue,
			AccruedInterest: h.AccruedInterest, MarketValue: h.MarketValue, Maturity: b.Maturity,
			Floating: b.Floating, CouponRate: b.CouponRate, Frequency: b.Frequency, Index: b.Index, Spread: b.Spread, Cap: b.Cap, Floor: b.Floor,
			DefaultRate: b.DefaultRate, HasDefault: b.HasDefault, Segment: b.Segment, SBACategory: b.SBACategory, Callable: b.Callable() || b.CallRule != nil})
		if b.Floating && h.next < len(b.periodRates) {
			sn.Holdings[len(sn.Holdings)-1].PeriodCoupon = b.periodRates[h.next]
		}
		sn.Holdings[len(sn.Holdings)-1].Survival = h.survivalAt(month)
		sn.Holdings[len(sn.Holdings)-1].ext = h.External
		if trace || h.ev != nil {
			h.trace(&sn.Holdings[len(sn.Holdings)-1], month, c)
		}
		if m := b.Mortgage; m != nil {
			row := &sn.Holdings[len(sn.Holdings)-1]
			row.Mortgage, row.PropertyType, row.LTV, row.DSCR = true, m.PropertyType, m.LTV, m.DSCR
		}
		if x := b.Structured; x != nil {
			row := &sn.Holdings[len(sn.Holdings)-1]
			row.Structure, row.WindowStart, row.LegalFinal, row.WAC, row.Collateral = x.Structure, x.WindowStart, x.LegalFinal, x.WAC, x.Collateral
		}
	}
	var rest []float64
	if liab != nil {
		rest = liab[month:]
	}
	tenors := curveTenors(cv)
	fl := holdingStreams(s, month, cv)
	sn.ALM = ALM{Assets: portfolioAnalytics(month, cv, tenors, DefaultBump, fl, s.Cash),
		Liabilities: liabilityAnalytics(month, cv, tenors, DefaultBump, rest), CashFlowGaps: cashFlowGaps(flowsOn(cv, fl), rest),
		External: externalALM(month, s, cv, tenors)}
	return sn
}

// ValuationHoldings are c's holdings at the valuation date, each with its
// trace fields (record, shape, final principal, WAL, extended; AM4a): the
// month-0 snapshot of a projection of no months, no trades and no cash
// floor. For the GUI's holdings table (AM5a); no run reads it.
func ValuationHoldings(c *Config) ([]HoldingRow, error) {
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Strategy: NoTrades{}, NoCashFloor: true, Unscaled: true, SnapshotMonths: []int{0}, traceAll: true})
	if err != nil {
		return nil, err
	}
	return r.Snapshots[0].Holdings, nil
}

// trace sets row's trace fields (AM4a) and, for a holding with an event
// step, what the rolled snapshot writes back (rollState).
func (h *Holding) trace(row *HoldingRow, month int, c *Config) {
	b := h.Bond
	tr := &HoldingTrace{Record: b.Kind()}
	row.Trace = tr
	tr.RatingScale = ratingScaleFor(tr.Record, c.RatingScheme)
	if tr.Record == "external" {
		tr.FinalPrincipal = monthEnd(c.ValuationDate, h.External.last)
		tr.WAL, tr.HasWAL = h.External.wal(month)
		return
	}
	switch {
	case b.Mortgage != nil:
		tr.Shape = ShapeLevelPayment
	case b.Structured != nil:
		tr.Shape = ShapeWindow
	case h.ev.schedOf(b) != nil:
		tr.Shape = ShapeSchedule
	default:
		tr.Shape = ShapeBullet
	}
	final := h.MaturityMonth()
	tr.FinalPrincipal = b.monthDate(c.ValuationDate, final)
	tr.WAL, tr.HasWAL = h.wal(month)
	if e := h.ev; e != nil {
		tr.Extended = e.x != nil && e.x.extended
		st := &rollState{bond: b, final: final, extended: tr.Extended}
		if e.mode == principalVector {
			if k := month - e.from; k < len(e.sched) {
				st.rest = e.sched[k:]
			}
		}
		tr.roll = st
	}
}

// Shapes are the holdings' principal shapes (asset_holdings_eoy.csv's
// shape, AM4a).
const (
	ShapeBullet       = "bullet"
	ShapeSchedule     = "schedule"
	ShapeLevelPayment = "level_payment"
	ShapeWindow       = "window"
)

// FileShape is b's principal shape as its files give it, read with no
// valuation date (a page's: PJ1a §5): level_payment for a mortgage loan,
// window for a structured holding, schedule for a bond with sinking fund
// or principal schedule rows (or a PrincipalSchedule hook), bullet for any
// other, "" for an external asset. A run's trace (HoldingTrace.Shape)
// reads only the schedule after its valuation date.
func (b *Bond) FileShape() string {
	switch {
	case b.ext != nil:
		return ""
	case b.Mortgage != nil:
		return ShapeLevelPayment
	case b.Structured != nil:
		return ShapeWindow
	case b.sinks != nil || b.PrincipalSchedule != nil:
		return ShapeSchedule
	}
	return ShapeBullet
}

// monthDate is the date of projection month m of b (val the valuation
// date): a payment month's payment date (the dates run back from the
// maturity date in whole payment periods: an extended loan cut short at
// its last amortizing payment, extension.go's truncate, keeps the extended
// maturity date they run back from), else the month's end.
func (b *Bond) monthDate(val time.Time, m int) time.Time {
	if slices.Contains(b.couponMonths, m) {
		back := monthOf(val, b.Maturity) - m
		if step := b.step(); back%step == 0 {
			return addMonths(b.Maturity, -back)
		}
	}
	return monthEnd(val, m)
}

// monthEnd is the last day of projection month m from the valuation date
// val (month 0's is val): the day before val's next day moved m months.
func monthEnd(val time.Time, m int) time.Time {
	return addMonths(val.AddDate(0, 0, 1), m).AddDate(0, 0, -1)
}

// walAt is the holding's weighted average life in years at the end of
// month (wal, or an external asset's), 0 when it has none left.
func (h *Holding) walAt(month int) float64 {
	w, ok := 0.0, false
	if h.External != nil {
		w, ok = h.External.wal(month)
	} else {
		w, ok = h.wal(month)
	}
	if !ok {
		return 0
	}
	return w
}

// wal is the weighted average life in years, from the end of month, of
// h's remaining expected principal: its schedule as it is valued
// (schedOf) and deterministic prepayment, per 1 of par; a bullet's par at
// maturity. false when nothing is left.
func (h *Holding) wal(month int) (float64, bool) {
	sch := h.ev.schedOf(h.Bond)
	if sch == nil {
		mat := h.MaturityMonth()
		if mat <= month {
			return 0, false
		}
		return float64(mat-month) / 12, true
	}
	left, sum, w := 1.0, 0.0, 0.0
	for k := month - sch.from; k < len(sch.sched) && left > 0; k++ {
		p := left * sch.sched[k]
		left -= p
		if sch.prepay != nil {
			q := left * sch.prepay[k]
			left -= q
			p += q
		}
		sum += p
		w += p * float64(k+sch.from+1-month) / 12
	}
	if !(sum > 0) {
		return 0, false
	}
	return w / sum, true
}

// HasScheduledHoldings reports whether some holding is not a plain bullet
// bond or an external asset (a schedule, a call rule, a mortgage or a
// structured holding): asset_holdings_eoy.csv's trace columns (AM4a).
func (c *Config) HasScheduledHoldings() bool {
	for i := range c.Bonds {
		b := &c.Bonds[i]
		if b.ext == nil && (b.Mortgage != nil || b.Structured != nil || b.sch != nil || b.call != nil || b.CallRule != nil || b.HasPrincipalSchedule()) {
			return true
		}
	}
	return false
}

// TenorLabels are the labels of the curve's tenors (the key-rate duration
// columns), or nil with no interest rate scenarios.
func (c *Config) TenorLabels() []string {
	if c.InterestRates == nil {
		return nil
	}
	var out []string
	for _, t := range c.InterestRates.Tenors {
		out = append(out, t.Label)
	}
	return out
}

// ForScenario returns the config on interest rate scenario sc: c itself
// when it has no scenarios or is already on sc, else a copy with every
// holding recalibrated on sc's curve (market spreads and floater resets
// depend on it). The cash rate, resets and repricing then follow sc.
func (c *Config) ForScenario(sc int) (*Config, error) {
	if c.InterestRates == nil || sc == c.Scenario {
		return c, nil
	}
	if sc < 1 || sc > len(c.InterestRates.Scenarios) {
		return nil, fmt.Errorf("%s: scenario %d is not in the asset interest_scenarios %s (it has %d)", c.SourceFile, sc, c.InterestRates.LayoutFile, len(c.InterestRates.Scenarios))
	}
	cp := *c
	cp.Scenario = sc
	cp.Bonds = append([]Bond(nil), c.Bonds...)
	if err := cp.calibrate(); err != nil {
		return nil, fmt.Errorf("%s, scenario %d: %w", c.InforceFile, sc, err)
	}
	return &cp, nil
}
