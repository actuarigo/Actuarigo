//go:build e2e

package e2e

import (
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// Average so far, Average start level and Months averaged (ACT-204, K46):
// only the sources the format takes; an entry may be blank (a strategy
// not measured by monthly average).
func TestAverageSoFarSources(t *testing.T) {
	e := newEnv(t)
	const page = "/product/fia/features"
	format := filepath.Join(e.td, "inforce", "actuarigo_fia.yaml")
	for _, key := range []string{"strategy_average_sum", "strategy_average_start", "strategy_average_months"} {
		e.listSources(page, key)
	}
	e.listValue(page, "strategy_average_sum", format, "0.05|x", "0.05|", "0.05|")
	l, err := projection.LoadInforceLayout(format)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range l.Mappings() {
		if m.Field == "strategy_average_sum" && (m.Constant == nil || *m.Constant != "0.05|") {
			t.Errorf("the format reads %+v", m)
		}
	}
	e.noErrors("average so far")
}
