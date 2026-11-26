package yamlx

import (
	"strings"
	"testing"
)

const patchText = `# Header.

basis_name: x

expenses:
  per_policy_annual: 75.00     # maintenance
  # The inflation.
  inflation: 0.02
  acquisition:
    per_policy: 150

lapse_by_policy_year:
  - {plan: A, value: [0.1]}
  - {value: [0.2]}
`

func inl(v string) func(string) string { return func(string) string { return " " + v } }

func TestPatch(t *testing.T) {
	p, err := NewPatch([]byte(patchText))
	if err != nil {
		t.Fatal(err)
	}
	if string(p.Bytes()) != patchText {
		t.Fatal("a patch with no edit changes the text")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(p.Set("expenses.per_policy_annual", inl("80"), nil))
	must(p.Set("expenses.acquisition.per_1000_face", inl("0"), []string{"expenses.acquisition.per_policy"}))
	must(p.Set("expenses.pct_of_premium", inl("0.01"), []string{"expenses.per_policy_annual"}))
	must(p.Set("mortality.scalar", inl("1.1"), nil))
	must(p.Set("lapse_by_policy_year", inl("[0.05]"), nil))
	must(p.Delete("expenses.inflation"))
	must(p.Set("discount_rate", inl("0.05"), []string{"basis_name"}))
	got := string(p.Bytes())
	want := `# Header.

basis_name: x
discount_rate: 0.05

expenses:
  per_policy_annual: 80        # maintenance
  pct_of_premium: 0.01
  acquisition:
    per_policy: 150
    per_1000_face: 0

lapse_by_policy_year: [0.05]

mortality:
  scalar: 1.1
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	must(p.Delete("expenses.acquisition.per_policy"))
	must(p.Delete("expenses.acquisition.per_1000_face"))
	if strings.Contains(string(p.Bytes()), "acquisition") {
		t.Errorf("the emptied block stays:\n%s", p.Bytes())
	}
}
