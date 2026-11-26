package yamlx

import "testing"

func TestDeclaredValueUsesFieldContract(t *testing.T) {
	type input struct {
		Scale  *float64 `yaml:"scale" blank:"1" blankclass:"multiplicative"`
		Spread *float64 `yaml:"spread" blank:"0" blankclass:"additive"`
		Rate   *float64 `yaml:"rate" blank:"guarantee, then scenario, then 0" blankclass:"rate"`
	}
	f := input{}
	if got := DeclaredValue(f, "Scale", f.Scale); got != 1 {
		t.Fatalf("blank scale %v", got)
	}
	if got := DeclaredValue(f, "Spread", f.Spread); got != 0 {
		t.Fatalf("blank spread %v", got)
	}
	if got := DeclaredValue(f, "Rate", f.Rate, 0.04); got != 0.04 {
		t.Fatalf("lost guarantee fallback: %v", got)
	}
	zero := 0.0
	f.Scale = &zero
	if got := DeclaredValue(f, "Scale", f.Scale); got != 0 {
		t.Fatalf("explicit zero %v", got)
	}
}
