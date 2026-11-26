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
