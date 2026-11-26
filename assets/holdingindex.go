package assets

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Holding indexes (TB1b): a table on a class key may step along what a
// holding's life passes through (assumptions.HoldingIndexes): its loan age,
// years to maturity, time held, the projection year or the calendar year.
// Which keys take one is declared once, on the loader's field (its indexes
// tag, assumptions.FieldIndexes: investment_expense, defaults.rate,
// prepayment.cpr; ClassKeyIndexes), and which class types offer which here
// (ClassIndexes); the loader refuses anything else. A key with an index
// resolves, for each holding, to its table row's schedule
// (assumptions.IndexSchedule), read each month on the holding's own clock
// (holdingClock); a key with none keeps the one number it always had.

// ClassKeyIndexes are the class file's keys a table may index, by dotted
// key, with the indexes each declares (its indexes tag): the per-holding
// rates read over a holding's life. Every other holding rule
// (calls.threshold, the extension keys, sale_priority) is read once per
// holding.
func ClassKeyIndexes() map[string][]string {
	out := map[string][]string{}
	var walk func(t reflect.Type, prefix string)
	walk = func(t reflect.Type, prefix string) {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || strings.HasPrefix(t.Name(), "HoldingRules[") {
			return
		}
		for i := range t.NumField() {
			sf := t.Field(i)
			name, _, _ := strings.Cut(sf.Tag.Get("yaml"), ",")
			if !sf.IsExported() || name == "" || name == "-" {
				continue
			}
			if ix := assumptions.FieldIndexes(sf); ix != nil {
				out[prefix+name] = ix
				continue
			}
			walk(sf.Type, prefix+name+".")
		}
	}
	walk(reflect.TypeFor[classKeys](), "")
	return out
}

// ClassIndexes are the common indexes on the holdings side. Where a
// holding has no origination or maturity date, the corresponding axis is zero.
func ClassIndexes(string) []string { return slices.Clone(assumptions.HoldingIndexes) }

// KeyIndexes are the holding indexes class key key offers on class type
// typ: what the key declares (ClassKeyIndexes) that the type offers
// (ClassIndexes); none for a key read once per holding.
func KeyIndexes(key, typ string) []string {
	var out []string
	for _, i := range ClassKeyIndexes()[key] {
		if slices.Contains(ClassIndexes(typ), i) {
			out = append(out, i)
		}
	}
	return out
}

// checkIndex is an error when the rules' table steps along an index the
// key does not offer on class type typ (named for messages as what).
func checkIndex[T any](r *assumptions.HoldingRules[T], key, typ, what string) error {
	for _, i := range r.Indexes() {
		if !slices.Contains(KeyIndexes(key, typ), i) {
			return fmt.Errorf("%s: %s steps along %s, which %s does not offer (it offers %s)", key, r.Table(), i, what, strings.Join(KeyIndexes(key, typ), ", "))
		}
	}
	return nil
}

// checkIndexes checks each indexed table of the class's keys against its
// type typ.
func (a *ClassAssumptions) checkIndexes(typ string) error {
	what := "a class of type " + typ
	return errors.Join(checkIndex(&a.expense, "investment_expense", typ, what), checkIndex(&a.rate, "defaults.rate", typ, what), checkIndex(&a.cpr, "prepayment.cpr", typ, what))
}

// holdingClock is what a holding's indexes are measured from: the
// valuation date, its origination (a mortgage loan's; zero for none), its
// maturity and the date it was bought.
type holdingClock struct {
	val, origin, maturity, bought time.Time
}

// clock is the bond's clock at valuation date val: bought on its
// purchase_date (blank: the valuation date), or in the projection month a
// strategy bought it.
func (b *Bond) clock(val time.Time) holdingClock {
	k := holdingClock{val: val, maturity: b.Maturity, bought: val}
	if b.Mortgage != nil {
		k.origin = b.Mortgage.Origination
	}
	switch {
	case b.purchased > 0:
		k.bought = addMonths(val, b.purchased)
	case b.bought != 0:
		k.bought = b.PurchaseDate()
	}
	return k
}

// PurchaseDate is the holding's purchase_date, zero when blank (the
// valuation date).
func (b *Bond) PurchaseDate() time.Time {
	days := int64(b.bought)
	switch {
	case days == 0:
		return time.Time{}
	case days > 0:
		days-- // 0 is blank: a date from 1970-01-01 is kept plus 1
	}
	return time.Unix(days*86400, 0).UTC()
}

// setPurchaseDate sets purchase_date (zero: blank) as whole days since
// 1970-01-01, plus 1 from that day on, so that 0 is blank.
func (b *Bond) setPurchaseDate(d time.Time) {
	b.bought = 0
	if d.IsZero() {
		return
	}
	days := d.Unix() / 86400
	if d.Unix() < 0 && d.Unix()%86400 != 0 {
		days-- // floor, before 1970
	}
	if days >= 0 {
		days++
	}
	b.bought = int32(days)
}

// at is index's value on date d: whole years since origination or
// purchase (yearSince, a loan year less 1), months to maturity over 12 (0
// at and after it), the projection year, or the calendar year.
func (k holdingClock) at(index string, d time.Time) float64 {
	switch index {
	case assumptions.IndexLoanAge:
		if k.origin.IsZero() {
			return 0
		}
		return float64(yearSince(k.origin, d) - 1)
	case assumptions.IndexYearsToMaturity:
		if !d.Before(k.maturity) {
			return 0
		}
		return float64(monthOf(d, k.maturity)) / 12
	case assumptions.IndexTenor:
		if !d.Before(k.maturity) {
			return 0
		}
		return float64(monthOf(d, k.maturity))
	case assumptions.IndexTimeHeld:
		return float64(yearSince(k.bought, d) - 1)
	case assumptions.IndexProjectionYear:
		return float64((monthOf(k.val, d)-1)/12 + 1)
	}
	return float64(d.Year()) // calendar year
}

func (k holdingClock) scheduleValue(s *assumptions.IndexSchedule, d time.Time) float64 {
	x := k.at(s.Index, d)
	if s.SecondIndex == "" {
		return s.Value(x)
	}
	return s.ValueAt(x, k.at(s.SecondIndex, d))
}

// scheduleAt is a schedule's value for bond b in projection month month
// (its end date).
func (c *Config) scheduleAt(s *assumptions.IndexSchedule, b *Bond, month int) float64 {
	return b.clock(c.ValuationDate).scheduleValue(s, addMonths(c.ValuationDate, month))
}

// expenseAt is a bond's annual investment expense rate in projection
// month month: its table's value on its clock when indexed, else its one
// rate (expenseRate).
func (c *Config) expenseAt(b *Bond, month int) float64 {
	if b.assumed != nil && b.assumed.expenseAt != nil {
		return c.scheduleAt(b.assumed.expenseAt, b, month)
	}
	return c.expenseRate(b)
}

// rateIndexed reports a bond whose default rate steps along an index: its
// portfolio's table, where the holding gives no default_rate of its own.
func (b *Bond) rateIndexed() bool {
	return !b.HasDefault && b.assumed != nil && b.assumed.rateAt != nil
}

// annualDefaultAt is a bond's annual default rate in projection month
// month: its table's value on its clock when indexed, else annualDefault.
func (c *Config) annualDefaultAt(b *Bond, month int) float64 {
	if b.rateIndexed() {
		return c.scheduleAt(b.assumed.rateAt, b, month)
	}
	return c.annualDefault(b)
}

// defaultsVary reports a bond whose monthly default rate changes month by
// month: scalars by projection year, a default rate table with an index,
// or default cost tables by rating and projection year (costsOf). Its
// survival is then the product of each month's (scaledDefault).
func (c *Config) defaultsVary(b *Bond) bool {
	return c.defaultScalars(b) != nil || b.rateIndexed() || c.costsOf(b) != nil
}

// cprIn is a loan's annual CPR at date d: its table's value on its clock
// when indexed (cprAt), else its CPR in d's loan year.
func (m *MortgageTerms) cprIn(d time.Time) float64 {
	if m.cprAt != nil {
		return m.cprClock.scheduleValue(m.cprAt, d)
	}
	return m.CPR.At(m.loanYear(d))
}

// anyAbove0 reports whether a schedule gives a value above 0.
func anyAbove0(s *assumptions.IndexSchedule) bool {
	return slices.ContainsFunc(s.Values, func(v float64) bool { return v > 0 })
}

// scheduleList is a schedule's values as a list (a loan's CPR when its
// table is indexed: only whether some value is above 0 is read from it).
func scheduleList(s *assumptions.IndexSchedule) assumptions.YearList {
	return assumptions.YearList(slices.Clone(s.Values))
}
