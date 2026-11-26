package financials

import (
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/projection"
)

// layoutExcluded are the Year fields no statement row reads, with why.
var layoutExcluded = map[string]string{
	"NetPremiums": "a subtotal recomputed from its parts (net_premiums)",
	"NetBenefits": "a subtotal recomputed from its parts (net_benefits)",
	"Assets":      "total assets, recomputed from the asset rows (total_assets); invested reads it less the loan asset",
	"GrossReserves": "the gross reserve is read as the reserves carried plus the reserve credit and the loan offset (gross_res): the same but under " +
		"policy_loans: asset on a reserve that values the loan flows, where GrossReserves leaves out the loan balance the reserves carried add back",
	"Liabilities": "total liabilities, recomputed from their rows (total_liab)",
	"NetIncome":   "net income, recomputed from its rows (net_income)",
}

// Every float64 field of Year is read by some row of the formal statements,
// or excluded with a reason: a new field fails until it is placed.
func TestLayoutCoversYear(t *testing.T) {
	rows := append(IncomeStatementRows(), BalanceSheetRows()...)
	typ := reflect.TypeOf(Year{})
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.Type.Kind() != reflect.Float64 {
			continue
		}
		var y Year
		reflect.ValueOf(&y).Elem().Field(i).SetFloat(1)
		var readers []string
		for _, r := range rows {
			if r.Value != nil && r.Value(y) != 0 {
				readers = append(readers, r.Key)
			}
		}
		why, excluded := layoutExcluded[f.Name]
		switch {
		case len(readers) == 0 && !excluded:
			t.Errorf("Year.%s is read by no statement row (financials/layout.go): place it, or add it to layoutExcluded with why", f.Name)
		case len(readers) > 0 && excluded && f.Name != "Assets":
			t.Errorf("Year.%s is excluded (%s) but rows %v read it", f.Name, why, readers)
		}
	}
	for name := range layoutExcluded {
		if _, ok := typ.FieldByName(name); !ok {
			t.Errorf("layoutExcluded names Year.%s, which is gone", name)
		}
	}
}

// Keys are unique, every Sum key names a row, and rows with amounts have a
// Value.
func TestLayoutRowsWellFormed(t *testing.T) {
	for name, rows := range map[string][]Row{"income": IncomeStatementRows(), "balance": BalanceSheetRows()} {
		keys := map[string]bool{}
		for _, r := range rows {
			if keys[r.Key] {
				t.Errorf("%s: key %s twice", name, r.Key)
			}
			keys[r.Key] = true
		}
		for _, r := range rows {
			switch r.Kind {
			case Item, Memo:
				if r.Value == nil {
					t.Errorf("%s: %s has no Value", name, r.Key)
				}
			case Subtotal, Total:
				if len(r.Sum) == 0 {
					t.Errorf("%s: %s adds nothing", name, r.Key)
				}
				for _, k := range r.Sum {
					if k[0] == '-' {
						k = k[1:]
					}
					if !keys[k] {
						t.Errorf("%s: %s adds %s, which is no row", name, r.Key, k)
					}
				}
			}
		}
	}
}

// statement is a statement of n months from February 2026 with every
// line at 0, for the layout tests to fill in.
func statement(n int) *Statement {
	s := &Statement{Group: projection.TotalGroup}
	v := reflect.ValueOf(s).Elem()
	for i := 0; i < v.NumField(); i++ {
		if f := v.Field(i); f.Type() == reflect.TypeOf([]float64(nil)) {
			f.Set(reflect.ValueOf(make([]float64, n)))
		}
	}
	for t := 0; t < n; t++ {
		s.PeriodStart = append(s.PeriodStart, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC).AddDate(0, t, 0))
	}
	return s
}

func keysOf(lines []Line) []string {
	var out []string
	for _, l := range lines {
		out = append(out, l.Key)
	}
	return out
}

func lineOf(lines []Line, key string) *Line {
	for i := range lines {
		if lines[i].Key == key {
			return &lines[i]
		}
	}
	return nil
}

func columns(s *Statement) []Column {
	var cols []Column
	for _, y := range s.Annual() {
		cols = append(cols, Column{Year: y})
	}
	return cols
}

// A line nil in every period drops, unless KeepNil: gross premiums stay on
// a single premium line with no premium after year 1, and with no premium
// at all; a modco adjustment of 0 drops though the group is reinsured; a
// subtotal whose rows all drop drops too.
func TestNilLines(t *testing.T) {
	s := statement(24)
	s.Reinsured = true
	s.Premiums[0] = 1000
	s.CededPremiums[0] = 400
	s.PreTaxIncome[0] = 600
	lines := Present(IncomeStatementRows(), s, columns(s))
	keys := keysOf(lines)
	for _, k := range []string{"gross_premiums", "ceded_premiums", "net_premiums", "nii", "incr_res", "pretax"} {
		if !slices.Contains(keys, k) {
			t.Errorf("%s is left out: %v", k, keys)
		}
	}
	for _, k := range []string{"modco", "yrt_premiums", "allowances", "death", "recoveries", "net_benefits", "dividends"} {
		if slices.Contains(keys, k) {
			t.Errorf("%s is shown, nil in every period: %v", k, keys)
		}
	}
	if gp := lineOf(lines, "gross_premiums"); gp.Amounts[1] != 0 || gp.Label != "Premiums and annuity considerations, gross" {
		t.Errorf("gross premiums %v, %q", gp.Amounts, gp.Label)
	}
	// total benefits and expenses: only the increase in reserves is left.
	if tb := lineOf(lines, "total_ben"); len(tb.Terms) != 1 || lines[tb.Terms[0].Line].Key != "incr_res" {
		t.Errorf("total benefits add %v", tb.Terms)
	}
	// Not reinsured, no premiums at all: gross premiums stay, plainly named.
	s = statement(24)
	lines = Present(IncomeStatementRows(), s, columns(s))
	if gp := lineOf(lines, "gross_premiums"); gp == nil || gp.Label != "Premiums and annuity considerations" {
		t.Errorf("gross premiums with no premium: %+v", gp)
	}
	if lineOf(lines, "net_premiums") != nil {
		t.Error("net premiums shown, not reinsured")
	}
	// A subtotal whose rows all drop drops too.
	rows := []Row{
		{Key: "a", Kind: Item, Value: func(Year) float64 { return 0 }},
		{Key: "sub", Kind: Subtotal, Sum: []string{"a"}},
		{Key: "b", Kind: Item, Value: func(Year) float64 { return 1 }},
		{Key: "total", Kind: Total, Sum: []string{"sub", "a", "b"}},
	}
	lines = Present(rows, s, columns(s))
	if got := keysOf(lines); !slices.Equal(got, []string{"b", "total"}) {
		t.Errorf("rows shown %v, want [b total]", got)
	}
}

// With participating business, policyholder dividends sit below the gain
// before dividends and pre-tax income is the gain less them; net premiums
// and benefits stand in place of their parts in the totals.
func TestParDividendsBelowGain(t *testing.T) {
	s := statement(12)
	s.Par, s.Reinsured = true, true
	s.Premiums[0], s.CededPremiums[0], s.DeathBenefits[0], s.CededDeathBenefits[0] = 1000, 100, 300, 50
	s.PolicyholderDividends[0], s.TerminalDividends[0] = 80, 5
	s.PreTaxIncome[0] = 1000 - 100 - (300 - 50) - 80
	lines := Present(IncomeStatementRows(), s, columns(s))
	keys := keysOf(lines)
	gain, div, pretax, total := slices.Index(keys, "gain_pre_div"), slices.Index(keys, "dividends"), slices.Index(keys, "pretax"), slices.Index(keys, "total_ben")
	if !(total < gain && gain < div && div < pretax) {
		t.Fatalf("order %v: want total_ben, gain_pre_div, dividends, pretax", keys)
	}
	if got := lineOf(lines, "pretax").Amounts[0]; math.Abs(got-s.PreTaxIncome[0]) > 1e-9 {
		t.Errorf("pretax %v, want %v", got, s.PreTaxIncome[0])
	}
	if got := lineOf(lines, "gain_pre_div").Amounts[0]; got != 1000-100-250 {
		t.Errorf("gain before dividends %v", got)
	}
	var terms []string
	for _, tm := range lineOf(lines, "pretax").Terms {
		terms = append(terms, lines[tm.Line].Key)
	}
	if !slices.Equal(terms, []string{"gain_pre_div", "dividends"}) {
		t.Errorf("pretax adds %v", terms)
	}
	terms = nil
	for _, tm := range lineOf(lines, "total_rev").Terms {
		terms = append(terms, lines[tm.Line].Key)
	}
	if !slices.Equal(terms, []string{"net_premiums", "nii"}) {
		t.Errorf("total revenues add %v, want net premiums in place of their parts", terms)
	}
	if lineOf(lines, "memo_terminal") == nil {
		t.Error("no terminal dividend memo")
	}
}

// The balance sheet's opening column reads the Opening fields; the changes
// in capital and surplus are blank there and roll the surplus forward by
// pre-tax income each year; the asset lines with a portfolio add up to the
// assets, borrowings being a liability.
func TestBalanceSheetColumns(t *testing.T) {
	s := statement(14)
	s.OpeningAssets, s.OpeningReserves, s.OpeningGrossReserves, s.OpeningSurplus = 110, 100, 100, 10
	for t := range 14 {
		s.Reserves[t], s.GrossReserves[t] = 100+float64(t), 100+float64(t)
		s.PreTaxIncome[t] = 1
		s.Surplus[t] = 10 + float64(t+1)
		s.Assets[t] = s.Reserves[t] + s.Surplus[t]
	}
	cols := append([]Column{{Year: s.OpeningYear(), Opening: true}}, columns(s)...)
	lines := Present(BalanceSheetRows(), s, cols)
	for _, k := range []string{"cs_begin", "cs_gain", "cs_end"} {
		if l := lineOf(lines, k); !math.IsNaN(l.Amounts[0]) {
			t.Errorf("%s opening column %v, want blank", k, l.Amounts[0])
		}
	}
	end := lineOf(lines, "cs_end")
	for c, col := range cols[1:] {
		if got := end.Amounts[c+1]; math.Abs(got-col.Year.Surplus) > 1e-9 {
			t.Errorf("%d: capital and surplus rolls to %v, want %v", col.Year.Year, got, col.Year.Surplus)
		}
	}
	ta, tl := lineOf(lines, "total_assets"), lineOf(lines, "total_lcs")
	for c := range cols {
		if math.Abs(ta.Amounts[c]-tl.Amounts[c]) > 1e-9 {
			t.Errorf("column %d: total assets %v, liabilities, capital and surplus %v", c, ta.Amounts[c], tl.Amounts[c])
		}
	}
	if ta.Amounts[0] != 110 {
		t.Errorf("opening total assets %v, want 110", ta.Amounts[0])
	}
	// With a portfolio: bonds, accrued interest and cash, borrowings a
	// liability.
	s.Portfolio = &assets.Result{OpeningCash: -5, OpeningBookValue: 112, OpeningAccruedInterest: 3, OpeningMarketValue: 120}
	s.OpeningAssets = 110
	lines = Present(BalanceSheetRows(), s, []Column{{Year: s.OpeningYear(), Opening: true}})
	keys := keysOf(lines)
	for _, k := range []string{"bonds", "accrued", "borrowed", "memo_mv"} {
		if !slices.Contains(keys, k) {
			t.Errorf("no %s with a portfolio: %v", k, keys)
		}
	}
	if slices.Contains(keys, "invested") || slices.Contains(keys, "cash") {
		t.Errorf("invested or nil cash shown with a portfolio: %v", keys)
	}
	if ta, tl := lineOf(lines, "total_assets").Amounts[0], lineOf(lines, "total_lcs").Amounts[0]; ta != 115 || tl != 115 {
		t.Errorf("total assets %v, liabilities, capital and surplus %v, want 115", ta, tl)
	}
}
