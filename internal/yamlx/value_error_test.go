package yamlx

import (
	"errors"
	"fmt"
	"math"
	"testing"
)

// Each shared check's error is a *ValueError, found with errors.As through
// errors.Join, a wrap, a Hint and a LayeredError; its text is the message
// each check gave before the type (typed here, not read from the code).
func TestValueErrorOfEachCheck(t *testing.T) {
	choice := func() error { _, err := Choice("kind", " Maybe ", "a", "b", "c"); return err }
	upper := func() error { _, err := ChoiceUpper("rating", "zz", "AAA", "NR"); return err }
	for _, c := range []struct {
		err  error
		want string
		key  string
		rule string
	}{
		{NonNegative("mortality.scalar", -1), "mortality.scalar = -1 must not be negative", "mortality.scalar", "must not be negative"},
		{NonNegative("x", math.NaN()), "x = NaN must not be negative", "x", "must not be negative"},
		{Unit("lapse.rates_by_policy_year[3]", 1.2), "lapse.rates_by_policy_year[3] = 1.2 is outside [0, 1]", "lapse.rates_by_policy_year[3]", "is outside [0, 1]"},
		{Positive("book_value", -798000), "book_value = -798000 must be positive", "book_value", "must be positive"},
		{AboveMinusOne("discount_rate", -1.5), "discount_rate = -1.5 must be greater than -1", "discount_rate", "must be greater than -1"},
		{AtLeast("age", 3.5, 18), "age = 3.5 must be at least 18", "age", "must be at least 18"},
		{Within("expenses.items[0].rate", 2.5, 0, 2), "expenses.items[0].rate = 2.5 is outside [0, 2]", "expenses.items[0].rate", "is outside [0, 2]"},
		{Within("x", math.Inf(1), 0, 1e6), "x = +Inf is outside [0, 1e+06]", "x", "is outside [0, 1e+06]"},
		{NonNegativeInt("workers", -2), "workers = -2 must not be negative", "workers", "must not be negative"},
		{PositiveInt("batch", 0), "batch = 0 must be positive", "batch", "must be positive"},
		{AtLeastInt("year", 1999, 2000), "year = 1999 must be at least 2000", "year", "must be at least 2000"},
		{NonNegatives("rates", []float64{0, -0.1}), "rates[1] = -0.1 must not be negative", "rates[1]", "must not be negative"},
		{Units("q", []float64{2}), "q[0] = 2 is outside [0, 1]", "q[0]", "is outside [0, 1]"},
		{Positives("p", []float64{1, 0}), "p[1] = 0 must be positive", "p[1]", "must be positive"},
		{AboveMinusOnes("r", []float64{-1}), "r[0] = -1 must be greater than -1", "r[0]", "must be greater than -1"},
		{AtLeasts("a", []float64{5, 1}, 2), "a[1] = 1 must be at least 2", "a[1]", "must be at least 2"},
		{Withins("w", []float64{0.5, 3}, 0, 1), "w[1] = 3 is outside [0, 1]", "w[1]", "is outside [0, 1]"},
		{choice(), `kind " Maybe " must be a, b or c`, "kind", "must be a, b or c"},
		{upper(), `rating "zz" must be AAA or NR`, "rating", "must be AAA or NR"},
		{ChoiceError("kind", "x", "a"), `kind "x" must be a`, "kind", "must be a"},
		{Hint(Within("pct", 9, 0, 2), "use a decimal: 0.9 = 90%"), "pct = 9 is outside [0, 2] (use a decimal: 0.9 = 90%)", "pct", "is outside [0, 2]"},
	} {
		if c.err == nil {
			t.Errorf("%s: no error", c.want)
			continue
		}
		if got := c.err.Error(); got != c.want {
			t.Errorf("text %q, want %q", got, c.want)
		}
		for _, wrapped := range []error{c.err, fmt.Errorf("line ul: %w", c.err), errors.Join(errors.New("other"), fmt.Errorf("b: %w", c.err)),
			Layered("f.yaml", LayerErrors{Name: "checks", Errs: []error{errors.New("other"), c.err}})} {
			var ve *ValueError
			if !errors.As(wrapped, &ve) || ve.Key != c.key || ve.Rule != c.rule {
				t.Errorf("%q: errors.As gives %+v", wrapped, ve)
			}
		}
	}
	// A message that is not a check's is no ValueError.
	var ve *ValueError
	if errors.As(errors.Join(errors.New("missing required key \"x\""), Missing("y", "")), &ve) {
		t.Errorf("a missing key is a ValueError: %v", ve)
	}
}

// ValueMessages lists every check's message in a tree of joins and layers
// (a wrap around one included), in full, and none of the other messages.
func TestValueMessages(t *testing.T) {
	err := Layered("f.yaml",
		LayerErrors{Name: "keys", Errs: []error{errors.New(`unknown key "z"`)}},
		LayerErrors{Name: "checks", Errs: []error{errors.Join(fmt.Errorf("rider adb: %w", NonNegative("scalar", -1)), Unit("q", 2))}})
	want := []string{"rider adb: scalar = -1 must not be negative", "q = 2 is outside [0, 1]", "discount_rate = -1 must be greater than -1"}
	for _, e := range []error{errors.Join(err, AboveMinusOne("discount_rate", -1)), fmt.Errorf("line x: %w", errors.Join(err, AboveMinusOne("discount_rate", -1)))} {
		if got := ValueMessages(e); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if got := ValueMessages(fmt.Errorf("line x: %w", Unit("q", 2))); len(got) != 1 || got[0] != "line x: q = 2 is outside [0, 1]" {
		t.Errorf("a wrapped check: %q", got)
	}
	if ValueMessages(nil) != nil || ValueMessages(errors.New("x")) != nil || ValueMessages(errors.Join(errors.New("x"), errors.New("y"))) != nil {
		t.Error("an error with no check gives messages")
	}
}

// ValueErrors gives each check's error in the tree, with its key.
func TestValueErrors(t *testing.T) {
	err := fmt.Errorf("f.yaml: %w", errors.Join(errors.New("other"), fmt.Errorf("b: %w", Within("us_stat.vm20.npr_rates.seed.le10", -1, 0, 0.2)), Unit("q", 2)))
	var keys []string
	for _, ve := range ValueErrors(err) {
		keys = append(keys, ve.Key)
	}
	if fmt.Sprint(keys) != "[us_stat.vm20.npr_rates.seed.le10 q]" {
		t.Errorf("keys %v", keys)
	}
	if ValueErrors(errors.New("x")) != nil {
		t.Error("an error with no check")
	}
}

// ACT-258: NotWhole and TableOnly are ValueErrors; Worded keeps a loader's
// own words in front of one; ValueMessagesInContext keeps a wrap's words
// around a join, where ValueMessages drops them.
func TestTypedValueConstructors(t *testing.T) {
	for _, c := range []struct {
		err       error
		text, key string
	}{
		{NotWhole("ul.premium_stop_age", 0.0123, ""), "ul.premium_stop_age = 0.0123 must be a whole number", "ul.premium_stop_age"},
		{NotWhole("periods[0].to_month", 2.5, "policy months"), "periods[0].to_month = 2.5 must be a whole number of policy months", "periods[0].to_month"},
		{TableOnly("improvement scale 0.01", "improvement scale", 0.01), "improvement scale 0.01: give a table file", "improvement scale"},
		{Worded("s: the value typed, 92.5, is not a whole number", &ValueError{Key: "to_age", Value: "92.5", Rule: "must be a whole number"}), "s: the value typed, 92.5, is not a whole number", "to_age"},
	} {
		if c.err.Error() != c.text {
			t.Errorf("text %q, want %q", c.err.Error(), c.text)
		}
		wrapped := Layered("f.yaml", LayerErrors{Name: "checks", Errs: []error{errors.New("other"), fmt.Errorf("k: %w", c.err)}})
		ves := ValueErrors(wrapped)
		if len(ves) != 1 || ves[0].Key != c.key {
			t.Errorf("%q: ValueErrors %v", c.text, ves)
		}
		if got := ValueMessages(wrapped); len(got) != 1 || got[0] != "k: "+c.text {
			t.Errorf("ValueMessages %q", got)
		}
	}
	rules := fmt.Errorf("mortality.improvement: %w", errors.Join(
		fmt.Errorf("rule 1: %w", errors.Join(fmt.Errorf("scale: %w", TableOnly("improvement scale 0.01", "improvement scale", 0.01)))),
		fmt.Errorf("rule 2: %w", errors.New("not a check"))))
	err := Layered("f.yaml", LayerErrors{Name: "checks", Errs: []error{rules, NonNegative("m", -1)}})
	var said []string
	for _, m := range ValueMessagesInContext(err) {
		said = append(said, m.Text)
	}
	if got, want := said, []string{"mortality.improvement: rule 1: scale: improvement scale 0.01: give a table file", "m = -1 must not be negative"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("in context %q, want %q", got, want)
	}
	if got := ValueMessages(err); len(got) != 2 || got[0] != "scale: improvement scale 0.01: give a table file" {
		t.Errorf("ValueMessages changed: %q", got)
	}
	if ValueMessagesInContext(nil) != nil || ValueMessagesInContext(errors.New("x")) != nil {
		t.Error("no check: no message")
	}
}
