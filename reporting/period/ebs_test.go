package period

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/goccy/go-yaml"
)

func ebsFixture(t *testing.T) (Model, reporting.Setup, string) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.CopyFS(filepath.Join(root, "regimes"), os.DirFS(filepath.Join(repo, "regimes"))); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "testdata/reporting/ebs")
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(repo, "testdata/reporting/ebs"))); err != nil {
		t.Fatal(err)
	}
	copyFile(t, filepath.Join(repo, "tables/USA_Mortality/2015_preneed_basic_alb.csv"), filepath.Join(root, "tables/USA_Mortality/2015_preneed_basic_alb.csv"))
	proj := filepath.Join(dir, "projection.yaml")
	settings, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(settings, "")
	if err != nil {
		t.Fatal(err)
	}
	return Model{Projection: proj, Nonforfeiture: "none", Financials: filepath.Join(dir, "financials.yaml"), Files: map[string][]string{"market": {filepath.Join(dir, "reporting/market.yaml")}}}, setup, dir
}

// ebsPlanFolder points the copied fixture's setup at the copied package as
// a plan folder (P10), for a test that edits the plan; it returns the plan
// file. The fixture itself names the built-in (EB1a).
func ebsPlanFolder(t *testing.T, dir string) string {
	t.Helper()
	setup := filepath.Join(dir, "reporting/setup.yaml")
	raw := readText(t, setup)
	if !strings.Contains(raw, "basis: ebs") {
		t.Fatal("the fixture's setup does not name the built-in")
	}
	write(t, setup, strings.Replace(raw, "basis: ebs", "basis: ../../../../regimes/ebs", 1))
	return filepath.Clean(filepath.Join(dir, "../../../regimes/ebs/plan.yaml"))
}

// ebsExtremePremiumFixture is an explicitly extreme historical profile;
// complete lifecycle tests use the natural inputs without this override.
func ebsExtremePremiumFixture(t *testing.T) (Model, reporting.Setup, string) {
	t.Helper()
	model, setup, dir := ebsFixture(t)
	for _, line := range []string{"term", "wl"} {
		copyFile(t, filepath.Join(dir, "fixtures", "positive_pooled", line+".csv"), filepath.Join(dir, "inforce", line+".csv"))
	}
	return model, setup, dir
}

func reportResult(t *testing.T, rep *rungraph.Report, id string) *compile.Result {
	t.Helper()
	out, ok := rep.Output(id)
	if !ok {
		t.Fatalf("no output %s", id)
	}
	r, ok := out.(*compile.Result)
	if !ok {
		t.Fatalf("%s output %T", id, out)
	}
	return r
}

func TestEBSPeriod(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	ctx := context.Background()
	model, setup, dir := ebsFixture(t)
	folder := open(t, setup, model)
	p, err := folder.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(ctx)
	if err != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("EBS run %+v %v", run, err)
	}
	id := "ebs/bel_sba/block=deal_7"
	solved := reportResult(t, run.Report, id)
	if solved.Solve == nil || !solved.Solve.Settled || solved.Solve.Reprojected == 0 {
		t.Fatalf("coupled solve did not settle/reproject: %+v", solved.Solve)
	}
	table, err := rungraph.ReadScenarios(filepath.Join(p.Dir, ResultsFolder), id)
	if err != nil || table == nil || len(table.Rows) != 9 || !table.Named {
		t.Fatalf("scenario table %+v %v", table, err)
	}
	maximum, binding := -math.MaxFloat64, 0
	flagCount, flaggedValue := 0, 0.0
	for _, row := range table.Rows {
		if row.Name == "" {
			t.Fatal("unnamed scenario")
		}
		if row.Values[0] > maximum {
			maximum = row.Values[0]
		}
		if row.Values[1] == 1 {
			binding = row.Scenario
			flagCount++
			flaggedValue = row.Values[0]
		}
	}
	bel := scalar(t, p.Dir, id)
	recordExpected(t, dir, map[string]float64{"excluded_assets": scalar(t, p.Dir, id+"/excluded_assets"), "scenario_count": float64(len(table.Rows)), "bel_deal_7": bel, "binding": float64(binding)})
	expected := expectedResults(t, dir)

	if flagCount != 1 || flaggedValue != maximum || bel != maximum || binding != solved.Solve.Scenarios[solved.Solve.Binding.Scenario] {
		t.Fatalf("BEL %g max %g binding %d", bel, maximum, binding)
	}
	notes := strings.Join(nodeOut(t, p.Dir, id).Notes, "\n")
	if !strings.Contains(notes, "binding scenario ") || !strings.Contains(notes, table.Rows[solved.Solve.Binding.Scenario].Name) {
		t.Fatal(notes)
	}
	// Independently check the target's defining monthly constraint against
	// the actual runner asset projection at the first scenario's solved scale,
	// within the tolerance the solve stopped at: the setting's blank, 1,000
	// (PF3).
	tol := solved.Solve.Tolerance
	if tol != 1000 {
		t.Fatalf("the blank solve tolerance ran as %g", tol)
	}
	for scenario, projected := range solved.Solve.Results {
		least := math.Inf(1)
		for month, cash := range projected.Cash {
			value := cash
			if cash >= 0 {
				value += projected.MarketValue[month] + projected.AccruedInterest[month]
			}
			if value < -tol {
				t.Fatalf("scenario %d unfunded month %d: %g", scenario+1, month+1, value)
			}
			least = min(least, value)
		}
		if math.Abs(least) > tol {
			t.Fatalf("scenario %d run-off minimum %g", scenario+1, least)
		}
	}
	projected := solved.Solve.Results[0]
	last := len(projected.Cash) - 1
	terminal := projected.Cash[last]
	if terminal >= 0 {
		terminal += projected.MarketValue[last] + projected.AccruedInterest[last]
	}
	if math.Abs(terminal) > tol {
		t.Fatalf("fixture scenario 1 run-off terminal %g", terminal)
	}

	// The SA result is the independent monthly PV of its two line cash flows.
	snapshot, err := scenarios.LoadSnapshot(model.Files["market"][0])
	if err != nil {
		t.Fatal(err)
	}
	curve, err := snapshot.Curve("sa")
	if err != nil {
		t.Fatal(err)
	}
	spots, err := curve.SpotsTo(180)
	if err != nil {
		t.Fatal(err)
	}
	base := reportResult(t, run.Report, "ebs/base_sa/block=general")
	pv := 0.0
	for _, name := range []string{"term", "wl"} {
		for _, line := range base.Lines[name] {
			for month, flow := range line.NetCashFlows() {
				pv -= flow / math.Pow(1+spots[month+1], float64(month+1)/12)
			}
		}
	}
	general := scalar(t, p.Dir, "ebs/bel/block=general")
	if general >= 0 {
		t.Fatalf("natural pooled life block must retain its negative EBS BEL: %.17g", general)
	}
	t.Logf("synthetic EBS: SBA BEL %.17g, SA BEL %.17g, binding %d (%s), projected %d coupled passes", bel, general, binding, table.Rows[solved.Solve.Binding.Scenario].Name, solved.Solve.Passes)
	if math.Abs(general-pv) > 1e-9*math.Max(1, math.Abs(pv)) {
		t.Fatalf("SA BEL %g independent %g", general, pv)
	}
	for _, block := range []string{"deal_7", "general"} {
		if scalar(t, p.Dir, "ebs/tp/block="+block) != scalar(t, p.Dir, "ebs/bel/block="+block)+lapcForBlock(t, p.Dir, block)+scalar(t, p.Dir, "ebs/rm/block="+block) {
			t.Fatalf("TP != BEL + LapC + RM: %s", block)
		}
	}
	if scalar(t, p.Dir, "ebs/tp_entity/entity=reinsurer_a") != scalar(t, p.Dir, "ebs/tp/block=general")+scalar(t, p.Dir, "ebs/tp/block=deal_7") {
		t.Fatal("entity TP offsets blocks")
	}
	excluded := scalar(t, p.Dir, id+"/excluded_assets")
	if excluded != expected["excluded_assets"] {
		t.Fatalf("excluded %g", excluded)
	}
	for _, node := range []string{id, id + "/excluded_assets", "ebs/bel/block=general", "ebs/close"} {
		if !strings.Contains(strings.Join(nodeOut(t, p.Dir, node).Notes, "\n"), yamlx.UnvettedNote) {
			t.Fatalf("notice absent %s", node)
		}
	}
	requirements := readText(t, filepath.Join(p.Dir, RequirementsFile))
	if !strings.Contains(requirements, yamlx.UnvettedNote) || !strings.Contains(requirements, "1 holding in segment fw_7 has SBA category not eligible: left out (market value 25,000,000); block deal_7") || strings.Contains(requirements, "no SBA category") {
		t.Fatal(requirements)
	}
	if bel != expected["bel_deal_7"] || float64(binding) != expected["binding"] || float64(len(table.Rows)) != expected["scenario_count"] {
		t.Fatalf("frozen synthetic SBA moved: BEL %.17g binding %d", bel, binding)
	}
	evidence, err := rungraph.ReadPathEvidence(filepath.Join(p.Dir, ResultsFolder), id)
	if err != nil || evidence.Months == nil {
		t.Fatalf("binding path lacks actual times: %+v %v", evidence, err)
	}
	annual := evidence.Values
	if err != nil || len(annual) < 2 || annual[0] != bel {
		t.Fatalf("binding path %v %v", annual, err)
	}
	// From month 1, the risk-margin driver excludes value that no later
	// liability draws. Read the retained binding projection directly and
	// scan each year's future months through the last liability flow.
	retained := solved.Solve.Result
	lastLiability := len(retained.LiabilityCashFlow)
	for lastLiability > 0 && retained.LiabilityCashFlow[lastLiability-1] == 0 {
		lastLiability--
	}
	if lastLiability == 0 || evidence.Months[len(annual)-1] != lastLiability {
		t.Fatalf("binding path ends at %d, last liability month %d", evidence.Months[len(annual)-1], lastLiability)
	}
	dirty := func(month int) float64 {
		return retained.MarketValue[month] + retained.AccruedInterest[month] + retained.Cash[month]
	}
	for year := 1; year < len(annual); year++ {
		month := evidence.Months[year] - 1
		leastFuture := math.Inf(1)
		for m := month; m < lastLiability; m++ {
			leastFuture = math.Min(leastFuture, dirty(m))
		}
		want := dirty(month) - math.Max(leastFuture, 0)
		if annual[year] != want {
			t.Fatalf("year %d binding path %.17g, want %.17g from retained assets less undrawn surplus", year, annual[year], want)
		}
	}
	rawTerminal := dirty(lastLiability - 1)
	if math.Abs(rawTerminal) > tol || annual[len(annual)-1] != math.Min(rawTerminal, 0) {
		t.Fatalf("binding fixture terminal raw %.17g, published %.17g, tolerance %.17g", rawTerminal, annual[len(annual)-1], tol)
	}
	if rawTerminal > 0 {
		if len(solved.RunOffTerminals) != 0 {
			t.Fatalf("undrawn positive residual must not be certified on the published path: %+v", solved.RunOffTerminals)
		}
	} else {
		certs := solved.RunOffTerminals
		if len(certs) != 1 || certs[0].Month != lastLiability || certs[0].Value != rawTerminal ||
			certs[0].Tolerance != tol || certs[0].CoveredThroughMonth != len(retained.LiabilityCashFlow) || certs[0].Source != "block=deal_7" {
			t.Fatalf("binding path lacks the exact raw terminal certificate: %+v", certs)
		}
	}
	// A warm run must retain identical native timing/proof artifacts.
	beforeWarm, err := Hash(filepath.Join(p.Dir, ResultsFolder))
	if err != nil {
		t.Fatal(err)
	}
	warm, err := p.Run(ctx)
	if err != nil || len(warm.Open) > 0 || len(warm.Failed) > 0 {
		t.Fatalf("warm natural run: %+v %v", warm, err)
	}
	afterWarm, err := Hash(filepath.Join(p.Dir, ResultsFolder))
	if err != nil || beforeWarm != afterWarm {
		t.Fatalf("warm path evidence changed: %s %s %v", beforeWarm, afterWarm, err)
	}
	if err := p.Sign("tester"); err != nil {
		t.Fatal(err)
	}
	verified, err := folder.Verify(ctx, "2026-01-31")
	if err != nil || len(verified.Differ) > 0 {
		inputs, _ := p.Inputs()
		op, _ := folder.opening(p.Meta, inputs, nil)
		scratch := t.TempDir()
		_, diagnosticErr := folder.execute(ctx, p, scratch, p.Meta, inputs, "", op)
		name := rungraph.FileName(id) + ".scalars.yaml"
		t.Fatalf("verify %+v %v, diagnostic %v\nORIGINAL\n%s\nREPLAY\n%s", verified, err, diagnosticErr, readText(t, filepath.Join(p.Dir, ResultsFolder, name)), readText(t, filepath.Join(scratch, ResultsFolder, name)))
	}
	signedPath := filepath.Join(p.Dir, ResultsFolder, rungraph.FileName(id), "path.csv")
	pathBody := readText(t, signedPath)
	write(t, signedPath, strings.Replace(pathBody, "\n0,", "\n0,1", 1))
	if verified, err := folder.Verify(ctx, "2026-01-31"); err == nil && len(verified.Differ) == 0 {
		t.Fatal("tampered binding path verified")
	}
	write(t, signedPath, pathBody)
	// Monthly producer coverage is signed too, including points between the
	// public annual grid; a finite change must fail cold Verify.
	signedScalar := filepath.Join(p.Dir, ResultsFolder, rungraph.FileName(id)+".scalars.yaml")
	scalarBody := readText(t, signedScalar)
	var temporal map[string]any
	if err := yaml.Unmarshal([]byte(scalarBody), &temporal); err != nil {
		t.Fatal(err)
	}
	covered := temporal["monthly_path"].([]any)
	value, ok := covered[1].(float64)
	if !ok {
		if integer, integerOK := covered[1].(uint64); integerOK {
			value = float64(integer)
		} else if integer, integerOK := covered[1].(int64); integerOK {
			value = float64(integer)
		} else {
			t.Fatalf("unexpected monthly numeric type %T", covered[1])
		}
	}
	covered[1] = value + 1
	tampered, err := yaml.Marshal(temporal)
	if err != nil {
		t.Fatal(err)
	}
	write(t, signedScalar, string(tampered))
	if verified, err := folder.Verify(ctx, p.Date); err == nil && len(verified.Differ) == 0 {
		t.Fatal("tampered monthly proof verified")
	}
	write(t, signedScalar, scalarBody)
	// Scenario values and names are signed, not a disposable display cache.
	signedCSV := filepath.Join(p.Dir, ResultsFolder, rungraph.FileName(id), "scenarios.csv")
	body := readText(t, signedCSV)
	write(t, signedCSV, strings.Replace(body, "(a) base", "tampered base", 1))
	if verified, err := folder.Verify(ctx, "2026-01-31"); err == nil && len(verified.Differ) == 0 {
		t.Fatal("tampered scenario names verified")
	}
	write(t, signedCSV, body)
	write(t, model.Projection, strings.Replace(readText(t, model.Projection), "valuation_date: 2026-01-31", "valuation_date: 2026-04-30", 1))
	next, err := folder.New(model, "2026-04-30", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	nextRun, err := next.Run(ctx)
	if err != nil || len(nextRun.Open) > 0 || len(nextRun.Failed) > 0 {
		t.Fatalf("second run %+v %v", nextRun, err)
	}
	if scalar(t, next.Dir, "ebs/opening_tp/block=deal_7") != scalar(t, p.Dir, "ebs/tp/block=deal_7") || scalar(t, next.Dir, "ebs/opening_tp/block=general") != scalar(t, p.Dir, "ebs/tp/block=general") {
		t.Fatal("opening balances differ from signed close")
	}
	if err := next.Sign("tester"); err != nil {
		t.Fatal(err)
	}
	if verified, err := folder.Verify(ctx, "2026-04-30"); err != nil || len(verified.Differ) != 0 {
		t.Fatalf("second period does not reproduce: %+v %v", verified, err)
	}
	_ = dir
}

func TestEBSMissingOverlayAndDeficit(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	for _, missing := range []bool{false, true} {
		t.Run(map[bool]string{false: "standalone deficit", true: "unfilled overlay"}[missing], func(t *testing.T) {
			model, setup, dir := ebsFixture(t)
			if missing {
				// The setting left blank: the solves read the program's blank
				// template (EB1a).
				delete(setup.Settings["ebs"], "sba_asset_rules")
				file := filepath.Join(dir, "reporting/setup.yaml")
				write(t, file, strings.Replace(readText(t, file), "  sba_asset_rules: sba_asset_rules.yaml\n", "  sba_asset_rules:\n", 1))
			} else {
				raw := readText(t, filepath.Join(dir, "assets/holdings.csv"))
				raw = strings.ReplaceAll(raw, "100000", "1000")
				// The ineligible holding alone would cover the requirement.
				raw = strings.Replace(raw, "excluded,fixed,25000000,25000000,25000000", "excluded,fixed,250000000,250000000,250000000", 1)
				write(t, filepath.Join(dir, "assets/holdings.csv"), raw)
			}
			p, err := open(t, setup, model).New(model, "2026-01-31", "")
			if err != nil {
				t.Fatal(err)
			}
			run, err := p.Run(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if missing {
				// A blank key keeps the segment's own assumption: the SBA is
				// computed, the information line names what was left blank,
				// and nothing blocks sign-off.
				if len(run.Open) > 0 || len(run.Failed) > 0 {
					t.Fatalf("blank overlay blocks the run %+v", run)
				}
				requirements := readText(t, filepath.Join(p.Dir, RequirementsFile))
				// Said over the program's rules and the blank template
				// together (EB2b §1.5), in plain labels: defaults are the
				// shipped tables, so not left to the segment.
				for _, want := range []string{
					"ebs · SBA asset rules: the solves used the segment's own reinvestment strategy, reinvestment spreads, transaction costs, investment expense and borrowing limit: no SBA asset rules file is given",
					"ebs · Default and downgrade costs: the BMA's Sr. Unsecured tables, method 1.B; phase-in 100% for deal_7",
				} {
					if strings.Count(requirements, want) != 1 {
						t.Fatalf("information line %q not said once:\n%s", want, requirements)
					}
				}
				if strings.Contains(requirements, "sba.asset.yaml") || strings.Contains(requirements, "sba.base.yaml") {
					t.Fatalf("the information names the program's own files:\n%s", requirements)
				}
				if len(nodeOut(t, p.Dir, "ebs/bel_sba/block=deal_7").Scalars) == 0 {
					t.Fatal("SBA BEL not computed on the segment's own assumptions")
				}
				if err := p.Sign("tester"); err != nil {
					t.Fatalf("blank overlay blocks sign-off: %v", err)
				}
				return
			}
			if len(run.Open) > 0 || len(run.Failed) > 0 {
				t.Fatalf("run %+v", run)
			}
			node := nodeOut(t, p.Dir, "ebs/standalone_deficits/entity=reinsurer_a")
			if len(node.Scalars) != 1 || node.Scalars[0].Owner != "deal_7" || node.Scalars[0].Value <= 0 {
				t.Fatalf("deficits %+v", node)
			}
			// The SBA account is the holdings the solve holds: two at
			// 1,000,000 each (the fixture's 100,000,000 holdings written
			// down), the holding with a blank SBA category (15,000,000,
			// which counts as eligible, EF1d) and no opening cash. The
			// holding marked not eligible (250,000,000) is not held by the
			// SBA, though it would cover the requirement.
			requirement := scalar(t, p.Dir, "ebs/bel/block=deal_7") + lapcForBlock(t, p.Dir, "deal_7")
			if requirement >= 2_000_000+250_000_000+15_000_000 {
				t.Fatalf("requirement %g: all holdings would not cover it", requirement)
			}
			wantDeficit := math.Max(requirement-17_000_000, 0)
			if math.Abs(node.Scalars[0].Value-wantDeficit) > 1e-9 {
				t.Fatalf("deficit %g != BEL + LapC - held 17,000,000: %g", node.Scalars[0].Value, wantDeficit)
			}
			if scalar(t, p.Dir, "ebs/tp_entity/entity=reinsurer_a") != scalar(t, p.Dir, "ebs/tp/block=deal_7")+scalar(t, p.Dir, "ebs/tp/block=general") {
				t.Fatal("deficit netted")
			}
		})
	}
}

func TestEBSStartingCurveMismatch(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model, setup, dir := ebsFixture(t)
	// The shipped plan's own set follows sba_curve (EB1a), so the mismatch
	// is a plan folder's (P10) whose market step leaves the set to a
	// snapshot declaring it on rf.
	planFile := ebsPlanFolder(t, dir)
	write(t, planFile, strings.Replace(readText(t, planFile), " shock_sets: {bma_sba: {curve: setting.sba_curve, deterministic: bma_sba}},", "", 1))
	market := filepath.Join(dir, "reporting/market.yaml")
	write(t, market, readText(t, market)+"shock_sets:\n  bma_sba: {curve: rf, deterministic: bma_sba}\n")
	path := filepath.Join(dir, "reporting/setup.yaml")
	write(t, path, strings.Replace(readText(t, path), "sba_curve: rf", "sba_curve: sa", 1))
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err = LoadValuation(set, "")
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
	if len(run.Open) == 0 || !strings.Contains(strings.Join(run.Open, "\n"), "uses curve rf, but the snapshot step selects starting curve sa") {
		t.Fatalf("mismatch requirement: %+v", run)
	}
	sa := reportResult(t, run.Report, "ebs/bel_sa/block=general")
	if sa.NotComputed != "" || len(sa.Scalars) != 1 {
		t.Fatalf("unrelated SA blocked: %+v", sa)
	}
	if err := p.Sign("tester"); err == nil {
		t.Fatal("signed mismatched SBA curve")
	}
}
