package scenarios

// Prescribed shocks (VB01_2d): a snapshot's shocks[] generated off a base
// curve. A shock is a shift in the annual effective spot by month term:
//
//	parallel:  shift
//	by_tenor:  shifts {1y: 0.01, 10y: 0.005}, linear in the term between
//	           tenors, flat outside them
//	twist:     short, long, pivot: the shift is short at term 0, long at the
//	           pivot, linear in the term between, and long beyond the pivot
//
// and floor (optional, any kind), the deterministic sets' floor rule:
// {absolute, share_of_initial}, the shocked spot is at least the higher of
// the two (the share of the unshocked spot at that term).
//
// On a curve with an extrapolation block the shock applies to the liquid
// spots before extrapolation (the EIOPA and BMA conventions shock the
// liquid part and extrapolate again); on a curve without one, to the spots
// as they are. Snapshot.ShockedSpots says which.

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

type shockSpec struct {
	shift                func(months int) float64
	floorAbs, floorShare *float64
}

// number reads a decoded YAML number.
func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint64:
		return float64(x), true
	}
	return 0, false
}

// parseShock checks a shock definition's kind and keys.
func parseShock(sd ShockDef) (*shockSpec, error) {
	p := map[string]any{}
	for k, v := range sd.Params {
		p[k] = v
	}
	var errs []error
	take := func(key string) (float64, bool) {
		v, ok := p[key]
		if !ok {
			errs = append(errs, yamlx.Missing(key))
			return 0, false
		}
		delete(p, key)
		x, ok := number(v)
		if !ok {
			errs = append(errs, fmt.Errorf("%s must be a number", key))
		}
		return x, ok
	}
	sp := &shockSpec{}
	if v, ok := p["floor"]; ok {
		delete(p, "floor")
		m, isMap := v.(map[string]any)
		if !isMap {
			errs = append(errs, errors.New("floor must be {absolute: …, share_of_initial: …}"))
		} else {
			for k, fv := range m {
				x, ok := number(fv)
				switch {
				case !ok:
					errs = append(errs, fmt.Errorf("floor.%s must be a number", k))
				case k == "absolute":
					sp.floorAbs = &x
				case k == "share_of_initial":
					sp.floorShare = &x
					errs = append(errs, yamlx.NonNegative("floor.share_of_initial", x))
				default:
					errs = append(errs, fmt.Errorf("floor.%s is not a key (absolute, share_of_initial)", k))
				}
			}
		}
	}
	switch sd.Kind {
	case "parallel":
		if x, ok := take("shift"); ok {
			sp.shift = func(int) float64 { return x }
		}
	case "by_tenor":
		raw, ok := p["shifts"].(map[string]any)
		delete(p, "shifts")
		if !ok || len(raw) == 0 {
			errs = append(errs, errors.New("shifts must be tenor: shift, for example {1y: 0.01, 10y: 0.005}"))
			break
		}
		var tenors []Tenor
		vals := map[int]float64{}
		for label, v := range raw {
			t, err := ParseTenor(label)
			x, isNum := number(v)
			if err != nil {
				errs = append(errs, fmt.Errorf("shifts: %w", err))
			} else if !isNum {
				errs = append(errs, fmt.Errorf("shifts.%s must be a number", label))
			} else if _, dup := vals[t.Months]; dup {
				errs = append(errs, fmt.Errorf("shifts: tenor %s is given twice", label))
			} else {
				tenors = append(tenors, t)
				vals[t.Months] = x
			}
		}
		slices.SortFunc(tenors, func(a, b Tenor) int { return a.Months - b.Months })
		quoted := make([]float64, len(tenors))
		for i, t := range tenors {
			quoted[i] = vals[t.Months]
		}
		if len(tenors) > 0 {
			sp.shift = func(m int) float64 { return Interpolate(tenors, quoted, m) }
		}
	case "twist":
		short, ok1 := take("short")
		long, ok2 := take("long")
		pv, ok3 := p["pivot"].(string)
		delete(p, "pivot")
		var pivot Tenor
		if !ok3 {
			errs = append(errs, yamlx.Missing("pivot", "a tenor such as 10y"))
		} else if t, err := ParseTenor(pv); err != nil {
			errs = append(errs, fmt.Errorf("pivot: %w", err))
		} else {
			pivot = t
		}
		if ok1 && ok2 && pivot.Months > 0 {
			sp.shift = func(m int) float64 {
				if m >= pivot.Months {
					return long
				}
				return short + (long-short)*float64(m)/float64(pivot.Months)
			}
		}
	default:
		return nil, yamlx.ChoiceError("kind", sd.Kind, ShockKinds...)
	}
	for k := range p {
		errs = append(errs, fmt.Errorf("%s is not a key of a %s shock", k, sd.Kind))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return sp, nil
}

// apply returns the shocked spots (index m is term m months; term 0 reads as
// term 1).
func (s *shockSpec) apply(spots []float64) []float64 {
	out := make([]float64, len(spots))
	for m, v := range spots {
		r := v + s.shift(max(m, 1))
		if s.floorAbs != nil || s.floorShare != nil {
			fl := math.Inf(-1)
			if s.floorAbs != nil {
				fl = *s.floorAbs
			}
			if s.floorShare != nil {
				fl = math.Max(fl, *s.floorShare*v)
			}
			r = math.Max(r, fl)
		}
		out[m] = r
	}
	return out
}
