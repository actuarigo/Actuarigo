package compile

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// TestIFRS17UnexpectedShared: a line's row none of its groups expects is
// shared among the groups recognized before by their coverage units of
// the period, equal shares where they have none; a group recognized at
// the close takes none; a row some group expects, or the group's own row,
// is experienceBy's. Each line is said once.
func TestIFRS17UnexpectedShared(t *testing.T) {
	const fcf = "fcf_locked"
	in := func(selfUnits, otherUnits float64, rows ...runner.Scalar) csmInputs {
		return csmInputs{
			fcf:       fcf,
			unit:      "a",
			lines:     []string{"term"},
			unitLines: map[string][]string{"term": {"a", "b", "new"}},
			reads: map[string]*Result{
				"actuals": {Scalars: rows},
				fcf + "." + IFRS17CoverageUnitsFuture + "@opening": {MonthlyPath: []float64{9, selfUnits, selfUnits, selfUnits}},
			},
			opening: map[string]map[string][]float64{"b": {IFRS17CoverageUnitsFuture: {9, otherUnits, otherUnits, otherUnits}}},
		}
	}
	line := func(v float64) runner.Scalar {
		return runner.Scalar{Name: "actuals.acquisition", Level: runner.LevelLine, Owner: "term", Value: v}
	}
	none := func(string) float64 { return 0 }
	same := func(_ string, row float64) float64 { return row }
	cases := []struct {
		name     string
		in       csmInputs
		expected func(string) float64
		want     float64
		equal    bool
	}{
		// a: 3 units a month, b: 1; 3 months: a takes 9 of 12.
		{"by coverage units", in(3, 1, line(2400)), none, 2400 * 9.0 / 12, false},
		// No units: a and b (recognized before) take half each; the
		// group recognized at the close none.
		{"equal shares", in(0, 0, line(2400)), none, 1200, true},
		{"a group expects it", in(3, 1, line(2400)), func(u string) float64 { return map[string]float64{"b": 5}[u] }, 0, false},
		{"its own row", in(3, 1, line(2400), runner.Scalar{Name: "actuals.acquisition", Owner: "a", Value: 7}), none, 0, false},
		{"no row", in(3, 1), none, 0, false},
	}
	for _, c := range cases {
		var info []string
		got := c.in.unexpected(c.expected, "acquisition", "insurance acquisition cash flows", 3, same, &info)
		got += c.in.unexpected(c.expected, "acquisition", "insurance acquisition cash flows", 3, same, &info)
		if got != 2*c.want {
			t.Errorf("%s: %v, want %v", c.name, got/2, c.want)
		}
		text := IFRS17UnexpectedSharedText("term", "insurance acquisition cash flows", c.equal)
		if c.want != 0 && !slices.Equal(info, []string{text}) {
			t.Errorf("%s: information %q, want %q once", c.name, info, text)
		}
		if c.want == 0 && len(info) != 0 {
			t.Errorf("%s: information %q, want none", c.name, info)
		}
	}
}
