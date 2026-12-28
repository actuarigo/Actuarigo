package runner

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/projection"
)

// A collar solve's PV of benefits on its discount path (US3b; VM-20
// 6.A.2.a.iii's c): the block's lines' death benefits, surrenders, annuity
// and annuitization benefits, rider claims and cash dividends less what is
// ceded, typed a second time from each line's total aggregate, month t at
// the collar's factor to the end of month t (a fixed curve discount here,
// so the path is known: D(t+1)).
func TestBlockPVBenefits(t *testing.T) {
	dir := earnedModel(t, nil)
	sh, results := projectedLines(t, earnedOptions(dir, filepath.Join(t.TempDir(), "out")))
	block := sh.settings.Structure.Blocks[0]
	block.Strategy = "starter_fixed"
	months := sh.settings.RunConfig().HorizonMonths
	factors := make([]float64, months+2)
	for m := range factors {
		factors[m] = math.Pow(1.004, -float64(m))
	}
	col := &assets.Collar{Width: 0.02, Statistic: assets.Statistic{Kind: assets.StatisticNone}, Basis: assets.ValueMarket,
		Discount: assets.Discount{Kind: assets.DiscountCurve, Curve: "made up", Factors: factors}, KeepResults: true}
	o := earnedOptions(dir, filepath.Join(t.TempDir(), "out"))
	res, err := solveBlock(context.Background(), o, sh, &block, blockSolve{Scenarios: []int{1}, Target: col}, []map[string]*lineResult{results}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled {
		t.Fatalf("not settled: %s", res.Reason)
	}
	got, gross, err := blockPVBenefits([]blockPart{{block: &block, results: []map[string]*lineResult{results}}}, col, res)
	if err != nil {
		t.Fatal(err)
	}
	want, wantGross := 0.0, 0.0
	for _, name := range block.Lines {
		a := results[name].res.Groups[projection.TotalGroup]
		for m := range a.Len() {
			b := a.DeathBenefits[m] + a.Surrenders[m] + a.AnnuityPayments[m] + a.AnnuitizationAV[m] + a.CashDividends(m) -
				a.CededDeathBenefits[m] - a.CededSurrenders[m] - a.CededAnnuityPayments[m] - a.CededAnnuitizations[m] - a.CededRiderClaims[m]
			if a.Riders != nil {
				b += a.Riders.Claims[m]
			}
			want += b * factors[m+1]
			wantGross += (b + a.CededDeathBenefits[m] + a.CededSurrenders[m] + a.CededAnnuityPayments[m] + a.CededAnnuitizations[m] + a.CededRiderClaims[m]) * factors[m+1]
		}
	}
	if len(got) != 1 || !(want > 0) || math.Abs(got[0]-want) > 1e-6*want {
		t.Errorf("PV of benefits %v, typed a second time %v", got, want)
	}
	if len(gross) != 1 || math.Abs(gross[0]-wantGross) > 1e-6*wantGross {
		t.Errorf("PV of benefits before reinsurance %v, typed a second time %v", gross, wantGross)
	}
}
