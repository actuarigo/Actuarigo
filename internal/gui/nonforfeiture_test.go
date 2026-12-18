package gui

import (
	"strings"
	"testing"
)

// The Nonforfeiture options block's read-back (SPEC_V2): extended term
// for the face less any loan or the full face, the cash value, a value
// that varies by policy, and the loader's refusal of a share between 0
// and 1.
func TestDescribeStops(t *testing.T) {
	one := func(v any) []any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }
	for _, c := range []struct {
		name          string
		value, amount any
		want, err     string
		cv            any // cash_values, nil: Cash values off
	}{
		{"extended term", one(1.0), one("face_less_debt"), "A policy that stops paying during the premium period goes to extended term for its face less any loan, for as long as its cash value buys. After premiums end, a lapse takes the cash value.", "", nil},
		{"full face", one(1.0), one("face"), "goes to extended term for its full face,", "", nil},
		{"cash value", one(0.0), nil, "A policy that stops paying takes its cash value, during the premium period and after it. Extended term is off.", "", one(map[string]any{"pct_of_face": 0.5})},
		{"cash values off", one(0.0), nil, "A policy that stops paying is paid the nonforfeiture minimum, or nothing when the run has no nonforfeiture basis, during the premium period and after it. Extended term is off.", "", nil},
		{"left out", nil, nil, "Extended term is off.", "", nil},
		{"by plan", []any{map[string]any{"when": map[string]any{"plan": []any{"WL20"}}, "value": 1.0}, map[string]any{"when": map[string]any{}, "value": 0.0}}, nil,
			"It varies by policy: where the election is extended term,", "", nil},
		{"a share", one(0.3), nil, "", "When a policy stops paying during the premium period = 0.3 must be 0 or 1", nil},
	} {
		d, err := describeValue(describeRequest{Product: "whole_life", Key: "eti_election", Value: c.value, Values: map[string]any{"eti_amount": c.amount, "cash_values": c.cv}})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if c.err != "" {
			if len(d.Errors) != 1 || !strings.Contains(d.Errors[0].Message, c.err) || d.Text != "" {
				t.Errorf("%s: %+v, want the error %q", c.name, d, c.err)
			}
			continue
		}
		if len(d.Errors) != 0 || !strings.Contains(d.Text, c.want) {
			t.Errorf("%s: %q (errors %v), want %q", c.name, d.Text, d.Errors, c.want)
		}
	}
}
