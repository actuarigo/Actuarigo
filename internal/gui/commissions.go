package gui

// The Commissions and Expenses pages (SPEC_V5; UI01_4d; EC2b): each list's
// items as rows, a sub-page each (commissionsSection, expensesSection,
// drawn by web/costitems.js). Each page ends in its read-back, a Block
// describer on the page's key (describeCommissions, describeExpenses), and
// each item has its row's line, a commission its tag, and its sub-page's
// read-back (describeCostItem), from the page's values, read the way the
// file holds them: through the strict decoder (finite numbers), and the
// chargebacks through their loader (assumptions.ReadChargebacks). Every
// share is a percentage, every period a policy year.

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// The blocks' read-back keys.
const (
	commissionsKey = "commissions"
	expensesKey    = "expenses"
)

// commissionsSection is Commissions (UI01_4d; EC1; EC2b): the commissions
// list's rows, a sub-page each (commissions/<n>, web/costitems.js), drawn by
// the list's widget; then the chargebacks: a switch, the base, on lapse and
// on death by policy year. The page's read-back (describeCommissions).
func commissionsSection(product string, _ map[string]*shownWhen) layoutSection {
	blocks := []layoutBlock{{Items: []layoutItem{costItemsField(commissionItemsKey, product).groups(widgetCommissions)}}}
	blocks = append(blocks, layoutBlock{Heading: "Chargebacks", Items: []layoutItem{
		pageSwitch("chargebacks", field(cbBase).label("Chargeback base").options(choiceItem{Value: string(assumptions.ChargebackUpfront), Label: "Upfront"}, choiceItem{Value: string(assumptions.ChargebackAll), Label: "All"}).quiet(),
			field(cbLapse).label("On lapse, by policy year").column("Share of the commission").varied(),
			field(cbDeath).label("On death, by policy year").column("Share of the commission").varied()).label("Chargebacks").quiet(),
	}})
	var keys []string
	for _, b := range blocks {
		for _, it := range b.Items {
			for _, x := range append([]layoutItem{it}, it.Items...) {
				if x.Kind == itemField {
					keys = append(keys, x.Key)
				}
			}
		}
	}
	return section(secCommissions, append(blocks, readBackBlock(commissionsKey, keys...))...).listed()
}

// The expenses' and commissions' list keys, the premium tax and the
// expenses' scale (EC2a's key).
const (
	expenseItemsKey    = "expenses.items"
	commissionItemsKey = "commissions.items"
	premiumTaxKey      = "expenses.premium_tax"
	expenseScaleKey    = "expenses.scale"
)

// The pages' list widgets (web/costitems.js): each draws its list's rows
// and an item's sub-page.
const (
	widgetExpenses    = "expense_items"
	widgetCommissions = "commission_items"
)

// costItemsField is an expenses or commissions list, its items' base a
// choice of the bases product takes (every base for no product), in the
// loader's order (assumptions.ExpenseBases, CommissionBases).
func costItemsField(key, product string) layoutItem {
	list, _, _ := strings.Cut(key, ".")
	all := assumptions.ExpenseBases
	if list == "commissions" {
		all = assumptions.CommissionBases
	}
	var bases []assumptions.CostBase
	for _, b := range all {
		if product == "" || projection.TakesBase(product, list, b) {
			bases = append(bases, b)
		}
	}
	names := make([]string, len(bases))
	for i, b := range bases {
		names[i] = string(b)
	}
	return field(key).itemOptions("charged_on", names)
}

// expensesSection is Expenses (UI01_4d; EC1; EC2b): the expenses' rows by
// what they count as, Acquisition and Maintenance, a sub-page each
// (expenses/<n>), drawn by the list's widget, the premium tax at the end of
// Maintenance (a crumb to Premiums, where it is set; on a product without a
// Premiums page, a SPIA's, its row here); All expenses › Scale once the
// schema has it; the page's read-back (describeExpenses).
func expensesSection(product string) layoutSection {
	return expensesOn(product, product == projection.ProductSPIA)
}

// expensesOn is the Expenses page, its premium tax a row of its own when
// taxHere (no Premiums page holds it: a SPIA's, the fallback's), drawn by
// the list's widget in its Maintenance group, else the crumb to Premiums.
func expensesOn(product string, taxHere bool) layoutSection {
	var draws []string
	if taxHere {
		draws = append(draws, premiumTaxKey)
	}
	items := []layoutItem{costItemsField(expenseItemsKey, product).groups(widgetExpenses, draws...)}
	keys := []string{expenseItemsKey}
	if taxHere {
		items = append(items, field(premiumTaxKey).label("Premium tax").unitAs("share").unpicked().varied().quiet())
		keys = append(keys, premiumTaxKey)
	}
	blocks := []layoutBlock{{Items: items}, {Heading: "All expenses", Items: []layoutItem{field(expenseScaleKey).label("Scale").help("Multiplies every expense above, not premium tax").unpicked().varied().quiet()}}}
	keys = append(keys, expenseScaleKey)
	return section(secExpenses, append(blocks, readBackBlock(expensesKey, keys...))...).listed()
}

// The chargebacks' keys.
const (
	cbBase  = "commissions.chargebacks.base"
	cbLapse = "commissions.chargebacks.lapse_by_policy_year"
	cbDeath = "commissions.chargebacks.death_by_policy_year"
)

// normSchedule is a schedule by policy year as it is written: the last
// value once (trimRepeats, lapse.go); 0 in every year is none.
func normSchedule(s []float64) []float64 {
	s = slices.Clone(trimRepeats(s))
	if allZero(s) {
		return []float64{}
	}
	return s
}

// pageSingle is a field's value as the page holds it, when it is one value
// for every policy: a plain value as it is, a Varying field's one rule's
// value. nil (and no rules) is not given. ok is false when the value
// varies by policy (several rules, a condition, a value read from the
// in-force file).
func pageSingle(v any) (any, bool) {
	l, isList := v.([]any)
	if !isList || len(l) == 0 {
		if isList {
			return nil, true
		}
		return v, true
	}
	if m, ok := l[0].(map[string]any); !ok || m["when"] == nil && m["value"] == nil && m["raw"] == nil {
		return v, true // a plain list (a vector)
	}
	rules, err := decodeRules(v)
	if err != nil || len(rules) != 1 || len(rules[0].When) != 0 || rules[0].Raw != nil {
		return nil, false
	}
	return rules[0].Value, true
}

// errVaries marks a value that varies by policy: the words say so.
var errVaries = errors.New("varies by policy")

// blockReader reads the page's values of a block's fields (values, by key)
// for one product, keeping each error under its key.
type blockReader struct {
	values  map[string]any
	product string
	errs    []describeError
}

func (r *blockReader) takes(key string) bool {
	if _, ok := fieldByKey(key); !ok {
		return false
	}
	return r.product == "" || productTakes(key, r.product)
}

func (r *blockReader) fail(key string, err error) {
	r.errs = append(r.errs, describeError{Key: key, Message: key + ": " + uiErr(err)})
}

// number is a number field's one value (0 when not given); errVaries when
// it varies by policy; another error is recorded under the key.
func (r *blockReader) number(key string) (float64, error) {
	v, ok := pageSingle(r.values[key])
	if !ok {
		return 0, errVaries
	}
	x, _, err := pageNumber(v)
	if err != nil {
		r.fail(key, err)
	}
	return x, err
}

// vector is a list field's one value (none when not given), as number.
func (r *blockReader) vector(key string) ([]float64, error) {
	v, ok := pageSingle(r.values[key])
	if !ok {
		return nil, errVaries
	}
	xs, _, err := pageVector(v)
	if err != nil {
		r.fail(key, err)
	}
	return xs, err
}

// pageItem is one expense or commission item as the page holds it, its
// leaves read as one value each.
type pageItem struct {
	name, countsAs string
	on             assumptions.CostBase
	rate           float64
	byYear         []float64
	hasByYear      bool
	inflation      float64
	from, to       int // policy years; to 0: for life
	// heaped and chargedBack are a commission's treatment (EC2a's keys):
	// nil when blank (heaped inferred from the policy year; charged back).
	heaped, chargedBack *bool
	// commission: an item of the commissions list.
	commission bool
	// varies: its rate, inflation or years vary by policy; inflationVaries
	// its inflation alone.
	varies, inflationVaries bool
}

// acquisition reports whether an expense item counts as acquisition.
func (it pageItem) acquisition() bool { return it.countsAs == assumptions.CountsAcquisition }

// items reads a list's items, each leaf one value; an item whose leaf
// varies by policy is marked so (varies), errVaries when the list as a
// whole does. blank names the blank base.
func (r *blockReader) items(key string, blank assumptions.CostBase) ([]pageItem, error) {
	v, ok := pageSingle(r.values[key])
	if !ok {
		return nil, errVaries
	}
	list, _ := v.([]any)
	var out []pageItem
	for i, x := range list {
		m, _ := x.(map[string]any)
		out = append(out, r.item(fmt.Sprintf("%s[%d].", key, i), i, m, blank, key == commissionItemsKey))
	}
	return out, nil
}

// item reads one item (at its place, the i-th of its list).
func (r *blockReader) item(at string, i int, m map[string]any, blank assumptions.CostBase, commission bool) pageItem {
	it := pageItem{name: fmt.Sprint(m["name"]), on: blank, from: 1, commission: commission}
	if m["name"] == nil || m["name"] == "" {
		word := "Expense"
		if commission {
			word = "Commission"
		}
		it.name = fmt.Sprintf("%s %d", word, i+1)
	}
	if s, ok := m["counts_as"].(string); ok && s != "" {
		it.countsAs = s
	}
	if s, ok := m["charged_on"].(string); ok && s != "" {
		it.on = assumptions.CostBase(s)
	}
	num := func(k string) float64 {
		v, ok := pageSingle(m[k])
		if !ok {
			it.varies = true
			return 0
		}
		x, _, err := pageNumber(v)
		if err != nil {
			r.fail(at+k, err)
		}
		return x
	}
	it.rate = num("rate")
	before := it.varies
	it.inflation = num("inflation")
	it.inflationVaries = it.varies && !before
	it.varies = before
	if m["rate_by_policy_year"] != nil {
		it.hasByYear = true
		v, ok := pageSingle(m["rate_by_policy_year"])
		if !ok {
			it.varies = true
		} else if xs, _, err := pageVector(v); err != nil {
			r.fail(at+"rate_by_policy_year", err)
		} else {
			it.byYear = xs
		}
	}
	if m["from_policy_year"] != nil {
		it.from = max(int(num("from_policy_year")), 1)
	}
	if m["to_policy_year"] != nil {
		it.to = int(num("to_policy_year"))
	}
	it.heaped, it.chargedBack = yesNo(m["heaped"]), yesNo(m["charged_back"])
	return it
}

// yesNo is a yes/no item key as the page holds it: nil when blank (or
// varying by policy); heaped and renewal read as yes and no.
func yesNo(v any) *bool {
	v, ok := pageSingle(v)
	if !ok || v == nil {
		return nil
	}
	var b bool
	switch x := v.(type) {
	case bool:
		b = x
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "yes", "true", "heaped":
			b = true
		case "no", "false", "renewal":
		default:
			return nil
		}
	default:
		return nil
	}
	return &b
}

// schedule is the item's rate by policy year as written (the last once),
// from its From year; one value when it has one rate.
func (it pageItem) schedule() []float64 {
	if !it.hasByYear {
		return []float64{it.rate}
	}
	s := normSchedule(it.byYear)
	if len(s) == 0 {
		return []float64{0}
	}
	return s
}

// inUse reports whether the item charges anything: a rate not 0 in some
// year, or a rate varying by policy.
func (it pageItem) inUse() bool {
	return it.varies || !allZero(it.schedule())
}

// amountWord is a rate on the item's base: an amount ($75) per policy or
// per 1,000 of face, else a share (0.25%).
func (it pageItem) amountWord(x float64) string {
	if it.on == assumptions.OnPerPolicy || it.on == assumptions.OnPer1000Face {
		return moneyWord(x)
	}
	return shareWord(x)
}

// onWords is the item's base after its rate, short (a row's line, the
// page's read-back): "per policy a year", "of premium", "of the indexed
// account value a year"; an acquisition item's at issue or on policy
// year 1 premium.
func (it pageItem) onWords() string {
	acq := it.acquisition()
	switch it.on {
	case assumptions.OnPerPolicy:
		if acq {
			return "per policy"
		}
		return "per policy a year"
	case assumptions.OnPer1000Face:
		if acq {
			return "per 1,000 of face"
		}
		return "per 1,000 of face a year"
	case assumptions.OnPremium:
		if acq {
			return "of first-year premium"
		}
		return "of premium"
	case assumptions.OnPremiumUpToTarget:
		return "of premium up to target"
	case assumptions.OnPremiumExcessOfTarget:
		return "of premium in excess of target"
	case assumptions.OnAccountValue:
		return "of the account value a year"
	}
	l := assumptions.BaseLabel(it.on)
	if l == string(it.on) {
		l = strings.ReplaceAll(l, "_", " ")
	}
	return "of the " + l + " a year"
}

// onPremium reports whether the item is charged on premium paid.
func (it pageItem) onPremium() bool {
	switch it.on {
	case assumptions.OnPremium, assumptions.OnPremiumUpToTarget, assumptions.OnPremiumExcessOfTarget:
		return true
	}
	return false
}

// atIssue reports whether an acquisition item is charged once, at issue.
func (it pageItem) atIssue() bool {
	return it.acquisition() && (it.on == assumptions.OnPerPolicy || it.on == assumptions.OnPer1000Face)
}

// first and final are the item's policy years: an acquisition item's
// policy year 1 (From and To do not apply to it), else From and To (0:
// for life).
func (it pageItem) first() int {
	if it.acquisition() {
		return 1
	}
	return it.from
}

func (it pageItem) final() int {
	if it.acquisition() {
		return 1
	}
	return it.to
}

// periodWords are the item's policy years, " in policy year 1", " in
// policy years 2–10", " from policy year 2", "" for life; none for an
// acquisition item charged at issue or on first-year premium (its words
// say when).
func (it pageItem) periodWords() string {
	if it.atIssue() || it.acquisition() && it.on == assumptions.OnPremium {
		return ""
	}
	from, to := it.first(), it.final()
	switch {
	case to > 0 && to <= from:
		return " in policy year " + strconv.Itoa(from)
	case to > 0:
		return " in policy years " + strconv.Itoa(from) + "–" + strconv.Itoa(to)
	case from > 1:
		return " from policy year " + strconv.Itoa(from)
	}
	return ""
}

// rateWords are the item's rate on its base in its years: "$75 per policy
// a year", "7% of premium in policy year 1"; a rate by policy year by its
// runs: "80% of premium up to target in policy year 1, then 2%".
func (it pageItem) rateWords() string {
	s := it.schedule()
	if len(s) == 1 {
		return it.amountWord(s[0]) + " " + it.onWords() + it.periodWords()
	}
	shift := it.first() - 1
	runs := policyYearRuns(s)
	for i := range runs {
		runs[i].from += shift
		runs[i].to += shift
	}
	to := it.final()
	var parts []string
	for i, r := range runs {
		last := i == len(runs)-1
		if to > 0 && r.from > to {
			break
		}
		if to > 0 && (last || r.to > to) {
			r.to = to
		}
		w := it.amountWord(r.x)
		if i == 0 {
			w += " " + it.onWords()
		}
		switch {
		case last && to == 0:
			parts = append(parts, "then "+w)
		default:
			parts = append(parts, w+" in "+yearRun{r.from, r.to, r.x}.policyYears())
		}
	}
	return strings.Join(parts, ", ")
}

// policyYears is the run in words: "policy year 1", "policy years 2–10".
func (r yearRun) policyYears() string { return "policy " + r.years() }

// growthWords are the item's inflation: ", growing 2% a year"; "" for
// none.
func (it pageItem) growthWords() string {
	switch {
	case it.inflationVaries:
		return ", growing at a rate that varies by policy"
	case it.inflation != 0:
		return ", growing " + shareWord(it.inflation) + " a year"
	}
	return ""
}

// summary is the item's row's line: "$75 per policy a year · growing 2% a
// year", "7% of premium in policy year 1", "varies by policy".
func (it pageItem) summary() string {
	if it.varies {
		return "varies by policy"
	}
	s := it.rateWords()
	if g := it.growthWords(); g != "" {
		s += " · " + strings.TrimPrefix(g, ", ")
	}
	return s
}

// treatment is a commission's: heaped, renewal, or (blank, paid in policy
// year 1 and later) heaped in policy year 1 and renewal after.
func (it pageItem) treatment() string {
	switch {
	case it.heaped != nil && *it.heaped:
		return "heaped"
	case it.heaped != nil:
		return "renewal"
	case it.from > 1:
		return "renewal"
	case it.to == 1:
		return "heaped"
	}
	return "heaped in policy year 1, renewal after"
}

// tag is a commission row's tag: Heaped, Renewal, or Year 1 heaped (blank,
// paid past policy year 1).
func (it pageItem) tag() string {
	switch t := it.treatment(); t {
	case "heaped":
		return "Heaped"
	case "renewal":
		return "Renewal"
	}
	return "Year 1 heaped"
}

// readBack is the item's sentence on its sub-page: "Home office: 0.1% a
// year of the indexed account value at the start of each month, paid
// monthly, for the life of the policy. Counted as maintenance."
func (it pageItem) readBack() string {
	var b strings.Builder
	b.WriteString(it.name + ": ")
	switch {
	case it.varies:
		b.WriteString(it.variesWords())
	case len(it.schedule()) > 1:
		b.WriteString(it.rateWords())
	default:
		b.WriteString(it.longWords(it.schedule()[0]))
	}
	b.WriteString(it.growthWords())
	if it.commission {
		b.WriteString(", " + it.treatment() + ".")
		if it.chargedBack != nil && !*it.chargedBack {
			b.WriteString(" Not charged back.")
		}
		return b.String()
	}
	b.WriteString(". Counted as ")
	if it.acquisition() {
		b.WriteString("acquisition.")
	} else {
		b.WriteString("maintenance.")
	}
	return b.String()
}

// variesWords are an item whose rate varies by policy, on its base and
// when it is paid: "charged per policy at a rate that varies by policy, at
// issue", "charged on premium at a rate that varies by policy in policy
// year 1".
func (it pageItem) variesWords() string {
	on := "charged on " + assumptions.BaseLabel(it.on)
	if it.on == assumptions.OnPerPolicy || it.on == assumptions.OnPer1000Face {
		on = "charged " + assumptions.BaseLabel(it.on)
	}
	when := it.periodWords()
	switch {
	case it.atIssue():
		when = ", at issue"
	case it.acquisition() && it.on == assumptions.OnPremium:
		when = " in policy year 1"
	}
	return on + " at a rate that varies by policy" + when
}

// longWords are one rate on the item's base and when it is paid, in full:
// "$75 per policy a year, paid monthly, for the life of the policy", "1%
// of each premium paid in policy year 1", "$150 per policy, at issue".
func (it pageItem) longWords(x float64) string {
	a := it.amountWord(x)
	period := it.periodWords()
	life := ", for the life of the policy"
	if period != "" {
		life = ""
	}
	switch {
	case it.atIssue():
		return a + " " + it.onWords() + ", at issue"
	case it.acquisition() && it.on == assumptions.OnPremium:
		return a + " of each premium paid in policy year 1"
	case it.onPremium():
		if period == "" {
			return a + " of each " + strings.TrimPrefix(it.onWords(), "of ")
		}
		return a + " of each " + strings.TrimPrefix(it.onWords(), "of ") + " paid" + period
	case it.on == assumptions.OnPerPolicy || it.on == assumptions.OnPer1000Face:
		return a + " " + it.onWords() + ", paid monthly" + strings.Replace(period, " ", ", ", 1) + life
	}
	of := strings.TrimSuffix(strings.TrimPrefix(it.onWords(), "of "), " a year")
	return a + " a year of " + of + " at the start of each month, paid monthly" + strings.Replace(period, " ", ", ", 1) + life
}

// describeCommissions puts the commissions in words, by how each is
// treated: "Heaped: Agent commission 7% of premium in policy year 1.
// Renewal: Trail 0.25% of the account value a year from policy year 2."
// then the chargebacks, through their loader, and the items not charged
// back.
func describeCommissions(req describeRequest) described {
	values, _ := req.Value.(map[string]any)
	r := &blockReader{values: values, product: req.Product}
	items, err := r.items(commissionItemsKey, assumptions.OnPremium)
	var text []string
	if errors.Is(err, errVaries) {
		text = append(text, "The commissions vary by policy.")
	}
	groups := map[string][]string{}
	for _, it := range items {
		if !it.inUse() {
			continue
		}
		t := it.treatment()
		groups[t] = append(groups[t], it.name+" "+it.summary())
	}
	for _, g := range []struct{ t, head string }{{"heaped", "Heaped"}, {"renewal", "Renewal"}, {"heaped in policy year 1, renewal after", "Heaped in policy year 1, renewal after"}} {
		if ps := groups[g.t]; len(ps) > 0 {
			text = append(text, g.head+": "+strings.Join(ps, "; ")+".")
		}
	}
	if len(text) == 0 {
		text = append(text, "No commissions are paid.")
	}
	if cb := r.chargebacks(); cb != "" {
		text = append(text, cb)
		if r.values[cbBase] != nil || r.values[cbLapse] != nil || r.values[cbDeath] != nil {
			var not []string
			for _, it := range items {
				if it.chargedBack != nil && !*it.chargedBack {
					not = append(not, it.name)
				}
			}
			switch len(not) {
			case 0:
			case 1:
				text = append(text, not[0]+" is not charged back.")
			default:
				text = append(text, listWords(not)+" are not charged back.")
			}
		}
	}
	return described{Text: strings.Join(text, " "), Errors: emptyErrs(r.errs)}
}

func emptyErrs(e []describeError) []describeError {
	if e == nil {
		return []describeError{}
	}
	return e
}

// chargebacks are the chargebacks in words, read through their loader;
// "There are no chargebacks." while the switch is off (none of their keys
// given), "" when the product takes none.
func (r *blockReader) chargebacks() string {
	if !r.takes(cbLapse) {
		return ""
	}
	if r.values[cbBase] == nil && r.values[cbLapse] == nil && r.values[cbDeath] == nil {
		return "There are no chargebacks."
	}
	var lines []string
	for _, k := range []string{cbBase, cbLapse, cbDeath} {
		v, ok := pageSingle(r.values[k])
		if !ok {
			return "The chargebacks vary by policy."
		}
		if v == nil || v == "" {
			continue
		}
		text, err := "", error(nil)
		if k == cbBase {
			text = yamlString(fmt.Sprint(v))
		} else {
			text, err = emitValue(kindVVectorEnding, v, "")
		}
		if err != nil {
			r.fail(k, err)
			return ""
		}
		lines = append(lines, strings.TrimPrefix(k, "commissions.chargebacks.")+": "+text)
	}
	c, err := assumptions.ReadChargebacks([]byte(strings.Join(lines, "\n")))
	if err != nil {
		for _, m := range splitErr(err) {
			r.errs = append(r.errs, describeError{Key: chargebackKeyOf(m), Message: m})
		}
		return ""
	}
	base := "the first-year commission"
	if b := c.Base.Values(); len(b) > 0 && b[0] == assumptions.ChargebackAll {
		base = "the commissions paid so far"
	}
	lapse, death := c.Lapse.Values()[0], c.Death.Values()[0]
	lw, dw := leavesWords("a lapse", lapse, base), leavesWords("a death", death, base)
	switch {
	case lw == "" && dw == "":
		return "Lapses and deaths pay nothing back."
	case lw == "":
		lw = "lapses pay nothing back"
	case dw == "":
		dw = "deaths pay nothing back"
	}
	return upperFirst(lw) + "; " + dw + "."
}

// chargebackKeyOf is the chargebacks key a loader error names ("" for none).
func chargebackKeyOf(msg string) string {
	for _, k := range []string{cbBase, cbLapse, cbDeath} {
		if strings.Contains(msg, strings.TrimPrefix(k, "commissions.chargebacks.")) {
			return k
		}
	}
	return ""
}

// leavesWords is a chargeback by policy year (0 after the last) in words:
// "a lapse in year 1 pays back all of the first-year commission, in year 2
// half of it"; "" when it pays nothing back in any year.
func leavesWords(who string, xs []float64, base string) string {
	n := len(xs)
	for n > 0 && xs[n-1] == 0 {
		n--
	}
	if n == 0 {
		return ""
	}
	var parts []string
	for i, run := range policyYearRuns(xs[:n]) {
		share := chargebackShare(run.x)
		if i == 0 {
			parts = append(parts, who+" in "+run.years()+" pays back "+share+" of "+base)
			continue
		}
		if run.x == 0 {
			parts = append(parts, "in "+run.years()+" nothing")
			continue
		}
		parts = append(parts, "in "+run.years()+" "+share+" of it")
	}
	return strings.Join(parts, ", ")
}

// chargebackShare is a share of a commission: all, half, else the decimal.
func chargebackShare(x float64) string {
	switch x {
	case 1:
		return "all"
	case 0.5:
		return "half"
	}
	return shareWord(x)
}

// yearRun is a run of policy years holding one value.
type yearRun struct {
	from, to int
	x        float64
}

// years is the run in words: "year 1", "years 2–10".
func (r yearRun) years() string {
	if r.from == r.to {
		return "year " + strconv.Itoa(r.from)
	}
	return "years " + strconv.Itoa(r.from) + "–" + strconv.Itoa(r.to)
}

// policyYearRuns are a list by policy year (from year 1) as its runs of equal
// values.
func policyYearRuns(xs []float64) []yearRun {
	var out []yearRun
	for i, x := range xs {
		if n := len(out); n > 0 && out[n-1].x == x {
			out[n-1].to = i + 1
			continue
		}
		out = append(out, yearRun{i + 1, i + 1, x})
	}
	return out
}

// moneyWord is an amount: "$1,500", "$1.25".
func moneyWord(x float64) string {
	sign := ""
	if x < 0 {
		sign, x = "-", -x
	}
	t := strconv.FormatFloat(x, 'f', -1, 64)
	if i := strings.IndexByte(t, '.'); i >= 0 && len(t)-i == 2 {
		t += "0" // cents: $1.50
	}
	whole, frac, _ := strings.Cut(t, ".")
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if frac != "" {
		whole += "." + frac
	}
	return sign + "$" + whole
}

// describeExpenses puts the expenses in use in words, by what they count
// as: "Acquisition: Issue cost $150 per policy. Maintenance:
// Administration $75 per policy a year, growing 2% a year; Home office
// 0.1% of the indexed account value a year." An item is in use when its
// rate is not 0 (or varies by policy). The premium tax where the page
// holds it (a SPIA's), the scale when not 1.
func describeExpenses(req describeRequest) described {
	values, _ := req.Value.(map[string]any)
	r := &blockReader{values: values, product: req.Product}
	items, err := r.items(expenseItemsKey, assumptions.OnPerPolicy)
	var text []string
	if errors.Is(err, errVaries) {
		text = append(text, "The expenses vary by policy.")
	}
	for _, group := range []string{"Acquisition", "Maintenance"} {
		var phrases []string
		for _, it := range items {
			if it.acquisition() != (group == "Acquisition") || !r.takesBase(it.on) || !it.inUse() {
				continue
			}
			w := it.name + " " + it.rateWords() + it.growthWords()
			if it.varies {
				w = it.name + " varies by policy"
			}
			phrases = append(phrases, w)
		}
		if len(phrases) > 0 {
			text = append(text, group+": "+strings.Join(phrases, "; ")+".")
		}
	}
	if _, here := values[premiumTaxKey]; here && r.takes(premiumTaxKey) {
		x, err := r.number(premiumTaxKey)
		switch {
		case errors.Is(err, errVaries):
			text = append(text, "Premium tax varies by policy.")
		case err == nil && x != 0:
			text = append(text, "Premium tax: "+shareWord(x)+" of each premium.")
		}
	}
	if _, here := values[expenseScaleKey]; here && r.takes(expenseScaleKey) {
		x, given, err := 0.0, false, error(nil)
		if v, ok := pageSingle(values[expenseScaleKey]); !ok {
			err = errVaries
		} else if x, given, err = pageNumber(v); err != nil {
			r.fail(expenseScaleKey, err)
		}
		switch {
		case errors.Is(err, errVaries):
			text = append(text, "The scale on every expense item varies by policy.")
		case err == nil && given && x != 1:
			text = append(text, "Every expense item is multiplied by "+timesWord(x)+"; premium tax and commissions are not.")
		}
	}
	if len(text) == 0 && len(r.errs) == 0 {
		text = append(text, "No expenses.")
	}
	return described{Text: strings.Join(text, " "), Errors: emptyErrs(r.errs)}
}

// describeCostItem is an expense or commission item in words: its row's
// line (Summary: "$75 per policy a year · growing 2% a year", "7% of
// premium in policy year 1"; "varies by policy" when a part does), a
// commission's tag (Heaped, Renewal, Year 1 heaped) and its sub-page's
// read-back (Text).
func describeCostItem(f assumptionField, product string, item map[string]any, key, _ string) described {
	blank := assumptions.OnPremium
	if f.Key == expenseItemsKey {
		blank = assumptions.OnPerPolicy
	}
	i := 0
	if j := strings.LastIndex(key, "["); j >= 0 {
		fmt.Sscanf(key[j+1:], "%d", &i)
	}
	r := &blockReader{product: product}
	it := r.item(f.Key+fmt.Sprintf("[%d].", i), i, item, blank, f.Key == commissionItemsKey)
	out := described{Errors: emptyErrs(r.errs)}
	if len(r.errs) > 0 {
		return out
	}
	out.Summary, out.Text = it.summary(), it.readBack()
	if it.commission {
		out.Tag = it.tag()
	}
	return out
}

// takesBase reports whether the reader's product takes an expense base.
func (r *blockReader) takesBase(b assumptions.CostBase) bool {
	return r.product == "" || projection.TakesBase(r.product, "expenses", b)
}

// listWords joins phrases: "a", "a and b", "a, b and c"; ", and" before the
// last when a phrase holds a comma of its own.
func listWords(ps []string) string {
	if len(ps) == 1 {
		return ps[0]
	}
	and := " and "
	for _, p := range ps {
		if strings.Contains(p, ",") {
			and = ", and "
		}
	}
	return strings.Join(ps[:len(ps)-1], ", ") + and + ps[len(ps)-1]
}
