package plan

import (
	"slices"
	"strings"
	"testing"
)

func TestParseWhen(t *testing.T) {
	good := map[string][2][]string{
		"setting.bel_method == sba": {{"bel_method"}, nil},
		"not det_ok":                {nil, {"det_ok"}},
		"det_ok":                    {nil, {"det_ok"}},
		"a and b or c":              {nil, {"a", "b", "c"}},
		"(a or b) and not (setting.x == 'two words' or c)": {{"x"}, {"a", "b", "c"}},
		`setting.n == 0.5 and setting.n == "q"`:            {{"n"}, nil},
	}
	for src, want := range good {
		e, err := ParseWhen(src)
		if err != nil {
			t.Errorf("%q: %v", src, err)
			continue
		}
		s, st := e.Refs()
		if !slices.Equal(s, want[0]) || !slices.Equal(st, want[1]) {
			t.Errorf("%q: refs %v %v, want %v", src, s, st, want)
		}
	}
	// and binds tighter than or.
	e, _ := ParseWhen("a or b and c")
	if e.Op != "or" || e.R.Op != "and" {
		t.Errorf("precedence: %+v", e)
	}
	bad := map[string]string{
		"":                    "column 1",
		"a b":                 "column 3",
		"a and":               "column 6",
		"(a":                  "column 3",
		"a)":                  "column 2",
		"setting.x = 1":       "column 11",
		"setting.x == ":       "column 14",
		"setting.x":           "column 10",
		"setting.X == 1":      "column 1",
		"a + b":               "column 3",
		"setting.x == 'open":  "column 14",
		"1 == 2":              "column 3",
		"not":                 "column 4",
		"a or or b":           "column 6",
		"setting.x == and":    "column 14",
		"foo(bar)":            "column 4",
		"setting.x == 1 == 2": "column 16",
		"A":                   "column 1",
	}
	for src, want := range bad {
		_, err := ParseWhen(src)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", src, err, want)
		}
	}
}
