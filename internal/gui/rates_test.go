package gui

import (
	"testing"
)

// UI03: a rate with a floor (kindVRate) writes its numbers read per policy
// as the loader reads them, and one plain rate as the number.
func TestEmitRatePerPolicy(t *testing.T) {
	for _, c := range []struct {
		v    any
		want string
	}{
		{0.03, "0.03"},
		{map[string]any{"rate": 0.03}, "0.03"},
		{map[string]any{"rate": 0.03, "floor": 0.01}, "{rate: 0.03, floor: 0.01}"},
		{map[string]any{"rate": map[string]any{"from_inforce": "acc", "default": 0.02}}, "{rate: {from_inforce: acc, default: 0.02}}"},
		{map[string]any{"rate": 0.03, "floor": map[string]any{"from_table": "floors.csv"}}, "{rate: 0.03, floor: {from_table: floors.csv}}"},
		{map[string]any{"tenor": "5y", "spread": map[string]any{"from_inforce": "sp"}}, "{tenor: 5y, spread: {from_inforce: sp}}"},
		// ACT-381: a floor with the rate on Default.
		{map[string]any{"floor": 0.02}, "{floor: 0.02}"},
		{map[string]any{"rate": nil, "floor": 0.02}, "{floor: 0.02}"},
		{map[string]any{"floor": map[string]any{"from_table": "floors.csv"}}, "{floor: {from_table: floors.csv}}"},
	} {
		got, err := emitValue(kindVRate, c.v, "")
		if err != nil || got != c.want {
			t.Errorf("%v: %q %v, want %q", c.v, got, err, c.want)
		}
	}
}
