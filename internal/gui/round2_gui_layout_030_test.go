//go:build audit

package gui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

func auditFW03() *layoutState {
	st := &layoutState{Name: "fw", File: fileState{Type: "fixed_width"}, Fields: map[string]*specState{}, Attributes: map[string]*specState{}}
	sp := func(s, l int) *specState { return &specState{Start: ptr(s), Length: ptr(l)} }
	st.Fields["id"] = sp(1, 4)
	st.Fields["sex"] = sp(5, 1)
	st.Fields["issue_age"] = sp(6, 2)
	st.Fields["issue_date"] = sp(8, 10)
	st.Fields["face"] = sp(28, 7)
	for k, v := range map[string]string{"policy_count": "1", "premium_mode": "single", "pay_years": "1", "modal_premium": "5000"} {
		v := v
		st.Fields[k] = &specState{Value: &v}
	}
	st.Attributes["state"] = sp(35, 2)
	return st
}

// gui-layout-03: a rate_per_1000 line's layout need not map modal_premium
// (projection basisGives); the wizard, which never sees the line's basis,
// refuses it at step 3 and at save.
func TestAuditWizardRatedPremiumNeeded(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "term.csv")
	data := "id,sex,issue_age,issue_date,face,premium_mode,pay_years,coverage_years\n" +
		"T1,M,30,2018-03-01,250000,annual,10,10\n"
	if err := os.WriteFile(sample, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	yes := true
	st := &layoutState{Name: "rated", File: fileState{Type: "delimited", Delimiter: ",", Header: &yes}, Fields: map[string]*specState{}, Attributes: map[string]*specState{}}
	for _, k := range []string{"id", "sex", "issue_age", "issue_date", "face", "premium_mode", "pay_years", "coverage_years"} {
		k := k
		st.Fields[k] = &specState{Column: &k}
	}
	one := "1"
	st.Fields["policy_count"] = &specState{Value: &one}
	raw := renderLayout(st, sample, nil, time.Now())
	out := previewLayout(disk, projection.InforceCatalog(), raw, sample, projection.ProductTerm, st)
	for _, e := range out.Errors {
		t.Logf("wizard error (step %d, %s): %s", e.Step, e.Field, e.Message)
	}
	path := filepath.Join(dir, "rated.yaml")
	_, err := layoutBytes(disk, saveLayoutReq{Path: path, Sample: sample, Product: projection.ProductTerm, Layout: st}, time.Now())
	t.Logf("layoutBytes: %v", err)
	if err != nil || len(out.Errors) > 0 || out.Accepted != 1 {
		t.Errorf("the wizard did not accept and save the rated layout (%d errors, accepted %d, save %v)", len(out.Errors), out.Accepted, err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("layout file for the engine run: %s", path)
}

// gui-layout-03, SPIA: premiums_paid stands in for modal_premium in the
// engine (productPaidStandsIn), but the wizard's fields say a SPIA needs
// modal_premium (layoutwizard.js's mappedOk then holds steps 4-6 shut).
func TestAuditWizardSPIAStandIn(t *testing.T) {
	for _, f := range wizardFields(projection.InforceCatalog()) {
		if f.Name == "modal_premium" {
			t.Logf("wizard: modal_premium needed for %v", f.Needed)
			if slices.Contains(f.Needed, projection.ProductSPIA) {
				t.Errorf("wizard blocks SPIA without modal premium")
			}
		}
	}
	l, err := projection.ParseInforceLayout([]byte(`name: spia
file: {type: delimited, delimiter: ",", header: true}
fields:
  id: {column: id}
  sex: {column: sex}
  issue_age: {column: issue_age}
  issue_date: {column: issue_date}
  premium_mode: {value: single}
  pay_years: {value: 1}
  premiums_paid: {column: premiums_paid}
  annuity_form: {column: annuity_form}
  annuity_payment: {column: annuity_payment}
  policy_count: {value: 1}
`), "spia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := l.CheckProduct(projection.ProductSPIA); err != nil {
		t.Fatal(err)
	}
	if miss := l.MissingNeeds(projection.ProductSPIA, nil); len(miss) > 0 {
		t.Fatal(miss)
	}
}
