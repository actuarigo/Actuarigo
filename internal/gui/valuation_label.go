package gui

// A valuation's name as the pages write it (12-09 #33).

import (
	"strings"

	"github.com/actuarigo/actuarigo/regimes"
)

// valuationLabel is a valuation's name as a page writes it: the basis's
// label for a valuation named after its basis, on that basis or on one
// not known yet (period.ValuationLabel's rule: "us_stat" is "US
// statutory"), or whose name reads as that label, _ and - as spaces
// ("bermuda_ebs" on EBS is "Bermuda EBS"); any other name as the user
// wrote it, never re-cased ("audit_ifrs", not "Audit Ifrs"). The engine's
// own lines keep period.ValuationLabel, so no close's files change.
func valuationLabel(name, regime string) string {
	if regime == "" || regime == name {
		if l := regimes.Label(name); l != "" {
			return l
		}
	}
	if l := regimes.Label(regime); l != "" && strings.EqualFold(strings.NewReplacer("_", " ", "-", " ").Replace(name), l) {
		return l
	}
	return name
}
