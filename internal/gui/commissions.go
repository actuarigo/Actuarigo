package gui

// The Commissions and Expenses pages (SPEC_V5; UI01_4d): groups of rows,
// each always shown (commissionsSection, expensesSection). Each page ends
// in its read-back, a Block describer on the page's key
// (describeCommissions, describeExpenses), from the page's values of its
// fields, read the way the file holds them: through the field's emitter
// and the strict decoder (finite numbers), and the chargebacks through
// their loader (assumptions.ReadChargebacks). The commissions' words join
// a year 1 key and its years 2 on key into one schedule (upfront and
// trail, on premium or on account value; joinSchedule); UL and IUL's
// commissions split at target are schedules of their own.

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

// commissionsSection is Commissions (UI01_4d, mockup ul_commissions_page):
// groups whose rows are always shown, a blank or 0 row writing nothing. On
// premium: the upfront and the trail by policy year (an FDA's or FIA's
// trail with flexible premiums only, when: deferredCommissions), or, on
// UL and IUL, which take neither, the commissions up to and above target
// by policy year. On account value (the products with one): a switch, the
// upfront and the trail. Chargebacks: a switch, the base, on lapse and on
// death by policy year. The page's read-back (describeCommissions).
func commissionsSection(product string, when map[string]*shownWhen) layoutSection {
	var prem []layoutItem
	if product == "" || productTakes("commissions.upfront_pct_of_premium", product) {
		trail := field("commissions.trail_pct_of_premium_by_policy_year").label("Trail, by policy year").column("Share of premium").unpicked().varied()
		if w := when["trail"]; w != nil {
			trail = trail.when(w)
		}
		prem = append(prem, field("commissions.upfront_pct_of_premium").label("Upfront").unitAs("share of premium").unpicked().varied().quiet(), trail)
	}
	for _, p := range []string{ulPrefix, iulPrefix} {
		if product == "" || productTakes(p+"commissions_on_premium.up_to_target_by_policy_year", product) {
			prem = append(prem, field(p+"commissions_on_premium.up_to_target_by_policy_year").label("Up to target, by policy year").column("Share of premium").unpicked().varied(),
				field(p+"commissions_on_premium.excess_by_policy_year").label("Above target, by policy year").column("Share of premium").unpicked().varied())
		}
	}
	blocks := []layoutBlock{{Heading: "On premium", Items: prem}}
	if product == "" || productTakes("commissions.upfront_pct_of_av", product) {
		blocks = append(blocks, layoutBlock{Heading: "On account value", Items: []layoutItem{
			pageSwitch("commissions_on_av", field("commissions.upfront_pct_of_av").label("Upfront").unitAs("rate / yr").varied().quiet(),
				field("commissions.trail_pct_of_av_by_policy_year").label("Trail, by policy year").column("Share of account value").varied()).label("Commission on account value").quiet(),
		}})
	}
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
	return section(secCommissions, append(blocks, readBackBlock(commissionsKey, keys...))...)
}

// expensesSection is Expenses (UI01_4d, mockup ul_expenses_page):
// Acquisition (per policy, per 1,000 of face, a share of the first-year
// premium), Each year (per policy, a share of each
// premium, a share of the account value on the products with one, then
// the premium tax: a crumb to Premiums, where it is set, but on a product
// without a Premiums page, a SPIA's, its row here), Inflation, and the
// page's read-back (describeExpenses).
func expensesSection(product string) layoutSection {
	return expensesOn(product, product == projection.ProductSPIA)
}

// expensesOn is the Expenses page, its premium tax a row of its own when
// taxHere (no Premiums page holds it: a SPIA's, the fallback's), else the
// crumb to Premiums.
func expensesOn(product string, taxHere bool) layoutSection {
	acq := []layoutItem{field("expenses.acquisition.per_policy").label("Per policy").unitAs("$").unpicked().varied().quiet(),
		field("expenses.acquisition.per_1000_face").label("Per 1,000 of face").unitAs("$ per 1,000").unpicked().varied().quiet(),
		field("expenses.acquisition.pct_of_first_year_premium").label("Share of first-year premium").unitAs("share").unpicked().varied().quiet()}
	year := []layoutItem{field("expenses.per_policy_annual").label("Per policy").unitAs("$ / yr").unpicked().varied().quiet(),
		field("expenses.pct_of_premium").label("Share of each premium").unitAs("share").unpicked().varied().quiet()}
	if product == "" || productTakes("expenses.pct_of_av", product) {
		year = append(year, field("expenses.pct_of_av").label("Share of account value").unitAs("rate / yr").unpicked().varied().quiet())
	}
	if taxHere {
		year = append(year, field("expenses.premium_tax").label("Premium tax").unitAs("share").unpicked().varied().quiet())
	} else {
		year = append(year, crumb("Premium tax", secPremiums))
	}
	infl := []layoutItem{field("expenses.inflation").label("Expense inflation").unitAs("rate / yr").unpicked().varied().help("Applies to the per-policy expenses")}
	var keys []string
	for _, its := range [][]layoutItem{acq, year, infl} {
		for _, it := range its {
			if it.Kind == itemField {
				keys = append(keys, it.Key)
			}
		}
	}
	return section(secExpenses, layoutBlock{Heading: "Acquisition", Items: acq}, layoutBlock{Heading: "Each year", Items: year},
		layoutBlock{Heading: "Inflation", Items: infl}, readBackBlock(expensesKey, keys...))
}

// The chargebacks' keys.
const (
	cbBase  = "commissions.chargebacks.base"
	cbLapse = "commissions.chargebacks.lapse_by_policy_year"
	cbDeath = "commissions.chargebacks.death_by_policy_year"
)

// commissionColumn is one column of the commissions schedule: its name, its
// words in the read-back ("of premium") and its keys. First and Rest: a
// year 1 key and a years 2 on key, joined into one column; Keys: keys by
// policy year from year 1, any one the product takes (UL's or IUL's).
type commissionColumn struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Words and On name the column in the read-back: "0.55 of premium in
	// year 1", "the commission on premium varies by policy".
	Words string   `json:"-"`
	On    string   `json:"-"`
	First string   `json:"first,omitempty"`
	Rest  string   `json:"rest,omitempty"`
	Keys  []string `json:"keys,omitempty"`
	// Pick is the pick of the years 2 on (trail), offered only while the
	// block's condition holds (an FDA's, with ongoing premiums); not
	// offered, the column is year 1 only.
	Pick string `json:"pick,omitempty"`
}

// commissionColumns are the schedule's columns in page order; a product
// draws those whose keys it takes.
var commissionColumns = []commissionColumn{
	{ID: "premium", Label: "% of premium", Words: "of premium", On: "on premium",
		First: "commissions.upfront_pct_of_premium", Rest: "commissions.trail_pct_of_premium_by_policy_year", Pick: "trail"},
	{ID: "up_to_target", Label: "Up to target", Words: "of premium up to target", On: "on premium up to target",
		Keys: []string{ulPrefix + "commissions_on_premium.up_to_target_by_policy_year", iulPrefix + "commissions_on_premium.up_to_target_by_policy_year"}},
	{ID: "above_target", Label: "Above target", Words: "of premium above target", On: "on premium above target",
		Keys: []string{ulPrefix + "commissions_on_premium.excess_by_policy_year", iulPrefix + "commissions_on_premium.excess_by_policy_year"}},
	{ID: "av", Label: "% of account value", Words: "of account value per year", On: "on account value",
		First: "commissions.upfront_pct_of_av", Rest: "commissions.trail_pct_of_av_by_policy_year"},
}

// joinSchedule is a year 1 value and its years 2 on (rest, the last
// repeating; none: 0 from year 2) as one schedule from year 1, the last
// repeating and written once: upfront 0.55 and trail [0.05, 0.02] are
// [0.55, 0.05, 0.02]. Nothing in any year is no schedule ([]). The page
// joined the same way.
func joinSchedule(first float64, rest []float64) []float64 {
	if len(rest) == 0 {
		rest = []float64{0}
	}
	return normSchedule(append([]float64{first}, rest...))
}

// splitSchedule is joinSchedule's inverse: a schedule from year 1 as its
// year 1 value and its years 2 on (the last repeating; none when 0 every
// year from year 2), as a file writes the two keys: join(split(s)) is s as
// normSchedule writes it.
func splitSchedule(s []float64) (float64, []float64) {
	if len(s) == 0 {
		return 0, []float64{}
	}
	rest := s[1:]
	if len(rest) == 0 {
		rest = s[:1]
	}
	rest = slices.Clone(trimRepeats(rest))
	if allZero(rest) {
		rest = []float64{}
	}
	return s[0], rest
}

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

// schedule is a commissions column's schedule from year 1: its two keys
// joined, or its one key the product takes; ok false when the product takes
// none of its keys.
func (r *blockReader) schedule(c commissionColumn) (s []float64, ok bool, err error) {
	if c.First != "" {
		if !r.takes(c.First) {
			return nil, false, nil
		}
		first, err1 := r.number(c.First)
		rest, err2 := r.vector(c.Rest)
		if err := errors.Join(err1, err2); err != nil {
			if errors.Is(err1, errVaries) || errors.Is(err2, errVaries) {
				return nil, true, errVaries
			}
			return nil, true, err
		}
		return joinSchedule(first, rest), true, nil
	}
	for _, k := range c.Keys {
		if r.takes(k) {
			xs, err := r.vector(k)
			return normSchedule(xs), true, err
		}
	}
	return nil, false, nil
}

// describeCommissions puts the commissions block in words: "Commissions are
// 0.55 of premium in year 1, 0.05 in years 2–10, then 0.02. A lapse in year
// 1 pays back all of the first-year commission, in year 2 half of it;
// deaths pay nothing back."
func describeCommissions(req describeRequest) described {
	values, _ := req.Value.(map[string]any)
	r := &blockReader{values: values, product: req.Product}
	var parts, vary []string
	for _, c := range commissionColumns {
		s, ok, err := r.schedule(c)
		switch {
		case !ok:
		case errors.Is(err, errVaries):
			vary = append(vary, "the commission "+c.On)
		case err != nil:
		case len(s) > 0:
			parts = append(parts, scheduleWords(s, c.Words))
		}
	}
	var text []string
	switch {
	case len(parts) > 0:
		text = append(text, "Commissions are "+strings.Join(parts, "; ")+".")
	case len(vary) == 0:
		text = append(text, "No commissions are paid.")
	}
	if len(vary) > 0 {
		verb := " varies"
		if len(vary) > 1 {
			verb = " vary"
		}
		text = append(text, upperFirst(listWords(vary))+verb+" by policy.")
	}
	if cb := r.chargebacks(); cb != "" {
		text = append(text, cb)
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

// scheduleWords is a schedule from year 1 (the last repeating) in words,
// its unit after the first value: "0.55 of premium in year 1, 0.05 in years
// 2–10, then 0.02"; one value is "0.05 of premium in every year". Years of
// nothing before the first commission are left out: "0.0025 of account
// value per year from year 2".
func scheduleWords(s []float64, unit string) string {
	runs := policyYearRuns(s)
	if len(runs) == 1 {
		return shareWord(runs[0].x) + " " + unit + " in every year"
	}
	if runs[0].x == 0 {
		runs = runs[1:]
		if len(runs) == 1 {
			return shareWord(runs[0].x) + " " + unit + " from year " + strconv.Itoa(runs[0].from)
		}
	}
	parts := make([]string, 0, len(runs))
	for i, r := range runs[:len(runs)-1] {
		w := shareWord(r.x)
		if i == 0 {
			w += " " + unit
		}
		if r.x == 0 {
			w = "nothing"
		}
		parts = append(parts, w+" in "+r.years())
	}
	last := runs[len(runs)-1].x
	then := shareWord(last)
	if last == 0 {
		then = "nothing"
	}
	return strings.Join(parts, ", ") + ", then " + then
}

// expensePhrase is an expense in use in the read-back's words, from its
// pick and value: "$150 per policy", "0.2 of first-year premium",
// "premium tax of 0.02 of each premium".
func expensePhrase(id string, x float64) string {
	switch id {
	case "acq_per_policy", "per_policy":
		return moneyWord(x) + " per policy"
	case "acq_per_1000_face":
		return moneyWord(x) + " per 1,000 of face"
	case "acq_pct_of_first_year_premium":
		return shareWord(x) + " of first-year premium"
	case "pct_of_premium":
		return shareWord(x) + " of each premium"
	case "pct_of_av":
		return shareWord(x) + " of account value"
	case "premium_tax":
		return "premium tax of " + shareWord(x) + " of each premium"
	}
	return shareWord(x)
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

// describeExpenses puts the expenses in use in words, by group: "At issue:
// $150 per policy and 0.2 of first-year premium. Annual: $60 per policy,
// growing 0.025 per year, and premium tax of 0.02 of each premium." An
// expense is in use when its value is not 0; the per-policy amounts grow
// with inflation.
func describeExpenses(req describeRequest) described {
	values, _ := req.Value.(map[string]any)
	r := &blockReader{values: values, product: req.Product}
	inflation, inflationVaries := 0.0, false
	var grows []string
	for _, p := range picks {
		if p.ID == "inflation" {
			grows = p.With
			x, err := r.number(p.Keys[0])
			switch {
			case errors.Is(err, errVaries):
				inflationVaries = true
			case err == nil:
				inflation = x
			}
		}
	}
	var text []string
	for _, group := range []string{"Acquisition", "Each year"} {
		var phrases []string
		for _, p := range picks {
			if p.List != "expenses" || p.Group != group || !r.takes(p.Keys[0]) {
				continue
			}
			x, err := r.number(p.Keys[0])
			switch {
			case errors.Is(err, errVaries):
				phrases = append(phrases, strings.ToLower(p.Label[:1])+p.Label[1:]+" that varies by policy")
				continue
			case err != nil || x == 0:
				continue
			}
			w := expensePhrase(p.ID, x)
			switch {
			case !slices.Contains(grows, p.ID):
			case inflationVaries:
				w += ", growing at a rate that varies by policy"
			case inflation != 0:
				w += ", growing " + shareWord(inflation) + " per year"
			}
			phrases = append(phrases, w)
		}
		if len(phrases) > 0 {
			text = append(text, group+": "+listWords(phrases)+".")
		}
	}
	if len(text) == 0 && len(r.errs) == 0 {
		text = append(text, "No expenses.")
	}
	return described{Text: strings.Join(text, " "), Errors: emptyErrs(r.errs)}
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
