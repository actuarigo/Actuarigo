package assets

import (
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// SN1b §2.4: a stress merges over every class of a portfolio, and a key
// only some class types take is left alone on the classes that do not take
// it: a mortgage loan's prepayment rate on a portfolio that also holds
// bonds reaches the loans, and the bonds load as they do without it.
// Before SN1b the bond class took the key too, and its holdings were
// refused (prepayment.cpr applies to mortgage holdings) or the operator
// had nothing to apply to.
func TestStressLeavesClassAlone(t *testing.T) {
	d := newPoolDir(t)
	port := d.write("p.yaml", portfolioWide)
	bonds := d.write("bonds.yaml", "investment_expense: 0.001\n")
	loans := d.write("loans.yaml", "investment_expense: 0.001\nprepayment: {cpr: 0.02}\n")
	load := func(layer string, typed bool) (*Config, error) {
		k := []ClassSpec{
			{Name: "Bonds", Holdings: d.holdings("b", RecordBondHoldings, bondHead+bondA), Assumptions: bonds},
			{Name: "Loans", Holdings: d.holdings("m", RecordMortgageHoldings, mortgageHead+cmLoan("M1", 1e6, "CM1", 60)), Assumptions: loans},
		}
		if typed {
			k[0].Type, k[1].Type = ClassBonds, ClassCML
		}
		p := PortfolioSpec{Name: "p", Assumptions: port, Classes: k}
		if layer != "" {
			p.Layers = []yamlx.Layer{{Path: d.write("layer.yaml", layer)}}
		}
		return LoadPool(d.spec(p), LoadOptions{InterestRates: tradingRates(t)})
	}
	for name, c := range map[string]struct {
		layer string
		cpr   float64
	}{
		"value":              {"prepayment: {cpr: 0.05}\n", 0.05},
		"operator":           {"prepayment: {cpr: {times: 1.5}}\n", 0.03},
		"calls on the loans": {"calls: {threshold: 0.02}\n", 0.02},
	} {
		for _, typed := range []bool{true, false} { // the type given, or read from the format
			cfg, err := load(c.layer, typed)
			if err != nil {
				t.Fatalf("%s (typed %v): %v", name, typed, err)
			}
			for _, b := range cfg.Bonds {
				switch {
				case b.Mortgage != nil && (len(b.Mortgage.CPR) != 1 || !near(b.Mortgage.CPR[0], c.cpr, 1e-15)):
					t.Errorf("%s: %s CPR %v, want %v", name, b.ID, b.Mortgage.CPR, c.cpr)
				case b.Mortgage == nil && b.call != nil:
					t.Errorf("%s: bond %s has a call", name, b.ID)
				}
			}
		}
	}
	// CheckLayers (the GUI's check) leaves the bonds alone too.
	p := PortfolioSpec{Name: "p", Assumptions: port, Layers: nil, Classes: []ClassSpec{
		{Name: "Bonds", Type: ClassBonds, Assumptions: bonds}, {Name: "Loans", Type: ClassCML, Assumptions: loans}}}
	if err := CheckLayers(p, []yamlx.Layer{{Path: d.write("value.yaml", "prepayment: {cpr: 0.05}\n")}}); err != nil {
		t.Errorf("CheckLayers: %v", err)
	}
}

// Which keys a type takes, and a key no class of the portfolios takes.
func TestClassTakes(t *testing.T) {
	for _, c := range []struct {
		typ, key string
		want     bool
	}{
		{ClassBonds, "prepayment.cpr", false}, {ClassCML, "prepayment.cpr", true}, {ClassBonds, "calls.threshold", true},
		{ClassCML, "calls", false}, {ClassStructured, "extension.trigger", true}, {ClassCLO, "extension.share", false},
		{ClassExternal, "require_scenario_cashflows", true}, {ClassBonds, "require_scenario_cashflows", false},
		{ClassExternal, "defaults.rate", true}, {ClassCLO, "investment_expense", true}, {"", "prepayment.cpr", true},
	} {
		if got := ClassTakes(c.typ, c.key); got != c.want {
			t.Errorf("ClassTakes(%q, %q) = %v", c.typ, c.key, got)
		}
	}
	doc, _, err := yamlx.ParseFile(newPoolDir(t).write("l.yaml", "investment_expense: {times: 2}\nprepayment: {cpr: 0.05}\ncalls: {threshold: 0.02}\nratings: {scheme: letters}\n"))
	if err != nil {
		t.Fatal(err)
	}
	ps := []PortfolioSpec{{Name: "p", Classes: []ClassSpec{{Name: "Bonds", Type: ClassBonds}, {Name: "BA", Type: ClassScheduleBA},
		{Name: "Legacy", Holdings: FileRef{Layout: BuiltinLegacyHoldings}}}}}
	if got := TakenByNone(ps, doc); !slices.Equal(got, []string{"prepayment"}) { // a legacy file's bonds and external rows take no prepayment
		t.Errorf("TakenByNone %v", got)
	}
	if got := NotTaken([]string{ClassCML}, doc); !slices.Equal(got, []string{"calls"}) {
		t.Errorf("NotTaken %v", got)
	}
	if got := strings.Join(TakenByNone(append(ps, PortfolioSpec{Classes: []ClassSpec{{Type: ClassCML}}}), doc), ","); got != "" {
		t.Errorf("a loan class in another portfolio takes prepayment: %v", got)
	}
}
