package compile

// An elected stochastic reserve subgroup (the valuation file's us_stat:
// <chapter>: subgroups; VM-20 5.A) is solved as one pool, whatever the
// exclusion test groups (D5, US3a). A collar step per an exclusion
// test group's units with aggregate: subgroups solves, for each subgroup
// and reserving category, the subgroup's records of that category in
// every unit the step values whose gate is open, under one scale: the
// pool is neither split at the groups' boundaries nor enlarged to a
// larger group. A category is pooled on its own: VM-20 5.G takes each
// category's stand-alone stochastic reserve. A unit's reserve takes each
// of its blocks' part of the pool's reserve, in proportion to the blocks'
// own reserves at the pool's answer; the parts sum to the pool's reserve
// (owner, 2026-12-09). A unit whose gate is closed (its group passes the
// stochastic exclusion test) adds nothing to the pool (owner,
// 2026-12-09). A unit's blocks no subgroup lists keep the unit's own
// solve: several solved as one (unitGroupOf; owner, 2026-12-09). These
// calculations have not been vetted. Do not rely on them for valuation
// reporting.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
)

// unitSet is every unit of one expansion, the records' reserving
// categories and the pools already built (expandRun builds the units
// first, then each unit's steps, on one goroutine).
type unitSet struct {
	units []*unitCtx
	// catOf is each record's reserving category, line then record; nil
	// when the expansion's grouping reads none (every record "").
	catOf map[string]map[string]string
	pools map[string][]poolPart // pool node → its parts
}

// recordCategories are, from a reserving categories' grouping result
// (category → line → records), each record's category.
func recordCategories(r *Result) map[string]map[string]string {
	out := map[string]map[string]string{}
	for cat, byLine := range r.Units {
		for line, ids := range byLine {
			if out[line] == nil {
				out[line] = map[string]string{}
			}
			for _, id := range ids {
				out[line][id] = cat
			}
		}
	}
	return out
}

func (s *unitSet) categoryOf(line, id string) string {
	if s.catOf == nil {
		return ""
	}
	return s.catOf[line][id]
}

// part is unit u's records of block b's lines in category cat, nil for
// none.
func (s *unitSet) part(u *unitCtx, b *projection.Block, cat string) map[string]map[string]bool {
	var out map[string]map[string]bool
	for _, line := range b.Lines {
		for id := range u.set[line] {
			if s.categoryOf(line, id) != cat {
				continue
			}
			if out == nil {
				out = map[string]map[string]bool{}
			}
			if out[line] == nil {
				out[line] = map[string]bool{}
			}
			out[line][id] = true
		}
	}
	return out
}

// categories are the reserving categories of block b's records in unit
// u, in VM-20's order.
func (s *unitSet) categories(u *unitCtx, b *projection.Block) []string {
	var out []string
	for _, line := range b.Lines {
		for id := range u.set[line] {
			if cat := s.categoryOf(line, id); !slices.Contains(out, cat) {
				out = append(out, cat)
			}
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		if d := vm20CategoryRank(a) - vm20CategoryRank(b); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	return out
}

func vm20CategoryRank(cat string) int {
	if i := slices.Index(vm20CategoryOrder, cat); i >= 0 {
		return i
	}
	return len(vm20CategoryOrder)
}

// partCtx is the unit context a part's runs are on: the unit's own name
// when the part is every record of the unit in the block's lines (its
// runs are the unit's), else one named for the pool's category (not
// "<unit>/<category>", the by-category units' own names).
func partCtx(u *unitCtx, b *projection.Block, cat string, set map[string]map[string]bool) *unitCtx {
	name := u.name
	for _, line := range b.Lines {
		if len(u.set[line]) != len(set[line]) {
			name = u.name + "/pool_" + cat
			break
		}
	}
	return &unitCtx{name: name, set: set, lineUnits: u.lineUnits, leftUnits: u.leftUnits, all: u.all}
}

// poolsCategories reports whether the units of grouping step group need
// their records' reserving categories: exclusion test groups (not split
// by category) of a chapter whose valuation elects a subgroup.
func (c *compiler) poolsCategories(group *fstep) bool {
	d := group.s.Derived
	if d == nil || d.Fn != "exclusion_groups" || len(group.s.Of) != 1 || d.Args["split"] == SplitByCategory {
		return false
	}
	ch, _ := d.Args["chapter"].(string)
	if ch == "" {
		ch = group.scope.chapter
	}
	groups, _ := GroupsOf(c.setup, c.model.Structure(), ch, "subgroups")
	return len(groups) > 0
}

// electedPools are, by block, the elected subgroup fs's solve in unit u
// pools (every subgroup GroupsOf keeps, one block or more); nil when fs
// pools none: not a collar with aggregate: subgroups per units.
func (c *compiler) electedPools(fs *fstep, u *unitCtx) map[string]reporting.BlockGroup {
	mc, sv := fs.modeled, fs.s.Run.Solve
	if u == nil || u.all == nil || mc == nil || !mc.aggregate || sv == nil || sv.Target != "collar" ||
		fs.memberContext != "" || fs.scope.chapter == "" || fs.cell != "" || fs.scenario != 0 {
		return nil
	}
	groups, _ := GroupsOf(c.setup, c.model.Structure(), fs.scope.chapter, "subgroups")
	var out map[string]reporting.BlockGroup
	for _, g := range groups {
		for _, b := range g.Blocks {
			if out == nil {
				out = map[string]reporting.BlockGroup{}
			}
			out[b] = g
		}
	}
	return out
}

// unitGates are the gates of fs's nodes in unit (fs is the step in its
// own unit, unitGated's: its last gate is that unit's).
func (c *compiler) unitGates(fs *fstep, unit string) []string {
	if !c.unitGate(fs) || len(fs.gates) == 0 {
		return slices.Clone(fs.gates)
	}
	return append(slices.Clone(fs.gates[:len(fs.gates)-1]), nodeID(fs, "unit="+unit+"/gate"))
}

// poolPart is one unit's records of one block in a pool: its solve's
// reads, the node that is on when the unit's gate is open, and its
// records' holes.
type poolPart struct {
	unit, block string
	br          solveBlockRun
	on          string
	holes       []string
}

// npr is the part's net premium reserve, on the side the solve is on
// (gross: before reinsurance): its records of the step its collar's upper
// end reads, 0 when that step names none; why when it is not computed.
func (p poolPart) npr(in rungraph.Inputs, gross bool) (float64, string) {
	basis := VM20Post
	if gross {
		basis = VM20Pre
	}
	sum := 0.0
	for _, d := range dedup(resolveIDs(in, slices.Clone(p.br.upperIDs))) {
		r, why := result(in[d])
		if why != "" {
			return 0, why
		}
		if r != nil {
			keptNPR(r, basis, p.br.records, func(_ string, x float64, _ *float64) { sum += x })
		}
	}
	return sum, ""
}

// poolID is the node of subgroup g's pool of category cat in fs.
func poolID(fs *fstep, g, cat string) string {
	id := nodeID(fs, "") + "/pool=" + g
	if cat != "" {
		id += "/" + cat
	}
	return id
}

// poolNode emits, once per expansion, the solve of subgroup g's records
// of category cat across every unit of fs's expansion, and returns its
// node and parts. hole is why the step's solves are not computed, ov its
// asset rules, stress the stress its coupled lines are solved under.
func (c *compiler) poolNode(fs *fstep, u *unitCtx, g reporting.BlockGroup, cat, hole string, setDeps []string, ov *assets.Overlay, stress string, emit emitter) (string, []poolPart, error) {
	pid := poolID(fs, g.Name, cat)
	set := u.all
	if parts, ok := set.pools[pid]; ok {
		return pid, parts, nil
	}
	st := c.model.Structure()
	var parts []poolPart
	var deps, reads []string
	var gateSets [][]string
	gateIDs := map[string]bool{}
	why := ""
	coupled := false
	cats := map[string]bool{} // the subgroup's categories in the expansion
	for _, unit := range set.units {
		ugates := c.unitGates(fs, unit.name)
		in := false
		for _, name := range g.Blocks {
			b := blockNamed(st, name)
			if b == nil {
				continue
			}
			for _, k := range set.categories(unit, b) {
				cats[k] = true
			}
			recs := set.part(unit, b, cat)
			if recs == nil {
				continue
			}
			pctx := partCtx(unit, b, cat, recs)
			pfs := *fs
			pfs.gates = ugates
			runs, err := c.lcfRuns(&pfs, "block="+name, pctx, "")
			if err != nil {
				return "", nil, err
			}
			if len(runs) == 0 {
				continue
			}
			br := c.choiceReads(fs, name, unit)
			br.coupledRefusals = coupledRefusals(runs)
			br.records = recs        // the collar's upper end: the part's own NPR
			if br.pimr.amount != 0 { // equal shares by the group's categories (pimr_collar.go)
				cs := map[string]bool{}
				for i := range st.Blocks {
					for _, k := range set.categories(unit, &st.Blocks[i]) {
						cs[k] = true
					}
				}
				br.pimr.cats = max(len(cs), 1)
			}
			for _, lr := range runs {
				if lr.coupled {
					coupled = true
					continue
				}
				lid, err := c.emitLCF(&pfs, lr, emit)
				if err != nil {
					return "", nil, err
				}
				br.lcfIDs, br.runs = append(br.lcfIDs, lid), append(br.runs, lr)
			}
			if lines := c.groupLines(&pfs, *b, runs, pctx); lines != nil {
				br.lines = lines // the pool's part of the block
			} else if lines := c.leftOutLines(fs, *b, runs); lines != nil {
				br.lines = lines
			} else if w := c.partialBlock(fs, *b, runs); w != "" && why == "" {
				why = w
			}
			on := pid + "/unit=" + unit.name + "/block=" + name
			if _, err := emit(rungraph.Node{ID: on, Deps: ugates, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
				return &Result{}, nil
			}}); err != nil {
				return "", nil, err
			}
			p := poolPart{unit: unit.name, block: name, br: br, on: on, holes: c.linesHoles(runs, pid)}
			parts = append(parts, p)
			deps = append(append(append(append(deps, br.lcfIDs...), br.reads()...), on), p.holes...)
			reads = append(reads, c.deps(fs, "unit="+unit.name, unit.name)...)
			in = true
		}
		if in {
			gateSets = append(gateSets, ugates)
			for _, gid := range ugates {
				gateIDs[gid] = true
			}
		}
	}
	for _, gid := range fs.gates {
		gateIDs[gid] = true // c.deps adds the current unit's
	}
	var extra []string
	for _, d := range dedup(reads) {
		if !gateIDs[d] {
			extra = append(extra, d)
		}
	}
	if !coupled {
		stress = ""
	}
	var info []string
	if len(cats) > 1 && cat == firstCategory(cats) {
		info = []string{fmt.Sprintf("Subgroup %s holds more than one reserving category: its stochastic reserve is calculated for each category on its own, across the subgroup's blocks (VM-20 5.G).", g.Name)}
	}
	n := rungraph.Node{ID: pid, Deps: dedup(append(append(deps, extra...), setDeps...)), Gates: gateSets, Run: c.poolRun(fs, g.Name, parts, extra, ov, stress, info)}
	switch {
	case hole != "":
		n.Run = notComputed(pid, hole)
	case why != "":
		n.Run = notComputed(pid, why)
	}
	if _, err := emit(n); err != nil {
		return "", nil, err
	}
	if set.pools == nil {
		set.pools = map[string][]poolPart{}
	}
	set.pools[pid] = parts
	return pid, parts, nil
}

func firstCategory(cats map[string]bool) string {
	var out []string
	for k := range cats {
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, b string) int {
		if d := vm20CategoryRank(a) - vm20CategoryRank(b); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	return out[0]
}

func blockNamed(st *projection.Structure, name string) *projection.Block {
	if st == nil {
		return nil
	}
	for i := range st.Blocks {
		if st.Blocks[i].Name == name {
			return &st.Blocks[i]
		}
	}
	return nil
}

// poolRun solves the pool's parts whose units are on (their gate open)
// under one scale; its Solve's SegmentReserves are by part, nil for a
// part left out (one part solved alone: its scenario reserves).
func (c *compiler) poolRun(fs *fstep, group string, parts []poolPart, extra []string, ov *assets.Overlay, stress string, info []string) func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
	var mu sync.Mutex
	solves := map[string]func(context.Context, rungraph.Inputs) (rungraph.Output, error){}
	return func(ctx context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		var live []int
		for i, p := range parts {
			if _, off := in[p.on].(rungraph.NotNeededOutput); !off {
				live = append(live, i)
			}
		}
		if len(live) == 0 {
			return &Result{NotComputed: "not computed: no exclusion test group of subgroup " + group + " needs its stochastic reserve"}, nil
		}
		key := fmt.Sprint(live)
		mu.Lock()
		run := solves[key]
		if run == nil {
			var blocks []solveBlockRun
			var holes []string
			for _, i := range live {
				blocks, holes = append(blocks, parts[i].br), append(holes, parts[i].holes...)
			}
			run = c.solveRun(fs, blocks, extra, holes, ov, stress)
			solves[key] = run
		}
		mu.Unlock()
		out, err := run(ctx, in)
		r, ok := out.(*Result)
		if err != nil || !ok || r.Solve == nil {
			return out, err
		}
		aligned := make([][]assets.ScenarioReserve, len(parts))
		switch {
		case len(live) == 1:
			aligned[live[0]] = r.Solve.ScenarioReserves
		case len(r.Solve.SegmentReserves) == len(live):
			for k, i := range live {
				aligned[i] = r.Solve.SegmentReserves[k]
			}
		default:
			return &Result{NotComputed: "not computed: the stochastic reserve of subgroup " + group + " has no reserve for each of its blocks"}, nil
		}
		solve := *r.Solve
		solve.SegmentReserves = aligned
		res := *r
		res.Solve = &solve
		res.Information = append(slices.Clone(r.Information), info...)
		return &res, nil
	}
}

// poolShareNode is part at's share of pool pid as unit u's (node id): the
// pool's reserve in proportion to the parts' own reserves at its answer
// (their starting assets plus own GPVAD by scenario, under the solve's
// statistic), or, when those nearly cancel or sum to the opposite sign to
// the pool's, its own and its share by net premium reserve of the
// difference (splitByOwn); all of it by net premium reserve when those are
// all zero. Its kept scenarios are its own scaled to its share, or moved to
// it by a constant where it keeps its own or its own is zero.
func (c *compiler) poolShareNode(fs *fstep, group, pid string, parts []poolPart, at int, id string, deps []string) rungraph.Node {
	sv := fs.s.Run.Solve
	keep := fs.modeled != nil && fs.modeled.keep
	block := parts[at].block
	gross := fs.s.Run.Reinsurance == "gross"
	reads := []string{pid}
	for _, p := range parts {
		reads = append(reads, p.br.upperIDs...)
	}
	return rungraph.Node{ID: id, Deps: dedup(append(reads, deps...)), Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		r, why := result(in[pid])
		if why != "" {
			return &Result{NotComputed: why}, nil
		}
		if r == nil || r.Solve == nil || len(r.Scalars) == 0 || len(r.Solve.SegmentReserves) != len(parts) {
			return &Result{NotComputed: "not computed: the stochastic reserve of subgroup " + group + " has no value for block " + block}, nil
		}
		total := r.Scalars[0].Value
		own := make([]float64, len(parts))
		var on []int
		for i, seg := range r.Solve.SegmentReserves {
			if seg == nil {
				continue
			}
			values := make([]float64, len(seg))
			for k, x := range seg {
				values[k] = x.Reserve
			}
			v := 0.0
			if len(values) > 0 {
				v = values[0]
			}
			if sv.Statistic == assets.StatisticCTE {
				var err error
				if v, err = statisticOf("cte", values, sv.StatisticValue); err != nil {
					return nil, err
				}
			}
			own[i] = v
			on = append(on, i)
		}
		count := len(on)
		if count == 0 {
			// One part solved alone with no scenario reserves: the
			// pool's reserve is its own.
			count, on = 1, []int{at}
			own[at] = total
		}
		if !slices.Contains(on, at) {
			return &Result{NotComputed: "not computed: block " + block + " is not in the stochastic reserve of subgroup " + group}, nil
		}
		sum := 0.0
		for _, i := range on {
			sum += own[i]
		}
		values, nprs := make([]float64, count), make([]float64, count)
		for k, i := range on {
			values[k] = own[i]
			if nprs[k], why = parts[i].npr(in, gross); why != "" {
				return &Result{NotComputed: why}, nil
			}
		}
		weights, equal := sharesOf(nprs)
		by := "by net premium reserve"
		if equal {
			by = "equally, as the blocks' net premium reserves sum to zero or less or have opposite signs"
		}
		shares, rule := splitByOwn(total, values, weights)
		share := shares[slices.Index(on, at)]
		basis := "in proportion to the blocks' own reserves at the subgroup's answer"
		switch {
		case rule.kept():
			reason := "have opposite signs and nearly cancel"
			if rule == splitOtherSign {
				reason = "sum to an amount of the opposite sign to the subgroup's"
			}
			basis = fmt.Sprintf("its own reserve at the subgroup's answer, %s, and its part of the difference between the subgroup's, %s, and the sum of the blocks' own, %s, which is allocated %s: the blocks' own %s, so the subgroup's is not allocated in proportion to them", formatAmount(own[at]), formatAmount(total), formatAmount(sum), by, reason)
		case rule == splitWeightsOnly:
			basis = by + ", as the blocks' own reserves at the subgroup's answer are zero"
			if equal {
				basis = "equally, as the blocks' own reserves at the subgroup's answer are zero and their net premium reserves sum to zero or less or have opposite signs"
			}
		}
		var with []string
		for _, i := range on {
			if parts[i].block != block && !slices.Contains(with, parts[i].block) {
				with = append(with, parts[i].block)
			}
		}
		note := fmt.Sprintf("block %s takes %s of the stochastic reserve of subgroup %s, %s", block, formatAmount(share), group, basis)
		if len(with) > 0 {
			note = fmt.Sprintf("block %s is valued in subgroup %s with %s: it takes %s of the subgroup's stochastic reserve, %s", block, group, strings.Join(with, ", "), formatAmount(share), basis)
		}
		out := &Result{Scalars: []runner.Scalar{{Name: fs.id, Level: runner.LevelBlock, Owner: block, Value: share}}, Notes: []string{note}}
		if rule.kept() {
			out.Information = []string{"The stochastic reserve: " + note + "."}
		}
		if keep {
			if seg := r.Solve.SegmentReserves[at]; seg != nil {
				scaled := slices.Clone(seg)
				if f := share / own[at]; rule.kept() || own[at] == 0 {
					for k := range scaled { // the statistic moves with a constant
						scaled[k].Reserve += share - own[at]
						scaled[k].Unfloored += share - own[at]
					}
				} else {
					for k := range scaled {
						scaled[k].Reserve *= f
						scaled[k].Unfloored *= f
					}
				}
				out.ScenarioScalars = keptScenarios(fs.id, runner.LevelBlock, block, r.Solve.Scenarios, scaled, nil)
			} else {
				out.ScenarioScalars = keptScenarios(fs.id, runner.LevelBlock, block, r.Solve.Scenarios, r.Solve.ScenarioReserves, r.Solve.PerScenario)
			}
		}
		return out, nil
	}}
}

func formatAmount(v float64) string { return fmt.Sprintf("%.2f", v) }
