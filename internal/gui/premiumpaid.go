package gui

// The Premium paid block on UL's and IUL's Premiums page (PP_1): the
// change to the scheduled premium and the share of policies paying, under
// the engine's formula in words with the value of each factor in effect
// (describePremiumPaid), read through the loaders the page's read-back
// reads (readPremiumBlock, readPremiumShare). The formula's sentence and
// the page's context for the words (where the in-force file reads each
// policy's premium) are the read-back's extra, premium_paid in
// web/premiums.js.

import (
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
)

// premiumPaidKey is the Premium paid block's formula lines' read-back key
// (a Block describer: the product says which block, UL's or IUL's).
const premiumPaidKey = "premium_paid"

// widgetPremiumPaid is the formula lines' read-back extra (web/premiums.js).
const widgetPremiumPaid = "premium_paid"

// The extra's context for the words: where the in-force file reads each
// policy's scheduled premium (modal_premium), as the source field names
// it ("column:<name>", "value:<number>", "table:<file>", "rules", "" for
// not read), whether every value read is 0 or blank, and whether the file
// gives a record its own premiums by policy year.
const (
	premiumCtxSource = "$premium.source"
	premiumCtxZero   = "$premium.zero"
	premiumCtxByYear = "$premium.by_year"
)

// premiumPaidRows are UL's and IUL's Premium paid block (under the block
// prefix p): the formula lines, then the change to the scheduled premium
// (scale) and the share of policies paying.
func premiumPaidRows(product string, scale layoutItem) layoutBlock {
	p := prefixOf(product)
	rb := blockReadBack(premiumPaidKey, premiumTypeKey, premiumPctKey, premiumOfKey, premiumScaleKey, premiumModeKey, p+persistencyKey, sgListKey(p))
	rb.Extra = widgetPremiumPaid
	return layoutBlock{Heading: "Premium paid", Items: []layoutItem{rb, scale,
		blankStart(p + persistencyKey).label("Share of policies paying, by policy year").column("Share paying").varied().
			help("The expected share of policies that pay each scheduled premium, for policyholders who skip premiums. Blank: every policy pays.")}}
}

// describePremiumPaid is the Premium paid block's lines under the formula:
// each factor's value in effect, "Scheduled premium: in-force column
// modal_premium, annual · Change: none (× 1) · Share paying: blank, every
// policy (× 1)", then the exceptions that can apply to the product, a line
// each. A value that does not load leaves the words out (the page's
// read-back says why).
func describePremiumPaid(req describeRequest) described {
	out := described{Errors: []describeError{}}
	vals, _ := req.Value.(map[string]any)
	if vals == nil {
		vals = map[string]any{}
	}
	p := prefixOf(req.Product)
	prem, msgs := readPremiumBlock(vals, req.Product)
	f, ok := fieldByKey(p + persistencyKey)
	if prem == nil || len(msgs) > 0 || !ok {
		return out
	}
	share, blank, errs := readPremiumShare(f, vals, f.Key)
	if errs != nil {
		return out
	}
	if src, _ := vals[premiumCtxSource].(string); strings.HasPrefix(src, "column:") && vals[premiumCtxZero] != true && prem.Type != assumptions.FixedPct {
		out.Names = []string{strings.TrimPrefix(src, "column:")} // the user's column, not a key
	}
	lines := []string{"Scheduled premium: " + scheduledWords(prem, vals) + " · Change: " + changeWords(prem.ScaleByPolicyYear) +
		" · Share paying: " + payingWords(share, blank)}
	if vals[premiumCtxByYear] == true && prem.Type != assumptions.FixedPct {
		lines = append(lines, "A record with its own premiums by policy year in the in-force file pays those in place of the scheduled premium × change.")
	}
	if l, _ := vals[sgListKey(p)].([]any); len(l) > 0 {
		lines = append(lines, "A record paying the guarantee's minimum premium (premium pattern Minimum) pays exactly that, with no change or share applied.")
	}
	lines = append(lines, "Premiums stop at the end of the paying period.")
	out.Text = strings.Join(lines, "\n")
	return out
}

// noScheduledPremium is the scheduled premium's value when none is given.
const noScheduledPremium = "0 (no scheduled premium given)"

// scheduledWords is the scheduled premium's value: where each policy's
// premium comes from, as its source field names it, and its mode; a share
// of face or account value by policy year; 0 when none is given.
func scheduledWords(p *assumptions.Premium, vals map[string]any) string {
	if p.Type == assumptions.FixedPct {
		if p.PctByPolicyYear.IsFlat() && allZeros(firstList(p.PctByPolicyYear)) {
			return noScheduledPremium
		}
		base := "face"
		if p.PctOf == assumptions.PctOfAccountValue {
			base = "account value"
		}
		return byYearWords(p.PctByPolicyYear, "of "+base) + modeAfter(p.Mode)
	}
	src, _ := vals[premiumCtxSource].(string)
	kind, what, _ := strings.Cut(src, ":")
	if vals[premiumCtxZero] == true {
		kind = ""
	}
	switch kind {
	case "column":
		return "in-force column " + what + modeAfter(p.Mode)
	case "value":
		return what + modeAfter(p.Mode)
	case "table":
		return "table " + fileName(what) + modeAfter(p.Mode)
	case "rules":
		return "varies by policy" + modeAfter(p.Mode)
	}
	return noScheduledPremium
}

// modeAfter is the premium mode after the scheduled premium: ", annual",
// ", mode varies by policy", or each record's own from the in-force file.
func modeAfter(v assumptions.Varying[string]) string {
	ms := v.Values()
	switch {
	case !v.IsFlat():
		return ", mode varies by policy"
	case len(ms) == 1 && ms[0] != "":
		return ", " + ms[0]
	}
	return ", each record's premium mode"
}

// changeWords is the change to the scheduled premium by policy year: "none
// (× 1)", "× 1 in years 1 to 10, × 0.5 from year 11", or that it varies.
func changeWords(v assumptions.Varying[[]float64]) string {
	if !v.IsFlat() {
		return "varies by policy"
	}
	xs := firstList(v)
	if assumptions.LevelScale(xs) {
		return "none (× 1)"
	}
	return timesRuns(xs)
}

// payingWords is the share of policies paying: "blank, every policy (×
// 1)", "× 0.9", "× 1 in year 1, × 0.95 from year 2", or that it varies.
func payingWords(v assumptions.Varying[[]float64], blank bool) string {
	switch {
	case blank:
		return "blank, every policy (× 1)"
	case v.ReadsInforce() || !v.IsFlat():
		return "varies by policy"
	}
	return timesRuns(firstList(v))
}

// timesRuns is a list by policy year (the last repeats) as multiples, equal
// years together: "× 0.9", "× 1 in years 1 to 10, × 0.5 from year 11".
func timesRuns(xs []float64) string {
	runs := yearRunsOf(xs)
	if len(runs) == 1 {
		return "× " + timesWord(runs[0].x)
	}
	var out []string
	for i, r := range runs {
		out = append(out, "× "+timesWord(r.x)+" "+runYears(r, i == len(runs)-1))
	}
	return strings.Join(out, ", ")
}
