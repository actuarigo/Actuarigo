package assumptions

import (
	"errors"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// DeathBenefitSpec is how a policy's face changes over time (death_benefit),
// as read from the file; the projection package builds it. In YAML it is
// one of
//
//	death_benefit:
//	  face_growth: {basis: simple, step: annual, to_policy_year: 10, max_multiple: 1.5}
//
// which shapes growth at the model point's face_growth rate, or
//
//	death_benefit:
//	  face_by_policy_year: [1, 0.9, 0.8, 0.7]
//
// which sets the face as a multiple of the face at issue by policy year (the
// last repeats), in place of growth. The whole of it can vary by policy, like
// any other assumption.
type DeathBenefitSpec struct {
	// face_growth. Simple grows by rate × the face at issue a year, not
	// compound. Annual steps the face at policy anniversaries, not monthly.
	// Growth stops after policy year ToPolicyYear (0 = never) and at
	// MaxMultiple × the face at issue (0 = no cap).
	Simple       bool
	Annual       bool
	ToPolicyYear int
	MaxMultiple  float64
	// face_by_policy_year: the face as a multiple of the face at issue.
	FaceByPolicyYear RepeatingVector
}

type deathBenefitFile struct {
	FaceGrowth *struct {
		Basis        string  `yaml:"basis"` // compound (default) or simple
		Step         string  `yaml:"step"`  // monthly (default) or annual
		ToPolicyYear int     `yaml:"to_policy_year" blank:"never stops" blankclass:"feature"`
		MaxMultiple  float64 `yaml:"max_multiple" blank:"no maximum" blankclass:"feature"`
	} `yaml:"face_growth"`
	FaceByPolicyYear []float64 `yaml:"face_by_policy_year" blank:"0" blankclass:"feature"`
}

// build checks one death_benefit value.
func (f deathBenefitFile) build() (*DeathBenefitSpec, error) {
	switch {
	case f.FaceGrowth == nil && f.FaceByPolicyYear == nil:
		return nil, errors.New("give one of face_growth or face_by_policy_year")
	case f.FaceGrowth != nil && f.FaceByPolicyYear != nil:
		return nil, errors.New("give face_growth or face_by_policy_year, not both")
	}
	var errs []error
	if f.FaceByPolicyYear != nil {
		if len(f.FaceByPolicyYear) == 0 {
			errs = append(errs, errors.New("face_by_policy_year: give the face multiple for each policy year"))
		}
		errs = append(errs, yamlx.NonNegatives("face_by_policy_year", f.FaceByPolicyYear))
		return &DeathBenefitSpec{FaceByPolicyYear: f.FaceByPolicyYear}, errors.Join(errs...)
	}
	g := f.FaceGrowth
	s := &DeathBenefitSpec{ToPolicyYear: g.ToPolicyYear, MaxMultiple: g.MaxMultiple}
	// Empty is the default (compound, monthly).
	if strings.TrimSpace(g.Basis) != "" {
		v, err := yamlx.Choice("face_growth.basis", g.Basis, "compound", "simple")
		errs = append(errs, err)
		s.Simple = v == "simple"
	}
	if strings.TrimSpace(g.Step) != "" {
		v, err := yamlx.Choice("face_growth.step", g.Step, "monthly", "annual")
		errs = append(errs, err)
		s.Annual = v == "annual"
	}
	errs = append(errs,
		yamlx.NonNegativeInt("face_growth.to_policy_year", g.ToPolicyYear),
		yamlx.NonNegative("face_growth.max_multiple", g.MaxMultiple))
	return s, errors.Join(errs...)
}

// ReadDeathBenefit reads one death_benefit value (a varies-by rule's, as
// YAML text) through the loader's checks: the GUI's read-back puts the
// value in words from what it builds.
// The reads are its numbers given per policy (by rules, an in-force column
// or a table), each at its default in the spec returned (0 without one).
func ReadDeathBenefit(raw []byte) (*DeathBenefitSpec, ItemReads, error) {
	f, reads, err := readBlock[deathBenefitFile](raw)
	if err != nil {
		return nil, reads, err
	}
	if reads.Reads("face_by_policy_year") && len(f.FaceByPolicyYear) == 0 {
		f.FaceByPolicyYear = []float64{0} // the records' own: nothing to check yet
	}
	s, err := f.build()
	return s, reads, err
}
