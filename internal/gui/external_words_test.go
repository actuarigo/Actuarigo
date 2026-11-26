package gui

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

// An external class's Credit read-back says how many holdings have defaults
// applied and the rates in basis points; its cash flow files' read-back the
// scenarios found and the holdings with one set only (AC3d).
func TestExternalClassWords(t *testing.T) {
	lo, hi := 0.004, 0.004
	s := &classSummary{Type: assets.ClassExternal, Exists: true, Records: 3,
		counts: map[string]map[string]int{"apply_defaults": {"Y": 2, "N": 1}},
		Fields: map[string]*fieldSummary{"default_rate": {Count: 1, Blanks: 2, Min: &lo, Max: &hi}}}
	c := &classContext{typ: assets.ClassExternal, ext: s}
	rule := func(xs ...float64) map[string]any {
		var rs []any
		for _, x := range xs {
			rs = append(rs, map[string]any{"value": x, "when": map[string]any{}})
		}
		return map[string]any{"defaults.rate": rs}
	}
	if f := describeCreditFormula(c, nil); !strings.Contains(f.Text, "Where Apply defaults is Yes, the default rate × the year's multiplier cuts each projected payment") {
		t.Errorf("the formula line %q", f.Text)
	}
	back := describeClassCredit(c, rule(0.002)).Text
	for _, want := range []string{"2 of 3 holdings", "40 bps a year", "20 bps a year"} {
		if !strings.Contains(back, want) {
			t.Errorf("the read-back %q lacks %q", back, want)
		}
	}
	s.counts["apply_defaults"] = map[string]int{"N": 3}
	if got := describeClassCredit(c, rule()).Text; !strings.Contains(got, "no holdings") {
		t.Errorf("none applied: %q", got)
	}
	s.counts["apply_defaults"] = map[string]int{"Y": 3}
	s.Fields = nil
	if got := describeClassCredit(c, rule(0.0005, 0.02)).Text; !strings.Contains(got, "every holding") || !strings.Contains(got, "5 to 200 bps a year") {
		t.Errorf("every holding, a range: %q", got)
	}

	var st flowStats
	h, sc, o := st.add(map[string]*assets.ExternalAsset{"A": {Paths: map[int]*assets.Path{0: {}}}, "B": {Paths: map[int]*assets.Path{1: {}, 2: {}}}})
	if h != 2 || sc != 2 || o != 1 {
		t.Errorf("a file's flows: %d holdings, %d scenarios, %d one set", h, sc, o)
	}
	st.add(map[string]*assets.ExternalAsset{"C": {Paths: map[int]*assets.Path{2: {}, 3: {}}}})
	s.flows = st
	if got := flowsWords(s); !strings.Contains(got, "hold 3 scenarios; 1 holding has one set only") {
		t.Errorf("the Holdings sentence %q", got)
	}
	s.flows = flowStats{Holdings: 1, OneSet: 1}
	if got := flowsWords(s); !strings.Contains(got, "one set of flows for each holding") {
		t.Errorf("one set for every scenario: %q", got)
	}
}
