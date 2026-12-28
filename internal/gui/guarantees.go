package gui

// The UL and IUL secondary guarantees block (SPEC_V11): under Features and
// riders, one block drawn by web/guarantees.js over the secondary
// guarantees chunk's fields (each placed once, as any field). A line says
// how the guarantees hold the policy; the list's items are added kind
// first (Shadow account, Minimum premiums, Specified premium), each open
// with its duration, its test as a formula in words, a missed premium, the
// policy loans (with loans), and its kind's inputs (a shadow account's
// interest and its own charges in V4's charges table with one column);
// then the keys every guarantee shares (how often they are tested, the
// charges at zero account value, the lapses while guaranteed); then the
// read-back over the whole list. Each guarantee's words are read through
// the loader (assumptions.ReadSecondaryGuarantee, describeGuarantee),
// the whole list's with its shared keys too (assumptions.ReadGuarantees,
// describeGuarantees under the block's key).

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// widgetGuarantees is the secondary guarantees block (web/guarantees.js).
const widgetGuarantees = "secondary_guarantees"

// sgListKey is a block prefix's guarantees list; sgBlockKey the block's
// read-back key (its describer, describeGuarantees).
func sgListKey(p string) string  { return p + "secondary_guarantees" }
func sgBlockKey(p string) string { return p + "secondary_guarantees_block" }

// The lapse keys of the block, outside the universal_life block.
const (
	sgLapseByYearKey = "lapse.when_guaranteed_zero_av_by_policy_year"
	sgLapseScalarKey = "lapse.scalar_while_guaranteed"
)

// sgLead is the line at the top of the block.
const sgLead = "When the account value runs out, the policy stays in force while any guarantee that is still running passes its test."

// guaranteeBalanceFields are the in-force fields holding the guarantees'
// openings in guarantee order (a shadow account's value, a premium
// guarantee's premiums paid and minimum due). The GUI sets each opening on
// its guarantee (opening_value, premiums_paid, minimum_due: a row per
// guarantee on Product features, web/guaranteebalances.js), so an attach
// never maps a column to them; a layout that still reads them keeps
// reading.
var guaranteeBalanceFields = []string{"shadow_account_value", "sg_premiums_paid", "sg_minimum_due"}

// sgKindWords are the kinds' names on the page.
var sgKindWords = map[assumptions.SGKind]string{
	assumptions.SGShadowAccount:     "Shadow account",
	assumptions.SGCumulativePremium: "Minimum premiums",
	assumptions.SGSpecifiedPremium:  "Specified premium",
}

// ulSecondaryGuaranteesBlock: the secondary guarantees chunk (the list,
// one at least, then the keys every guarantee shares: the test's
// frequency, the charges at zero account value and the lapses while a
// guarantee holds), drawn as one block by its widget.
func ulSecondaryGuaranteesBlock(p string) layoutBlock {
	return layoutBlock{Heading: "Secondary guarantees", Items: []layoutItem{ulSecondaryGuaranteesChunk(p)},
		Table: &blockTable{Widget: widgetGuarantees, Key: sgBlockKey(p)}}.sub("secondary_guarantees").switched("secondary_guarantees")
}

// ulSecondaryGuaranteesChunk: the guarantees (one at least), their test
// and the charges at zero account value, then the lapses while a guarantee
// holds, under Policyholder behavior (where the block is drawn field by
// field: overrides mode, search).
func ulSecondaryGuaranteesChunk(p string) layoutItem {
	return masterChunk("secondary_guarantees",
		blankStart(sgListKey(p)).label("Guarantees"),
		field(p+"test_frequency").label("Tested").options(choiceItem{Value: "monthly", Label: "Monthly"}, choiceItem{Value: "annual", Label: "Annually"}),
		field(p+"zero_av_charges").label("While the account value is zero").options(choiceItem{Value: "waive", Label: "Waive charges"}, choiceItem{Value: "deficit", Label: "Run a deficit"}),
		field(p+"deficit_interest_rate").varied(),
		field(sgLapseScalarKey).label("Lapse scale while guaranteed").help("× the Lapse page's rates while a guarantee is holding the policy").varied(),
		field(sgLapseByYearKey).label("Lapse rate at zero account value, by policy year").help("Blank: the scaled rate above").column("Lapse rate").varied())
}

// schemaField is a liability field as the schema serves it (a list's item
// schema filled in).
func schemaField(key string) (assumptionField, bool) {
	for _, f := range liabilityFields() {
		if f.Key == key {
			return f, true
		}
	}
	return assumptionField{}, false
}

// otherKindErr is the loader's error for a key of another kind.
var otherKindErr = regexp.MustCompile(`\)\.([A-Za-z0-9_.]+) applies to kind`)

// describeGuarantee is one guarantee's read-back (an item of the list):
// the collapsed row's summary and the open row's sentences, from the
// guarantee the loader builds; path is the document's (its tables).
func describeGuarantee(f assumptionField, _ string, item map[string]any, key, path string) described {
	out := described{Errors: []describeError{}}
	raw, err := rawItem(f.Item, item)
	if err != nil {
		out.Errors = errorsAt(key, []string{key + ": " + uiErr(err)})
		return out
	}
	g, err := assumptions.ReadSecondaryGuarantee([]byte(flow(raw)), key, filepath.Dir(path))
	out.Summary = sgSummary(g)
	if err != nil {
		out.Errors = errorsAt(key, splitErr(err))
		for i, e := range out.Errors {
			// "... (NAME).policy_fee_monthly applies to kind: ...": a key of
			// another kind, on its row.
			if m := otherKindErr.FindStringSubmatch(e.Message); e.Key == "" && m != nil {
				out.Errors[i].Key = m[1]
			}
		}
		return out
	}
	out.Text = sgText(g)
	return out
}

// describeGuarantees is the block's read-back: the guarantees in one line
// each, then the keys they share. req.Value holds the page's values by
// full key; req.Key is the block's (sgBlockKey).
func describeGuarantees(req describeRequest) described {
	u, out := readGuaranteesReq(req)
	if u != nil {
		out.Text = guaranteesText(u)
		if w := endNoneWords(u, endRecords{}); w != "" {
			out.Text += " " + w
		}
	}
	return out
}

// readGuaranteesReq reads the block's page values through the loader: the
// guarantees, or nil with the read-back's errors.
func readGuaranteesReq(req describeRequest) (*assumptions.UniversalLife, described) {
	out := described{Errors: []describeError{}}
	values, _ := req.Value.(map[string]any)
	p := strings.TrimSuffix(req.Key, "secondary_guarantees_block")
	var yml strings.Builder
	var msgs []string
	keys := []struct{ key, as string }{
		{sgListKey(p), "secondary_guarantees"}, {p + "test_frequency", "test_frequency"}, {p + "zero_av_charges", "zero_av_charges"},
		{p + "deficit_interest_rate", "deficit_interest_rate"}, {sgLapseByYearKey, "when_guaranteed_zero_av_by_policy_year"}, {sgLapseScalarKey, "scalar_while_guaranteed"},
	}
	for _, k := range keys {
		v := values[k.key]
		if v == nil {
			continue
		}
		f, ok := schemaField(k.key)
		if !ok {
			continue
		}
		raw, err := rawOf(f, v)
		if err != nil {
			msgs = append(msgs, k.key+": "+uiErr(err))
			continue
		}
		fmt.Fprintf(&yml, "%s: %s\n", k.as, flow(raw))
	}
	if len(msgs) > 0 {
		out.Errors = errorsAt(req.Key, msgs)
		return nil, out
	}
	u, err := assumptions.ReadGuarantees([]byte(yml.String()), filepath.Dir(req.Path))
	if err != nil {
		out.Errors = errorsAt(req.Key, splitErr(err))
		return nil, out
	}
	return u, out
}

// describeGuaranteesOnLine is the block's read-back with the line's
// in-force records read (req.Line): how many policies each guarantee whose
// end is read per policy gives none, and a record's refusal (an end that
// is not a whole number) as the run would stop on it.
func (s *Server) describeGuaranteesOnLine(req describeRequest) described {
	u, out := readGuaranteesReq(req)
	if u == nil {
		return out
	}
	e := s.guaranteeEnds(req.Line, u)
	out.Text = guaranteesText(u)
	if w := endNoneWords(u, e); w != "" {
		out.Text += " " + w
	}
	if e.err != nil {
		out.Errors = append(out.Errors, describeError{Message: uiErr(e.err)})
	}
	return out
}

// endKeyLabels are a guarantee's keys that give its end per policy, with
// their labels on the page.
var endKeyLabels = [][2]string{{"to_age", "To age"}, {"to_policy_year", "Policy years"}}

// endReadLabel is the label of the guarantee's end when it is read per
// policy (an in-force column, a table, rules); "" when it is not.
func endReadLabel(g *assumptions.SecondaryGuarantee) string {
	for _, k := range endKeyLabels {
		if _, ok := leafSource(g, k[0]); ok {
			return k[1]
		}
	}
	return ""
}

// guaranteesOf are a basis's secondary guarantees (a UL's, an IUL's UL
// half's); nil for none.
func guaranteesOf(b *assumptions.Basis) *assumptions.UniversalLife {
	switch {
	case b == nil:
		return nil
	case b.UniversalLife != nil:
		return b.UniversalLife
	case b.IndexedUniversalLife != nil:
		return b.IndexedUniversalLife.UL
	}
	return nil
}

// endRecords is what a line's in-force records give guarantees whose end
// is read per policy: for each guarantee (in u's order), the policies it
// gives no end (none: a blank cell, no rule that matches, no table row, or
// 0), the records read (truncated: the first summaryMaxRecords), and the
// first record's refusal (an end that is not a whole number), as the run
// gives it. checked is false when no guarantee reads its end per policy,
// or the line has no in-force file to read.
type endRecords struct {
	checked, truncated bool
	records            int
	none               []int
	err                error
}

// guaranteeEnds reads the line's records against u's guarantees whose
// end is read per policy.
func (s *Server) guaranteeEnds(lineName string, u *assumptions.UniversalLife) endRecords {
	var out endRecords
	if u == nil || lineName == "" || !slices.ContainsFunc(u.SecondaryGuarantees, func(g assumptions.SecondaryGuarantee) bool { return endReadLabel(&g) != "" }) {
		return out
	}
	out.none = make([]int, len(u.SecondaryGuarantees))
	found, truncated, err := s.lineRecords(lineName, func(mp *projection.ModelPoint) bool {
		out.records++
		p := mp.Policy()
		for i := range u.SecondaryGuarantees {
			g := &u.SecondaryGuarantees[i]
			if endReadLabel(g) == "" {
				continue
			}
			pg, err := g.For(p)
			if err != nil {
				if out.err == nil {
					out.err = fmt.Errorf("%s: %w", mp.ID, err)
				}
				continue
			}
			if !pg.HasEnd() {
				out.none[i]++
			}
		}
		return false
	})
	if !found || err != nil {
		return endRecords{}
	}
	out.checked, out.truncated = true, truncated
	return out
}

// lineRecords reads the open model's line's in-force records, as the run
// reads them (its keep rules), up to summaryMaxRecords, calling each on
// every one until it says stop. found is false when there is no such line,
// it has no in-force file, or its keep rules do not read.
func (s *Server) lineRecords(lineName string, each func(*projection.ModelPoint) (stop bool)) (found, truncated bool, err error) {
	model := s.modelPath()
	if model == "" || lineName == "" {
		return false, false, nil
	}
	lines, err := projectionLines(model)
	if err != nil {
		return false, false, nil
	}
	i := slices.IndexFunc(lines, func(l lineForm) bool { return l.Name == lineName })
	if i < 0 || lines[i].Inforce == "" {
		return false, false, nil
	}
	line, dir := lines[i], filepath.Dir(model)
	var keep []projection.KeepRule
	if len(line.KeepRecords) > 0 {
		raw, err := json.Marshal(line.KeepRecords)
		if err == nil {
			keep, err = projection.ParseKeepRecords(raw)
		}
		if err != nil {
			return false, false, nil
		}
	}
	truncated, err = eachRecord(s.files(), line, resolve(dir, line.Inforce), resolve(dir, line.InforceLayout), keep, each)
	return true, truncated, err
}

// endNoneWords is the read-back's one sentence on the policies the
// guarantees whose end is read per policy give none: with the records
// counted (e checked), how many for each guarantee; else what such a
// policy has. "" when no guarantee reads its end per policy, or every
// policy has one.
func endNoneWords(u *assumptions.UniversalLife, e endRecords) string {
	var parts []string
	for i := range u.SecondaryGuarantees {
		g := &u.SecondaryGuarantees[i]
		label := endReadLabel(g)
		switch {
		case label == "":
		case !e.checked:
			parts = append(parts, fmt.Sprintf("%s for a policy whose %s is a blank cell, matches no rule, has no table row or is 0", g.Name, label))
		case e.none[i] > 0:
			of := fmt.Sprintf("%d of %d", e.none[i], e.records)
			if e.truncated {
				of = fmt.Sprintf("%d of the first %d", e.none[i], e.records)
			}
			parts = append(parts, fmt.Sprintf("%s for %s %s, whose %s is a blank cell, matches no rule, has no table row or is 0", g.Name, of, plural(e.records, "policy", "policies"), label))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "No guarantee " + strings.Join(parts, "; no guarantee ") + "."
}

// guaranteesText is the whole list in words: each guarantee's summary, the
// rule that holds the policy, the test's frequency, the charges at zero
// account value and the lapses while guaranteed.
func guaranteesText(u *assumptions.UniversalLife) string {
	gs := u.SecondaryGuarantees
	if len(gs) == 0 {
		return "No guarantees yet: add one."
	}
	var each []string
	for i := range gs {
		each = append(each, gs[i].Name+" ("+sgSummary(&gs[i])+")")
	}
	var parts []string
	parts = append(parts, fmt.Sprintf("%d %s: %s.", len(gs), plural(len(gs), "guarantee", "guarantees"), strings.Join(each, "; ")))
	if len(gs) == 1 {
		parts = append(parts, "When the account value runs out, the policy stays in force while the guarantee is still running and passes its test.")
	} else {
		parts = append(parts, "When the account value runs out, the policy stays in force while any of them that is still running passes its test.")
	}
	if u.SGTestFrequency == assumptions.SGTestAnnual {
		parts = append(parts, "They are tested at each policy anniversary, the result holding for the policy year.")
	} else {
		parts = append(parts, "They are tested every month.")
	}
	if u.ZeroAVCharges == assumptions.SGDeficit {
		rate := "with no interest"
		switch r, flat := flatOf(u.DeficitInterestRate); {
		case !flat:
			rate = "growing at a rate that varies by policy"
		case r != 0:
			rate = "growing at " + shareWord(r) + " per year"
		}
		parts = append(parts, "While the account value is zero, the charges build up as a deficit, "+rate+", repaid from later premiums.")
	} else {
		parts = append(parts, "While the account value is zero, the charges are waived: the cost of the guarantee.")
	}
	// The scale applies while the account value is above zero; at zero
	// account value the zero-account rates apply if given, else the base
	// rate unscaled (projection/ulsg.go newGuaranteeLapse).
	scalar, flatScalar := flatOf(u.LapseScalarWhileGuaranteed)
	scaled := !flatScalar || scalar != 1
	var lapse string
	switch {
	case !flatScalar:
		lapse = "While a guarantee holds and the account value is above zero, the base lapse rate is scaled by a factor that varies by policy"
	case scalar == 1:
		lapse = "While a guarantee holds, policies lapse at the base lapse rate"
	default:
		lapse = "While a guarantee holds and the account value is above zero, policies lapse at " + fmtNum(scalar) + " × the base lapse rate"
	}
	zeroRates := false
	if u.HasZeroAVLapse {
		if xs, ok := flatOf(u.LapseWhenGuaranteedZeroAV); !ok {
			lapse += "; at zero account value, at rates by policy year that vary by policy"
			zeroRates = true
		} else if len(xs) > 0 {
			lapse += "; at zero account value, at " + vectorWords(xs, shareWord) + " per year"
			zeroRates = true
		}
	}
	if scaled && !zeroRates {
		lapse += "; at zero account value, at the full base lapse rate"
	}
	return strings.Join(append(parts, lapse+"."), " ")
}

// flatOf is a Varying value's one value for every policy, and whether it
// has one.
func flatOf[T any](v assumptions.Varying[T]) (T, bool) {
	var zero T
	if !v.IsFlat() {
		return zero, !isGiven(v)
	}
	return v.Values()[0], true
}

// ruleFieldWords are the policy characteristics a rule matches on, by
// in-force field, in words.
var ruleFieldWords = map[string]string{"sex": "sex", "issue_age": "issue age", "plan_code": "plan", "uw_class": "underwriting class", "smoker": "smoker status", "cohort": "cohort"}

// rulesOn is what rules match on in words: "sex and plan"; "" for none.
func rulesOn(fields []string) string {
	var ws []string
	for _, f := range fields {
		w := ruleFieldWords[f]
		if w == "" {
			w = plainWord(f) // an in-force column the layout declares
		}
		ws = append(ws, w)
	}
	switch len(ws) {
	case 0:
		return ""
	case 1:
		return ws[0]
	}
	return strings.Join(ws[:len(ws)-1], ", ") + " and " + ws[len(ws)-1]
}

// readWords is a number read per policy in words that name its source:
// "read per policy from the in-force column sg_end (a blank cell: 90)",
// "read per policy from the table ends.csv", "set per policy by rules on
// sex and plan". word puts a default in words (nil: as a number).
func readWords(s assumptions.ReadSource, word func(float64) string) string {
	if word == nil {
		word = fmtNum
	}
	switch {
	case s.Column != "":
		w := "read per policy from the in-force column " + s.Column
		if s.HasDefault {
			w += " (a blank cell: " + word(s.Default) + ")"
		}
		return w
	case s.Table != "":
		return "read per policy from the table " + filepath.Base(s.Table)
	}
	if on := rulesOn(s.Fields); on != "" {
		return "set per policy by rules on " + on
	}
	return "set per policy by rules"
}

// readShort is readWords for a summary: "from column sg_end", "from table
// ends.csv", "by rules on sex".
func readShort(s assumptions.ReadSource) string {
	switch {
	case s.Column != "":
		return "from column " + s.Column
	case s.Table != "":
		return "from table " + filepath.Base(s.Table)
	}
	if on := rulesOn(s.Fields); on != "" {
		return "by rules on " + on
	}
	return "by rules"
}

// sourcedWords is a number input in words: its one value (word), else
// where each policy's comes from (readWords).
func sourcedWords[T any](v assumptions.Varying[T], word func(T) string, def func(float64) string) string {
	if x, ok := flatOf(v); ok {
		return word(x)
	}
	return readWords(v.Source(), def)
}

// leafSource is how a plain number of the guarantee (to_age,
// interest_rate, …) is read per policy; ok false when it is one value.
func leafSource(g *assumptions.SecondaryGuarantee, key string) (assumptions.ReadSource, bool) {
	return g.PerPolicy.Source(key)
}

// durationWords is how long a guarantee runs: "to age 85", "for 20 policy
// years", "for life", "to an age read per policy from the in-force column
// sg_end".
func durationWords(g *assumptions.SecondaryGuarantee) string {
	if s, ok := leafSource(g, "to_age"); ok {
		return "to an age " + readWords(s, nil)
	}
	if s, ok := leafSource(g, "to_policy_year"); ok {
		return "for a number of policy years " + readWords(s, nil)
	}
	switch {
	case g.Lifetime:
		return "for life"
	case g.ToAge > 0:
		return fmt.Sprintf("to age %d", g.ToAge)
	case g.ToPolicyYear > 0:
		return fmt.Sprintf("for %d policy %s", g.ToPolicyYear, plural(g.ToPolicyYear, "year", "years"))
	}
	return ""
}

// sgSummary is a guarantee's collapsed row: "Shadow account · to age 121 ·
// credited 0.055 · own charges and COI", "Minimum premiums · to age 85 · no
// catch-up".
func sgSummary(g *assumptions.SecondaryGuarantee) string {
	parts := []string{sgKindWords[g.Kind]}
	if parts[0] == "" {
		return ""
	}
	if s, ok := leafSource(g, "to_age"); ok {
		parts = append(parts, "to age "+readShort(s))
	} else if s, ok := leafSource(g, "to_policy_year"); ok {
		parts = append(parts, "policy years "+readShort(s))
	} else if d := durationWords(g); d != "" {
		parts = append(parts, d)
	}
	switch g.Kind {
	case assumptions.SGShadowAccount:
		parts = append(parts, "credited "+creditedShort(g.CreditedRate), "own charges and COI")
	case assumptions.SGCumulativePremium:
		if m, ok := flatOf(g.MinimumPremium); ok && m.Table == nil && g.MinimumPremium.IsSet() {
			parts = append(parts, fmtMoney(m.Annual)+" per year")
		} else if ok && m.Table != nil {
			parts = append(parts, "per 1,000 of face")
		} else if !ok {
			parts = append(parts, "minimum premium "+readShort(g.MinimumPremium.Source()))
		}
	case assumptions.SGSpecifiedPremium:
		if !g.HasSpecifiedPremium {
			parts = append(parts, "each policy's specified premium")
		} else if x, ok := flatOf(g.SpecifiedPremium); ok {
			parts = append(parts, fmtMoney(x)+" per year")
		} else {
			parts = append(parts, "specified premium "+readShort(g.SpecifiedPremium.Source()))
		}
	}
	if !g.CatchUp {
		parts = append(parts, "no catch-up")
	}
	return strings.Join(parts, " · ")
}

// creditedShort is a shadow account's credited rate in a few words.
func creditedShort(v assumptions.Varying[assumptions.SGRate]) string {
	r, ok := flatOf(v)
	switch {
	case !ok:
		return readShort(v.Source())
	case r.Source != nil:
		return "at a scenario rate"
	case len(r.ByPolicyYear) == 1:
		return shareWord(r.ByPolicyYear[0])
	case len(r.ByPolicyYear) == 0:
		return "—"
	}
	return "by policy year"
}

// creditedWords is a shadow account's credited rate in a sentence's words.
func creditedWords(v assumptions.Varying[assumptions.SGRate]) string {
	r, ok := flatOf(v)
	switch {
	case !ok:
		return "a rate " + readWords(v.Source(), shareWord)
	case r.Source != nil:
		s := r.Source
		w := "the " + s.Tenor + " scenario rate"
		if s.Tenor == "" {
			w = shareWord(s.Rate) + " per year"
		} else if s.Scalar != 1 && s.Scalar != 0 {
			w = fmtNum(s.Scalar) + " × " + w
		}
		if s.Spread != 0 {
			w += fmt.Sprintf(" %s %s", map[bool]string{true: "+", false: "−"}[s.Spread > 0], shareWord(abs(s.Spread)))
		}
		return w
	}
	w := vectorWords(r.ByPolicyYear, shareWord)
	if strings.HasSuffix(w, " every year") {
		return w
	}
	return w + " per year"
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// vectorWords is a list by policy year (the last repeating) in words:
// "0.05 every year", "0.10 in year 1, then 0.05", "0.07 in years 1–10, then
// 0".
func vectorWords(xs []float64, word func(float64) string) string {
	if len(xs) == 0 {
		return "none"
	}
	type run struct {
		v        float64
		from, to int
	}
	var rs []run
	for i, x := range xs {
		if n := len(rs); n > 0 && rs[n-1].v == x {
			rs[n-1].to = i + 1
			continue
		}
		rs = append(rs, run{x, i + 1, i + 1})
	}
	if len(rs) == 1 {
		return word(rs[0].v) + " every year"
	}
	var head []string
	for _, r := range rs[:len(rs)-1] {
		head = append(head, word(r.v)+" in "+yearRunWords(r.from, r.to, false))
	}
	if len(head) > 4 {
		head = append(head[:3], "…")
	}
	return strings.Join(head, ", ") + ", then " + word(rs[len(rs)-1].v)
}

// fmtMoney is an amount with thousands separators: 4200 is "4,200".
func fmtMoney(x float64) string {
	s := fmtNum(x)
	whole, frac, _ := strings.Cut(s, ".")
	neg := strings.HasPrefix(whole, "-")
	whole = strings.TrimPrefix(whole, "-")
	var b strings.Builder
	for i, c := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	out := b.String()
	if frac != "" {
		out += "." + frac
	}
	if neg {
		out = "-" + out
	}
	return out
}

// sgText is a guarantee's read-back: its test and how long it runs, its
// kind's terms, a missed premium and the policy loans.
func sgText(g *assumptions.SecondaryGuarantee) string {
	var parts []string
	d := durationWords(g)
	switch g.Kind {
	case assumptions.SGShadowAccount:
		parts = append(parts, "Passes while its shadow account is at least 0, "+d+".")
		c := "The shadow account is credited " + creditedWords(g.CreditedRate)
		bonus, bonusRead := leafSource(g, "interest_bonus")
		from, fromRead := leafSource(g, "interest_bonus_from_year")
		if g.InterestBonusFromYear > 0 || bonusRead || fromRead {
			b, y := shareWord(g.InterestBonus)+" per year", fmt.Sprintf("policy year %d", g.InterestBonusFromYear)
			if bonusRead {
				b = "a bonus " + readWords(bonus, shareWord)
			}
			if fromRead {
				y = "a policy year " + readWords(from, nil)
			}
			c += ", plus " + b + " from " + y
		}
		if neg, ok := leafSource(g, "negative_balance_rate"); ok {
			c += "; while negative, it grows at a rate " + readWords(neg, shareWord)
		} else if g.HasNegativeBalanceRate {
			c += "; while negative, it grows at " + shareWord(g.NegativeBalanceRate) + " per year"
		} else {
			c += "; while negative, it grows at its credited rate"
		}
		parts = append(parts, c+".")
		parts = append(parts, "Its own charges: "+strings.Join(shadowCharges(g), "; ")+". Charges left blank are none, not the policy's.")
	case assumptions.SGCumulativePremium:
		paid := "premiums paid"
		if g.WithdrawalsReducePremiumsPaid {
			paid = "premiums paid less withdrawals"
		}
		parts = append(parts, "Passes while "+paid+", accumulated, are at least the minimum premiums due, accumulated, "+d+".")
		m := "The minimum premium is "
		if mp, ok := flatOf(g.MinimumPremium); !ok {
			m += readWords(g.MinimumPremium.Source(), fmtMoney) + ", per year"
		} else if mp.Table != nil {
			m += "a rate per 1,000 of face from " + filepath.Base(mp.Table.Name) + ", by issue age and policy year"
		} else {
			m += fmtMoney(mp.Annual) + " per year"
		}
		if g.Accrual == assumptions.SGAccrueAnnual {
			m += ", due at each policy anniversary"
		} else {
			m += ", due a twelfth each month"
		}
		if r, ok := leafSource(g, "interest_rate"); ok {
			m += "; both sides accumulate at a rate " + readWords(r, shareWord)
		} else if g.InterestRate != 0 {
			m += "; both sides accumulate at " + shareWord(g.InterestRate) + " per year"
		} else {
			m += ", with no interest"
		}
		parts = append(parts, m+".")
		if g.WithdrawalsReducePremiumsPaid {
			parts = append(parts, "Withdrawals count against it.")
		} else {
			parts = append(parts, "Withdrawals do not count against it.")
		}
	case assumptions.SGSpecifiedPremium:
		s := "Passes while premiums paid less withdrawals are at least the specified premiums due, with no interest, " + d + ". Withdrawals count against it. The specified premium is "
		if !g.HasSpecifiedPremium {
			s += "each policy's own, from the in-force file."
		} else if x, ok := flatOf(g.SpecifiedPremium); ok {
			s += fmtMoney(x) + " per year."
		} else {
			s += readWords(g.SpecifiedPremium.Source(), fmtMoney) + ", per year."
		}
		parts = append(parts, s)
	}
	parts = append(parts, openingWords(g)...)
	if g.CatchUp {
		parts = append(parts, "A missed premium can be caught up: a failed test can pass again later.")
	} else {
		parts = append(parts, "A missed premium ends the guarantee: it is lost the first month its test fails.")
	}
	switch g.Loans {
	case assumptions.SGLoansSubtract:
		parts = append(parts, "Policy loans count against it.")
	case assumptions.SGLoansVoid:
		parts = append(parts, "A policy loan ends it.")
	case assumptions.SGLoansIgnore:
		parts = append(parts, "Policy loans are ignored.")
	}
	return strings.Join(parts, " ")
}

// openingWords are the guarantee's own openings at the valuation date in
// words, those it gives (a shadow account's value; a premium guarantee's
// premiums paid and minimum due); none for one left out (the record's,
// else rebuilt from the policy's history).
func openingWords(g *assumptions.SecondaryGuarantee) []string {
	var out []string
	one := func(name, is string, v assumptions.Varying[float64]) {
		if !v.IsSet() {
			return
		}
		w := sourcedWords(v, fmtMoney, fmtMoney)
		if s := v.Source(); s.Column != "" && !s.HasDefault {
			w += " (a blank cell: the policy's own, else rebuilt from its history)"
		}
		out = append(out, "At the valuation date, its "+name+" "+is+" "+w+".")
	}
	if g.Kind == assumptions.SGShadowAccount {
		one("shadow account", "is", g.OpeningValue)
	} else {
		one("premiums paid", "are", g.PremiumsPaid)
		one("minimum premiums due", "are", g.MinimumDue)
	}
	return out
}

// shadowCharges are a shadow account's charges in words, the blank ones
// left out (none).
func shadowCharges(g *assumptions.SecondaryGuarantee) []string {
	var out []string
	if g.HasCOITable {
		w := "cost of insurance from "
		if t, ok := flatOf(g.COITable); ok && t != nil {
			w += filepath.Base(t.Name)
		} else {
			w += "a table " + readWords(g.COITable.Source(), nil)
		}
		if x, ok := flatOf(g.COIScalar); !ok {
			w += " × a scale " + readWords(g.COIScalar.Source(), nil)
		} else if x != 1 {
			w += " × " + fmtNum(x)
		}
		if x, ok := flatOf(g.COIAdditive); !ok {
			w += " + an addition " + readWords(g.COIAdditive.Source(), nil)
		} else if x != 0 {
			w += " + " + fmtNum(x)
		}
		out = append(out, w)
	} else if a, ok := flatOf(g.COIByAge); ok {
		out = append(out, fmt.Sprintf("cost of insurance by attained age from age %d", a.StartAge))
	} else {
		out = append(out, "cost of insurance by attained age, "+readWords(g.COIByAge.Source(), nil))
	}
	vec := func(name string, v assumptions.Varying[[]float64], word func(float64) string, unit string) {
		xs, ok := flatOf(v)
		switch {
		case !ok:
			out = append(out, name+" "+readWords(v.Source(), word)+unit)
		case len(xs) > 0 && !allZero(xs):
			out = append(out, name+" of "+vectorWords(xs, word)+unit)
		}
	}
	if g.HasLoadSplit {
		vec("a premium load up to target", g.PremiumLoadUpToTarget, shareWord, "")
		vec("a premium load above target", g.PremiumLoadExcess, shareWord, "")
	} else {
		vec("a premium load", g.PremiumLoad, shareWord, "")
	}
	vec("a charge per 1,000 of face", g.Per1000FaceMonthly, fmtNum, " per month")
	num := func(name string, v assumptions.Varying[float64], word func(float64) string, unit string) {
		x, ok := flatOf(v)
		switch {
		case !ok:
			out = append(out, name+" "+readWords(v.Source(), word)+unit)
		case x != 0:
			out = append(out, name+" of "+word(x)+unit)
		}
	}
	num("a policy fee", g.PolicyFeeMonthly, fmtNum, " per month")
	num("a charge", g.PctOfAVAnnual, shareWord, " of the shadow account per year")
	return out
}
