package gui

// The Nonforfeiture options block's read-back (SPEC_V2, layout_life.go):
// what a policy that stops paying takes, in words, from eti_election (0:
// the cash value; 1: extended term during the premium period), each value
// checked as the loader checks it (assumptions.CheckETIElection), and
// eti_amount, what extended term covers. Reduced paid-up is not supported.

import (
	"fmt"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
)

// afterPremiums is the read-back's last sentence: after the premium
// period a lapse takes the cash value, whatever the election.
const afterPremiums = "After premiums end, a lapse takes the cash value."

// describeStops is eti_election's read-back: the election, one value or
// one rule's each (a value read from the in-force file is per policy),
// with eti_amount's words for extended term.
func describeStops(f assumptionField, _ string, value any, values map[string]any, key string) described {
	out := described{Errors: []describeError{}}
	elections, perPolicy, err := stopsValues(value)
	if err != nil {
		out.Errors = append(out.Errors, describeError{Message: fmt.Sprintf("%s: %v", key, err)})
		return out
	}
	for _, x := range elections {
		if err := assumptions.CheckETIElection(x); err != nil {
			out.Errors = append(out.Errors, describeError{Message: uiErr(err)})
		}
	}
	if len(out.Errors) > 0 {
		return out
	}
	eti, cash := false, false
	for _, x := range elections {
		eti, cash = eti || x == 1, cash || x == 0
	}
	covers := "its face less any loan"
	if amount, _ := oneValue(values["eti_amount"]).(string); amount == string(assumptions.ETIFace) {
		covers = "its full face"
	}
	toETI := "goes to extended term for " + covers + ", for as long as its cash value buys"
	switch {
	case perPolicy:
		out.Text = "Each policy's election is read from the in-force file. A policy that stops paying during the premium period takes its cash value (0) or " +
			strings.TrimPrefix(toETI, "goes to ") + " (1). " + afterPremiums
	case eti && cash:
		out.Text = "It varies by policy: where the election is extended term, a policy that stops paying during the premium period " + toETI + ". The others take the cash value. " + afterPremiums
	case eti:
		out.Text = "A policy that stops paying during the premium period " + toETI + ". " + afterPremiums
	case values["cash_values"] == nil:
		// Cash values off: a lapse is paid what cashDefaultWords says.
		out.Text = "A policy that stops paying is paid the nonforfeiture minimum, or nothing when the run has no nonforfeiture basis, during the premium period and after it. Extended term is off."
	default:
		out.Text = "A policy that stops paying takes its cash value, during the premium period and after it. Extended term is off."
	}
	return out
}

// stopsValues are a varying number's values as the page holds it: one
// number, or each rule's; perPolicy when a rule reads the in-force file.
func stopsValues(v any) (xs []float64, perPolicy bool, err error) {
	if v == nil {
		return []float64{0}, false, nil // left out: the default, the cash value
	}
	if _, ok := v.([]any); !ok {
		x, err := num(v)
		return []float64{x}, false, err
	}
	rules, err := decodeRules(v)
	if err != nil {
		return nil, false, err
	}
	for _, r := range rules {
		if r.Raw != nil {
			perPolicy = true
			continue
		}
		x, err := num(r.Value)
		if err != nil {
			return nil, false, err
		}
		xs = append(xs, x)
	}
	return xs, perPolicy, nil
}

// oneValue is a value's one rule's, as the page holds a varying or plain
// value; nil when it has several rules.
func oneValue(v any) any {
	rules, err := decodeRules(v)
	if err != nil {
		return v
	}
	if len(rules) == 1 && len(rules[0].When) == 0 {
		return rules[0].Value
	}
	return nil
}
