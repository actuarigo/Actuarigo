package runner

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

func TestEarnedRecoveryContractAndFreshGuesses(t *testing.T) {
	for _, value := range []string{"", "none"} {
		mode, err := ParseEarnedRecovery(value)
		if err != nil || mode != EarnedRecoveryNone {
			t.Fatalf("default %q: %v", value, err)
		}
	}
	mode, err := ParseEarnedRecovery("midpoint_after_limit")
	if err != nil || mode != EarnedRecoveryMidpointAfterLimit || RecoveryIdentity(mode) == RecoveryIdentity(EarnedRecoveryNone) {
		t.Fatal("declared recovery lacks identity")
	}
	if _, err := ParseEarnedRecovery("implicit"); err == nil {
		t.Fatal("unknown recovery accepted")
	}
	used := [][]float64{{0.02, 0.03}, {0.04, math.MaxFloat64}}
	raw := [][]float64{{0.06, 0.05}, {0.08, math.MaxFloat64}}
	beforeUsed, beforeRaw := [][]float64{slices.Clone(used[0]), slices.Clone(used[1])}, [][]float64{slices.Clone(raw[0]), slices.Clone(raw[1])}
	next := midpointEarnedPaths(used, raw)
	if math.IsInf(next[1][1], 0) || next[1][1] != math.MaxFloat64 {
		t.Fatal("finite midpoint overflow")
	}
	if !reflect.DeepEqual(used, beforeUsed) || !reflect.DeepEqual(raw, beforeRaw) {
		t.Fatal("midpoint modified used/raw inputs")
	}
	next[0][0] = -1
	next[1] = []float64{-2}
	if !reflect.DeepEqual(used, beforeUsed) || !reflect.DeepEqual(raw, beforeRaw) {
		t.Fatal("next guess aliases used/raw inputs")
	}
	// A noncontractive map can have a sub-tolerance damped step while its RAW
	// residual remains too large. Applying recovery must not certify that step.
	u := [][]float64{{0}}
	for range maxRecoveredEarnedPasses - maxEarnedPasses {
		r := [][]float64{{u[0][0] + 1.5*earnedTolerance}}
		n := midpointEarnedPaths(u, r)
		residual, _ := largestMove(u[0], r[0])
		step, _ := largestMove(u[0], n[0])
		if residual <= earnedTolerance || step >= earnedTolerance {
			t.Fatal("raw residual confused with damped step")
		}
		u = n
	}
	if unsafe.Sizeof(uintptr(0)) == 8 {
		// BlockSolve's last bool had padding: its new byte occupies that padding.
		type originalBlockSolve struct {
			HoldingsFilter        *assets.HoldingsFilter
			Block                 string
			Scenarios             []int
			Target                assets.SetTarget
			Overlay               *assets.Overlay
			Results               []map[string]*LineValue
			Interest, Sensitivity string
			Gross                 bool
		}
		if unsafe.Sizeof(BlockSolve{}) != unsafe.Sizeof(originalBlockSolve{}) || unsafe.Sizeof(Options{}) != 376 || unsafe.Sizeof(assets.Bond{}) != 592 || unsafe.Sizeof(assets.HoldingRow{}) != 432 {
			t.Fatal("common footprint changed")
		}
	}
}

// recoveryAprilModel uses the canonical unscaled two-block portfolio and its
// existing Jan-to-Apr actual-input recipe. No general premiums or rates are
// adjusted to make the coupled solve settle. The prescribed generator produces
// the same nine actual shock scenarios as the reporting compiler.
func recoveryAprilModel(t *testing.T) (*Model, BlockSolve) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "testdata/reporting/ebs")
	if err := os.CopyFS(dir, os.DirFS("../../testdata/reporting/ebs")); err != nil {
		t.Fatal(err)
	}
	table := "tables/USA_Mortality/2015_preneed_basic_alb.csv"
	b, err := os.ReadFile(filepath.Join("../..", table))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, table)), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, table), b, 0600); err != nil {
		t.Fatal(err)
	}
	edit := func(name, old, new string) {
		t.Helper()
		p := filepath.Join(dir, name)
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(b, []byte(old)) {
			t.Fatalf("%s missing original input", name)
		}
		if err := os.WriteFile(p, []byte(strings.Replace(string(b), old, new, 1)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// The fixture's deal_7 at its first size: PF3 scaled the EBS fixture's
	// block 1,000 times for its solve tolerance; this cycle was found, and
	// is tested, on the unscaled portfolio (a solve told no tolerance).
	edit("inforce/spia.csv", "SPC10_M65_M,SPIA_C,M,65,2022-06-01,1000,", "SPC10_M65_M,SPIA_C,M,65,2022-06-01,1,")
	edit("inforce/fda.csv", "SP7_M60_A,SPDA7,M,60,2023-03-15,10,", "SP7_M60_A,SPDA7,M,60,2023-03-15,0.01,")
	for _, amount := range [][2]string{{"100000000", "100000"}, {"25000000", "25000"}, {"15000000", "15000"}} {
		old := amount[0] + "," + amount[0] + "," + amount[0] + ","
		for strings.Contains(readFile(t, filepath.Join(dir, "assets/holdings.csv")), old) {
			edit("assets/holdings.csv", old, amount[1]+","+amount[1]+","+amount[1]+",")
		}
	}
	edit("projection.yaml", "valuation_date: 2026-01-31", "valuation_date: 2026-04-30")
	p := filepath.Join(dir, "inforce/spia.csv")
	b, err = os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[h] = i
	}
	newRow := slices.Clone(rows[1])
	newRow[col["id"]] = "NEW_SPIA"
	newRow[col["issue_date"]] = "2026-02-01"
	newRow[col["annuity_payment"]] = "100"
	rows[1][col["annuity_payment"]] = "1001"
	rows = append(rows, newRow)
	var body bytes.Buffer
	w := csv.NewWriter(&body)
	w.WriteAll(rows)
	if err := w.Error(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, body.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	edit("assets/holdings.csv", "a,fixed,", "c,fixed,")
	edit("assets/holdings.csv", "2030-01-31", "2032-01-31")
	edit("fda.yaml", "[0.02, 0.025, 0.03, 0.035, 0.04, 0.05, 0.06, 0.20, 0.08]", "[0.025, 0.03, 0.035, 0.04, 0.045, 0.055, 0.065, 0.21, 0.085]")
	edit("reporting/market.yaml", "valuation_date: 2026-01-31", "valuation_date: 2026-04-30")
	edit("reporting/market.yaml", "{3m: 0.025, 1y: 0.03, 5y: 0.035, 10y: 0.04, 30y: 0.045}", "{3m: 0.035, 1y: 0.04, 5y: 0.045, 10y: 0.05, 30y: 0.055}")
	snap, err := scenarios.LoadSnapshot(filepath.Join(dir, "reporting/market.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	curve, err := snap.Curve("rf")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &generate.Config{Path: snap.Files[0], Generator: "bma_sba", Months: 180, ValuationDate: snap.ValuationDate, Curve: curve.StartingCurve, Deterministic: generate.DeterministicSettings{Definition: "default"}, Output: generate.OutputPaths{Interest: filepath.Join(root, "shocks.yaml")}}
	generated, err := generate.Run(context.Background(), cfg, generate.Options{Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	m, err := LoadModel(Options{Projection: filepath.Join(dir, "projection.yaml"), Financials: filepath.Join(dir, "financials.yaml"), Nonforfeiture: "none", Workers: 1, Store: t.TempDir(), ReportingProjectionKeys: true})
	if err != nil {
		t.Fatal(err)
	}
	// The fixture's lapse-down stress at its 0.20 shock, as the reporting
	// engine writes it (EB1a: the fixture carries no stress files).
	stress := filepath.Join(dir, "reporting/stresses/lapse_down.yaml")
	if err := os.MkdirAll(filepath.Dir(stress), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "reporting/stresses/lapse_down.lines.yaml"), []byte("format_version: 2\nlapse: {scalar: {times: 0.8}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stress, []byte("format_version: 2\nsensitivities:\n  - {name: lapse_down, all_lines: lapse_down.lines.yaml}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	seed, err := m.ProjectLine(context.Background(), LineRun{Line: "spia", Interest: generated.Interest, Sensitivity: stress})
	if err != nil {
		t.Fatal(err)
	}
	overlay, err := assets.LoadOverlay(filepath.Join(dir, "reporting/sba_asset_rules.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	bs := BlockSolve{Block: "deal_7", Target: assets.RunOffSet{}, Overlay: overlay, Interest: generated.Interest, Sensitivity: stress, HoldingsFilter: &assets.HoldingsFilter{Field: "sba_category", Keep: []string{"acceptable", "approval"}}}
	for i := 1; i <= generated.Plan.Scenarios; i++ {
		bs.Scenarios = append(bs.Scenarios, i)
		bs.Results = append(bs.Results, map[string]*LineValue{"spia": seed})
	}
	return m, bs
}

func TestEarnedRecoveryActualCycleStateAndCache(t *testing.T) {
	m, bs := recoveryAprilModel(t)
	v := variant{interest: bs.Interest, sensitivity: bs.Sensitivity}
	pl, err := m.line("fda", v)
	if err != nil {
		t.Fatal(err)
	}
	n := m.sh.settings.RunConfig().HorizonMonths
	net, gross := make([]float64, n), make([]float64, n)
	for i := range net {
		net[i] = 0.031 + float64(i)*1e-6
		gross[i] = 0.041 + float64(i)*1e-6
	}
	originalNet, originalGross := slices.Clone(net), slices.Clone(gross)
	if err := pl.engine.SetEarnedPath(net, gross); err != nil {
		t.Fatal(err)
	}
	if err := pl.engine.SetScenario(2); err != nil {
		t.Fatal(err)
	}
	saved := pl.engine.RunSettings()
	assertState := func() {
		t.Helper()
		if !reflect.DeepEqual(saved, pl.engine.RunSettings()) || !slices.Equal(net, originalNet) || !slices.Equal(gross, originalGross) {
			t.Fatal("solve mutated saved engine/earned state")
		}
	}
	sh := m.shared(v)
	block := m.sh.structure.BlockOf("fda")
	results := make([]map[string]*lineResult, len(bs.Results))
	for i := range results {
		results[i] = map[string]*lineResult{"spia": bs.Results[i]["spia"].lr}
	}
	solve := func(mode EarnedRecovery) blockSolveResult {
		t.Helper()
		out, err := solveBlock(context.Background(), m.o, sh, block, blockSolve{Recovery: mode, HoldingsFilter: bs.HoldingsFilter, Scenarios: bs.Scenarios, Target: bs.Target, Overlay: bs.Overlay}, results, []*preparedLine{pl})
		if err != nil {
			t.Fatal(err)
		}
		assertState()
		return out
	}
	// Since the run-off solve locates the funded scale from above (#469),
	// this fixture's default earned-rate loop settles: its last month's
	// residual cycle is about 9e-8 a year, under the one-basis-point
	// tolerance (before #469 it was 1.4e-4 and the loop ran out of passes).
	// A declared recovery is then unused and must change nothing.
	before := solve(EarnedRecoveryNone)
	if !before.Settled || !before.EarnedSettled || before.Passes != 2 || before.Move > earnedTolerance || before.Recovery != nil {
		t.Fatalf("default changed: passes%d move%.17g settled%t %s", before.Passes, before.Move, before.Settled, before.Reason)
	}
	beforeBytes, err := json.Marshal(before.SetResult)
	if err != nil {
		t.Fatal(err)
	}
	cached := map[store.Hash][]byte{}
	for k, e := range sh.lcf.mem {
		cached[k] = bytes.Clone(e.data)
	}
	engineBefore := engineRuns.Load()
	recovered := solve(EarnedRecoveryMidpointAfterLimit)
	if !recovered.Settled || !recovered.EarnedSettled || recovered.Passes != before.Passes || recovered.Move != before.Move {
		t.Fatalf("declared recovery changed the settled loop: passes%d move%.17g %s", recovered.Passes, recovered.Move, recovered.Reason)
	}
	if !reflect.DeepEqual(before.SetResult, recovered.SetResult) {
		t.Fatal("unused recovery changed the numerical answer")
	}
	if recovered.Recovery == nil || recovered.Recovery.Used || recovered.Recovery.RecoveryPasses != 0 || recovered.Recovery.Passes != before.Passes {
		t.Fatalf("untruthful recovery evidence %+v", recovered.Recovery)
	}
	if raw := recovered.Recovery.RawResidual; raw == nil || raw.MaximumAnnualRateDifference != recovered.Move || raw.Month != recovered.Month {
		t.Fatalf("recovery did not retain actual raw comparison: %+v", raw)
	}
	if got := engineRuns.Load() - engineBefore; got != 0 {
		t.Fatalf("unused recovery failed to reuse the default's paths: %d extra projections", got)
	}
	afterBytes, err := json.Marshal(before.SetResult)
	if err != nil || !bytes.Equal(beforeBytes, afterBytes) {
		t.Fatal("recovery mutated original asset result")
	}
	for k, b := range cached {
		if e, ok := sh.lcf.mem[k]; !ok || !bytes.Equal(b, e.data) {
			t.Fatal("recovery mutated cached LCF bytes")
		}
	}
	for i, assetResult := range recovered.Results {
		lines := map[string]*lineResult{"spia": results[i]["spia"], "fda": recovered.Coupled[i]["fda"]}
		actualCF, err := blockLiability(block, lines)
		if err != nil || !slices.Equal(actualCF, assetResult.LiabilityCashFlow) {
			t.Fatalf("published final result is not the actual final projection: %v", err)
		}
	}
	engineBefore = engineRuns.Load()
	again := solve(EarnedRecoveryMidpointAfterLimit)
	if got := engineRuns.Load() - engineBefore; got != 0 {
		t.Fatalf("warm recovery projected%d lines", got)
	}
	if !reflect.DeepEqual(recovered.SetResult, again.SetResult) || recovered.Move != again.Move || recovered.Passes != again.Passes {
		t.Fatal("warm recovery changed actual outcome")
	}
	if !reflect.DeepEqual(recovered.Recovery.RawResidual, again.Recovery.RawResidual) {
		t.Fatal("warm recovery changed raw evidence")
	}
	// Explicit none is the same default method even after recovery has warmed all caches.
	off := solve(EarnedRecoveryNone)
	if !reflect.DeepEqual(before.SetResult, off.SetResult) || off.Passes != before.Passes || off.Move != before.Move || off.Recovery != nil {
		t.Fatal("off changed after recovery")
	}
	t.Logf("default%d move%.17g recovery%d RAWmove%.17g", before.Passes, before.Move, recovered.Passes, recovered.Move)
}

func TestEarnedRecoveryUnneededPreservesPublicAnswer(t *testing.T) {
	dir, err := filepath.Abs("../../testdata/earned_strong_feedback")
	if err != nil {
		t.Fatal(err)
	}
	m, err := LoadModel(Options{Projection: filepath.Join(dir, "projection.yaml"), Financials: filepath.Join(dir, "financials.yaml"), Strategy: "starter_fixed", Nonforfeiture: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	block := &m.Structure().Blocks[0]
	block.Strategy = "starter_fixed"
	bs := BlockSolve{Block: block.Name, Scenarios: []int{1}, Target: assets.RunOffSet{}, Results: []map[string]*LineValue{{}}}
	first, err := m.SolveBlock(context.Background(), bs)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Settled || first.Passes >= maxEarnedPasses || first.Recovery != nil {
		t.Fatalf("default answer %+v", first)
	}
	bs.Recovery = EarnedRecoveryMidpointAfterLimit
	before := engineRuns.Load()
	enabled, err := m.SolveBlock(context.Background(), bs)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first.SetResult, enabled.SetResult) || first.Passes != enabled.Passes || first.Reprojected != enabled.Reprojected || first.ReadBack != enabled.ReadBack {
		t.Fatal("unused recovery changed numerical answer or ordinary readback")
	}
	if enabled.Recovery == nil || enabled.Recovery.Used || enabled.Recovery.RecoveryPasses != 0 || enabled.Recovery.Passes != first.Passes {
		t.Fatalf("unused declaration is untruthful: %+v", enabled.Recovery)
	}
	if raw := enabled.Recovery.RawResidual; raw == nil || raw.MaximumAnnualRateDifference > earnedTolerance {
		t.Fatalf("declared method lost actual raw comparison %+v", raw)
	}
	if engineRuns.Load() != before {
		t.Fatal("unused recovery changed existing LCF paths")
	}
	bs.Recovery = EarnedRecovery(255)
	if _, err := m.SolveBlock(context.Background(), bs); err == nil {
		t.Fatal("invalid engine recovery mode accepted")
	}
}

func TestEarnedRecoveryRawResidualPresence(t *testing.T) {
	if got := earnedRecoveryReadback(EarnedRecoveryNone, 21, true, 0.0000715, 180); got != nil {
		t.Fatal("default method allocated readback")
	}
	absent := earnedRecoveryReadback(EarnedRecoveryMidpointAfterLimit, 1, false, 0.1, 17)
	if absent == nil || absent.RawResidual != nil {
		t.Fatal("missing comparison became a zero placeholder")
	}
	zero := earnedRecoveryReadback(EarnedRecoveryMidpointAfterLimit, 2, true, 0, 0)
	if zero.RawResidual == nil || *zero.RawResidual != (EarnedResidualReadback{}) {
		t.Fatal("known zero comparison was lost")
	}
	actual := earnedRecoveryReadback(EarnedRecoveryMidpointAfterLimit, 21, true, 0.0000715, 180)
	if actual.RawResidual == nil || actual.RawResidual.MaximumAnnualRateDifference != 0.0000715 || actual.RawResidual.Month != 180 {
		t.Fatal("raw maximum/month were recomputed")
	}
	if got := testing.AllocsPerRun(5, func() {
		if earnedRecoveryReadback(EarnedRecoveryNone, 21, true, 1, 180) != nil {
			panic("unexpected metadata")
		}
	}); got != 0 {
		t.Fatalf("undeclared metadata allocations %g", got)
	}
}
