package gui

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// shareWord is the one formatter for a share or a rate in a read-back: the
// percentage the page shows, never the decimal the user typed (UI02_3f).
func TestShareWord(t *testing.T) {
	for x, want := range map[float64]string{
		0: "0%", 0.1: "10%", 1: "100%", 0.45: "45%", 0.475: "47.5%", 0.0125: "1.25%", 0.00125: "0.125%",
		0.875: "87.5%", 1.2000000000000002: "120%", -0.01: "−1%", 0.0000001: "0%", -0.0000001: "0%", 0.07: "7%", 0.0095: "0.95%",
	} {
		if got := shareWord(x); got != want {
			t.Errorf("shareWord(%v) = %q, want %q", x, got, want)
		}
	}
}

// No surrender charge: the words say what a surrender pays, with nothing
// about a free amount of a charge that does not exist.
func TestSurrenderWordsWithNoCharge(t *testing.T) {
	for _, c := range []string{fdaContract, fiaContract} {
		v := surrenderValues(c, false)
		v[c+"surrender_charge_by_policy_year"] = rules([]any{})
		v[c+"free_withdrawal"] = rules(0.1)
		v[c+"minimum_cash_value.premium_pct"] = rules(0.0)
		d, err := describeValue(describeRequest{Product: "fda", Key: c + "surrender_charge_by_policy_year", Value: v})
		if err != nil || len(d.Errors) > 0 || d.Text != "A surrender pays the account value with no surrender charge." {
			t.Errorf("%s: %q %v %v", c, d.Text, d.Errors, err)
		}
		// With a charge, the free amount is said as a percentage; with none
		// free, nothing is said of it.
		v[c+"surrender_charge_by_policy_year"] = rules([]any{0.05, 0.05, 0.05})
		d, _ = describeValue(describeRequest{Product: "fda", Key: c + "surrender_charge_by_policy_year", Value: v})
		if want := "A surrender pays the account value less a charge of 5% in policy years 1 to 3, then none, with 10% of the account value free of the charge."; d.Text != want {
			t.Errorf("%s charged: %q, want %q", c, d.Text, want)
		}
		v[c+"free_withdrawal"] = rules(0.0)
		d, _ = describeValue(describeRequest{Product: "fda", Key: c + "surrender_charge_by_policy_year", Value: v})
		if want := "A surrender pays the account value less a charge of 5% in policy years 1 to 3, then none."; d.Text != want {
			t.Errorf("%s charged, none free: %q, want %q", c, d.Text, want)
		}
	}
}

// A page's read-back never repeats its summary rows (UI02_3f): the
// deferred annuities', UL's, IUL's and ISWL's Product features are rows
// with summaries and no read-back of their own.
func TestFeaturesPagesHaveNoRepeatingReadBack(t *testing.T) {
	for _, p := range []string{projection.ProductFDA, projection.ProductFIA, projection.ProductUL, projection.ProductIUL, projection.ProductISWL} {
		for _, sec := range layoutFor(p).Sections {
			if sec.ID != secFeatures {
				continue
			}
			for _, b := range sec.Blocks {
				if b.Sub != "" {
					continue
				}
				for _, it := range b.Items {
					if it.Kind == itemReadBack {
						t.Errorf("%s: Product features has a read-back (%s) beside its summary rows", p, it.Key)
					}
				}
			}
		}
		for k := range describers {
			if strings.HasPrefix(k, "features:") && (strings.Contains(k, "contract.") || strings.Contains(k, "universal_life") || strings.Contains(k, "interest_sensitive")) {
				t.Errorf("%s: a describer for the removed page read-back %s", p, k)
			}
		}
	}
}

// A rule's condition is in words: an in-force attribute's name has no
// underscores (preneed's limited death benefit, per rule).
func TestWhenWordsUseLabels(t *testing.T) {
	cond, err := emitWhen(map[string]any{"graded_schedule": "0.10/0.30", "rop_flag": "N"})
	if err != nil {
		t.Fatal(err)
	}
	got := whenWords(cond)
	if strings.Contains(got, "_") || !strings.Contains(got, "graded schedule") || !strings.Contains(got, "rop flag") {
		t.Errorf("whenWords = %q", got)
	}
}
