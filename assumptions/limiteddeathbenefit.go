package assumptions

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// LimitedDeathBenefit is a preneed or whole life policy's death benefit
// limit in its first policy months (limited_death_benefit), a term of the
// plan: guaranteed issue and final expense policies pay a premium refund,
// a share of the face, or the greater or lesser of the two, for a limited
// period, then the full face. In YAML, varying like any other key:
//
//	limited_death_benefit:
//	  - plan: GI10
//	    value:
//	      face: current                 # current (default) or initial
//	      accidental_deaths: limited    # limited (default) or full_face
//	      periods:                      # by policy month, 1-based, in order
//	        - {to_month: 6,  face_share: 1.00, premiums_multiple: 1.10, pays: lesser}
//	        - {to_month: 12, face_share: 0.35, premiums_multiple: 1.00}   # pays: greater is the default
//	        - {to_month: 24, face_share: 0.75, premiums_multiple: 1.00}
//
// In policy month m (1-based), the first period with m at or below its
// to_month applies: the share side is the face (the current face, or the
// face at issue) × face_share, the premium side the premiums paid to date
// (gross base premiums, the month's included, no interest) ×
// premiums_multiple. A multiple of 0 pays the share side; otherwise the
// greater (or the lesser) of the two. After the last period, the full
// face. The last period may leave to_month out: it then runs to the end of
// the policy. A rule's value none is no limit: the full face from issue.
type LimitedDeathBenefit struct {
	// InitialFace takes the share of the face at issue (face: initial),
	// not the current face (with growth).
	InitialFace bool
	// AccidentalFullFace pays accidental deaths the full face during the
	// limited period (accidental_deaths: full_face), with the share of
	// deaths that are accidental from accidental_death_share.
	AccidentalFullFace bool
	Periods            []LimitPeriod
}

// LimitPeriod is one period of a limited death benefit.
type LimitPeriod struct {
	// ToMonth is the last policy month (1-based) the period runs through;
	// 0 for an open last period.
	ToMonth          int
	FaceShare        float64
	PremiumsMultiple float64
	// Lesser pays the lesser of the share and premium sides (pays:
	// lesser), not the greater.
	Lesser bool
}

// Period is the period policy month m (1-based) falls in; nil after the
// last.
func (l *LimitedDeathBenefit) Period(m int) *LimitPeriod {
	for i := range l.Periods {
		if p := &l.Periods[i]; p.ToMonth == 0 || m <= p.ToMonth {
			return p
		}
	}
	return nil
}

// End is the last policy month (1-based) of the limited period; −1 for an
// open last period (the limit lasts as long as the policy).
func (l *LimitedDeathBenefit) End() int {
	last := l.Periods[len(l.Periods)-1].ToMonth
	if last == 0 {
		return -1
	}
	return last
}

// PremiumSide reports whether any period reads the premiums paid
// (premiums_multiple above 0).
func (l *LimitedDeathBenefit) PremiumSide() bool {
	for _, p := range l.Periods {
		if p.PremiumsMultiple != 0 {
			return true
		}
	}
	return false
}

type limitedDeathBenefitFile struct {
	// none is the value none: no limit (a rule for the policies that pay
	// the full face from issue).
	none       bool
	Face       string `yaml:"face"`              // current (default) or initial
	Accidental string `yaml:"accidental_deaths"` // limited (default) or full_face
	Periods    []struct {
		ToMonth          *float64 `yaml:"to_month" blank:"0" blankclass:"feature"` // a whole number, checked (YAML would cut 6.5 to 6)
		FaceShare        *float64 `yaml:"face_share" blank:"0" blankclass:"feature"`
		PremiumsMultiple float64  `yaml:"premiums_multiple" blank:"0" blankclass:"feature"` // optional; default 0
		Pays             string   `yaml:"pays"`                                             // greater (default) or lesser
	} `yaml:"periods"`
}

// UnmarshalYAML reads the value none as no limit, and anything else as the
// block.
func (f *limitedDeathBenefitFile) UnmarshalYAML(un func(any) error) error {
	var s string
	if err := un(&s); err == nil {
		if strings.TrimSpace(s) != "none" {
			return fmt.Errorf("limited_death_benefit %q: give the periods, or none for no limit", s)
		}
		f.none = true
		return nil
	}
	type plain limitedDeathBenefitFile
	return un((*plain)(f))
}

// build checks one limited_death_benefit value: nil for none.
func (f limitedDeathBenefitFile) build() (*LimitedDeathBenefit, error) {
	if f.none {
		return nil, nil
	}
	l := &LimitedDeathBenefit{}
	var errs []error
	if strings.TrimSpace(f.Face) != "" {
		v, err := yamlx.Choice("face", f.Face, "current", "initial")
		errs = append(errs, err)
		l.InitialFace = v == "initial"
	}
	if strings.TrimSpace(f.Accidental) != "" {
		v, err := yamlx.Choice("accidental_deaths", f.Accidental, "limited", "full_face")
		errs = append(errs, err)
		l.AccidentalFullFace = v == "full_face"
	}
	if len(f.Periods) == 0 {
		errs = append(errs, errors.New("periods: give at least one period (to_month, face_share)"))
	}
	prev := 0
	for i, p := range f.Periods {
		key := fmt.Sprintf("periods[%d]", i)
		lp := LimitPeriod{PremiumsMultiple: p.PremiumsMultiple}
		switch {
		case p.ToMonth == nil && i < len(f.Periods)-1:
			errs = append(errs, fmt.Errorf("%s.to_month: only the last period may leave to_month out (it then runs to the end of the policy)", key))
		case p.ToMonth != nil && *p.ToMonth != math.Trunc(*p.ToMonth):
			errs = append(errs, fmt.Errorf("%s.to_month = %v must be a whole number of policy months", key, *p.ToMonth))
		case p.ToMonth != nil && *p.ToMonth <= float64(prev):
			errs = append(errs, fmt.Errorf("%s.to_month = %v must be after the period before's (%d): policy months from 1, in order", key, *p.ToMonth, prev))
		case p.ToMonth != nil && *p.ToMonth > float64(yamlx.MaxMonths):
			errs = append(errs, fmt.Errorf("%s.to_month = %v is beyond the longest projection (%d months)", key, *p.ToMonth, yamlx.MaxMonths))
		case p.ToMonth != nil:
			lp.ToMonth = int(*p.ToMonth)
			prev = lp.ToMonth
		}
		if p.FaceShare == nil {
			errs = append(errs, fmt.Errorf("%s.face_share: give the share of the face paid (0 to 1)", key))
		} else {
			lp.FaceShare = *p.FaceShare
			errs = append(errs, yamlx.Unit(key+".face_share", lp.FaceShare))
		}
		errs = append(errs, yamlx.NonNegative(key+".premiums_multiple", lp.PremiumsMultiple))
		if strings.TrimSpace(p.Pays) != "" {
			v, err := yamlx.Choice(key+".pays", p.Pays, "greater", "lesser")
			errs = append(errs, err)
			lp.Lesser = v == "lesser"
		}
		if lp.Lesser && lp.PremiumsMultiple == 0 {
			errs = append(errs, fmt.Errorf("%s: pays lesser needs a premiums_multiple above 0 (with none, the period pays the share of the face: leave pays out)", key))
		}
		l.Periods = append(l.Periods, lp)
	}
	return l, errors.Join(errs...)
}

// ReadLimitedDeathBenefit reads one limited_death_benefit value (a
// varies-by rule's, as YAML text) through the loader's checks.
func ReadLimitedDeathBenefit(raw []byte) (*LimitedDeathBenefit, error) {
	var f limitedDeathBenefitFile
	if err := yamlx.Decode(raw, &f); err != nil {
		return nil, err
	}
	return f.build()
}

// AccidentalDeathShare is the share of deaths that are accidental by
// attained age (accidental_death_share), read only for a policy whose
// limited_death_benefit pays accidental deaths the full face. Bands by
// attained age, in order; the last is open:
//
//	accidental_death_share:
//	  - value:
//	      - {to_age: 64, share: 0.10}
//	      - {share: 0.04}
type AccidentalDeathShare []AccidentalBand

// AccidentalBand is one attained age band: ages up to ToAge (inclusive;
// −1 for the open last band) have the share.
type AccidentalBand struct {
	ToAge int
	Share float64
}

// At is the share at an attained age.
func (a AccidentalDeathShare) At(age int) float64 {
	for _, b := range a {
		if b.ToAge < 0 || age <= b.ToAge {
			return b.Share
		}
	}
	return a[len(a)-1].Share
}

type accidentalShareFile []struct {
	ToAge *int     `yaml:"to_age" blank:"0" blankclass:"feature"`
	Share *float64 `yaml:"share" blank:"0" blankclass:"split"`
}

// build checks one accidental_death_share value.
func (f accidentalShareFile) build() (AccidentalDeathShare, error) {
	if len(f) == 0 {
		return nil, errors.New("give the share by attained age band: [{to_age: 64, share: 0.10}, {share: 0.04}]")
	}
	var errs []error
	out := make(AccidentalDeathShare, 0, len(f))
	prev := -1
	for i, b := range f {
		key := fmt.Sprintf("[%d]", i)
		band := AccidentalBand{ToAge: -1}
		last := i == len(f)-1
		switch {
		case b.ToAge == nil && !last:
			errs = append(errs, fmt.Errorf("%s.to_age: only the last band may leave to_age out (it is open)", key))
		case b.ToAge != nil && last:
			errs = append(errs, fmt.Errorf("%s.to_age: the last band is open: leave to_age out", key))
		case b.ToAge != nil && *b.ToAge <= prev:
			errs = append(errs, fmt.Errorf("%s.to_age = %d must be above the band before's (%d)", key, *b.ToAge, prev))
		case b.ToAge != nil:
			band.ToAge, prev = *b.ToAge, *b.ToAge
		}
		if b.Share == nil {
			errs = append(errs, fmt.Errorf("%s.share: give the share of deaths that are accidental (0 to 1)", key))
		} else {
			band.Share = *b.Share
			errs = append(errs, yamlx.Unit(key+".share", band.Share))
		}
		out = append(out, band)
	}
	return out, errors.Join(errs...)
}
