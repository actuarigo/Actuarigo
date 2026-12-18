package gui

import "testing"

func TestAuditDuplicateBuiltinLayout(t *testing.T) {
	proj := `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - {name: a, product: fda, inforce: a.csv, inforce_layout: inforce/used.yaml, assumptions: a.yaml, reinsurance: treaty.yaml, new_business: plan.yaml}
  - {name: b, product: spia, inforce: b.csv, inforce_layout: inforce/used.yaml, assumptions: b.yaml, reinsurance: treaty.yaml}
  - {name: c, product: term, inforce: c.csv, inforce_layout: "builtin:standard", assumptions: c.yaml}
`
	s, _ := removeModel(t, map[string]string{"projection.yaml": proj})
	r := changeProd(t, s, productsReq{Action: "duplicate", From: "c", Name: "d", How: "copy"})
	if r["ok"] != true {
		t.Errorf("duplicate of a line on builtin:standard refused: %v", r["errors"])
	}
}
