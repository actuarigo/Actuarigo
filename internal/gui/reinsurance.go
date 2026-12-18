package gui

// What the product page's Reinsurance section (web/pages/reinsurance.js)
// reads about each product type, from the feature table
// (projection/products.go): the treaty forms it takes, whether a retention
// or a layer limit can be held on its face, and the net amount at risk a
// new YRT treaty on it is given. The section draws a ladder of face bands
// for a product that takes YRT and a share stack for one that does not; no
// list of product names is kept here or on the page. The line's NAR basis
// picker (one for every YRT treaty on the line, as the engine requires)
// offers the bases the product's YRT treaties normally use.

import (
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// reinsuranceProduct is one product type's entry.
type reinsuranceProduct struct {
	Forms          []string `json:"forms"`
	TakesRetention bool     `json:"takes_retention"`
	// NARBasis is the nar_basis a new YRT treaty is written with: the
	// death benefit less the account value on an account value product,
	// else the death benefit (the loader's default); "" when the product
	// takes no YRT.
	NARBasis string `json:"nar_basis,omitempty"`
	// NARChoices are the picker's bases, the default first; NARAlways: the
	// basis is written on every YRT treaty, the default included (an
	// account value product, where the engine requires it), else the
	// default is written as no key; NARHelp is the picker's tooltip.
	NARChoices []productTypeInfo `json:"nar_choices,omitempty"`
	NARAlways  bool              `json:"nar_always,omitempty"`
	NARHelp    string            `json:"nar_help,omitempty"`
	// DeathBenefitVaries: the product's death benefit can differ from its
	// face whatever the record, so a YRT band given no retention_basis
	// follows the amount at risk (constant).
	DeathBenefitVaries bool `json:"death_benefit_varies,omitempty"`
	// RetentionDefault is the retention_basis a YRT band given none takes
	// on every policy of the product (constant where the death benefit
	// always varies), or "" where it depends on the policy
	// (projection's deathBenefitLevel), RetentionDefaultNote saying how.
	// Both are empty on a product that takes no YRT.
	RetentionDefault     string `json:"retention_default,omitempty"`
	RetentionDefaultNote string `json:"retention_default_note,omitempty"`
}

// retentionByPolicyNote is the treaty page's default retention basis on a
// product whose death benefit is level on some policies only (the cases
// of projection's deathBenefitLevel, in the page's words).
const retentionByPolicyNote = "Given no choice, a policy whose death benefit stays at its face keeps the share of its face ceded at the start (Proportional); " +
	"a policy whose death benefit changes (a face that grows or shrinks, a graded or limited benefit, a return of premium on death, " +
	"paid-up additions or attached bonuses, or an endowment reduced by its survival payments) follows the amount at risk each month (Constant)."

// reinsuranceProducts is every product type's entry, by id.
func reinsuranceProducts() map[string]reinsuranceProduct {
	out := map[string]reinsuranceProduct{}
	for _, p := range products {
		r := reinsuranceProduct{Forms: projection.ReinsuranceForms(p.ID), TakesRetention: projection.TakesExcessOfRetention(p.ID),
			DeathBenefitVaries: projection.DeathBenefitVaries(p.ID)}
		for _, f := range r.Forms {
			if f != string(reinsurance.YRT) {
				continue
			}
			r.RetentionDefault, r.RetentionDefaultNote = "", retentionByPolicyNote
			if r.DeathBenefitVaries {
				r.RetentionDefault, r.RetentionDefaultNote = string(reinsurance.RetentionConstant), ""
			}
			r.NARBasis = string(reinsurance.NARDeathBenefit)
			r.NARChoices = labeled(string(reinsurance.NARDeathBenefit), "Death benefit", string(reinsurance.NARLessCashValue), "Death benefit less cash value",
				string(reinsurance.NARLessReserve), "Death benefit less reserve")
			r.NARHelp = "The amount the reinsurer is at risk for. On a traditional product this is normally the whole death benefit; a treaty may cede the death benefit less the cash value or less the reserve instead."
			if projection.ProductTakesAccountValue(p.ID) {
				r.NARBasis, r.NARAlways = string(reinsurance.NARLessAccountValue), true
				r.NARChoices = labeled(string(reinsurance.NARLessAccountValue), "Death benefit less account value", string(reinsurance.NARDeathBenefit), "Death benefit")
				r.NARHelp = "The amount the reinsurer is at risk for. On UL this is normally the death benefit less the account value."
			}
		}
		out[p.ID] = r
	}
	return out
}
