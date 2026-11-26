package gui

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// Every key an in-force field is read under (projection.FieldKeys) is owned
// by a registry feature, which lists the field: no field is narrowed by a
// key the GUI cannot switch.
func TestFeatureRegistryCoversFeatureFields(t *testing.T) {
	seen := 0
	for _, c := range projection.InforceCatalogue().Fields {
		for _, k := range projection.FieldKeys(c.Name) {
			seen++
			name := featureOf(k)
			if name == "" {
				t.Errorf("%s: read under %s, which no registry feature owns", c.Name, k)
				continue
			}
			i := slices.IndexFunc(features, func(f feature) bool { return f.Name == name })
			if !slices.Contains(features[i].Fields, c.Name) {
				t.Errorf("%s: read under %s, but feature %s's fields are %v", c.Name, k, name, features[i].Fields)
			}
		}
	}
	if seen == 0 {
		t.Fatal("no in-force field is read under a key")
	}
}

// The wizard's fields carry the features they are read under.
func TestWizardFieldFeatures(t *testing.T) {
	want := map[string][]string{
		"glwb_benefit_base": {"glwb"},
		"sg_status":         {"secondary_guarantees"},
		"loan_balance":      {"policy_loans"},
		"plt_to_age":        {"post_level_term"},
		"account_value":     nil,
		"face_growth":       nil,
	}
	got := map[string][]string{}
	for _, f := range wizardFields(projection.InforceCatalogue()) {
		got[f.Name] = f.Features
	}
	for name, w := range want {
		g, ok := got[name]
		if !ok {
			t.Errorf("%s: not in the wizard's fields", name)
		} else if !slices.Equal(g, w) {
			t.Errorf("%s: features %v, want %v", name, g, w)
		}
	}
}
