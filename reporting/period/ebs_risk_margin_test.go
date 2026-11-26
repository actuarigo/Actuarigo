package period

import (
	"context"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/scenarios"
)

// handRMFromPath reads the public annual driver and independently applies
// the capital formula, without invoking the compiler's built-in.
func handRMFromPath(t *testing.T, p *Period, model Model, entity, curveName string, rate, capital float64) float64 {
	t.Helper()
	path, err := rungraph.ReadPath(filepath.Join(p.Dir, ResultsFolder), "ebs/bel_entity/entity="+entity)
	if err != nil {
		t.Fatal(err)
	}
	if path[0] <= 0 {
		t.Fatal("hand RM requires positive valuation BEL")
	}
	snapshot, err := scenarios.LoadSnapshot(model.Files["market"][0])
	if err != nil {
		t.Fatal(err)
	}
	curve, err := snapshot.Curve(curveName)
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := rungraph.ReadPathEvidence(filepath.Join(p.Dir, ResultsFolder), "ebs/bel_entity/entity="+entity)
	if err != nil {
		t.Fatal(err)
	}
	months := evidence.Months
	if months == nil {
		t.Fatal("EBS path lacks actual native times")
	}
	spots, err := curve.SpotsTo(months[len(months)-1])
	if err != nil {
		t.Fatal(err)
	}
	value := 0.0
	for i := 0; i < len(path)-1; i++ {
		payment := months[i+1]
		value += rate * math.Max(capital*(path[i]/path[0]), 0) / math.Pow(1+spots[payment], float64(payment)/12)
	}
	return value
}

// handRMFromFlows independently values the remaining raw cash flows at
// each year end using spot discount ratios, then applies the risk-free
// capital discount. It never reads the new path part or calls its math.
func handRMFromFlows(t *testing.T, base *compile.Result, model Model, rate, capital float64) float64 {
	t.Helper()
	snapshot, err := scenarios.LoadSnapshot(model.Files["market"][0])
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for name := range base.Lines {
		names = append(names, name)
	}
	sort.Strings(names)
	n := 0
	for _, name := range names {
		for _, line := range base.Lines[name] {
			n = max(n, len(line.NetCashFlows()))
		}
	}
	sa, err := snapshot.Curve("ebs_sa")
	if err != nil {
		t.Fatal(err)
	}
	saSpots, err := sa.SpotsTo(n + 12)
	if err != nil {
		t.Fatal(err)
	}
	rf, err := snapshot.Curve("ebs_risk_free")
	if err != nil {
		t.Fatal(err)
	}
	rfSpots, err := rf.SpotsTo(n + 12)
	if err != nil {
		t.Fatal(err)
	}
	driver := make([]float64, (n+11)/12+1)
	for year := range driver {
		month := min(year*12, n)
		for _, name := range names {
			for _, line := range base.Lines[name] {
				for i, flow := range line.NetCashFlows() {
					if i >= month {
						driver[year] += flow * math.Pow(1+saSpots[month], float64(month)/12) / math.Pow(1+saSpots[i+1], float64(i+1)/12)
					}
				}
			}
		}
	}
	if driver[0] <= 0 {
		t.Fatal("hand RM requires positive valuation BEL")
	}
	value := 0.0
	for year, v := range driver {
		value += rate * math.Max(capital*(v/driver[0]), 0) / math.Pow(1+rfSpots[(year+1)*12], float64(year+1))
	}
	return value
}

func TestEBSRiskMargin(t *testing.T) {
	model, setup, _ := ebsFixture(t)
	folder := open(t, setup, model)
	p, err := folder.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("%+v %v", run, err)
	}
	belPath, err := rungraph.ReadPath(filepath.Join(p.Dir, ResultsFolder), "ebs/bel_entity/entity=reinsurer_a")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := scenarios.LoadSnapshot(model.Files["market"][0])
	if err != nil {
		t.Fatal(err)
	}
	curve, err := snapshot.Curve("rf")
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := rungraph.ReadPathEvidence(filepath.Join(p.Dir, ResultsFolder), "ebs/bel_entity/entity=reinsurer_a")
	if err != nil || evidence.Months == nil {
		t.Fatalf("missing timed path: %+v %v", evidence, err)
	}
	// The Rules' annual grid (para 36(4)): ModECR at each whole year end t
	// while 12t is before the run-off month (a stub year counts as a full
	// year), each discounted for t+1 years at the spot for t+1 years.
	runOff := evidence.Months[len(evidence.Months)-1]
	years := (runOff + 11) / 12
	spots, err := curve.SpotsTo(12 * years)
	if err != nil {
		t.Fatal(err)
	}
	want := 0.0
	for year := 0; year < years; year++ {
		if evidence.Months[year] != 12*year {
			t.Fatalf("BEL path months %v: no year end %d", evidence.Months, year)
		}
		want += 0.06 * math.Max(5000*(belPath[year]/belPath[0]), 0) / math.Pow(1+spots[12*(year+1)], float64(year+1))
	}
	rm := scalar(t, p.Dir, "ebs/rm_entity/entity=reinsurer_a")
	if math.Abs(rm-want) > 1e-12*math.Max(1, math.Abs(want)) {
		t.Fatalf("RM %.17g != hand formula %.17g", rm, want)
	}
	positiveWeight := 0.0
	for _, block := range []string{"general", "deal_7"} {
		positiveWeight += math.Max(scalar(t, p.Dir, "ebs/bel/block="+block), 0)
	}
	total := 0.0
	for _, block := range []string{"general", "deal_7"} {
		part := scalar(t, p.Dir, "ebs/rm/block="+block)
		total += part
		wantPart := rm * math.Max(scalar(t, p.Dir, "ebs/bel/block="+block), 0) / positiveWeight
		if math.Abs(part-wantPart) > 1e-12*math.Max(1, math.Abs(wantPart)) {
			t.Fatalf("block %s RM not BEL share", block)
		}
		if scalar(t, p.Dir, "ebs/tp/block="+block) != scalar(t, p.Dir, "ebs/bel/block="+block)+lapcForBlock(t, p.Dir, block)+part {
			t.Fatal("TP does not equal BEL + LapC + RM")
		}
	}
	if math.Abs(total-rm) > 1e-12*math.Max(1, math.Abs(rm)) {
		t.Fatal("allocated RM does not sum")
	}
	saved := nodeOut(t, p.Dir, "ebs/rm_entity/entity=reinsurer_a")
	if !strings.Contains(strings.Join(saved.Notes, "\n"), yamlx.UnvettedNote) {
		t.Fatal("unvetted notice lost", saved.Notes)
	}
	retained := saved.CostOfCapitalReadback
	if retained == nil || retained.Rate != 0.06 || retained.Capital != 5000 || retained.RunoffYears != years || len(retained.ModifiedCapital) != years || len(retained.PaymentMonths) != years || len(retained.CapitalMonths) != len(retained.PaymentMonths) || len(retained.DiscountFactors) != len(retained.PaymentMonths) || len(retained.ChargeWeights) != len(retained.PaymentMonths) {
		t.Fatalf("incomplete retained charge evidence: %+v", retained)
	}
	for i, payment := range retained.PaymentMonths {
		if retained.CapitalMonths[i] != 12*i || payment != 12*(i+1) || retained.ChargeWeights[i] != 1 || retained.DiscountFactors[i] != math.Pow(1+spots[12*(i+1)], -float64(i+1)) || retained.ModifiedCapital[i] != math.Max(5000*(belPath[i]/belPath[0]), 0) {
			t.Fatalf("charge timing/value/weight is not the annual grid: %+v", retained)
		}
	}
	if _, err := rungraph.ReadPath(filepath.Join(p.Dir, ResultsFolder), "ebs/tp_entity/entity=reinsurer_a"); err == nil {
		t.Fatal("TP exposed a partial BEL-only path despite scalar-only RM allocation")
	}
	if err := p.Sign("tester"); err != nil {
		t.Fatal(err)
	}
	verified, err := folder.Verify(context.Background(), "2026-01-31")
	if err != nil || len(verified.Differ) > 0 {
		t.Fatalf("%+v %v", verified, err)
	}
}

func TestEBSRiskMarginMissingInputs(t *testing.T) {
	for _, key := range []string{"ecr", "coc_rate", "rm_curve"} {
		t.Run(key, func(t *testing.T) {
			model, setup, _ := ebsFixture(t)
			var kept []string
			for _, line := range strings.Split(readText(t, setup.File), "\n") {
				if !strings.HasPrefix(strings.TrimSpace(line), key+":") {
					kept = append(kept, line)
				}
			}
			write(t, setup.File, strings.Join(kept, "\n"))
			setup, err := reporting.LoadSetup(setup.File, setup.Name)
			if err != nil {
				t.Fatal(err)
			}
			p, err := open(t, setup, model).New(model, "2026-01-31", "")
			if err != nil {
				t.Fatal(err)
			}
			run, err := p.Run(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if len(run.Open) == 0 || !strings.Contains(strings.Join(run.Open, "\n"), key) {
				t.Fatalf("missing %s did not require RM: %+v", key, run)
			}
			if r := reportResult(t, run.Report, "ebs/bel_entity/entity=reinsurer_a"); r.NotComputed != "" || len(r.Scalars) != 1 || len(r.Path) == 0 {
				t.Fatalf("missing RM input blocked BEL: %+v", r)
			}
			if r := reportResult(t, run.Report, "ebs/rm_entity/entity=reinsurer_a"); r.NotComputed == "" || len(r.Scalars) != 0 || r.Path != nil {
				t.Fatalf("missing RM input must have no scalar/path: %+v", r)
			}
			if !strings.Contains(readText(t, filepath.Join(p.Dir, RequirementsFile)), key) {
				t.Fatalf("missing %s absent from requirement artifact", key)
			}
			if err := p.Sign("tester"); err == nil {
				t.Fatal("signed missing RM input")
			}
		})
	}
}

func TestBELPathMixedStandardComponents(t *testing.T) {
	model, setup, _ := ebsFixture(t)
	write(t, setup.File, strings.Replace(readText(t, setup.File), "bel_method: {default: standard, blocks: {deal_7: sba}}", "bel_method: standard", 1))
	setup, err := reporting.LoadSetup(setup.File, setup.Name)
	if err != nil {
		t.Fatal(err)
	}
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// This mixed SPIA/FDA block has a scenario-independent component 0
	// and a coupled component 1, both on the one named held-level curve.
	// The signed components and entity must agree with their valuation paths.
	pv := reportResult(t, run.Report, "ebs/bel_sa/block=deal_7")
	if pv.NotComputed != "" || len(pv.Scalars) != 2 || pv.Scalars[0].Scenario != 0 || pv.Scalars[1].Scenario != 1 || len(pv.Path) < 2 {
		t.Fatalf("single-curve components lost their path: %+v", pv)
	}
	composed := reportResult(t, run.Report, "ebs/bel/block=deal_7")
	if len(composed.Scalars) != 1 || math.Float64bits(pv.Path[0]) != math.Float64bits(composed.Scalars[0].Value) {
		t.Fatalf("component path changed composed BEL: %+v %+v", pv, composed)
	}
}

func TestEBSAllStandardSignedEntity(t *testing.T) {
	model, setup, _ := ebsFixture(t)
	write(t, setup.File, strings.Replace(readText(t, setup.File), "bel_method: {default: standard, blocks: {deal_7: sba}}", "bel_method: standard", 1))
	setup, err := reporting.LoadSetup(setup.File, setup.Name)
	if err != nil {
		t.Fatal(err)
	}
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil || len(run.Failed) > 0 {
		t.Fatalf("%+v %v", run, err)
	}
	entity := reportResult(t, run.Report, "ebs/bel_entity/entity=reinsurer_a")
	a := reportResult(t, run.Report, "ebs/bel/block=deal_7")
	b := reportResult(t, run.Report, "ebs/bel/block=general")
	deficit := reportResult(t, run.Report, "ebs/standalone_deficits/entity=reinsurer_a")
	if deficit.NotComputed != "" || len(deficit.Scalars) != 1 || deficit.Scalars[0].Owner != "deal_7" || deficit.Held["deal_7"] != 240_000_000 || deficit.Scalars[0].Value != math.Max(a.Scalars[0].Value-240_000_000, 0) {
		t.Fatalf("standard-only standalone must use actual240,000,000, no LapC/RM: %+v", deficit)
	}
	want := a.Scalars[0].Value + b.Scalars[0].Value
	if want <= 0 || a.Scalars[0].Value <= 0 || b.Scalars[0].Value >= 0 {
		t.Fatalf("natural all-standard mixed-sign acceptance premise changed: deal=%g general=%g entity=%g", a.Scalars[0].Value, b.Scalars[0].Value, want)
	}
	if len(entity.Scalars) != 1 || len(entity.Path) == 0 || entity.Scalars[0].Value != want || math.Float64bits(entity.Path[0]) != math.Float64bits(want) {
		t.Fatalf("signed entity BEL mismatch: %+v want %g", entity, want)
	}
	rm := reportResult(t, run.Report, "ebs/rm_entity/entity=reinsurer_a")
	if want > 0 && (a.Scalars[0].Value < 0 || b.Scalars[0].Value < 0) {
		if rm.NotComputed != "" || len(rm.Scalars) != 1 {
			t.Fatalf("positive signed entity lost RM: %+v", rm)
		}
		allocation := reportResult(t, run.Report, "ebs/rm_by_block/entity=reinsurer_a")
		if allocation.NotComputed != "" || len(allocation.Scalars) != 2 || len(run.Open) != 0 {
			t.Fatalf("positive-weight allocation unavailable: %+v %+v", allocation, run)
		}
		for _, value := range allocation.Scalars {
			if (value.Owner == "general" && b.Scalars[0].Value < 0) || (value.Owner == "deal_7" && a.Scalars[0].Value < 0) {
				if value.Value != 0 {
					t.Fatalf("negative BEL block did not receive known zero allocation: %+v", value)
				}
			}
		}
		if reportResult(t, run.Report, "ebs/tp_entity/entity=reinsurer_a").NotComputed != "" {
			t.Fatal("positive entity lost TP")
		}
		if err := p.Sign("tester"); err != nil {
			t.Fatal(err)
		}
		if verified, err := p.f.Verify(context.Background(), p.Date); err != nil || len(verified.Differ) != 0 {
			t.Fatalf("natural all-standard did not reproduce: %+v %v", verified, err)
		}
		write(t, model.Projection, strings.Replace(readText(t, model.Projection), "valuation_date: 2026-01-31", "valuation_date: 2026-04-30", 1))
		next, err := p.f.New(model, "2026-04-30", p.Date)
		if err != nil {
			t.Fatal(err)
		}
		nextRun, err := next.Run(context.Background())
		if err != nil || len(nextRun.Open) > 0 || len(nextRun.Failed) > 0 {
			t.Fatalf("natural April all-standard unavailable: %+v %v", nextRun, err)
		}
		if err := next.Sign("tester"); err != nil {
			t.Fatal(err)
		}
		if verified, err := p.f.Verify(context.Background(), next.Date); err != nil || len(verified.Differ) != 0 {
			t.Fatalf("natural April all-standard did not reproduce: %+v %v", verified, err)
		}

	}

}

func TestEBSRiskMarginBlankCapitalFloor(t *testing.T) {
	for _, perEntity := range []bool{false, true} {
		t.Run(map[bool]string{false: "global", true: "per_entity"}[perEntity], func(t *testing.T) {
			model, setup, dir := ebsFixture(t)
			planFile := ebsPlanFolder(t, dir)
			declaration := "  - {name: capital_floor, kind: number}\n"
			if perEntity {
				declaration = "  - {name: capital_floor, kind: number, per: entity}\n"
			}
			planText := strings.Replace(readText(t, planFile), "settings:\n", "settings:\n"+declaration, 1)
			write(t, planFile, strings.Replace(planText, "floor: 0, positive_driver:", "floor: setting.capital_floor, positive_driver:", 1))
			p, err := open(t, setup, model).New(model, "2026-01-31", "")
			if err != nil {
				t.Fatal(err)
			}
			run, err := p.Run(context.Background())
			if err != nil || len(run.Failed) > 0 {
				t.Fatalf("%+v %v", run, err)
			}
			rm := reportResult(t, run.Report, "ebs/rm_entity/entity=reinsurer_a")
			if rm.NotComputed == "" || len(rm.Scalars) > 0 || len(run.Open) == 0 {
				t.Fatalf("blank floor computed margin: %+v %+v", rm, run)
			}
			wantReason := "capital floor is not set"
			if perEntity {
				wantReason = "capital_floor"
			}
			if !strings.Contains(readText(t, filepath.Join(p.Dir, RequirementsFile)), wantReason) {
				t.Fatal("blank floor absent from requirement artifact")
			}
			if err := p.Sign("tester"); err == nil {
				t.Fatal("signed unavailable floor")
			}
		})
	}
}

func TestEBSRiskMarginOriginalNegativeAllocation(t *testing.T) {
	model, setup, dir := ebsFixture(t)
	// Keep every original policy and financial input. Split the pooled term
	// and whole-life lines so the natural negative whole-life BEL is visible.
	blocksFile := filepath.Join(dir, "blocks.yaml")
	write(t, blocksFile, strings.Replace(readText(t, blocksFile), "lines: [term, wl]}", "lines: [term]}\n  - {name: life, entity: reinsurer_a, fungibility: pooled, lines: [wl]}", 1))
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil || len(run.Failed) > 0 || len(run.Open) > 0 {
		t.Fatalf("positive signed entity with a negative block must remain available: %+v %v", run, err)
	}
	general := reportResult(t, run.Report, "ebs/bel/block=general")
	deal := reportResult(t, run.Report, "ebs/bel/block=deal_7")
	life := reportResult(t, run.Report, "ebs/bel/block=life")
	entity := reportResult(t, run.Report, "ebs/bel_entity/entity=reinsurer_a")
	for _, bel := range []*compile.Result{general, deal, life, entity} {
		if bel.NotComputed != "" || len(bel.Scalars) != 1 || len(bel.Path) == 0 || len(bel.PathMonths) != len(bel.Path) || bel.PathMonths[0] != 0 || len(bel.MonthlyPath) == 0 || math.Float64bits(bel.Path[0]) != math.Float64bits(bel.Scalars[0].Value) || math.Float64bits(bel.MonthlyPath[0]) != math.Float64bits(bel.Scalars[0].Value) {
			t.Fatalf("signed BEL scalar/timed path changed: %+v", bel)
		}
	}
	if general.Scalars[0].Value <= 0 || life.Scalars[0].Value >= 0 || deal.Scalars[0].Value <= 0 || entity.Scalars[0].Value <= 0 || math.Abs(entity.Scalars[0].Value-(deal.Scalars[0].Value+general.Scalars[0].Value+life.Scalars[0].Value)) > 1e-9 {
		t.Fatalf("original signed BEL control changed: general%+v deal%+v life%+v entity%+v", general, deal, life, entity)
	}
	rm := reportResult(t, run.Report, "ebs/rm_entity/entity=reinsurer_a")
	if rm.NotComputed != "" || len(rm.Scalars) != 1 {
		t.Fatalf("positive signed entity must retain RM: %+v", rm)
	}
	allocation := reportResult(t, run.Report, "ebs/rm_by_block/entity=reinsurer_a")
	if allocation.NotComputed != "" || len(allocation.Scalars) != 3 {
		t.Fatalf("positive-weight allocation unavailable: %+v", allocation)
	}
	for _, part := range allocation.Scalars {
		if part.Value < 0 || (part.Owner == "life" && part.Value != 0) {
			t.Fatalf("negative BEL must receive known zero RM share: %+v", part)
		}
	}
	inspection, err := p.InspectForDisplay()
	if err != nil {
		t.Fatal(err)
	}
	positiveWeight := general.Scalars[0].Value + deal.Scalars[0].Value
	totalRM, totalTP := 0.0, 0.0
	for _, block := range []string{"deal_7", "general", "life"} {
		part := reportResult(t, run.Report, "ebs/rm/block="+block)
		if part.NotComputed != "" || len(part.Scalars) != 1 {
			t.Fatalf("known allocation share unavailable for %s: %+v", block, part)
		}
		bel := scalar(t, p.Dir, "ebs/bel/block="+block)
		want := rm.Scalars[0].Value * math.Max(bel, 0) / positiveWeight
		if part.Scalars[0].Value < 0 || part.Scalars[0].Value != want || (block == "life" && part.Scalars[0].Value != 0) {
			t.Fatalf("block %s RM share%g != positive weight%g", block, part.Scalars[0].Value, want)
		}
		lapc := 0.0
		if block == "deal_7" {
			lapc = scalar(t, p.Dir, "ebs/lapc/block="+block)
		} else {
			knownInactive := false
			for _, inactive := range inspection.Requirements.Inactive {
				if inactive.Basis == "ebs" && inactive.Step == "lapc" && inactive.Member == "block="+block && inactive.Node == "ebs/lapc/block="+block && inactive.Reason != "" {
					knownInactive = true
				}
			}
			if !knownInactive {
				t.Fatalf("standard block %s has no explicit inactive LapC proof", block)
			}
		}
		tp := scalar(t, p.Dir, "ebs/tp/block="+block)
		if tp != bel+lapc+part.Scalars[0].Value {
			t.Fatalf("signed TP != BEL+LapC+RM for %s", block)
		}
		totalRM += part.Scalars[0].Value
		totalTP += tp
	}
	if math.Abs(totalRM-rm.Scalars[0].Value) > 1e-9 || scalar(t, p.Dir, "ebs/tp_entity/entity=reinsurer_a") != totalTP {
		t.Fatal("entity RM/TP partition changed")
	}
	if err := p.Sign("tester"); err != nil {
		t.Fatal(err)
	}
	if verified, err := p.f.Verify(context.Background(), p.Date); err != nil || len(verified.Differ) != 0 {
		t.Fatalf("natural split portfolio did not cold reproduce: %+v %v", verified, err)
	}
}
