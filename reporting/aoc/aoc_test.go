package aoc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func write(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	raw, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	write(t, to, string(raw))
}

// ladderPlan is a one-block, EBS-shaped plan: the market snapshot, the
// base run of the default block's lines, a PV at the snapshot's curve and
// the entity's sum. Its movements name one row, so the package order is the
// canonical one.
const ladderPlan = `format_version: 1
regime: t
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: base, kind: run}
  - {id: pv, kind: derived, fn: pv_at_curve, of: [base], args: {curve: market.flat_test}}
  - {id: total, kind: compose, fn: sum, level: entity, of: [pv]}
movements:
  - {name: Expected roll-forward, row: expected_movement}
`

// chain is a model folder of two term lines (term on term.yaml, term_b on
// term_b.yaml, each with its own in-force file and layout), reporting on,
// a signed period at 2026-01-31, and an open one at 2026-04-30 whose
// term_b.yaml, market curve and term in-force (ten new issues) changed.
type chain struct {
	model   period.Model
	folder  *period.Folder
	prior   *period.Period
	current *period.Period
	setup   string // the reporting setup file
	// lcfRuns are the runs of each LCF key in the last ladder's run.
	lcfRuns map[store.Hash]int
}

func newChain(t *testing.T, plan, settings string) *chain {
	t.Helper()
	return newChainFiles(t, plan, settings, nil)
}

// newChainFiles is newChain with more files in the model folder (path
// relative to it → body), written before the first period.
func newChainFiles(t *testing.T, plan, settings string, files map[string]string) *chain {
	t.Helper()
	return newChainWith(t, chainOpts{plan: plan, settings: settings, files: files})
}

// chainOpts are newChainWith's: newChainFiles' arguments, keys added to
// the projection file (asset_portfolios, scenarios), a financials file
// (relative to the model folder; "" for none) and the current period's
// edit of the market snapshot (nil: flat_test moves from 4% to 4.5%).
type chainOpts struct {
	plan, settings string
	files          map[string]string
	projection     string
	financials     string
	market         func(string) string
	// current are files written over the model folder's for the current
	// period (relative path → body).
	current map[string]string
	// noStructure leaves the projection's structure out (no entities: a
	// pool is the company's, not segments).
	noStructure bool
	// date is the current period's date ("" for 2026-04-30).
	date string
	// drop are in-force record ids left out of both lines' files (records
	// whose cover ends before a later date).
	drop []string
	// keepProjection leaves the projection file as the prior close's (its
	// own valuation date the first close's): the close's date comes from
	// the period, as the app's New close makes it (CL6).
	keepProjection bool
	// only makes the current period's edits only market's, current's and
	// replace's: no changed basis for term_b, no new issues (CL6).
	only bool
	// replace are edits of the model folder's files for the current period
	// (relative path → the text replaced and its replacement).
	replace map[string][2]string
}

func newChainWith(t *testing.T, co chainOpts) *chain {
	t.Helper()
	plan, settings, files := co.plan, co.settings, co.files
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	m := filepath.Join(root, "model")
	inforce, err := os.ReadFile(filepath.Join(td, "modelpoints_term.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if len(co.drop) > 0 {
		var kept []string
		for _, row := range strings.SplitAfter(string(inforce), "\n") {
			id, _, _ := strings.Cut(row, ",")
			if !slices.Contains(co.drop, id) {
				kept = append(kept, row)
			}
		}
		inforce = []byte(strings.Join(kept, ""))
	}
	write(t, filepath.Join(m, "inforce", "term.csv"), string(inforce))
	write(t, filepath.Join(m, "inforce", "term_b.csv"), string(inforce))
	copyFile(t, filepath.Join(td, "inforce", "actuarigo_standard.yaml"), filepath.Join(m, "inforce", "layout.yaml"))
	copyFile(t, filepath.Join(td, "inforce", "actuarigo_standard.yaml"), filepath.Join(m, "inforce", "layout_b.yaml"))
	copyFile(t, filepath.Join(td, "liability_assumptions_term.yaml"), filepath.Join(m, "term.yaml"))
	copyFile(t, filepath.Join(td, "liability_assumptions_term.yaml"), filepath.Join(m, "term_b.yaml"))
	copyFile(t, filepath.Join(td, "..", "tables", "USA_Mortality", "2015_preneed_basic_alb.csv"), filepath.Join(root, "tables", "USA_Mortality", "2015_preneed_basic_alb.csv"))
	market := filepath.Join(m, "market", "snapshot.yaml")
	copyFile(t, filepath.Join(td, "reporting", "market", "snapshot.yaml"), market)
	write(t, filepath.Join(m, "entities.yaml"), "format_version: 1\nentities:\n  - {name: re_bm, year_end: 12-31}\n")
	write(t, filepath.Join(m, "regimes", "t", "plan.yaml"), plan)
	for rel, body := range files {
		write(t, filepath.Join(m, rel), body)
	}
	setup := write(t, filepath.Join(m, "reporting.yaml"), "format_version: 1\nbasis: regimes/t\nhorizon_years: 10\ncloses: periods\n"+settings)
	line := func(name, file, lay, basis string) string {
		return "  - name: " + name + "\n    product: term\n    inforce: inforce/" + file + "\n    inforce_layout: inforce/" + lay + "\n    assumptions: " + basis + "\n"
	}
	proj := filepath.Join(m, "projection.yaml")
	structure := "structure: {entities: entities.yaml}\n"
	if co.noStructure {
		structure = ""
	}
	at := func(date string) {
		write(t, proj, "valuation_date: "+date+"\nhorizon_years: 10\ntime_step: monthly\n"+
			"valuations: [{name: v, file: reporting.yaml}]\n"+structure+"lines_of_business:\n"+
			line("term", "term.csv", "layout.yaml", "term.yaml")+line("term_b", "term_b.csv", "layout_b.yaml", "term_b.yaml")+co.projection)
	}
	at("2026-01-31")
	fin := "none"
	if co.financials != "" {
		fin = filepath.Join(m, co.financials)
	}
	c := &chain{model: period.Model{Projection: proj, Nonforfeiture: "none", Financials: fin,
		Files: map[string][]string{"market": {market}}}, setup: setup}
	c.folder = openFolder(t, c)
	p1, err := c.folder.New(c.model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	runSign(t, p1)
	if c.prior, err = c.folder.Get("2026-01-31"); err != nil {
		t.Fatal(err)
	}

	// The current period: the date, a changed basis for term_b, a changed
	// curve and ten new issues on term.
	date := co.date
	if date == "" {
		date = "2026-04-30"
	}
	if !co.keepProjection {
		at(date)
	}
	if !co.only {
		b, err := os.ReadFile(filepath.Join(m, "term_b.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(m, "term_b.yaml"), strings.Replace(string(b), "rate: 60.00", "rate: 80.00", 1))
	}
	mk, err := os.ReadFile(market)
	if err != nil {
		t.Fatal(err)
	}
	edit := co.market
	if edit == nil && !co.only {
		edit = func(s string) string {
			return strings.Replace(s, "values: {1y: 0.04, 10y: 0.04}", "values: {1y: 0.045, 10y: 0.045}", 1)
		}
	}
	if edit != nil {
		write(t, market, edit(string(mk)))
	}
	if !co.only {
		var nb strings.Builder
		nb.WriteString(string(inforce))
		for i := 0; i < 10; i++ {
			fmt.Fprintf(&nb, "NEW_%d,T10,M,%d,2026-0%d-15,100000,0.00,10,annual,10,150.00,N,,,N,,10,,standard,nonsmoker,test\n", i, 30+i, 2+i%3)
		}
		write(t, filepath.Join(m, "inforce", "term.csv"), nb.String())
	}
	for rel, body := range co.current {
		write(t, filepath.Join(m, rel), body)
	}
	for rel, r := range co.replace {
		b, err := os.ReadFile(filepath.Join(m, rel))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), r[0]) {
			t.Fatalf("%s has no %q", rel, r[0])
		}
		write(t, filepath.Join(m, rel), strings.Replace(string(b), r[0], r[1], 1))
	}
	if c.current, err = c.folder.New(c.model, date, "2026-01-31"); err != nil {
		t.Fatal(err)
	}
	return c
}

func openFolder(t *testing.T, c *chain) *period.Folder {
	t.Helper()
	set, err := projection.LoadSettings(c.model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, c.model.Projection, period.Options{Version: "test", Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func runSign(t *testing.T, p *period.Period) {
	t.Helper()
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("period %s: open %v failed %v", p.Date, res.Open, res.Failed)
	}
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
}

// ladder compiles and runs the current period's base and its ladder.
func (c *chain) ladder(t *testing.T) (*Compiled, []RungGraph, *rungraph.Report) {
	t.Helper()
	base, err := CompileBase(c.current, Options{StoreDir: c.folder.StoreDir, Work: t.TempDir(), Workers: 1, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if !base.Requirements.Empty() {
		t.Fatalf("base requirements %v", base.Requirements.Sentences())
	}
	l, err := base.Ladder("t")
	if err != nil {
		t.Fatal(err)
	}
	rungs, err := CompileLadder(base, c.prior, l)
	if err != nil {
		t.Fatal(err)
	}
	// The graph rebuilt with each LCF node's run counted by key (the
	// aliases re-added after: each is its node again by key).
	g := &rungraph.Graph{}
	var mu sync.Mutex
	c.lcfRuns = map[store.Hash]int{}
	keyOf := map[string]rungraph.Node{}
	for _, n := range base.Graph.Nodes() {
		keyOf[n.ID] = n
		if strings.Contains(n.ID, "lcf/") {
			run, key := n.Run, n.Key
			n.Run = func(ctx context.Context, in rungraph.Inputs) (rungraph.Output, error) {
				mu.Lock()
				c.lcfRuns[key]++
				mu.Unlock()
				return run(ctx, in)
			}
		}
		if _, err := g.Add(n); err != nil {
			t.Fatal(err)
		}
	}
	aliases := base.Graph.Aliases()
	ids := make([]string, 0, len(aliases))
	for a := range aliases {
		ids = append(ids, a)
	}
	slices.Sort(ids)
	for _, a := range ids {
		n := keyOf[aliases[a]]
		n.ID = a
		if got, err := g.Add(n); err != nil || got != aliases[a] {
			t.Fatalf("alias %s: %s, %v", a, got, err)
		}
	}
	base.Graph = g
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range rep.Nodes {
		if n.State == rungraph.Failed || n.State == rungraph.Skipped {
			t.Fatalf("node %s %s: %s", n.ID, n.State, n.Error)
		}
	}
	return base, rungs, rep
}

func total(t *testing.T, r RungGraph, rep *rungraph.Report) float64 {
	t.Helper()
	sc, err := r.Scalars(rep, "t/total")
	if err != nil {
		t.Fatal(err)
	}
	if len(sc) != 1 {
		t.Fatalf("%s: total %+v", r.Rung.Name, sc)
	}
	return sc[0].Value
}

func rung(t *testing.T, rungs []RungGraph, name string) RungGraph {
	t.Helper()
	for _, r := range rungs {
		if r.Rung.Name == name {
			return r
		}
	}
	t.Fatalf("no rung %s", name)
	return RungGraph{}
}

// projected are the lines a rung's own LCF nodes projected.
func projected(r RungGraph, rep *rungraph.Report) []string {
	var out []string
	for _, n := range rep.Nodes {
		if rest, ok := strings.CutPrefix(n.ID, r.Prefix+"lcf/"); ok && n.State == rungraph.Done {
			line, _, _ := strings.Cut(rest, "/")
			out = append(out, line)
		}
	}
	return out
}

// The ladder of every rung on a prior signed period and a current one with
// a changed assumption file, a changed curve and ten new issues.
func TestLadder(t *testing.T) {
	c := newChain(t, ladderPlan, "")
	_, rungs, rep := c.ladder(t)
	var names []string
	for _, r := range rungs {
		names = append(names, r.Rung.Name)
	}
	if got := strings.Join(names, ","); got != "opening,model_setup,expected,new_business,experience_liability,experience_asset,non_economic,economic,closing" {
		t.Fatalf("order %s", got)
	}
	for _, r := range rungs {
		if !r.Requirements.Empty() {
			t.Errorf("%s: requirements %v", r.Rung.Name, r.Requirements.Sentences())
		}
	}

	// closing is the base: its node IDs are the base's, so the ladder ends
	// on the base's value to the bit (zero residual).
	closing := rung(t, rungs, Closing)
	for _, n := range rep.Nodes {
		if !strings.HasPrefix(n.ID, "aoc/") && closing.ID(n.ID) != n.ID {
			t.Errorf("closing names base node %s as %s", n.ID, closing.ID(n.ID))
		}
	}
	out, _ := rep.Output("t/total")
	if got, want := total(t, closing, rep), out.(*compile.Result).Scalars[0].Value; got != want {
		t.Errorf("closing %v, base %v", got, want)
	}
	// Every changed role is on a rung, so economic is on the base's inputs:
	// each of its keyed nodes is a base node, and its value the base's.
	if u := Unassigned(rungs); len(u) != 0 {
		t.Errorf("unassigned roles %v", u)
	}
	eco := rung(t, rungs, Economic)
	for _, n := range rep.Nodes {
		for _, a := range n.Aliases {
			if strings.HasPrefix(a, eco.Prefix) && strings.HasPrefix(n.ID, "aoc/") {
				t.Errorf("economic's %s is %s, not a base node", a, n.ID)
			}
		}
	}
	if got, want := total(t, eco, rep), total(t, closing, rep); got != want {
		t.Errorf("economic %v, closing %v", got, want)
	}
	if got, want := total(t, rung(t, rungs, Opening), rep), total(t, rung(t, rungs, ModelSetup), rep); got != want {
		t.Errorf("model_setup %v, opening %v: nothing changed", got, want)
	}

	// The LCF is projected once: every distinct LCF key in the graph ran
	// exactly once, whichever rungs read it.
	keys := map[store.Hash]bool{}
	for _, n := range rep.Nodes {
		if strings.Contains(n.ID, "lcf/") {
			keys[n.Key] = true
		}
	}
	if len(keys) == 0 {
		t.Fatal("no LCF node")
	}
	for k := range keys {
		if c.lcfRuns[k] != 1 {
			t.Errorf("LCF key %s ran %d times", k, c.lcfRuns[k])
		}
	}
	if len(c.lcfRuns) != len(keys) {
		t.Errorf("%d LCF keys ran, %d in the graph", len(c.lcfRuns), len(keys))
	}
	// Each rung changes only its own roles from the rung before; closing
	// none (Unassigned is empty, above).
	for i := 1; i < len(rungs); i++ {
		for _, role := range Differs(rungs[i-1].Inputs, rungs[i].Inputs) {
			if !slices.Contains(rungs[i].Rung.Changes, role) {
				t.Errorf("%s changes %s, not one of its roles %v", rungs[i].Rung.Name, role, rungs[i].Rung.Changes)
			}
		}
	}
	if notes := rung(t, rungs, NewBusiness).Notes; len(notes) != 1 || !strings.Contains(notes[0], "10 records") {
		t.Errorf("new business notes %v: the rolled snapshot's notes are expected's", notes)
	}
	if notes := strings.Join(rung(t, rungs, Expected).Notes, "; "); !strings.Contains(notes, "input:market: kept the prior's model/market/snapshot.yaml: its curves as quoted, read at 2026-04-30") || !strings.Contains(notes, "inforce, layout: lines term, term_b rolled 3 months") {
		t.Errorf("expected notes %q", notes)
	}

	costs, err := Costs(rungs, rep)
	if err != nil {
		t.Fatal(err)
	}
	cost := map[string]Cost{}
	for _, k := range costs {
		cost[k.Rung] = k
		t.Log(k)
	}
	for name, lines := range map[string]string{
		ModelSetup:          "",            // the same engine, setup and plans: the prior's keys
		Expected:            "term,term_b", // the rolled in-force at the new date
		NewBusiness:         "term",        // the ten new issues are on term
		ExperienceLiability: "term,term_b", // the actual in-force
		ExperienceAsset:     "",            // no holdings: nothing changes
		NonEconomic:         "term_b",      // only term_b reads term_b.yaml
		Economic:            "",            // no line reads the scenario; the curve is the snapshot's
		Closing:             "",
	} {
		if got := strings.Join(cost[name].Lines, ","); got != lines {
			t.Errorf("%s re-projects %q, want %q", name, got, lines)
		}
		if cost[name].Solves != 0 {
			t.Errorf("%s: %d solves", name, cost[name].Solves)
		}
	}
	if cost[ExperienceAsset].Projections != 0 || cost[Economic].Projections != 0 {
		t.Errorf("experience_asset %v, economic %v", cost[ExperienceAsset], cost[Economic])
	}
	if !strings.Contains(strings.Join(rung(t, rungs, NewBusiness).Notes, "; "), "10 records issued after 2026-01-31") {
		t.Errorf("new business notes %v", rung(t, rungs, NewBusiness).Notes)
	}
	if text := CostText(costs); !strings.Contains(text, "non_economic: 1 line projections, 0 solves") {
		t.Errorf("cost text %s", text)
	}
	// Each rung moves the value it changes: the new issues add their PV,
	// the curve moves the PV.
	for _, p := range [][2]string{{ModelSetup, Expected}, {Expected, NewBusiness}, {NewBusiness, ExperienceLiability}, {ExperienceAsset, NonEconomic}, {NonEconomic, Economic}} {
		if total(t, rung(t, rungs, p[0]), rep) == total(t, rung(t, rungs, p[1]), rep) {
			t.Errorf("%s and %s have the same value", p[0], p[1])
		}
	}
}

const reordered = "settings:\n  aoc_order: [opening, model_setup, expected, new_business, experience_liability, experience_asset, economic, non_economic, closing]\n"

// A setup's reorder changes the intermediate values, not closing.
func TestLadderReordered(t *testing.T) {
	c := newChain(t, ladderPlan, "")
	_, rungs, rep := c.ladder(t)
	r := newChain(t, ladderPlan, reordered)
	_, rrungs, rrep := r.ladder(t)
	if rrungs[6].Rung.Name != Economic || rrungs[7].Rung.Name != NonEconomic {
		t.Fatalf("order %v", rrungs)
	}
	if a, b := total(t, rung(t, rungs, Closing), rep), total(t, rung(t, rrungs, Closing), rrep); a != b {
		t.Errorf("closing %v, reordered %v", a, b)
	}
	if a, b := total(t, rung(t, rungs, Economic), rep), total(t, rung(t, rrungs, Economic), rrep); a == b {
		t.Errorf("economic is %v in both orders", a)
	}
	if a, b := total(t, rung(t, rungs, NonEconomic), rep), total(t, rung(t, rrungs, NonEconomic), rrep); a == b {
		t.Errorf("non_economic is %v in both orders", a)
	}
}

// An order missing a rung, repeating one or out of place is refused with
// the list.
func TestLadderOrderRefused(t *testing.T) {
	p := &plan.Plan{Regime: "t", File: "plan.yaml"}
	for _, c := range []struct {
		order []any
		want  string
	}{
		{[]any{"opening", "model_setup", "expected", "experience_liability", "experience_asset", "non_economic", "economic", "closing"}, "missing new_business"},
		{[]any{"model_setup", "opening", "expected", "new_business", "experience_liability", "experience_asset", "non_economic", "economic", "closing"}, "opening must be first"},
		{[]any{"opening", "model_setup", "expected", "new_business", "experience_liability", "experience_asset", "non_economic", "economic", "closing", "economic"}, "economic is named twice"},
		{[]any{"opening", "model_setup", "expected", "new_business", "experience_liability", "experience_asset", "non_economic", "economic", "fx", "closing"}, `"fx" is not a rung`},
	} {
		_, err := LadderOf(p, map[string]any{SettingOrder: c.order})
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "the rungs: opening, model_setup, expected") {
			t.Errorf("%v: err = %v", c.order, err)
		}
	}
	// The package's order: a plan's movements' rows, in its order, the
	// rest in their canonical places.
	p.Movements = []plan.Movement{{Name: "Assumptions", Rows: []string{"non_economic"}}, {Name: "Asset experience", Rows: []string{"experience_asset"}}}
	l, err := LadderOf(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range l.Rungs {
		names = append(names, r.Name)
	}
	if got := strings.Join(names, ","); got != "opening,model_setup,expected,new_business,experience_liability,non_economic,economic,experience_asset,closing" {
		t.Errorf("package order %s", got)
	}
}
