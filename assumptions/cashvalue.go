package assumptions

import (
	"errors"
	"fmt"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// CashValueKind is the kind of a cash value in the liability assumptions.
type CashValueKind string

const (
	// CVNonforfeitureMinimum is the nonforfeiture basis' minimum cash value.
	CVNonforfeitureMinimum CashValueKind = "nonforfeiture_minimum"
	// CVPctOfFace is a share of the face by policy year: a cash value table.
	CVPctOfFace CashValueKind = "pct_of_face"
	// CVGreatestOf and CVLeastOf combine other cash values.
	CVGreatestOf CashValueKind = "greatest_of"
	CVLeastOf    CashValueKind = "least_of"
)

// CashValueSpec is the cash value a lapse is paid (cash_values), as read
// from the file; the projection package builds it. In YAML each cash value is
// a mapping with one key, its kind:
//
//	cash_values:
//	  greatest_of:
//	    - nonforfeiture_minimum: {}
//	    - pct_of_face: {by_policy_year: [0, 0.02, 0.05], interpolate: true}
//
// and the whole of it can vary by policy, like any other assumption.
type CashValueSpec struct {
	Kind  CashValueKind
	Label string // optional name in results
	// pct_of_face: the share of face by policy year (the last repeats), held
	// for the year or, with Interpolate, at each year-end with 0 at issue.
	ByPolicyYear RepeatingVector
	Interpolate  bool
	Of           []*CashValueSpec // greatest_of, least_of
}

type cashValueFile struct {
	NonforfeitureMinimum *struct {
		Label string `yaml:"label"`
	} `yaml:"nonforfeiture_minimum"`
	PctOfFace *struct {
		Label        string    `yaml:"label"`
		ByPolicyYear []float64 `yaml:"by_policy_year" blank:"0" blankclass:"feature"`
		Interpolate  bool      `yaml:"interpolate"`
	} `yaml:"pct_of_face"`
	GreatestOf *[]cashValueFile `yaml:"greatest_of"`
	LeastOf    *[]cashValueFile `yaml:"least_of"`
}

// build checks one cash value and the ones it is made of.
func (f cashValueFile) build() (*CashValueSpec, error) {
	var kinds []CashValueKind
	var s *CashValueSpec
	var err error
	if n := f.NonforfeitureMinimum; n != nil {
		kinds = append(kinds, CVNonforfeitureMinimum)
		s = &CashValueSpec{Kind: CVNonforfeitureMinimum, Label: n.Label}
	}
	if p := f.PctOfFace; p != nil {
		kinds = append(kinds, CVPctOfFace)
		s = &CashValueSpec{Kind: CVPctOfFace, Label: p.Label, ByPolicyYear: p.ByPolicyYear, Interpolate: p.Interpolate}
		err = checkShares(p.ByPolicyYear)
	}
	for _, g := range []struct {
		kind CashValueKind
		of   *[]cashValueFile
	}{{CVGreatestOf, f.GreatestOf}, {CVLeastOf, f.LeastOf}} {
		if g.of == nil {
			continue
		}
		kinds = append(kinds, g.kind)
		s = &CashValueSpec{Kind: g.kind}
		var errs []error
		if len(*g.of) == 0 {
			errs = append(errs, errors.New("give at least one cash value to combine"))
		}
		for i, part := range *g.of {
			p, e := part.build()
			if e != nil {
				errs = append(errs, fmt.Errorf("%d: %w", i+1, e))
			}
			s.Of = append(s.Of, p)
		}
		if e := errors.Join(errs...); e != nil {
			err = fmt.Errorf("%s: %w", g.kind, e)
		}
	}
	switch len(kinds) {
	case 0:
		return nil, errors.New("give one of nonforfeiture_minimum, pct_of_face, greatest_of or least_of")
	case 1:
		return s, err
	}
	return nil, fmt.Errorf("give one kind of cash value in each, not %v", kinds)
}

func checkShares(xs []float64) error {
	if len(xs) == 0 {
		return errors.New("pct_of_face: give by_policy_year, the share of face by policy year")
	}
	return yamlx.NonNegatives("pct_of_face: by_policy_year", xs)
}

// ReadCashValue reads one cash_values value (a varies-by rule's, as YAML
// text) through the loader's checks: the GUI's read-back puts the value in
// words from what it builds.
// The reads are its numbers given per policy (an in-force column or a
// table), each at its default in the spec returned (0 without one).
func ReadCashValue(raw []byte) (*CashValueSpec, ItemReads, error) {
	f, reads, err := readBlock[cashValueFile](raw)
	if err != nil {
		return nil, reads, err
	}
	if reads.Reads("pct_of_face.by_policy_year") && len(f.PctOfFace.ByPolicyYear) == 0 {
		f.PctOfFace.ByPolicyYear = []float64{0} // the records' own: nothing to check yet
	}
	s, err := f.build()
	return s, reads, err
}
