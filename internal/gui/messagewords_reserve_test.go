package gui

import (
	"errors"
	"strings"
	"testing"
)

// The engine's refusals of a product's reserve keys reach the page in the
// Valuation settings rows' words (PJ2b): no key and no method value named.
func TestReserveMessagesInLabels(t *testing.T) {
	for _, raw := range []string{
		"term: reserve_method account_value is for products fda, fia, ul, iswl and iul, which have an account value; product term has none",
		"spia: reserve_method cash_value needs cash values, which product spia does not have",
		"wl: reserve_method cash_value needs cash values: give the line a nonforfeiture basis or its assumptions a cash_values block",
		"fda: reserve_method cash_value takes no reserve_anchor",
		"line fda: its reserve is scaled to the ledger (reserve_anchor: ledger), but the line has no ledger: give it one in the projection YAML (ledger:)",
		"fda: statutory_basis: the file us_stat/no_such.yaml cannot be found",
		"reinsurance.yaml: treaty t: modco cedes a share of the gross reserve, but the line holds no reserves; give the product a reserve method (reserve_method)",
	} {
		got := uiMessage(errors.New(raw)).Text
		for _, key := range []string{"reserve_method", "reserve_anchor", "statutory_basis", "account_value", "cash_value", "cash_values"} {
			if strings.Contains(got, key) {
				t.Errorf("%q names %s: %q", raw, key, got)
			}
		}
	}
}
