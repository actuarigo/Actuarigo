package assumptions

import (
	"errors"
	"fmt"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// YearList is a holding assumption's value by year: one number for every
// year, or a list by year (year 1 first), the last value carrying forward
// (a mortgage's prepayment.cpr by loan year, AM2a). A scalar is read as a
// one-element list, and a number read from a holdings attribute
// (from_holdings) too, so HoldingRules[YearList] takes every form
// HoldingRules[float64] does plus the list. A list longer than
// yamlx.MaxHorizonYears is an error. Policy assumptions' vectors by policy
// year are Varying's own; this type is for holdings only.
type YearList []float64

// At is the value in year y (from 1): the list's y-th, the last for a year
// past its end. A list is never empty once decoded.
func (l YearList) At(y int) float64 {
	return l[min(max(y, 1), len(l))-1]
}

// UnmarshalYAML reads a number or a list of numbers.
func (l *YearList) UnmarshalYAML(unmarshal func(any) error) error {
	var raw any
	if err := unmarshal(&raw); err != nil {
		return err
	}
	if list, ok := raw.([]any); ok {
		if len(list) == 0 {
			return errors.New("the list by year is empty: give one value, or one per year")
		}
		if len(list) > yamlx.MaxHorizonYears {
			return yamlx.OverLimit("the list by year's length", len(list), yamlx.MaxHorizonYears, "give one value per year; the last carries forward")
		}
		out := make(YearList, len(list))
		for i, x := range list {
			v, ok := number(x)
			if x == nil {
				return fmt.Errorf("number %d in the list is blank: give a number (0 for none)", i+1)
			}
			if !ok {
				return fmt.Errorf("year %d: %v is not a number", i+1, x)
			}
			out[i] = v
		}
		*l = out
		return nil
	}
	v, ok := number(raw)
	if !ok {
		return fmt.Errorf("%v is not a number or a list of numbers by year", raw)
	}
	*l = YearList{v}
	return nil
}

// FromNumber is a value read from a holdings attribute (from_holdings):
// one value for every year.
func (YearList) FromNumber(x float64) (YearList, error) { return YearList{x}, nil }

// number is a decoded YAML scalar as a number. It does not refuse NaN or
// infinity: the GUI's class description decodes a {$yaml: text} value with
// no CheckFinite scan and hands it here (describe_class.go, fromYAMLText).
func number(x any) (float64, bool) {
	switch v := x.(type) {
	case float64:
		return v, true
	case int64:
		return float64(v), true
	case uint64:
		return float64(v), true
	case int:
		return float64(v), true
	}
	return 0, false
}
