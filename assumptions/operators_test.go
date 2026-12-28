package assumptions

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// overBasis writes base (validYAML with replacements) and a child that
// extends it with child's keys, and loads the child.
func overBasis(t *testing.T, base, child string) (*Basis, error) {
	t.Helper()
	p := writeBasis(t, base)
	c := filepath.Join(filepath.Dir(p), "child.yaml")
	if err := os.WriteFile(c, []byte("extends: basis.yaml\n"+child), 0o644); err != nil {
		t.Fatal(err)
	}
	return LoadBasis(c)
}

func TestOperatorOnANumber(t *testing.T) {
	base := strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar: 0.65\n", 1)
	b, err := overBasis(t, base, "mortality:\n  scalar: {times: 1.2}\nexpenses:\n  premium_tax: {plus: 0.02}\n")
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{Sex: Male, IssueAge: 40}
	if got, _ := b.MortalityScalar.For(p); got != 0.65*1.2 {
		t.Errorf("mortality.scalar = %v, want 0.65 × 1.2", got)
	}
	if got, _ := b.PremiumTax.For(p); got != 0.02 {
		t.Errorf("premium_tax = %v, want 0.02", got)
	}
	if !slices.Equal(b.Operators, []string{"mortality.scalar 0.65 × 1.2 = 0.78", "expenses.premium_tax 0 + 0.02 = 0.02 (the default; the base does not set it)"}) {
		t.Errorf("Operators %q", b.Operators)
	}
}

// TestOperatorDefaultStep: over an absent base, a key with a loader default
// takes it; any other key is an error.
func TestOperatorDefaultStep(t *testing.T) {
	b, err := overBasis(t, validYAML, "lapse:\n  scalar: {times: 1.1}\n  additive: {plus: 0.005}\n")
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{Sex: Male, IssueAge: 40}
	if got, _ := b.LapseScalar.For(p); got != 1.1 {
		t.Errorf("lapse.scalar = %v, want the default 1 × 1.1", got)
	}
	if got, _ := b.LapseAdditive.For(p); got != 0.005 {
		t.Errorf("lapse.additive = %v, want 0 + 0.005", got)
	}
	if len(b.Operators) != 2 || b.Operators[0] != "lapse.scalar 1 × 1.1 = 1.1 (the default; the base does not set it)" {
		t.Errorf("Operators %q", b.Operators)
	}
	// No default: an error naming the key.
	noRPU := strings.Replace(validYAML, "rpu_election: 0.0\n", "", 1)
	_, err = overBasis(t, noRPU, "rpu_election: {times: 2}\n")
	if err == nil || !strings.Contains(err.Error(), "rpu_election: {times: 2} has nothing to apply to (the base does not set it)") {
		t.Errorf("no default: %v", err)
	}
	// A list with nothing below it, through the decoder.
	_, err = overBasis(t, validYAML, "lapse:\n  skew_by_policy_year: {times: 2}\n")
	if err == nil || !strings.Contains(err.Error(), "lapse.skew_by_policy_year: {times: 2} has nothing to apply to") {
		t.Errorf("a list: %v", err)
	}
}

func TestOperatorOnFromInforce(t *testing.T) {
	base := strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar: {from_inforce: mort_adj, default: 1.0}\n", 1)
	b, err := overBasis(t, base, "mortality:\n  scalar: {times: 1.2}\n")
	if err != nil {
		t.Fatal(err)
	}
	for attr, want := range map[string]float64{"0.5": 0.5 * 1.2, "": 1.2} {
		if got, err := b.MortalityScalar.For(withAttrs(Male, 40, "A", map[string]string{"mort_adj": attr})); err != nil || got != want {
			t.Errorf("mort_adj %q: %v %v, want %v", attr, got, err, want)
		}
	}
	// The loader's checks run on the result: a record's value that ends
	// up negative fails mortality.scalar's.
	b, err = overBasis(t, base, "mortality:\n  scalar: {plus: -1}\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.MortalityScalar.For(withAttrs(Male, 40, "A", map[string]string{"mort_adj": "0.5"})); err == nil || !strings.Contains(err.Error(), "must not be negative") {
		t.Errorf("a record's result is checked: %v", err)
	}
	// In a rule list, with a chain of two.
	rules := strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar:\n    - {plan: A, from_inforce: mort_adj}\n    - {value: 1}\n", 1)
	p := writeBasis(t, rules)
	dir := filepath.Dir(p)
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mid.yaml", "extends: basis.yaml\nmortality:\n  scalar: {times: 2}\n")
	write("top.yaml", "extends: mid.yaml\nmortality:\n  scalar: {plus: 0.1}\n")
	b, err = LoadBasis(filepath.Join(dir, "top.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := b.MortalityScalar.For(withAttrs(Male, 40, "A", map[string]string{"mort_adj": "0.5"})); got != 0.5*2+0.1 {
		t.Errorf("from_inforce rule: %v, want 0.5 × 2 + 0.1", got)
	}
	if got, _ := b.MortalityScalar.For(withAttrs(Male, 40, "B", nil)); got != 2.1 {
		t.Errorf("value rule: %v, want 1 × 2 + 0.1", got)
	}
}

func TestOperatorOnCodes(t *testing.T) {
	base := strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar: {from_inforce: uw, codes: {P: 0.8, S: 1.5}, default: 1}\n", 1)
	b, err := overBasis(t, base, "mortality:\n  scalar: {times: 1.25}\n")
	if err != nil {
		t.Fatal(err)
	}
	for code, want := range map[string]float64{"P": 1, "S": 1.875, "X": 1.25} {
		if got, err := b.MortalityScalar.For(withAttrs(Male, 40, "A", map[string]string{"uw": code})); err != nil || got != want {
			t.Errorf("code %s: %v %v, want %v", code, got, err, want)
		}
	}
}

// TestOperatorRangeOnResult: the loader's range checks run on the result.
func TestOperatorRangeOnResult(t *testing.T) {
	base := strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar: 0.5\n", 1)
	_, err := overBasis(t, base, "mortality:\n  scalar: {plus: -0.75}\n")
	if err == nil || !strings.Contains(err.Error(), "mortality.scalar = -0.25 must not be negative") {
		t.Errorf("err %v", err)
	}
}

// TestOperatorNeutral: {times: 1} and {plus: 0} load as the key's base
// value, rules and all.
func TestOperatorNeutral(t *testing.T) {
	base := strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar:\n    - {sex: male, value: 0.7}\n    - {value: 0.9}\n", 1)
	plain, err := LoadBasis(writeBasis(t, base))
	if err != nil {
		t.Fatal(err)
	}
	b, err := overBasis(t, base, "mortality:\n  scalar: {times: 1}\nexpenses:\n  premium_tax: {plus: 0}\n")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plain.MortalityScalar, b.MortalityScalar) || !reflect.DeepEqual(plain.ExpenseItems, b.ExpenseItems) ||
		!reflect.DeepEqual(plain.CommissionItems, b.CommissionItems) {
		t.Errorf("neutral operators changed the basis")
	}
}

// TestNumericKeysTakeOperators: every number key of a liability file (a
// Varying number, a plain number, a list of numbers, as the loader's file
// shape declares them) decodes the value an operator resolves to.
func TestNumericKeysTakeOperators(t *testing.T) {
	var keys []string
	for _, k := range NumericKeys() {
		keys = append(keys, k.Key)
	}
	if len(keys) < 50 || !slices.Contains(keys, "lapse.scalar") || !slices.Contains(keys, "discount_rate") ||
		!slices.Contains(keys, "commissions.items[].rate_by_policy_year") {
		t.Fatalf("NumericKeys() = %v", keys)
	}
	for _, nk := range NumericKeys() {
		k, list := nk.Key, nk.List
		if strings.Contains(k, "[]") {
			continue // inside a list item: the list is replaced whole
		}
		baseVal, want := "2", "4"
		if list {
			baseVal, want = "[1, 2]", "[2, 4]"
		}
		base := nest(k, baseVal)
		child := nest(k, "{times: 2}")
		dir := t.TempDir()
		for name, body := range map[string]string{"base.yaml": base, "child.yaml": "extends: base.yaml\n" + child} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		// The file on its own, as an every-product sensitivity's is checked
		// before it merges (ACT-176): an operator on a list is no type error.
		own, _, err := yamlx.ReadLayer(filepath.Join(dir, "child.yaml"), Options(nil))
		if err != nil {
			t.Errorf("%s: %v", k, err)
			continue
		}
		own.Delete(yamlx.ExtendsKey)
		if err := CheckKeys(own); err != nil {
			t.Errorf("%s: {times: 2} on its own: %v", k, err)
		}
		doc, _, _, err := yamlx.LoadMergedWith(filepath.Join(dir, "child.yaml"), Options(nil))
		if err != nil {
			t.Errorf("%s: %v", k, err)
			continue
		}
		if got := doc.At(k); got == nil || inlineValue(got) != want {
			t.Errorf("%s: merged %v, want %s", k, got, want)
		}
		if err := CheckKeys(doc); err != nil {
			t.Errorf("%s: the resolved value does not decode: %v", k, err)
		}
	}
}

// nest writes a dotted key as nested YAML.
func nest(key, value string) string {
	parts := strings.Split(key, ".")
	var b strings.Builder
	for i, p := range parts {
		b.WriteString(strings.Repeat("  ", i) + p + ":")
		if i == len(parts)-1 {
			b.WriteString(" " + value)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// inlineValue is a merged number, or list of numbers, as [a, b].
func inlineValue(n *yamlx.Node) string {
	if n.Kind == yamlx.SeqNode {
		var s []string
		for _, it := range n.Items {
			s = append(s, it.Raw)
		}
		return "[" + strings.Join(s, ", ") + "]"
	}
	return n.Raw
}
