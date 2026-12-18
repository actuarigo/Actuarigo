package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

// A valuation reading no holdings (StructureSelection.NoAssets) loads none
// for the structure checks: its own pool's holdings, which do not load,
// never stop it. A run reading them stops as before.
func TestNoAssetsStructureLoadsNoHoldings(t *testing.T) {
	broken := strings.Replace(tr07Holdings, "120000,120000,121000", "lots,120000,121000", 1)
	set, tr, _ := dealPortfolioFixture(t, broken)
	own := &assets.PoolSpec{Source: "p", ValuationDate: set.ValuationDate,
		Portfolios: []assets.PortfolioSpec{portfolioSpec(set.Portfolios[1])}}
	sh := &shared{settings: *set, treaties: tr, pool: own}
	if err := sh.deriveStructure(false); err == nil || !strings.Contains(err.Error(), "structure: the holdings do not load") {
		t.Fatalf("reading holdings, the run's own broken pool: %v", err)
	}
	sh = &shared{settings: *set, treaties: tr, pool: own, noAssets: true}
	if err := sh.deriveStructure(false); err != nil {
		t.Fatalf("reading no holdings, stopped by them: %v", err)
	}
	if hasFinding(sh.structureFindings, FindingWarn, "does not load") || hasFinding(sh.structureFindings, FindingOK, "every holding is in exactly one segment") {
		t.Errorf("holdings were loaded for a valuation reading none: %+v", sh.structureFindings)
	}
	if sh.structure == nil || len(sh.structure.Blocks) == 0 {
		t.Errorf("the structure was not derived: %+v", sh.structure)
	}
}

// NoAssets is ignored when the run's statements earn income on the asset
// portfolio (its lines may read the pool), or when they do not load.
func TestReadsNoAssets(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	nier := write("nier.yaml", "investment_income: nier\nnier: 0.04\ninitial_surplus: 0\n")
	pool := write("pool.yaml", "investment_income: asset_portfolio\ninitial_surplus: 0\n")
	bad := write("bad.yaml", "investment_income: nier\nunknown_key: 1\n")
	none := &StructureSelection{NoAssets: true}
	for _, c := range []struct {
		name string
		o    Options
		want bool
	}{
		{"no selection", Options{Financials: "none"}, false},
		{"own lines only", Options{Financials: "none", Select: &StructureSelection{Own: true, Entities: "a"}}, false},
		{"no financials", Options{Financials: "none", Select: none}, true},
		{"fixed earned rate", Options{Financials: nier, Select: none}, true},
		{"asset portfolio income", Options{Financials: pool, Select: none}, false},
		{"financials that do not load", Options{Financials: bad, Select: none}, false},
	} {
		if got := readsNoAssets(c.o); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
