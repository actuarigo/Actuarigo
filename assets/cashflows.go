package assets

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ReadExternalFlows reads an external cash flow file in an
// external_cashflows layout against the valuation date, by asset_id, in
// long format: one row per asset, date (or month) and scenario (see the top
// of external.go). Each asset's paths run to its last month with a row,
// whatever the projection's horizon. reject, when set, receives each bad
// row and the read goes on (reject_rows); nil fails on bad rows, listing
// them. The warnings are the load's notes for the run log.
func ReadExternalFlows(r io.Reader, l *layout.Layout, valuation time.Time, reject func(layout.Rejection)) (map[string]*ExternalAsset, []string, error) {
	return readFlows(r, l, valuation, "asset_id", reject, nil, nil)
}

// FlowsStart is the date a cash flow file is read against when no
// valuation date is (an undated load, a page's read: PJ1a §5): the month
// end before the earliest date its rows give, so each row keeps the date
// the file gives it. l is the file's layout (nil: the legacy file's own
// date column). The zero time when no row gives a date (the rows are by
// month, which need none).
func FlowsStart(body []byte, l *layout.Layout) time.Time {
	var first time.Time
	note := func(s string) {
		if d, err := yamlx.ParseDate(strings.TrimSpace(s)); err == nil && (first.IsZero() || d.Before(first)) {
			first = d
		}
	}
	if l == nil {
		cr := yamlx.NewCSVReader(bytes.NewReader(body))
		cr.FieldsPerRecord = -1
		if rows, err := cr.ReadAll(); err == nil && len(rows) > 0 {
			col := slices.IndexFunc(rows[0], func(h string) bool { return strings.EqualFold(strings.TrimSpace(h), "date") })
			for _, r := range rows[1:] {
				if col >= 0 && col < len(r) {
					note(r[col])
				}
			}
		}
	} else if rd, err := NewRecordReader(bytes.NewReader(body), l); err == nil {
		rd.Reject = func(layout.Rejection) {}
		rd.OnRecord(func(get func(string) string) { note(get("date")) })
		for rd.Next() == nil {
		}
	}
	if first.IsZero() {
		return first
	}
	return time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
}

// flowsDate is the date c reads a cash flow file against: its valuation
// date, or the file's own start when it is loaded undated.
func (c *Config) flowsDate(body []byte, l *layout.Layout) time.Time {
	if c.undated {
		return FlowsStart(body, l)
	}
	return c.ValuationDate
}

// ReadExternalCashFlows reads a cash flow CSV in Actuarigo's own columns
// (builtin:legacy_external_cashflows: a header naming cashflow_id, date or month, principal,
// interest and optionally default_loss and scenario, in any order) through
// the built-in layout, by cashflow_id. Unknown columns are errors.
func ReadExternalCashFlows(r io.Reader, valuation time.Time) (map[string]*ExternalAsset, error) {
	body, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return readLegacyCashFlows(body, valuation, nil, nil)
}

func readLegacyCashFlows(body []byte, valuation time.Time, stats *layout.ReadStats, scope *holdingScope) (map[string]*ExternalAsset, error) {
	have, unknown, err := readHeader(body, func(h string) bool { return contains(legacyFlowColumns, h) || contains(optionalLegacyFlowColumns, h) })
	if err != nil {
		return nil, err
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("unknown column %q (columns are %s, date or month, and optionally default_loss, scenario)", unknown[0], strings.Join(legacyFlowColumns, ", "))
	}
	for _, h := range legacyFlowColumns {
		if !have.has(h) {
			return nil, fmt.Errorf("missing column %q", h)
		}
	}
	if have.has("date") == have.has("month") {
		return nil, errors.New("give one of the columns date (YYYY-MM-DD) or month (projection month, from 1)")
	}
	ls, err := builtinLayouts()
	if err != nil {
		return nil, err
	}
	l := ls.flows.Without(absent(ls.flows, have)...)
	var bad lineErrs
	out, _, err := readFlows(bytes.NewReader(body), l, valuation, "cashflow_id", bad.add, stats, scope)
	if err != nil {
		return nil, err
	}
	if err := bad.err(); err != nil {
		return nil, err
	}
	return out, nil
}

// The legacy cash flow file's columns.
var (
	legacyFlowColumns         = []string{"cashflow_id", "principal", "interest"}
	optionalLegacyFlowColumns = []string{"date", "month", "default_loss", "scenario"}
)

// flowFields are the cash flow catalog's field numbers, -1 for a field
// the layout does not map.
type flowFields struct {
	id, date, month, scenario, interest, principal, scheduled, prepayment, loss, recovery int
	balances                                                                              [balanceMeasures]int
}

func readFlows(r io.Reader, l *layout.Layout, valuation time.Time, key string, reject func(layout.Rejection), stats *layout.ReadStats, scope *holdingScope) (map[string]*ExternalAsset, []string, error) {
	cat := l.Catalog()
	if cat != externalCashflowsCatalog {
		return nil, nil, fmt.Errorf("layout %q (%s) is a %s layout, not an %s one", l.Name, l.SourceFile, cat.RecordName(), RecordExternalCashflows)
	}
	num := func(name string) int {
		if !l.Maps(name) {
			return -1
		}
		return cat.Field(name)
	}
	ff := flowFields{id: num("asset_id"), date: num("date"), month: num("month"), scenario: num("scenario"), interest: num("interest"),
		principal: num("principal"), scheduled: num("scheduled_principal"), prepayment: num("prepayment"), loss: num("default_loss"),
		recovery: num("recovery")}
	for m, name := range BalanceNames {
		ff.balances[m] = num(name + "_balance")
	}
	split := ff.scheduled >= 0 || ff.prepayment >= 0
	var errs []error
	if (ff.date >= 0) == (ff.month >= 0) {
		errs = append(errs, errors.New("map one of date (a projection date) or month (a projection month, from 1)"))
	}
	switch {
	case ff.principal >= 0 && split:
		errs = append(errs, errors.New("map principal (the total) or its split, scheduled_principal and prepayment, not both"))
	case ff.principal < 0 && !split:
		errs = append(errs, errors.New("map principal, or its split: scheduled_principal and prepayment"))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, nil, fmt.Errorf("layout %s: %w", l.SourceFile, err)
	}
	var warnings []string
	if a := l.Attributes(); len(a) > 0 {
		warnings = append(warnings, fmt.Sprintf("layout %s declares attributes (%s), which are not used: cash flows are per asset, so assumptions vary by the holding's attributes",
			l.SourceFile, strings.Join(a, ", ")))
	}
	rd, err := NewRecordReader(r, l)
	if err != nil {
		return nil, nil, err
	}
	scope.keepAssociated(rd, ff.id)
	fr := &flowReader{ff: ff, key: key, val: valuation, out: map[string]*ExternalAsset{},
		has: hasFields{loss: ff.loss >= 0, prepayment: ff.prepayment >= 0, recovery: ff.recovery >= 0}}
	for m := range balanceMeasures {
		fr.has.balances[m] = ff.balances[m] >= 0
	}
	st, err := readRows(rd, fr.accept, reject)
	if err != nil {
		return nil, nil, err
	}
	if stats != nil {
		*stats = st
	}
	if len(fr.out) == 0 && st.LeftOut == 0 {
		if err := noRows(st, reject, "cash flows"); err != nil {
			return nil, nil, err
		}
		return fr.out, warnings, nil // every row rejected: the rejections say why
	}
	for _, x := range fr.out {
		for _, p := range x.Paths {
			p.clip()
		}
	}
	return fr.out, warnings, nil
}

// hasFields says which of a path's optional fields the layout maps.
type hasFields struct {
	loss, prepayment, recovery bool
	balances                   [balanceMeasures]bool
}

// flowReader turns the rows of a cash flow file into paths.
type flowReader struct {
	ff  flowFields
	has hasFields
	key string // the key's name in messages: asset_id, or the legacy cashflow_id
	val time.Time
	out map[string]*ExternalAsset
}

// newPath is an empty path with a slice for each field the layout maps.
func (fr *flowReader) newPath() *Path {
	p := &Path{Principal: []float64{}, Interest: []float64{}}
	on := func(ok bool) []float64 {
		if ok {
			return []float64{}
		}
		return nil
	}
	p.DefaultLoss, p.Prepayment, p.Recovery = on(fr.has.loss), on(fr.has.prepayment), on(fr.has.recovery)
	p.ParBalance, p.BookBalance, p.MarketBalance = on(fr.has.balances[BalancePar]), on(fr.has.balances[BalanceBook]), on(fr.has.balances[BalanceMarket])
	return p
}

func (fr *flowReader) accept(row *layout.Row) error {
	fs, ff := row.Fields, &fr.ff
	get := func(i int) string {
		if i < 0 {
			return ""
		}
		return fs[i]
	}
	var errs errList
	name := func(i int) string { return externalCashflowsCatalog.Fields[i].Name }
	num := func(i int) float64 {
		v := get(i)
		if v == "" {
			return 0
		}
		x, err := yamlx.ParseFinite(v)
		if err != nil {
			errs.addf("%s %q is not a %s", name(i), v, yamlx.Number(err))
		}
		return x
	}
	id := get(ff.id)
	if id == "" {
		errs.addf("%s is blank", fr.key)
	}
	month := 0
	if ff.date >= 0 {
		d, err := yamlx.ParseDate(get(ff.date))
		if err != nil {
			errs.addf("date %q must be YYYY-MM-DD", get(ff.date))
		} else if !d.After(fr.val) {
			errs.addf("date %s is on or before the valuation date %s", get(ff.date), fr.val.Format(yamlx.DateLayout))
		} else {
			month = monthOf(fr.val, d)
		}
	} else if m, err := strconv.Atoi(get(ff.month)); err != nil || m < 1 {
		errs.addf("month %q must be a projection month, 1 or more", get(ff.month))
	} else {
		month = m
	}
	if month > yamlx.MaxMonths { // before the path grows to it
		errs.addf("%w", yamlx.OverLimit("month", month, yamlx.MaxMonths, "a projection runs at most "+fmt.Sprint(yamlx.MaxMonths)+" months; check the month or date column"))
		month = 0
	}
	var principal, prepayment float64
	if ff.principal >= 0 {
		principal = num(ff.principal)
	} else {
		scheduled := num(ff.scheduled)
		prepayment = num(ff.prepayment)
		principal = scheduled + prepayment
		// The split's parts are amounts received: a negative part would
		// publish a negative prepayment, or more prepaid than paid.
		errs = yamlx.AppendErrs(errs, yamlx.NonNegative("scheduled_principal", scheduled), yamlx.NonNegative("prepayment", prepayment))
	}
	interest, loss, recovery := num(ff.interest), num(ff.loss), num(ff.recovery)
	errs = yamlx.AppendErrs(errs, yamlx.NonNegative("default_loss", loss), yamlx.NonNegative("recovery", recovery))
	sc := 0
	if s := get(ff.scenario); s != "" {
		var err error
		if sc, err = strconv.Atoi(s); err != nil || sc < 1 {
			errs.addf("scenario %q must be a scenario number, 1 or more (or blank for the one path)", s)
		}
	}
	var bal [balanceMeasures]float64
	for m, i := range ff.balances {
		bal[m] = math.NaN()
		if get(i) != "" {
			bal[m] = num(i)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	x := fr.out[id]
	if x == nil {
		x = &ExternalAsset{ID: id, Paths: map[int]*Path{}, HasScenarios: sc > 0,
			HasPrepayment: fr.has.prepayment, HasRecovery: fr.has.recovery}
		for _, h := range fr.has.balances {
			x.HasBalances = x.HasBalances || h
		}
		fr.out[id] = x
	}
	if x.HasScenarios != (sc > 0) {
		return fmt.Errorf("%s %s mixes rows with and without a scenario: give every row a scenario, or none", fr.key, id)
	}
	p := x.Paths[sc]
	if p == nil {
		p = fr.newPath()
		x.Paths[sc] = p
	}
	k := month - 1
	for m, s := range [balanceMeasures][]float64{p.ParBalance, p.BookBalance, p.MarketBalance} {
		if !math.IsNaN(bal[m]) && k < len(s) && !math.IsNaN(s[k]) {
			return fmt.Errorf("%s %s%s gives %s_balance twice for month %d", fr.key, id, scenarioLabel(sc), BalanceNames[m], month)
		}
	}
	p.grow(month)
	p.Principal[k] += principal
	p.Interest[k] += interest
	if p.DefaultLoss != nil {
		p.DefaultLoss[k] += loss
	}
	if p.Prepayment != nil {
		p.Prepayment[k] += prepayment
	}
	if p.Recovery != nil {
		p.Recovery[k] += recovery
	}
	for m, s := range [balanceMeasures][]float64{p.ParBalance, p.BookBalance, p.MarketBalance} {
		if !math.IsNaN(bal[m]) {
			s[k] = bal[m]
		}
	}
	x.HasDefaultLoss = x.HasDefaultLoss || loss != 0
	return nil
}

// lineErrs collects a legacy file's bad rows, for the error it fails with:
// one "line N: reason" each, in the order of the file.
type lineErrs []lineErr

type lineErr struct {
	line   int
	reason string
}

func (e *lineErrs) add(r layout.Rejection) { *e = append(*e, lineErr{r.Line, r.Reason}) }

func (e lineErrs) err() error {
	errs := make([]error, len(e))
	for i, l := range e {
		errs[i] = fmt.Errorf("line %d: %s", l.line, l.reason)
	}
	return errors.Join(errs...)
}
