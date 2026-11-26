package projection

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/reinsurance"
)

// Treaty-set validation (SPEC_R2a): the rules on a line's treaties
// taken together, checked when the line's treaty files load, after they
// are joined (reinsurance.Join) and their defaults set, with the line's
// product known:
//
//   - Face-based retentions and layers require a product with a face.
//     A payout annuity can use a quota share instead.
//   - nar_basis: on an account value product (productTakesAccountValue)
//     every YRT treaty must give it; there is no default. On any other
//     product it defaults to death_benefit, and
//     death_benefit_less_account_value is refused (no account value).
//   - One NAR basis per line (F1): treaties on different bases measure
//     their bands in different amounts, so together they can cede more
//     than the policy's net amount at risk.
//   - A YRT treaty beside a proportional treaty (coinsurance, or modco,
//     which also models funds withheld) applies to the retained net amount
//     at risk (applies_to_retained: true) (F2): on the whole net amount at
//     risk it would cede again dollars the proportional treaty already
//     cedes a share of. Refused whatever the shares add up to.
//
// A treaty file joined onto several lines is checked on each, with that
// line's product.

// TreatySetError is one error of CheckTreatySet: Treaty is the
// treaty it is about, "" when it is about the line's treaties together
// (their NAR bases). Its message is the whole text.
type TreatySetError struct {
	Treaty, Msg string
}

func (e *TreatySetError) Error() string { return e.Msg }

// productWords is a product as a message names it.
var productWords = map[string]string{
	ProductPreneed:   "preneed",
	ProductWholeLife: "whole life",
	ProductTerm:      "term",
	ProductEndowment: "an endowment",
	ProductSPIA:      "a payout annuity",
	ProductFDA:       "a fixed deferred annuity",
	ProductFIA:       "a fixed indexed annuity",
	ProductUL:        "UL",
	ProductIUL:       "IUL",
	ProductISWL:      "ISWL",
}

// aProduct is the product word with its article: "a UL", "an IUL", "an
// ISWL" (an initial U is read "you").
func aProduct(product string) string {
	w := productWord(product)
	if strings.HasPrefix(w, "a ") || strings.HasPrefix(w, "an ") {
		return w
	}
	if strings.ContainsRune("AEIOaeio", rune(w[0])) {
		return "an " + w
	}
	return "a " + w
}

// productWord is productWords' entry, or the product's own name.
func productWord(product string) string {
	if w, ok := productWords[product]; ok {
		return w
	}
	return product
}

// CheckTreatySet checks a line's joined treaty set against the rules above,
// with the line's product: every error, joined, each naming the line
// (line, "" for none) and the treaties. YRT treaties the product does not
// take are left to CheckTreaties.
func CheckTreatySet(line, product string, ts *reinsurance.Treaties) error {
	if ts == nil {
		return nil
	}
	where := func(t *reinsurance.Treaty) string {
		if line == "" {
			return "treaty " + t.Name
		}
		return fmt.Sprintf("Line %q, treaty %s", line, t.Name)
	}
	var errs []error
	// Account-value annuities retain CheckTreaties' existing form/layer
	// validation and deal messages. This fills the non-account-value gap.
	for _, t := range ts.Treaties {
		if t.Layered() && !productTakesExcessOfRetention(product) && !productTakesAccountValue(product) {
			words := aProduct(product)
			msg := strings.ToUpper(words[:1]) + words[1:] + " has no face amount, so a retention in face amount cannot apply to it. Use a quota share, or leave the treaty off this product."
			errs = append(errs, &TreatySetError{Treaty: t.Name, Msg: where(t) + ": " + msg})
		}
	}
	if CheckReinsurance(product, string(reinsurance.YRT)) != nil {
		return errors.Join(errs...)
	}
	av := productTakesAccountValue(product)
	var bases []*reinsurance.Treaty // the YRT treaties whose basis is known
	for _, t := range ts.Treaties {
		if t.Form != reinsurance.YRT {
			continue
		}
		switch {
		case av && !t.NARBasisSet:
			errs = append(errs, &TreatySetError{Treaty: t.Name, Msg: fmt.Sprintf("%s: set nar_basis. On %s product the net amount at risk is usually the death benefit less the account value "+
				"(death_benefit_less_account_value). Use death_benefit only if the treaty really cedes the whole death benefit.", where(t), aProduct(product))})
			continue
		case !av && t.NARBasis == reinsurance.NARLessAccountValue:
			errs = append(errs, &TreatySetError{Treaty: t.Name, Msg: fmt.Sprintf("%s: nar_basis is %s, but %s has no account value. Use death_benefit, or leave nar_basis out.",
				where(t), t.NARBasis, productWord(product))})
			continue
		}
		bases = append(bases, t)
	}
	if mixed(bases) {
		parts := make([]string, len(bases))
		for i, t := range bases {
			parts[i] = t.Name + " uses " + string(t.NARBasis)
		}
		msg := "the YRT treaties measure the net amount at risk differently — " + strings.Join(parts, ", ") +
			". Use the same nar_basis on every YRT treaty on the line."
		if line != "" {
			msg = fmt.Sprintf("Line %q: %s", line, msg)
		}
		errs = append(errs, &TreatySetError{Msg: msg})
	}
	errs = append(errs, checkRetainedYRT(line, ts))
	return errors.Join(errs...)
}

// checkRetainedYRT is the F2 rule above: on a line with a coinsurance or
// modco treaty, each YRT treaty without applies_to_retained is an error.
func checkRetainedYRT(line string, ts *reinsurance.Treaties) error {
	var ceding []*reinsurance.Treaty
	forms := map[reinsurance.Form]bool{}
	for _, t := range ts.Treaties {
		if t.Ceding() {
			ceding = append(ceding, t)
			forms[t.Form] = true
		}
	}
	if len(ceding) == 0 {
		return nil
	}
	what := "coinsurance and modco"
	switch {
	case !forms[reinsurance.Modco]:
		what = "coinsurance"
	case !forms[reinsurance.Coinsurance]:
		what = "modco"
	}
	// Each proportional treaty with its share as written, and what it
	// already cedes: a flat share of the whole policy cedes that share of
	// every dollar; a layer, a share of the face in its layer; a share that
	// varies by policy (or is read from the in-force file), a share of the
	// policies it covers.
	parts := make([]string, len(ceding))
	total, kinds := 0.0, map[string]bool{}
	for i, t := range ceding {
		words, varies := shareWords(t)
		parts[i] = t.Name + ", " + words
		switch {
		case t.Layered():
			parts[i] += " of the face " + layerWords(t)
			kinds["layer"] = true
		case varies:
			kinds["varies"] = true
		default:
			total += t.MaxShare()
		}
	}
	one := len(ceding) == 1
	var already string
	switch {
	case len(kinds) == 0 && one:
		already = "which already cedes " + percentOf(total) + " of every dollar"
	case len(kinds) == 0:
		already = "which already cede " + percentOf(total) + " of every dollar"
	case one && kinds["layer"]:
		already = "which already cedes a share of the face in its layer"
	case one:
		already = "which already cedes a share of the policies it covers"
	default:
		already = "which already cede a share of the policies they cover"
	}
	var errs []error
	for _, t := range ts.Treaties {
		if t.Form != reinsurance.YRT || t.AppliesToRetained {
			continue
		}
		msg := fmt.Sprintf("%s cedes from the whole net amount at risk, but the line also has %s (%s), %s. "+
			"Set applies_to_retained: true on %s so it cedes from what the company keeps after %s.",
			t.Name, what, strings.Join(parts, "; "), already, t.Name, what)
		if line != "" {
			msg = fmt.Sprintf("Line %q: %s", line, msg)
		}
		errs = append(errs, &TreatySetError{Treaty: t.Name, Msg: msg})
	}
	return errors.Join(errs...)
}

// shareWords is a treaty's share as a message names it, and whether it
// varies by policy: "50%"; "100%" for a layer with no quota_share (all of
// it); "up to 40%" for a share whose rules give several values; "a share
// read from the in-force file".
func shareWords(t *reinsurance.Treaty) (string, bool) {
	switch {
	case t.Layered() && !t.QuotaShareSet:
		return "100%", false
	case t.QuotaShare.ReadsInforce():
		return "a share read from the in-force file", true
	case !t.QuotaShare.IsFlat():
		return "up to " + percentOf(t.MaxShare()), true
	}
	return percentOf(t.MaxShare()), false
}

// layerWords is a layered treaty's layer of the face: "from 600 to
// 1,000", or "above 600".
func layerWords(t *reinsurance.Treaty) string {
	lo := reinsurance.FormatAmount(t.Lower())
	if t.LayerLimit == nil {
		return "above " + lo
	}
	return "from " + lo + " to " + reinsurance.FormatAmount(*t.LayerLimit)
}

// percentOf is a share as a percentage, to 4 decimals at most: "50%".
func percentOf(x float64) string {
	return strconv.FormatFloat(math.Round(x*1e6)/1e4, 'f', -1, 64) + "%"
}

// mixed reports whether the treaties use more than one NAR basis.
func mixed(ts []*reinsurance.Treaty) bool {
	for _, t := range ts {
		if t.NARBasis != ts[0].NARBasis {
			return true
		}
	}
	return false
}
