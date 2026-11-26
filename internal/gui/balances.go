package gui

// The product page's Current balances section (CB1): each policy's values
// at the valuation date, in one place on every product, as the asset class
// page's Current balances (assethomes.go, asecBalances). It holds four
// in-force fields, each on the products that read it
// (projection.OffersField): the policies per record, the face amount, the
// account value and the premiums paid to date. Each has no other row on
// the page (TestBalancesSection). Its read-back, the records' totals, is
// drawn by the page from the in-force summary (web/pages/policies.js,
// link.balancesFoot), as the Policies section's own groups are.

import "github.com/actuarigo/actuarigo/projection"

// balanceFields are the section's fields, in the page's order: the
// count, the cover, the fund, then what has been paid.
var balanceFields = []struct{ Key, Label, Unit string }{
	{"policy_count", "Policies per record", "policies"},
	{"face", "Face amount", "$"},
	{"account_value", "Account value", "$"},
	{premiumsPaidField, "Premiums paid to date", "$"},
}

// faceHelp is the face amount's line on the page: the base sum assured,
// with what a product adds to it beside it.
func faceHelp(product string) string {
	const base = "The base sum assured per policy at the valuation date."
	switch product {
	case projection.ProductISWL:
		return base + " The increased sum assured bought with excess interest is its own field, on Product features, and is paid on top."
	case projection.ProductUL, projection.ProductIUL:
		return base + " The death benefit option on Product features says whether the death benefit is the face or the face plus the account value."
	}
	return base
}

// balancesSection is a product's Current balances, or ok false for a
// product that reads none of its fields (no product today) and for the
// page of no product (a file opened on its own: no in-force file).
func balancesSection(product string) (layoutSection, bool) {
	if product == "" {
		return layoutSection{}, false
	}
	var items []layoutItem
	for _, f := range balanceFields {
		if !projection.OffersField(product, f.Key) {
			continue
		}
		it := inforceSource(f.Key, f.Label, f.Unit)
		switch {
		case f.Key == "face":
			it = it.help(faceHelp(product))
		case f.Key == "account_value" && (product == projection.ProductFIA || product == projection.ProductIUL):
			it = it.help("Blank: the sum of the strategy values on Index strategies.")
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		return layoutSection{}, false
	}
	return section(secBalances, layoutBlock{Heading: "Current balances", Items: items}), true
}
