//go:build audit

package assumptions

import "testing"

// premium.pct_of is a fixed_pct key ("With 'fixed pct' only"): the loader
// refuses it under rate_per_1000 but accepts and ignores it under
// fixed_amount (the default type).
func TestAuditPctOfWithFixedAmount(t *testing.T) {
	for _, block := range []string{
		"premium:\n  pct_of: account_value\n",
		"premium:\n  type: fixed_amount\n  pct_of: face\n",
	} {
		if _, err := LoadBasis(writeEndowmentBasis(t, block)); err == nil {
			t.Errorf("accepted (pct_of is ignored):\n%s", block)
		}
	}
	// The same key under rate_per_1000 is refused, as it should be.
	if _, err := ReadPremium([]byte("type: rate_per_1000\nrate_table: x.csv\npct_of: face\n")); err == nil {
		t.Errorf("rate_per_1000 with pct_of accepted")
	}
}
