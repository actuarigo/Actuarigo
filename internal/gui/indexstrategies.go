package gui

// The strategy page's words (SPEC_C2b): an FIA's or IUL's index strategy
// in plain words, read back from the values the page writes through the
// loader (assumptions.ReadStrategy), so the line shows the credit the
// engine applies: the collapsed row's two lines (under the name: the index
// growth and kind; then the credit and its renewal) and the line under the
// crediting formula (this term's credit, then what renewals do). The page
// (web/indexstrategies.js) asks for them after every change, through the
// read-back service (POST /api/describe, describe.go).

import (
	"math"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// strategyWords are a strategy's words on the page.
type strategyWords struct {
	// Sub is the line under the name: "Index at 6.00% a year · 1-year
	// point to point", "SP500 · 1-year point to point", "Fixed account".
	Sub string `json:"sub"`
	// Credit is the collapsed row's credit: "100% of the return, capped at
	// 9.00% · renewal: cap solved".
	Credit string `json:"credit"`
	// ReadBack is the line under the crediting formula: this term's credit,
	// then what renewals do ("" while the strategy does not load).
	ReadBack string `json:"read_back"`
	// Errors are the loader's, each whole (the page puts each on its part's
	// row).
	Errors []string `json:"errors"`
}

// describeIndexStrategy is a strategy's read-back on /api/describe (describers):
// the read-back under the crediting formula, the credit as the collapsed
// row's summary and the index growth and kind as the line under the name.
func describeIndexStrategy(f assumptionField, _ string, item map[string]any, key, _ string) described {
	w := describeItem(f.Item, item, key)
	return described{Text: w.ReadBack, Summary: w.Credit, Sub: w.Sub, Errors: errorsAt(key, w.Errors)}
}

// describeItem reads an item's values (the page's: rule lists, dotted
// keys) as the loader would and puts them in words; key names it in
// errors.
func describeItem(fields []assumptionField, item map[string]any, key string) strategyWords {
	raw, err := rawItem(fields, item)
	if err != nil {
		return strategyWords{Errors: []string{key + ": " + uiErr(err)}}
	}
	s, err := assumptions.ReadStrategy([]byte(flow(raw)), key)
	w := wordsOf(s)
	if err != nil {
		w.ReadBack = ""
		w.Errors = uiTexts(err)
	}
	return w
}

// wordsOf puts a strategy in words.
func wordsOf(s *assumptions.FIAStrategy) strategyWords {
	switch {
	case s.Method == "":
		return strategyWords{}
	case s.Method == assumptions.FIAFixed:
		return strategyWords{Sub: "Fixed account", Credit: fixedCredit(s), ReadBack: fixedReadBack(s)}
	case s.Method == assumptions.FIASpecified:
		return strategyWords{Sub: termWord(s.TermMonths) + " specified credit", Credit: specifiedCredit(s), ReadBack: specifiedReadBack(s)}
	}
	return strategyWords{Sub: growthShort(s) + " · " + termWord(s.TermMonths) + " " + kindWord(s), Credit: indexCredit(s), ReadBack: indexReadBack(s) + budgetSource(s)}
}

// numberWords is a single number of a strategy (its key in the item) in
// words: its value, or what with the column, table or rules each policy's
// is read from ("a floor read per policy from the table floors.csv"), where
// the strategy itself holds only the blank's (FIAStrategy.PerPolicy).
func numberWords(s *assumptions.FIAStrategy, key, what string, v float64) string {
	if from, ok := s.PerPolicy.Source(key); ok {
		return what + " " + readWords(from, shareWord)
	}
	return shareWord(v)
}

// numberShort is numberWords for a summary: "a floor from table floors.csv".
func numberShort(s *assumptions.FIAStrategy, key, what string, v float64) string {
	if from, ok := s.PerPolicy.Source(key); ok {
		return what + " " + readShort(from)
	}
	return shareWord(v)
}

func floorWords(s *assumptions.FIAStrategy) string {
	return numberWords(s, "floor", "a floor", s.Floor)
}

// leastWords is the floor in a summary after lead, "" for a floor of 0.
func leastWords(s *assumptions.FIAStrategy, lead string) string {
	if _, ok := s.PerPolicy.Source("floor"); !ok && s.Floor == 0 {
		return ""
	}
	return lead + numberShort(s, "floor", "a floor", s.Floor)
}

// budgetSource is the option budget's column or table, said after an index
// strategy's read-back ("" for a typed budget).
func budgetSource(s *assumptions.FIAStrategy) string {
	from, ok := oneSource(s.OptionBudget)
	if !ok {
		return ""
	}
	return " The option budget is " + readWords(from, shareWord) + "."
}

// ---- numbers in words -----------------------------------------------------

// shareWord is the one formatter for a share or a rate in a read-back: the
// percentage the page shows, to at most four decimals, no zeros added. The
// user types 0.1; the words say 10%. 0.45 is "45%", 1 "100%", 0.0125
// "1.25%", a negative one with a minus sign.
func shareWord(x float64) string {
	p := math.Round(x*1e6) / 1e4
	if p == 0 {
		return "0%"
	}
	return minus(strconv.FormatFloat(p, 'f', -1, 64)) + "%"
}

// timesWord is a multiplier: 1.3 is "1.3".
func timesWord(x float64) string { return minus(strconv.FormatFloat(x, 'f', -1, 64)) }

func minus(t string) string { return strings.Replace(t, "-", "−", 1) }

// schedule is a rate by policy year in words: one value for every year as
// one, else the values by policy year; one says which. A rate that varies
// by policy, or is read from the in-force file, is "varies".
func schedule(v assumptions.Varying[[]float64], word func(float64) string) (text string, one bool, varies bool) {
	if !v.IsFlat() {
		return "", false, true
	}
	xs := v.Values()[0]
	if len(xs) == 1 {
		return word(xs[0]), true, false
	}
	parts := make([]string, len(xs))
	for i, x := range xs {
		parts[i] = word(x)
	}
	return strings.Join(parts, ", ") + " by policy year", false, false
}

// at is a rate in the collapsed row: "9.00%" for one rate, "8.00%, 7.00%
// by policy year" for a schedule, "a rate that varies by policy".
func at(v assumptions.Varying[[]float64], word func(float64) string) string {
	t, _, varies := schedule(v, word)
	if varies {
		return variesShort(v, "a rate")
	}
	return t
}

// atYears is a rate in the read-back: "9.00%" for one rate; a schedule by
// the policy year its terms start in, "8.00% in policy year 1, 7.00% in
// year 2, then 6.00%" (the last repeats); "a rate that varies by policy".
func atYears(v assumptions.Varying[[]float64], word func(float64) string) string {
	t, one, varies := schedule(v, word)
	switch {
	case varies:
		return variesWords(v, "a rate", word)
	case one:
		return t
	}
	xs := v.Values()[0]
	parts := []string{word(xs[0]) + " in policy year 1"}
	for i, x := range xs[1 : len(xs)-1] {
		parts = append(parts, word(x)+" in year "+strconv.Itoa(i+2))
	}
	return strings.Join(parts, ", ") + ", then " + word(xs[len(xs)-1])
}

// parOf is the participation rate's share of what in the read-back: "100% of
// the index growth", or "the index growth times a rate read per policy from
// the table par.csv".
func parOf(v assumptions.Varying[[]float64], what string) string {
	if _, ok := oneSource(v); ok {
		return what + " times " + atYears(v, shareWord)
	}
	return atYears(v, shareWord) + " of " + what
}

// aSpread is a spread in the read-back: "a 0.5% spread", "a spread read per
// policy from the table sp.csv", "a spread that varies by policy".
func aSpread(v assumptions.Varying[[]float64]) string {
	if !v.IsFlat() {
		return variesWords(v, "a spread", shareWord)
	}
	return "a " + atYears(v, shareWord) + " spread"
}

// isOne reports whether a schedule is v for every policy and year.
func isOne(sch assumptions.Varying[[]float64], v float64) bool {
	if !sch.IsFlat() {
		return false
	}
	for _, x := range sch.Values()[0] {
		if x != v {
			return false
		}
	}
	return true
}

// ---- the index and the kind ------------------------------------------------

// termWord is a term as an adjective: "1-year".
func termWord(months int) string { return strconv.Itoa(months/12) + "-year" }

// overTerm is "over 1 year", "over 2 years".
func overTerm(months int) string {
	if months == 12 {
		return "over 1 year"
	}
	return "over " + strconv.Itoa(months/12) + " years"
}

// kindWord is an index strategy's kind on the page.
func kindWord(s *assumptions.FIAStrategy) string {
	switch {
	case s.Method == assumptions.FIAMonthlySum:
		return "monthly sum"
	case s.Method == assumptions.FIATrigger:
		return "trigger"
	case s.IndexMeasure == assumptions.MeasureMonthlyAverage:
		return "monthly average"
	}
	return "point to point"
}

// growthShort is the index growth under the name: "Index at 6.00% a
// year", "SP500", "NDX less a 2.00% dividend yield", "Specified index
// returns".
func growthShort(s *assumptions.FIAStrategy) string {
	_, yield := s.PerPolicy.Source("index.dividend_yield")
	_, growth := s.PerPolicy.Source("index.fixed_growth")
	switch {
	case growth:
		return "Index at " + numberShort(s, "index.fixed_growth", "a yearly growth rate", 0)
	case s.IndexFixedGrowth != nil:
		return "Index at " + shareWord(*s.IndexFixedGrowth) + " a year"
	case s.IndexName != "" && yield:
		return s.IndexName + " less " + numberShort(s, "index.dividend_yield", "a dividend yield", 0)
	case s.IndexName != "" && s.IndexDividendYield != 0:
		return s.IndexName + " less a " + shareWord(s.IndexDividendYield) + " dividend yield"
	case s.IndexName != "":
		return s.IndexName
	}
	return "Specified index returns"
}

// growthLong is the index growth in the read-back's brackets: "6.00% a
// year, fixed", "SP500, from the index scenarios".
func growthLong(s *assumptions.FIAStrategy) string {
	_, yield := s.PerPolicy.Source("index.dividend_yield")
	growthFrom, growth := s.PerPolicy.Source("index.fixed_growth")
	switch {
	case growth:
		return "fixed, at a yearly growth rate " + readWords(growthFrom, shareWord)
	case s.IndexFixedGrowth != nil:
		return shareWord(*s.IndexFixedGrowth) + " a year, fixed"
	case s.IndexName != "" && yield:
		return s.IndexName + " less " + numberWords(s, "index.dividend_yield", "a dividend yield", 0) + ", from the index scenarios"
	case s.IndexName != "" && s.IndexDividendYield != 0:
		return s.IndexName + " less a " + shareWord(s.IndexDividendYield) + " dividend yield, from the index scenarios"
	case s.IndexName != "":
		return s.IndexName + ", from the index scenarios"
	}
	return "specified returns of " + atYears(s.IndexReturns, shareWord)
}

// indexGrowth is "the index growth over 1 year (6.00% a year, fixed)", the
// monthly average's "the monthly average index growth over 1 year (...)".
func indexGrowth(s *assumptions.FIAStrategy) string {
	avg := ""
	if s.IndexMeasure == assumptions.MeasureMonthlyAverage {
		avg = "monthly average "
	}
	return "the " + avg + "index growth " + overTerm(s.TermMonths) + " (" + growthLong(s) + ")"
}

// ---- the parts: cap, participation and spread ------------------------------

// solvedWord is the solved part as the read-back names it.
var solvedWord = map[assumptions.FIASolve]string{
	assumptions.SolveCap: "cap", assumptions.SolveParticipation: "participation rate", assumptions.SolveSpread: "spread",
}

// hasCap and hasSpread: the strategy uses a cap; a spread other than 0.
func hasCap(s *assumptions.FIAStrategy) bool    { return isGiven(s.Cap) }
func hasSpread(s *assumptions.FIAStrategy) bool { return !isOne(s.Spread, 0) }
func hasPar(s *assumptions.FIAStrategy) bool    { return !isOne(s.Participation, 1) }

// solved is the part the renewal solves ("" for none).
func solved(s *assumptions.FIAStrategy) assumptions.FIASolve {
	if s.Renewal == nil {
		return ""
	}
	return s.Renewal.Solve
}

// renewalShort is the collapsed row's renewal: "cap solved", "held" (every
// part one rate), "by policy year" (a schedule).
func renewalShort(s *assumptions.FIAStrategy, parts ...assumptions.Varying[[]float64]) string {
	if p := solved(s); p != "" {
		return string(p) + " solved"
	}
	for _, v := range parts {
		if byYear(v) {
			return "by policy year"
		}
	}
	return "held"
}

// byYear reports whether a rate changes by policy year for some policy:
// a value of more than one year in any of its rules, or a table by policy
// year (a plain participation or spread's table gives one rate for every
// year).
func byYear(v assumptions.Varying[[]float64]) bool {
	if v.Source().Table != "" {
		return strings.HasSuffix(v.Key(), "_by_policy_year")
	}
	for _, xs := range v.Values() {
		if len(xs) > 1 {
			return true
		}
	}
	return false
}

// renewalLong is the read-back's renewal sentence for an index strategy's
// parts (none solved: they keep their rates, or follow their schedules).
func renewalLong(parts ...assumptions.Varying[[]float64]) string {
	for _, v := range parts {
		if byYear(v) {
			return "At each renewal the rates are those for the policy year the term starts in."
		}
	}
	return "Renewals keep these rates."
}

// indexCredit is a formula, monthly sum or trigger strategy's collapsed
// credit.
func indexCredit(s *assumptions.FIAStrategy) string {
	mult := ""
	if isGiven(s.CreditMultiplier) {
		mult = ", times " + at(s.CreditMultiplier, timesWord)
	}
	floor := leastWords(s, ", at least ")
	switch s.Method {
	case assumptions.FIAMonthlySum:
		return "Monthly moves capped at " + at(s.MonthlyCap, shareWord) + ", added up" + floor + mult + " · renewal: " + renewalShort(s, s.MonthlyCap)
	case assumptions.FIATrigger:
		when := "when the index does not fall"
		if _, ok := s.PerPolicy.Source("trigger_level"); ok || s.TriggerLevel != 0 {
			when = "when the index return is at least " + numberShort(s, "trigger_level", "a level", s.TriggerLevel)
		}
		return at(s.TriggerRate, shareWord) + " " + when + floor + mult + " · renewal: " + renewalShort(s, s.TriggerRate)
	}
	t := at(s.Participation, shareWord) + " of the return"
	if _, ok := oneSource(s.Participation); ok {
		t = "the return times " + at(s.Participation, shareWord)
	}
	if hasSpread(s) {
		if s.SpreadFirst {
			t += " less " + at(s.Spread, shareWord)
		} else {
			t += ", less " + at(s.Spread, shareWord)
		}
	}
	if hasCap(s) {
		t += ", capped at " + at(s.Cap, shareWord)
	}
	return t + floor + mult + " · renewal: " + renewalShort(s, s.Cap, s.Participation, s.Spread)
}

// indexReadBack is a formula, monthly sum or trigger strategy's line:
// this term's credit, then what renewals do.
func indexReadBack(s *assumptions.FIAStrategy) string {
	mult := ""
	if isGiven(s.CreditMultiplier) {
		mult = ", then multiplied by " + atYears(s.CreditMultiplier, timesWord)
	}
	never := ", never below " + floorWords(s)
	switch s.Method {
	case assumptions.FIAMonthlySum:
		avg := "the index's monthly moves " + overTerm(s.TermMonths) + " (" + growthLong(s) + ")"
		return "This term: " + avg + ", each capped at " + atYears(s.MonthlyCap, shareWord) + ", added up" + never + mult + ". " + renewalLong(s.MonthlyCap)
	case assumptions.FIATrigger:
		return "This term: " + atYears(s.TriggerRate, shareWord) + " when " + indexGrowth(s) + " is at least " + numberWords(s, "trigger_level", "a level", s.TriggerLevel) +
			", else " + floorWords(s) + mult + ". " + renewalLong(s.TriggerRate)
	}
	var t string
	switch {
	case hasSpread(s) && s.SpreadFirst:
		t = parOf(s.Participation, indexGrowth(s)) + " after " + aSpread(s.Spread) + " is taken off it"
	case hasSpread(s):
		t = parOf(s.Participation, indexGrowth(s)) + ", less " + aSpread(s.Spread)
	default:
		t = parOf(s.Participation, indexGrowth(s))
	}
	if hasCap(s) {
		t += ", capped at " + atYears(s.Cap, shareWord)
	}
	t = "This term: " + t + never + mult + "."
	p := solved(s)
	if p == "" {
		return t + " " + renewalLong(s.Cap, s.Participation, s.Spread)
	}
	// The parts held: each used part but the solved one.
	var held []string
	stays := func(name string, v assumptions.Varying[[]float64], word func(float64) string) {
		_, sourced := oneSource(v)
		switch _, one, varies := schedule(v, word); {
		case sourced:
			held = append(held, "the "+name+" is "+atYears(v, word))
		case varies:
			held = append(held, "the "+name+" keeps its rates, which vary by policy")
		case one:
			held = append(held, "the "+name+" stays at "+atYears(v, word))
		default:
			held = append(held, "the "+name+" follows its schedule, "+atYears(v, word))
		}
	}
	if p != assumptions.SolveParticipation && hasPar(s) {
		stays("participation rate", s.Participation, shareWord)
	}
	if p != assumptions.SolveCap && hasCap(s) {
		stays("cap", s.Cap, shareWord)
	}
	if p != assumptions.SolveSpread && hasSpread(s) {
		stays("spread", s.Spread, shareWord)
	}
	t += " At each renewal the " + solvedWord[p] + " is solved so the option cost equals the budget"
	if len(held) > 0 {
		t += "; " + strings.Join(held, " and ")
	}
	return t + "."
}

// ---- specified credit -------------------------------------------------------

// budgetWords are the option budget a strategy crediting its budget
// credits (OB1), short for the collapsed row ("5-year scenario rate −
// 1%", "option budget 3%, 2.5% by policy year") and long for the read-back
// ("the 5-year scenario rate less 1%, read at the term's start").
func budgetWords(s *assumptions.FIAStrategy) (short, long string) {
	if !s.Renewal.Budget.IsFlat() {
		return "a budget that varies by policy", "a budget that varies by policy"
	}
	b := s.Renewal.Budget.Values()[0]
	switch b.Source {
	case assumptions.BudgetSpecified:
		if !isGiven(s.OptionBudget) {
			return "option budget 0%", "an option budget of 0%"
		}
		t, one, varies := schedule(s.OptionBudget, shareWord)
		switch {
		case varies:
			return variesShort(s.OptionBudget, "an option budget"), variesWords(s.OptionBudget, "an option budget", shareWord)
		case one:
			return "option budget " + t, "an option budget of " + t
		}
		return "option budget " + t, "the option budget for the policy year the term starts in (" + strings.TrimSuffix(t, " by policy year") + ")"
	case assumptions.BudgetEarnedRate:
		if b.Rate.Portfolio {
			return "the asset pool's earned rate less " + shareWord(b.TargetSpread),
				"the asset pool's earned rate in the month before the term, less a " + shareWord(b.TargetSpread) + " target spread"
		}
		src := assumptions.EarnedRate{Rate: b.Rate, TargetSpread: b.TargetSpread}.Source()
		return sourceShort(src), sourceLong(src) + ", read at the term's start"
	}
	if !b.Rate.ReadsScenario() { // a typed rate, or none (blank: 0)
		return sourceShort(b.Rate), "a budget of " + sourceShort(b.Rate)
	}
	return sourceShort(b.Rate), sourceLong(b.Rate) + ", read at the term's start"
}

func specifiedCredit(s *assumptions.FIAStrategy) string {
	if s.CreditsBudget() {
		short, _ := budgetWords(s)
		t := "Credit the option budget, " + short
		t += leastWords(s, ", at least ")
		if isGiven(s.CreditMultiplier) {
			t += ", times " + at(s.CreditMultiplier, timesWord)
		}
		return t + " · renewal: the budget at each term's start"
	}
	t := "Credit " + at(s.Credit, shareWord)
	t += leastWords(s, ", at least ")
	if isGiven(s.CreditMultiplier) {
		t += ", times " + at(s.CreditMultiplier, timesWord)
	}
	return t + " · renewal: " + renewalShort(s, s.Credit)
}

func specifiedReadBack(s *assumptions.FIAStrategy) string {
	if s.CreditsBudget() {
		_, long := budgetWords(s)
		// The budget grows over the term at the scenario rate for a tenor of
		// the term's length (OB2, projection/renewal.go budgetGrowth).
		growth := termWord(s.TermMonths) + " scenario rate"
		t := "This term: the option budget at the end of the " + termWord(s.TermMonths) + " term, " + long + ", grown over the term at the " + growth + " (the term's length), whatever the index does; the budget is never below 0 and the credit never below " + floorWords(s)
		if isGiven(s.CreditMultiplier) {
			t += ", then multiplied by " + atYears(s.CreditMultiplier, timesWord)
		}
		return t + ". At each renewal the credit is the budget read again at the term's start and grown at the " + growth + " then (no growth without interest rate scenarios); nothing is solved or priced."
	}
	t := "This term: " + atYears(s.Credit, shareWord) + " at the end of the " + termWord(s.TermMonths) + " term, whatever the index does, never below " + floorWords(s)
	if isGiven(s.CreditMultiplier) {
		t += ", then multiplied by " + atYears(s.CreditMultiplier, timesWord)
	}
	return t + ". " + renewalLong(s.Credit)
}

// ---- the fixed account ------------------------------------------------------

// sourceShort is a rate source in the collapsed row: "5-year scenario rate
// − 1.00%", "1.2 × the 5-year scenario rate", "3.00%", or the asset pool's
// earned rate in creditWords' words.
func sourceShort(r scenarios.RateSource) string {
	if r.Portfolio {
		return creditWords(r)
	}
	if !r.ReadsScenario() {
		return shareWord(r.Rate)
	}
	t := tenorWord(r.Tenor) + " scenario rate"
	if r.Scalar != 0 && r.Scalar != 1 {
		t = timesWord(r.Scalar) + " × the " + t
	}
	switch {
	case r.Spread < 0:
		t += " − " + shareWord(-r.Spread)
	case r.Spread > 0:
		t += " + " + shareWord(r.Spread)
	}
	return t
}

// sourceLong is a rate source in the read-back: "the 5-year scenario rate
// less 1.00%", or the asset pool's earned rate in creditWords' words.
func sourceLong(r scenarios.RateSource) string {
	if r.Portfolio {
		return creditWords(r)
	}
	if !r.ReadsScenario() {
		return shareWord(r.Rate)
	}
	t := "the " + tenorWord(r.Tenor) + " scenario rate"
	if r.Scalar != 0 && r.Scalar != 1 {
		t = timesWord(r.Scalar) + " times " + t
	}
	switch {
	case r.Spread < 0:
		t += " less " + shareWord(-r.Spread)
	case r.Spread > 0:
		t += " plus " + shareWord(r.Spread)
	}
	return t
}

// tenorWord is a tenor as an adjective: 5y "5-year", 3m "3-month".
func tenorWord(t string) string {
	t = strings.TrimSpace(t)
	if n := len(t); n > 1 {
		switch t[n-1] {
		case 'y', 'Y':
			return t[:n-1] + "-year"
		case 'm', 'M':
			return t[:n-1] + "-month"
		}
	}
	return t
}

// declared is the fixed account's declared rate: by policy year (one
// rate, a schedule) or a rate source; varies for rules.
func declared(s *assumptions.FIAStrategy) (byYear assumptions.Varying[[]float64], src *scenarios.RateSource, varies bool) {
	if !s.DeclaredRate.IsFlat() {
		return byYear, nil, true
	}
	d := s.DeclaredRate.Values()[0]
	if d.Source != nil {
		return byYear, d.Source, false
	}
	return assumptions.Flat([]float64(d.ByPolicyYear)), nil, false
}

func fixedCredit(s *assumptions.FIAStrategy) string {
	least := leastWords(s, ", at least ")
	byYear, src, varies := declared(s)
	least += fixedCap(s, byYear)
	switch {
	case varies:
		return "Declared at " + variesShort(s.DeclaredRate, "a rate") + least
	case src != nil:
		return "Declared each policy year · renewal: " + sourceShort(*src) + least
	}
	t, one, _ := schedule(byYear, shareWord)
	if one {
		return "Declared " + t + " · renewal: " + t + least
	}
	return "Declared " + t + least
}

func fixedReadBack(s *assumptions.FIAStrategy) string {
	byYear, src, varies := declared(s)
	var takes string
	switch {
	case varies:
		takes = variesWords(s.DeclaredRate, "a rate", shareWord)
	case src != nil:
		takes = sourceLong(*src)
	default:
		if t, one, _ := schedule(byYear, shareWord); one {
			takes = t
		} else {
			takes = "the rate for its policy year (" + strings.TrimSuffix(t, " by policy year") + ")"
		}
	}
	// The engine credits min(ceiling, max(floor, declared)) (DeclaredCredit).
	return "Credited monthly. The rate for the period in progress holds to its end; each renewal takes " + takes + ", never below " + floorWords(s) +
		" or above " + numberWords(s, "ceiling", "a ceiling", assumptions.DeclaredCeiling(s.Ceiling)) + "."
}

// fixedCap is the collapsed row's ", at most 3%" when the ceiling is given
// or a declared rate is above it; the default ceiling that binds nothing
// is left to the read-back.
func fixedCap(s *assumptions.FIAStrategy, byYear assumptions.Varying[[]float64]) string {
	c := assumptions.DeclaredCeiling(s.Ceiling)
	_, read := s.PerPolicy.Source("ceiling")
	binds := s.Ceiling != nil || read
	if xs, ok := flatOf(byYear); ok {
		for _, x := range xs {
			binds = binds || x > c
		}
	}
	if !binds {
		return ""
	}
	return ", at most " + numberShort(s, "ceiling", "a ceiling", c)
}

// strategyMethodKeys are the keys each strategy method takes, required and
// optional (assumptions.FIAMethodKeys), by method: the page drops the
// others when a strategy's kind changes. Served in the schema.
func strategyMethodKeys() map[string][]string {
	out := map[string][]string{}
	for _, m := range []assumptions.FIAMethod{assumptions.FIACap, assumptions.FIAParticipation, assumptions.FIASpread, assumptions.FIATrigger,
		assumptions.FIAFixed, assumptions.FIASpecified, assumptions.FIAMonthlySum} {
		req, opt := assumptions.FIAMethodKeys(m)
		out[string(m)] = append(req, opt...)
	}
	return out
}
