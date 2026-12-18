package gui

// Riders (SPEC_V9, UI01_4c): the riders list. Each rider's sub-page
// (riders/<n>, web/riders.js) groups its inputs under Identity, Claims (by
// its kind), Premium (charged as a rate per 1,000 of its face or a share
// of the base premium), Term, After a claim and Commission and expense
// (blank: the base's), and ends in its read-back, the rider read through
// the loader (assumptions.ReadRider) and put in words (describeRider).

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
)

// kindVRiderRate is a rider's rate: a table, its scale and, for a premium,
// whether it is read at the attained age each year or level at the issue
// age (web/riders.js).
const kindVRiderRate = "v_rider_rate"

// ridersItem is the riders list on a product page, its items grouped.
func ridersItem() layoutItem {
	return field("riders").groups(widgetRiders).itemGroups(
		itemGroup{Heading: "Identity", Keys: []string{"name", "kind", "life"}},
		itemGroup{Heading: "Claims", Keys: []string{"claim_rate", "claim_cost_per_1000", "incidence", "acceleration", "mortality", "benefit_basis"}},
		itemGroup{Heading: "Premium", Keys: []string{"premium_per_1000", "premium_pct_of_base_premium", "premium_years", "premium_mode"},
			Pick: &itemPick{Label: "Charged as", Options: []itemPickOption{
				{Label: "A rate per 1,000 of its face", Keys: []string{"premium_per_1000", "premium_mode"}},
				{Label: "A share of the base premium", Keys: []string{"premium_pct_of_base_premium"}},
			}}},
		itemGroup{Heading: "Term", Keys: []string{"to_age", "term_years"}},
		itemGroup{Heading: "After a claim", Keys: []string{"premiums_after_claim", "residual_death_benefit"}},
		itemGroup{Heading: "Commission and expense", Keys: []string{"commission_pct_of_premium", "expense_pct_of_premium"}},
	)
}

// widgetRiders is the Riders page (UI01_4c): the riders as list rows, a
// sub-page each (riders/<n>), and the read-back (web/riders.js).
const widgetRiders = "riders"

// describeRider puts one rider in words: its collapsed row's line
// ("Accidental death · pays its face · to age 70") and its read-back.
func describeRider(f assumptionField, _ string, item map[string]any, key, _ string) described {
	raw, err := rawItem(f.Item, item)
	if err != nil {
		return described{Errors: []describeError{{Message: key + ": " + uiErr(err)}}}
	}
	i := 0
	fmt.Sscanf(key[strings.LastIndex(key, "[")+1:], "%d", &i)
	r, err := assumptions.ReadRider([]byte(flow(raw)), i)
	if err != nil {
		var errs []describeError
		for _, m := range splitErr(err) {
			k := innerKey("riders "+r.Name, m)
			if k == "" {
				k = innerKey(key, m)
			}
			errs = append(errs, describeError{Key: k, Message: m})
		}
		return described{Summary: riderSummary(r), Errors: errs}
	}
	return described{Text: riderReadBack(r), Summary: riderSummary(r), Errors: []describeError{}}
}

// riderKindWords are each kind's name on the page.
var riderKindWords = map[assumptions.RiderKind]string{
	assumptions.RiderAccidentalDeath: "Accidental death", assumptions.RiderTerm: "Term",
	assumptions.RiderClaimCost: "Claim cost", assumptions.RiderAcceleratedCI: "Accelerated critical illness",
}

// riderSummary is a rider's list row line: its kind, its basis in words
// (the rates it is read from), how long it covers.
func riderSummary(r *assumptions.Rider) string {
	if r.Kind == "" {
		return ""
	}
	return riderKindWords[r.Kind] + " · " + riderBasis(r) + " · " + riderCover(r, true)
}

// riderBasis is where a rider's claims are read from, short: "claim rate
// from adb_q.csv", "on a second life".
func riderBasis(r *assumptions.Rider) string {
	switch r.Kind {
	case assumptions.RiderTerm:
		if r.Life == assumptions.LifeSecondary {
			if r.Mortality.IsSet() {
				return "on a second life, mortality " + rateFrom(r.Mortality)
			}
			return "on a second life"
		}
		return "on the insured"
	case assumptions.RiderClaimCost:
		return "claim cost per 1,000 of " + benefitWords(r.BenefitBasis) + " " + rateFrom(r.ClaimCost)
	case assumptions.RiderAcceleratedCI:
		return "incidence " + rateFrom(r.Incidence)
	}
	return "claim rate " + rateFrom(r.ClaimRate)
}

// rateFrom is a rider rate's table, short: "from adb_q.csv", "varying by
// policy", "not set".
func rateFrom(v assumptions.Varying[*assumptions.RiderRate]) string {
	switch {
	case !v.IsSet():
		return "not set"
	case !v.IsFlat():
		return "varying by policy"
	}
	return "from " + filepath.Base(v.Values()[0].Path)
}

// benefitWords is a claim cost rider's benefit in words.
func benefitWords(b assumptions.RiderBenefitBasis) string {
	switch b {
	case assumptions.BenefitFace:
		return "the base's face"
	case assumptions.BenefitFixed:
		return "its amount"
	}
	return "the base's annual premium"
}

// riderCover is how long a rider covers: "to age 70", "for 20 years",
// both, or for life; long, after "until".
func riderCover(r *assumptions.Rider, short bool) string {
	age, years := "", ""
	if r.ToAge > 0 {
		age = fmt.Sprintf("age %d", r.ToAge)
		if r.Life == assumptions.LifeSecondary {
			age += " of the second life"
		}
	}
	if r.TermYears > 0 {
		years = fmt.Sprintf("%d years", r.TermYears)
	}
	switch {
	case age != "" && years != "":
		if short {
			return "to " + age + " or " + years
		}
		return "until " + age + " or for " + years + ", whichever ends first"
	case age != "":
		if short {
			return "to " + age
		}
		return "until " + age
	case years != "":
		return "for " + years
	}
	return "for life"
}

// rateWords is a rider rate in words: "adb_q.csv's rates", times its
// scale; "rates that vary by policy" when it varies; "a rate of 0" when
// none is set (the loader reads a blank rate as 0).
func rateWords(v assumptions.Varying[*assumptions.RiderRate]) string {
	if !v.IsFlat() {
		return "rates that vary by policy"
	}
	rr := v.Values()[0]
	if rr == nil || rr.Path == "" {
		return "a rate of 0 (none is set)"
	}
	s := filepath.Base(rr.Path) + "'s rates"
	if rr.Scalar != 1 {
		s += fmt.Sprintf(" times %s", numWord(rr.Scalar))
	}
	return s
}

// numWord is a number as written, without trailing zeros.
func numWord(x float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.4f", x), "0"), ".")
}

// riderReadBack is a rider's read-back: what it pays, at which rates and
// for how long; its premium, when it is paid and its commission and
// expenses.
func riderReadBack(r *assumptions.Rider) string {
	var claims string
	switch r.Kind {
	case assumptions.RiderAccidentalDeath:
		claims = fmt.Sprintf("%s pays its face on an accidental death, at %s, %s.", r.Name, rateWords(r.ClaimRate), riderCover(r, false))
	case assumptions.RiderTerm:
		if r.Life == assumptions.LifeSecondary {
			mort := "the base's mortality for the second life's sex and issue age"
			if r.Mortality.IsSet() {
				mort = rateWords(r.Mortality)
			}
			claims = fmt.Sprintf("%s pays its face when the second life dies, at %s, %s.", r.Name, mort, riderCover(r, false))
		} else {
			claims = fmt.Sprintf("%s pays its face when the insured dies, on the base's mortality, %s.", r.Name, riderCover(r, false))
		}
	case assumptions.RiderClaimCost:
		claims = fmt.Sprintf("%s costs %s per 1,000 of %s each year, %s.", r.Name, rateWords(r.ClaimCost), benefitWords(r.BenefitBasis), riderCover(r, false))
	case assumptions.RiderAcceleratedCI:
		after := "a claim ends the policy"
		if r.ResidualDeathBenefit {
			after = "a claimant stays in force on the face left, its premiums waived"
			if r.PremiumsContinue {
				after = "a claimant stays in force on the face left, paying its premiums"
			}
		}
		claims = fmt.Sprintf("%s pays its share of the face early on a critical illness, at %s, %s; %s.", r.Name, rateWords(r.Incidence), riderCover(r, false), after)
	default:
		return ""
	}
	var prem string
	switch {
	case r.Premium.IsSet():
		at := "at the attained age, repriced every year"
		if r.Premium.IsFlat() && r.Premium.Values()[0].Level {
			at = "at the issue age, level"
		}
		prem = fmt.Sprintf("Its premium is %s per 1,000 %s", strings.Replace(rateWords(r.Premium), "'s rates", "'s rate", 1), at)
	case r.PremiumPctOfBase.IsSet():
		share := "a share of the base premium that varies by policy"
		if r.PremiumPctOfBase.IsFlat() {
			share = shareWord(r.PremiumPctOfBase.Values()[0]) + " of the base premium"
		}
		prem = "Its premium is " + share
	default:
		return claims + " It has no premium of its own."
	}
	if r.PremiumYears > 0 {
		prem += fmt.Sprintf(" and paid for %d years", r.PremiumYears)
		if r.PremiumMode != "" {
			prem += ", " + r.PremiumMode + " once the base pays no more"
		}
	} else {
		// On a single premium base the rider keeps a schedule of its own to
		// the end of its cover (projection/riders.go newRiderSchedule).
		mode := r.PremiumMode
		if mode == "" {
			mode = "annual"
		}
		prem += " and paid with the base's premiums; on a single premium base, " + mode + " to the end of its cover"
	}
	return claims + " " + prem + ", with " + costWords(r) + "."
}

// costWords are a rider's commission and expenses: the base's, or its
// own share of its premium.
func costWords(r *assumptions.Rider) string {
	own := func(v *assumptions.Varying[float64], what string) string {
		if v == nil {
			return "the base's " + what
		}
		if !v.IsFlat() {
			return what + " that vary by policy"
		}
		return shareWord(v.Values()[0]) + " of its premium in " + what
	}
	if r.Commission == nil && r.Expense == nil {
		return "the base's commission and expenses"
	}
	return own(r.Commission, "commission") + " and " + own(r.Expense, "expenses")
}
