package gui

import "testing"

// SN2a §3.2: the words for a Scale or Add being typed are the server's,
// the same as the doc's result on open.
func TestSensitivityResultWords(t *testing.T) {
	cases := []struct {
		req  opResultReq
		want string
	}{
		{opResultReq{Key: "lapse.scalar", Op: "times", Operand: 1.1, Base: 1.2}, "1.2 × 1.1 = 1.32"},
		{opResultReq{Key: "lapse.scalar", Op: "times", Operand: 1.1}, "the default 1 × 1.1 = 1.1"},
		{opResultReq{Key: "lapse.scalar", Op: "times", Operand: 0.1, Base: 1.0}, "1 × 0.1 = 0.1"},
		// Rows left blank: the number the blank stands for, changed; any
		// other blank, and a list's, as it was (owner, 2026-12-23).
		{opResultReq{Key: "lapse.scalar", Op: "times", Operand: 1.1, Base: blankRows(0.8)}, "each rule × 1.1 (blank rows: 1 × 1.1 = 1.1)"},
		{opResultReq{Key: "lapse.scalar", Op: "times", Operand: 1.1, Base: []any{map[string]any{"when": map[string]any{}, "raw": []any{map[string]any{"sex": "male", "from_inforce": "c"}, map[string]any{"value": nil}}}}}, "each rule × 1.1 (blank rows: 1 × 1.1 = 1.1)"},
		{opResultReq{Key: "universal_life.charges.guaranteed.policy_fee_monthly", Op: "times", Operand: 1.1, Base: blankRows(5.0)}, "each rule × 1.1; blank rows are not changed (no maximum)"},
		{opResultReq{Key: "interest_sensitive_whole_life.guaranteed_rate", Op: "plus", Operand: 0.01}, "the blank (the common accumulation rate floor, or 0 for policy-dependent floors) + 1%"},
		{opResultReq{Key: "interest_sensitive_whole_life.guaranteed_rate", Op: "times", Operand: 1.1, Base: blankRows(0.02)}, "each rule × 1.1; blank rows: (the common accumulation rate floor, or 0 for policy-dependent floors) × 1.1"},
		{opResultReq{Key: "maturity_age", Op: "plus", Operand: 5}, "not changed: blank (mortality table end)"},
		{opResultReq{Key: "universal_life.premium_stop_age", Op: "plus", Operand: 5, Base: blankRows(65.0)}, "each rule + 5; blank rows are not changed (premiums do not stop)"},
		{opResultReq{Key: "lapse.rates_by_policy_year", Op: "times", Operand: 1.1, Base: blankRows([]any{0.06})}, "each rule × 1.1; blank rows are not changed"},
		{opResultReq{Key: "lapse.scalar", Op: "times", Operand: 1.1, Every: true}, "each product's own × 1.1"},
		{opResultReq{Key: "lapse.rates_by_policy_year", Op: "times", Operand: 1.1, Base: []any{map[string]any{"when": map[string]any{}, "value": []any{0.06, 0.05}}}}, "each year × 1.1: 0.066, 0.055"},
	}
	for _, c := range cases {
		got, err := opResultText(c.req)
		if err != nil {
			t.Fatalf("%+v: %v", c.req, err)
		}
		f, _ := fieldByKey(c.req.Key)
		if c.req.Every || c.req.Base == nil {
			if got["text"] != c.want {
				t.Errorf("%+v: %q, want %q", c.req, got["text"], c.want)
			}
			continue
		}
		if want := opResult(f, fieldOp{Op: c.req.Op, Operand: c.req.Operand}, c.req.Base); got["text"] != want {
			t.Errorf("%+v: %q, the doc's result says %q", c.req, got["text"], want)
		}
		if got["text"] != c.want {
			t.Errorf("%+v: %q, want %q", c.req, got["text"], c.want)
		}
	}
	for _, bad := range []opResultReq{{Key: "no.such", Op: "times", Operand: 1}, {Key: "lapse.scalar", Op: "set", Operand: 1}} {
		if _, err := opResultText(bad); err == nil {
			t.Errorf("%+v: no error", bad)
		}
	}
}

// blankRows are the men at v and everyone else left blank.
func blankRows(v any) []any {
	return []any{map[string]any{"when": map[string]any{"sex": "male"}, "value": v}, map[string]any{"when": map[string]any{}, "value": nil}}
}
