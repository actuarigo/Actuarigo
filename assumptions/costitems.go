package assumptions

// Expenses and commissions as lists of named items (EC1). Each block of
// the liability assumptions file holds a list of items, each with a base
// (what it is charged on) and a rate:
//
//	expenses:
//	  items:
//	    - name: Administration
//	      counts_as: maintenance        # maintenance (blank) | acquisition
//	      charged_on: per_policy        # per_policy (blank); the bases below
//	      rate: 75                      # or rate_by_policy_year: [...]
//	      inflation: 0.02               # blank: none
//	      from_policy_year: 1           # blank: from issue (maintenance items only)
//	      to_policy_year: 10            # blank: for life (maintenance items only)
//	  premium_tax: 0.02
//	  scale: 1                          # multiplies every expense item; blank: 1
//	commissions:
//	  items:
//	    - name: First-year commission
//	      charged_on: premium           # premium (blank); the bases below
//	      rate: 0.07
//	      to_policy_year: 1
//	      heaped: yes                   # yes | no; blank: heaped in policy year 1, renewal after
//	      charged_back: no              # yes (blank) | no
//	  chargebacks: {...}
//
// The bases, on either list: per_policy, per_1000_face, premium,
// premium_up_to_target, premium_excess_of_target, premiums_paid_to_date,
// account_value, indexed_account_value, fixed_account_value.
//
// rate and inflation are numbers (a value, an in-force read, a table, a
// varies-by rule list), rate_by_policy_year a list by policy year from the
// item's From year, the last value repeating to its To year; an item is 0
// outside From to To. Inflation grows any item's amount, on any base. The two rate keys are never both given. The from and
// to years are whole numbers, read per policy as a list item's numbers
// are (DecodeItem, ItemPolicy). Bases charged at a share of premium or of
// account value are annual on account value (charged monthly).
//
// An acquisition item is charged at issue on per policy and per 1,000 of
// face (a policy issued in the projection, its issue month) and in policy
// year 1 on every other base: From and To do not apply to it.
//
// A commission item's amounts are heaped (policy year 1, blank) or renewal
// (later years, blank) unless heaped says yes (every amount heaped) or no
// (every amount renewal); charged_back no keeps it out of the chargebacks'
// base. Each item has its own output column (Column): expense_ or
// commission_ and its name, lowercased, each run of other characters one
// underscore; two items of a list whose columns collide are a load error.
//
// Which bases a product takes is the feature table's (projection/
// products.go); the engine's formulas are in projection/expenses.go.

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// CostBase is what an expense or commission item is charged on.
type CostBase string

// The bases.
const (
	OnPerPolicy             CostBase = "per_policy"
	OnPer1000Face           CostBase = "per_1000_face"
	OnPremium               CostBase = "premium"
	OnAccountValue          CostBase = "account_value"
	OnPremiumUpToTarget     CostBase = "premium_up_to_target"
	OnPremiumExcessOfTarget CostBase = "premium_excess_of_target"
	OnPremiumsPaidToDate    CostBase = "premiums_paid_to_date"
	OnIndexedAccountValue   CostBase = "indexed_account_value"
	OnFixedAccountValue     CostBase = "fixed_account_value"
)

// ExpenseBases and CommissionBases are the bases each list's items may
// name, in the order a page offers them (the feature table says which a
// product takes): the overview's base table's order, the same on both
// lists. Nothing reads a default from the order: a blank base is the
// list's blank (expenseList, commissionList), and a page's new item
// starts on it (BlankBase).
var (
	ExpenseBases = []CostBase{OnPerPolicy, OnPer1000Face, OnPremium, OnPremiumUpToTarget, OnPremiumExcessOfTarget,
		OnPremiumsPaidToDate, OnAccountValue, OnIndexedAccountValue, OnFixedAccountValue}
	CommissionBases = []CostBase{OnPerPolicy, OnPer1000Face, OnPremium, OnPremiumUpToTarget, OnPremiumExcessOfTarget,
		OnPremiumsPaidToDate, OnAccountValue, OnIndexedAccountValue, OnFixedAccountValue}
)

// BlankBase is the base an item on the list (expenses or commissions)
// is charged on when its charged_on is blank: per policy on an expense,
// premium on a commission.
func BlankBase(list string) CostBase {
	if list == commissionList.key {
		return commissionList.blank
	}
	return expenseList.blank
}

// Heaped is whether a commission item's amounts are heaped or renewal.
type Heaped int

// The heaped settings: inferred (blank: heaped in policy year 1, renewal
// after), every amount heaped (yes), every amount renewal (no).
const (
	HeapedInferred Heaped = iota
	HeapedYes
	HeapedNo
)

// In reports whether an amount in a 1-based policy year is heaped.
func (h Heaped) In(policyYear int) bool {
	switch h {
	case HeapedYes:
		return true
	case HeapedNo:
		return false
	}
	return policyYear <= 1
}

// Counts as: what an expense item is.
const (
	CountsMaintenance = "maintenance"
	CountsAcquisition = "acquisition"
)

// CostItem is one expense or commission item of a basis.
type CostItem struct {
	// Key is the item's place in the file, expenses.items[2], for messages.
	Key  string
	Name string
	// Acquisition: an expense item that counts as acquisition.
	Acquisition bool
	On          CostBase
	// Rate, or ByYear when HasByYear (a list by policy year from From).
	Rate      Varying[float64]
	ByYear    Varying[[]float64]
	HasByYear bool
	// Inflation is the annual effective inflation of the item's amount
	// (per policy and per 1,000 of face items); zero Varying: none.
	Inflation Varying[float64]
	// From is the first policy year the item is charged (1: from issue),
	// To the last (0: for life).
	From, To int
	// Heaped and NoChargeback are a commission item's options: heaped or
	// renewal (blank: inferred), and kept out of the chargebacks' base.
	Heaped       Heaped
	NoChargeback bool
	// Column is the item's output column (columnName).
	Column string
	// PerPolicy builds the item for a policy whose from or to year is read
	// per policy; nil when neither is.
	PerPolicy *ItemPolicy[*CostItem]
}

// PolicyCostItem is an item resolved for one policy.
type PolicyCostItem struct {
	Name        string
	Acquisition bool
	On          CostBase
	Rate        float64
	ByYear      RepeatingVector // when HasByYear: element 0 is policy year From
	HasByYear   bool
	Inflation   float64 // annual effective; 0: none
	From, To    int     // To 0: for life
	// Heaped and NoChargeback: a commission item's (CostItem's).
	Heaped       Heaped
	NoChargeback bool
}

// At is the item's rate in a 1-based policy year: 0 outside From to To.
func (it *PolicyCostItem) At(policyYear int) float64 {
	if policyYear < it.From || it.To > 0 && policyYear > it.To {
		return 0
	}
	if it.HasByYear {
		return it.ByYear.At(policyYear - it.From + 1)
	}
	return it.Rate
}

// expenseItemFile is one expenses.items entry.
type expenseItemFile struct {
	Name      *string             `yaml:"name"`
	CountsAs  *string             `yaml:"counts_as"`
	ChargedOn *string             `yaml:"charged_on"`
	Rate      *Varying[float64]   `yaml:"rate" blank:"0" blankclass:"feature" meaning:"charged_on,counts_as"`
	ByYear    *Varying[[]float64] `yaml:"rate_by_policy_year" blank:"0" blankclass:"feature" meaning:"charged_on,counts_as,from_policy_year"`
	Inflation *Varying[float64]   `yaml:"inflation" blank:"0" blankclass:"additive"`
	From      *int                `yaml:"from_policy_year" blank:"1" blankclass:"feature" blankhelp:"from issue"`
	To        *int                `yaml:"to_policy_year" blank:"for life" blankclass:"feature"`
	// Reads are the item's whole numbers given per policy (items.go).
	Reads ItemReads `yaml:"-"`
	// heaped and chargedBack are a commission item's (asExpense).
	heaped, chargedBack *string
	// fromCommission reads a policy's item from the commission item this
	// one was made from (asExpense): its Reads' places are the commission
	// item's fields, so a policy's values are set in it (readFor). nil for
	// an expense item.
	fromCommission func(ItemReads, Policy) (expenseItemFile, error)
}

// expenseItemPlain is expenseItemFile with no decoder of its own, for
// DecodeItem.
type expenseItemPlain expenseItemFile

// UnmarshalYAML reads an expense item, its numbers per policy where the
// file gives them so (items.go).
func (f *expenseItemFile) UnmarshalYAML(unmarshal func(any) error) error {
	var p expenseItemPlain
	reads, err := DecodeItem(unmarshal, &p)
	*f = expenseItemFile(p)
	f.Reads = reads
	return err
}

// commissionItemFile is one commissions.items entry: an expense item's
// keys but counts_as.
type commissionItemFile struct {
	Name      *string             `yaml:"name"`
	ChargedOn *string             `yaml:"charged_on"`
	Rate      *Varying[float64]   `yaml:"rate" blank:"0" blankclass:"feature" meaning:"charged_on"`
	ByYear    *Varying[[]float64] `yaml:"rate_by_policy_year" blank:"0" blankclass:"feature" meaning:"charged_on,from_policy_year"`
	Inflation *Varying[float64]   `yaml:"inflation" blank:"0" blankclass:"additive"`
	From      *int                `yaml:"from_policy_year" blank:"1" blankclass:"feature" blankhelp:"from issue"`
	To        *int                `yaml:"to_policy_year" blank:"for life" blankclass:"feature"`
	// Heaped: yes (every amount heaped), no (every amount renewal); blank:
	// heaped in policy year 1, renewal after. ChargedBack: no keeps the
	// item out of the chargebacks' base; blank: yes.
	Heaped      *string   `yaml:"heaped" blank:"heaped in policy year 1, renewal after" blankclass:"feature"`
	ChargedBack *string   `yaml:"charged_back" blank:"yes" blankclass:"feature"`
	Reads       ItemReads `yaml:"-"`
}

type commissionItemPlain commissionItemFile

// UnmarshalYAML reads a commission item (expenseItemFile.UnmarshalYAML).
func (f *commissionItemFile) UnmarshalYAML(unmarshal func(any) error) error {
	var p commissionItemPlain
	reads, err := DecodeItem(unmarshal, &p)
	*f = commissionItemFile(p)
	f.Reads = reads
	return err
}

func (f commissionItemFile) asExpense() expenseItemFile {
	return expenseItemFile{Name: f.Name, ChargedOn: f.ChargedOn, Rate: f.Rate, ByYear: f.ByYear, Inflation: f.Inflation, From: f.From, To: f.To, Reads: f.Reads,
		heaped: f.Heaped, chargedBack: f.ChargedBack, fromCommission: func(reads ItemReads, p Policy) (expenseItemFile, error) {
			c, err := ReadItem(f, reads, p)
			if err != nil {
				return expenseItemFile{}, err
			}
			return c.asExpense(), nil
		}}
}

// readFor is the item with its numbers read per policy set from p
// (ReadItem), in the file struct its Reads were decoded from: a
// commission item's own fields, never the expense item's of the same
// place (a commission has no counts_as, so its from and to years sit one
// field earlier).
func (f expenseItemFile) readFor(reads ItemReads, p Policy) (expenseItemFile, error) {
	if f.fromCommission != nil {
		return f.fromCommission(reads, p)
	}
	return ReadItem(f, reads, p)
}

// costList is which list an item is in.
type costList struct {
	key    string // expenses, commissions
	word   string // Expense, Commission: a blank name is the word and the item's place
	column string // the items' output columns' prefix
	bases  []CostBase
	blank  CostBase
}

var (
	expenseList    = costList{key: "expenses", word: "Expense", column: "expense_", bases: ExpenseBases, blank: OnPerPolicy}
	commissionList = costList{key: "commissions", word: "Commission", column: "commission_", bases: CommissionBases, blank: OnPremium}
)

// BaseLabel is a base in the pages' words.
func BaseLabel(b CostBase) string {
	switch b {
	case OnPerPolicy:
		return "per policy"
	case OnPer1000Face:
		return "per 1,000 of face"
	case OnPremium:
		return "premium"
	case OnAccountValue:
		return "account value"
	case OnPremiumUpToTarget:
		return "premium up to target"
	case OnPremiumExcessOfTarget:
		return "premium in excess of target"
	case OnPremiumsPaidToDate:
		return "premiums paid to date"
	case OnIndexedAccountValue:
		return "indexed account value"
	case OnFixedAccountValue:
		return "fixed account value"
	}
	return string(b)
}

// columnName is an item's output column (overview P7): prefix and the
// name lowercased, each run of characters other than letters and digits
// one underscore, none at either end ("Home office": expense_home_office).
func columnName(prefix, name string) string {
	var b strings.Builder
	b.WriteString(prefix)
	gap := false
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if gap && b.Len() > len(prefix) {
				b.WriteByte('_')
			}
			gap = false
			b.WriteRune(r)
			continue
		}
		gap = true
	}
	return b.String()
}

// checkColumns refuses two items of a list whose output columns collide,
// naming both.
func checkColumns(l costList, items []CostItem) []error {
	var errs []error
	seen := map[string]int{}
	for i := range items {
		c := items[i].Column
		if j, ok := seen[c]; ok {
			errs = append(errs, fmt.Errorf("%s.items: the %s items %s and %s both write the output column %s: rename one", l.key, strings.ToLower(l.word), items[j].Name, items[i].Name, c))
			continue
		}
		seen[c] = i
	}
	return errs
}

// buildCostItems builds a list's items, each at key[i].
func buildCostItems(l costList, files []expenseItemFile) ([]CostItem, []error) {
	var out []CostItem
	var errs []error
	for i := range files {
		f := files[i]
		key := fmt.Sprintf("%s.items[%d]", l.key, i)
		var it CostItem
		if err := f.build(l, key, i, &it); err != nil {
			errs = append(errs, err)
			continue
		}
		if f.Reads.Any() {
			it.PerPolicy = NewItemPolicy(key, key, f.Reads, func(reads ItemReads, p Policy) (*CostItem, error) {
				ff, err := f.readFor(reads, p)
				if err != nil {
					return nil, err
				}
				own := new(CostItem)
				return own, ff.build(l, key, i, own)
			})
		}
		out = append(out, it)
	}
	if len(errs) == 0 {
		errs = checkColumns(l, out)
	}
	return out, errs
}

// build checks one item at key, the i-th of its list, into it.
func (f expenseItemFile) build(l costList, key string, i int, it *CostItem) error {
	b := &block{key: key}
	*it = CostItem{Key: key, Name: fmt.Sprintf("%s %d", l.word, i+1), On: l.blank, From: 1}
	if f.Name != nil && *f.Name != "" {
		it.Name = *f.Name
	}
	it.Column = columnName(l.column, it.Name)
	if l.key == expenseList.key {
		it.Acquisition = choice(b, f.CountsAs, "counts_as", CountsMaintenance, CountsMaintenance, CountsAcquisition) == CountsAcquisition
	}
	it.On = choice(b, f.ChargedOn, "charged_on", l.blank, l.bases...)
	if f.Rate != nil && f.ByYear != nil {
		b.errorf("%s gives both a rate and a rate by policy year: give one", it.Name)
	}
	if f.Rate != nil {
		refuseOperator(b, l, it.Name, "rate", f.Rate.pending)
	}
	if f.ByYear != nil {
		refuseOperator(b, l, it.Name, "rate by policy year", f.ByYear.pending)
	}
	if f.Inflation != nil {
		refuseOperator(b, l, it.Name, "inflation", f.Inflation.pending)
	}
	if f.ByYear != nil {
		it.HasByYear = true
		it.ByYear = orNone(b, f.ByYear, "rate_by_policy_year", []float64{})
	} else {
		it.Rate = orNone(b, f.Rate, "rate", 0)
	}
	if f.Inflation != nil {
		it.Inflation = orNone(b, f.Inflation, "inflation", 0)
	}
	if l.key == commissionList.key {
		switch choice(b, f.heaped, "heaped", "", "yes", "no") {
		case "yes":
			it.Heaped = HeapedYes
		case "no":
			it.Heaped = HeapedNo
		}
		it.NoChargeback = choice(b, f.chargedBack, "charged_back", "yes", "yes", "no") == "no"
	}
	if !it.Acquisition {
		if f.From != nil {
			it.From = *f.From
		}
		if f.To != nil {
			it.To = *f.To
		}
		switch {
		case it.From < 1:
			b.add(yamlx.Worded(fmt.Sprintf("%s: %s: from policy year %d must be 1 or more", b.key, it.Name, it.From), &yamlx.ValueError{Key: b.at("from_policy_year"), Value: it.From, Rule: "must be 1 or more"}))
		case f.To != nil && it.To < 1:
			b.add(yamlx.Worded(fmt.Sprintf("%s: %s: to policy year %d must be 1 or more", b.key, it.Name, it.To), &yamlx.ValueError{Key: b.at("to_policy_year"), Value: it.To, Rule: "must be 1 or more"}))
		case f.To != nil && it.To < it.From:
			b.errorf("%s: to policy year %d is before from policy year %d", it.Name, it.To, it.From)
		}
	}
	return errors.Join(b.errs...)
}

// refuseOperator refuses an operator ({times: 1.1}) written as an item's
// rate, rate by policy year or inflation: a list is replaced whole, so the
// operator has no base value to change, and applied to the item's blank it
// would silently give 0. Something the program does not understand, so an
// error. An operator kept on a table or in-force read (apply:, as the
// IFRS 17 expense stress writes) is that read's own and is not refused.
func refuseOperator(b *block, l costList, name, what string, p *pendingOps) {
	if p == nil {
		return
	}
	or := ""
	if l.key == expenseList.key && what != "inflation" {
		or = ", or use the expense scale"
	}
	b.errorf("%s: an operator such as %s can't change one item of a list; write the item's own %s%s", name, yamlx.OpsText(p.ops), what, or)
}

// checks are the item's range checks, by base: amounts per policy or per
// 1,000 are not negative, a share of premium is in [0, 2], an annual share
// of account value (all, indexed or fixed) or of premiums paid to date in
// [0, 1]; inflation is above −1.
func (it *CostItem) checks() []error {
	var errs []error
	check := func(key string, x float64) error {
		switch it.On {
		case OnPerPolicy, OnPer1000Face:
			return yamlx.NonNegative(key, x)
		case OnAccountValue, OnIndexedAccountValue, OnFixedAccountValue, OnPremiumsPaidToDate:
			return yamlx.Within(key, x, 0, 1)
		}
		return yamlx.Hint(yamlx.Within(key, x, 0, 2), "use a decimal: 0.9 = 90%")
	}
	if it.HasByYear {
		errs = append(errs, Check(&it.ByYear, it.Key+".rate_by_policy_year", func(k string, xs []float64) error {
			for i, x := range xs { // the first bad one, at key[i]
				if err := check(fmt.Sprintf("%s[%d]", k, i), x); err != nil {
					return err
				}
			}
			return nil
		})...)
	} else {
		errs = append(errs, Check(&it.Rate, it.Key+".rate", check)...)
	}
	return append(errs, Check(&it.Inflation, it.Key+".inflation", yamlx.AboveMinusOne)...)
}

// flat reports whether the item is the same for every policy.
func (it *CostItem) flat() bool {
	flat := func(set, isFlat bool) bool { return !set || isFlat }
	return it.PerPolicy == nil && flat(it.Rate.IsSet(), it.Rate.IsFlat()) && flat(it.ByYear.IsSet(), it.ByYear.IsFlat()) &&
		flat(it.Inflation.IsSet(), it.Inflation.IsFlat())
}

// For is the item resolved for p.
func (it *CostItem) For(p Policy) (PolicyCostItem, error) {
	src := it
	if it.PerPolicy != nil {
		own, err := it.PerPolicy.For(p)
		if err != nil {
			return PolicyCostItem{}, err
		}
		src = own
	}
	out := PolicyCostItem{Name: src.Name, Acquisition: src.Acquisition, On: src.On, HasByYear: src.HasByYear, From: src.From, To: src.To,
		Heaped: src.Heaped, NoChargeback: src.NoChargeback}
	var errs [3]error
	if src.HasByYear {
		out.ByYear, errs[0] = src.ByYear.ForFrom(p, (src.From-1)*12)
	} else {
		out.Rate, errs[1] = src.Rate.For(p)
	}
	out.Inflation, errs[2] = src.Inflation.For(p)
	if err := errors.Join(errs[:]...); err != nil {
		return PolicyCostItem{}, err
	}
	return out, nil
}

// costItemsFor resolves a list's items for p.
func costItemsFor(items []CostItem, p Policy) ([]PolicyCostItem, error) {
	if len(items) == 0 {
		return nil, nil
	}
	out := make([]PolicyCostItem, len(items))
	for i := range items {
		var err error
		if out[i], err = items[i].For(p); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// costFlat holds a basis' items resolved once when every item is the same
// for every policy: each policy shares them.
type costFlat struct {
	expense, commission []PolicyCostItem
}

// setCostFlat resolves the items once when every one is flat (nil
// otherwise: each policy resolves its own).
func (b *Basis) setCostFlat() {
	b.costFlat = nil
	for _, l := range [][]CostItem{b.ExpenseItems, b.CommissionItems} {
		for i := range l {
			if !l[i].flat() {
				return
			}
		}
	}
	exp, err1 := costItemsFor(b.ExpenseItems, Policy{})
	comm, err2 := costItemsFor(b.CommissionItems, Policy{})
	if errors.Join(err1, err2) != nil {
		return
	}
	b.costFlat = &costFlat{expense: exp, commission: comm}
}

// SetCostItems replaces the basis' expense and commission items (a basis
// built or changed in code) and resolves them again.
func (b *Basis) SetCostItems(expense, commission []CostItem) {
	b.ExpenseItems, b.CommissionItems = expense, commission
	b.setCostFlat()
}

// costItemsFor resolves the basis' items for p (the shared ones when every
// item is flat).
func (b *Basis) costItemsFor(p Policy) (exp, comm []PolicyCostItem, err error) {
	if f := b.costFlat; f != nil {
		return f.expense, f.commission, nil
	}
	if exp, err = costItemsFor(b.ExpenseItems, p); err != nil {
		return nil, nil, err
	}
	comm, err = costItemsFor(b.CommissionItems, p)
	return exp, comm, err
}

// CostColumns are the output columns of the basis' expense and commission
// items, in list order (an item built in code without one is named by its
// name, columnName).
func (b *Basis) CostColumns() (expense, commission []string) {
	cols := func(l costList, items []CostItem) []string {
		out := make([]string, len(items))
		for i := range items {
			if out[i] = items[i].Column; out[i] == "" {
				out[i] = columnName(l.column, items[i].Name)
			}
		}
		return out
	}
	return cols(expenseList, b.ExpenseItems), cols(commissionList, b.CommissionItems)
}

// ExpenseInflationRate is the line's expense inflation: the first value of
// the first expense item with inflation (0 for none), the engine's shared
// index.
func (b *Basis) ExpenseInflationRate() float64 {
	for i := range b.ExpenseItems {
		if xs := b.ExpenseItems[i].Inflation.Values(); len(xs) > 0 {
			return xs[0]
		}
	}
	return 0
}

// CommissionRate returns the commission as a share of premium in a 1-based
// policy year: the items on premium in that year.
func (pb PolicyBasis) CommissionRate(policyYear int) float64 {
	return SumAt(pb.CommissionItems, OnPremium, policyYear)
}

// CommissionRateAV returns the commission as an annual share of the account
// value in a 1-based policy year.
func (pb PolicyBasis) CommissionRateAV(policyYear int) float64 {
	return SumAt(pb.CommissionItems, OnAccountValue, policyYear)
}

// SumAt is the rates of the items on base in a 1-based policy year, added
// in list order from 0.
func SumAt(items []PolicyCostItem, base CostBase, policyYear int) float64 {
	s := 0.0
	for i := range items {
		if items[i].On == base {
			s += items[i].At(policyYear)
		}
	}
	return s
}
