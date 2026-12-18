//go:build audit

package assets

import "testing"

// --- kind none with a cash cap ----------------------------------------------

func TestAuditNoneWithMaximumPct(t *testing.T) {
	c, err := loadTrading("cash: {rate: 0.02, maximum_pct: 0.02}\nstrategy: {kind: none}\n")
	if err != nil {
		t.Logf("refused: %v", err)
		return
	}
	liab := make([]float64, 24)
	for k := range liab {
		liab[k] = 50000
	}
	r := runStrategy(t, c, 24, 2e6, liab)
	bad := 0
	for k := 0; k < r.Len(); k++ {
		limit := 0.02 * totalBefore(r, k)
		if r.Cash[k] > limit*(1+1e-9) {
			if bad < 3 || k == r.Len()-1 {
				t.Logf("month %d: cash %.2f above the cap %.2f", k+1, r.Cash[k], limit)
			}
			bad++
		}
	}
	if bad > 0 {
		t.Errorf("kind none with cash.maximum_pct 0.02 loads with no error or warning; cash above the cap in %d of %d months", bad, r.Len())
	}
}
