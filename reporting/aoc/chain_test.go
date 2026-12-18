package aoc

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// The steps of a close that read the analysis of change (IF1b), proven on
// the chain test plan (testdata/reporting/plans/chain/plan.yaml) over the
// thin slice's lines: carried = carried@opening × 1.01 + (pv@non_economic −
// pv@experience_liability) + (pv@new_business − pv@expected).

// The dates of the chain's three closes.
const (
	chainD1 = "2026-01-31"
	chainD2 = "2026-04-30"
	chainD3 = "2026-07-31"
)

// chainCarried is the chain plan's test-only compose: absent reads are 0.
func chainCarried(reads []compile.Read, _ map[string]any) (float64, error) {
	v := func(i int) float64 {
		if reads[i].Absent != "" {
			return 0
		}
		return reads[i].Value
	}
	return v(0)*1.01 + (v(1) - v(2)) + (v(3) - v(4)), nil
}

// registerChainCarried registers chain_carried for the test.
func registerChainCarried(t *testing.T) {
	t.Helper()
	undo, err := compile.RegisterReadsFunction(compile.ReadsFunction{Spec: plan.FuncSpec{Name: "chain_carried", TakesAbsent: true}, Run: chainCarried})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(undo)
}

// chainModel is the thin slice with the chain plan as its one valuation's
// basis, its periods opened with the ladder hook.
type chainModel struct {
	dir    string // the model folder
	model  period.Model
	folder *period.Folder
}

// newChainModel copies the thin slice and the plan (plan replaces the
// frozen plan's text when given) into a scratch folder.
func newChainModel(t *testing.T, planText string, files map[string]string) *chainModel {
	t.Helper()
	registerChainCarried(t)
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	m := filepath.Join(root, "testdata", "reporting", "thin_slice")
	if err := os.CopyFS(m, os.DirFS(filepath.Join(repo, "testdata", "reporting", "thin_slice"))); err != nil {
		t.Fatal(err)
	}
	copyFile(t, filepath.Join(repo, "tables", "USA_Mortality", "2015_preneed_basic_alb.csv"), filepath.Join(root, "tables", "USA_Mortality", "2015_preneed_basic_alb.csv"))
	if planText == "" {
		raw, err := os.ReadFile(filepath.Join(repo, "testdata", "reporting", "plans", "chain", "plan.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		planText = string(raw)
	}
	write(t, filepath.Join(m, "regimes", "chain", "plan.yaml"), planText)
	for rel, body := range files {
		write(t, filepath.Join(m, rel), body)
	}
	write(t, filepath.Join(m, "reporting", "chain.yaml"), "format_version: 1\nbasis: ../regimes/chain\nhorizon_years: 15\ncloses: periods\n")
	c := &chainModel{dir: m}
	c.edit(t, "projection.yaml", "valuations: [{name: ebs, file: reporting/setup.yaml}]", "valuations: [{name: chain, file: reporting/chain.yaml}]")
	c.model = period.Model{Projection: filepath.Join(m, "projection.yaml"), Nonforfeiture: "none", Financials: "none",
		Files: map[string][]string{"market": {filepath.Join(m, "reporting", "market.yaml")}}}
	set, err := projection.LoadSettings(c.model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	if c.folder, err = period.Open(setup, c.model.Projection, period.Options{Version: "test", Workers: 1, Ladder: Runner{}}); err != nil {
		t.Fatal(err)
	}
	return c
}

// edit replaces old by new in the model folder's file rel.
func (c *chainModel) edit(t *testing.T, rel, old, new string) {
	t.Helper()
	path := filepath.Join(c.dir, rel)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), old) {
		t.Fatalf("%s has no %q", rel, old)
	}
	write(t, path, strings.Replace(string(raw), old, new, 1))
}

// at moves the model and its market snapshot to a close's date.
func (c *chainModel) at(t *testing.T, from, to string) {
	t.Helper()
	c.edit(t, "projection.yaml", "valuation_date: "+from, "valuation_date: "+to)
	c.edit(t, filepath.Join("reporting", "market.yaml"), "valuation_date: "+from, "valuation_date: "+to)
}

// open makes a close (prior "" for a first close) and runs it; it must
// have nothing open.
func (c *chainModel) open(t *testing.T, date, prior string) (*period.Period, *period.RunResult) {
	t.Helper()
	p, err := c.folder.New(c.model, date, prior)
	if err != nil {
		t.Fatal(err)
	}
	return p, c.run(t, p)
}

// run runs a close; it must have nothing open.
func (c *chainModel) run(t *testing.T, p *period.Period) *period.RunResult {
	t.Helper()
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("close %s: open %v failed %v", p.Date, res.Open, res.Failed)
	}
	return res
}

// sign signs a close off.
func (c *chainModel) sign(t *testing.T, p *period.Period) {
	t.Helper()
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
}

// signed is a close's signed folder.
func (c *chainModel) signed(t *testing.T, date string) *period.Period {
	t.Helper()
	p, err := c.folder.Get(date)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// threeCloses signs the first two closes and runs the third (left open):
// the second changes an assumption (the term expense), the third the
// in-force (ten new issues on term).
func (c *chainModel) threeCloses(t *testing.T) *period.Period {
	t.Helper()
	p1, _ := c.open(t, chainD1, "")
	c.sign(t, p1)
	c.at(t, chainD1, chainD2)
	c.edit(t, "term.yaml", "rate: 60.00", "rate: 80.00")
	p2, _ := c.open(t, chainD2, chainD1)
	c.sign(t, p2)
	c.at(t, chainD2, chainD3)
	raw, err := os.ReadFile(filepath.Join(c.dir, "inforce", "term.csv"))
	if err != nil {
		t.Fatal(err)
	}
	var nb strings.Builder
	nb.Write(raw)
	for i := range 10 {
		nb.WriteString("NEW_" + string(rune('A'+i)) + ",T10,M,35,2026-05-15,100000,0.00,10,annual,10,150.00,N,,,N,,10,,standard,nonsmoker,test,\n")
	}
	write(t, filepath.Join(c.dir, "inforce", "term.csv"), nb.String())
	p3, _ := c.open(t, chainD3, chainD2)
	return p3
}

// value is the one scalar of a node in a close's results.
func value(t *testing.T, p *period.Period, node string) float64 {
	t.Helper()
	o, err := rungraph.ReadScalars(filepath.Join(p.Dir, period.ResultsFolder), node)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Scalars) != 1 {
		t.Fatalf("%s in %s: scalars %+v (%v)", node, p.Date, o.Scalars, o.Notes)
	}
	return o.Scalars[0].Value
}

// chainBlock is the thin slice's one block's carried node and its pv's.
func chainNodes(t *testing.T, p *period.Period) (carried, pv string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(p.Dir, period.ResultsFolder, "chain__carried__block-*.scalars.yaml"))
	if err != nil || len(files) != 1 {
		t.Fatalf("carried nodes %v %v", files, err)
	}
	block := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(files[0]), "chain__carried__block-"), ".scalars.yaml")
	return "chain/carried/block=" + block, "chain/pv/block=" + block
}

// rungLevels are a component's level on each rung, read from a close's
// movements.csv: opening, then each movement row added.
func rungLevels(t *testing.T, p *period.Period, component string) map[string]float64 {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(p.Dir, period.MovementsFile))
	if err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, raw)
	out := map[string]float64{}
	level := 0.0
	for _, r := range rows[1:] {
		if r[4] != component {
			continue
		}
		v, err := yamlx.ParseFinite(r[7])
		if err != nil {
			t.Fatal(err)
		}
		switch r[5] {
		case Opening, Closing:
			level = v
		default:
			level += v
		}
		out[r[5]] = level
	}
	return out
}

func chainNear(a, b float64) bool { return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(b)) }

// TestChainFirstClose: a first close has no ladder; carried is its value
// with every read absent (0), and the close signs.
func TestChainFirstClose(t *testing.T) {
	c := newChainModel(t, "", nil)
	p, _ := c.open(t, chainD1, "")
	carried, _ := chainNodes(t, p)
	if v := value(t, p, carried); v != 0 {
		t.Errorf("carried %v, want 0 (every read absent)", v)
	}
	if _, err := os.Stat(filepath.Join(p.Dir, period.MovementsFile)); err == nil {
		t.Error("a first close wrote movements.csv")
	}
	c.sign(t, p)
	b, err := period.ReadBalances(filepath.Join(c.signed(t, chainD1).Dir, period.BalancesFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(b) != 1 || b[0].Name != "carried" || b[0].Value != 0 {
		t.Errorf("balances %+v", b)
	}
}

// TestChainThreeCloses: at each close carried is the hand calculation from
// the rung values movements.csv writes, and the movements reconcile.
func TestChainThreeCloses(t *testing.T) {
	c := newChainModel(t, "", nil)
	p3 := c.threeCloses(t)
	c.sign(t, p3)
	prev := 0.0
	for _, d := range []string{chainD2, chainD3} {
		p := c.signed(t, d)
		carried, pv := chainNodes(t, p)
		l := rungLevels(t, p, "pv")
		want := prev*1.01 + (l[NonEconomic] - l[ExperienceLiability]) + (l[NewBusiness] - l[Expected])
		got := value(t, p, carried)
		if !chainNear(got, want) {
			t.Errorf("%s: carried %.17g, hand %.17g (levels %v)", d, got, want, l)
		}
		if got == 0 {
			t.Errorf("%s: carried is 0: the close's change does not reach it", d)
		}
		if !chainNear(l[Closing], value(t, p, pv)) {
			t.Errorf("%s: pv closing %v, results %v", d, l[Closing], value(t, p, pv))
		}
		// carried itself is valued at the close's ends only: its opening
		// is the prior close's.
		cl := rungLevels(t, p, "carried")
		if !chainNear(cl[Opening], prev) || !chainNear(cl[Closing], got) {
			t.Errorf("%s: carried's movements %v, want opening %v closing %v", d, cl, prev, got)
		}
		prev = got
	}
	// The new issues move pv on the new-business rung at the third close;
	// the assumption moves it on the non-economic rung at the second.
	if l := rungLevels(t, c.signed(t, chainD3), "pv"); l[NewBusiness] == l[Expected] {
		t.Error("the third close's new issues do not move pv")
	}
	if l := rungLevels(t, c.signed(t, chainD2), "pv"); l[NonEconomic] == l[ExperienceAsset] {
		t.Error("the second close's assumption does not move pv")
	}
}

// states are a report's nodes by ID (aliases too).
func states(rep *rungraph.Report) map[string]rungraph.NodeReport {
	out := map[string]rungraph.NodeReport{}
	for _, n := range rep.Nodes {
		out[n.ID] = n
		for _, a := range n.Aliases {
			out[a] = n
		}
	}
	return out
}

// TestChainCached: a re-run with nothing changed computes none of the
// close's own keyed nodes (the rung readers among them) and projects none
// of its lines; a rung's nodes are outside the node cache today (the
// ladder compiles its rungs with no cache), so they are left out. A
// changed curve re-runs pv on the economic rung (the
// close's own pv) and not pv on the non-economic rung, nor carried, which
// does not read the economic rung.
func TestChainCached(t *testing.T) {
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	c := newChainModel(t, "", nil)
	p3 := c.threeCloses(t)
	carried, pv := chainNodes(t, p3)
	res := c.run(t, p3)
	for _, n := range res.Report.Nodes {
		if strings.HasPrefix(n.ID, "aoc/") {
			continue
		}
		if n.Key != "" && n.State == rungraph.Done {
			t.Errorf("re-run computed keyed node %s", n.ID)
		}
		if strings.Contains(n.ID, "lcf/") && n.State == rungraph.Done {
			t.Errorf("re-run projected %s", n.ID)
		}
	}
	if s := states(res.Report)[carried]; s.State != rungraph.Cached {
		t.Errorf("carried %s on a re-run", s.State)
	}
	before := value(t, p3, carried)

	c.edit(t, filepath.Join("reporting", "market.yaml"), "values: {1y: 0.03, 5y: 0.035, 10y: 0.04, 20y: 0.045}", "values: {1y: 0.031, 5y: 0.036, 10y: 0.041, 20y: 0.046}")
	if err := p3.Refresh(c.model.Files); err != nil {
		t.Fatal(err)
	}
	res = c.run(t, p3)
	st := states(res.Report)
	if s := st["aoc/chain/economic/"+pv]; s.State != rungraph.Done {
		t.Errorf("pv@economic %s after the curve changed", s.State)
	}
	if s := st[pv]; s.State != rungraph.Done {
		t.Errorf("pv %s after the curve changed", s.State)
	}
	if s := st["aoc/chain/non_economic/"+pv]; s.State != rungraph.Cached {
		t.Errorf("pv@non_economic %s after the curve changed", s.State)
	}
	if s := st[carried]; s.State != rungraph.Cached {
		t.Errorf("carried %s after the curve changed", s.State)
	}
	if v := value(t, p3, carried); v != before {
		t.Errorf("carried %v, was %v", v, before)
	}
}

// TestChainReopenedPrior: re-opening the second close marks the third
// needs_rerun; once the second is restated and signed, the third's re-run
// reads the new opening.
func TestChainReopenedPrior(t *testing.T) {
	c := newChainModel(t, "", nil)
	p3 := c.threeCloses(t)
	c.sign(t, p3)
	carried, _ := chainNodes(t, p3)
	was2, was3 := value(t, c.signed(t, chainD2), carried), value(t, c.signed(t, chainD3), carried)

	p2, err := c.folder.Reopen(chainD2, "restate")
	if err != nil {
		t.Fatal(err)
	}
	x, err := period.Scan(c.folder.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := x.Get(chainD3); !ok || e.State != period.StateNeedsRerun {
		t.Fatalf("third close after re-opening the second: %+v", e)
	}
	// The second restated with another expense (the model folder is at
	// the third's date: the close takes its own date; its in-force is the
	// second's, without the third's new issues).
	inforce := filepath.Join(c.dir, "inforce", "term.csv")
	third, err := os.ReadFile(inforce)
	if err != nil {
		t.Fatal(err)
	}
	var second strings.Builder
	for _, line := range strings.SplitAfter(string(third), "\n") {
		if !strings.HasPrefix(line, "NEW_") {
			second.WriteString(line)
		}
	}
	write(t, inforce, second.String())
	c.edit(t, "term.yaml", "rate: 80.00", "rate: 90.00")
	if err := p2.Refresh(c.model.Files); err != nil {
		t.Fatal(err)
	}
	c.run(t, p2)
	c.sign(t, p2)
	write(t, inforce, string(third))
	now2 := value(t, c.signed(t, chainD2), carried)
	if now2 == was2 {
		t.Fatalf("the restated second close's carried did not move (%v)", now2)
	}
	p3, err = c.folder.Reopen(chainD3, "prior restated")
	if err != nil {
		t.Fatal(err)
	}
	c.run(t, p3)
	c.sign(t, p3)
	s3 := c.signed(t, chainD3)
	l := rungLevels(t, s3, "pv")
	want := now2*1.01 + (l[NonEconomic] - l[ExperienceLiability]) + (l[NewBusiness] - l[Expected])
	if got := value(t, s3, carried); !chainNear(got, want) || got == was3 {
		t.Errorf("third close's carried %.17g, want %.17g (was %.17g)", got, want, was3)
	}
	if cl := rungLevels(t, s3, "carried"); !chainNear(cl[Opening], now2) {
		t.Errorf("third close's carried opening %v, want %v", cl[Opening], now2)
	}
}

// TestChainVerify: Verify reproduces each signed close, carried to the
// byte.
func TestChainVerify(t *testing.T) {
	c := newChainModel(t, "", nil)
	p3 := c.threeCloses(t)
	c.sign(t, p3)
	for _, d := range []string{chainD1, chainD2, chainD3} {
		if v, err := c.folder.Verify(context.Background(), d); err != nil {
			t.Errorf("verify %s: %v (%+v)", d, err, v)
		}
	}
}

// termExpenses is the reporting term fixture's expenses list with its
// maintenance per policy and share of premium set: a list replaces its
// base's whole, so an overlay that moves one item writes them all.
func termExpenses(perPolicy, premium string) string {
	return "expenses:\n  items:\n" +
		"    - {name: Acquisition per policy, counts_as: acquisition, charged_on: per_policy, rate: 150.00, inflation: 0.02}\n" +
		"    - {name: \"Acquisition per 1,000 of face\", counts_as: acquisition, charged_on: per_1000_face, rate: 0.50}\n" +
		"    - {name: Acquisition share of first-year premium, counts_as: acquisition, charged_on: premium, rate: 0.05}\n" +
		"    - {name: Maintenance per policy, counts_as: maintenance, charged_on: per_policy, rate: " + perPolicy + ", inflation: 0.02}\n" +
		"    - {name: Maintenance share of premium, counts_as: maintenance, charged_on: premium, rate: " + premium + "}\n"
}

// TestChainEndpointStepOnRung: a PV of a stress fan-out, read on the
// non-economic rung, is computed on that rung (its projections in the
// rung's cost) and left out of the rungs nobody reads it on.
func TestChainEndpointStepOnRung(t *testing.T) {
	text := strings.Replace(chainPlanText(t), "  - id: carried\n", "  - {id: stresses, kind: run, per: stress, stresses: [up]}\n  - {id: spv, kind: derived, per: block, fn: pv_at_curve, of: [stresses], args: {curve: market.ebs_risk_free}}\n  - {id: moved, kind: compose, per: block, level: block, fn: chain_carried, of: [moved@opening, spv@non_economic, spv@experience_asset, spv@expected, spv@expected]}\n  - id: carried\n", 1)
	c := newChainModel(t, text, map[string]string{
		"regimes/chain/stresses/up.yaml": "format_version: 2\nsensitivities:\n  - name: up\n    lines:\n      term: ../overlays/term_up.yaml\n",
		// The stress adds 0.01 of each premium as premium tax: the base's
		// items stay inherited (a list is replaced whole), so the edit
		// to term.yaml below reaches the stress.
		"regimes/chain/overlays/term_up.yaml": "format_version: 2\nextends: ../../../term.yaml\nexpenses:\n  premium_tax: 0.01\n",
	})
	p1, _ := c.open(t, chainD1, "")
	c.sign(t, p1)
	c.at(t, chainD1, chainD2)
	c.edit(t, "term.yaml", "rate: 60.00", "rate: 80.00")
	p2, res := c.open(t, chainD2, chainD1)
	on := map[string]bool{}
	for _, n := range res.Report.Nodes {
		for _, id := range append([]string{n.ID}, n.Aliases...) {
			if rest, ok := strings.CutPrefix(id, "aoc/chain/"); ok && strings.Contains(id, "/chain/spv/") {
				rung, _, _ := strings.Cut(rest, "/")
				on[rung] = true
			}
		}
	}
	for _, r := range []string{NonEconomic, ExperienceAsset, Expected} {
		if !on[r] {
			t.Errorf("spv is read on %s and not computed there (%v)", r, on)
		}
	}
	for _, r := range []string{ModelSetup, NewBusiness, ExperienceLiability, Economic} {
		if on[r] {
			t.Errorf("spv computed on %s, which nobody reads it on", r)
		}
	}
	log, err := os.ReadFile(filepath.Join(p2.Dir, period.RunLogFile))
	if err != nil {
		t.Fatal(err)
	}
	var ne string
	for _, line := range strings.Split(string(log), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), NonEconomic+": ") {
			ne = line
		}
	}
	if !strings.Contains(ne, "2 line projections") || strings.Contains(ne, "spv") {
		t.Errorf("non-economic cost %q: the base and the stress projected, spv not left out", ne)
	}
	if !strings.Contains(string(log), "economic: ") || !strings.Contains(string(log), "close, moved, spv, stresses)") {
		t.Errorf("run log:\n%s", log)
	}
	moved, _ := chainNodes(t, p2)
	moved = strings.Replace(moved, "/carried/", "/moved/", 1)
	if v := value(t, p2, moved); v == 0 {
		t.Error("moved is 0: the assumption change does not reach spv@non_economic")
	}
	c.sign(t, p2)
}

// TestChainAbsentToPlainSum: a plain sum over pv@new_business is never
// handed an absent read: on a first close (no ladder) the step is a
// requirement naming the read.
func TestChainAbsentToPlainSum(t *testing.T) {
	text := strings.Replace(chainPlanText(t), "  - {id: close,", "  - {id: nb, kind: compose, per: block, level: block, fn: sum, of: [pv@new_business]}\n  - {id: close,", 1)
	c := newChainModel(t, text, nil)
	p, err := c.folder.New(c.model, chainD1, "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(res.Open, "\n")
	if !strings.Contains(got, "step nb reads pv@new_business") || !strings.Contains(got, "the function sum takes no read without a value") {
		t.Fatalf("open %q", got)
	}
	if err := p.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "sign-off waits") {
		t.Errorf("sign: %v", err)
	}
}

// chainPlanText is the frozen chain plan.
func chainPlanText(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "reporting", "plans", "chain", "plan.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// TestRungReadNames: the rungs a plan's step may read are the ladder's
// canonical rungs but closing, the economic rung's halves among them.
func TestRungReadNames(t *testing.T) {
	var want []string
	for _, r := range slices.Concat(Canonical, EconomicSplit) {
		if r.Name != Closing {
			want = append(want, r.Name)
		}
	}
	if !slices.Equal(plan.RungReadNames, want) || plan.RungOpening != Opening {
		t.Errorf("plan.RungReadNames %v, the ladder's %v", plan.RungReadNames, want)
	}
}

// chainUnitPlan is the chain plan per unit: term's records grouped by plan
// code (units ten, twenty, thirty, sixtyfive; fifteen for a plan that
// first appears as new business), the run, pv and carried per unit.
const chainUnitPlan = `format_version: 1
regime: chain
label: Chain test plan per unit
ladder: in_close
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: inforce, kind: snapshot, source: inforce, scope: {product: [term]}}
  - {id: cats, kind: derived, fn: group, of: [inforce], args: {rules: rules.yaml}, scope: {product: [term]}}
  - {id: base, kind: run, per: "unit:rules", scope: {product: [term]}}
  - {id: pv, kind: derived, per: "unit:rules", fn: pv_at_curve, of: [base], args: {curve: market.ebs_risk_free}, scope: {product: [term]}}
  - {id: carried, kind: compose, per: "unit:rules", level: block, fn: chain_carried, of: [carried@opening, pv@non_economic, pv@experience_liability, pv@new_business, pv@expected], scope: {product: [term]}}
`

const chainUnitRules = "units:\n  name: plans\n  key:\n    - map: {field: plan_code, values: {T10: ten, T15: fifteen, T20: twenty, T30: thirty, T65: sixtyfive}}\n"

// unitRung is unit u's value of step on a rung of a close's run ("" the
// close's own node); ok false when the rung has no such unit.
func unitRung(t *testing.T, rep *rungraph.Report, rung, step, u string) (float64, bool) {
	t.Helper()
	id := "chain/" + step + "/unit=" + u
	if rung != "" {
		id = "aoc/chain/" + rung + "/" + id
	}
	out, ok := rep.Output(id)
	if !ok {
		if _, there := rep.Node(id); there {
			t.Fatalf("%s is in the graph and has no value", id)
		}
		return 0, false
	}
	r, _ := out.(*compile.Result)
	if r == nil || r.NotComputed != "" || len(r.Scalars) != 1 {
		t.Fatalf("%s: %+v", id, out)
	}
	return r.Scalars[0].Value, true
}

// TestChainPerUnit: a step per unit reads another per unit on a rung at
// the same unit, its value on that rung (each unit's pv differs between
// rungs the assumption change separates); a unit first recognized on the
// new-business rung is absent on the rungs before it and at the opening.
// The expected carried is worked out from each unit's rung values.
func TestChainPerUnit(t *testing.T) {
	c := newChainModel(t, chainUnitPlan, map[string]string{"regimes/chain/rules.yaml": chainUnitRules})
	units := []string{"ten", "twenty", "thirty", "sixtyfive"}
	p1, res := c.open(t, chainD1, "")
	for _, u := range units {
		if v, _ := unitRung(t, res.Report, "", "carried", u); v != 0 {
			t.Errorf("first close carried %s = %v, want 0 (every read absent)", u, v)
		}
	}
	c.sign(t, p1)

	c.at(t, chainD1, chainD2)
	c.edit(t, "term.yaml", "rate: 60.00", "rate: 80.00")
	p2, res := c.open(t, chainD2, chainD1)
	carried2 := map[string]float64{}
	for _, u := range units {
		rung := map[string]float64{}
		for _, r := range []string{NonEconomic, ExperienceLiability, NewBusiness, Expected} {
			v, ok := unitRung(t, res.Report, r, "pv", u)
			if !ok {
				t.Fatalf("unit %s has no pv on %s", u, r)
			}
			rung[r] = v
		}
		if rung[NonEconomic] == rung[ExperienceLiability] {
			t.Errorf("unit %s: pv on non_economic = pv on experience_liability (%v): the expense change does not reach the unit's rung", u, rung[NonEconomic])
		}
		want := 0*1.01 + (rung[NonEconomic] - rung[ExperienceLiability]) + (rung[NewBusiness] - rung[Expected])
		got, _ := unitRung(t, res.Report, "", "carried", u)
		if !chainNear(got, want) || got == 0 {
			t.Errorf("second close carried %s %.17g, want %.17g", u, got, want)
		}
		carried2[u] = got
	}
	c.sign(t, p2)

	// The third close: new issues of a plan no record had, unit fifteen.
	c.at(t, chainD2, chainD3)
	inforce := filepath.Join(c.dir, "inforce", "term.csv")
	raw, err := os.ReadFile(inforce)
	if err != nil {
		t.Fatal(err)
	}
	var nb strings.Builder
	nb.Write(raw)
	for i := range 5 {
		nb.WriteString("NEW_" + string(rune('A'+i)) + ",T15,M,40,2026-05-15,100000,0.00,10,annual,15,250.00,N,,,N,,15,,standard,nonsmoker,test,\n")
	}
	write(t, inforce, nb.String())
	_, res = c.open(t, chainD3, chainD2)
	for _, r := range []string{ModelSetup, Expected} {
		if _, ok := unitRung(t, res.Report, r, "pv", "fifteen"); ok {
			t.Errorf("unit fifteen has a pv on %s, before it is recognized", r)
		}
	}
	if _, ok := unitRung(t, res.Report, Opening, "carried", "fifteen"); ok {
		t.Error("unit fifteen has an opening carried")
	}
	nbv, ok1 := unitRung(t, res.Report, NewBusiness, "pv", "fifteen")
	elv, ok2 := unitRung(t, res.Report, ExperienceLiability, "pv", "fifteen")
	nev, ok3 := unitRung(t, res.Report, NonEconomic, "pv", "fifteen")
	if !ok1 || !ok2 || !ok3 || nbv == 0 {
		t.Fatalf("unit fifteen on new_business %v %v, experience_liability %v %v, non_economic %v %v", nbv, ok1, elv, ok2, nev, ok3)
	}
	// The absent reads (the opening, expected) are 0 to chain_carried.
	if got, want := func() float64 { v, _ := unitRung(t, res.Report, "", "carried", "fifteen"); return v }(), (nev-elv)+nbv; !chainNear(got, want) {
		t.Errorf("third close carried fifteen %.17g, want %.17g", got, want)
	}
	for _, u := range units {
		rung := map[string]float64{}
		for _, r := range []string{NonEconomic, ExperienceLiability, NewBusiness, Expected} {
			rung[r], _ = unitRung(t, res.Report, r, "pv", u)
		}
		open, ok := unitRung(t, res.Report, Opening, "carried", u)
		if !ok || !chainNear(open, carried2[u]) {
			t.Errorf("unit %s opening carried %v (%v), want the second close's %v", u, open, ok, carried2[u])
		}
		want := carried2[u]*1.01 + (rung[NonEconomic] - rung[ExperienceLiability]) + (rung[NewBusiness] - rung[Expected])
		if got, _ := unitRung(t, res.Report, "", "carried", u); !chainNear(got, want) {
			t.Errorf("third close carried %s %.17g, want %.17g", u, got, want)
		}
	}
}

// TestChainPerUnitAbsentToPlainSum: a plain sum per unit over a rung read
// with no value (a first close) is not computed, and the close's open
// item names the read.
func TestChainPerUnitAbsentToPlainSum(t *testing.T) {
	text := chainUnitPlan + "  - {id: nbsum, kind: compose, per: \"unit:rules\", level: block, fn: sum, of: [pv@new_business], scope: {product: [term]}}\n"
	c := newChainModel(t, text, map[string]string{"regimes/chain/rules.yaml": chainUnitRules})
	p, err := c.folder.New(c.model, chainD1, "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(res.Open, "\n")
	if !strings.Contains(got, "step nbsum reads pv@new_business") || !strings.Contains(got, "the function sum takes no read without a value") || !strings.Contains(got, "chain/nbsum/unit=ten") {
		t.Fatalf("open %q", got)
	}
	if err := p.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "sign-off waits") {
		t.Errorf("sign: %v", err)
	}
}

// TestChainLadderWithoutMovements: the frozen chain plan declares
// ladder: in_close and no movements:, and a close on a signed prior still
// has a ladder, every canonical rung in order, read by carried.
func TestChainLadderWithoutMovements(t *testing.T) {
	p, err := plan.Load(filepath.Join("..", "..", "testdata", "reporting", "plans", "chain", "plan.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Ladder != plan.LadderInClose || len(p.Movements) != 0 {
		t.Fatalf("the frozen plan: ladder %q, movements %v", p.Ladder, p.Movements)
	}
	c := newChainModel(t, "", nil)
	p1, _ := c.open(t, chainD1, "")
	c.sign(t, p1)
	c.at(t, chainD1, chainD2)
	c.edit(t, "term.yaml", "rate: 60.00", "rate: 80.00")
	p2, _ := c.open(t, chainD2, chainD1)
	l := rungLevels(t, p2, "pv")
	for _, r := range Canonical {
		if _, ok := l[r.Name]; !ok {
			t.Errorf("no %s rung for pv (%v)", r.Name, l)
		}
	}
	carried, _ := chainNodes(t, p2)
	want := (l[NonEconomic] - l[ExperienceLiability]) + (l[NewBusiness] - l[Expected])
	if v := value(t, p2, carried); v == 0 || !chainNear(v, want) {
		t.Errorf("carried %.17g, want %.17g from the rungs", v, want)
	}
}
