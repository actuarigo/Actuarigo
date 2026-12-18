package assumptions

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// loadOverride loads base extended by body (the keys body gives replace
// the base's), on the three-scenario interest rate fixture.
func loadOverride(t *testing.T, base, body string) (*Basis, error) {
	t.Helper()
	td, _ := filepath.Abs("../testdata")
	rates, err := scenarios.LoadInterestRates(td + "/interest_scenarios_3.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "assumptions.yaml")
	if err := os.WriteFile(p, []byte("extends: "+filepath.Join(td, base)+"\n"+body), 0o644); err != nil {
		t.Fatal(err)
	}
	return LoadBasisWith(p, LoadOptions{InterestRates: &rates})
}

// IV1e (IV_source_minus_one rows 21 and 22, IV_source_input_abuse C1): a
// flat crediting rate at or below -1 in an FDA, UL or ISWL assumptions
// file is refused at load, naming its key (it was loaded and floored);
// -0.9999 loads as before (D9).
func TestFlatCreditingRateMinusOneRefused(t *testing.T) {
	const flat = "{rate: %s, tenor: null, scalar: null, spread: null}"
	cases := []struct{ base, block, key string }{
		{"liability_assumptions_fda.yaml", "account_value:\n  crediting:\n", "account_value.crediting.stub"},
		{"liability_assumptions_fda.yaml", "account_value:\n  crediting:\n", "account_value.crediting.issue"},
		{"liability_assumptions_fda.yaml", "account_value:\n  crediting:\n", "account_value.crediting.renewal"},
		{"liability_assumptions_ul.yaml", "universal_life:\n  crediting:\n", "universal_life.crediting.stub"},
		{"liability_assumptions_ul.yaml", "universal_life:\n  crediting:\n", "universal_life.crediting.issue"},
		{"liability_assumptions_ul.yaml", "universal_life:\n  crediting:\n", "universal_life.crediting.renewal"},
		{"docs/iswl/assumptions.yaml", "interest_sensitive_whole_life:\n  accumulation_rate:\n", "interest_sensitive_whole_life.accumulation_rate.renewal"},
	}
	for _, c := range cases {
		leaf := c.key[strings.LastIndex(c.key, ".")+1:]
		for _, v := range []string{"-1", "-1.5"} {
			body := c.block + "    " + leaf + ": " + fmt.Sprintf(flat, v) + "\n"
			want := c.key + ": rate = " + v + " must be greater than -1"
			if _, err := loadOverride(t, c.base, body); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s %s = %s: err = %v, want %q", c.base, c.key, v, err, want)
			}
		}
		if _, err := loadOverride(t, c.base, c.block+"    "+leaf+": "+fmt.Sprintf(flat, "-0.9999")+"\n"); err != nil {
			t.Errorf("%s %s = -0.9999: %v", c.base, c.key, err)
		}
	}
}

// The other flat rate sources share the check (RateSource.Validate): an
// MVA market rate and a dynamic lapse market rate given as {rate: x}.
func TestFlatRateSourcesMinusOneRefused(t *testing.T) {
	for _, c := range []struct{ base, body, want string }{
		{"us_stat/fda_mva.yaml", "account_value:\n  contract:\n    market_value_adjustment:\n      market_rate: {rate: -1}\n",
			"account_value.contract.market_value_adjustment.market_rate: rate = -1 must be greater than -1"},
		{"fia_flex.yaml", "lapse:\n  dynamic:\n    market_rate: {rate: -1.5, tenor: null, scalar: null, spread: null}\n",
			"lapse.dynamic: dynamic_lapse.market_rate: rate = -1.5 must be greater than -1"}, // the loader names the block twice (wx.go, flagged)
	} {
		if _, err := loadOverride(t, c.base, c.body); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.body, err, c.want)
		}
	}
}
