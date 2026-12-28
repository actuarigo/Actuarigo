package gui

import (
	"errors"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A save's values as the pages send them: the scheduled premium varied by
// two fields with a blank fallback, a rider's mortality on three rules left
// on Base, and an expense rule left blank (which loads, run against
// Default).
func blankRulesValues() map[string]any {
	return map[string]any{
		"premium.type": "fixed_pct",
		"premium.pct_by_policy_year": []any{
			map[string]any{"when": map[string]any{"sex": "female", "issue_age": []any{40.0, 59.0}}, "value": []any{0.0123}},
			map[string]any{"when": map[string]any{"sex": "male"}, "value": []any{0.0456}},
			map[string]any{"when": map[string]any{}, "value": []any{}},
		},
		"riders": []any{
			map[string]any{"name": "TERM_SPOUSE", "kind": "term", "mortality": []any{
				map[string]any{"when": map[string]any{"sex": "female"}, "value": ""},
				map[string]any{"when": map[string]any{"sex": "male"}, "value": ""},
				map[string]any{"when": map[string]any{}, "value": ""},
			}, "term_years": []any{map[string]any{"when": map[string]any{}, "value": 20.0}}},
		},
		"expenses": []any{
			map[string]any{"name": "Maintenance", "per_policy": []any{
				map[string]any{"when": map[string]any{"plan": "A"}, "value": nil},
				map[string]any{"when": map[string]any{}, "value": 12.0},
			}},
		},
		// A table is a value: never blank.
		"lapse.rates_by_policy_year": []any{map[string]any{"when": map[string]any{}, "raw": map[string]any{"from_table": "lapse.csv"}}},
	}
}

func TestBlankRulesFound(t *testing.T) {
	var got []string
	for _, r := range blankRules(blankRulesValues()) {
		got = append(got, r.path+"#"+r.matcher)
	}
	want := []string{
		"expenses[0] (Maintenance).per_policy#expenses.per_policy",
		"premium.pct_by_policy_year#premium.pct_by_policy_year",
		"riders[0] (TERM_SPOUSE).mortality#riders.mortality",
		"riders[0] (TERM_SPOUSE).mortality#riders.mortality",
		"riders[0] (TERM_SPOUSE).mortality#riders.mortality",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Only the blank rules the loader's refusal names refuse the save; their
// messages reach the page in its labels, the row named.
func TestBlankRulesRefusal(t *testing.T) {
	rules := blankRules(blankRulesValues())
	loads := func() error { return nil } // without the blank rules
	if blankRulesRefusal(rules, nil, loads) != nil {
		t.Fatal("a file that loads is refused")
	}
	other := errors.New("lapse.rates_by_policy_year: a rate is above 1")
	if err := blankRulesRefusal(rules, other, loads); err != nil {
		t.Fatalf("a refusal of another key is put on a blank rule: %v", err)
	}
	// A longer key that starts with the rule's is not it.
	if err := blankRulesRefusal(rules, errors.New("premium.pct_by_policy_year_extra is unknown"), loads); err != nil {
		t.Fatalf("a longer key matched: %v", err)
	}
	prem := errors.New("x.yaml: premium.type fixed_pct needs premium.pct_by_policy_year: the annual premium as a share of the face, by policy year")
	got := uiTexts(blankRulesRefusal(rules, prem, loads))
	if len(got) != 1 || got[0] != "Scheduled premium: rule 3 of 3 (everyone else) has no value; give it one, or remove the rule" {
		t.Fatalf("premium: %q", got)
	}
	mort := errors.New(`spouse.yaml:8: riders.mortality.value takes a block of keys, not ""`)
	got = uiTexts(blankRulesRefusal(rules, mort, loads))
	if len(got) != 3 {
		t.Fatalf("mortality: %q", got)
	}
	for i, g := range got {
		if strings.Contains(g, "riders") || strings.Contains(g, "mortality.") || !strings.Contains(g, "rider TERM_SPOUSE") ||
			!strings.Contains(g, "rule "+string(rune('1'+i))+" of 3") {
			t.Fatalf("mortality message %d: %q", i, g)
		}
	}
	// An item's refusal with its place still in the key.
	item := errors.New("riders[0] (TERM_SPOUSE).mortality: missing table")
	if got := blankRulesRefusal(rules, item, loads); got == nil {
		t.Fatal("an item's place in the loader's key was not taken out")
	}
}

// ACT-419: a value the loader refuses is said at the rule that holds it,
// (yamlx.ValueError); the blank rule is named only when the
// refusal goes once it is left out; any other refusal is the loader's words.
func TestRefusedValueNotBlamedOnBlank(t *testing.T) {
	list := func(v any) []blankRule {
		return blankRules(map[string]any{"mortality.additive": []any{
			map[string]any{"when": map[string]any{"sex": "male", "issue_age": []any{40.0, 59.0}}, "value": v},
			map[string]any{"when": map[string]any{}, "value": nil},
		}})
	}
	loads := func() error { return nil }
	for _, c := range []struct {
		name string
		err  error
		left func() error
		want string
	}{
		{"with a hint", &yamlx.ValueError{Key: "mortality.additive", Value: 5.0, Rule: "is outside (-1, 1) (an annual q: 0.0005 = 0.5 per 1,000)"}, nil, "Additive mortality: rule 1 of 2 (male, issue age 40 to 59): 5 is outside -1 to 1"},
		{"typed", yamlx.Within("mortality.additive", 5, 0, 1), nil, "Additive mortality: rule 1 of 2 (male, issue age 40 to 59): 5 is outside 0 to 1"},
		{"the blank", errors.New("mortality.additive needs a value"), loads, "Additive mortality: rule 2 of 2 (everyone else) has no value; give it one, or remove the rule"},
		{"hidden by the blank", errors.New("mortality.additive needs a value"), func() error { return yamlx.Unit("mortality.additive", 5) }, "Additive mortality: rule 1 of 2 (male, issue age 40 to 59): 5 is outside 0 to 1"},
		{"another reason", errors.New("mortality.additive applies to tables only"), func() error { return errors.New("mortality.additive applies to tables only") }, "Additive mortality applies to tables only"},
		{"the checked copy's place", errors.New("/m/.term.yaml.check:44: mortality.additive takes a number"), func() error { return errors.New("/m/.term.yaml.check:44: mortality.additive takes a number") }, "Additive mortality takes a number"},
		{"the copy's place, a folder with a space", errors.New(`C:\Users\John Smith\model\.term.yaml.check:44: mortality.additive takes a number`), func() error {
			return errors.New(`C:\Users\John Smith\model\.term.yaml.check:44: mortality.additive takes a number`)
		}, "Additive mortality takes a number"},
	} {
		left := c.left
		if left == nil {
			left = func() error { t.Errorf("%s: loaded again for a value the refusal names", c.name); return nil }
		}
		if got := strings.Join(uiTexts(blankRulesRefusal(list(5.0), c.err, left)), "\n"); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// The number as the page shows it, and a class in words.
	classed := blankRules(map[string]any{"mortality.additive": []any{
		map[string]any{"when": map[string]any{"uw_class": "super_preferred"}, "value": 1e6},
		map[string]any{"when": map[string]any{}, "value": nil},
	}})
	if got := blankRulesRefusal(classed, yamlx.Within("mortality.additive", 1e6, 0, 1), nil); got == nil || !strings.HasSuffix(got.Error(), "(uw class super preferred): 1000000 is outside 0 to 1") {
		t.Errorf("a class and a large number: %v", got)
	}
	// A longer key that ends in this one holds the same number: not this rule's.
	lapse := blankRules(map[string]any{"lapse.additive": []any{
		map[string]any{"when": map[string]any{"sex": "male"}, "value": 5.0},
		map[string]any{"when": map[string]any{}, "value": nil},
	}})
	if got := refusedRule(lapse[0], yamlx.Within("paid_up_lapse.additive", 5, 0, 1)); got != nil {
		t.Errorf("another key's refusal said at the rule: %v", got)
	}
	if got := ruleWords(&yamlx.ValueError{Value: 1.0, Rule: "is outside [0, 1)"}); got != "is outside 0 to 1 (1 itself is not allowed)" {
		t.Errorf("an open end: %q", got)
	}
}
