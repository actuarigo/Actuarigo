package aoc

import (
	"context"
	"encoding/csv"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/period"
)

// The standard approach discount curve is a risk-free curve. On the EBS
// fixture, a second close whose only
// change is sa_curve's rates moves the risk-free rate update by the whole
// economic change and the spread update by exactly 0, on every component;
// the standard approach's BEL after the risk-free step is the closing BEL.
func TestEBSSACurveOnRiskFreeStep(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	t.Parallel()
	ctx := context.Background()
	folder, model, dir := ebsChain(t, false)
	ebsThreeScenarios(t, dir)
	prior, err := folder.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if run, err := prior.Run(ctx); err != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("first %+v %v", run, err)
	}
	if err := prior.Sign("synthetic EBS tester"); err != nil {
		t.Fatal(err)
	}
	// The projection file is the earlier close's (the date is the
	// period's); the market snapshot is dated the new close, and its sa
	// curve, alone, is a new one (rf, the risk-free curve, is unchanged).
	p := filepath.Join(dir, "reporting/market.yaml")
	raw := ebsRead(t, p)
	at, end := strings.Index(raw, "  - name: sa\n"), strings.Index(raw, "shock_sets:\n")
	if at < 0 || end < at || !strings.Contains(raw, "valuation_date: 2026-01-31") {
		t.Fatal("the fixture's market snapshot has changed")
	}
	raw = strings.Replace(raw[:at], "valuation_date: 2026-01-31", "valuation_date: 2026-04-30", 1) +
		"  - {name: sa, source: synthetic fixture, values: {1y: 0.045, 5y: 0.05, 10y: 0.055, 30y: 0.06}}\n" + raw[end:]
	write(t, p, raw)
	current, err := folder.New(model, "2026-04-30", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	run, err := current.Run(ctx)
	if err != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("second %+v %v", run, err)
	}
	rows, err := csv.NewReader(strings.NewReader(ebsRead(t, filepath.Join(current.Dir, period.MovementsFile)))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	// amount[component][row]: the block (or entity) and the component.
	amount := map[string]map[string]float64{}
	for _, row := range rows[1:] {
		v, err := strconv.ParseFloat(row[7], 64)
		if err != nil {
			t.Fatal(err)
		}
		key := row[2] + "/" + row[4]
		if amount[key] == nil {
			amount[key] = map[string]float64{}
		}
		amount[key][row[5]] = v
	}
	for key, m := range amount {
		if m[EconomicSpreads] != 0 {
			t.Errorf("%s: the spread update moved %.17g, want 0: only sa_curve changed", key, m[EconomicSpreads])
		}
	}
	rf := amount["/tp_entity"][EconomicRiskFree]
	if rf == 0 {
		t.Fatalf("the risk-free rate update moved the entity's TP by 0, yet sa_curve changed: %v", amount["/tp_entity"])
	}
	// The standard approach block's BEL: the risk-free step is its whole
	// economic change, the amount after it the closing amount.
	bel := ebsResult(t, run.Report, "aoc/ebs/"+EconomicRiskFree+"/ebs/bel_sa/block=general")
	closing := ebsResult(t, run.Report, "ebs/bel_sa/block=general")
	before := ebsResult(t, run.Report, "aoc/ebs/"+NonEconomic+"/ebs/bel_sa/block=general")
	if len(bel.Scalars) != 1 || len(closing.Scalars) != 1 || len(before.Scalars) != 1 {
		t.Fatalf("the standard approach BEL: %+v, %+v, %+v", bel, closing, before)
	}
	if bel.Scalars[0].Value != closing.Scalars[0].Value || bel.Scalars[0].Value == before.Scalars[0].Value {
		t.Errorf("standard approach BEL before the risk-free step %.17g, after it %.17g, closing %.17g", before.Scalars[0].Value, bel.Scalars[0].Value, closing.Scalars[0].Value)
	}
	if got, want := amount["general/bel"][EconomicRiskFree], closing.Scalars[0].Value-before.Scalars[0].Value; math.Abs(got-want) > 1e-6*math.Max(1, math.Abs(want)) {
		t.Errorf("the risk-free rate update moved the block's BEL %.17g, its whole economic change is %.17g", got, want)
	}
	t.Logf("entity TP: risk-free rate update %.2f, spread update %.2f", rf, amount["/tp_entity"][EconomicSpreads])
}
