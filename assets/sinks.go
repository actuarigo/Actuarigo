package assets

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Sinking funds and principal schedules on bond holdings (AM1a, shape
// schedule): a regular sinking fund from the row's sink fields, or an
// irregular schedule from a bond_principal_schedule file (one row per asset
// and date), never both (D11). At load each becomes the bond's built
// PrincipalSchedule (Bond.built, D3): a closure over the holding's
// month-indexed shares, amount / par outstanding before it. Calibration
// expands it, as it does a Go PrincipalSchedule, into the bond's schedule
// vector (Bond.sch), so the book yield, the market spread, the market value
// and the analytics are on the schedule, and the monthly step repays it
// (events.go's vector mode). The legacy holdings file takes neither (D17).

// SinkBases are the sink_basis values: amount, the par repaid on each sink
// date on this holding's par; original_par_share, a share of original_par.
var SinkBases = []string{"amount", "original_par_share"}

// sinkPayment is one dated principal repayment of a bond: par repaid on
// date (an amount on this holding's par).
type sinkPayment struct {
	date   time.Time
	amount float64
}

// sinkFund is a bond's dated principal before it is built: a regular
// sinking fund's dates and amounts (regular: an amount above the par left is
// capped), or a schedule file's rows.
type sinkFund struct {
	payments []sinkPayment // in date order
	regular  bool
}

// parseSinks reads a bond row's sink fields into b.sinks; errs takes the
// row's errors. Every sink field blank: no sinking fund.
func parseSinks(b *Bond, get func(string) string, num func(string) float64, errs *errList) {
	start, amount, freq, basis, orig := get("sink_start_date"), get("sink_amount"), get("sink_frequency"), get("sink_basis"), get("original_par")
	if start == "" && amount == "" && freq == "" {
		if basis != "" || orig != "" {
			errs.addf("sink_basis and original_par are for a sinking fund: give sink_start_date, sink_amount and sink_frequency, or leave them blank")
		}
		return
	}
	var missing []string
	for _, f := range []struct{ name, v string }{{"sink_start_date", start}, {"sink_amount", amount}, {"sink_frequency", freq}} {
		if f.v == "" {
			missing = append(missing, f.name)
		}
	}
	if len(missing) > 0 {
		errs.addf("a sinking fund needs sink_start_date, sink_amount and sink_frequency: %s blank", strings.Join(missing, ", "))
		return
	}
	d, err := yamlx.ParseDate(start)
	if err != nil {
		errs.addf("sink_start_date %q must be YYYY-MM-DD", start)
		return
	}
	if !b.Maturity.IsZero() && d.After(b.Maturity) {
		errs.addf("sink_start_date %s is after maturity_date %s", start, b.Maturity.Format(yamlx.DateLayout))
	}
	a := num("sink_amount")
	if err := yamlx.Positive("sink_amount", a); err != nil {
		errs.addf("%w", err)
	}
	f, err := strconv.Atoi(freq)
	if err != nil || (f != 1 && f != 2 && f != 4 && f != 12) {
		errs.addf("sink_frequency %q must be 1, 2, 4 or 12", freq)
		return
	}
	shareBasis := false
	if basis != "" {
		v, err := yamlx.Choice("sink_basis", basis, SinkBases...)
		if err != nil {
			errs.addf("%w", err)
			return
		}
		shareBasis = v == "original_par_share"
	}
	switch {
	case shareBasis && orig == "":
		errs.addf("sink_basis original_par_share needs original_par")
		return
	case shareBasis:
		o := num("original_par")
		if o < b.Par {
			errs.addf("original_par %v is less than par %v", o, b.Par)
			return
		}
		if a > 1 {
			errs.addf("sink_amount %v is a share of original_par under sink_basis original_par_share: use a decimal, at most 1", a)
			return
		}
		a *= o
	case orig != "":
		errs.addf("original_par is for sink_basis original_par_share; leave it blank for sink_basis amount")
		return
	}
	if !(a > 0) || b.Maturity.IsZero() {
		return
	}
	sf := &sinkFund{regular: true}
	step := 12 / f
	for k := 0; ; k++ {
		at := addMonths(d, k*step)
		if !at.Before(b.Maturity) {
			break
		}
		sf.payments = append(sf.payments, sinkPayment{at, a})
	}
	if len(sf.payments) > 0 {
		b.sinks = sf
	}
}

// buildSinks builds b's PrincipalSchedule (Bond.built) from its sinks at the
// valuation date val: each sink date after val in date order repays its
// amount, capped (a regular sinking fund) at the par left, as the share of
// the par outstanding before it; sinks in one projection month add up. It
// returns the load report's note when a regular sinking fund's sinks add up
// to more than par: they repay it before the last sink date, or the last
// sink is capped ("" otherwise). A bond with no sink after val
// stays a bullet (built nil).
func (b *Bond) buildSinks(val time.Time) string {
	if b.sinks == nil || !b.Maturity.After(val) || b.Maturity.After(val.AddDate(yamlx.MaxBondTermYears, 0, 0)) {
		return "" // calibration refuses the bond
	}
	mat := monthOf(val, b.Maturity)
	shares := make([]float64, mat+1)
	out, any, note := b.Par, false, ""
	// shares[m] is the share of the par outstanding at the start of
	// projection month m repaid at its end.
	ps := b.sinks.payments
	for i := 0; i < len(ps); {
		if !ps[i].date.After(val) {
			i++
			continue // past: par is already after it
		}
		m := monthOf(val, ps[i].date)
		amt := 0.0
		for ; i < len(ps) && monthOf(val, ps[i].date) == m; i++ {
			amt += ps[i].amount
		}
		a := min(amt, out)
		any = true
		if out-a <= 1e-12*b.Par {
			// All of par is repaid: the schedule ends here, and with it the
			// coupons (the final principal month).
			shares[m] = 1
			end := ps[i-1].date.Format(yamlx.DateLayout)
			switch {
			case b.sinks.regular && i < len(ps):
				note = fmt.Sprintf("asset %s: sinks repay par before the last sink date; the schedule ends on %s", b.ID, end)
			case b.sinks.regular && amt > out*(1+1e-12):
				note = fmt.Sprintf("asset %s: the sinks add up to more than par; the last sink, on %s, repays what is left", b.ID, end)
			}
			break
		} else {
			shares[m] = a / out
			out -= a
		}
	}
	if !any {
		return ""
	}
	b.built = func(month int) float64 {
		if month < 0 || month >= len(shares) {
			return 0
		}
		return shares[month]
	}
	return note
}

// principalSchedule is the bond's PrincipalSchedule: the one built from its
// sinks or schedule rows, or a Go hook; both is an error (D3).
func (b *Bond) principalSchedule() (PrincipalSchedule, error) {
	if b.built != nil && b.PrincipalSchedule != nil {
		return nil, errors.New("it has a Go PrincipalSchedule and a sinking fund or principal schedule rows: give one")
	}
	if b.built != nil {
		return b.built, nil
	}
	return b.PrincipalSchedule, nil
}

// expandSchedule sets the bond's schedule vector (sch) from its
// PrincipalSchedule for the months month+1 … MaturityMonth(), each share
// clamped to 0 to 1, the last 1: the hook and the files run through one path
// (events.go's vector mode). A PrincipalSchedule that repays nothing before
// maturity leaves a bullet (sch nil). No PrincipalSchedule: sch as it is.
func (b *Bond) expandSchedule(month int) error {
	ps, err := b.principalSchedule()
	if err != nil || ps == nil {
		return err
	}
	n := b.MaturityMonth() - month
	if n <= 0 {
		b.sch = nil
		return nil
	}
	s := make([]float64, n)
	idle := true
	for k := range n - 1 {
		s[k] = min(max(ps(month+k+1), 0), 1) // NaN stays NaN: checkSched refuses it
		idle = idle && s[k] == 0
	}
	s[n-1] = 1
	if idle {
		b.sch = nil
		return nil
	}
	b.sch = &schedule{sched: s}
	return nil
}

// withGoSchedule is b, or, when b has a Go PrincipalSchedule (set in Go,
// after the load calibrated it), a copy calibrated at the valuation date on
// the schedule it gives: the config's bond is shared and stays as it is. A
// Go PrincipalSchedule that repays nothing before maturity leaves b.
func (b *Bond) withGoSchedule(cv Curve) (*Bond, error) {
	if b.PrincipalSchedule == nil || b.ext != nil {
		return b, nil
	}
	cp := *b
	if err := cp.calibrateAt(0, cv); err != nil {
		return nil, err
	}
	if cp.sch == nil {
		return b, nil
	}
	return &cp, nil
}

// HasPrincipalSchedule reports whether the bond repays principal before
// maturity: a sinking fund, schedule rows or a Go PrincipalSchedule.
func (b *Bond) HasPrincipalSchedule() bool {
	return b.sinks != nil || b.built != nil || b.PrincipalSchedule != nil
}

// scheduleRows are a portfolio's bond_principal_schedule rows by asset, and
// the file each asset's rows came from.
type scheduleRows struct {
	rows   map[string][]sinkPayment
	fileOf map[string]string
	files  []string
}

// readPrincipalSchedule reads a bond_principal_schedule file: each row's
// asset, date (after the valuation date val) and amount (above 0); the same
// asset and date twice is a row error. reject is as for ReadBondHoldings.
func readPrincipalSchedule(r io.Reader, l *layout.Layout, val time.Time, reject func(layout.Rejection), stats *layout.ReadStats, scope *holdingScope) (map[string][]sinkPayment, error) {
	cat := principalScheduleCatalog
	if l.Catalog() != cat {
		return nil, fmt.Errorf("layout %q (%s) is a %s layout, not a %s one", l.Name, l.SourceFile, l.Catalog().RecordName(), cat.RecordName())
	}
	rd, err := NewRecordReader(r, l)
	if err != nil {
		return nil, err
	}
	fid, fdate, famount := cat.Field("asset_id"), cat.Field("date"), cat.Field("amount")
	scope.keepAssociated(rd, fid)
	out := map[string][]sinkPayment{}
	seen := map[string]bool{}
	st, err := readRows(rd, func(row *layout.Row) error {
		var errs errList
		id, ds, as := row.Fields[fid], row.Fields[fdate], row.Fields[famount]
		if id == "" {
			errs.addf("asset_id is blank")
		}
		d, err := yamlx.ParseDate(ds)
		if err != nil {
			errs.addf("date %q must be YYYY-MM-DD", ds)
		} else if !d.After(val) {
			errs.addf("date %s is on or before the valuation date %s", ds, val.Format(yamlx.DateLayout))
		}
		a, err := yamlx.ParseFinite(as)
		if err != nil {
			errs.addf("amount %q is not a %s", as, yamlx.Number(err))
		} else if err := yamlx.Positive("amount", a); err != nil {
			errs.addf("%w", err)
		}
		if err := errors.Join(errs...); err != nil {
			return fmt.Errorf("asset %s: %w", id, err)
		}
		key := id + "\x00" + ds
		if seen[key] {
			return fmt.Errorf("asset %s: date %s is given twice: one row per asset and date", id, ds)
		}
		seen[key] = true
		out[id] = append(out[id], sinkPayment{d, a})
		return nil
	}, reject)
	if err != nil {
		return nil, err
	}
	if stats != nil {
		*stats = st
	}
	if len(out) == 0 && st.LeftOut == 0 {
		return out, noRows(st, reject, "principal schedule rows")
	}
	return out, nil
}

// ReadPrincipalSchedule reads a bond_principal_schedule file through its
// layout, its dates after the valuation date val, and returns the amount
// each asset's rows repay. reject is as for ReadBondHoldings. Whether each
// asset is a bond of the portfolio, and its rows fit it, is the pool's
// check (LoadPool).
func ReadPrincipalSchedule(r io.Reader, l *layout.Layout, val time.Time, reject func(layout.Rejection)) (map[string]float64, error) {
	rows, err := readPrincipalSchedule(r, l, val, reject, nil, nil)
	if err != nil {
		return nil, err
	}
	out := make(map[string]float64, len(rows))
	for id, ps := range rows {
		for _, p := range ps {
			out[id] += p.amount
		}
	}
	return out, nil
}

// add merges a file's rows into the portfolio's; an asset in two files is
// an error.
func (s *scheduleRows) add(file string, rows map[string][]sinkPayment) error {
	if s.rows == nil {
		s.rows, s.fileOf = map[string][]sinkPayment{}, map[string]string{}
	}
	s.files = append(s.files, file)
	var errs []error
	ids := make([]string, 0, len(rows))
	for id := range rows {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if other, dup := s.fileOf[id]; dup {
			errs = append(errs, fmt.Errorf("%s: the principal schedule of %s is in %s too: give each asset's schedule in one file", file, id, other))
			continue
		}
		s.rows[id], s.fileOf[id] = rows[id], file
	}
	return errors.Join(errs...)
}

// attach gives each bond its schedule rows (Bond.sinks): a bond's rows must
// be for a bond holding (not an external asset), fall on or before its
// maturity, add up to at most its par, and the bond must have no sink
// fields (D11). A bad bond is an error, or with rejectBond its rejection.
// The rows of an asset with no holding are orphans: an error, or with
// reject the returned list (sorted) and a warning.
func (s *scheduleRows) attach(bonds []Bond, rejectBond func(*Bond, string), warn func(string)) ([]string, error) {
	if s.rows == nil {
		return nil, nil
	}
	var errs errList
	used := map[string]bool{}
	for i := range bonds {
		b := &bonds[i]
		rows, ok := s.rows[b.ID]
		if !ok {
			continue
		}
		used[b.ID] = true
		why := b.checkScheduleRows(rows)
		if why == "" {
			ps := slices.Clone(rows)
			slices.SortFunc(ps, func(x, y sinkPayment) int { return x.date.Compare(y.date) })
			b.sinks = &sinkFund{payments: ps}
			continue
		}
		if rejectBond != nil {
			rejectBond(b, why)
		} else {
			errs.addf("asset %s: %s", b.ID, why)
		}
	}
	var orphans []string
	for id := range s.rows {
		if !used[id] {
			orphans = append(orphans, id)
		}
	}
	slices.Sort(orphans)
	if len(orphans) > 0 {
		if rejectBond == nil {
			errs.addf("principal schedule rows of %s in %s are for no holding of the portfolio: every asset_id in a principal schedule file must be a bond holding of its portfolio", listIDs(orphans), strings.Join(s.files, ", "))
		} else {
			warn(fmt.Sprintf("%s: principal schedule rows of %s match no holding of the portfolio and are left out (the load report lists them)", strings.Join(s.files, ", "), listIDs(orphans)))
		}
	}
	return orphans, errors.Join(errs...)
}

// checkScheduleRows is why b cannot take rows, or "".
func (b *Bond) checkScheduleRows(rows []sinkPayment) string {
	if b.ext != nil {
		return "it is an external asset: a principal schedule is for bond holdings"
	}
	if b.Mortgage != nil {
		return "it is a mortgage loan, whose principal is its level-payment schedule: a principal schedule is for bond holdings"
	}
	if b.Structured != nil {
		return "it is a structured holding, whose principal is its window schedule: a principal schedule is for bond holdings"
	}
	if b.sinks != nil {
		return "it has sink fields and principal schedule rows: give its schedule one way"
	}
	sum := 0.0
	for _, p := range rows {
		if p.date.After(b.Maturity) {
			return fmt.Sprintf("principal schedule date %s is after its maturity_date %s", p.date.Format(yamlx.DateLayout), b.Maturity.Format(yamlx.DateLayout))
		}
		sum += p.amount
	}
	if sum > b.Par*(1+1e-12) {
		return fmt.Sprintf("its principal schedule rows add up to %v, more than its par %v", sum, b.Par)
	}
	return ""
}
