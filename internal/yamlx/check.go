package yamlx

import (
	"fmt"
	"math"
	"strings"
)

// The checks every loader shares, one message per concept, in one shape:
//
//	<key> = <value> <tail>
//
// for example "lapse.rates_by_policy_year[3] = 1.2 is outside [0, 1]". Each
// number check rejects NaN and ±Inf (YAML .nan and .inf). A vector form
// (NonNegatives, Units, ...) names the first bad index as key[i]; the
// loaders join the errors of several keys with errors.Join.

// Choice checks an enum value (a fixed vocabulary Actuarigo defines) against
// the allowed ones, trimmed and in any case, and returns it in lower case.
// An unknown value is an error at key that lists the allowed values:
//
//	<key> "<value>" must be a, b or c
//
// Names and codes the user defines (plan codes, treaty, strategy and index
// names, cohorts) are case-sensitive and never go through Choice.
func Choice(key, value string, allowed ...string) (string, error) {
	return choose(key, value, strings.ToLower, allowed)
}

// ChoiceUpper is Choice for a vocabulary conventionally written in upper
// case (credit ratings AAA ... CCC, NR): trimmed, any case, returned in
// upper case.
func ChoiceUpper(key, value string, allowed ...string) (string, error) {
	return choose(key, value, strings.ToUpper, allowed)
}

func choose(key, value string, canon func(string) string, allowed []string) (string, error) {
	v := canon(strings.TrimSpace(value))
	for _, a := range allowed {
		if v == a {
			return v, nil
		}
	}
	return "", ChoiceError(key, value, allowed...)
}

// ChoiceError is Choice's error, for a check that can't call Choice (a value
// mapped to a typed constant, an enum read from an in-force file).
func ChoiceError(key, value string, allowed ...string) error {
	return fmt.Errorf("%s %q must be %s", key, value, OrList(allowed))
}

// OrList joins values as "a", "a or b", "a, b or c".
func OrList(values []string) string {
	switch len(values) {
	case 0:
		return ""
	case 1:
		return values[0]
	}
	return strings.Join(values[:len(values)-1], ", ") + " or " + values[len(values)-1]
}

// Hint adds a hint in brackets to a check's error ("... is outside [0, 2]
// (use a decimal: 0.9 = 90%)"); nil stays nil.
func Hint(err error, hint string) error {
	if err == nil || hint == "" {
		return err
	}
	return fmt.Errorf("%w (%s)", err, hint)
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func bad(key string, v float64, tail string) error {
	return fmt.Errorf("%s = %v %s", key, v, tail)
}

// NonNegative checks v >= 0: "<key> = <v> must not be negative".
func NonNegative(key string, v float64) error {
	if !finite(v) || v < 0 {
		return bad(key, v, "must not be negative")
	}
	return nil
}

// Unit checks v is in [0, 1]: "<key> = <v> is outside [0, 1]".
func Unit(key string, v float64) error {
	if !finite(v) || v < 0 || v > 1 {
		return bad(key, v, "is outside [0, 1]")
	}
	return nil
}

// Positive checks v > 0: "<key> = <v> must be positive".
func Positive(key string, v float64) error {
	if !finite(v) || v <= 0 {
		return bad(key, v, "must be positive")
	}
	return nil
}

// AboveMinusOne checks v > -1 (a rate of return or growth): "<key> = <v>
// must be greater than -1".
func AboveMinusOne(key string, v float64) error {
	if !finite(v) || v <= -1 {
		return bad(key, v, "must be greater than -1")
	}
	return nil
}

// AtLeast checks v >= min: "<key> = <v> must be at least <min>".
func AtLeast(key string, v, min float64) error {
	if !finite(v) || v < min {
		return bad(key, v, fmt.Sprintf("must be at least %v", min))
	}
	return nil
}

// Within checks v is in [lo, hi]: "<key> = <v> is outside [lo, hi]".
func Within(key string, v, lo, hi float64) error {
	if !finite(v) || v < lo || v > hi {
		return bad(key, v, fmt.Sprintf("is outside [%v, %v]", lo, hi))
	}
	return nil
}

// NonNegativeInt checks n >= 0: "<key> = <n> must not be negative".
func NonNegativeInt(key string, n int) error {
	if n < 0 {
		return fmt.Errorf("%s = %d must not be negative", key, n)
	}
	return nil
}

// PositiveInt checks n > 0: "<key> = <n> must be positive".
func PositiveInt(key string, n int) error {
	if n <= 0 {
		return fmt.Errorf("%s = %d must be positive", key, n)
	}
	return nil
}

// AtLeastInt checks n >= min: "<key> = <n> must be at least <min>".
func AtLeastInt(key string, n, min int) error {
	if n < min {
		return fmt.Errorf("%s = %d must be at least %d", key, n, min)
	}
	return nil
}

// each runs check on every element, at key[i], and returns the first error.
func each(key string, vs []float64, check func(string, float64) error) error {
	for i, v := range vs {
		if err := check(fmt.Sprintf("%s[%d]", key, i), v); err != nil {
			return err
		}
	}
	return nil
}

// NonNegatives is NonNegative for each element: the first bad one, at key[i].
func NonNegatives(key string, vs []float64) error { return each(key, vs, NonNegative) }

// Units is Unit for each element: the first bad one, at key[i].
func Units(key string, vs []float64) error { return each(key, vs, Unit) }

// Positives is Positive for each element: the first bad one, at key[i].
func Positives(key string, vs []float64) error { return each(key, vs, Positive) }

// AboveMinusOnes is AboveMinusOne for each element: the first bad one, at
// key[i].
func AboveMinusOnes(key string, vs []float64) error { return each(key, vs, AboveMinusOne) }

// AtLeasts is AtLeast for each element: the first bad one, at key[i].
func AtLeasts(key string, vs []float64, min float64) error {
	return each(key, vs, func(k string, v float64) error { return AtLeast(k, v, min) })
}

// Withins is Within for each element: the first bad one, at key[i].
func Withins(key string, vs []float64, lo, hi float64) error {
	return each(key, vs, func(k string, v float64) error { return Within(k, v, lo, hi) })
}
