package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// convertOne converts files written into a temporary folder (name → text)
// and returns the named file's result.
func convertOne(t *testing.T, files map[string]string, name string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	for n, text := range files {
		p := filepath.Join(dir, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c := &converter{files: map[string]*doc{}}
	b, _, err := c.convert(filepath.Join(dir, name))
	return string(b), err
}

const oldBase = `format_version: 2
expenses:
  per_policy_annual: 10
  pct_of_premium:
    - {plan: A, value: 0.02}
    - {value: 0.03}
  inflation: 0.02
  premium_tax: 0.02
commissions:
  upfront_pct_of_premium: 0.5
  trail_pct_of_premium_by_policy_year: [0.05, 0.02]
`

// An old key set to an operator over the base's value (a sensitivity's
// {times: 1.1}) is written as the item's own value with the operator
// applied, never as an operator inside the item (which the loader refuses);
// where the base's value cannot take it, the file is refused in words.
func TestOperatorOnOldKey(t *testing.T) {
	got, err := convertOne(t, map[string]string{"base.yaml": oldBase, "sens/s.yaml": `format_version: 2
extends: ../base.yaml
expenses:
  per_policy_annual: {times: 1.1}
  pct_of_premium: {times: 2}
commissions:
  trail_pct_of_premium_by_policy_year: {times: 1.5}
`}, "sens/s.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"    - name: Maintenance per policy\n      counts_as: maintenance\n      charged_on: per_policy\n      rate: 11\n      inflation: 0.02\n",
		"      charged_on: premium\n      rate: [{plan: A, value: 0.04}, {value: 0.06}]\n",
		"    - name: First-year commission\n      charged_on: premium\n      rate: 0.5\n",
		"      rate_by_policy_year: [0.07500000000000001, 0.03]\n      from_policy_year: 2\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("converted file lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "times") {
		t.Errorf("an operator is left in the converted file:\n%s", got)
	}

	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"base does not set it": {map[string]string{"base.yaml": oldBase, "s.yaml": "format_version: 2\nextends: base.yaml\nexpenses:\n  pct_of_av: {times: 1.1}\n"},
			"expenses.pct_of_av {times: 1.1} is an operator over the base's value, and the base does not set it; an operator can't change one item of a list, so this file is not converted: restate the list in it by hand"},
		"a table in another folder": {map[string]string{"base/b.yaml": strings.Replace(oldBase, "per_policy_annual: 10", "per_policy_annual: {from_table: t.csv}", 1),
			"s.yaml": "format_version: 2\nextends: base/b.yaml\nexpenses:\n  per_policy_annual: {times: 1.1}\n"},
			"the base's value names a file in another folder"},
	} {
		if _, err := convertOne(t, c.files, "s.yaml"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}
