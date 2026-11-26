package gui

// The universal life page (SPEC_38f): its layout.
// Keys are under universal_life. unless shown otherwise. The contract,
// mechanics, charges (charges.go) and secondary guarantee blocks are IUL's too (IUL is UL's keys without crediting, plus
// strategies): each is a function of the block prefix (universal_life. or
// indexed_universal_life.), for IUL's layout to reuse.

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// ulPrefix is UL's block prefix.
const ulPrefix = "universal_life."

// ulLayout is UL's page (UI01_1 §3's table).
var ulLayout = pageLayout{
	Header: []layoutItem{field("basis_name")},
	Sections: pageSections(projection.ProductUL,
		section(secFeatures, ulFeaturesBlocks(ulPrefix)...),
		section(secPremiums, premiumsSection(projection.ProductUL)...),
		section(secCrediting, creditingSection(ulPrefix+"crediting", nil, nil,
			layoutBlock{Heading: "Account value bonus", Items: []layoutItem{field(ulPrefix + "account_value_bonus_pct_by_policy_year").
				label("Account value bonus, by policy year").column("Bonus rate").varied().
				help("An extra annual rate credited monthly on the whole account value, for policy years 1, 2, …, such as a persistency bonus from year 11. " + blankNone)}})...),
		section(secCharges, ulChargesSection(ulPrefix)...),
		mortalitySection(false),
		lapseSection(projection.ProductUL),
		withdrawalsSection(ulPrefix),
		loansSection(projection.ProductUL),
		commissionsSection(projection.ProductUL, nil),
		expensesSection(projection.ProductUL),
		ridersSection(),
		section(secModeling, lifeModelingBlock()),
	),
	NotOnPage: append(legacyScenarioKeys(projection.ProductUL), append(retiredKeys(projection.ProductUL), append(loanNotOnPage(projection.ProductUL), towardNotOnPage(projection.ProductUL)...)...)...),
}

// The UL Premiums page's widgets (UI01_2; web/premiums.js): the premium
// type as a pick-one that clears the other type's keys, the scheduled
// premium as a source field (In-force: each policy's modal_premium; Value:
// a share of the face or account value, premium.pct_by_policy_year, its
// base premium.pct_of a sub-row), and the paying period (Fixed years: the
// in-force pay_years; To age: universal_life.premium_stop_age, a sub-row).
const (
	widgetPremiumType      = "premium_type"
	widgetScheduledPremium = "scheduled_premium"
	widgetPayingPeriod     = "paying_period"
)

// ulPremiumsKeysOf are the keys a UL's or IUL's Premiums page read-back
// reads, under the block prefix p.
func ulPremiumsKeysOf(p string) []string {
	return []string{premiumTypeKey, premiumOfKey, premiumPctKey, premiumScaleKey, premiumBonusKey, premiumModeKey,
		p + persistencyKey, p + "premium_stop_age", "expenses.premium_tax"}
}

// describeULPremiums is the UL and IUL Premiums page's read-back, one
// paragraph: the premium (describePremium's words, the premium named
// scheduled, its mode), when premiums stop, the premium tax, and where the
// premium loads are set. The share of policies paying is the Premium paid
// block's formula lines' (describePremiumPaid), said here only when no
// scheduled premium is paid, in place of the premium's words. key is the
// block's persistency key (its prefix the block's). A value that is not
// the page's values (the persistency field's own) is describePremiumsPaid's.
func describeULPremiums(f assumptionField, product string, value any, key string) described {
	vals, _ := value.(map[string]any)
	if _, ok := vals[premiumTypeKey]; !ok {
		return describePremiumsPaid(f, product, value, key)
	}
	out := described{Errors: []describeError{}}
	prem := describePremium(f, product, vals, premiumTypeKey)
	paid := describePremiumsPaid(f, product, vals, key)
	out.Errors = append(append(out.Errors, prem.Errors...), paid.Errors...)
	if prem.Text == "" || paid.Text == "" {
		return out
	}
	const paying = "Premiums are paid for each policy's premium-paying years."
	words := strings.Replace(prem.Text, "its own premium", "its scheduled premium", 1)
	words = strings.TrimSpace(strings.Replace(words, paying, "", 1))
	r := &blockReader{values: vals, product: product}
	p := strings.TrimSuffix(key, persistencyKey)
	stop := "Premiums are paid for each policy's premium-paying years as the in-force file gives them."
	switch age, err := r.number(p + "premium_stop_age"); {
	case errors.Is(err, errVaries):
		stop = "Premiums are paid for each policy's premium-paying years, and stop at the anniversary at an age that varies by policy."
	case err == nil && age > 0:
		stop = "Premiums are paid for each policy's premium-paying years, and stop at the anniversary at age " + strconv.FormatFloat(age, 'f', -1, 64) + "."
	}
	share := ""
	// None paid: the premium's words would say otherwise.
	if paid.Text == noPremiumsPaid {
		words, stop, share = "", "", strings.ReplaceAll(paid.Text, "planned premium", "scheduled premium")
	}
	tax := taxWords(vals, product)
	words = strings.TrimSpace(strings.Replace(words, tax, "", 1)) // said after the share paid
	out.Errors = append(out.Errors, r.errs...)
	out.Text = strings.Join(slices.DeleteFunc([]string{words, stop, share, tax, "Premium loads are set in COI and charges."}, func(w string) bool { return w == "" }), " ")
	return out
}

// persistencyKey is a UL or IUL block's share of the planned premium paid,
// by policy year, under its prefix.
const persistencyKey = "premium_persistency_by_policy_year"

// The share paid's words for every premium paid (the share blank, or
// empty) and for none (all 0, given).
const (
	everyPremiumPaid = "Every scheduled premium is paid."
	noPremiumsPaid   = "No planned premiums are paid."
)

// readPremiumShare reads the share of the planned premium paid as the page
// holds it (value, the persistency field f's) through the loader
// (assumptions.ReadPremiumPersistency): the shares, whether they are blank
// (left out, or empty for every policy: every premium paid), and the
// messages, at key, of a value that does not load.
func readPremiumShare(f assumptionField, value any, key string) (assumptions.Varying[[]float64], bool, []describeError) {
	if vals, ok := value.(map[string]any); ok {
		if v, ok := vals[f.Key]; ok {
			value = v
		} else {
			value = nil
		}
	}
	var yml strings.Builder
	if value != nil {
		text, err := emitField(f, value, "", "")
		switch {
		case errors.Is(err, errOmit):
		case err != nil:
			return assumptions.Varying[[]float64]{}, false, errorsAt(persistencyKey, []string{key + ": " + uiErr(err)})
		default:
			fmt.Fprintf(&yml, "%s:%s\n", persistencyKey, text)
		}
	}
	v, err := assumptions.ReadPremiumPersistency([]byte(yml.String()))
	if err != nil {
		return v, false, errorsAt(persistencyKey, splitErr(err))
	}
	blank := yml.Len() == 0 || numericSourceBlank(value)
	return v, blank, nil
}

// describePremiumsPaid is the Premiums paid block's read-back, read
// through the loader (readPremiumShare): "Policies pay 0.95 of their
// planned premium in years 1–5, then 0.85.", rule by rule when it varies
// by policy; blank (left out, or empty) is "Every scheduled premium is
// paid." (PP_1); all 0 for every policy is "No planned premiums are
// paid." (SPEC_E1b).
func describePremiumsPaid(f assumptionField, _ string, value any, key string) described {
	out := described{Errors: []describeError{}}
	if vals, ok := value.(map[string]any); ok {
		if v, ok := vals[f.Key]; ok {
			value = v
		}
	}
	v, blank, errs := readPremiumShare(f, value, key)
	if errs != nil {
		out.Errors = errs
		return out
	}
	shares := v.Values()
	switch {
	case blank:
		out.Text = everyPremiumPaid
		return out
	case !v.ReadsInforce() && !slices.ContainsFunc(shares, func(xs []float64) bool { return len(xs) == 0 || !allZeros(xs) }):
		out.Text = noPremiumsPaid
		return out
	}
	rules, _ := decodeRules(value)
	if v.IsFlat() || len(rules) != len(shares) {
		out.Text = "Policies pay " + shareRuns(shares[0]) + "."
		if !v.IsFlat() {
			out.Text = "The share paid varies by policy."
		}
		return out
	}
	var parts []string
	for i, r := range rules {
		cond, err := emitWhen(r.When)
		if err != nil {
			cond = ""
		}
		w := "no planned premium is paid"
		switch {
		case numericRuleBlank(r):
			w = "every planned premium is paid"
		case !allZeros(shares[i]):
			w = "policies pay " + shareRuns(shares[i])
		}
		parts = append(parts, whenWords(cond)+": "+w+".")
	}
	out.Text = strings.Join(parts, " ")
	return out
}

// shareRuns is a share by policy year (the last repeats) in words, equal
// years together: "0.95 of their planned premium in years 1–5, then 0.85";
// one value is "0.9 of their planned premium in every year".
func shareRuns(xs []float64) string {
	type run struct {
		from, to int
		x        string
	}
	var runs []run
	for i, x := range xs {
		s := shareWord(x)
		if n := len(runs); n > 0 && runs[n-1].x == s {
			runs[n-1].to = i + 1
			continue
		}
		runs = append(runs, run{i + 1, i + 1, s})
	}
	const of = " of their planned premium"
	if len(runs) == 1 {
		return runs[0].x + of + " in every year"
	}
	years := func(r run) string {
		if r.to > r.from {
			return "years " + strconv.Itoa(r.from) + "–" + strconv.Itoa(r.to)
		}
		return "year " + strconv.Itoa(r.from)
	}
	var parts []string
	for i, r := range runs[:len(runs)-1] {
		w := r.x + " in " + years(r)
		if i == 0 {
			w = r.x + of + " in " + years(r)
		}
		parts = append(parts, w)
	}
	return strings.Join(parts, ", ") + ", then " + runs[len(runs)-1].x
}
