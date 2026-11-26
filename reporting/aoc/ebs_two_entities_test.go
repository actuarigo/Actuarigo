package aoc

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/actuarigo/actuarigo/scenarios/generate"
	"github.com/goccy/go-yaml"
)

// twoEntities is EB3's model (testdata/reporting/ebs_two_entities, laid over
// the EBS fixture's products and assets): two legal entities under one
// group, each with one SBA block on its own holdings and one standard block,
// and two valuations, one per entity, that give inputs only. The model
// folder holds no copy of the program's files: no regimes/ folder anywhere
// under the test's root. It returns the model folder and the model.
func twoEntities(t *testing.T) (string, period.Model) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "testdata/reporting/ebs_two_entities")
	ebs := filepath.Join(repo, "testdata/reporting/ebs")
	// The EBS fixture's products and assets, not its valuation, its filled
	// rules file, its other fixtures or its expected values.
	err = filepath.WalkDir(ebs, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(ebs, path)
		if d.IsDir() {
			if rel == "fixtures" {
				return filepath.SkipDir
			}
			return nil
		}
		if slices.Contains([]string{"README.md", "expected.yaml", "reporting/setup.yaml", "reporting/sba_asset_rules.yaml"}, filepath.ToSlash(rel)) {
			return nil
		}
		copyFile(t, path, filepath.Join(dir, rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(repo, "testdata/reporting/ebs_two_entities")
	err = filepath.WalkDir(own, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(own, path)
		if rel != "README.md" && !strings.HasPrefix(filepath.ToSlash(rel), "expected/") {
			copyFile(t, path, filepath.Join(dir, rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Company B's whole life is EB2a's two-entity fixture's: the EBS
	// fixture's with every modal premium divided by 100, so the entity's BEL
	// is positive on its own and its risk margin computes.
	copyFile(t, filepath.Join(repo, "testdata/reporting/ebs_two/inforce/wl.csv"), filepath.Join(dir, "inforce/wl.csv"))
	copyFile(t, filepath.Join(repo, "tables/USA_Mortality/2015_preneed_basic_alb.csv"), filepath.Join(root, "tables/USA_Mortality/2015_preneed_basic_alb.csv"))
	// The model's file: the EBS fixture's, listing the two valuations, with
	// Company B's FDA line and its portfolio added.
	proj := filepath.Join(dir, "projection.yaml")
	raw := ebsRead(t, proj)
	for _, r := range [][2]string{
		{"valuations: [{name: ebs, file: reporting/setup.yaml}]\n", "valuations:\n  - {name: reinsurer_a_ebs, file: reporting/re.yaml}\n  - {name: company_b_ebs, file: reporting/life.yaml}\n"},
		{"  - name: term\n", "  - name: fda_life\n    product: fda\n    inforce: inforce/fda_life.csv\n    inforce_layout: inforce/fda.yaml\n    assumptions: fda_life.yaml\n" +
			"  - name: fda_std\n    product: fda\n    inforce: inforce/fda_std.csv\n    inforce_layout: inforce/fda.yaml\n    assumptions: fda_life.yaml\n  - name: term\n"},
		{"asset_strategies:", "  - name: fw_8\n    assumptions: assets/assumptions.yaml\n    classes:\n      - {name: fw_8, file: assets/holdings_life.csv, layout: assets/layout.yaml, assumptions: assets/class_assumptions.yaml}\nasset_strategies:"},
	} {
		if strings.Count(raw, r[0]) != 1 {
			t.Fatalf("the EBS fixture's projection file has changed: %q", r[0])
		}
		raw = strings.Replace(raw, r[0], r[1], 1)
	}
	write(t, proj, raw)
	return dir, period.Model{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: filepath.Join(dir, "financials.yaml")}
}

// twoFolder opens the model's valuation name, with the analysis of change.
func twoFolder(t *testing.T, m period.Model, name string) *period.Folder {
	t.Helper()
	set, err := projection.LoadSettings(m.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, name)
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, m.Projection, period.Options{Version: "test", Workers: 2, Ladder: Runner{}})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// twoClose creates a close of f and runs it.
func twoClose(t *testing.T, f *period.Folder, m period.Model, date, prior string) (*period.Period, *period.RunResult) {
	t.Helper()
	p, err := f.New(m, date, prior)
	if err != nil {
		t.Fatalf("new %s: %v", date, err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatalf("run %s: %v", date, err)
	}
	return p, res
}

// twoValuation is one of the fixture's valuations: its name, its file, its
// entity, the block it values by the SBA (on its segment's holdings) and
// its standard block, sigma, its horizon and its rules file.
type twoValuation struct {
	name, file, entity, sba, standard string
	sigma                             float64
	horizon                           int
	rules                             string
	ownRate                           bool // an eligible holding carries its own default rate
}

var twoValuations = []twoValuation{
	{"reinsurer_a_ebs", "reporting/re.yaml", "reinsurer_a", "deal_7", "general_re", 0.10, 30, "reporting/rules_re.yaml", false},
	{"company_b_ebs", "reporting/life.yaml", "company_b", "annuity_life", "general_life", 0.08, 40, "reporting/rules_life.yaml", true},
}

// filesUnder are the files under dir, relative to it, slashed.
func filesUnder(t *testing.T, dir string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		out[filepath.ToSlash(rel)] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// closeInformation are a close's information lines (requirements.yaml).
func closeInformation(t *testing.T, p *period.Period) []string {
	t.Helper()
	var rf struct {
		Information []string `yaml:"information"`
	}
	if err := yaml.Unmarshal([]byte(ebsRead(t, filepath.Join(p.Dir, period.RequirementsFile))), &rf); err != nil {
		t.Fatal(err)
	}
	return rf.Information
}

// perScenario are a solve node's nine required values.
func perScenario(t *testing.T, rep *rungraph.Report, id string) []float64 {
	t.Helper()
	r := ebsResult(t, rep, id)
	if r.Solve == nil || !r.Solve.Settled || len(r.Solve.PerScenario) != 9 {
		t.Fatalf("%s: %+v", id, r.Solve)
	}
	return r.Solve.PerScenario
}

// setFiles materialise the scenario set a close's node built, from the
// run store's blobs, into a folder of their own; it returns the layout.
func setFiles(t *testing.T, f *period.Folder, rep *rungraph.Report, id, base string) string {
	t.Helper()
	r := ebsResult(t, rep, id)
	if len(r.Files) != 2 {
		t.Fatalf("%s: files %v", id, r.Files)
	}
	st, err := store.Open(f.StoreDir)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for i, ext := range []string{".yaml", ".csv"} {
		rc, err := st.Open(r.Files[i])
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, base+ext), string(raw))
	}
	return filepath.Join(dir, base+".yaml")
}

// directSolve is the asset-side solve of a valuation's SBA block, typed out
// by hand rather than through the plan: the block's segment's holdings but
// those marked not eligible, solved by run-off over the close's nine
// scenarios under an asset overlay that states EB1b's keys itself (the
// shipped Sr. Unsecured tables by method 1.B, replacing every holding's own
// rate) beside the valuation's own rules, no borrowing; its lines' values
// projected on each scenario, under the stress file when one is given. It
// returns the nine required values.
func directSolve(t *testing.T, m *runner.Model, v twoValuation, dir, set, stress string, replaces bool) []float64 {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	tables := filepath.Join(repo, "regimes/ebs/tables")
	rules := ebsRead(t, filepath.Join(dir, v.rules))
	_, replace, ok := strings.Cut(rules, "replace:\n")
	if !ok {
		t.Fatalf("%s has no replace:", v.rules)
	}
	replace = strings.ReplaceAll(replace, "../assets/spreads.csv", filepath.Join(dir, "assets/spreads.csv"))
	overlay := write(t, filepath.Join(t.TempDir(), "typed_out.yaml"), "format_version: 1\nasset_overlay: typed_out\nforbid: [borrowing]\nreplace:\n"+
		"  defaults:\n    method: nominal_by_year\n"+
		"    expected_loss_table: "+filepath.Join(tables, "dd_sr_unsecured_expected_loss.csv")+"\n"+
		"    downgrade_table: "+filepath.Join(tables, "dd_sr_unsecured_downgrade.csv")+"\n"+
		"    rating_columns: "+filepath.Join(tables, "dd_rating_columns.csv")+"\n"+
		"    replaces_holding_rates: "+strconv.FormatBool(replaces)+"\n"+replace)
	ov, err := assets.LoadOverlay(overlay)
	if err != nil {
		t.Fatal(err)
	}
	var block *projection.Block
	for i := range m.Structure().Blocks {
		if m.Structure().Blocks[i].Name == v.sba {
			block = &m.Structure().Blocks[i]
		}
	}
	if block == nil {
		t.Fatalf("no block %s", v.sba)
	}
	ctx := context.Background()
	// Told the EBS plan's blank solve tolerance, 1,000 (PF3), as the close is.
	bs := runner.BlockSolve{Block: v.sba, Scenarios: []int{1, 2, 3, 4, 5, 6, 7, 8, 9}, Target: assets.RunOffSet{Tolerance: 1000}, Overlay: ov, Interest: set, Sensitivity: stress,
		Recovery: runner.EarnedRecoveryMidpointAfterLimit, HoldingsFilter: &assets.HoldingsFilter{Field: "sba_category", Drop: []string{"not_eligible"}}}
	for _, s := range bs.Scenarios {
		values := map[string]*runner.LineValue{}
		for _, line := range block.Lines {
			coupled, err := m.ReadsPool(runner.LineRun{Line: line})
			if err != nil {
				t.Fatal(err)
			}
			if coupled {
				continue // the solve projects it on each pass
			}
			r := runner.LineRun{Line: line, Sensitivity: stress}
			if reads, err := m.ReadsScenarios(line); err != nil {
				t.Fatal(err)
			} else if reads {
				r.Interest, r.Scenario = set, s
			}
			lv, err := m.ProjectLine(ctx, r)
			if err != nil {
				t.Fatal(err)
			}
			values[line] = lv
		}
		bs.Results = append(bs.Results, values)
	}
	out, err := m.SolveBlock(ctx, bs)
	if err != nil || !out.Settled {
		t.Fatalf("direct solve of %s under %q: %v %s", v.sba, stress, err, out.Reason)
	}
	return out.PerScenario
}

// lapseStress is a stress file of the main lapse scale times x (a
// sensitivities file of one sensitivity over every product), typed by hand.
func lapseStress(t *testing.T, name, x string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, name+".lines.yaml"), "format_version: 2\nlapse: {scalar: {times: "+x+"}}\n")
	return write(t, filepath.Join(dir, name+".yaml"), "format_version: 2\nsensitivities:\n  - {name: "+name+", all_lines: "+name+".lines.yaml}\n")
}

func maxOf(xs []float64) float64 {
	m := math.Inf(-1)
	for _, x := range xs {
		m = math.Max(m, x)
	}
	return m
}

func closeTo(a, b float64) bool { return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(b)) }

// forwardPath is the generators' forward path of the fixture's risk-free
// curve (rf) over years: the scenario file the standard approach's cash
// flows should run on, written by the generator itself.
func forwardPath(t *testing.T, years int) string {
	t.Helper()
	cfgFile := write(t, filepath.Join(t.TempDir(), "fwd.yaml"), fmt.Sprintf("format_version: 1\ngenerator: forward\nmonths: %d\nvaluation_date: 2026-01-31\n"+
		"starting_curve: {values: {3m: 0.025, 1y: 0.03, 5y: 0.035, 10y: 0.04, 30y: 0.045}}\nforward: {shifts: [0]}\noutput: {interest: out/fwd.yaml}\n", 12*years))
	cfg, err := generate.Load(cfgFile)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := generate.Run(context.Background(), cfg, generate.Options{Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	return sum.Interest
}

// standardHandRun is a standard block's BEL by hand: its lines projected on
// the forward path, their net outgo discounted at the sa curve's spots.
func standardHandRun(t *testing.T, m *runner.Model, dir, block, path string, years int) float64 {
	t.Helper()
	snapshot, err := scenarios.LoadSnapshot(filepath.Join(dir, "reporting/market.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	curve, err := snapshot.Curve("sa")
	if err != nil {
		t.Fatal(err)
	}
	spots, err := curve.SpotsTo(12 * years)
	if err != nil {
		t.Fatal(err)
	}
	pv := 0.0
	for _, b := range m.Structure().Blocks {
		if b.Name != block {
			continue
		}
		for _, line := range b.Lines {
			lv, err := m.ProjectLine(context.Background(), runner.LineRun{Line: line, Interest: path, Scenario: 1})
			if err != nil {
				t.Fatal(err)
			}
			for month, flow := range lv.NetCashFlows() {
				pv -= flow / math.Pow(1+spots[month+1], float64(month+1)/12)
			}
		}
	}
	return pv
}

// unvetted is the notice every EBS output carries.
const unvetted = yamlx.UnvettedNote

// EB3 §1: a model that holds only inputs. Two entities, each in its own
// valuation (horizons 30 and 40 years), at a first close: nothing of the
// program's is written into the model's folder; the lapse stresses run at
// 1.40 and 0.60 and lapse cost is the larger floored loss × sigma / 0.40;
// the SBA solves are the shipped tables by method 1.B, as a direct solve
// with EB1b's keys typed out; the standard block projects on the risk-free
// curve's forward path and discounts at its own curve; the close's
// information is what testdata/reporting/ebs_two_entities/expected holds,
// each line once; every output carries the unvetted notice.
func TestEBSTwoEntities(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	dir, m := twoEntities(t)
	root := filepath.Dir(filepath.Dir(filepath.Dir(dir)))
	supplied := filesUnder(t, root)
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range twoValuations {
		t.Run(v.name, func(t *testing.T) {
			f := twoFolder(t, m, v.name)
			p, res := twoClose(t, f, m, "2026-01-31", "")
			if len(res.Open) > 0 || len(res.Failed) > 0 {
				t.Fatalf("open %v failed %v", res.Open, res.Failed)
			}
			rep := res.Report

			// 1. Nothing the user did not supply: outside the run store and
			// the valuations' closes, the files are the user's.
			model := "testdata/reporting/ebs_two_entities/"
			for file := range filesUnder(t, root) {
				inStore := strings.HasPrefix(file, model+"store/")
				if !inStore && !supplied[file] && !strings.HasPrefix(file, model+"reporting/re_closes/") && !strings.HasPrefix(file, model+"reporting/life_closes/") {
					t.Errorf("%s: written into the model's folder", file)
				}
				if inStore {
					continue
				}
				for _, part := range strings.Split(file, "/") {
					if part == "regimes" || part == "stresses" || part == "sba.asset.yaml" || part == "sba.base.yaml" {
						t.Errorf("%s: the program's files in the model's folder", file)
					}
				}
			}

			// 2 and 3. The nine required values, base and both stresses,
			// against a direct solve with EB1b's keys typed out and the
			// stresses typed by hand at 1.40 and 0.60.
			preview, err := compile.PreviewModel(runner.Options{Projection: m.Projection, Reserves: "none", Nonforfeiture: "none", Financials: m.Financials, Workers: 2}, "2026-01-31", v.horizon)
			if err != nil {
				t.Fatal(err)
			}
			set := setFiles(t, f, rep, "ebs/scenarios=market.shocks", "market_shocks")
			id := "ebs/bel_sba/block=" + v.sba
			required := map[string]float64{}
			for _, c := range []struct{ name, node, stress string }{
				{"base", id, ""},
				{"up", "ebs/lapse/stress=lapse_up/block=" + v.sba, lapseStress(t, "up", "1.4")},
				{"down", "ebs/lapse/stress=lapse_down/block=" + v.sba, lapseStress(t, "down", "0.6")},
			} {
				got, want := perScenario(t, rep, c.node), directSolve(t, preview, v, dir, set, c.stress, true)
				for k := range want {
					if got[k] != want[k] {
						t.Errorf("%s scenario %d: the close's required value %.17g, the direct solve's %.17g", c.name, k+1, got[k], want[k])
					}
				}
				required[c.name] = maxOf(want)
			}
			if bel := ebsResult(t, rep, id).Scalars[0].Value; bel != required["base"] {
				t.Errorf("SBA BEL %.17g, the direct solve's greatest %.17g", bel, required["base"])
			}
			// Holding l1 carries its own default rate (0.3%): the tables set
			// it aside. A direct solve that keeps holdings' own rates gives
			// other values, so the check above sees the setting aside.
			if v.ownRate {
				kept := directSolve(t, preview, v, dir, set, "", false)
				if slices.Equal(kept, perScenario(t, rep, id)) {
					t.Error("the holding's own default rate moves nothing: the test cannot see it set aside")
				}
				if line := "ebs · SBA asset rules for " + v.sba + ": 1 holding carries its own default rate; the default cost tables are used instead"; !slices.Contains(closeInformation(t, p), line) {
					t.Errorf("no line %q", line)
				}
			}
			up, down := math.Max(required["up"]-required["base"], 0), math.Max(required["down"]-required["base"], 0)
			lapc := ebsResult(t, rep, "ebs/lapc/block="+v.sba).Scalars[0].Value
			if want := math.Max(up, down) * v.sigma / 0.40; !closeTo(lapc, want) || want == 0 {
				t.Errorf("lapse cost %.17g, the larger floored loss (up %.17g, down %.17g) × %v / 0.40 = %.17g", lapc, up, down, v.sigma, want)
			}

			// 4. The standard block: its lines hand-run on the generators'
			// forward path of the risk-free curve, discounted at sa.
			fwd := forwardPath(t, v.horizon)
			if got, want := ebsResult(t, rep, "ebs/bel/block="+v.standard).Scalars[0].Value, standardHandRun(t, preview, dir, v.standard, fwd, v.horizon); !closeTo(got, want) {
				t.Errorf("standard BEL %.17g, hand-run on the forward path at sa %.17g", got, want)
			}

			// 5. The close's information: each line once, as frozen.
			info := closeInformation(t, p)
			seen := map[string]bool{}
			for _, l := range info {
				if seen[l] {
					t.Errorf("said twice: %q", l)
				}
				seen[l] = true
			}
			frozen := filepath.Join(repo, "testdata/reporting/ebs_two_entities/expected/information_"+v.name+".txt")
			if os.Getenv("EB3_RECORD") != "" {
				write(t, frozen, strings.Join(info, "\n")+"\n")
			}
			if want := strings.Split(strings.TrimSuffix(ebsRead(t, frozen), "\n"), "\n"); !slices.Equal(info, want) {
				t.Errorf("information\n%s\nwant\n%s", strings.Join(info, "\n"), strings.Join(want, "\n"))
			}
			for _, want := range []string{
				"ebs · Default and downgrade costs: the BMA's Sr. Unsecured tables, method 1.B; phase-in 100% for " + v.sba,
				"ebs · SBA asset rules: the solves used the segment's own investment expense: the SBA asset rules file " + filepath.Base(v.rules) + " leaves them blank",
				unvetted,
			} {
				if !seen[want] {
					t.Errorf("no line %q", want)
				}
			}
			// A product with 1% or more in force at the horizon is said once;
			// one with less is not.
			horizonSaid := 0
			for _, b := range preview.Structure().Blocks {
				if b.Entity != v.entity {
					continue
				}
				for _, line := range b.Lines {
					if coupled, _ := preview.ReadsPool(runner.LineRun{Line: line}); coupled {
						continue // valued by its solve
					}
					said := false
					for _, l := range info {
						said = said || strings.HasPrefix(l, line+": ") && strings.Contains(l, "still in force at the horizon")
					}
					lv, err := preview.ProjectLine(context.Background(), runner.LineRun{Line: line, Interest: fwd, Scenario: 1})
					if err != nil {
						t.Fatal(err)
					}
					_, warn, _, err := preview.Horizon(lv)
					if err != nil {
						t.Fatal(err)
					}
					if warn != said {
						t.Errorf("%s: 1%% or more in force at the horizon %v, said %v", line, warn, said)
					}
					if said {
						horizonSaid++
					}
				}
			}
			t.Logf("%d horizon lines: %s", horizonSaid, strings.Join(info, " | "))

			// 6. Every output carries the notice.
			for file := range filesUnder(t, filepath.Join(p.Dir, "results")) {
				if !strings.Contains(ebsRead(t, filepath.Join(p.Dir, "results", file)), unvetted) {
					t.Errorf("results/%s does not say %q", file, unvetted)
				}
			}
		})
	}
}

// closeKeys are the node keys in a close's results.
func closeKeys(t *testing.T, dir string) map[string]bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(rungraph.ResultsFolder(dir), "*.scalars.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, f := range files {
		for _, ln := range strings.Split(ebsRead(t, f), "\n") {
			// A node's key, and its monthly tier's LCF entry.
			if k, ok := strings.CutPrefix(ln, "key: "); ok {
				out[strings.TrimSpace(k)] = true
			}
			if k, ok := strings.CutPrefix(strings.TrimSpace(ln), "lcf: "); ok {
				out[strings.TrimSpace(k)] = true
			}
		}
	}
	// The entries its solves' coupled passes stored (period.StoredFile).
	if raw, err := os.ReadFile(filepath.Join(dir, period.StoredFile)); err == nil {
		for _, k := range strings.Fields(string(raw)) {
			out[k] = true
		}
	}
	return out
}

// storedKeys are the run store's LCF entries and node cache entries, by key.
func storedKeys(t *testing.T, storeDir string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, pattern := range []string{"lcf/*/*.gob.gz", "nodes/*/*/*.gob.gz"} {
		files, err := filepath.Glob(filepath.Join(storeDir, pattern))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			out[strings.TrimSuffix(filepath.Base(f), ".gob.gz")] = true
		}
	}
	return out
}

// closeHashes are the SIGNED hashes of a folder's closes.
func closeHashes(t *testing.T, f *period.Folder) map[string]string {
	t.Helper()
	list, err := f.List()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, s := range list {
		p, err := f.Get(s.Date)
		if err != nil {
			t.Fatal(err)
		}
		if h, err := p.Signed(); err == nil {
			out[s.Date] = h
		}
	}
	return out
}

// closeValues are a signed close's balances by entity, block and name.
func closeValues(t *testing.T, label string, p *period.Period) map[string]float64 {
	t.Helper()
	rows, err := period.ReadBalances(filepath.Join(p.Dir, period.BalancesFile))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, r := range rows {
		member := r.Entity
		if r.Block != "" {
			member = r.Block
		}
		out[label+"."+member+"."+r.Name] = r.Value
	}
	return out
}

// sign signs a run close and returns it as signed.
func signClose(t *testing.T, f *period.Folder, p *period.Period) *period.Period {
	t.Helper()
	if err := p.Sign("EB3 tester"); err != nil {
		t.Fatalf("sign %s: %v", p.Date, err)
	}
	signed, err := f.Get(p.Date)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func verified(t *testing.T, f *period.Folder, date string) {
	t.Helper()
	v, err := f.Verify(context.Background(), date)
	if err != nil || len(v.Differ) > 0 {
		t.Errorf("verify %s %s: %+v %v", filepath.Base(f.Dir), date, v, err)
	}
}

// edit replaces old by new, once, in the file at path.
func edit(t *testing.T, path, old, new string) {
	t.Helper()
	raw := ebsRead(t, path)
	if strings.Count(raw, old) != 1 {
		t.Fatalf("%s does not hold %q once", path, old)
	}
	write(t, path, strings.Replace(raw, old, new, 1))
}

// EB3 §2 (D2): the two entities close on their own timetables. Reinsurer A
// (A) closes January and April and signs both; Company B (B) creates its
// January later, runs it without its modified ECR (one requirement open)
// and keeps it open while A's April is created on A's signed January, runs
// with the analysis of change, a downgrade phase-in of 0.6 typed in A's
// valuation between the closes, and signs. Then B's ECR is entered, B signs,
// re-opens with a reason and signs again: A's closes do not move and every
// close verifies. Retention keeps what B's open close needs and sweeps what
// only A's older close referenced. The values are frozen in
// testdata/reporting/ebs_two_entities/expected/values.yaml.
func TestEBSTwoEntitiesTimetables(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	dir, m := twoEntities(t)
	a, b := twoFolder(t, m, "reinsurer_a_ebs"), twoFolder(t, m, "company_b_ebs")
	life, re := filepath.Join(dir, "reporting/life.yaml"), filepath.Join(dir, "reporting/re.yaml")
	values := map[string]float64{}
	put := func(v map[string]float64) {
		for k, x := range v {
			values[k] = x
		}
	}

	// 1. A's first close, run and signed.
	aJan, res := twoClose(t, a, m, "2026-01-31", "")
	if len(res.Open) > 0 || len(res.Failed) > 0 {
		t.Fatalf("A's January: open %v failed %v", res.Open, res.Failed)
	}
	aJan = signClose(t, a, aJan)
	put(closeValues(t, "re_2026_01", aJan))
	janKeys := closeKeys(t, aJan.Dir)
	verified(t, a, "2026-01-31")
	// B's first close, later, its modified ECR left out: one requirement.
	const ecr = "    # Synthetic capital inputs, not regulatory assumptions.\n    ecr: {entities: {company_b: 3000}}\n"
	edit(t, life, ecr, "")
	bJan, res := twoClose(t, b, m, "2026-01-31", "")
	if len(res.Open) != 1 || len(res.Failed) > 0 || !strings.Contains(res.Open[0], "ecr") {
		t.Fatalf("B's January without its ECR: open %v failed %v", res.Open, res.Failed)
	}
	if err := bJan.Sign("EB3 tester"); err == nil {
		t.Fatal("B's January signed with its ECR outstanding")
	}

	// 2 and 5. The downgrade phase-in typed in A's valuation between its
	// closes; A's April on A's signed January, with the analysis of change.
	edit(t, re, "  coc_rate: 0.06\n", "  coc_rate: 0.06\n  dd_downgrade_share: {blocks: {deal_7: 0.6}}\n")
	aApr, res := twoClose(t, a, m, "2026-04-30", "2026-01-31")
	if len(res.Open) > 0 || len(res.Failed) > 0 {
		t.Fatalf("A's April: open %v failed %v", res.Open, res.Failed)
	}
	if info := strings.Join(closeInformation(t, aApr), "\n"); !strings.Contains(info, "phase-in 60% for deal_7") || !strings.Contains(info, "carried from 31 Jan 2026") {
		t.Errorf("A's April information:\n%s", info)
	}
	movements := ebsRead(t, filepath.Join(aApr.Dir, period.MovementsFile))
	rows, err := csv.NewReader(strings.NewReader(movements)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	// The phase-in is A's valuation's setting: it moves deal_7's SBA BEL on
	// the model and methodology changes row, down (less downgrade cost).
	moved := map[string]float64{}
	for _, row := range rows[1:] {
		if row[2] == "deal_7" && row[4] == "bel" {
			x, err := strconv.ParseFloat(row[7], 64)
			if err != nil {
				t.Fatal(err)
			}
			moved[row[5]] = x
			t.Logf("deal_7 BEL %s (%s): %s %s", row[5], row[6], row[7], row[9])
		}
	}
	if moved[ModelSetup] >= 0 {
		t.Errorf("the phase-in of 0.6 does not lower deal_7's BEL on the %s row: %v", ModelSetup, moved)
	}
	if p, err := b.Get("2026-01-31"); err != nil || !p.Open() {
		t.Fatalf("B's January is not open while A's April runs: %v", err)
	}
	storedBefore := storedKeys(t, a.StoreDir)
	aApr = signClose(t, a, aApr)
	put(closeValues(t, "re_2026_04", aApr))
	// A's SIGNED hashes from here on: B's ECR, run, sign-off, re-open and
	// second sign-off do not move them.
	hashes := closeHashes(t, a)
	if len(hashes) != 2 {
		t.Fatalf("A's signed closes %v", hashes)
	}
	// A's January still verifies on a share of 1, though A's valuation now
	// says 0.6.
	verified(t, a, "2026-01-31")

	// 4. Retention after A's April signs: B's open close projects no line
	// again; what only A's January referenced is swept.
	before := runner.EngineRuns()
	if _, err := bJan.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := runner.EngineRuns() - before; n != 0 {
		t.Errorf("B's open close projected %d lines again after A's April signed", n)
	}
	kept := closeKeys(t, aApr.Dir)
	for k := range closeKeys(t, bJan.Dir) {
		kept[k] = true
	}
	stored := storedKeys(t, a.StoreDir)
	swept := 0
	for k := range janKeys {
		switch {
		case kept[k] && storedBefore[k] && !stored[k]:
			t.Errorf("%s: A's April or B's open January references it, and it was swept", k)
		case !kept[k] && stored[k]:
			t.Errorf("%s: only A's older January references it, and it was kept", k)
		case !kept[k] && storedBefore[k]:
			swept++
		}
	}
	if swept == 0 {
		t.Error("A's April's sign-off swept nothing of A's January")
	}

	// 3. B's ECR entered: B runs and signs; then re-opens with a reason and
	// signs again. A's closes do not move.
	edit(t, life, "    market: market.yaml\n", "    market: market.yaml\n"+ecr)
	if err := bJan.Refresh(nil); err != nil {
		t.Fatal(err)
	}
	if res, err = bJan.Run(context.Background()); err != nil || len(res.Open) > 0 || len(res.Failed) > 0 {
		t.Fatalf("B's January with its ECR: %+v %v", res, err)
	}
	bJan = signClose(t, b, bJan)
	verified(t, b, "2026-01-31")
	put(closeValues(t, "life_2026_01", bJan))
	if _, err := b.Reopen("2026-01-31", "EB3: a second look at Company B's January"); err != nil {
		t.Fatal(err)
	}
	if bJan, err = b.Get("2026-01-31"); err != nil {
		t.Fatal(err)
	}
	if res, err = bJan.Run(context.Background()); err != nil || len(res.Open) > 0 || len(res.Failed) > 0 {
		t.Fatalf("B's re-opened January: %+v %v", res, err)
	}
	bJan = signClose(t, b, bJan)
	if again := closeValues(t, "life_2026_01", bJan); !maps.Equal(again, closeValuesOf(values, "life_2026_01")) {
		t.Errorf("B's January re-signed moved: %v, was %v", again, closeValuesOf(values, "life_2026_01"))
	}
	if got := closeHashes(t, a); !maps.Equal(got, hashes) {
		t.Errorf("A's SIGNED hashes moved when B re-opened and signed: %v, then %v", hashes, got)
	}
	verified(t, a, "2026-01-31")
	verified(t, a, "2026-04-30")
	verified(t, b, "2026-01-31")

	// 4. Everything signed: the store holds no stored projection (and no
	// node cache entry) that a kept close (each valuation's last signed
	// one) does not name: its results' keys and monthly entries, and the
	// coupled passes its solves stored (period.StoredFile). No projection
	// output is protected here.
	kept = closeKeys(t, aApr.Dir)
	for k := range closeKeys(t, bJan.Dir) {
		kept[k] = true
	}
	unnamed := 0
	for k := range storedKeys(t, a.StoreDir) {
		if !kept[k] {
			unnamed++
			if janKeys[k] {
				t.Errorf("%s: only A's older January names it, and it is still stored", k)
			}
		}
	}
	if unnamed != 0 {
		t.Errorf("%d stored entries no kept close names", unnamed)
	}

	// The frozen values.
	frozen, err := filepath.Abs("../../testdata/reporting/ebs_two_entities/expected/values.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("EB3_RECORD") != "" {
		var b strings.Builder
		b.WriteString("# EB3 §2: the two entities' signed closes (balances.csv), frozen by TestEBSTwoEntitiesTimetables.\n")
		b.WriteString("# Synthetic, unvetted, not a BMA return.\n")
		for _, k := range slices.Sorted(maps.Keys(values)) {
			fmt.Fprintf(&b, "%s: %s\n", k, strconv.FormatFloat(values[k], 'g', -1, 64))
		}
		write(t, frozen, b.String())
	}
	want := map[string]float64{}
	for _, ln := range strings.Split(ebsRead(t, frozen), "\n") {
		k, v, ok := strings.Cut(ln, ": ")
		if !ok || strings.HasPrefix(ln, "#") {
			continue
		}
		x, err := strconv.ParseFloat(v, 64)
		if err != nil {
			t.Fatal(err)
		}
		want[k] = x
	}
	if !maps.Equal(values, want) {
		for _, k := range slices.Sorted(maps.Keys(want)) {
			if values[k] != want[k] {
				t.Errorf("%s: %.17g, frozen %.17g", k, values[k], want[k])
			}
		}
		if len(values) != len(want) {
			t.Errorf("%d values, %d frozen", len(values), len(want))
		}
	}
}

// closeValuesOf are the values of one close's label.
func closeValuesOf(values map[string]float64, label string) map[string]float64 {
	out := map[string]float64{}
	for k, v := range values {
		if strings.HasPrefix(k, label+".") {
			out[k] = v
		}
	}
	return out
}
