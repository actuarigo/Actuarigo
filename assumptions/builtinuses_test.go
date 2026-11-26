package assumptions

import (
	"slices"
	"testing"

	"github.com/goccy/go-yaml"
)

// The walk lists the assumptions' rules on the built-in characteristics by
// key, apart from the in-force attributes.
func TestBuiltinUses(t *testing.T) {
	var x struct {
		Scalar   Varying[float64] `yaml:"scalar"`
		Additive Varying[float64] `yaml:"additive"`
		Flat     Varying[float64] `yaml:"flat"`
	}
	src := "scalar: [{uw_class: preferred, sex: male, value: 0.9}, {value: 1}]\nadditive: [{channel: FH, value: 0.001}, {smoker: smoker, value: 0}, {value: 0}]\nflat: 1\n"
	if err := yaml.Unmarshal([]byte(src), &x); err != nil {
		t.Fatal(err)
	}
	a := AttributeUsesOf(&x)
	if got := a.BuiltinNames(); !slices.Equal(got, []string{"sex", "uw_class", "smoker"}) {
		t.Errorf("builtin names %v", got)
	}
	if got := a.BuiltinKeys("uw_class"); !slices.Equal(got, []string{"scalar"}) {
		t.Errorf("uw_class keys %v", got)
	}
	if got := a.BuiltinKeys("smoker"); !slices.Equal(got, []string{"additive"}) {
		t.Errorf("smoker keys %v", got)
	}
	if got := a.Names(); !slices.Equal(got, []string{"channel"}) {
		t.Errorf("attributes %v", got)
	}
}
