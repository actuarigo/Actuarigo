package gui

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// The Crediting block's read-back (SPEC_V15): the rates in words, read
// through the loader, with what the in-force file holds of current rates;
// a loader error is on the rules' key.
func TestDescribeCrediting(t *testing.T) {
	const key = "account_value.crediting"
	f, ok := fieldByKey(key)
	if !ok {
		t.Fatal(key + " is not a field")
	}
	base := map[string]any{"guarantee_months": 12.0, "stub": map[string]any{"rate": 0.0425}, "issue": map[string]any{"rate": 0.045},
		"renewal": map[string]any{"tenor": "5y", "spread": -0.01}, "floor": 0.01, "ceiling": 0.20}
	with := func(edit func(m map[string]any)) map[string]any {
		m := map[string]any{}
		for k, v := range base {
			m[k] = v
		}
		edit(m)
		return m
	}
	for _, c := range []struct {
		name   string
		value  map[string]any
		ctx    map[string]any
		want   string
		errKey string
	}{
		{"the mockup", base, nil,
			"Policies earn 4.25% to the end of their 12-month period, then the 5-year scenario rate less 1%, never below the guaranteed 1% or above 20%. New sales start at 4.5%.", ""},
		{"in-force current rates, some blank", base, map[string]any{creditingCtxColumn: "CREDRATE", creditingCtxBlanks: 3.0},
			"Policies keep their current rate from the in-force file (4.25% where none is given) to the end of their 12-month period, then the 5-year scenario rate less 1%, never below the guaranteed 1% or above 20%. New sales start at 4.5%.", ""},
		{"in-force current rates, none blank", base, map[string]any{creditingCtxColumn: "CREDRATE", creditingCtxBlanks: 0.0},
			"Policies keep their current rate from the in-force file to the end of their 12-month period", ""},
		{"maintain current", with(func(m map[string]any) { delete(m, "renewal"); m["hold_stub"] = true }), map[string]any{creditingCtxColumn: "CREDRATE", creditingCtxBlanks: 0.0},
			"Policies keep their current rate from the in-force file for the whole projection, never below the guaranteed 1% or above 20%. New sales start at 4.5% and keep it.", ""},
		{"earned renewal, no ceiling", with(func(m map[string]any) {
			delete(m, "ceiling")
			delete(m, "issue")
			m["renewal"] = map[string]any{"earned_rate": map[string]any{"portfolio": "ALL", "income": "gross"}, "scalar": 0.9, "spread": -0.015}
		}), nil, "Policies earn 4.25% to the end of their 12-month period, then 0.9 × the gross earned rate less 1.5%, never below the guaranteed 1%.", ""},
		{"the floor read per policy", with(func(m map[string]any) {
			m["floor"] = map[string]any{"from_inforce": "guaranteed_min_rate", "default": 0.01}
		}), nil, "Policies earn 4.25% to the end of their 12-month period, then the 5-year scenario rate less 1%, never below each policy's guaranteed minimum from the in-force file (1% where none is given) or above 20%. New sales start at 4.5%.", ""},
		{"the floor read per policy, no default", with(func(m map[string]any) {
			m["floor"] = map[string]any{"from_inforce": "guaranteed_min_rate"}
		}), nil, "Policies earn 4.25% to the end of their 12-month period, then the 5-year scenario rate less 1%, never below each policy's guaranteed minimum from the in-force file or above 20%. New sales start at 4.5%.", ""},
		{"an earned stub", with(func(m map[string]any) { m["stub"] = map[string]any{"earned_rate": "portfolio"} }), nil, "", key},
	} {
		values := map[string]any{key: []any{map[string]any{"when": map[string]any{}, "value": c.value}}}
		for k, v := range c.ctx {
			values[k] = v
		}
		d := describeCrediting(f, projection.ProductFDA, values, key)
		if c.errKey != "" {
			if len(d.Errors) == 0 || d.Errors[0].Key != c.errKey || !strings.Contains(d.Errors[0].Message, "stub") {
				t.Errorf("%s: errors %+v, want one on %s", c.name, d.Errors, c.errKey)
			}
			continue
		}
		if len(d.Errors) != 0 || !strings.HasPrefix(d.Text, c.want) {
			t.Errorf("%s: %q (%v), want %q", c.name, d.Text, d.Errors, c.want)
		}
	}
}
