package gui

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// The Reinsurance section's views come from the feature table: the life
// view (a ladder) for the products that take YRT, the annuity view (a share
// stack) for the others; a new YRT treaty on an account value product is
// on the death benefit less the account value.
func TestReinsuranceProducts(t *testing.T) {
	got := reinsuranceProducts()
	if len(got) != len(products) {
		t.Fatalf("%d products, want %d", len(got), len(products))
	}
	var life, annuity []string
	for _, p := range products {
		r := got[p.ID]
		if slices.Contains(r.Forms, "yrt") {
			life = append(life, p.ID)
			if !r.TakesRetention {
				t.Errorf("%s takes YRT but no retention", p.ID)
			}
		} else {
			annuity = append(annuity, p.ID)
			if r.NARBasis != "" {
				t.Errorf("%s takes no YRT but has a NAR basis %q", p.ID, r.NARBasis)
			}
		}
	}
	wantLife := []string{projection.ProductTerm, projection.ProductWholeLife, projection.ProductPreneed, projection.ProductEndowment, projection.ProductUL, projection.ProductIUL, projection.ProductISWL}
	wantAnnuity := []string{projection.ProductFDA, projection.ProductFIA, projection.ProductSPIA}
	slices.Sort(life)
	slices.Sort(annuity)
	slices.Sort(wantLife)
	slices.Sort(wantAnnuity)
	if !slices.Equal(life, wantLife) || !slices.Equal(annuity, wantAnnuity) {
		t.Errorf("life view %v, annuity view %v", life, annuity)
	}
	if got[projection.ProductUL].NARBasis != "death_benefit_less_account_value" || got[projection.ProductTerm].NARBasis != "death_benefit" {
		t.Errorf("NAR bases: ul %q, term %q", got[projection.ProductUL].NARBasis, got[projection.ProductTerm].NARBasis)
	}
	if !got[projection.ProductUL].DeathBenefitVaries || got[projection.ProductTerm].DeathBenefitVaries {
		t.Error("the death benefit varies on UL, not on term")
	}
}

// A treaty key shown for some forms only names forms the file takes, and
// every treaty key the drawer draws has its help.
func TestTreatyMetaForms(t *testing.T) {
	sch, _ := schemaFor(docReinsurance)
	var item []assumptionField
	for _, f := range sch.Fields {
		if f.Key == "treaties" {
			item = f.Item
		}
	}
	form := slices.IndexFunc(item, func(f assumptionField) bool { return f.Key == "form" })
	if form < 0 {
		t.Fatal("no form")
	}
	for _, f := range item {
		if f.Legacy {
			continue
		}
		if f.Help == "" {
			t.Errorf("%s has no help", f.Key)
		}
		if f.DependsOn == nil {
			continue
		}
		if f.DependsOn.Key != "form" {
			t.Errorf("%s depends on %s, not the form", f.Key, f.DependsOn.Key)
		}
		for _, v := range f.DependsOn.Values {
			if !slices.Contains(item[form].Options, v) {
				t.Errorf("%s: %q is not a form", f.Key, v)
			}
		}
	}
}
