package runner

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// An operator on every product does to each product what the same operator
// does in a sensitivity on that product alone, for each thing the product
// can hold: a number, a blank that stands for a number, a blank in words, a
// rule left blank, a code not listed and a policy with no rule. The last two
// stop the run as they do with no operator, never running as 0. Where the
// product alone refuses the operator, every product leaves it as the base
// (the ones it does not reach). A number whose blank is 0 that a product
// alone still refuses is pinned here by discount_rate.
func TestAllLinesAsOneProduct(t *testing.T) {
	const lapse, ul = "\nlapse:\n", "\nuniversal_life:\n"
	key := func(at, k, v string) []string {
		if v == "" {
			return nil
		}
		return []string{at, at + "  " + k + ": " + v + "\n"}
	}
	stop := func(v string) []string { return []string{"  premium_stop_age: 95\n", v} }
	const men = "[{sex: male, value: %s}, {value: ~}]"
	const code, rule = "{from_inforce: sex_code, codes: {M: %s}}", "[{sex: male, value: %s}]"
	at := func(form, x string) string { return fmt.Sprintf(form, x) }
	for _, c := range []struct {
		name, over string
		edits      []string // ulsg's assumptions; ul keeps its own, or gives the key
		ul         []string
		refused    bool // ulsg alone refuses the operator
		stops      bool // the product stops, operator or not
	}{
		{name: "number", over: "lapse:\n  scalar: {times: 1.5}\n", edits: key(lapse, "scalar", "0.8")},
		{name: "blank is a number", over: "lapse:\n  scalar: {times: 1.5}\n"},
		{name: "blank is a number, ~", over: "lapse:\n  scalar: {times: 1.5}\n", edits: key(lapse, "scalar", "~")},
		{name: "a rule left blank", over: "lapse:\n  scalar: {times: 1.5}\n", edits: key(lapse, "scalar", at(men, "0.8"))},
		{name: "a code not listed", over: "lapse:\n  scalar: {times: 1.5}\n", edits: key(lapse, "scalar", at(code, "0.8")), stops: true},
		{name: "no rule", over: "lapse:\n  scalar: {times: 1.5}\n", edits: key(lapse, "scalar", at(rule, "0.8")), stops: true},
		{name: "blank is 0, add", over: "lapse:\n  additive: {plus: 0.01}\n"},
		{name: "words, number given", over: "universal_life:\n  premium_stop_age: {plus: -5}\n"},
		{name: "words, left out", over: "universal_life:\n  premium_stop_age: {plus: -5}\n", edits: stop("")},
		{name: "words, a rule left blank", over: "universal_life:\n  premium_stop_age: {plus: -5}\n", edits: stop("  premium_stop_age: " + at(men, "95") + "\n")},
		{name: "words, a code not listed", over: "universal_life:\n  premium_stop_age: {plus: -5}\n", edits: stop("  premium_stop_age: " + at(code, "95") + "\n"), stops: true},
		{name: "words, no rule", over: "universal_life:\n  premium_stop_age: {plus: -5}\n", edits: stop("  premium_stop_age: " + at(rule, "95") + "\n"), stops: true},
		{name: "no schedule", over: "universal_life:\n  account_value_bonus_pct_by_policy_year: {times: 2}\n",
			ul: key(ul, "account_value_bonus_pct_by_policy_year", "[0, 0.01]"), refused: true},
		{name: "discount rate given", over: "discount_rate: {plus: 0.01}\n"},
		{name: "discount rate left out", over: "discount_rate: {plus: 0.01}\n", edits: []string{"\ndiscount_rate: 0.05", ""}, refused: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			run := func(sens string) (func(line string) string, error) {
				dir, o := unreachedModel(t, map[string][]string{"ul": c.ul, "ulsg": c.edits})
				layout := filepath.Join(dir, "inforce", "actuarigo_ulsg.yaml")
				writeText(t, layout, mustReadFile(t, layout)+"\nattributes:\n  sex_code: {column: sex}\n")
				sub := "."
				if sens != "" {
					over := c.over
					if strings.HasPrefix(sens, "lines") {
						over = "extends: ulsg.yaml\n" + over
					}
					writeText(t, filepath.Join(dir, "over.yaml"), over)
					o.Sensitivities = filepath.Join(dir, "sensitivities.yaml")
					writeText(t, o.Sensitivities, "sensitivities:\n  - {name: s, "+sens+"}\n")
					sub = "sensitivities/s"
				}
				err := Run(context.Background(), o)
				return func(line string) string {
					return mustReadFile(t, filepath.Join(o.Out, sub, line, "aggregate_cashflows.csv"))
				}, err
			}
			reason := func(err error) string { // the product's message
				if err == nil {
					return ""
				}
				_, s, _ := strings.Cut(err.Error(), "line ulsg: ")
				if _, after, ok := strings.Cut(s, "modelpoints_ulsg.csv: "); ok { // a sensitivity's names the file
					s = after
				}
				return s
			}
			base, baseErr := run("")
			every, everyErr := run("all_lines: over.yaml")
			one, oneErr := run("lines: {ulsg: over.yaml}")
			if c.stops {
				for name, err := range map[string]error{"every product": everyErr, "one product": oneErr} {
					if err == nil || baseErr == nil || reason(err) != reason(baseErr) {
						t.Errorf("%s: %v; with no operator: %v", name, err, baseErr)
					}
				}
				return
			}
			if baseErr != nil || everyErr != nil {
				t.Fatalf("base: %v; every product: %v", baseErr, everyErr)
			}
			if c.refused {
				if oneErr == nil || !strings.Contains(oneErr.Error(), "has nothing to apply to") {
					t.Errorf("one product: %v, want refused", oneErr)
				}
				if every("ulsg") != base("ulsg") {
					t.Error("every product changes a product it does not reach")
				}
				if every("ul") == base("ul") {
					t.Error("every product does not change the product that gives a value")
				}
				return
			}
			if oneErr != nil {
				t.Fatalf("one product: %v", oneErr)
			}
			if every("ulsg") != one("ulsg") {
				t.Error("every product is not one product's sensitivity")
			}
			left := strings.HasPrefix(c.name, "words, left out")
			if (one("ulsg") == base("ulsg")) != left {
				t.Errorf("the operator changes the product: %v, want %v", left, !left)
			}
		})
	}
}
