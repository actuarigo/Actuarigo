package compile

// The modeled reserve's choices as plan arguments (US3a, P5): a solve's
// starting assets (a collar's two ends, or a stated amount), its discount
// (the earned rate, a scenario column × factor, or a market curve), a floor
// on each scenario reserve, the observation, the no-earned-base fallback,
// the value basis, keep: scenarios (P6: each
// scenario's reserve kept as a scalar) and aggregate: subgroups (VM-20
// 5.B.2: a subgroup of the valuation file's solved as one). They map onto
// assets.Collar as it stands; no second solve. Every choice left blank is
// today's: the earned rate, no floor, every month, no substitute rate,
// book value, nothing kept, each block alone.

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/scenarios"
)

// modeled is a solve's choices resolved at compile time.
type modeled struct {
	// discount is the collar's (blank: the earned rate).
	discount     assets.Discount
	observation  string
	noEarnedBase string
	// low and high are starting_assets: {collar: {low, high}}; 0 when the
	// collar is given as its width.
	low, high float64
	// amount is starting_assets: {amount: …}, floor the floor: each a
	// number (a setting's value) or a step summed at run time.
	amount, floor choice
	// upper is starting_assets: {collar: {upper_at_least: …}} (OT1a; VM-20
	// 7.D.3): a number, or a step read at run time (upperValue).
	upper     choice
	keep      bool // keep: scenarios
	aggregate bool // aggregate: subgroups
	// strategy is strategy:'s rules file, whose reinvestment mix replaces
	// the step's asset rules' reinvestment (VM-20 7.E.1.g's alternative;
	// assets.Overlay.WithReinvestmentOf), "" for the company's.
	strategy string
}

// SubgroupPart is the part of a solve step's ref that reads its subgroups'
// solves (<step>.subgroup, US3a): each subgroup's reserve once (an
// entity-level scalar) and each block in no subgroup its own.
const SubgroupPart = "subgroup"

// choice is a solve choice's amount: a number, or a step whose scalars
// are summed at run time (ref; its nodes per block in the solve's deps).
type choice struct {
	given  bool
	number float64
	ref    string
}

// value is the choice's amount for the blocks' nodes, or why it is not
// there.
func (ch choice) value(in rungraph.Inputs, ids []string) (*float64, string) {
	if !ch.given {
		return nil, ""
	}
	if ch.ref == "" {
		v := ch.number
		return &v, ""
	}
	v, why := sumOf(in, ids)
	if why != "" {
		return nil, why
	}
	return &v, ""
}

// solveChoices resolves the solve's choices of fs, or why they cannot be
// used (a requirement naming them, in plain words).
func (c *compiler) solveChoices(fs *fstep) (*modeled, string) {
	sv := fs.s.Run.Solve
	mc := &modeled{discount: assets.Discount{Kind: assets.DiscountEarnedRate}}
	args := sv.Args
	collar := sv.Target == "collar"
	only := func(key string) string {
		return fmt.Sprintf("a %s solve takes no %s (a collar's choice)", sv.Target, strings.ReplaceAll(key, "_", " "))
	}
	if v, ok := args[plan.SolveKeep]; ok && v == plan.SolveKeepScenarios {
		mc.keep = true
	}
	if v, ok := args[plan.SolveStrategy].(string); ok && v != "" {
		if len(fs.s.Run.AssetOverlay) == 0 {
			return nil, "strategy: changes the step's asset rules' reinvestment: name the asset rules (asset_overlay:)"
		}
		mc.strategy = yamlx.Resolve(fs.p.Dir, v)
	}
	if v, ok := args[plan.SolveAggregate]; ok && v == plan.SolveAggregateSubgroups {
		if !collar {
			return nil, "only a collar solve is taken across a subgroup's blocks"
		}
		if fs.scope.chapter == "" {
			return nil, "aggregate: subgroups reads the subgroups of the step's chapter, and the step values no chapter (scope: {chapter: <name>})"
		}
		mc.aggregate = true
	}
	for _, key := range []string{plan.SolveStartingAssets, plan.SolveDiscount, plan.SolveObservation, plan.SolveNoEarnedBase, plan.SolveFloor} {
		if _, ok := args[key]; ok && !collar {
			return nil, only(key)
		}
	}
	if !collar {
		return mc, ""
	}
	if v, ok := args[plan.SolveStartingAssets]; ok {
		m, isMap := v.(map[string]any)
		if !isMap || len(m) != 1 {
			return nil, "starting assets are {collar: {low: 0.98, high: 1.02}} or {amount: <number, setting or step>}"
		}
		switch {
		case m["collar"] != nil:
			if _, w := args["width"]; w {
				return nil, "give the collar's width or its low and high ends, not both"
			}
			ends, _ := m["collar"].(map[string]any)
			lo, okL := c.number(fs, ends["low"])
			hi, okH := c.number(fs, ends["high"])
			upper, hasUpper := ends[plan.SolveUpperAtLeast]
			if n := len(ends); !okL || !okH || !(n == 2 && !hasUpper || n == 3 && hasUpper) {
				return nil, "the collar's ends are {low: <number>, high: <number>}, factors of the reserve (0.98 and 1.02), with or without upper_at_least: <number, setting or step>"
			}
			mc.low, mc.high = lo, hi
			if hasUpper && upper != nil {
				ch, why := c.choiceOf(fs, upper, "amount the collar's upper end is at least")
				if why != "" {
					return nil, why
				}
				mc.upper = ch
			}
		case m["amount"] != nil:
			ch, why := c.choiceOf(fs, m["amount"], "stated starting assets")
			if why != "" {
				return nil, why
			}
			mc.amount = ch
		default:
			return nil, "starting assets are {collar: {low: 0.98, high: 1.02}} or {amount: <number, setting or step>}"
		}
	}
	if v, ok := args[plan.SolveFloor]; ok && v != "none" {
		ch, why := c.choiceOf(fs, v, "floor")
		if why != "" {
			return nil, why
		}
		mc.floor = ch
	}
	if v, ok := args[plan.SolveDiscount]; ok {
		d, why := c.discountOf(fs, v)
		if why != "" {
			return nil, why
		}
		mc.discount = d
	}
	if v, given := args[plan.SolveObservation]; given && v != nil && v != "" {
		if v != assets.ObserveEnd {
			return nil, fmt.Sprintf("observation %v: use end (blank: every month)", v)
		}
		mc.observation = assets.ObserveEnd
	}
	if v, given := args[plan.SolveNoEarnedBase]; given && v != nil && v != "" {
		if v != assets.NoEarnedBaseBorrowingRate || mc.discount.Kind != assets.DiscountEarnedRate {
			return nil, fmt.Sprintf("no earned base %v: use borrowing_rate with an earned-rate discount (blank: no substitute)", v)
		}
		mc.noEarnedBase = assets.NoEarnedBaseBorrowingRate
	}
	return mc, ""
}

// choiceOf is an amount choice: a number, a setting's number, or a step.
func (c *compiler) choiceOf(fs *fstep, v any, what string) (choice, string) {
	if x, ok := c.number(fs, v); ok {
		return choice{given: true, number: x}, ""
	}
	if ref := plan.SolveStepRef(v); ref != "" {
		return choice{given: true, ref: ref}, ""
	}
	return choice{}, fmt.Sprintf("the %s is a number, a setting or a step, not %v", what, v)
}

// discountOf is the collar's discount from the plan's discount: earned_rate,
// {scenario_column: {tenor, factor, spread}} or {curve: <name>}.
func (c *compiler) discountOf(fs *fstep, v any) (assets.Discount, string) {
	const forms = "the discount is earned_rate, {scenario_column: {tenor: 1y, factor: 1.05}} or {curve: <market curve>}"
	if s, ok := v.(string); ok {
		if s == assets.DiscountEarnedRate {
			return assets.Discount{Kind: assets.DiscountEarnedRate}, ""
		}
		return assets.Discount{}, forms
	}
	m, ok := v.(map[string]any)
	if !ok || len(m) != 1 {
		return assets.Discount{}, forms
	}
	if col, ok := m[assets.DiscountScenarioColumn].(map[string]any); ok {
		tenor, _ := col["tenor"].(string)
		factor, okF := c.numberOr(fs, col["factor"], 1)
		spread, okS := c.numberOr(fs, col["spread"], 0)
		for k := range col {
			if !slices.Contains([]string{"tenor", "factor", "spread"}, k) {
				okF = false
			}
		}
		if tenor == "" || !okF || !okS {
			return assets.Discount{}, "a scenario column discount is {tenor: <the interest rate file's tenor>, factor: <number>, spread: <number>} (blank factor 1, blank spread 0)"
		}
		d := assets.Discount{Kind: assets.DiscountScenarioColumn, Column: scenarios.RateSource{Tenor: tenor, Scalar: factor, Spread: spread}}
		if err := d.Validate(); err != nil {
			return assets.Discount{}, strings.TrimPrefix(err.Error(), "assets: ")
		}
		return d, ""
	}
	if name, ok := m[assets.DiscountCurve].(string); ok && name != "" {
		spots, why := c.curve(fs, name)
		if why != "" {
			return assets.Discount{}, "discount " + why
		}
		months := c.model.Settings().HorizonYears * 12
		return assets.Discount{Kind: assets.DiscountCurve, Curve: name, Factors: scenarios.Discounts(spots, months)}, ""
	}
	return assets.Discount{}, forms
}

// numberOr is a number argument (a setting's number) or def when blank.
func (c *compiler) numberOr(fs *fstep, v any, def float64) (float64, bool) {
	if v == nil {
		return def, true
	}
	return c.number(fs, v)
}

// collarWithChoices sets the resolved plan choices on the target.
func collarWithChoices(col *assets.Collar, mc *modeled, amount, floor, upper *float64) {
	if mc == nil {
		return
	}
	col.Low, col.High = mc.low, mc.high
	col.Discount, col.Observation, col.NoEarnedBase = mc.discount, mc.observation, mc.noEarnedBase
	col.Amount, col.Floor, col.UpperAtLeast = amount, floor, upper
}

// upperValue is the amount the collar's upper end is at least (OT1a; VM-20
// 7.D.3) for the nodes ids of the step the choice names, nil when the
// choice is not given, or why it is not there. A node holding reserve
// values (a formula_reserve: the plan's net premium reserve step) gives its
// reserve net of its deferred premium asset (nprParts: net of the credit
// for reinsurance ceded, or with gross the reserve before it, as the
// solve's run is); any other node its scalars, summed.
func (ch choice) upperValue(in rungraph.Inputs, ids []string, gross bool) (*float64, string) {
	return ch.upperValueOf(in, ids, gross, nil)
}

// upperValueOf is upperValue over the records kept alone (line → record;
// nil every record): a pool's part of its units (sr_pool.go).
func (ch choice) upperValueOf(in rungraph.Inputs, ids []string, gross bool, kept map[string]map[string]bool) (*float64, string) {
	if !ch.given || ch.ref == "" {
		return ch.value(in, ids)
	}
	basis := VM20Post
	if gross {
		basis = VM20Pre
	}
	sum, read := 0.0, false
	for _, d := range dedup(resolveIDs(in, slices.Clone(ids))) {
		r, why := result(in[d])
		if why != "" {
			return nil, why
		}
		if r == nil {
			continue
		}
		if len(r.Records) > 0 || len(r.Lines) > 0 {
			keptNPR(r, basis, kept, func(_ string, x float64, dpa *float64) {
				sum, read = sum+x, true
				if dpa != nil {
					sum -= *dpa
				}
			})
			continue
		}
		for _, s := range r.Scalars {
			sum, read = sum+s.Value, true
		}
	}
	if !read {
		return nil, "not computed: no value to read for the amount the collar's upper end is at least"
	}
	return &sum, ""
}

// upperKey is the text a solve's key gains for the step its collar's
// upper_at_least names, "" for none: a reserve method written per close
// from a template (the VM-20 net premium reserve's basis) is named by its
// content (nprBasis's folder), which the solve's own line keys do not
// carry.
func (c *compiler) upperKey(fs *fstep) string {
	mc := fs.modeled
	if mc == nil || mc.upper.ref == "" {
		return ""
	}
	t, _ := c.refStep(fs, mc.upper.ref)
	if t == nil || t.dropped || t.s.Derived == nil || t.s.Derived.Fn != "formula_reserve" {
		return ""
	}
	method, _ := t.s.Derived.Args["method"].(string)
	tmpl := nprTemplate(t, method)
	if tmpl == "" || method == FormulaReserveLine {
		return ""
	}
	file, why, err := c.nprBasis(t, method, tmpl)
	if err != nil || why != "" {
		return "" // the step itself is the requirement (formulaReserve)
	}
	return "upper_at_least " + mc.upper.ref + " reserve basis " + filepath.Base(filepath.Dir(file))
}

// Kept scenario scalars' names (P6): a solve's scalar name plus these.
const (
	KeptReserve   = ".scenario_reserve"           // floored (the same without a floor)
	KeptUnfloored = ".scenario_reserve_unfloored" // A + GPVAD_k
	KeptGPVAD     = ".gpvad"
	KeptMonth     = ".binding_month" // 1 = the end of the first month
)

// keptScenarios are the scenario scalars a solve with keep: scenarios
// writes, at level and owner: for a collar each scenario's reserve
// floored and unfloored, its GPVAD and binding month (rs); for another
// target each scenario's required starting assets (per) as its reserve.
func keptScenarios(name string, level runner.Level, owner string, scens []int, rs []assets.ScenarioReserve, per []float64) []runner.Scalar {
	var out []runner.Scalar
	num := func(k int) int {
		if k < len(scens) {
			return scens[k]
		}
		return k + 1
	}
	add := func(k int, suffix string, v float64) {
		out = append(out, runner.Scalar{Name: name + suffix, Level: level, Owner: owner, Value: v, Scenario: num(k)})
	}
	if rs != nil {
		for k, r := range rs {
			add(k, KeptReserve, r.Reserve)
			add(k, KeptUnfloored, r.Unfloored)
			add(k, KeptGPVAD, r.GPVAD)
			add(k, KeptMonth, float64(r.Month))
		}
		return out
	}
	for k, v := range per {
		add(k, KeptReserve, v)
		add(k, KeptUnfloored, v)
	}
	return out
}

// keptPerScenario is how many scalars keptScenarios writes per scenario
// at most (the memory check's count).
const keptPerScenario = 4

// entityOf is block's entity ("" when the structure does not name it).
func (c *compiler) entityOf(block string) string {
	if st := c.model.Structure(); st != nil {
		for _, b := range st.Blocks {
			if b.Name == block {
				return b.Entity
			}
		}
	}
	return ""
}

// splitShares are the blocks' asset split shares (US2b §5; VM-20 7.D.2)
// the solve starts from, nil when no block reads one; a block whose split
// node has no share for the chapter (one chapter's records) takes its
// whole segment, 1; a share of 0 is passed as it is (no starting assets:
// the runner tells a split from none by the shares given, never by 0).
func splitShares(in rungraph.Inputs, blocks []solveBlockRun) ([]float64, string) {
	var out []float64
	for i, b := range blocks {
		if b.shareID == "" {
			continue
		}
		if out == nil {
			out = make([]float64, len(blocks))
			for j := range out {
				out[j] = 1
			}
		}
		r := collect(in, []string{b.shareID})
		if r.NotComputed != "" {
			return nil, r.NotComputed
		}
		for _, s := range r.Scalars {
			if s.Name == b.shareName && s.Owner == b.block {
				out[i] = s.Value
			}
		}
	}
	return out, ""
}

// reads are the block's nodes the solve's choices read.
func (b solveBlockRun) reads() []string {
	out := append(append(append(append(slices.Clone(b.amountIDs), b.floorIDs...), b.upperIDs...), b.pimr.self...), b.pimr.all...)
	if b.shareID != "" {
		out = append(out, b.shareID)
	}
	return out
}

// choiceReads are block's reads for fs's solve choices: its nodes of the
// stated amount's and the floor's steps, and, for a step in a chapter of a
// basis with an asset split, the block's split node and the chapter's share
// (US2b §5: the chapter's solve starts from its share of the segment).
func (c *compiler) choiceReads(fs *fstep, block string, u *unitCtx) solveBlockRun {
	unit := unitName(u)
	br := solveBlockRun{block: block, pimr: c.pimrReads(fs, block, u)}
	if mc := fs.modeled; mc != nil {
		if mc.amount.ref != "" {
			br.amountIDs, _ = c.depsOne(fs, "block="+block, mc.amount.ref, unit)
		}
		if mc.floor.ref != "" {
			br.floorIDs, _ = c.depsOne(fs, "block="+block, mc.floor.ref, unit)
		}
		if mc.upper.ref != "" {
			br.upperIDs, _ = c.depsOne(fs, "block="+block, mc.upper.ref, unit)
		}
	}
	if fs.s.Run.Solve == nil || fs.scope.chapter == "" {
		return br
	}
	for _, t := range c.steps {
		if t.b != fs.b || t.ns != "" || t.dropped || t.s.Derived == nil || t.s.Derived.Fn != "asset_split" {
			continue
		}
		for _, m := range t.members {
			if m.name == "block="+block {
				br.shareID, br.shareName = m.id, t.id+"."+fs.scope.chapter
			}
		}
	}
	return br
}

// subgroupsOf are, by block, the subgroups of two or more blocks fs's
// collar solves as one (aggregate: subgroups; the valuation file's
// subgroups of the step's chapter as GroupsOf keeps them); nil when the
// step takes none. A block in no such subgroup is solved alone (D5).
func (c *compiler) subgroupsOf(fs *fstep) map[string]reporting.BlockGroup {
	mc := fs.modeled
	if mc == nil || !mc.aggregate || fs.memberContext != "" || fs.scope.chapter == "" {
		return nil
	}
	groups, _ := GroupsOf(c.setup, c.model.Structure(), fs.scope.chapter, "subgroups")
	var out map[string]reporting.BlockGroup
	for _, g := range groups {
		if len(g.Blocks) < 2 {
			continue
		}
		if out == nil {
			out = map[string]reporting.BlockGroup{}
		}
		for _, b := range g.Blocks {
			out[b] = g
		}
	}
	return out
}

// subgroupNode is subgroup g's solve node (not emitted: its key is the
// same from every block's member, so a second emit is an alias): every
// block's lines' LCF nodes (cur's as given, the others' emitted here), one
// solveRun across them, keyed on head (the solve's key parts before a
// block's holdings) and each block's holdings and line keys in the
// subgroup's order. A block is solved on the group's lines of it where it
// may be (groupLines, leftOutLines); why is the reason it cannot be
// solved: a block solved on part of its lines otherwise. kept are the
// blocks solved (in g's order): a block with no lines the step values is
// left out, and with fewer than two left the block is solved alone (no
// node).
func (c *compiler) subgroupNode(fs *fstep, u *unitCtx, g reporting.BlockGroup, cur string, curRun solveBlockRun, curKeys, head, extra, setDeps []string,
	assetsHead func(string) []string, ov *assets.Overlay, stress string, emit emitter) (n rungraph.Node, kept []string, why string, err error) {
	return c.subgroupNodeAt(fs, nodeID(fs, "")+"/subgroup="+g.Name, u, g, cur, curRun, curKeys, head, extra, setDeps, assetsHead, ov, stress, emit)
}

// subgroupNodeAt is subgroupNode with its node's ID gid.
func (c *compiler) subgroupNodeAt(fs *fstep, gid string, u *unitCtx, g reporting.BlockGroup, cur string, curRun solveBlockRun, curKeys, head, extra, setDeps []string,
	assetsHead func(string) []string, ov *assets.Overlay, stress string, emit emitter) (n rungraph.Node, kept []string, why string, err error) {
	parts := append([]string{"subgroup " + g.Name}, head...)
	assetsRead := true
	var blocks []solveBlockRun
	deps := slices.Clone(extra)
	var holes []string
	st := c.model.Structure()
	// Each block's own lines the solve is over (solveBlockRun.lines): the
	// current block's are fs's, which would be read as the first block's.
	curRun.lines = fs.solveLines
	whole := *fs
	whole.solveLines = nil
	fs = &whole
	for _, name := range g.Blocks {
		br, keys := curRun, curKeys
		if name != cur {
			runs, err := c.lcfRuns(fs, "block="+name, u, "")
			if err != nil {
				return rungraph.Node{}, nil, "", err
			}
			if fs.scenario != 0 {
				// An exclusion test's solve of one scenario (US3b): every
				// block's runs of that scenario, as the current block's
				// (onScenario), so the node is the same from each block.
				_, _, runs, _ = onScenario(fs.scenario, nil, nil, runs)
			}
			if len(runs) == 0 {
				continue
			}
			keys = nil
			br = c.choiceReads(fs, name, u)
			br.coupledRefusals = coupledRefusals(runs)
			for _, lr := range runs {
				keys = append(keys, string(lr.key))
				if lr.coupled {
					continue
				}
				lid, err := c.emitLCF(fs, lr, emit)
				if err != nil {
					return rungraph.Node{}, nil, "", err
				}
				br.lcfIDs, br.runs = append(br.lcfIDs, lid), append(br.runs, lr)
			}
			if b := st.BlockOf(firstLine(runs)); b != nil {
				// As the current block's (runNodes): the group's part of
				// the block, or the block less the lines left out.
				if br.lines = c.groupLines(fs, *b, runs, u); br.lines == nil {
					br.lines = c.leftOutLines(fs, *b, runs)
				}
				if why := c.partialBlock(fs, *b, runs); why != "" && br.lines == nil {
					return rungraph.Node{}, nil, why, nil
				}
			}
			holes = append(holes, c.linesHoles(runs, gid)...)
		}
		if fs.s.Run.Assets != "" {
			parts = append(parts, assetsHead(name)...)
		}
		inputs, ok := c.assetInputs(name, stress)
		parts, assetsRead = append(parts, inputs), assetsRead && ok
		parts = append(append(parts, "block "+name), keys...)
		deps = append(append(deps, br.lcfIDs...), br.reads()...)
		blocks = append(blocks, br)
		kept = append(kept, name)
	}
	if len(kept) < 2 {
		return rungraph.Node{}, kept, "", nil
	}
	deps = dedup(append(append(deps, holes...), setDeps...))
	var lcfIDs []string // every block's, their runs' keys in parts
	for _, b := range blocks {
		lcfIDs = append(lcfIDs, b.lcfIDs...)
	}
	reads, complete := c.readKeys(deps, heldKeys(parts), lcfIDs, holes, setDeps, fs.gates)
	var key store.Hash // none when a segment does not load (assetInputs)
	if assetsRead {
		key = hashText(append(parts, reads...)...)
		c.keyedSolve(key, complete)
	}
	return rungraph.Node{ID: gid, Key: key, Deps: deps, Run: c.solveRun(fs, blocks, extra, holes, ov, stress)}, kept, "", nil
}

// firstLine is the line of runs' first run, "" for none.
func firstLine(runs []lcfRun) string {
	if len(runs) == 0 {
		return ""
	}
	return runs[0].r.Line
}

// ownOfSubgroup is block's own node in subgroup g: its own reserve at the
// subgroup's answer (its starting assets plus its own GPVAD by scenario,
// under the solve's statistic; US3a §3.3, for VM-20 4.C and 5.G), read
// from the subgroup's solve gid, with its own kept scenarios.
func (c *compiler) ownOfSubgroup(fs *fstep, g reporting.BlockGroup, block, gid string) func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
	at := slices.Index(g.Blocks, block) // g as subgroupNode kept it
	sv := fs.s.Run.Solve
	keep := fs.modeled != nil && fs.modeled.keep
	return func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		r, why := result(in[gid])
		if why != "" {
			return &Result{NotComputed: why}, nil
		}
		if r == nil || r.Solve == nil || at < 0 || at >= len(r.Solve.SegmentReserves) {
			return &Result{NotComputed: "not computed: the subgroup's solve has no value for block " + block}, nil
		}
		own := r.Solve.SegmentReserves[at]
		values := make([]float64, len(own))
		for k, x := range own {
			values[k] = x.Reserve
		}
		v := values[0]
		if sv.Statistic == assets.StatisticCTE {
			var err error
			if v, err = statisticOf("cte", values, sv.StatisticValue); err != nil {
				return nil, err
			}
		}
		out := &Result{Scalars: []runner.Scalar{{Name: fs.id, Level: runner.LevelBlock, Owner: block, Value: v}},
			Notes: []string{fmt.Sprintf("block %s is valued in subgroup %s with %s: this is its own reserve at the subgroup's answer; %s.%s reads the subgroup's", block, g.Name, strings.Join(slices.DeleteFunc(slices.Clone(g.Blocks), func(x string) bool { return x == block }), ", "), fs.s.ID, SubgroupPart)}}
		if keep {
			out.ScenarioScalars = keptScenarios(fs.id, runner.LevelBlock, block, r.Solve.Scenarios, own, nil)
		}
		return out, nil
	}
}

// ModeledComposeFunctions are the compose functions US3a adds: the
// largest kept scenario reserve (max_over_scenarios), a weighted pair of
// two statistics (weighted, VM-22 9.C.3) and the larger of solves on
// different asset rules (max_of_solves, VM-20 7.E.1.g, VM-22 4.D.3.b).
// The cte compose function (runner's) also reads kept scenarios.
var ModeledComposeFunctions = []string{"max_over_scenarios", "weighted", "max_of_solves"}

// ComposeArgSpecs are the compose functions' arguments, and their blanks:
// cte's level (blank: 0, the mean of every value, as before) and value
// (blank: each kept scenario reserve floored, the same without a floor;
// unfloored: before the floor); max_over_scenarios' value (the same);
// weighted's weight E (blank: 1, the whole excess of the second over the
// first, VM-22 9.C.7's value without support for a lower one).
var ComposeArgSpecs = map[string][]plan.ArgSpec{
	"cte":                {{Name: "level", Kind: plan.ArgNumber}, {Name: "value", Kind: plan.ArgString}},
	"max_over_scenarios": {{Name: "value", Kind: plan.ArgString}},
	"weighted":           {{Name: "weight", Kind: plan.ArgNumber}},
}

// keptRefs are fs's of refs whose solves keep their scenarios.
func (c *compiler) keptRefs(fs *fstep) []string {
	var out []string
	for _, r := range fs.s.Of {
		if t, _ := c.refStep(fs, r); t != nil && t.modeled != nil && t.modeled.keep {
			out = append(out, r)
		}
	}
	return out
}

// scenarioComposeNode is a compose step of a ModeledComposeFunctions
// function, or cte over solves that keep their scenarios (US3a §2, §4);
// done is false for cte over members that kept none (runner.Compose's cte
// at the step's level, as before).
func (c *compiler) scenarioComposeNode(fs *fstep, m, unit, id string, level runner.Level, owner string, deps []string, emit emitter) (nid string, done bool, err error) {
	co := fs.s.Compose
	refs := fs.s.Of
	per := make([][]string, len(refs))
	var all []string
	for i, r := range refs {
		per[i], _ = c.depsOne(fs, m, r, unit)
		all = append(all, per[i]...)
	}
	missing := func(why string) (string, bool, error) {
		c.requireInput(fs, why)
		nid, err := emit(missingNode(id, fs.missing))
		return nid, true, err
	}
	switch co.Fn {
	case "max_of_solves":
		if len(refs) < 2 {
			return missing("max_of_solves compares two or more solves (of: [<step>, <step>])")
		}
		for _, r := range refs {
			if t, _ := c.refStep(fs, r); t == nil || t.s.Run == nil || t.s.Run.Solve == nil {
				return missing("max_of_solves compares solves, and " + r + " is not a run step with a solve")
			}
		}
		// A variant a static when turns off (US4: VM-20 7.E.1.g's
		// alternative when its demonstration is elected) is left out; the
		// others are compared.
		var off []string
		live, livePer := refs[:0:0], per[:0:0]
		for i, r := range refs {
			if t, _ := c.refStep(fs, r); t.dropped {
				off = append(off, r)
				continue
			}
			live, livePer = append(live, r), append(livePer, per[i])
		}
		if len(live) == 0 {
			return missing("max_of_solves: every variant is turned off")
		}
		refs, per = live, livePer
		nid, err := emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
			// A variant its gate did not run (its members collected no
			// value) is left out, as one turned off (US4).
			refs, per := refs, per
			var ran []string
			var ranPer [][]string
			for i := range refs {
				if r := collect(in, per[i]); r.NotComputed != "" || len(r.Scalars) > 0 {
					ran, ranPer = append(ran, refs[i]), append(ranPer, per[i])
				}
			}
			if len(ran) == 0 {
				return &Result{NotComputed: "not computed: no variant of " + strings.Join(refs, ", ") + " ran"}, nil
			}
			refs, per = ran, ranPer
			best, selected, nc := pairedLargest(in, "max_of_solves", refs, per, per)
			if nc != nil {
				return nc, nil
			}
			lv, ow := level, owner
			if co.Level == "" {
				// The binding solve's own level and owner.
				if r := collect(in, per[best]); len(r.Scalars) > 0 {
					lv, ow = r.Scalars[0].Level, r.Scalars[0].Owner
				}
			}
			names := make([]string, len(refs))
			for i, r := range refs {
				names[i] = r
				if t, _ := c.refStep(fs, r); t != nil && t.s.Label != "" {
					names[i] = t.s.Label // its label, in words (US4)
				}
			}
			notes := []string{fmt.Sprintf("binding variant: %s (the larger of %s)", names[best], strings.Join(names, ", "))}
			if len(off) > 0 {
				notes = append(notes, "not run (turned off): "+strings.Join(off, ", "))
			}
			return &Result{Scalars: []runner.Scalar{{Name: fs.id, Level: lv, Owner: ow, Value: selected[best]}}, Notes: notes}, nil
		}})
		return nid, true, err
	case "weighted":
		if len(refs) != 2 {
			return missing("weighted reads two statistics (of: [<first>, <second>])")
		}
		w, ok := c.numberOr(fs, co.Args["weight"], 1)
		if !ok {
			return missing("weighted's weight is a number")
		}
		nid, err := emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
			a, why := sumOf(in, per[0])
			if why != "" {
				return &Result{NotComputed: why}, nil
			}
			b, why := sumOf(in, per[1])
			if why != "" {
				return &Result{NotComputed: why}, nil
			}
			return &Result{Scalars: []runner.Scalar{{Name: fs.id, Level: level, Owner: owner, Value: a + w*max(0, b-a)}},
				Notes: []string{fmt.Sprintf("%s + %s × the excess of %s over it", refs[0], strconv.FormatFloat(w, 'g', -1, 64), refs[1])}}, nil
		}})
		return nid, true, err
	}
	// cte and max_over_scenarios over kept scenarios.
	kept := c.keptRefs(fs)
	if len(kept) == 0 {
		if co.Fn == "cte" {
			return "", false, nil
		}
		return missing(co.Fn + " reads the scenarios a solve keeps (keep: scenarios), and " + strings.Join(refs, ", ") + " keeps none")
	}
	suffix := KeptReserve
	switch v := co.Args["value"]; v {
	case nil, "floored":
	case "unfloored":
		suffix = KeptUnfloored
	default:
		return missing(fmt.Sprintf("%s's value is floored (the blank) or unfloored, not %v", co.Fn, v))
	}
	cteLevel, ok := c.numberOr(fs, co.Args["level"], 0)
	if !ok {
		return missing("cte's level is a number")
	}
	nid, err = emit(rungraph.Node{ID: id, Deps: deps, Keep: c.pathOutputStep(fs, m, unit, map[*fstep]bool{}), Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		type series struct {
			level  runner.Level
			owner  string
			name   string
			values []float64
			scens  []int
		}
		var order []string
		by := map[string]*series{}
		for _, d := range resolveIDs(in, all) {
			if _, ok := in[d].(rungraph.NotNeededOutput); ok {
				continue
			}
			r, why := result(in[d])
			if why != "" {
				return &Result{NotComputed: why}, nil
			}
			for _, s := range r.ScenarioScalars {
				if !strings.HasSuffix(s.Name, suffix) {
					continue
				}
				k := s.Level.String() + ":" + s.Owner
				if by[k] == nil {
					by[k] = &series{level: s.Level, owner: s.Owner, name: s.Name}
					order = append(order, k)
				}
				by[k].values = append(by[k].values, s.Value)
				by[k].scens = append(by[k].scens, s.Scenario)
			}
		}
		if len(order) == 0 {
			return &Result{NotComputed: "not computed: no kept scenario has a value"}, nil
		}
		out := &Result{}
		for _, k := range order {
			s := by[k]
			sc := runner.Scalar{Name: fs.id, Level: s.level, Owner: s.owner, Provenance: []string{s.name}}
			if co.Fn == "cte" {
				v, err := statisticOf("cte", s.values, cteLevel)
				if err != nil {
					return nil, fmt.Errorf("compose cte: %s: %w", fs.id, err)
				}
				sc.Value = v
			} else {
				i := 0
				for j, x := range s.values {
					if x > s.values[i] {
						i = j
					}
				}
				v, err := statisticOf("max", s.values, 0)
				if err != nil {
					return nil, fmt.Errorf("compose max_over_scenarios: %s: %w", fs.id, err)
				}
				sc.Value = v
				out.Notes = append(out.Notes, fmt.Sprintf("%s: binding scenario %d", s.owner, s.scens[i]))
			}
			out.Scalars = append(out.Scalars, sc)
		}
		return out, nil
	}})
	return nid, true, err
}

// statisticOf is runner.Compose's statistic fn (cte at level, or max) over
// values: the compose functions' own arithmetic (numeric's), never a
// second one.
func statisticOf(fn string, values []float64, level float64) (float64, error) {
	in := make([]runner.Scalar, len(values))
	for i, v := range values {
		in[i] = runner.Scalar{Name: "scenario", Scenario: i + 1, Value: v}
	}
	out, err := runner.Compose(fn, runner.ComposeArgs{Name: "statistic", CTELevel: level}, in)
	return out.Value, err
}
