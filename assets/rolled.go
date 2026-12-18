package assets

// The rolled snapshot's holdings (VB01_3e): the portfolio at the start of
// month t of a projection (the end of month t, its snapshot t), from the
// run's own run-off and reinvestment, written as a bond holdings file the
// engine reads as an ordinary input, in the built-in bond_holdings layout
// (legacy_bond_holdings.yaml's columns, with cap, floor and segment), and
// its cash as a one-row file. Bonds, floaters (their coupon for the period
// in progress, HoldingRow.PeriodCoupon; VB01_4d) and cash. External assets
// (VB01_13c): a row each in an external holdings file at t (par, book and
// market value, accrued interest, apply_defaults with its survival so far
// as default_survival), and their remaining vendor flows re-dated to
// month t (month u of the projection is month u − t) in an external cash
// flows file, each through its layout (RolledExternalFiles). When some
// asset's flows split principal into scheduled and prepaid, the cash flow
// file writes the split (scheduled_principal and prepayment) for every
// asset in place of principal: an asset without a split writes its
// principal as scheduled and no prepayment. An asset with
// a path per scenario writes the projection's scenario's path as its one
// path: the holdings at t are that scenario's. Scheduled and callable
// bonds, mortgage loans and structured holdings (AM4a,
// rolled_records.go): a bond's call on its row (call_date, call_price,
// columns written only when some row has one) and the record files of
// RolledRecordFiles beside it. A Go CallRule, which no file states, is
// refused.

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// rolledHoldingsLayout is the layout the holdings file is written in.
const rolledHoldingsLayout = `# The rolled snapshot's holdings (VB01_3e), written by actuarigo.
name: Rolled bond holdings
record: bond_holdings
file: {type: delimited, delimiter: ",", header: true}
fields:
  asset_id: {column: asset_id}
  coupon_type: {column: coupon_type}
  par: {column: par}
  book_value: {column: book_value}
  market_value: {column: market_value}
  coupon_rate: {column: coupon_rate}
  frequency: {column: frequency}
  maturity_date: {column: maturity_date}
  index: {column: index}
  spread: {column: spread}
  cap: {column: cap}
  floor: {column: floor}
  accrued_interest: {column: accrued_interest}
  rating: {column: rating}
  asset_class: {column: asset_class}
  default_rate: {column: default_rate}
  segment: {column: segment}
  default_survival: {column: default_survival}
`

// rolledHoldingsColumns are its columns, in order.
var rolledHoldingsColumns = []string{"asset_id", "coupon_type", "par", "book_value", "market_value", "coupon_rate", "frequency", "maturity_date",
	"index", "spread", "cap", "floor", "accrued_interest", "rating", "asset_class", "default_rate", "segment", "default_survival"}

// rolledExternalLayout and rolledCashflowsLayout are the layouts the
// external holdings and their cash flows are written in (VB01_13c).
const rolledExternalLayout = `# The rolled snapshot's external holdings (VB01_13c), written by actuarigo.
name: Rolled external holdings
record: external_holdings
file: {type: delimited, delimiter: ",", header: true}
fields:
  asset_id: {column: asset_id}
  par: {column: par}
  book_value: {column: book_value}
  market_value: {column: market_value}
  accrued_interest: {column: accrued_interest}
  rating: {column: rating}
  asset_class: {column: asset_class}
  default_rate: {column: default_rate}
  segment: {column: segment}
  apply_defaults: {column: apply_defaults}
  vendor_duration: {column: vendor_duration}
  default_survival: {column: default_survival}
`

const rolledCashflowsLayout = `# The rolled snapshot's external cash flows (VB01_13c), re-dated to the month rolled to, written by actuarigo.
name: Rolled external cash flows
record: external_cashflows
file: {type: delimited, delimiter: ",", header: true}
fields:
  asset_id: {column: asset_id}
  month: {column: month}
  interest: {column: interest}
  principal: {column: principal}
  default_loss: {column: default_loss}
  recovery: {column: recovery}
  par_balance: {column: par_balance}
  book_value_balance: {column: book_value_balance}
  market_value_balance: {column: market_value_balance}
`

var (
	rolledExternalColumns  = []string{"asset_id", "par", "book_value", "market_value", "accrued_interest", "rating", "asset_class", "default_rate", "segment", "apply_defaults", "vendor_duration", "default_survival"}
	rolledCashflowsColumns = []string{"asset_id", "month", "interest", "principal", "default_loss", "recovery", "par_balance", "book_value_balance", "market_value_balance"}
)

// RolledExternalFiles are the files RolledHoldings adds for month t when
// the holdings hold an external asset (VB01_13c): the external holdings,
// their layout, the cash flows and theirs.
func RolledExternalFiles(t int) (holdings, layout, cashflows, cashflowLayout string) {
	return fmt.Sprintf("external_t%d.csv", t), fmt.Sprintf("external_t%d_layout.yaml", t), fmt.Sprintf("external_cashflows_t%d.csv", t), fmt.Sprintf("external_cashflows_t%d_layout.yaml", t)
}

// RolledHoldingsFiles are the files WriteHoldings writes for month t, by
// their names in its folder: the holdings, their layout and the cash.
func RolledHoldingsFiles(t int) (holdings, layout, cash string) {
	return fmt.Sprintf("holdings_t%d.csv", t), fmt.Sprintf("holdings_t%d_layout.yaml", t), fmt.Sprintf("cash_t%d.csv", t)
}

// WriteHoldings writes month t's holdings of result (its snapshot t, which
// the projection must have asked for, with market values:
// Options.SnapshotMonths and MarketValues) into dir:
// RolledHoldingsFiles. Each file is written atomically.
func WriteHoldings(result *Result, t int, dir string) error {
	files, err := RolledHoldings(result, t)
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := yamlx.WriteFileAtomic(filepath.Join(dir, f.Name), f.Body, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// RolledFile is a file of the rolled holdings: its name in the folder and
// its bytes.
type RolledFile struct {
	Name string
	Body []byte
}

// RolledHoldings are WriteHoldings' files, not written: the holdings, their
// layout and the cash (RolledHoldingsFiles' order). A caller writing other
// files with them refuses before writing any (the rolled snapshot).
func RolledHoldings(result *Result, t int) ([]RolledFile, error) {
	return rolledHoldings(result, t, "")
}

// RolledClassHoldings also writes the class's record when its holdings
// have all run off, so its opening cash and assumptions can still be read.
func RolledClassHoldings(result *Result, t int, record string) ([]RolledFile, error) {
	return rolledHoldings(result, t, record)
}

func rolledHoldings(result *Result, t int, record string) ([]RolledFile, error) {
	var sn *Snapshot
	for i := range result.Snapshots {
		if result.Snapshots[i].Month == t {
			sn = &result.Snapshots[i]
		}
	}
	if sn == nil {
		return nil, fmt.Errorf("rolled snapshot: the asset projection has no snapshot at month %d", t)
	}
	num := formatNum
	opt := func(x *float64) string {
		if x == nil {
			return ""
		}
		return num(*x)
	}
	// Collect tags alongside the actual record emission, only when tags exist.
	var categories map[string][]SBACategory
	for _, h := range sn.Holdings {
		if h.SBACategory != SBAUncategorized {
			categories = make(map[string][]SBACategory)
			break
		}
	}
	tag := func(file string, h *HoldingRow) {
		if categories != nil {
			categories[file] = append(categories[file], h.SBACategory)
		}
	}
	var hf0, ef0 string
	if categories != nil {
		hf0, _, _ = RolledHoldingsFiles(t)
		ef0, _, _, _ = RolledExternalFiles(t)
	}
	recordFile := func(record string) string {
		for _, f := range RolledRecordFiles(t) {
			if f.Record == record {
				return f.File
			}
		}
		return ""
	}
	var ext []HoldingRow
	// The scheduled holdings' records (rolled_records.go, AM4a); the bond
	// rows are held until every row is known (the call columns are written
	// only when some bond row has a call).
	rec := &rolledRecords{t: t, val: monthEnd(sn.val, t), val0: sn.val}
	var bondRows [][]string
	for i := range sn.Holdings {
		h := &sn.Holdings[i]
		switch {
		case h.Source == SourceExternal:
			if h.ext == nil {
				return nil, fmt.Errorf("rolled snapshot: external asset %s has no cash flows in the snapshot", h.ID)
			}
			if !(h.MarketValue > 0) {
				return nil, fmt.Errorf("rolled snapshot: holding %s has no market value at month %d: project with Options.MarketValues", h.ID, t)
			}
			tag(ef0, h)
			ext = append(ext, *h)
			continue
		case !(h.MarketValue > 0):
			return nil, fmt.Errorf("rolled snapshot: holding %s has no market value at month %d: project with Options.MarketValues", h.ID, t)
		case h.rollOf() != nil && h.rollOf().bond.CallRule != nil && h.rollOf().bond.call == nil:
			return nil, fmt.Errorf("rolled snapshot: asset %s has a Go CallRule, which a holdings file cannot state: set it again on the rolled holdings", h.ID)
		case h.Mortgage:
			if categories != nil {
				tag(recordFile(RecordMortgageHoldings), h)
			}
			if err := rec.mortgage(h); err != nil {
				return nil, err
			}
			continue
		case h.Structure != "":
			if categories != nil {
				tag(recordFile(RecordStructuredHoldings), h)
			}
			if err := rec.structuredRow(h); err != nil {
				return nil, err
			}
			continue
		}
		tag(hf0, h)
		rec.bondSchedule(h)
		callDate, callPrice := rec.bondCall(h)
		freq, def := "", ""
		if h.CouponRate != 0 {
			freq = strconv.Itoa(h.Frequency)
		}
		if h.HasDefault {
			def = num(h.DefaultRate)
		}
		class := h.AssetClass
		if class == "other" {
			class = ""
		}
		kind, coupon, index, spread := "fixed", num(h.CouponRate), "", ""
		if h.Floating { // a floater: its coupon for the period in progress, reset from its index after
			kind, coupon, index, spread = "float", num(h.PeriodCoupon), h.Index, num(h.Spread)
			freq = strconv.Itoa(h.Frequency)
		}
		bondRows = append(bondRows, []string{h.ID, kind, num(h.Par), num(h.BookValue), num(h.MarketValue), coupon, freq, h.Maturity.Format(yamlx.DateLayout),
			index, spread, opt(h.Cap), opt(h.Floor), num(h.AccruedInterest), h.Rating, class, def, h.Segment, num(h.Survival), callDate, callPrice})
	}
	// The bond holdings: with the call columns only when some row has a
	// call (AM4a), so a portfolio without writes the file as before.
	cols, lay := rolledHoldingsColumns, rolledHoldingsLayout
	if rec.callCols {
		cols, lay = append(slices.Clone(cols), "call_date", "call_price"), lay+"  call_date: {column: call_date}\n  call_price: {column: call_price}\n"
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.Write(cols)
	for _, row := range bondRows {
		w.Write(row[:len(cols)])
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	hf, lf, cf := RolledHoldingsFiles(t)
	files := []RolledFile{{hf, b.Bytes()}, {lf, []byte(lay)}, {cf, []byte("cash\n" + num(sn.Cash) + "\n")}}
	recs, err := rec.files(record)
	if err != nil {
		return nil, err
	}
	files = append(files, recs...)
	if len(ext) == 0 {
		return withRolledCategories(files, categories, t)
	}
	eh, ec, cl, err := rolledExternal(ext, t)
	if err != nil {
		return nil, err
	}
	ef, el, cff, cfl := RolledExternalFiles(t)
	return withRolledCategories(append(files, RolledFile{ef, eh}, RolledFile{el, []byte(rolledExternalLayout)}, RolledFile{cff, ec}, RolledFile{cfl, []byte(cl)}), categories, t)
}

// rolledSplitLayout is rolledCashflowsLayout with principal split into
// scheduled_principal and prepayment, and rolledSplitColumns its columns.
var (
	rolledSplitLayout  = strings.Replace(rolledCashflowsLayout, "  principal: {column: principal}\n", "  scheduled_principal: {column: scheduled_principal}\n  prepayment: {column: prepayment}\n", 1)
	rolledSplitColumns = slices.Concat(rolledCashflowsColumns[:3], []string{"scheduled_principal", "prepayment"}, rolledCashflowsColumns[4:])
)

// rolledExternal is the external holdings rows at month t and their cash
// flows after it, re-dated to t (RolledExternalFiles' first and third),
// and the cash flow file's layout.
func rolledExternal(ext []HoldingRow, t int) (holdings, cashflows []byte, cashflowLayout string, err error) {
	num := formatNum
	split := slices.ContainsFunc(ext, func(h HoldingRow) bool { return h.ext.HasPrepayment })
	cols, lay := rolledCashflowsColumns, rolledCashflowsLayout
	if split {
		cols, lay = rolledSplitColumns, rolledSplitLayout
	}
	var hb, cb bytes.Buffer
	hw, cw := csv.NewWriter(&hb), csv.NewWriter(&cb)
	hw.Write(rolledExternalColumns)
	cw.Write(cols)
	for _, h := range ext {
		x := h.ext
		def, applies, surv, dur := "", "N", "", ""
		if h.HasDefault {
			def = num(h.DefaultRate)
		}
		if x.ApplyDefaults {
			applies, surv = "Y", num(h.Survival)
		}
		if d := x.VendorDuration; d != nil {
			dur = num(*d)
		}
		class := h.AssetClass
		if class == "other" {
			class = ""
		}
		hw.Write([]string{h.ID, num(h.Par), num(h.BookValue), num(h.MarketValue), num(h.AccruedInterest), h.Rating, class, def, h.Segment, applies, dur, surv})
		f := x.flows
		opt := func(xs []float64, k int) string {
			if xs == nil || k >= len(xs) || math.IsNaN(xs[k]) {
				return ""
			}
			return num(xs[k])
		}
		for u := t + 1; u <= x.last; u++ {
			k := u - 1
			var bal [3]string
			if p := x.balances; p != nil && x.HasBalances {
				bal = [3]string{opt(p.ParBalance, k), opt(p.BookBalance, k), opt(p.MarketBalance, k)}
			}
			principal := []string{num(f.Principal[k])}
			if split {
				prepaid := 0.0
				if f.Prepayment != nil && k < len(f.Prepayment) {
					prepaid = f.Prepayment[k]
				}
				principal = []string{num(f.Principal[k] - prepaid), num(prepaid)}
			}
			cw.Write(slices.Concat([]string{h.ID, strconv.Itoa(u - t), num(f.Interest[k])}, principal, []string{opt(f.DefaultLoss, k), opt(f.Recovery, k), bal[0], bal[1], bal[2]}))
		}
	}
	hw.Flush()
	cw.Flush()
	if err := hw.Error(); err != nil {
		return nil, nil, "", err
	}
	if err := cw.Error(); err != nil {
		return nil, nil, "", err
	}
	return hb.Bytes(), cb.Bytes(), lay, nil
}

// formatNum is a number's text, exact on reading back.
func formatNum(x float64) string { return strconv.FormatFloat(x, 'g', -1, 64) }

// RolledSupport is nil when c's holdings at a month roll exactly
// (RolledHoldings): every default method does (VB01_4d: haircut through
// each row's default_survival). A holding RolledHoldings cannot write back
// (a Go CallRule, an extension off the payment grid) is refused there, by
// name.
func (c *Config) RolledSupport() error { return nil }

// survivalAt is the holding's survival from defaults since its purchase at
// the end of projection month month: what defaults.method haircut has cut
// its payments to (h.surv under scalars by projection year, else
// (1 − q)^(month − purchase), after the record's own).
func (h *Holding) survivalAt(month int) float64 {
	if h.scaled {
		return h.surv
	}
	s := math.Pow(1-h.q, float64(month-h.Bond.purchased))
	if h.Bond.Survival != nil {
		s *= *h.Bond.Survival
	}
	return s
}
