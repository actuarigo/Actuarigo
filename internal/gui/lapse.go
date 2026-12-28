package gui

// The Lapse (Surrenders) section (UI01_4a; mockups ul_lapse_page,
// ul_dynamic_lapse_subpage): the base rates by policy year as one inline
// grid that varies by (or the long table it is imported as), their scale
// and addition; the shock lapse at an anniversary, a switch over the share
// of each policy year's lapses that falls in its first month (the file's
// skew, lapse.skew_by_policy_year, as written), a grid that varies by too;
// when a policy lapses (a UL's or IUL's lapse trigger and grace period,
// the monthly conversion, a traditional product's premium month); a
// whole life's lapses on extended term; dynamic lapse, a sub-page under
// its master switch; then one read-back for the section (describeLapse).
// The browser's widgets are web/lapse.js.

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// The lapse block's keys.
const (
	lapseRatesKey    = "lapse.rates_by_policy_year"
	lapseScalarKey   = "lapse.scalar"
	lapseAdditiveKey = "lapse.additive"
	lapseSkewKey     = "lapse.skew_by_policy_year"
	lapseDynamicKey  = "lapse.dynamic"
	lapseMonthlyKey  = "lapse.monthly_conversion"
	lapseDueDateKey  = "lapse.on_due_date"
)

// lapseBlockKeys are the keys of the lapse block the read-back reads, in
// the block's order: the rates table (SPEC_E2b) beside the rates it
// replaces.
// dynamicLapseParts are dynamic lapse's inner keys, as its sub-page
// names them.
var dynamicLapseParts = []itemPart{
	{"market_rate", "Dynamic lapse market rate"}, {"sensitivity", "Dynamic lapse sensitivity"},
	{"floor", "Dynamic lapse floor"}, {"cap", "Dynamic lapse cap"},
}

var lapseBlockKeys = []string{lapseRatesKey, lapseTableKey, lapseScalarKey, lapseAdditiveKey, lapseSkewKey, lapseDynamicKey}

// widgetLapseRates draws the base rates (the grid, or the table they are
// imported as), widgetLapseSkew the shock's share by policy year (the grid,
// its columns headed with each plan's surrender charge length),
// widgetDynamicLapse the dynamic lapse sub-page's groups and
// widgetRateTableColumns a rate table's columns on its table page
// (web/lapse.js, web/ratetable.js).
const (
	widgetLapseRates       = "lapse_rates"
	widgetLapseSkew        = "lapse_skew"
	widgetDynamicLapse     = "dynamic_lapse"
	widgetRateTableColumns = "rate_table_columns"
)

// The Lapse section's sub-pages: dynamic lapse, and the rates table's
// full-width page.
const (
	subDynamicLapse = "dynamic"
	subLapseTable   = "rates_table"
)

// lapseSCYearsKey is the describer of the surrender charge's length by the
// value of the field it varies by (the shock grid's column headings,
// "UL100 · 10-year SC"); dynamicLapseSummaryKey the dynamic lapse row's
// small line.
const (
	lapseSCYearsKey        = "lapse:sc_years"
	dynamicLapseSummaryKey = "summary:lapse.dynamic"
)

// widgetDescribers are the block describers a widget asks itself, by
// widget (TestDescriberCoverage).
var widgetDescribers = map[string][]string{widgetLapseSkew: {lapseSCYearsKey}}

// lapseNoun is what the section calls its exits: surrenders on a deferred
// annuity, lapses elsewhere.
func lapseNoun(product string) (plural, verb string) {
	if product == projection.ProductFDA || product == projection.ProductFIA {
		return "Surrenders", "surrender"
	}
	return "Lapses", "lapse"
}

// lapseULPrefix is the block prefix of a UL's or IUL's lapse trigger and
// grace period ("" for a product with none).
func lapseULPrefix(product string) string {
	switch product {
	case projection.ProductUL:
		return ulPrefix
	case projection.ProductIUL:
		return iulPrefix
	}
	return ""
}

// lapseMovedKeys are the keys When a policy lapses draws for product, in
// its order (moved from Modeling): the read-back reads them too.
func lapseMovedKeys(product string) []string {
	var out []string
	if p := lapseULPrefix(product); p != "" {
		out = append(out, p+"lapse_trigger", p+"net_cash_value_trigger_from_policy_year", p+"grace_period_months")
	}
	out = append(out, lapseMonthlyKey)
	if lapseTraditional(product) {
		out = append(out, lapseDueDateKey)
	}
	return out
}

// lapseTraditional: a product with premium due dates to lapse on.
func lapseTraditional(product string) bool {
	switch product {
	case projection.ProductWholeLife, projection.ProductPreneed, projection.ProductTerm, projection.ProductEndowment:
		return true
	}
	return false
}

// lapseDynamic: a product with dynamic lapse.
func lapseDynamic(product string) bool {
	switch product {
	case projection.ProductUL, projection.ProductIUL, projection.ProductFIA, projection.ProductFDA:
		return true
	}
	return false
}

// lapseExtendedTerm: a product whose extended term policies lapse at
// rates of their own (paid_up_lapse).
func lapseExtendedTerm(product string) bool {
	switch product {
	case projection.ProductWholeLife, projection.ProductPreneed, projection.ProductTerm:
		return true
	}
	return false
}

// scKeysOf are the keys holding product's surrender charge schedule, which
// the shock grid's headings read (lapseSCYears).
func scKeysOf(product string) []string {
	switch product {
	case projection.ProductFDA:
		return []string{fdaContract + "surrender_charge_by_policy_year"}
	case projection.ProductFIA:
		return []string{fiaContract + "surrender_charge_by_policy_year"}
	case projection.ProductISWL:
		return []string{"interest_sensitive_whole_life.surrender_charge_by_policy_year", "interest_sensitive_whole_life.surrender_charge_per_1000.table"}
	}
	if p := lapseULPrefix(product); p != "" {
		return []string{p + "surrender_charge_per_1000.table"}
	}
	return nil
}

// lapseSection is product's Lapse page (Surrenders on a deferred annuity),
// its groups by product (UI01_4a's table).
func lapseSection(product string) layoutSection {
	plural, verb := lapseNoun(product)
	noun := strings.TrimSuffix(plural, "s")
	lower := strings.ToLower(plural)
	blocks := []layoutBlock{
		{Heading: "Base rates", Items: []layoutItem{
			blankStart(lapseRatesKey).label(noun+" rate, by policy year").column(noun+" rate").varied().rows(widgetLapseRates, lapseTableKey),
			field(lapseTableKey), // drawn by the rates' widget; on its own while searching
			field(lapseScalarKey).label("Scale").unitAs("× rates").muted().varied(),
			field(lapseAdditiveKey).label("Addition").unitAs("rate / year").muted().varied(),
		}},
		{Heading: "Shock " + strings.ToLower(noun), Items: []layoutItem{
			pageSwitch("skew", layoutItem{Kind: itemField, Key: lapseSkewKey, Fields: scKeysOf(product)}.
				label("Share of the year's "+lower+" in its first month, by policy year").column("Share").varied().rows(widgetLapseSkew)).
				label("Shock " + strings.ToLower(noun) + " at an anniversary").quiet(),
		}},
	}
	when := []layoutItem{}
	if p := lapseULPrefix(product); p != "" {
		when = append(when,
			field(p+"lapse_trigger").options(choiceItem{Value: string(assumptions.LapseOnAccountValue), Label: "Account value"}, choiceItem{Value: string(assumptions.LapseOnNetCashValue), Label: "Net cash value"}),
			field(p+"net_cash_value_trigger_from_policy_year").label("Net cash value from policy year").indented().varied().when(valueIs(p+"lapse_trigger", string(assumptions.LapseOnNetCashValue))),
			field(p+"grace_period_months").varied())
	}
	when = append(when, field(lapseMonthlyKey).label(plural+" within the year").options(choiceItem{Value: "exponential", Label: "Exponential"}, choiceItem{Value: "udd", Label: "UDD"}))
	if lapseTraditional(product) {
		when = append(when, field(lapseDueDateKey).label(plural+" in a premium month").options(choiceItem{Value: "after_premium", Label: "After premium"}, choiceItem{Value: "before_premium", Label: "Before premium"}))
	}
	blocks = append(blocks, layoutBlock{Heading: "When a policy " + verb + "s", Items: when})
	if lapseExtendedTerm(product) {
		onETI := etiElected()
		blocks = append(blocks, layoutBlock{Heading: "Extended term", Items: []layoutItem{
			field("paid_up_lapse.rates_by_policy_year").label("Lapse on extended term, by policy year").column("Lapse rate").varied().when(onETI),
			field("paid_up_lapse.scalar").label("Scale").unitAs("× rates").muted().varied().when(onETI),
			field("paid_up_lapse.additive").label("Addition").unitAs("rate / year").muted().varied().when(onETI),
		}})
	}
	if lapseDynamic(product) {
		blocks = append(blocks,
			layoutBlock{Heading: "Dynamic lapse", Items: []layoutItem{subRow(subDynamicLapse)}},
			layoutBlock{Heading: "Dynamic lapse", Items: []layoutItem{masterChunk("dynamic_lapse", field(lapseDynamicKey).groups(widgetDynamicLapse).parts(dynamicLapseParts...))}}.
				sub(subDynamicLapse).switched("dynamic_lapse").summary(dynamicLapseSummaryKey))
	}
	keys := append(slices.Clone(lapseBlockKeys), lapseMovedKeys(product)...)
	if !lapseDynamic(product) {
		keys = slices.DeleteFunc(keys, func(k string) bool { return k == lapseDynamicKey })
	}
	blocks = append(blocks, readBackBlock(lapseRatesKey, keys...),
		layoutBlock{Heading: noun + " rates", Sub: subLapseTable, TableOf: lapseTableKey, Items: []layoutItem{view(lapseTableKey, widgetRateTableColumns)}})
	s := section(secLapse, quietAll(blocks)...)
	if product == projection.ProductFDA || product == projection.ProductFIA {
		s = s.titled("Surrenders")
	}
	return s
}

// describeLapse is the Lapse (Surrenders) section's read-back: value holds
// the section's keys (lapseBlockKeys and lapseMovedKeys) as the page holds
// them, by full key; a value that is not such a map is the field's own
// (key's).
func describeLapse(_ assumptionField, product string, value any, key string) described {
	return describeLapseAt(product, value, key, "")
}

// describeLapseIn is describeLapse with the document's path: its rates
// table is read relative to it.
func describeLapseIn(_ assumptionField, product string, value any, key, path string) described {
	return describeLapseAt(product, value, key, path)
}

// describeLapseAt is describeLapse with the document's path (a rates
// table's base; "" for none).
func describeLapseAt(product string, value any, key, path string) described {
	out := described{Errors: []describeError{}}
	vals, _ := value.(map[string]any)
	if vals == nil || !slices.ContainsFunc(lapseBlockKeys, func(k string) bool { _, ok := vals[k]; return ok }) {
		vals = map[string]any{key: value}
	}
	dynamic := productTakes(lapseDynamicKey, product)
	var yml strings.Builder
	var msgs []string
	for _, k := range append(slices.Clone(lapseBlockKeys), lapseMonthlyKey, lapseDueDateKey) {
		v := vals[k]
		if v == nil || k == lapseDynamicKey && !dynamic || k == lapseTableKey {
			continue // the table: its words are the check's file's (rateTableWords)
		}
		f, _ := fieldByKey(k)
		text, err := emitField(f, v, "", "")
		if errors.Is(err, errOmit) {
			continue
		}
		if err != nil {
			msgs = append(msgs, k+": "+uiErr(err))
			continue
		}
		fmt.Fprintf(&yml, "%s:%s\n", strings.TrimPrefix(k, "lapse."), text)
	}
	if vals[lapseRatesKey] == nil {
		fmt.Fprintf(&yml, "rates_by_policy_year: []\n")
	}
	if len(msgs) == 0 {
		l, err := assumptions.ReadLapse([]byte(yml.String()))
		if err != nil {
			msgs = splitErr(err)
		} else {
			if file, _ := tableValue(vals[lapseTableKey]); file != "" {
				out.Text = lapseTableWords(l, vals, product, dynamic, path)
			} else {
				out.Text = lapseWords(l, vals, product, dynamic)
			}
			if w := lapseWhenWords(vals, product); w != "" {
				out.Text += " " + w
			}
		}
	}
	out.Errors = errorsAt("lapse", msgs)
	return out
}

// lapseWords puts a read lapse block in words: the rates and the shock's
// share (rule by rule when they vary by policy), the scale and addition
// when not neutral, then dynamic lapse when the product takes it.
func lapseWords(l *assumptions.LapseBlock, vals map[string]any, product string, dynamic bool) string {
	noun, verb := lapseNoun(product)
	var parts []string
	ws := l.Rates.Values()
	rules, _ := decodeRules(vals[lapseRatesKey])
	// A zero schedule still lapses when an addition is given (the engine's
	// rate is the schedule × the scale + the addition).
	added := !l.Additive.IsFlat() || firstOr0(l.Additive.Values()) != 0
	from, one := oneSource(l.Rates)
	switch {
	case one:
		parts = append(parts, noun+" run at yearly rates "+readWords(from, shareWord)+".")
	case l.Rates.IsFlat():
		parts = append(parts, ratesWords(noun, verb, listAt(ws, 0), added))
	case len(ws) == len(rules):
		for i, r := range rules {
			cond, err := emitWhen(r.When)
			if err != nil {
				cond = ""
			}
			parts = append(parts, whenWords(cond)+": "+lowerLead(ratesWords(noun, verb, ws[i], added)))
		}
	default:
		parts = append(parts, noun+" vary by policy, on rules of their own.")
	}
	parts = append(parts, skewWords(l, vals, noun, verb))
	if adj := adjustWords(l); adj != "" {
		parts = append(parts, adj)
	}
	if dynamic {
		parts = append(parts, dynamicWords(l.Dynamic, strings.ToLower(noun)))
	}
	return strings.Join(parts, " ")
}

// lapseTableWords puts a lapse block reading its rates from a table in
// words: the table's (rateTableWords), then the scale and addition on top
// ("Then × 1, + 0."), the shock's share, and dynamic lapse when the
// product takes it.
func lapseTableWords(l *assumptions.LapseBlock, vals map[string]any, product string, dynamic bool, path string) string {
	noun, verb := lapseNoun(product)
	what := "Lapse rates"
	if noun == "Surrenders" {
		what = "Surrender rates"
	}
	parts := []string{rateTableWords(what, "after its last year a policy keeps its last year's rate", vals[lapseTableKey], lapseTableKey, path)}
	scale, add := variesWords(l.Scalar, "a scale", lapseNum), variesWords(l.Additive, "an addition", shareWord)
	if l.Scalar.IsFlat() {
		scale = lapseNum(firstOr0(l.Scalar.Values()))
	}
	if l.Additive.IsFlat() {
		add = shareWord(firstOr0(l.Additive.Values()))
	}
	parts = append(parts, "Then × "+scale+", + "+add+".", skewWords(l, vals, noun, verb))
	if dynamic {
		parts = append(parts, dynamicWords(l.Dynamic, strings.ToLower(noun)))
	}
	return strings.Join(parts, " ")
}

// skewWords is the shock lapse in words: the share of each policy year's
// lapses that falls in its first month ("0.4 of year 11's lapses fall in
// its first month."), rule by rule when it varies by policy; "No shock
// lapse at an anniversary." for none.
func skewWords(l *assumptions.LapseBlock, vals map[string]any, noun, verb string) string {
	ss := l.Skew.Values()
	none := "No shock " + verb + " at an anniversary."
	if l.Skew.IsFlat() {
		if w := skewShareWords(listAt(ss, 0), strings.ToLower(noun)); w != "" {
			return w
		}
		return none
	}
	if from, ok := oneSource(l.Skew); ok {
		return "The share of a year's " + strings.ToLower(noun) + " in its first month is " + readWords(from, shareWord) + "."
	}
	rules, _ := decodeRules(vals[lapseSkewKey])
	if len(rules) != len(ss) {
		return "The share of a year's " + strings.ToLower(noun) + " in its first month varies by policy."
	}
	if !slices.ContainsFunc(ss, func(s []float64) bool { return !allZeros(s) }) {
		return none
	}
	var parts []string
	for i, r := range rules {
		cond, err := emitWhen(r.When)
		if err != nil {
			cond = ""
		}
		w := skewShareWords(ss[i], strings.ToLower(noun))
		if w == "" {
			w = none
		}
		parts = append(parts, whenWords(cond)+", "+lowerLead(w))
	}
	return strings.Join(parts, " ")
}

// skewShareWords are a skew's shares in words: "0.4 of year 11's lapses fall
// in its first month." ("" for none).
func skewShareWords(s []float64, noun string) string {
	var at []string
	for i, x := range s {
		if x != 0 {
			at = append(at, shareWord(x)+" of year "+strconv.Itoa(i+1)+"'s")
		}
	}
	switch len(at) {
	case 0:
		return ""
	case 1:
		return strings.ToUpper(at[0][:1]) + at[0][1:] + " " + noun + " fall in its first month."
	}
	return strings.ToUpper(at[0][:1]) + joinAnd(at)[1:] + " " + noun + " fall in their first month."
}

// lapseWhenWords are When a policy lapses in words, each only when it is
// not the default: a UL's or IUL's lapse trigger and grace period ("A
// policy lapses 2 months after its net cash value runs out."), the monthly
// conversion and the premium month.
func lapseWhenWords(vals map[string]any, product string) string {
	text := func(k string) string {
		v, ok := pageSingle(vals[k])
		if !ok || v == nil {
			return ""
		}
		return strings.TrimSpace(fmt.Sprint(v))
	}
	// varies: a number of several rules, or read from the in-force file.
	varies := func(k string) bool {
		_, ok := pageSingle(vals[k])
		return !ok
	}
	var parts []string
	if p := lapseULPrefix(product); p != "" {
		what := "account value"
		if text(p+"lapse_trigger") == string(assumptions.LapseOnNetCashValue) {
			what = "net cash value"
		}
		when := "as soon as its " + what + " runs out"
		if varies(p + "grace_period_months") {
			when = "after a grace period that varies by policy once its " + what + " runs out"
		} else if g, err := yamlx.ParseFinite(text(p + "grace_period_months")); err == nil && g > 0 {
			when = lapseNum(g) + " months after its " + what + " runs out"
			if g == 1 {
				when = "1 month after its " + what + " runs out"
			}
		}
		w := "A policy lapses " + when
		if what == "net cash value" {
			if varies(p + "net_cash_value_trigger_from_policy_year") {
				w += " from a policy year that varies by policy; before it, only when its account value does"
			} else if y, err := yamlx.ParseFinite(text(p + "net_cash_value_trigger_from_policy_year")); err == nil && y > 1 {
				w += " from policy year " + lapseNum(y) + "; before it, only when its account value does"
			}
		}
		parts = append(parts, w+".")
	}
	noun, _ := lapseNoun(product)
	if text(lapseMonthlyKey) == "udd" {
		parts = append(parts, noun+" are spread evenly through the year (UDD).")
	}
	if text(lapseDueDateKey) == "before_premium" {
		parts = append(parts, noun+" in a premium month come before its premium.")
	}
	return strings.Join(parts, " ")
}

// listAt is a list's i-th list, or none.
func listAt(xs [][]float64, i int) []float64 {
	if i < len(xs) {
		return xs[i]
	}
	return nil
}

// sameWhens reports whether two rule lists hold the same conditions in the
// same order.
func sameWhens(a, b []rule) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		ca, _ := emitWhen(a[i].When)
		cb, _ := emitWhen(b[i].When)
		if ca != cb {
			return false
		}
	}
	return true
}

// lowerLead is s with its first letter lower case, after a rule's
// condition.
func lowerLead(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// ratesWords are the rates by policy year in words ("Surrenders run at
// 0.02 per year in years 1–7, then 0.08 per year."); blank or all 0 is "No
// policy lapses or surrenders." (SPEC_E1b), or a 0% base when an addition
// is given (added).
func ratesWords(noun, verb string, w []float64, added bool) string {
	switch {
	case allZeros(w) && added:
		return noun + " run at 0% per year before the addition."
	case allZeros(w):
		return "No policy lapses or surrenders."
	}
	return noun + " run at " + yearRuns(w) + "."
}

// yearRuns is a rate list by policy year (the last repeats) in words, equal
// years together: "0.02 per year in years 1–7, then 0.08 per year"; three
// or more years in a row each its own rate on one line ("0.02, 0.025 and
// 0.03 per year in years 1–3"); one value is "0.05 per year in every
// year".
func yearRuns(xs []float64) string {
	if len(xs) == 0 {
		return "0 per year in every year"
	}
	type run struct {
		from, to int
		x        float64
	}
	var runs []run
	for i, x := range xs {
		if n := len(runs); n > 0 && lapseNum(runs[n-1].x) == lapseNum(x) {
			runs[n-1].to = i + 1
			continue
		}
		runs = append(runs, run{i + 1, i + 1, x})
	}
	last := runs[len(runs)-1]
	if len(runs) == 1 {
		return shareWord(last.x) + " per year in every year"
	}
	years := func(from, to int) string {
		if to > from {
			return "years " + strconv.Itoa(from) + "–" + strconv.Itoa(to)
		}
		return "year " + strconv.Itoa(from)
	}
	var parts []string
	body := runs[:len(runs)-1]
	for i := 0; i < len(body); {
		j := i
		for j < len(body) && body[j].from == body[j].to {
			j++
		}
		if j-i >= 3 {
			var xs []string
			for _, r := range body[i:j] {
				xs = append(xs, shareWord(r.x))
			}
			parts = append(parts, strings.Join(xs[:len(xs)-1], ", ")+" and "+xs[len(xs)-1]+" per year in "+years(body[i].from, body[j-1].to))
			i = j
			continue
		}
		parts = append(parts, shareWord(body[i].x)+" per year in "+years(body[i].from, body[i].to))
		i++
	}
	return strings.Join(parts, ", ") + ", then " + shareWord(last.x) + " per year"
}

func allZeros(xs []float64) bool {
	for _, x := range xs {
		if x != 0 {
			return false
		}
	}
	return true
}

// lapseNum is a rate as the page types it, a decimal, rounded to 10
// decimals (a base rate read back from a shock year).
func lapseNum(x float64) string {
	return minus(strconv.FormatFloat(math.Round(x*1e10)/1e10, 'f', -1, 64))
}

// adjustWords says what the scale and addition do when either is not
// neutral ("" when both are).
func adjustWords(l *assumptions.LapseBlock) string {
	var parts []string
	if !l.Scalar.IsFlat() {
		parts = append(parts, "multiplied by "+variesWords(l.Scalar, "a scale", lapseNum))
	} else if x := firstOr0(l.Scalar.Values()); x != 1 {
		parts = append(parts, "multiplied by "+lapseNum(x))
	}
	if !l.Additive.IsFlat() {
		parts = append(parts, "added to by "+variesWords(l.Additive, "an addition", shareWord))
	} else if x := firstOr0(l.Additive.Values()); x != 0 {
		parts = append(parts, "added to by "+shareWord(x))
	}
	if len(parts) == 0 {
		return ""
	}
	return "Every year's rate is " + strings.Join(parts, ", then ") + "."
}

func firstOr0(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	return xs[0]
}

// dynamicWords is dynamic lapse in words: off, or on with its market
// rate and the multiple's limits.
func dynamicWords(d assumptions.Varying[*assumptions.DynamicLapse], noun string) string {
	if !d.IsSet() {
		return "Dynamic lapse is off."
	}
	text := "Dynamic lapse is on: " + noun + " rise when market rates are higher than the credited rate"
	if ds := d.Values(); d.IsFlat() && len(ds) == 1 && ds[0] != nil {
		x := ds[0]
		return text + " (the market rate is " + creditWords(x.Market) + "), by a multiple " + multipleLimits(x) + "."
	}
	return text + ", by rules that vary by policy."
}

// multipleLimits are the dynamic multiple's limits in words; a blank cap
// is none (the loader's largest number).
func multipleLimits(d *assumptions.DynamicLapse) string {
	if d.Cap == math.MaxFloat64 {
		return "kept at " + lapseNum(d.Floor) + " or more"
	}
	return "kept between " + lapseNum(d.Floor) + " and " + lapseNum(d.Cap)
}

// dynamicLapseSummary is the dynamic lapse row's small line, the formula
// in words: "1 + 10 × (5-year rate − credited rate), kept between 0.50 and
// 3.00"; "Varies by policy" for rules.
func dynamicLapseSummary(req describeRequest) described {
	out := described{Errors: []describeError{}}
	vals, _ := req.Value.(map[string]any)
	v := vals[lapseDynamicKey]
	if v == nil {
		return out
	}
	f, _ := fieldByKey(lapseDynamicKey)
	text, err := emitField(f, v, "", "")
	if errors.Is(err, errOmit) {
		return out
	}
	if err != nil {
		out.Errors = []describeError{{Key: lapseDynamicKey, Message: uiErr(err)}}
		return out
	}
	l, err := assumptions.ReadLapse([]byte("rates_by_policy_year: []\ndynamic:" + text + "\n"))
	if err != nil {
		out.Errors = errorsAt("lapse", splitErr(err))
		return out
	}
	ds := l.Dynamic.Values()
	if !l.Dynamic.IsFlat() || len(ds) != 1 || ds[0] == nil {
		out.Text = "Varies by policy"
		return out
	}
	d := ds[0]
	market := shareWord(d.Market.Rate)
	if d.Market.Tenor != "" {
		market = tenorWords(d.Market.Tenor) + " rate"
		if d.Market.Scalar != 0 && d.Market.Scalar != 1 {
			market = lapseNum(d.Market.Scalar) + " × " + market
		}
		if d.Market.Spread != 0 {
			market += " + " + shareWord(d.Market.Spread)
		}
	}
	out.Text = "1 + " + lapseNum(d.Sensitivity) + " × (" + market + " − credited rate), " + multipleLimits(d)
	return out
}

// lapseSCYears is the surrender charge's length by the values of one
// field (the shock grid's column headings): req.Value holds "by" (the
// field the grid varies by), "values" (its values) and the product's
// surrender charge keys (scKeysOf) as the page holds them. Parts holds
// "10-year SC" by value, for the values whose rule names the field (none
// when the charge does not vary by it); a charge per 1,000 reads its
// table's last year with a charge (relative to req.Path).
func lapseSCYears(req describeRequest) described {
	out := described{Errors: []describeError{}, Parts: map[string]string{}}
	vals, _ := req.Value.(map[string]any)
	by, _ := vals["by"].(string)
	wants, _ := vals["values"].([]any)
	if by == "" {
		return out
	}
	for _, k := range scKeysOf(req.Product) {
		rules, err := decodeRules(vals[k])
		if err != nil || !slices.ContainsFunc(rules, func(r rule) bool { _, ok := r.When[by]; return ok }) {
			continue
		}
		table := strings.HasSuffix(k, ".table")
		for _, w := range wants {
			want := fmt.Sprint(w)
			if _, done := out.Parts[want]; done {
				continue
			}
			r, ok := ruleFor(rules, by, want)
			if !ok {
				continue
			}
			n := -1
			if table {
				if p, _ := r.Value.(string); strings.TrimSpace(p) != "" {
					n = scTableYears(resolve(filepath.Dir(req.Path), strings.TrimSpace(p)))
				}
			} else if xs, ok := r.Value.([]any); ok {
				n = 0
				for i, x := range xs {
					if f, ok := x.(float64); ok && f != 0 {
						n = i + 1
					}
				}
			}
			switch {
			case n > 0:
				out.Parts[want] = strconv.Itoa(n) + "-year SC"
			case n == 0:
				out.Parts[want] = "no SC"
			}
		}
	}
	return out
}

// ruleFor is the first rule a policy whose field by holds want reads,
// among rules naming no other field.
func ruleFor(rules []rule, by, want string) (rule, bool) {
	for _, r := range rules {
		if len(r.When) == 0 {
			return r, true
		}
		c, ok := r.When[by]
		if !ok || len(r.When) > 1 {
			continue
		}
		switch x := c.(type) {
		case []any:
			for _, y := range x {
				if fmt.Sprint(y) == want {
					return r, true
				}
			}
		default:
			if fmt.Sprint(x) == want {
				return r, true
			}
		}
	}
	return rule{}, false
}

// scTableYears is a surrender charge table's last policy year with a
// charge (a standard table: policy_year and rate columns), -1 when it
// cannot be read.
func scTableYears(path string) int {
	raw, err := disk.Read(path)
	if err != nil {
		return -1
	}
	cr := yamlx.NewCSVReader(strings.NewReader(string(raw)))
	cr.FieldsPerRecord = -1
	recs, err := cr.ReadAll()
	if err != nil || len(recs) == 0 {
		return -1
	}
	// A standard table (TB5): the last policy year with a charge.
	col := func(name string) int {
		return slices.IndexFunc(recs[0], func(c string) bool {
			return strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(c, "\ufeff")), name)
		})
	}
	py, rate := col("policy_year"), col("rate")
	if rate < 0 {
		return -1
	}
	n := 0
	for _, r := range recs[1:] {
		if rate >= len(r) {
			continue
		}
		year := 1 // no policy_year column: one charge, every year
		if py >= 0 && py < len(r) {
			if year, err = strconv.Atoi(strings.TrimSpace(r[py])); err != nil {
				continue
			}
		}
		if x, err := yamlx.ParseFinite(strings.TrimSpace(r[rate])); err == nil && x != 0 && year > n {
			n = year
		}
	}
	return n
}

// trimRepeats drops a list's trailing values equal to the one before them
// (the last value repeats).
func trimRepeats(xs []float64) []float64 {
	n := len(xs)
	for n > 1 && xs[n-1] == xs[n-2] {
		n--
	}
	return xs[:n]
}
