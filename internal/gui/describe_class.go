package gui

// The read-backs and formula lines of an asset class's Principal, Coupon,
// Prepayments, Credit and Investment expenses pages (AC3a), beside the
// liability ones (describe.go) and the Holdings, Current balances and
// Classification ones (describe_holdings.go). A class page's read-back or
// formula line (assetExtras: itemReadBack, itemFormula) posts its key, the
// class's name and the page's values of its keys to POST /api/describe;
// the words are made here from those values, read through the loader's
// own rules (assumptions.HoldingRules, so a rule matches a holding as a
// run matches it), and from the class's holdings file read by the
// engine's reader (assets.Read*Holdings), so they say what the engine
// loads. The meaning of each line is the AM series' (AM1c, AM2a, AM2b; the
// field help in assets/mortgage.go and assets/prepayment.go), written
// plainly, with no key names.

import (
	"bufio"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
)

// classContext is what a class page's words read: the class's type and
// name, its holdings as the engine reads them (nil when the file is not
// read; err why), the valuation date and the portfolio's default method
// and name.
type classContext struct {
	typ, name string
	bonds     []assets.Bond
	err       string
	val       time.Time
	method    string
	portfolio string
	// facts are a bond class's counts (describe_bonds.go); nil for any
	// other.
	facts *bondFacts
	// ext is an external class's summary (describe_external.go); nil for
	// any other.
	ext *classSummary
}

// classDescribers are the class pages' read-backs and formula lines, by
// key (assetExtras' items); TestClassDescriberCoverage checks every one a
// class layout draws has one.
var classDescribers = map[string]func(c *classContext, values map[string]any) described{
	cdScheduleFormula:  describeScheduleFormula,
	cdExtensionFormula: describeExtensionFormula,
	cdPrincipal:        describeClassPrincipal,
	cdCouponFormula:    describeCouponFormula,
	cdCoupon:           describeClassCoupon,
	cdPrepayFormula:    describePrepayFormula,
	cdPrepayments:      describeClassPrepayments,
	cdCreditFormula:    describeCreditFormula,
	cdCredit:           describeClassCredit,
	cdExpenses:         describeClassExpenses,
	// A bond class's (describe_bonds.go).
	cdSinkFormula:       describeSinkFormula,
	cdBondPrincipal:     describeBondPrincipal,
	cdBondCouponFormula: describeBondCouponFormula,
	cdCallFormula:       describeCallFormula,
	cdCalls:             describeBondCalls,
	// A tranche's (AC3c, describe_structured.go).
	cdWindowFormula:      describeWindowFormula,
	cdWindows:            describeWindows,
	cdTrancheCallFormula: describeTrancheCallFormula,
}

// describeClass answers a class page's describe request (req.Class the
// class's name, req.Value its keys' values).
func (s *Server) describeClass(fn func(*classContext, map[string]any) described, req describeRequest) (any, error) {
	model := s.modelPath()
	if model == "" {
		return nil, errNoModel
	}
	files := s.files()
	ps, _, err := modelAssets(files, model)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(model)
	c := &classContext{name: req.Class}
	if set := s.runSettings(); set != nil {
		c.val = set.ValuationDate
	}
	found := false
	for _, p := range ps {
		for _, k := range p.Classes {
			if k.Name != req.Class {
				continue
			}
			found = true
			c.typ, c.portfolio, c.method = classTypeOf(dir, k), p.Name, portfolioMethod(dir, p)
			c.bonds, c.err = readClassBonds(files, dir, k, c.typ)
			if isBondType(c.typ) {
				c.facts = summarizeClass(files, dir, k, p, c.val).bonds
			}
			if c.typ == assets.ClassExternal {
				c.ext = summarizeClass(files, dir, k, p, c.val)
			}
		}
	}
	if !found {
		return nil, fmt.Errorf("the model has no asset class %s", req.Class)
	}
	values, _ := req.Value.(map[string]any)
	if values == nil {
		values = map[string]any{}
	}
	d := fn(c, values)
	if d.Errors == nil {
		d.Errors = []describeError{}
	}
	for i := range d.Errors {
		d.Errors[i].Message = plainMessage(d.Errors[i].Message)
	}
	return d, nil
}

// readClassBonds reads class k's holdings file through its format with
// the engine's reader for its record (the records it rejects left out).
func readClassBonds(files Files, dir string, k classForm, typ string) ([]assets.Bond, string) {
	path := resolve(dir, k.File)
	if !files.Exists(path) {
		return nil, "no holdings file yet"
	}
	l, err := assets.LoadLayout(layoutRef(dir, k.Layout))
	if err != nil {
		return nil, uiErr(err)
	}
	f, err := files.Open(path)
	if err != nil {
		return nil, uiErr(err)
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	var bonds []assets.Bond
	switch assets.ClassRecord(typ) {
	case assets.RecordMortgageHoldings:
		bonds, _, err = assets.ReadMortgageHoldings(r, l, nil)
	case assets.RecordStructuredHoldings:
		bonds, _, err = assets.ReadStructuredHoldings(r, l, nil)
	case assets.RecordExternalHoldings:
		bonds, err = assets.ReadExternalHoldings(r, l, nil)
	default:
		bonds, _, err = assets.ReadBondHoldings(r, l, nil)
	}
	if err != nil && len(bonds) == 0 {
		return nil, uiErr(err)
	}
	return bonds, ""
}

// words builds a read-back's runs.
type words []wordPart

func (w *words) say(t string)  { *w = append(*w, wordPart{Text: t}) }
func (w *words) bold(t string) { *w = append(*w, wordPart{Text: t, Bold: true}) }

// done is the words as a described: its runs and their text.
func (w words) done() described {
	var b strings.Builder
	for _, p := range w {
		b.WriteString(p.Text)
	}
	return described{Text: b.String(), Words: []wordPart(w), Errors: []describeError{}}
}

// classField is the asset class file's schema row of key.
func classField(key string) (assumptionField, bool) {
	sch, err := schemaFor(docAssetClass)
	if err != nil {
		return assumptionField{}, false
	}
	for _, f := range sch.Fields {
		if f.Key == key {
			return f, true
		}
	}
	return assumptionField{}, false
}

// holdingRulesOf reads the page's value of a class file key as the loader
// does (HoldingRules of T): set false when the page leaves it blank.
func holdingRulesOf[T any](values map[string]any, key string) (rules assumptions.HoldingRules[T], set bool, err error) {
	f, ok := classField(key)
	v := values[key]
	if !ok || v == nil {
		return rules, false, nil
	}
	raw, err := rawOf(f, v)
	if err != nil || raw == nil {
		return rules, false, err
	}
	if r, ok := raw.(rawYAML); ok {
		raw = r.v
	}
	if t, ok := raw.(yamlText); ok {
		var x any
		if err := yaml.Unmarshal([]byte(t), &x); err != nil {
			return rules, false, err
		}
		raw = x
	}
	b, err := yaml.Marshal(map[string]any{"v": raw})
	if err != nil {
		return rules, false, err
	}
	var doc struct {
		V assumptions.HoldingRules[T] `yaml:"v"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return rules, false, err
	}
	return doc.V, doc.V.IsSet(), nil
}

// classTableOf is the table a class file key reads for every holding (its
// value {from_table: file}), "" when it reads none: such a key's rules
// are its table's, read at load, so holdingRulesOf finds none set.
func classTableOf(values map[string]any, key string) string {
	f, ok := classField(key)
	if !ok || values[key] == nil {
		return ""
	}
	raw, err := rawOf(f, values[key])
	if err != nil {
		return ""
	}
	if r, ok := raw.(rawYAML); ok {
		raw = r.v
	}
	if t, ok := raw.(yamlText); ok {
		var x any
		if yaml.Unmarshal([]byte(t), &x) != nil {
			return ""
		}
		raw = x
	}
	if m, ok := raw.(map[string]any); ok {
		if t, ok := m["from_table"].(string); ok {
			return t
		}
	}
	return ""
}

// holdingOf is a holding as a rule matches it (assets pool.go's).
func holdingOf(b *assets.Bond, portfolio string) assumptions.Holding {
	return assumptions.Holding{ID: b.ID, Kind: b.Kind(), Rating: b.Rating, Sector: b.Class(), Portfolio: portfolio, StatementSchedule: b.StatementSchedule, Attrs: b.Attrs}
}

// flatNumber is a class file key's value when it is one number for every
// holding.
func flatNumber(values map[string]any, key string) (float64, bool) {
	rules, ok := values[key].([]any)
	if !ok || len(rules) != 1 {
		return 0, false
	}
	r, _ := rules[0].(map[string]any)
	if r == nil || r["raw"] != nil {
		return 0, false
	}
	if w, _ := r["when"].(map[string]any); len(w) > 0 {
		return 0, false
	}
	x, err := num(r["value"])
	return x, err == nil
}

// bps is a rate in basis points: 0.0012 is "12 bps".
func bps(x float64) string {
	v := math.Round(x*1e5) / 10
	if v == math.Trunc(v) {
		return fmt.Sprintf("%.0f bps", v)
	}
	return fmt.Sprintf("%.1f bps", v)
}

// pctWords is a share as a percentage: 0.5 is "50%".
func pctWords(x float64) string {
	v := math.Round(x*1000) / 10
	if v == math.Trunc(v) {
		return fmt.Sprintf("%.0f%%", v)
	}
	return fmt.Sprintf("%.1f%%", v)
}

// noRecords is the words of a class whose holdings are not read.
func (c *classContext) noRecords() described {
	var w words
	if c.err == "no holdings file yet" {
		w.say("No holdings file yet.")
	} else {
		w.say("The holdings file is not read: " + c.err + ".")
	}
	return w.done()
}

// count is n records in words: "1 loan", "412 loans".
func (c *classContext) count(n int) string {
	one, many := classNoun(c.typ)
	if n == 1 {
		return "1 " + one
	}
	return thousands(int64(n)) + " " + many
}

// ---- Principal -------------------------------------------------------------

func describeScheduleFormula(_ *classContext, _ map[string]any) described {
	var w words
	w.say("After the ")
	w.bold("interest-only months")
	w.say(", each payment is level over the ")
	w.bold("amortisation months")
	w.say(". The balance left at ")
	w.bold("maturity")
	w.say(" is paid as a balloon.")
	return w.done()
}

// extensionTerm is a balloon extension key's value in the formula: its one
// number as typed, else words for it (a value by holding, or blank). The
// last is true for a blank.
func extensionTerm(values map[string]any, key, blank, holding string) (string, bool, bool) {
	if x, ok := flatNumber(values, key); ok {
		return fmtNum(x), true, false
	}
	if !rulesBlank(values[key]) {
		return "each " + holding + "'s own " + blank, false, false
	}
	return "the " + blank, false, true
}

// rulesBlank is whether a class file key's value as the page sends it is
// blank: absent, empty, or a rule list whose every rule has no condition,
// no typed text and no value (the source field's payload when blank).
func rulesBlank(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		for _, r := range x {
			m, ok := r.(map[string]any)
			if !ok {
				return false
			}
			if w, _ := m["when"].(map[string]any); len(w) > 0 {
				return false
			}
			if !rulesBlank(m["raw"]) || !rulesBlank(m["value"]) {
				return false
			}
		}
		return true
	}
	return false
}

func describeExtensionFormula(c *classContext, values map[string]any) described {
	holding := "loan"
	if structuredType(c.typ) {
		holding = "tranche"
	}
	share, sb, s0 := extensionTerm(values, "extension.share", "share", holding)
	months, mb, m0 := extensionTerm(values, "extension.months", "months", holding)
	trigger, tb, t0 := extensionTerm(values, "extension.trigger", "trigger", holding)
	var w words
	part := func(t string, b bool) {
		if b {
			w.bold(t)
		} else {
			w.say(t)
		}
	}
	// A CMBS tranche's balloon is its window end (AC3c).
	at, spread, rate, ends := "At a balloon, ", "the loan's market spread", "its note rate", "A balloon"
	if structuredType(c.typ) {
		at, spread, ends = "At the window end, ", "the tranche's market spread", "A tranche"
	}
	w.say(at)
	part(share, sb)
	w.say(" of it extends ")
	part(months, mb)
	if mb || !strings.HasSuffix(months, "months") {
		w.say(" months")
	}
	w.say(" when the scenario rate at the refinance term, plus " + spread + ", is above " + rate + " by at least ")
	part(trigger, tb)
	w.say(". " + ends + " extends once.")
	// A blank among the three: their blank meaning (docmeta.go).
	if s0 || m0 || t0 {
		w.say(" Blank: " + extensionOff + ".")
	}
	return w.done()
}

// frequencyWords are the payments a year in words.
var frequencyWords = map[int]string{12: "monthly", 4: "quarterly", 2: "semi-annually", 1: "annually"}

// scheduledBalloon is the balance a level-payment loan leaves at maturity
// on its schedule, before prepayments and defaults, at its current
// period's rate: the payments after the valuation date as the engine plans
// them (assets mortgage.go planLevel: dates back from maturity in whole
// periods, interest only to origination plus the interest-only months,
// then level over the amortising payments left), the last payment's level
// principal taken off. 0 for a loan that amortises fully by maturity.
func scheduledBalloon(b *assets.Bond, val time.Time) float64 {
	m := b.Mortgage
	if m == nil || b.Frequency <= 0 || val.IsZero() {
		return 0
	}
	step := 12 / b.Frequency
	ioEnd := addMonthsEnd(m.Origination, m.IOMonths)
	total := m.AmortizationMonths / step
	past := 0
	for k := 0; past < total; k++ {
		d := addMonthsEnd(b.Maturity, -k*step)
		if !d.After(ioEnd) {
			break
		}
		if !d.After(val) {
			past++
		}
	}
	n := 0
	for addMonthsEnd(b.Maturity, -n*step).After(val) {
		n++
	}
	if n == 0 {
		return 0
	}
	left := total - past
	bal := b.Par
	i := b.CouponRate / float64(b.Frequency)
	share := func(nleft int) float64 {
		switch {
		case nleft <= 0:
			return 0
		case nleft == 1:
			return 1
		case i == 0:
			return 1 / float64(nleft)
		}
		return i/(1-math.Pow(1+i, -float64(nleft))) - i
	}
	for j := 0; j < n; j++ {
		nleft := 0
		if total > 0 && addMonthsEnd(b.Maturity, -(n-1-j)*step).After(ioEnd) {
			nleft = max(left, 1)
			left--
		}
		s := share(nleft)
		if j == n-1 {
			return bal * (1 - s)
		}
		bal -= bal * s
		if s == 1 {
			return 0
		}
	}
	return bal
}

// addMonthsEnd is d moved n months, its day kept within the month (assets
// bond.go addMonths).
func addMonthsEnd(d time.Time, n int) time.Time {
	first := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, d.Location()).AddDate(0, n, 0)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(d.Day(), last)-1)
}

func describeClassPrincipal(c *classContext, values map[string]any) described {
	if c.bonds == nil {
		return c.noRecords()
	}
	var w words
	byFreq := map[int]int{}
	partIO, fullIO := 0, 0
	balloon := 0.0
	for i := range c.bonds {
		b := &c.bonds[i]
		byFreq[b.Frequency]++
		if m := b.Mortgage; m != nil {
			switch {
			case m.AmortizationMonths == 0 || !addMonthsEnd(m.Origination, m.IOMonths).Before(b.Maturity):
				fullIO++
			case m.IOMonths > 0:
				partIO++
			}
		}
		balloon += scheduledBalloon(b, c.val)
	}
	freqs := make([]int, 0, len(byFreq))
	for f := range byFreq {
		freqs = append(freqs, f)
	}
	sort.Slice(freqs, func(i, j int) bool {
		return byFreq[freqs[i]] > byFreq[freqs[j]] || byFreq[freqs[i]] == byFreq[freqs[j]] && freqs[i] > freqs[j]
	})
	for i, f := range freqs {
		switch {
		case i == 0:
		case i == len(freqs)-1:
			w.say(" and ")
		default:
			w.say(", ")
		}
		fw := frequencyWords[f]
		if fw == "" {
			fw = fmt.Sprintf("%d times a year", f)
		}
		w.bold(thousands(int64(byFreq[f])))
		if i == 0 {
			one, many := classNoun(c.typ)
			if byFreq[f] == 1 {
				w.say(" " + one + " pays " + fw)
			} else {
				w.say(" " + many + " pay " + fw)
			}
			continue
		}
		w.say(" " + fw)
	}
	w.say(". ")
	switch {
	case partIO == 0 && fullIO == 0:
		w.say("None is interest only. ")
	default:
		n := func(x int) string {
			if x == 0 {
				return "none"
			}
			return thousands(int64(x))
		}
		w.bold(upperFirst(n(partIO)))
		w.say(" " + map[bool]string{true: "is interest only for part of its term", false: "are interest only for part of their term"}[partIO == 1] + " and ")
		w.bold(n(fullIO))
		w.say(" to maturity. ")
	}
	if balloon > 0.005 {
		w.bold(moneyWords(balloon))
		w.say(" is due as balloons at maturity, on the schedule before prepayments and defaults")
	} else {
		w.say("No balloon is due at maturity: every loan amortises fully")
	}
	share, sok := flatNumber(values, "extension.share")
	months, mok := flatNumber(values, "extension.months")
	trigger, tok := flatNumber(values, "extension.trigger")
	switch {
	case sok && mok && tok:
		w.say("; ")
		w.bold(pctWords(share))
		w.say(" of a balloon extends ")
		w.bold(fmtNum(months) + " months")
		w.say(" when refinancing rates are ")
		w.bold(bps(trigger))
		w.say(" above its note rate.")
	case values["extension.share"] != nil && values["extension.months"] != nil && values["extension.trigger"] != nil:
		w.say("; a share of a balloon extends when refinancing rates are above its note rate, each loan's by its rules.")
	default:
		w.say("; no balloon extends.")
	}
	return w.done()
}

// ---- Coupon ----------------------------------------------------------------

func describeCouponFormula(_ *classContext, _ map[string]any) described {
	var w words
	w.say("A floating loan's rate resets at each payment to the scenario rate at its ")
	w.bold("index tenor")
	w.say(" plus its ")
	w.bold("spread")
	w.say(", within its ")
	w.bold("floor")
	w.say(" and ")
	w.bold("cap")
	w.say(", and its payment is re-solved at each reset.")
	return w.done()
}

func describeClassCoupon(c *classContext, _ map[string]any) described {
	if c.bonds == nil {
		return c.noRecords()
	}
	floating, fixedPar, fixedRate := 0, 0.0, 0.0
	tenors := map[string]int{}
	for i := range c.bonds {
		b := &c.bonds[i]
		if b.Floating {
			floating++
			tenors[b.Index]++
			continue
		}
		fixedPar += b.Par
		fixedRate += b.Par * b.CouponRate
	}
	var w words
	fixed := len(c.bonds) - floating
	w.bold(c.count(fixed))
	w.say(" " + map[bool]string{true: "is", false: "are"}[fixed == 1] + " fixed")
	if fixedPar > 0 {
		w.say(", at an average note rate of ")
		w.bold(pctWords(fixedRate / fixedPar))
		w.say(" weighted by balance")
	}
	w.say("; ")
	w.bold(thousands(int64(floating)))
	w.say(" " + map[bool]string{true: "is", false: "are"}[floating == 1] + " floating")
	if floating > 0 {
		var ts []string
		for t := range tenors {
			if t != "" {
				ts = append(ts, t)
			}
		}
		sort.Strings(ts)
		if len(ts) > 0 {
			w.say(", on the " + listWords(ts) + " rate")
		}
	}
	w.say(".")
	return w.done()
}

// ---- Prepayments -----------------------------------------------------------

func describePrepayFormula(_ *classContext, _ map[string]any) described {
	var w words
	w.say("After any ")
	w.bold("lockout")
	w.say(", loans prepay at the ")
	w.bold("CPR")
	w.say(" on their payment dates. A prepayment lowers every remaining payment in proportion, balloon included. ")
	w.bold("Penalties")
	w.say(" received are investment income; yield maintenance is the value of the coupon above the scenario rate at the remaining term, on the prepaid balance. Defeased loans are treated as not prepaying. The rate does not move with interest rates.")
	return w.done()
}

// classValueWords are the class describers' words for a list value of a
// class key, read wherever the value is said (valueText): a CPR by loan
// year, the default multiplier by projection year.
var classValueWords = map[string]func([]float64) string{
	"prepayment.cpr": cprWords,
	"defaults.scalar_by_projection_year": func(xs []float64) string {
		a, b := scalarWords(xs)
		return a + b
	},
}

// cprWords is a CPR by loan year in words: "0 in loan year 1, 2% in year
// 2, 5% from year 3"; one rate "5% in every loan year".
func cprWords(xs []float64) string {
	if len(xs) == 0 {
		return "0 in every loan year: every loan is held to maturity"
	}
	rate := func(x float64) string {
		if x == 0 {
			return "0"
		}
		return pctWords(x)
	}
	if len(xs) == 1 {
		return rate(xs[0]) + " in every loan year"
	}
	var parts []string
	for i, x := range xs {
		year := "year "
		if i == 0 {
			year = "loan year "
		}
		if i == len(xs)-1 {
			parts = append(parts, fmt.Sprintf("%s from year %d", rate(x), i+1))
			break
		}
		parts = append(parts, fmt.Sprintf("%s in %s%d", rate(x), year, i+1))
	}
	return listWordsComma(parts)
}

// listWordsComma joins items with commas only.
func listWordsComma(items []string) string { return strings.Join(items, ", ") }

func describeClassPrepayments(c *classContext, values map[string]any) described {
	var w words
	tabled := classTableOf(values, "prepayment.cpr")
	_, set, err := holdingRulesOf[assumptions.YearList](values, "prepayment.cpr")
	if err != nil && tabled == "" {
		d := described{Errors: []describeError{{Key: "prepayment.cpr", Message: uiErr(err)}}}
		return d
	}
	if tabled != "" {
		w.say("Loans prepay at the CPR in ")
		w.bold(filepath.Base(tabled))
		w.say(" (a loan with no row there is held to maturity)")
	} else if !set {
		w.say("Loans prepay at ")
		w.bold("0")
		w.say(": every loan is held to maturity")
	} else if one, ok := oneYearList(values); ok {
		w.say("Loans prepay at ")
		w.bold(cprWords(one))
	} else {
		w.say("Loans prepay at their rules' CPR")
	}
	if c.bonds == nil {
		w.say(".")
		return w.done()
	}
	locked := 0
	var latest time.Time
	byPenalty := map[string]int{}
	for i := range c.bonds {
		m := c.bonds[i].Mortgage
		if m == nil {
			continue
		}
		if !m.Lockout.IsZero() && m.Lockout.After(c.val) {
			locked++
			if m.Lockout.After(latest) {
				latest = m.Lockout
			}
		}
		p := m.Penalty
		if p == "" {
			p = assets.PenaltyNone
		}
		byPenalty[p]++
	}
	w.say(". ")
	if locked == 0 {
		w.say("No loan is locked out at the valuation date")
	} else {
		w.bold(c.count(locked))
		w.say(" " + map[bool]string{true: "is", false: "are"}[locked == 1] + " locked out at the valuation date, until ")
		w.bold(latest.Format("2006-01-02"))
		w.say(" at the latest")
	}
	var parts []string
	for _, o := range penaltyOptions {
		if n := byPenalty[o.Value]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %s", thousands(int64(n)), strings.ToLower(o.Label)))
		}
	}
	if len(parts) > 0 {
		w.say(". Penalties: " + listWordsComma(parts))
	}
	w.say(".")
	return w.done()
}

// oneYearList is the CPR when it is one list for every loan (a number is
// a list of one).
func oneYearList(values map[string]any) ([]float64, bool) {
	rules, ok := values["prepayment.cpr"].([]any)
	if !ok || len(rules) != 1 {
		return nil, false
	}
	r, _ := rules[0].(map[string]any)
	if r == nil || r["raw"] != nil {
		return nil, false
	}
	if w, _ := r["when"].(map[string]any); len(w) > 0 {
		return nil, false
	}
	switch v := r["value"].(type) {
	case []any:
		out := make([]float64, 0, len(v))
		for _, x := range v {
			n, err := num(x)
			if err != nil {
				return nil, false
			}
			out = append(out, n)
		}
		return out, true
	default:
		n, err := num(v)
		if err != nil {
			return nil, false
		}
		return []float64{n}, true
	}
}

// ---- Credit ----------------------------------------------------------------

func describeCreditFormula(c *classContext, _ map[string]any) described {
	var w words
	if c.typ == assets.ClassExternal {
		return externalCreditFormula()
	}
	switch c.method {
	case assets.DefaultParDecrement:
		w.say("Each month the ")
		w.bold("net default rate")
		w.say(" × the year's ")
		w.bold("multiplier")
		w.say(", as a monthly rate, comes off the outstanding balance; later payments are made on the smaller balance. The rate is net of recoveries.")
	case assets.DefaultHaircut:
		w.say("Each payment is cut by the chance the holding has defaulted by then, from the ")
		w.bold("net default rate")
		w.say(" × the year's ")
		w.bold("multiplier")
		w.say(". The rate is net of recoveries.")
	default:
		return described{Errors: []describeError{}}
	}
	return w.done()
}

// scalars are the page's default multiplier by projection year (none
// when blank: 1 in every year).
func scalars(values map[string]any) []float64 {
	v, _ := values["defaults.scalar_by_projection_year"].([]any)
	var out []float64
	for _, x := range v {
		n, err := num(x)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

// scalarWords is the multiplier in words: "× 1.5 in year 1 falling to 1
// from year 4", "1 in every year".
func scalarWords(xs []float64) (string, string) {
	if len(xs) == 0 {
		return "", ""
	}
	first, last := xs[0], xs[len(xs)-1]
	if len(xs) == 1 || slices.IndexFunc(xs, func(x float64) bool { return x != first }) < 0 {
		return "× " + fmtNum(first), " in every year"
	}
	verb := "falling"
	if last > first {
		verb = "rising"
	}
	return "× " + fmtNum(first), fmt.Sprintf(" in year 1 %s to %s from year %d", verb, fmtNum(last), len(xs))
}

func describeClassCredit(c *classContext, values map[string]any) described {
	if c.typ == assets.ClassExternal {
		return describeExternalCredit(c, values)
	}
	if t := classTableOf(values, "defaults.rate"); t != "" {
		_, many := classNoun(c.typ)
		var w words
		w.say(upperFirst(many) + " lose principal at the net default rate in ")
		w.bold(filepath.Base(t))
		w.say(" a year; one with no row there loses none to defaults.")
		return w.done()
	}
	rules, set, err := holdingRulesOf[float64](values, "defaults.rate")
	if err != nil {
		return described{Errors: []describeError{{Key: "defaults.rate", Message: uiErr(err)}}}
	}
	_, many := classNoun(c.typ)
	var w words
	xs := scalars(values)
	m1 := 1.0
	if len(xs) > 0 {
		m1 = xs[0]
	}
	if !set {
		w.say(upperFirst(many) + " lose no principal to defaults: the net default rate is blank.")
		return w.done()
	}
	if c.bonds == nil {
		if x, ok := flatNumber(values, "defaults.rate"); ok {
			w.say(upperFirst(many) + " lose principal at a net default rate of ")
			w.bold(bps(x))
			w.say(" a year.")
			return w.done()
		}
		return c.noRecords()
	}
	// The rate each holding takes, by rating; the year's expected loss on
	// today's balance.
	type byRating struct {
		rating string
		rate   float64
	}
	var rated []byRating
	seen := map[string]bool{}
	loss := 0.0
	low, high := math.Inf(1), math.Inf(-1)
	for i := range c.bonds {
		b := &c.bonds[i]
		r := 0.0
		if b.HasDefault {
			r = b.DefaultRate
		} else if rules.Matches(holdingOf(b, c.portfolio)) {
			x, err := rules.ForHolding(holdingOf(b, c.portfolio))
			if err != nil {
				return described{Errors: []describeError{{Key: "defaults.rate", Message: uiErr(err)}}}
			}
			r = x
		}
		loss += b.Par * r * m1
		low, high = math.Min(low, r), math.Max(high, r)
		if !seen[b.Rating] {
			seen[b.Rating] = true
			rated = append(rated, byRating{b.Rating, r})
		}
	}
	sort.Slice(rated, func(i, j int) bool {
		return rated[i].rate < rated[j].rate || rated[i].rate == rated[j].rate && rated[i].rating < rated[j].rating
	})
	w.say(upperFirst(many) + " lose principal at ")
	if one, ok := flatNumber(values, "defaults.rate"); ok {
		w.say("a net default rate of ")
		w.bold(bps(one))
		w.say(" a year")
	} else if len(rated) > 1 && low != high && rated[0].rating != "" && rated[len(rated)-1].rating != "" {
		w.say("their rating's net default rate, from ")
		w.bold(bps(rated[0].rate))
		w.say(" a year for " + rated[0].rating + " to ")
		w.bold(bps(rated[len(rated)-1].rate))
		w.say(" for " + rated[len(rated)-1].rating)
	} else if low == high && len(rated) == 1 && rated[0].rating != "" {
		w.say("the net default rate for " + rated[0].rating + ", ")
		w.bold(bps(low))
		w.say(" a year")
	} else {
		w.say("their rules' net default rate, ")
		w.bold(bps(low))
		if high != low {
			w.say(" to ")
			w.bold(bps(high))
		}
		w.say(" a year")
	}
	if a, b := scalarWords(xs); a != "" {
		w.say(", ")
		w.bold(a)
		w.say(b)
	}
	w.say(". On today's balance, year 1's expected loss is ")
	w.bold(moneyWords(loss))
	w.say(".")
	return w.done()
}

// ---- Investment expenses ---------------------------------------------------

func describeClassExpenses(c *classContext, values map[string]any) described {
	if t := classTableOf(values, "investment_expense"); t != "" {
		var w words
		w.say("Investment expenses are the rates in ")
		w.bold(filepath.Base(t))
		w.say(" a year of book value, taken out of net investment income; a holding with no row there is charged none.")
		return w.done()
	}
	rules, set, err := holdingRulesOf[float64](values, "investment_expense")
	if err != nil {
		return described{Errors: []describeError{{Key: "investment_expense", Message: uiErr(err)}}}
	}
	var w words
	if !set {
		w.say("No investment expense is charged: it is blank.")
		return w.done()
	}
	one, isOne := flatNumber(values, "investment_expense")
	if c.bonds == nil {
		if isOne {
			w.say("Investment expenses are ")
			w.bold(bps(one))
			w.say(" a year of book value, taken out of net investment income.")
			return w.done()
		}
		return c.noRecords()
	}
	total, book := 0.0, 0.0
	for i := range c.bonds {
		b := &c.bonds[i]
		h := holdingOf(b, c.portfolio)
		if !rules.Matches(h) {
			continue
		}
		x, err := rules.ForHolding(h)
		if err != nil {
			return described{Errors: []describeError{{Key: "investment_expense", Message: uiErr(err)}}}
		}
		total += x * b.BookValue
		book += b.BookValue
	}
	w.say("Investment expenses are ")
	switch {
	case isOne:
		w.bold(bps(one))
	case book > 0:
		w.say("on average ")
		w.bold(bps(total / book))
	default:
		w.bold(bps(0))
	}
	w.say(" a year of book value, about ")
	w.bold(moneyWords(total))
	w.say(" in year 1, taken out of net investment income.")
	return w.done()
}
