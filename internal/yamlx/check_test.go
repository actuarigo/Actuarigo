package yamlx

import (
	"math"
	"testing"
)

func TestRangeHelpers(t *testing.T) {
	nan, inf := math.NaN(), math.Inf(1)
	cases := []struct {
		name string
		err  error
		want string // "" = no error
	}{
		{"NonNegative 0", NonNegative("k", 0), ""},
		{"NonNegative -", NonNegative("k", -0.5), "k = -0.5 must not be negative"},
		{"NonNegative NaN", NonNegative("k", nan), "k = NaN must not be negative"},
		{"NonNegative +Inf", NonNegative("k", inf), "k = +Inf must not be negative"},
		{"Unit 0", Unit("k", 0), ""},
		{"Unit 1", Unit("k", 1), ""},
		{"Unit 1.2", Unit("k", 1.2), "k = 1.2 is outside [0, 1]"},
		{"Unit -Inf", Unit("k", -inf), "k = -Inf is outside [0, 1]"},
		{"Unit NaN", Unit("k", nan), "k = NaN is outside [0, 1]"},
		{"Positive tiny", Positive("k", 1e-9), ""},
		{"Positive 0", Positive("k", 0), "k = 0 must be positive"},
		{"Positive Inf", Positive("k", inf), "k = +Inf must be positive"},
		{"AboveMinusOne -0.99", AboveMinusOne("k", -0.99), ""},
		{"AboveMinusOne -1", AboveMinusOne("k", -1), "k = -1 must be greater than -1"},
		{"AboveMinusOne NaN", AboveMinusOne("k", nan), "k = NaN must be greater than -1"},
		{"AtLeast min", AtLeast("k", 1, 1), ""},
		{"AtLeast below", AtLeast("k", 0.5, 1), "k = 0.5 must be at least 1"},
		{"AtLeast Inf", AtLeast("k", inf, 1), "k = +Inf must be at least 1"},
		{"Within lo", Within("k", 0, 0, 2), ""},
		{"Within hi", Within("k", 2, 0, 2), ""},
		{"Within out", Within("k", 2.5, 0, 2), "k = 2.5 is outside [0, 2]"},
		{"Within NaN", Within("k", nan, 0, 2), "k = NaN is outside [0, 2]"},
		{"NonNegativeInt 0", NonNegativeInt("k", 0), ""},
		{"NonNegativeInt -1", NonNegativeInt("k", -1), "k = -1 must not be negative"},
		{"PositiveInt 1", PositiveInt("k", 1), ""},
		{"PositiveInt 0", PositiveInt("k", 0), "k = 0 must be positive"},
		{"AtLeastInt 2", AtLeastInt("k", 2, 2), ""},
		{"AtLeastInt 1", AtLeastInt("k", 1, 2), "k = 1 must be at least 2"},
		{"NonNegatives ok", NonNegatives("v", []float64{0, 1}), ""},
		{"NonNegatives first bad", NonNegatives("v", []float64{0, -1, -2}), "v[1] = -1 must not be negative"},
		{"Units", Units("v", []float64{0.5, 1, nan}), "v[2] = NaN is outside [0, 1]"},
		{"Positives", Positives("v", []float64{0}), "v[0] = 0 must be positive"},
		{"AboveMinusOnes", AboveMinusOnes("v", []float64{0, -1}), "v[1] = -1 must be greater than -1"},
		{"AtLeasts", AtLeasts("v", []float64{2, 1}, 2), "v[1] = 1 must be at least 2"},
		{"Withins", Withins("v", []float64{1, 3}, 0, 2), "v[1] = 3 is outside [0, 2]"},
		{"Withins empty", Withins("v", nil, 0, 2), ""},
		{"Hint", Hint(Unit("k", 2), "a share"), "k = 2 is outside [0, 1] (a share)"},
		{"Hint nil", Hint(nil, "a share"), ""},
	}
	for _, c := range cases {
		got := ""
		if c.err != nil {
			got = c.err.Error()
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestChoice(t *testing.T) {
	for _, c := range []struct {
		value   string
		allowed []string
		want    string
		err     string
	}{
		{" Coinsurance ", []string{"yrt", "coinsurance"}, "coinsurance", ""},
		{"x", []string{"a"}, "", `k "x" must be a`},
		{"x", []string{"a", "b"}, "", `k "x" must be a or b`},
		{"x", []string{"a", "b", "c"}, "", `k "x" must be a, b or c`},
	} {
		got, err := Choice("k", c.value, c.allowed...)
		if got != c.want || (err == nil) != (c.err == "") || (err != nil && err.Error() != c.err) {
			t.Errorf("Choice(%q) = %q, %v; want %q, %q", c.value, got, err, c.want, c.err)
		}
	}
	if got, err := ChoiceUpper("rating", " aa ", "AAA", "AA", "NR"); got != "AA" || err != nil {
		t.Errorf("ChoiceUpper = %q, %v", got, err)
	}
	if _, err := ChoiceUpper("rating", "Z", "AAA", "NR"); err == nil || err.Error() != `rating "Z" must be AAA or NR` {
		t.Errorf("ChoiceUpper error %v", err)
	}
}
