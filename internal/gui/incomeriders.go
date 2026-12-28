package gui

// Features and riders › Lifetime income riders (SPEC_V10): an FDA's or
// FIA's GLWB block, drawn by web/incomeriders.js as V0b's list of items
// over its designs. The block is one rider every policy holds (a map: the
// in-force glwb_rider is not read) or a list of named designs, each policy
// holding the one its glwb_rider names (a code of the in-force file,
// matched to a design or to none in Policy details' coded field row). A
// design's open row groups its inputs under Benefit base (switches: bonus
// on premiums, roll-up, step-ups), Income, Fee and Policyholder behavior,
// then a worked example and its read-back: the design read through the
// loader (assumptions.ReadGLWB) and put in words (describeIncomeRider).
// The schema's shape for the block is items: one block, or a list.

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// widgetIncomeRiders is the lifetime income riders block
// (web/incomeriders.js).
const widgetIncomeRiders = "income_riders"

// glwbRiderField is the in-force field naming a policy's design.
const glwbRiderField = "glwb_rider"

// describeIncomeRider puts one design (or the one block) in words: its
// collapsed row's line and its read-back, from the design the loader
// builds. item is the design as the page holds it (inner keys dotted).
func describeIncomeRider(f assumptionField, _ string, item map[string]any, key, path string) described {
	out := described{Errors: []describeError{}}
	raw, err := rawItem(f.Item, item)
	if err != nil {
		out.Errors = errorsAt(key, []string{key + ": " + uiErr(err)})
		return out
	}
	dir := ""
	if path != "" {
		dir = filepath.Dir(path)
	}
	g, err := assumptions.ReadGLWB([]byte(flow(raw)), key, dir)
	out.Summary = incomeSummary(g)
	if err != nil {
		out.Errors = errorsAt(key, splitErr(err))
		return out
	}
	out.Text = incomeText(g)
	if t := g.WithdrawalTable; t != nil {
		if w := withdrawalTableWords(t); w != "" {
			out.Parts = map[string]string{"withdrawal_pct_table": w}
		}
	}
	return out
}

// withdrawalTableWords describe a withdrawal table: its ages and years waited, and
// the key columns it varies by; "" before it is read.
func withdrawalTableWords(t *assumptions.GLWBWithdrawalTable) string {
	a0, a1 := t.Ages()
	if a1 == 0 {
		return ""
	}
	w0, w1 := t.Waits()
	s := fmt.Sprintf("Ages %d to %d at the first withdrawal × %d to %d years waited", a0, a1, w0, w1)
	if keys := t.Keys(); len(keys) > 0 {
		s += ", by " + strings.ReplaceAll(strings.Join(keys, ", "), "_", " ")
	}
	return s + "; held at the nearest age and years waited outside them."
}

// incomeSummary is a design's collapsed line: "5% at 65 · roll-up 7%
// simple for 10 years · step-ups · fee 0.95% of the benefit base".
func incomeSummary(g *assumptions.GLWB) string {
	var parts []string
	if w := withdrawalShort(g); w != "" {
		parts = append(parts, w)
	}
	if r := g.RollUp; r.Rate > 0 || r.Type == assumptions.RollUpCreditedInterest {
		parts = append(parts, "roll-up "+rollUpShort(r))
	}
	if g.Ratchet == assumptions.RatchetAnnual {
		parts = append(parts, "step-ups")
	}
	if g.FeePct > 0 {
		parts = append(parts, "fee "+shareWord(g.FeePct)+" of the "+feeBaseWords(g))
	} else {
		parts = append(parts, "no fee")
	}
	return strings.Join(parts, " · ")
}

// withdrawalShort is the withdrawal share in a few words: the table's
// file, or the share at the first age the table gives (or "by age").
func withdrawalShort(g *assumptions.GLWB) string {
	if g.WithdrawalTable != nil {
		return "withdrawals from " + filepath.Base(g.WithdrawalTable.Path)
	}
	if s, ok := withdrawalSource(g); ok {
		return "withdrawals " + readShort(s)
	}
	steps, ok := flatOf(g.WithdrawalPct)
	switch {
	case !ok:
		return "withdrawals that vary by policy"
	case len(steps) == 0:
		return ""
	case len(steps) == 1:
		return shareWord(steps[0].Value) + " at any age"
	}
	return fmt.Sprintf("%s at %d", shareWord(steps[0].Value), int(steps[0].At))
}

// withdrawalSource is the one column or table a withdrawal share by age is
// read from (WithdrawalRates: a table's).
func withdrawalSource(g *assumptions.GLWB) (assumptions.ReadSource, bool) {
	if isGiven(g.WithdrawalRates) {
		return oneSource(g.WithdrawalRates)
	}
	return oneSource(g.WithdrawalPct)
}

// rollUpShort is a roll-up in a few words: "7% simple for 10 years".
func rollUpShort(r assumptions.GLWBRollUp) string {
	var s string
	switch r.Type {
	case assumptions.RollUpCreditedInterest:
		s = numWord(r.Multiplier) + " × credited"
		if r.Rate > 0 {
			s = shareWord(r.Rate) + " + " + s
		}
	case assumptions.RollUpSimple:
		s = shareWord(r.Rate) + " simple"
	default:
		s = shareWord(r.Rate) + " compound"
	}
	return fmt.Sprintf("%s for %d %s", s, r.Years, plural(r.Years, "year", "years"))
}

// feeBaseWords is what the fee is charged on.
func feeBaseWords(g *assumptions.GLWB) string {
	if g.FeeOnAV {
		return "account value"
	}
	return "benefit base"
}

// incomeText is a design's read-back: its benefit base, its income, its
// fee and the policyholders' behavior.
func incomeText(g *assumptions.GLWB) string {
	var parts []string
	base := "The benefit base starts at the premiums paid"
	if g.BaseBonus > 0 {
		base += fmt.Sprintf(", plus a bonus of %s on premiums paid in the first %d %s", shareWord(g.BaseBonus), g.BaseBonusMonths, plural(g.BaseBonusMonths, "month", "months"))
	}
	if r := g.RollUp; r.Rate > 0 || r.Type == assumptions.RollUpCreditedInterest {
		var how string
		switch r.Type {
		case assumptions.RollUpCreditedInterest:
			how = numWord(r.Multiplier) + " × the year's credited rate"
			if r.Rate > 0 {
				how = shareWord(r.Rate) + " plus " + how
			}
			how = "by " + how
		case assumptions.RollUpSimple:
			how = "by " + shareWord(r.Rate) + " per year, simple"
		default:
			how = "by " + shareWord(r.Rate) + " per year, compound"
		}
		from := "issue"
		if r.From == assumptions.RollUpFromValuation {
			from = "the valuation date"
		}
		base += fmt.Sprintf("; it rolls up %s, for %d %s from %s", how, r.Years, plural(r.Years, "year", "years"), from)
		if r.UntilFirstWithdrawal {
			base += ", until the first withdrawal"
		}
	} else {
		base += "; it does not roll up"
	}
	switch {
	case g.Ratchet != assumptions.RatchetAnnual:
		base += ", and never steps up."
	case g.RatchetAfterWithdrawals:
		base += ", and steps up to the account value at each anniversary, also once withdrawals start."
	default:
		base += ", and steps up to the account value at each anniversary until withdrawals start."
	}
	parts = append(parts, base)
	income := "Income is " + withdrawalWords(g) + ", locked at the first withdrawal"
	if when := availableWords(g); when != "" {
		income += "; it can start " + when
	}
	if g.IncomeIncrease == assumptions.IncomeIncreaseCredited {
		income += "; it then rises with the credited interest"
		if m := g.CreditedMultiplier(); m != 1 {
			income += " (× " + numWord(m) + ")"
		}
	} else {
		income += "; it then stays level"
	}
	if g.ExcessTreatment == assumptions.ExcessDollarForDollar {
		income += ". Excess withdrawals cut the base dollar for dollar."
	} else {
		income += ". Excess withdrawals cut the base pro rata."
	}
	parts = append(parts, income)
	if g.FeePct > 0 {
		fee := fmt.Sprintf("The fee is %s per year of the %s, taken %s", shareWord(g.FeePct), feeBaseWords(g), map[bool]string{true: "once a year", false: "monthly"}[g.FeeAnnual])
		if g.FeeYears > 0 {
			fee += fmt.Sprintf(", for %d policy %s", g.FeeYears, plural(g.FeeYears, "year", "years"))
		} else {
			fee += ", for life"
		}
		parts = append(parts, fee+".")
	} else {
		parts = append(parts, "There is no fee.")
	}
	parts = append(parts, behaviorWords(g))
	return strings.Join(parts, " ")
}

// withdrawalWords is the withdrawal share in a sentence's words.
func withdrawalWords(g *assumptions.GLWB) string {
	if t := g.WithdrawalTable; t != nil {
		w := "a share of the base from " + filepath.Base(t.Path) + ", by age at the first withdrawal and years waited"
		if a0, a1 := t.Ages(); a1 > 0 {
			w0, w1 := t.Waits()
			w += fmt.Sprintf(" (ages %d to %d, %d to %d years waited)", a0, a1, w0, w1)
		}
		return w
	}
	if s, ok := withdrawalSource(g); ok {
		return "a share of the base " + readWords(s, shareWord)
	}
	steps, ok := flatOf(g.WithdrawalPct)
	switch {
	case !ok:
		return "a share of the base that varies by policy"
	case len(steps) == 1:
		return shareWord(steps[0].Value) + " of the base per year"
	}
	var each []string
	for _, s := range steps {
		each = append(each, fmt.Sprintf("%s from %d", shareWord(s.Value), int(s.At)))
	}
	if len(each) > 4 {
		each = append(each[:3], "…", each[len(each)-1])
	}
	return strings.Join(each, ", ") + " of the base per year, by age at the first withdrawal"
}

// availableWords is when income can start: "from age 60 and after 5
// policy years"; "" when it can start any time.
func availableWords(g *assumptions.GLWB) string {
	var w []string
	if g.IncomeMinAge > 0 {
		w = append(w, fmt.Sprintf("from age %d", g.IncomeMinAge))
	}
	if g.IncomeAfterYears > 0 {
		w = append(w, fmt.Sprintf("after %d policy %s", g.IncomeAfterYears, plural(g.IncomeAfterYears, "year", "years")))
	}
	return strings.Join(w, " and ")
}

// behaviorWords are the policyholders' behavior: who takes income, how
// much of it, and surrenders by moneyness.
func behaviorWords(g *assumptions.GLWB) string {
	var take string
	if g.ByPolicyYear {
		xs, ok := flatOf(g.UtilizationByPolicyYear)
		switch {
		case !ok:
			take = variesWords(g.UtilizationByPolicyYear, "a share", shareWord)
		default:
			take = "a share by policy year (" + vectorWords(xs, shareWord) + ")"
		}
	} else {
		steps, ok := flatOf(g.UtilizationByAge)
		switch {
		case !ok:
			take = variesWords(g.UtilizationByAge, "a share", shareWord)
		case len(steps) == 0 || (len(steps) == 1 && steps[0].Value == 0):
			take = "none"
		default:
			var each []string
			for _, s := range steps {
				each = append(each, fmt.Sprintf("%s from %d", shareWord(s.Value), int(s.At)))
			}
			if len(each) > 4 {
				each = append(each[:3], "…", each[len(each)-1])
			}
			take = "a share by age (" + strings.Join(each, ", ") + ")"
		}
	}
	s := "No policyholders take income"
	if take != "none" {
		s = "Policyholders take income: " + take + ", each taking " + shareWord(g.Efficiency) + " of the guaranteed amount"
	}
	if len(g.LapseFactor) == 0 {
		return s + "; surrenders do not change with moneyness."
	}
	var f []string
	for _, x := range g.LapseFactor {
		f = append(f, fmt.Sprintf("× %s from %s", numWord(x.Value), numWord(x.At)))
	}
	return s + "; surrenders by moneyness (benefit base ÷ account value): " + strings.Join(f, ", ") + "."
}

// glwbBlockKey is the GLWB block's key in a product's assumptions: an
// FDA's or an FIA's; "" for another product.
func glwbBlockKey(product string) string {
	switch product {
	case projection.ProductFDA:
		return fdaContract + "glwb"
	case projection.ProductFIA:
		return fiaContract + "glwb"
	}
	return ""
}

// glwbDesigns are a basis' income rider designs, by name; nil for one
// block (glwb_rider is then not read) or none.
func glwbDesigns(b *assumptions.Basis) []string {
	if b == nil {
		return nil
	}
	var terms *assumptions.ContractTerms
	switch {
	case b.AccountValue != nil:
		terms = &b.AccountValue.ContractTerms
	case b.FixedIndexedAnnuity != nil:
		terms = &b.FixedIndexedAnnuity.ContractTerms
	default:
		return nil
	}
	var out []string
	for _, d := range terms.GLWBDesigns {
		out = append(out, d.Name)
	}
	return out
}

// resolveRiderCodes matches the codes of glwb_rider's column to the
// basis' designs: a code reads as its code table's value (or itself), and
// is matched when that is a design or none; a code not matched suggests
// the design (or none) its words name. It returns the field's choices:
// the designs, then none.
func resolveRiderCodes(cf *codedField, values map[string]string, designs []string) []string {
	choices := append(append([]string(nil), designs...), assumptions.GLWBNone)
	// match is the engine's lookup (projection/glwb.go glwbDesign): a
	// design by its exact name, none in any case. suggest is forgiving of
	// case, for the code table's suggestion.
	match := func(v string) string {
		v = strings.TrimSpace(v)
		if strings.EqualFold(v, assumptions.GLWBNone) {
			return assumptions.GLWBNone
		}
		if slices.Contains(designs, v) {
			return v
		}
		return ""
	}
	suggest := func(v string) string {
		for _, c := range choices {
			if strings.EqualFold(c, strings.TrimSpace(v)) {
				return c
			}
		}
		return ""
	}
	if cf == nil {
		return choices
	}
	cf.Unmatched, cf.UnmatchedPolicies = 0, 0
	for i := range cf.Codes {
		c := &cf.Codes[i]
		v := c.Code
		if values != nil {
			var ok bool
			if v, ok = codeOf(values, c.Code); !ok {
				v = ""
			}
		}
		c.Value, c.Unmatched, c.Suggest = match(v), false, ""
		if c.Value == "" {
			c.Unmatched, c.Suggest = true, suggest(c.Code)
			cf.Unmatched++
			cf.UnmatchedPolicies += c.Policies
		}
	}
	return choices
}
