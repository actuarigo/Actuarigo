package projection

import (
	"slices"
	"testing"
)

// Every in-force field has a product page section (SPEC_I2), and the
// catalogue gives it.
func TestEveryFieldHasASection(t *testing.T) {
	for _, f := range Catalogue() {
		if f.Section != sectionDetails && f.Section != sectionValues {
			t.Errorf("%s: section %q, want %q or %q", f.Name, f.Section, sectionDetails, sectionValues)
		}
		if FieldSection(f.Name) != f.Section {
			t.Errorf("%s: FieldSection %q, catalogue %q", f.Name, FieldSection(f.Name), f.Section)
		}
	}
	if FieldSection("no_such_field") != "" {
		t.Error("an unknown field has a section")
	}
}

// A field an assumption value fixes is one the product reads and has a
// default for, under a key the product takes; and the engine refuses a
// record setting it otherwise (checkPremiumType).
func TestFieldsFixedBy(t *testing.T) {
	for _, p := range ProductTypes {
		for _, fx := range FieldsFixedBy(p) {
			if !TakesKey(p, fx.Key) || fx.Unless == "" || fx.Why == "" {
				t.Errorf("%s: %+v", p, fx)
			}
			for _, f := range fx.Fields {
				if _, ok := FieldDefault(p, f); !ok || !TakesLayoutField(p, f) {
					t.Errorf("%s: %s fixed by %s has no default or is not read", p, f, fx.Key)
				}
			}
		}
	}
	if got := FieldsFixedBy(ProductFIA); len(got) != 1 || !slices.Equal(got[0].Fields, []string{"premium_mode", "pay_years"}) {
		t.Errorf("FIA: %+v", got)
	}
	if FieldsFixedBy(ProductUL) != nil {
		t.Error("UL fixes fields")
	}
	mp := ModelPoint{ID: "P1", PremiumMode: Annual, PayYears: 10}
	if err := checkPremiumType(mp, "", "fixed_indexed_annuity"); err == nil {
		t.Error("a single premium FIA record paying annually is accepted")
	}
}
