package compile

import (
	"slices"
	"testing"
)

// A run-off path carries a surplus no later liability draws on: from month 1
// the driver is the value less the least positive value still to come, so it
// runs off to exactly zero; index 0 (the BEL) is kept, and a negative residual
// within tolerance is not added back.
func TestWithoutUndrawnSurplus(t *testing.T) {
	for _, tc := range []struct {
		name     string
		in, want []float64
	}{
		{"binds at the end", []float64{100, 60, 20, 0}, []float64{100, 60, 20, 0}},
		{"settled with a residual at the end", []float64{100, 60.25, 20.25, 0.25}, []float64{100, 60, 20, 0}},
		{"negative residual within tolerance", []float64{100, 60, 20, -0.001}, []float64{100, 60, 20, -0.001}},
		{"surplus after the least value", []float64{100, 40, 0, 15, 12, 10}, []float64{100, 40, 0, 5, 2, 0}},
		{"least value repeated: the last one counts", []float64{100, 0, 30, 0, 8, 6}, []float64{100, 0, 30, 0, 2, 0}},
		{"never zero: the last value is undrawn", []float64{100, 50, 10, 4}, []float64{100, 46, 6, 0}},
		{"too short", []float64{5}, []float64{5}},
	} {
		if got := withoutUndrawnSurplus(slices.Clone(tc.in)); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
