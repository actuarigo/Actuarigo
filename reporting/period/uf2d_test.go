package period

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
)

func TestVM20OptionMarketClose(t *testing.T) {
	run := func(t *testing.T, rates string) (allProductsClose, Model, string) {
		t.Helper()
		return allProductsRun(t, func(t *testing.T, dir string) {
			nameIULIndex(t, dir, true)
			if rates != "" {
				path := filepath.Join(dir, "valuation.yaml")
				write(t, path, readText(t, path)+"    us_stat:\n      vm20:\n        option_pricing: "+rates+"\n")
			}
		})
	}
	npr := func(out allProductsClose) (total float64, count int) {
		for _, r := range out.rows {
			if r["line"] == "iul" {
				total += number(t, r["npr_pre_reinsurance"])
				count++
			}
		}
		return total, count
	}
	floor, floorModel, dir := run(t, "")
	floorReserve, floorCount := npr(floor)
	wantFloor := todaysTotal(t, chapterBasisProjection(t, dir), "iul", vm20Record).OpeningReserve
	if floorCount == 0 || !near(floorReserve, wantFloor) {
		t.Fatalf("floor reserve %.10g on %d records, want %.10g", floorReserve, floorCount, wantFloor)
	}
	if got := strings.Count(strings.Join(floor.info, "\n"), compile.VM20OptionFloorNote); got != 1 {
		t.Fatalf("floor note count = %d in %v", got, floor.info)
	}

	priced, model, _ := run(t, "{risk_free: 0.035, indices: {SP500: {volatility: 0.18, dividend_yield: 0.01}}}")
	got, count := npr(priced)
	want := todaysTotal(t, model.Projection, "iul", vm20Record).OpeningReserve
	if count != floorCount || !near(got, want) || near(got, floorReserve) {
		t.Fatalf("priced reserve %.10g on %d records, want %.10g on %d records, floor %.10g", got, count, want, floorCount, floorReserve)
	}
	if strings.Contains(strings.Join(priced.info, "\n"), compile.VM20OptionFloorNote) {
		t.Errorf("complete option market produced a floor note: %v", priced.info)
	}
	for _, r := range priced.rows {
		if r["line"] != "iul" && floor.vm20[r["policy"]] != priced.vm20[r["policy"]] {
			t.Errorf("other product %s reserve moved", r["policy"])
		}
	}
	legacy := "iul/legacy_reserve_pre"
	if priced.balances[legacy] != floor.balances[legacy] || priced.balances[legacy] != todaysTotal(t, floorModel.Projection, "iul", legacyRecord("iul")).OpeningReserve {
		t.Errorf("legacy reserves: floor close %.10g, priced close %.10g", floor.balances[legacy], priced.balances[legacy])
	}
	t.Logf("%d IUL VM-20 records, blank NPR %.12f, priced NPR %.12f, same-table-and-rate product band %.12f, separate legacy reserve %.12f", count, floorReserve, got, want, priced.balances[legacy])
}
