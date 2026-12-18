package yamlx

import (
	"errors"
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
//
// Every check's error is a *ValueError (the key, the value, the rule), found
// with errors.As through the loaders' wrapping and joins (ValueMessages).

// ValueError is a value a check refused: the key the check names, the
// value (a float64, an int, or a string for Choice) and the rule it breaks
// ("must not be negative", "is outside [0, 1]", "must be a, b or c"). Its
// text is the check's message: "<key> = <value> <rule>", or Choice's
// "<key> "<value>" <rule>".
type ValueError struct {
	Key   string
	Value any
	Rule  string
}

func (e *ValueError) Error() string {
	if s, ok := e.Value.(string); ok {
		return fmt.Sprintf("%s %q %s", e.Key, s, e.Rule)
	}
	return fmt.Sprintf("%s = %v %s", e.Key, e.Value, e.Rule)
}

// ValueErrors are the ValueErrors in err (an errors.Join, a LayeredError, a
// tree of them, a wrap around one), each once, in order.
func ValueErrors(err error) []*ValueError {
	if err == nil {
		return nil
	}
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		var out []*ValueError
		for _, e := range j.Unwrap() {
			out = append(out, ValueErrors(e)...)
		}
		return out
	}
	for e := errors.Unwrap(err); e != nil; e = errors.Unwrap(e) {
		if _, ok := e.(interface{ Unwrap() []error }); ok {
			return ValueErrors(e)
		}
	}
	var ve *ValueError
	if errors.As(err, &ve) {
		return []*ValueError{ve}
	}
	return nil
}

// ValueMessages are the messages in err (an errors.Join, a LayeredError, a
// tree of them) that a ValueError is behind, each as the error that holds
// it gives it (the loader's own words around the check's). A wrap around a
// join gives the join's messages, each without the wrap's words.
func ValueMessages(err error) []string {
	if err == nil {
		return nil
	}
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		var out []string
		for _, e := range j.Unwrap() {
			out = append(out, ValueMessages(e)...)
		}
		return out
	}
	for e := errors.Unwrap(err); e != nil; e = errors.Unwrap(e) {
		if _, ok := e.(interface{ Unwrap() []error }); ok {
			return ValueMessages(e)
		}
	}
	var ve *ValueError
	if errors.As(err, &ve) {
		return []string{err.Error()}
	}
	return nil
}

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
	return &ValueError{Key: key, Value: value, Rule: "must be " + OrList(allowed)}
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

func bad(key string, v any, tail string) error {
	return &ValueError{Key: key, Value: v, Rule: tail}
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
		return bad(key, n, "must not be negative")
	}
	return nil
}

// PositiveInt checks n > 0: "<key> = <n> must be positive".
func PositiveInt(key string, n int) error {
	if n <= 0 {
		return bad(key, n, "must be positive")
	}
	return nil
}

// AtLeastInt checks n >= min: "<key> = <n> must be at least <min>".
func AtLeastInt(key string, n, min int) error {
	if n < min {
		return bad(key, n, fmt.Sprintf("must be at least %d", min))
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
