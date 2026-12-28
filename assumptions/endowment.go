package assumptions

import (
	"errors"
	"fmt"
	"slices"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Endowment holds an endowment line's maturity and survival benefits. Only
// product endowment takes it, and it must have it. In YAML:
//
//	endowment:
//	  maturity_pct_of_face: 1.0                 # optional; default 1
//	  survival_benefits:                        # optional; default none
//	    - {policy_year: 5,  pct_of_face: 0.20}
//	    - {policy_year: 10, pct_of_face: 0.20}
//	  face_after_survival_benefit: unchanged    # optional; or reduced
//	  death_benefit: face                       # optional; or none (pure endowment)
//
// maturity_pct_of_face and survival_benefits can vary by policy like any
// other assumption: a varying survival_benefits is a rule list whose values
// are schedules,
//
//	survival_benefits:
//	  - {plan: MB20, value: [{policy_year: 5, pct_of_face: 0.2}, {policy_year: 10, pct_of_face: 0.2}]}
//	  - {value: []}
//
// The two switches are one value for the line.
type Endowment struct {
	// MaturityPct is the maturity benefit as a share of the face, paid to
	// the policies in force at the end of the term.
	MaturityPct Varying[float64]
	// SurvivalBenefits are the benefits paid to the policies in force at the
	// end of the policy years given, in policy year order.
	SurvivalBenefits Varying[[]SurvivalBenefit]
	// FaceAfterSurvival is unchanged (the death benefit stays the full face)
	// or reduced (the death benefit falls by the share of face paid).
	FaceAfterSurvival string
	// DeathBenefit is face, or none for a pure endowment (deaths still
	// decrement, with no benefit).
	DeathBenefit string
}

// SurvivalBenefit is a survival benefit of PctOfFace × the face, paid at
// the end of policy year PolicyYear.
type SurvivalBenefit struct {
	PolicyYear int
	PctOfFace  float64
}

// Pays reports whether the benefit pays anything: one of 0% of the face is
// none, wherever a survival benefit is refused or changes a method.
func (sb SurvivalBenefit) Pays() bool { return sb.PctOfFace != 0 }

// The endowment switches' values; the first of each is the default.
var (
	FaceAfterSurvivalValues     = []string{"unchanged", "reduced"}
	EndowmentDeathBenefitValues = []string{"face", "none"}
)

// PolicyEndowment is the endowment block resolved for one policy.
type PolicyEndowment struct {
	MaturityPct      float64
	SurvivalBenefits []SurvivalBenefit
	// Reduced is face_after_survival_benefit: reduced.
	Reduced bool
	// NoDeathBenefit is death_benefit: none (a pure endowment).
	NoDeathBenefit bool
}

// PaysSurvival reports whether any survival benefit pays (SurvivalBenefit.Pays).
func (e *PolicyEndowment) PaysSurvival() bool {
	return slices.ContainsFunc(e.SurvivalBenefits, SurvivalBenefit.Pays)
}

// For resolves the block for one policy.
func (e *Endowment) For(p Policy) (*PolicyEndowment, error) {
	pct, err1 := e.MaturityPct.For(p)
	sb, err2 := e.SurvivalBenefits.For(p)
	if err := errors.Join(err1, err2); err != nil {
		return nil, err
	}
	return &PolicyEndowment{MaturityPct: pct, SurvivalBenefits: sb, Reduced: e.FaceAfterSurvival == "reduced",
		NoDeathBenefit: e.DeathBenefit == "none"}, nil
}

type survivalBenefitFile struct {
	PolicyYear *int     `yaml:"policy_year" blank:"0" blankclass:"feature"`
	PctOfFace  *float64 `yaml:"pct_of_face" blank:"0" blankclass:"feature"`
}

// survivalBenefits is survival_benefits as read: a schedule for every
// policy, or a rule list whose values are schedules. A schedule is itself a
// list of mappings, so it is told from a rule list by its first item's
// policy_year key.
type survivalBenefits Varying[[]survivalBenefitFile]

func (s *survivalBenefits) UnmarshalYAML(unmarshal func(any) error) error {
	var raw any
	if err := unmarshal(&raw); err != nil {
		return err
	}
	if list, ok := raw.([]any); ok && len(list) > 0 {
		if m, ok := list[0].(map[string]any); ok {
			if _, ok := m["policy_year"]; ok {
				var x []survivalBenefitFile
				if err := unmarshal(&x); err != nil {
					return err
				}
				*s = survivalBenefits(Flat(x))
				return nil
			}
		}
	}
	return (*Varying[[]survivalBenefitFile])(s).UnmarshalYAML(unmarshal)
}

type endowmentFile struct {
	MaturityPct       *Varying[float64] `yaml:"maturity_pct_of_face" blank:"1" blankclass:"multiplicative"` // optional; default 1
	SurvivalBenefits  *survivalBenefits `yaml:"survival_benefits"`                                          // optional; default none
	FaceAfterSurvival *string           `yaml:"face_after_survival_benefit"`                                // optional; default unchanged
	DeathBenefit      *string           `yaml:"death_benefit"`                                              // optional; default face
}

// build checks the block. The checks that need the policy (survival
// benefits within the term, no return of premium or grading with no death
// benefit) are the projection's. A survival benefit above 1 of the face
// (likely a percentage typed as 5 for 5%) is a warning on src.
func (f *endowmentFile) build(src *scenarioSource) (*Endowment, error) {
	const key = "endowment"
	e := &Endowment{MaturityPct: Flat(1.0), SurvivalBenefits: Flat([]SurvivalBenefit{}),
		FaceAfterSurvival: FaceAfterSurvivalValues[0], DeathBenefit: EndowmentDeathBenefitValues[0]}
	b := &block{key: key}
	e.MaturityPct = optional(b, f.MaturityPct, "maturity_pct_of_face", 1)
	b.add(NonNegative(&e.MaturityPct, b.at("maturity_pct_of_face"))...)
	e.FaceAfterSurvival = choice(b, f.FaceAfterSurvival, "face_after_survival_benefit", e.FaceAfterSurvival, FaceAfterSurvivalValues...)
	e.DeathBenefit = choice(b, f.DeathBenefit, "death_benefit", e.DeathBenefit, EndowmentDeathBenefitValues...)
	if f.SurvivalBenefits != nil {
		v := Varying[[]survivalBenefitFile](*f.SurvivalBenefits)
		if v.fromTable != nil || v.hasRowTable() { // no table holds a list of payments: never read as none
			b.addf("survival_benefits takes a list of payments ({policy_year, pct_of_face}), not %s", fromTableKey)
		}
		var err error
		e.SurvivalBenefits, err = MapVarying(v, b.at("survival_benefits"), func(list []survivalBenefitFile) ([]SurvivalBenefit, error) {
			out, err := buildSurvivalBenefits(list, e.FaceAfterSurvival == "reduced")
			for i, sb := range out {
				if sb.PctOfFace > 1 && src != nil {
					src.warn("%s.survival_benefits[%d]: pct_of_face %v is above 1 of the face (a 5%% benefit is 0.05)", key, i, sb.PctOfFace)
				}
			}
			return out, err
		})
		if err != nil {
			b.addf("survival_benefits: %w", err)
		}
	}
	return e, errors.Join(b.errs...)
}

// buildSurvivalBenefits checks one survival benefit schedule: policy years
// from 1, strictly increasing; shares of face not negative, and (when the
// death benefit is reduced by them) adding up to at most 1.
func buildSurvivalBenefits(list []survivalBenefitFile, reduced bool) ([]SurvivalBenefit, error) {
	out := make([]SurvivalBenefit, 0, len(list))
	var errs []error
	total := 0.0
	for i, f := range list {
		if f.PolicyYear == nil || f.PctOfFace == nil {
			errs = append(errs, fmt.Errorf("[%d]: give policy_year and pct_of_face", i))
			continue
		}
		y, pct := *f.PolicyYear, *f.PctOfFace
		switch {
		case y < 1:
			errs = append(errs, yamlx.AtLeastInt(fmt.Sprintf("[%d]: policy_year", i), y, 1))
		case len(out) > 0 && y <= out[len(out)-1].PolicyYear:
			errs = append(errs, yamlx.Worded(fmt.Sprintf("[%d]: policy_year %d must be after the one before (%d): list them in increasing policy years", i, y, out[len(out)-1].PolicyYear),
				&yamlx.ValueError{Key: "policy_year", Value: y, Rule: "must be after the one before"}))
		}
		if err := yamlx.NonNegative(fmt.Sprintf("[%d]: pct_of_face", i), pct); err != nil {
			errs = append(errs, err)
		}
		total += pct
		out = append(out, SurvivalBenefit{PolicyYear: y, PctOfFace: pct})
	}
	if reduced && total > 1+1e-12 {
		errs = append(errs, fmt.Errorf("the survival benefits add up to %v of the face; with face_after_survival_benefit: reduced they must add up to at most 1", total))
	}
	return out, errors.Join(errs...)
}

// ReadEndowment reads a document holding an endowment block (endowment:
// and its keys, as YAML text) through the loader's checks: the GUI's
// read-back puts the block in words from what it builds.
func ReadEndowment(raw []byte) (*Endowment, error) {
	var doc struct {
		Endowment *endowmentFile `yaml:"endowment"`
	}
	if err := yamlx.Decode(raw, &doc); err != nil {
		return nil, err
	}
	if doc.Endowment == nil {
		doc.Endowment = &endowmentFile{}
	}
	return doc.Endowment.build(nil)
}
