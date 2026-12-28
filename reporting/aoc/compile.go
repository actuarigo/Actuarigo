package aoc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// Options are a ladder's compile options.
type Options struct {
	// StoreDir is the periods' run store (period.Folder.StoreDir): the
	// blobs the inputs are read from and the rungs' files are put in, and
	// the LCF store the rungs' runs read and write.
	StoreDir string
	// Work is a scratch folder each valuation's inputs are materialized in
	// (one folder per rung); the caller removes it after the graph ran.
	Work    string
	Workers int
	Version string
	// NoLCF runs the rungs with no LCF store (every line projects), as
	// a period's Verify does; StoreDir stays the blob store.
	NoLCF bool
	// Balances is the period's balances runtime (its opening); nil leaves
	// balances steps missing. A rung reads the period's opening and writes
	// no balances.
	Balances compile.BalancesRuntime
}

// lcf is the LCF store the rungs' runs read and write.
func (o Options) lcf() string {
	if o.NoLCF {
		return ""
	}
	return o.StoreDir
}

// Compiled is a period's base valuation compiled into its one graph, the
// graph every rung is added to.
type Compiled struct {
	Graph        *rungraph.Graph
	Requirements compile.Requirements
	Period       *period.Period

	o      Options
	st     *store.Store
	inputs InputSet
	root   string
	val    *valuation
}

// valuation is one input set loaded: the model, its setup and plans.
type valuation struct {
	dir   string
	model *runner.Model
	setup reporting.Setup
	plans []*plan.Plan
	files map[string][]string
}

// CompileBase compiles the period p's own valuation (every basis's plan, no
// prefix: the node IDs a period's run gives them) into a new graph, from
// p's inputs materialized under o.Work/closing.
func CompileBase(p *period.Period, o Options) (*Compiled, error) {
	st, err := store.Open(o.StoreDir)
	if err != nil {
		return nil, err
	}
	inputs, err := p.Inputs()
	if err != nil {
		return nil, err
	}
	set, root, err := setOf(inputs)
	if err != nil {
		return nil, err
	}
	c := &Compiled{Graph: &rungraph.Graph{}, Period: p, o: o, st: st, inputs: set, root: root}
	c.val, err = c.load(set, filepath.Join(o.Work, Closing), modelFiles(p.Meta.Model, root), p.Meta.Valuation, p.Date, nil)
	if err != nil {
		return nil, err
	}
	c.Requirements, err = compile.CompileInto(c.Graph, "", c.val.setup, c.val.plans, c.val.model, compile.Inputs{Files: c.val.files, Balances: o.Balances,
		ScenarioSets: filepath.Join(o.Work, period.ScenarioSetsFolder), Blobs: st, Prior: p.Meta.Prior, PriorResults: p.PriorResults()})
	if err != nil {
		return nil, err
	}
	return c, nil
}

// files are a valuation's model files relative to its inputs' folder.
type files struct{ projection, nonforfeiture, financials string }

func modelFiles(m period.ModelFiles, root string) files {
	rel := func(p string) string {
		if p == "" || p == "none" {
			return "none"
		}
		r, err := filepath.Rel(root, p)
		if err != nil {
			return p
		}
		return r
	}
	return files{rel(m.Projection), rel(m.Nonforfeiture), rel(m.Financials)}
}

// modelFolderDepth counts the parents a snapshot has above its model folder.
func modelFolderDepth(dir string) int {
	if dir == "." {
		return 0
	}
	return strings.Count(dir, string(filepath.Separator)) + 1
}

func (f files) at(dir string) runner.Options {
	abs := func(p string) string {
		if p == "none" {
			return "none"
		}
		return filepath.Join(dir, p)
	}
	return runner.Options{ReportingProjectionKeys: true, Valuation: true, Projection: abs(f.projection), Nonforfeiture: abs(f.nonforfeiture), Financials: abs(f.financials)}
}

// load materializes set into dir and loads the model, the valuation named
// name and its basis's plan from there, the model as the close of date reads
// it (period.OpenCloseAsRun: that date and the valuation's horizon; a file of
// the prior's read as its close ran it, the current close's own run having
// refused any that is to be put right).
func (c *Compiled) load(set InputSet, dir string, mf files, name, date string, emptyHoldings map[string]bool) (*valuation, error) {
	if err := set.materialize(c.st, dir); err != nil {
		return nil, err
	}
	o := mf.at(dir)
	for _, p := range []string{o.Nonforfeiture, o.Financials} {
		if p != "none" {
			if _, err := os.Stat(p); err != nil {
				return nil, fmt.Errorf("the valuation's model file %s is not in its inputs", p)
			}
		}
	}
	o.Store, o.Workers, o.Version = c.o.lcf(), c.o.Workers, c.o.Version
	closeModel, setup, own, err := period.OpenCloseAsRun(o.Projection, name, date)
	if err != nil {
		return nil, err
	}
	o.Projection = closeModel
	o.StatutoryValuation = setup.Regime == "us_stat"
	o.CommissionYear1 = setup.Regime == reporting.IFRS17Regime
	held := []string{}
	for _, rel := range set.paths() {
		held = append(held, filepath.Join(dir, rel))
	}
	plans, err := compile.LoadPlans(setup, compile.SnapshotBuiltins(held))
	if err != nil {
		return nil, err
	}
	o.Select = period.Selection(own, setup, plans) // the valuation's own lines and assets, as its close (PF1d)
	o.ValuationIndex = compile.ValuationIndex(setup, date)
	model, err := runner.LoadRolledModel(o, emptyHoldings)
	if err != nil {
		return nil, err
	}
	if setup, _, err = compile.ForClose(setup, plans, date); err != nil {
		return nil, err
	}
	v := &valuation{dir: dir, model: model, setup: setup, plans: plans, files: map[string][]string{}}
	for _, rel := range set.paths() {
		for _, r := range set.files[rel].roles {
			if src, ok := strings.CutPrefix(r, period.RoleInput); ok {
				v.files[src] = append(v.files[src], filepath.Join(dir, rel))
			}
		}
	}
	return v, nil
}

// Ladder is the basis's ladder from the period's own plan and setup
// (LadderOf).
func (c *Compiled) Ladder(basis string) (Ladder, error) {
	for _, p := range c.val.plans {
		if p.Regime == basis {
			return LadderOf(p, c.val.setup.Settings[basis])
		}
	}
	return Ladder{}, fmt.Errorf("basis %s is not on in this period's reporting setup", basis)
}

// RungGraph is one rung compiled into the period's graph.
type RungGraph struct {
	// held is actual standalone asset evidence from this rung's loaded model.
	held            map[string]float64
	financialOwners []string
	Rung            Rung
	// Prefix is the rung's node IDs' prefix ("aoc/<basis>/<rung>/"); ""
	// for closing, whose nodes are the base's.
	Prefix string
	// Inputs are the rung's input set (opening: the prior's).
	Inputs InputSet
	// Results is the opening's: the prior's results folder, read as
	// scalars; "" for the others.
	Results string
	// Requirements are the rung's compile's (closing: none of its own).
	Requirements compile.Requirements
	// Notes are what the rung's inputs do not carry yet (the rolled
	// snapshot's holdings and curve), and new issues counted.
	Notes []string
	// Omitted are the plan's steps (flattened ids) left out of this rung:
	// the components valued at the period's ends only (endpointOnly), on
	// every rung but opening and closing, unless aoc_full_components.
	Omitted []string
}

// ID is the rung's node for a node ID of the base valuation
// ("t/total" → "aoc/t/expected/t/total"): a node of its own, or an alias
// of a node it shares with the base or an earlier rung.
func (r RungGraph) ID(base string) string { return r.Prefix + base }

// Scalars are the rung's scalars of a base node: read from the prior's
// results for opening, from the report for the others.
func (r RungGraph) Scalars(rep *rungraph.Report, base string) ([]rungraph.Scalar, error) {
	if r.Rung.Name == Opening {
		o, err := rungraph.ReadScalars(r.Results, base)
		if err != nil {
			return nil, err
		}
		return o.Scalars, nil
	}
	out, ok := rep.Output(r.ID(base))
	if !ok {
		return nil, fmt.Errorf("%s: node %s has no output", r.Rung.Name, r.ID(base))
	}
	res, ok := out.(*compile.Result)
	if !ok {
		return nil, fmt.Errorf("%s: node %s is not a valuation result", r.Rung.Name, r.ID(base))
	}
	if res.NotComputed != "" {
		return nil, fmt.Errorf("%s: node %s: %s", r.Rung.Name, r.ID(base), res.NotComputed)
	}
	sc := make([]rungraph.Scalar, len(res.Scalars))
	for i, s := range res.Scalars {
		sc[i] = rungraph.Scalar{Name: s.Name, Level: s.Level.String(), Owner: s.Owner, Value: s.Value, Scenario: s.Scenario, Provenance: s.Provenance}
	}
	return sc, nil
}

// noWrites is a rung's balances runtime: the period's reads; a write
// writes no rows (the period's own valuation writes the balances).
type noWrites struct{ compile.BalancesRuntime }

// OpeningRows are the period's opening rows (compile.OpeningRows).
func (n noWrites) OpeningRows() []compile.BalanceRow {
	if r, ok := n.BalancesRuntime.(compile.OpeningRows); ok {
		return r.OpeningRows()
	}
	return nil
}

func (noWrites) Write(w compile.BalancesWrite) compile.RunFunc {
	return func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		return &compile.Result{Notes: []string{"a rung of the analysis of change writes no balances"}}, nil
	}
}

// CompileLadder adds the ladder's rungs to the base's graph. Rung i is the
// ladder basis's plan compiled on inputs_i = inputs_(i-1) with the rung's
// roles replaced, under the prefix "aoc/<basis>/<rung>/"; inputs_0 is the
// prior's (opening, which reads the prior's results and adds no node).
// Each rung's set is materialized under the base's work folder and its
// rolled files are put in the store as blobs. A node a rung shares by key
// with the base or an earlier rung is that node (an alias). closing is the
// base itself: its RungGraph has no prefix, so its nodes are the base's and
// the ladder ends on the period's own value, to the bit.
//
// The roles that differ between the prior and the period that no rung
// changes are not an error: they move at closing, and Unassigned names
// them.
//
// Components valued at the period's ends only cost nothing in between:
// unless the setup's aoc_full_components is true, every compiled rung
// (all but opening and closing) leaves out the steps endpointOnly marks
// (a per: stress fan-out and every step reading one), and what reads them
// (endpointSteps); RungGraph.Omitted names them.
func CompileLadder(base *Compiled, prior *period.Period, ladder Ladder) ([]RungGraph, error) {
	if prior == nil {
		return nil, fmt.Errorf("period %s has no prior: its analysis of change starts from an opening import (VB01_9a)", base.Period.Date)
	}
	if h, err := prior.Signed(); err != nil {
		return nil, err
	} else if h == "" {
		return nil, fmt.Errorf("the prior period %s is not signed: the ladder opens on a signed period", prior.Date)
	}
	var names []string
	for _, r := range ladder.Rungs {
		names = append(names, r.Name)
	}
	if err := CheckOrder(names); err != nil {
		return nil, fmt.Errorf("the ladder of %s: %w", ladder.Basis, err)
	}
	var plans []*plan.Plan
	for _, p := range base.val.plans {
		if p.Regime == ladder.Basis {
			plans = append(plans, p)
		}
	}
	if len(plans) == 0 {
		return nil, fmt.Errorf("basis %s is not on in this period's reporting setup", ladder.Basis)
	}
	pin, err := prior.Inputs()
	if err != nil {
		return nil, err
	}
	pset, proot, err := setOf(pin)
	if err != nil {
		return nil, err
	}
	pmf, cmf := modelFiles(prior.Meta.Model, proot), modelFiles(base.Period.Meta.Model, base.root)
	cset, current := base.inputs, base.val
	pdir, cdir := filepath.Dir(pmf.projection), filepath.Dir(cmf.projection)
	if pdir != cdir {
		// A copy can change the layout relative to shared inputs, or
		// give an already-open close its carried groups at a new path.
		// Align the snapshots at their recorded model folders and keep
		// enough parent folders for both layouts' relative paths.
		dir := cdir
		if modelFolderDepth(pdir) > modelFolderDepth(cdir) {
			dir = pdir
		}
		if pset, pmf, err = alignInputs(pset, pmf, dir); err != nil {
			return nil, err
		}
		if dir != cdir {
			if cset, cmf, err = alignInputs(cset, cmf, dir); err != nil {
				return nil, err
			}
			current, err = base.load(cset, filepath.Join(base.o.Work, "current"), cmf, base.Period.Meta.Valuation, base.Period.Date, nil)
			if err != nil {
				return nil, fmt.Errorf("the analysis of change's current inputs: %w", err)
			}
		}
	}
	t, err := months(prior.Date, base.Period.Date)
	if err != nil {
		return nil, err
	}
	pdate, _ := time.Parse(time.DateOnly, prior.Date)

	// The rolled snapshot of the prior's base run, made once, the first
	// time a rung needs it.
	var rl *rolled
	var priorOwners []string
	rolledSet := func() (*rolled, error) {
		if rl != nil {
			return rl, nil
		}
		dir := filepath.Join(base.o.Work, "prior")
		if err := pset.materialize(base.st, dir); err != nil {
			return nil, err
		}
		o := pmf.at(dir)
		o.Store, o.Workers, o.Version = base.o.lcf(), base.o.Workers, base.o.Version
		closeModel, setup, own, err := period.OpenCloseAsRun(o.Projection, prior.Meta.Valuation, prior.Date)
		if err != nil {
			return nil, err
		}
		o.Projection = closeModel
		o.StatutoryValuation = setup.Regime == "us_stat"
		o.CommissionYear1 = setup.Regime == reporting.IFRS17Regime
		held := []string{}
		for _, rel := range pset.paths() {
			held = append(held, filepath.Join(dir, rel))
		}
		plans, err := compile.LoadPlans(setup, compile.SnapshotBuiltins(held))
		if err != nil {
			return nil, err
		}
		o.Select = period.Selection(own, setup, plans)
		o.ValuationIndex = compile.ValuationIndex(setup, prior.Date)
		m, err := runner.LoadModel(o)
		if err != nil {
			return nil, err
		}
		if err := checkDeferredAssetDeclarations(rollIn{prior: m, current: current.model, dir: dir, curDir: current.dir}); err != nil {
			return nil, err
		}
		priorOwners = financialOwnerIDs(m.AssetStructure())
		cdate, _ := time.Parse(time.DateOnly, base.Period.Date)
		in := rollIn{prior: m, current: current.model, set: pset, curSet: cset, dir: dir, curDir: current.dir, t: t, date: cdate}
		if rl, err = roll(base.st, in, filepath.Join(base.o.Work, "roll")); err != nil {
			return nil, err
		}
		return rl, nil
	}
	// The sets the rungs take roles from: the period's, its holdings
	// layouts moving with the holdings once the roll replaced them.
	from, err := preserveAssetDeclarations(base.st, pset, cset)
	if err != nil {
		return nil, fmt.Errorf("preserving prior asset destinations: %w", err)
	}

	var bal compile.BalancesRuntime
	if base.o.Balances != nil {
		bal = noWrites{base.o.Balances}
	}
	full, _ := base.val.setup.Settings[ladder.Basis][SettingFullComponents].(bool)
	out := make([]RungGraph, 0, len(ladder.Rungs))
	cur := pset
	usingCurrentModel := false
	actualAssets := false
	var through []string
	for _, r := range ladder.Rungs {
		rg := RungGraph{Rung: r}
		through = append(through, r.Name)
		switch r.Name {
		case Opening:
			rg.Inputs, rg.Results = cur, filepath.Join(prior.Dir, period.ResultsFolder)
			out = append(out, rg)
			// The prior's actuals are its own period's: no rung reads them;
			// the period's come in on experience_liability (IF1c).
			cur = cur.with([]InputRole{ActualsRole}, InputSet{})
			continue
		case Closing:
			rg.financialOwners = financialOwnerIDs(base.val.model.AssetStructure())
			rg.Inputs = cset
			out = append(out, rg)
			continue
		case Expected, NewBusiness:
			usingCurrentModel = true
			actualAssets = false
			ro, err := rolledSet()
			if err != nil {
				return nil, err
			}
			if len(out) > 0 {
				out[0].financialOwners = priorOwners
			}
			if len(ro.holdingsLayouts) > 0 {
				cur, from = cur.holdingsLayouts(ro.holdingsLayouts), from.holdingsLayouts(ro.holdingsLayouts)
			}
			cur = cur.with([]InputRole{"model"}, from).over(ro.files)
			if r.Name == Expected {
				if roles := Differs(from, cset); len(roles) > 0 {
					rg.Notes = append(rg.Notes, "Asset account references in model and deal declarations retain the prior topology until closing; other declared financial inputs retain their normal transitions")
				}
				rg.Notes = append(rg.Notes, ro.notes...) // what the rolled snapshot does not carry
			}
			if r.Name == NewBusiness {
				// The period's model gives the new issues: its in-force
				// files, loaded from the base's folder.
				nb, notes, n, err := newIssues(base.st, ro, current.model, current.dir, pdate, base.val.setup.Regime == reporting.IFRS17Regime)
				if err != nil {
					return nil, err
				}
				cur = cur.over(nb)
				rg.Notes = append(rg.Notes, notes...)
				rg.Notes = append(rg.Notes, fmt.Sprintf("%d records issued after %s added to the rolled in-force", n, prior.Date))
			}
		case EconomicRiskFree:
			// The risk-free curves, and what is built from or read with
			// them, from the period's; the rest of the market snapshot
			// moves on the spread update (economic.go, CL1c).
			curves := riskFreeCurveNames(base.val.setup.Settings[ladder.Basis], plans, ladder.RiskFree)
			var notes []string
			cur, notes, err = economicMarket(base.st, cur, from, curves, filepath.Join(base.o.Work, r.Name+".market"))
			if err != nil {
				return nil, fmt.Errorf("the %s rung: %w", r.Name, err)
			}
			rg.Notes = append(rg.Notes, notes...)
		default:
			if r.Name != ExperienceAsset || rl == nil {
				cur = cur.with(r.Changes, from)
			}
			if r.Name == Economic || r.Name == EconomicSpreads {
				// The period's market snapshot may name files the prior's
				// did not (US5: each close's GOES files): they come with it.
				cur = cur.withNew(period.RoleNamed, from)
			}
		}
		if r.Name == ExperienceAsset && rl != nil {
			actualAssets = true
			var cashNotes []string
			cur, cashNotes = rl.restoreActualHoldings(cur, from)
			rg.Notes = append(rg.Notes, cashNotes...)
			cur, cashNotes, err = rl.restoreHeldCash(base.st, cur, from)
			if err != nil {
				return nil, fmt.Errorf("the asset-experience rung cannot restore actual standalone cash: %w", err)
			}
			rg.Notes = append(rg.Notes, cashNotes...)
		}
		rg.Inputs = cur
		rg.Prefix = "aoc/" + ladder.Basis + "/" + r.Name + "/"
		// A rung before expected run-off is on the prior's model and values
		// at the prior close's date; from expected run-off on, on the
		// period's model at the period's (EB2a §2). Never by the projection
		// file's identity: a close's date is the period's, so the two closes
		// often share one projection file, and a rung before expected at the
		// period's date would carry the passage of time (CL6).
		mf, date := pmf, prior.Date
		if usingCurrentModel {
			mf, date = cmf, base.Period.Date
		}
		if usingCurrentModel {
			rg.Inputs, err = rl.bindRolledAssets(base.st, cur, mf.projection, actualAssets)
			if err != nil {
				return nil, fmt.Errorf("the %s rung: %w", r.Name, err)
			}
			rg.Inputs, err = rl.bindRolledLayouts(base.st, rg.Inputs, mf.projection)
			if err != nil {
				return nil, fmt.Errorf("the %s rung: %w", r.Name, err)
			}
		}
		dir := filepath.Join(base.o.Work, r.Name)
		v, err := base.load(rg.Inputs, dir, mf, base.Period.Meta.Valuation, date, rl.emptyHoldingsIn(dir, actualAssets))
		if err != nil {
			return nil, fmt.Errorf("the %s rung: %w", r.Name, err)
		}
		var rplans []*plan.Plan
		for _, p := range v.plans {
			if p.Regime == ladder.Basis {
				drop := endpointSteps(p, r.Name, full)
				rplans = append(rplans, withoutSteps(p, drop, ""))
				for id := range drop {
					rg.Omitted = append(rg.Omitted, id)
				}
			}
		}
		sort.Strings(rg.Omitted)
		if len(rplans) == 0 {
			return nil, fmt.Errorf("the %s rung: basis %s is not on in its reporting setup", r.Name, ladder.Basis)
		}
		rg.Requirements, err = compile.CompileInto(base.Graph, rg.Prefix, v.setup, rplans, v.model, compile.Inputs{Files: carriedGroups(v.files, base.val.files), Balances: bal,
			ScenarioSets: filepath.Join(base.o.Work, period.ScenarioSetsFolder), Blobs: base.st, Prior: base.Period.Meta.Prior, PriorResults: base.Period.PriorResults(), Rung: r.Name, RungsThrough: slices.Clone(through)})
		if err != nil {
			return nil, fmt.Errorf("the %s rung: %w", r.Name, err)
		}
		rg.held = rungHeldAssets(v.model, v.plans, rg.Requirements, ladder.Basis)
		out = append(out, rg)
	}
	return out, nil
}

// carriedGroups is a rung's input files with the period's carried groups
// table in place of its own (VB01_12c): groups are fixed at initial
// recognition, so a carried record keeps its unit on every rung, whatever
// the rung's results; the prior's input set would carry the table before
// the prior. The rung's other files are its own.
func carriedGroups(rung, period map[string][]string) map[string][]string {
	out := make(map[string][]string, len(rung)+1)
	for k, v := range rung {
		if k != compile.GroupsRole {
			out[k] = v
		}
	}
	if g := period[compile.GroupsRole]; len(g) > 0 {
		out[compile.GroupsRole] = g
	}
	return out
}

// Unassigned are the roles that differ between the prior's inputs and the
// period's that no rung of the ladder changes: they move at closing.
func Unassigned(rungs []RungGraph) []InputRole {
	if len(rungs) < 2 {
		return nil
	}
	last := rungs[len(rungs)-2].Inputs
	return Differs(last, rungs[len(rungs)-1].Inputs)
}

// endpointSteps are the plan's steps (flattened ids) the rung named rung
// leaves out: those endpointOnly marks (a step reading the ladder always;
// a stress fan-out and its readers unless full), but those some step reads
// on this rung and what they read (readOn, IF1b). endpointOnly follows every read kind
// (plan.Step.Reads, a when's refs among them, and a nested plan step's
// result), so the set is closed under reads: the rung's plan reads no step
// it lacks, and BuildMovements treats each left-out step's components as
// valued at the ends. A nested plan step is left out only when all its
// steps are (its other steps are still valued on the rung).
func endpointSteps(p *plan.Plan, rung string, full bool) map[string]bool {
	steps := flatSteps(p, "")
	keep := readOn(steps, rung)
	drop := map[string]bool{}
	for id := range steps {
		if endpointOnly(steps, id, full) && !keep[id] {
			drop[id] = true
		}
	}
	for id, s := range steps {
		if s.Kind != plan.KindPlan || !drop[id] {
			continue
		}
		for inner := range steps {
			if strings.HasPrefix(inner, id+".") && !drop[inner] {
				delete(drop, id)
				break
			}
		}
	}
	return drop
}

// withoutSteps is p with the steps drop names (flattened ids, under the
// namespace ns) left out, nested plans copied as far as they change; p
// itself is not changed. With nothing to drop it is p.
func withoutSteps(p *plan.Plan, drop map[string]bool, ns string) *plan.Plan {
	if len(drop) == 0 {
		return p
	}
	q := *p
	q.Steps = nil
	q.Missing = nil
	for _, m := range p.Missing {
		if !drop[ns+m.Step] {
			q.Missing = append(q.Missing, m)
		}
	}
	for _, s := range p.Steps {
		if drop[ns+s.ID] {
			continue
		}
		if s.Nested != nil && s.Nested.Loaded != nil {
			n := *s.Nested
			n.Loaded = withoutSteps(s.Nested.Loaded, drop, ns+s.ID+".")
			s.Nested = &n
		}
		q.Steps = append(q.Steps, s)
	}
	return &q
}
