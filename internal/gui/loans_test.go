package gui

import (
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// The Loans page (UI01_4d) on each product with loans: Rates (the loan
// rate's widget first, the collateral's rate only where there is a
// collateral account, collateral_from only on IUL), Behavior (the
// overloan lapse, survival benefits only on endowments), the read-back
// with its statements extra and the file-only and single-value keys; the
// single-value keys never drawn.
func TestPolicyLoansBlock(t *testing.T) {
	for _, p := range []string{projection.ProductWholeLife, projection.ProductPreneed, projection.ProductEndowment, projection.ProductUL, projection.ProductIUL, projection.ProductISWL} {
		blocks := policyLoansBlocks(p)
		var heads, keys []string
		var rb layoutItem
		var items []layoutItem
		for _, b := range blocks {
			heads = append(heads, b.Heading)
			for _, it := range b.Items {
				items = append(items, append([]layoutItem{it}, it.Items...)...)
			}
		}
		for _, it := range items {
			switch it.Kind {
			case itemReadBack:
				rb = it
			case itemField:
				keys = append(keys, it.Key)
			}
		}
		if !slices.Equal(heads, []string{"Rates", "Behavior", "Read-back"}) {
			t.Errorf("%s: groups %v", p, heads)
		}
		if keys[0] != loanChargedKey || !items[1].Rows || items[1].Widget != "" && items[1].Widget != widgetPolicyLoans {
			t.Errorf("%s: first item %+v, want the loan rate's rows", p, items[1])
		}
		av := p == projection.ProductUL || p == projection.ProductIUL || p == projection.ProductISWL
		want := map[string]bool{loanCreditedKey: av, loanFromKey: p == projection.ProductIUL, loanRepayKey: p == projection.ProductEndowment, loanOverloanKey: true,
			loanUtilisationKey: false, loansKey + ".max_loan_pct_of_available": false, loansKey + ".charged_rate_by_policy_year": false}
		for _, k := range loanSingleValue {
			want[k] = false
		}
		for k, want := range want {
			if slices.Contains(keys, k) != want {
				t.Errorf("%s: %s drawn %v, want %v", p, k, !want, want)
			}
		}
		if rb.Key != loanChargedKey || rb.Extra != widgetPolicyLoans || !slices.Contains(rb.Also, loanTypeKey) || !slices.Contains(rb.Also, loansKey+".interest") || !slices.Contains(rb.Fields, loanOverloanKey) {
			t.Errorf("%s: read-back %+v", p, rb)
		}
	}
}

// The block's words, read through the loader, with the page's context.
func TestDescribePolicyLoans(t *testing.T) {
	words := func(product string, values map[string]any) described {
		t.Helper()
		return describePolicyLoans(assumptionField{}, product, values, loanChargedKey)
	}
	d := words(projection.ProductUL, map[string]any{loanChargedKey: flatRule(0.06), loanCreditedKey: flatRule(0.04), loanOverloanKey: true,
		loanCtxPolicies: 640.0, loanCtxWithRate: 640.0, loanCtxRateColumn: "LOANRATE", loanCtxStatements: "liability_offset"})
	const want = "640 policies keep their loans, growing at each policy's own loan rate from the in-force file and never repaid. The collateral earns 4% per year. A policy lapses when its loan reaches its cash value. In the statements, loans reduce the reserves."
	if d.Text != want || len(d.Errors) != 0 {
		t.Errorf("from the file: %q %v,\nwant %q", d.Text, d.Errors, want)
	}
	d = words(projection.ProductWholeLife, map[string]any{loanChargedKey: flatRule(0.06), loanOverloanKey: false, loanCtxStatements: "asset"})
	if !strings.HasPrefix(d.Text, "Each policy keeps its loan at the valuation date, growing at 6% per year and never repaid.") ||
		!strings.Contains(d.Text, "stays in force") || !strings.Contains(d.Text, "loans are an asset") {
		t.Errorf("one rate: %q", d.Text)
	}
	// Some loans with no rate in the file: the one rate, or the run stops.
	d = words(projection.ProductWholeLife, map[string]any{loanChargedKey: flatRule(0.05), loanCtxPolicies: 10.0, loanCtxWithRate: 7.0, loanCtxRateColumn: "LOANRATE"})
	if !strings.Contains(d.Text, "(5% per year where a policy has none)") {
		t.Errorf("missing rates, one rate: %q", d.Text)
	}
	d = words(projection.ProductWholeLife, map[string]any{loanCtxPolicies: 10.0, loanCtxWithRate: 7.0, loanCtxRateColumn: "LOANRATE"})
	if !strings.Contains(d.Text, "3 policies have a loan and no rate: the run stops and lists them.") {
		t.Errorf("missing rates, stop: %q %v", d.Text, d.Errors)
	}
	d = words(projection.ProductEndowment, map[string]any{loanChargedKey: flatRule(0.07), loanRepayKey: false})
	if !strings.Contains(d.Text, "Survival benefits are paid in full") {
		t.Errorf("endowment: %q", d.Text)
	}
	d = words(projection.ProductIUL, map[string]any{loanChargedKey: flatRule(map[string]any{"tenor": "5y", "spread": 0.02}), loanCreditedKey: flatRule(0.04), loanFromKey: "pro_rata"})
	if !strings.Contains(d.Text, "the interest scenario's 5y rate plus 2%") || !strings.Contains(d.Text, "every strategy pro rata") {
		t.Errorf("IUL: %q", d.Text)
	}
	// The loader's errors, on their keys.
	d = words(projection.ProductWholeLife, map[string]any{loanChargedKey: flatRule(-0.01)})
	if d.Text != "" || len(d.Errors) != 1 || d.Errors[0].Key != loanChargedKey {
		t.Errorf("a negative rate: %q %v", d.Text, d.Errors)
	}
}
