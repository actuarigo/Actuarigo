package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ACT-51: a file that extends another and removes the base's account value
// block (account_value: null) is written whole with that block once: two
// would not load.
func TestEmitOverridesRemovedBlock(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "deferred.yaml")
	os.WriteFile(base, []byte(`basis_name: deferred
account_value:
  premium_type: single
  contract:
    policy_fee: 0
    free_withdrawal: 0.1
`), 0o644)
	child := filepath.Join(dir, "indexed.yaml")
	raw := []byte(`# Made up.
extends: deferred.yaml
basis_name: indexed
account_value: null
fixed_indexed_annuity:
  premium_type: single
  hedge:
    cash_flows: true
    term_in_progress_payoff: true
  contract:
    annuitization_purchase: {rate: 0.015, current_rates_if_better: true}
`)
	os.WriteFile(child, raw, 0o644)
	ov, err := readOverrides(child, raw, "fia")
	if err != nil {
		t.Fatal(err)
	}
	out, err := emitOverrides(ov.values, setOf(ov.overrides), ov.operators, ov.extendsPath, dir)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(out), "\naccount_value:"); n != 1 {
		t.Errorf("account_value written %d times:\n%s", n, out)
	}
	if _, err := yamlx.ParseText(out, child); err != nil {
		t.Errorf("the file written does not load: %v\n%s", err, out)
	}
}
