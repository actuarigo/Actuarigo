package runner

// The asset-side solve of one block, not user-facing yet: the run-off
// (VB01_2e) and the set solve with coupled lines (VB01_3b, solveBlock). Their
// callers are the tests and the plan's run step with solve: (VB01_5a). No CLI flag and no output file: an output belongs to the node
// that asks for it (VB01_4a).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/projection"
)

// solveBlockRunOff finds, for interest rate scenario sc, the starting
// assets that run block's liability cash flows off exactly (assets.RunOff),
// by scaling its segment's holdings and its own opening cash (decision D10).
//
// The liabilities are the block's lines' results as projected (results, by
// line name: the values the LCF store holds), never re-projected: their
// ALL aggregates summed on clones (addAggregate) and the net cash flow the
// statements' asset projection receives (financials.LiabilityNetCashFlows).
// The portfolio is the block's segment's portfolios pooled under the
// block's strategy (selectPool), on scenario sc. A standalone block starts
// from its segment's opening_cash; a pooled block from none (its cash is
// the company's rule, which a solve does not apply).
func solveBlockRunOff(sh shared, block *projection.Block, sc int, results map[string]*lineResult) (assets.SolveResult, error) {
	fail := func(format string, args ...any) (assets.SolveResult, error) {
		return assets.SolveResult{}, fmt.Errorf("block %s: "+format, append([]any{block.Name}, args...)...)
	}
	liab, err := blockLiability(block, results)
	if err != nil {
		return fail("%w", err)
	}
	cfg, cash, err := segmentConfig(sh, block, sc)
	if err != nil {
		return fail("%w", err)
	}
	res, err := assets.Solve(assets.SolveInput{
		Config:  cfg,
		Options: assets.Options{ValuationDate: sh.settings.ValuationDate, Months: len(liab), LiabilityCashFlow: liab, OpeningCash: cash},
		Target:  assets.RunOff{},
	})
	if err != nil {
		return fail("scenario %d: %w", sc, err)
	}
	return res, nil
}

// blockLiability is the block's liability net cash flow: its lines' ALL
// aggregates (results, by line name) summed on clones (addAggregate), and
// the net cash flow the statements' asset projection receives
// (financials.LiabilityNetCashFlows).
func blockLiability(block *projection.Block, results map[string]*lineResult) ([]float64, error) {
	if len(block.Lines) == 0 {
		return nil, errors.New("no lines to solve for")
	}
	var company projection.RunResult
	for _, name := range block.Lines {
		lr := results[name]
		if lr == nil || lr.res.Groups[projection.TotalGroup] == nil {
			return nil, fmt.Errorf("line %s has no projected result", name)
		}
		total := lr.res.Groups[projection.TotalGroup]
		if company.Groups == nil {
			company.Groups = map[string]*projection.Aggregate{projection.TotalGroup: projection.NewAggregate(total.Len())}
		}
		addAggregate(company, name, total)
	}
	return financials.LiabilityNetCashFlows(company.Groups[projection.TotalGroup]), nil
}

// blockPVBenefits is each scenario's present value of the blocks' lines'
// benefits net of ceded benefits on the collar's discount path at the
// answer (US3b): each block's lines' results as solved against (its
// results, with the coupled lines' final pass in place of theirs), each
// line's total aggregate valued by projection.Aggregate.PVBenefitsAt on
// its own segment's factors for the scenario
// (assets.Collar.DiscountFactors), summed in the blocks' and their lines'
// order; and gross, the same of the benefits before what is ceded
// (PVGrossBenefitsAt).
func blockPVBenefits(parts []blockPart, col *assets.Collar, res blockSolveResult) (net, gross []float64, err error) {
	net, gross = make([]float64, len(res.Scenarios)), make([]float64, len(res.Scenarios))
	for k := range res.Scenarios {
		for b, p := range parts {
			var r *assets.Result
			switch {
			case res.Segments != nil && b < len(res.Segments) && k < len(res.Segments[b]):
				r = res.Segments[b][k]
			case len(parts) == 1 && k < len(res.Results):
				r = res.Results[k]
			}
			if r == nil {
				return nil, nil, fmt.Errorf("block %s: scenario %d has no projection at the answer", p.block.Name, res.Scenarios[k])
			}
			d, err := col.DiscountFactors(b, k, r)
			if err != nil {
				return nil, nil, fmt.Errorf("block %s: scenario %d: %w", p.block.Name, res.Scenarios[k], err)
			}
			for _, name := range p.block.Lines {
				var lr *lineResult
				if k < len(p.results) {
					lr = p.results[k][name]
				}
				if k < len(res.Coupled) && res.Coupled[k][name] != nil {
					lr = res.Coupled[k][name]
				}
				if lr == nil || lr.res.Groups[projection.TotalGroup] == nil {
					return nil, nil, fmt.Errorf("block %s: line %s has no projected result", p.block.Name, name)
				}
				total := lr.res.Groups[projection.TotalGroup]
				pv, err := total.PVBenefitsAt(d)
				var before float64
				if err == nil {
					before, err = total.PVGrossBenefitsAt(d)
				}
				if err != nil {
					return nil, nil, fmt.Errorf("block %s: scenario %d: line %s: %w", p.block.Name, res.Scenarios[k], name, err)
				}
				net[k] += pv
				gross[k] += before
			}
		}
	}
	return net, gross, nil
}

// segmentConfig is the block's segment's portfolios pooled under the
// block's strategy (selectPool), on scenario sc, and the opening cash the
// solve scales with it: the segment's opening_cash for a standalone block,
// 0 for a pooled one.
func segmentConfig(sh shared, block *projection.Block, sc int) (*assets.Config, float64, error) {
	cfg, seg, e, err := segmentHoldingsEntry(sh, block)
	if err != nil {
		return nil, 0, err
	}
	if e != nil {
		cfg, err = e.forScenario(sc) // calibrated once a run (preparedHoldings)
	} else {
		cfg, err = cfg.ForScenario(sc)
	}
	if err != nil {
		return nil, 0, fmt.Errorf("segment %s: %w", seg.Name, err)
	}
	return cfg, openingCash(block, seg), nil
}

// openingCash is the cash a block's solve starts with: its segment's
// opening_cash for a standalone block, 0 for a pooled one.
func openingCash(block *projection.Block, seg *projection.Segment) float64 {
	if block.Fungibility == projection.FungibilityStandalone {
		return seg.OpeningCash
	}
	return 0
}

// blockSegment is the segment a block's solve reads (segmentHoldings): the
// structure's segment the block names, with at least one portfolio.
func blockSegment(sh shared, block *projection.Block) (*projection.Segment, error) {
	var seg *projection.Segment
	if st := sh.settings.Structure; st != nil {
		for i := range st.Segments {
			if st.Segments[i].Name == block.Segment {
				seg = &st.Segments[i]
			}
		}
	}
	if seg == nil {
		return nil, fmt.Errorf("no segment %q in the structure", block.Segment)
	}
	if !sh.ownAssets.keepsEntity(seg.Entity) {
		return nil, fmt.Errorf("segment %s is not in this valuation", seg.Name)
	}
	if len(seg.Portfolios) == 0 {
		return nil, fmt.Errorf("segment %s has no portfolios", seg.Name)
	}
	return seg, nil
}

// segmentHoldings is the block's segment's portfolios pooled under the block's
// strategy (selectPool), loaded on no scenario, and the segment. A block
// naming no strategy takes the run's (the projection's strategy or
// -strategy, sh.pool), as loadSegments does (OT2d); a stress naming one
// comes before the run's (stressPool.over).
func segmentHoldings(sh shared, block *projection.Block) (*assets.Config, *projection.Segment, error) {
	cfg, seg, _, err := segmentHoldingsEntry(sh, block)
	return cfg, seg, err
}

// segmentHoldingsEntry is segmentHoldings, loaded once a run
// (preparedHoldings): with the run's entry, nil without a cache.
func segmentHoldingsEntry(sh shared, block *projection.Block) (*assets.Config, *projection.Segment, *preparedEntry, error) {
	seg, err := blockSegment(sh, block)
	if err != nil {
		return nil, nil, nil, err
	}
	strategy := block.Strategy
	if strategy == "" && sh.pool != nil && sh.pool.Strategy != nil {
		strategy = sh.pool.Strategy.Name
	}
	o := Options{Portfolios: strings.Join(seg.Portfolios, ","), Strategy: strategy}
	set := sh.settings
	set.Portfolios = sh.ownAssets.portfoliosIn(set.Portfolios)
	load := func() (*assets.Config, error) {
		spec, _, err := selectPool(o, set)
		if err != nil {
			return nil, fmt.Errorf("segment %s: %w", seg.Name, err)
		}
		if spec == nil {
			return nil, fmt.Errorf("segment %s selects no complete portfolio", seg.Name)
		}
		sh.stressPool.over(spec, block)
		sh.ownAssets.scopePool(spec)
		opts := sh.assetOptions()
		opts.Pool = spec
		cfg, err := assets.LoadPool(*spec, opts)
		if err != nil {
			return nil, fmt.Errorf("segment %s: %w", seg.Name, err)
		}
		sh.inputs.noteAbsent(poolAbsent(cfg)...)
		return selectSegmentHoldings(cfg, *seg, seg.Portfolios)
	}
	var e *preparedEntry
	if key, ok := holdingsKey(sh, set, o, block, seg); ok {
		e = sh.prepared.entry(key)
	}
	if e == nil {
		cfg, err := load()
		return cfg, seg, nil, err
	}
	cfg, err := e.load(load)
	if err != nil {
		return nil, nil, nil, err
	}
	return cfg, seg, e, nil
}

// stressPool is a stress's asset pool (sensitivityRun.pool) as a block
// solve's segment takes it (VB01_12a): each portfolio's layers (the
// stress's portfolios: and all_portfolios: files) and, when the stress
// names a strategy, that strategy for a block that names none (a block's
// own strategy wins, as in a sensitivity run's segments, loadSegments).
type stressPool struct {
	spec     *assets.PoolSpec
	strategy bool // the stress names a strategy
}

// over lays the stress's pool over a segment's spec; nothing for nil.
func (sp *stressPool) over(spec *assets.PoolSpec, block *projection.Block) {
	if sp == nil {
		return
	}
	spec.Portfolios = slices.Clone(spec.Portfolios)
	for i := range spec.Portfolios {
		p := &spec.Portfolios[i]
		for _, q := range sp.spec.Portfolios {
			if q.Name == p.Name {
				p.Layers = slices.Clone(q.Layers)
			}
		}
	}
	if sp.strategy && block.Strategy == "" {
		spec.Strategy = sp.spec.Strategy
	}
}

// blockSolve is what a block's set solve asks for (VB01_3b): the interest
// rate scenarios of the set, the target (the plan's solve: with its args)
// and the regime's asset overlay (nil for none). A nil Target solves no
// starting assets: the segment is projected as held (scale 1) and only the
// coupled lines' earned path is settled on it (VB01_12a: a stress on a
// plan's run step without solve:).
type blockSolve struct {
	Recovery       EarnedRecovery
	HoldingsFilter *assets.HoldingsFilter
	Scenarios      []int
	Target         assets.SetTarget
	Overlay        *assets.Overlay
}

// blockSolveResult is a block's set solve: the asset solve at the answer,
// the scenario numbers it was over, and the coupled path: the passes taken
// (asset solves), how many times the coupled lines were re-projected on a
// moved earned path, and the largest move in the last pass with its
// month. EarnedSettled is false when the path still moved after
// maxEarnedPasses; the result is then flagged not settled.
type blockSolveResult struct {
	Recovery *EarnedRecoveryReadback
	assets.SetResult
	Scenarios     []int
	Passes        int
	Reprojected   int
	EarnedSettled bool
	Move          float64
	Month         int
	// Held is set when no starting assets were solved (blockSolve.Target
	// nil): the segment as held.
	Held bool
	// Told is the tolerance a run-off or sufficiency target was told
	// (PF3), 0 when it was told none (the solve's own half a cent): the
	// read-back names a told one.
	Told float64
	// OverlayNotes are the warnings applying the overlay added to the
	// segment's config (the first scenario's): what the overlay set aside
	// (EB2b §1, "N holdings carry their own default rate…").
	OverlayNotes []string
	// Coupled are the coupled lines' results of the pass the solve ended
	// on, by scenario (in Scenarios' order) then line: the values the
	// block's assets were solved against. Nil without coupled lines.
	Coupled []map[string]*lineResult
	// CoupledKeys are, as Coupled, each value's entry in the LCF store on
	// disk, "" for one not on disk (no disk store, or not stored).
	CoupledKeys []map[string]store.Hash
	// Stored are the LCF store's entries the coupled lines' passes read or
	// wrote on disk, in the order first used (projectCoupled): what a
	// re-run of the solve reads again, which a close names so retention
	// keeps them while the close is kept and sweeps them after (EB3 §2.4).
	Stored []store.Hash
}

// toldTolerance is the tolerance a run-off or sufficiency target was told,
// 0 for none or another target.
func toldTolerance(t assets.SetTarget) float64 {
	switch x := t.(type) {
	case assets.RunOffSet:
		return x.Tolerance
	case assets.Sufficiency:
		return x.Tolerance
	}
	return 0
}

// ReadBack is the node's read-back line (VB01_4a writes it): "Solve: on ·
// n iterations · binding scenario k · coupled lines re-projected m times",
// then " · tolerance t" when the target was told one (PF3): the tolerance
// the solve stopped at, as it ran (SolveResult.Tolerance).
func (r blockSolveResult) ReadBack() string {
	k := 0
	if i := r.Binding.Scenario; i >= 0 && i < len(r.Scenarios) {
		k = r.Scenarios[i]
	}
	if r.Held {
		return fmt.Sprintf("Solve: earned path only (assets as held) · %d passes · coupled lines re-projected %d times", r.Passes, r.Reprojected)
	}
	line := fmt.Sprintf("Solve: on · %d iterations · binding scenario %d · coupled lines re-projected %d times", r.Iterations, k, r.Reprojected)
	if r.Told > 0 {
		line += " · tolerance " + strconv.FormatFloat(r.Tolerance, 'g', -1, 64)
	}
	return line
}

// solveBlock solves block's starting assets on a scenario set (bs) against
// its lines' liabilities: results[i] are the lines' results in scenario
// bs.Scenarios[i] (the values the LCF store holds), never re-projected,
// except the coupled lines (lines whose crediting reads the earned rate,
// readsPool), which the solve projects itself:
//
//  1. The coupled lines are projected on the segment's starting guess
//     (earnedGuess, the run's rule on the segment's portfolio), and the
//     assets solved with every line's liabilities.
//  2. From the answer, each scenario's earned path is the segment's
//     projection's (earnedPathOf: earnedPath's rule on the segment's result
//     rather than the company pool's).
//  3. When the path moved by more than earnedTolerance (largestMove, net
//     and gross) from the one the coupled lines were projected on, they
//     are projected again on the new path and the assets solved again;
//     else the solve stops. After maxEarnedPasses solves the result is
//     flagged not settled with the move and its month, as
//     earned_rate_solve.csv flags a run.
//
// Each coupled projection goes through the run's LCF store under a key
// that holds the earned path (net then gross), so the store keeps every
// path's result and a second identical solve projects nothing. Without a
// store the coupled lines are projected each pass. The overlay is applied
// to each scenario's segment config once, before the first solve.
func solveBlock(ctx context.Context, o Options, sh shared, block *projection.Block, bs blockSolve, results []map[string]*lineResult, coupled []*preparedLine) (result blockSolveResult, err error) {
	return solveBlocks(ctx, o, sh, []blockPart{{block: block, filter: bs.HoldingsFilter, results: results, coupled: coupled}}, bs)
}

// blockPart is one block of a solve across several blocks (US3a, VM-20
// 5.B.2): the block, its holdings filter, its lines' results by scenario
// and its coupled lines.
type blockPart struct {
	block           *projection.Block
	filter          *assets.HoldingsFilter
	results         []map[string]*lineResult
	coupled         []*preparedLine
	coupledRefusals map[string]LineRun
	// share scales the block's segment holdings and opening cash before
	// the solve when split (SolveBlocks' shares): a share of 0 starts the
	// block from no assets; not split, the segment is whole.
	share float64
	split bool
}

// solveBlocks is solveBlock over one or more blocks under one scale: each
// block's segment config on each scenario (its own holdings filter, the
// one overlay), each block's coupled lines projected on its own earned
// path, and the asset solve across the blocks (assets.SolveSegments; one
// block, assets.SolveSet). Across several blocks the target is required
// (no held projection) and Coupled holds every block's coupled lines.
func solveBlocks(ctx context.Context, o Options, sh shared, parts []blockPart, bs blockSolve) (result blockSolveResult, err error) {
	names := make([]string, len(parts))
	for b, p := range parts {
		names[b] = p.block.Name
	}
	fail := func(format string, args ...any) (blockSolveResult, error) {
		return blockSolveResult{}, fmt.Errorf("block %s: "+format, append([]any{strings.Join(names, ", ")}, args...)...)
	}
	maxPasses := maxEarnedPasses
	switch bs.Recovery {
	case EarnedRecoveryNone:
	case EarnedRecoveryMidpointAfterLimit:
		maxPasses = maxRecoveredEarnedPasses
	default:
		return fail("invalid earned recovery %d", bs.Recovery)
	}
	if len(bs.Scenarios) == 0 {
		return fail("a solve needs scenarios")
	}
	if len(parts) > 1 && bs.Target == nil {
		return fail("a solve across several blocks needs a target")
	}
	anyCoupled := false
	for _, p := range parts {
		if len(p.results) != len(bs.Scenarios) {
			return fail("%d scenarios with results for %d", len(bs.Scenarios), len(p.results))
		}
		for _, pl := range p.coupled {
			if !slices.Contains(p.block.Lines, pl.line.Name) {
				return fail("coupled line %s is not in the block", pl.line.Name)
			}
		}
		anyCoupled = anyCoupled || len(p.coupled) > 0
	}
	if col, ok := bs.Target.(*assets.Collar); ok && anyCoupled && !col.KeepResults {
		// The coupled lines' earned paths read each scenario's projection
		// at the answer: keep them (a copy: the caller's collar is not
		// written).
		keep := *col
		keep.KeepResults = true
		bs.Target = &keep
	}
	months := sh.settings.RunConfig().HorizonMonths
	cfgs := make([][]*assets.Config, len(parts))
	var overlayNotes []string // the first scenario's, block by block
	cash := make([][]float64, len(parts))
	for b, p := range parts {
		cfgs[b] = make([]*assets.Config, len(bs.Scenarios))
		cash[b] = make([]float64, len(bs.Scenarios))
		for i, sc := range bs.Scenarios {
			cfg, c, err := segmentConfig(sh, p.block, sc)
			if err != nil {
				return fail("%w", BlockRunError{Block: p.block.Name, Err: err})
			}
			if p.filter != nil {
				cfg, _, err = cfg.FilterHoldings(p.filter)
				if err != nil {
					return fail("%w", BlockRunError{Block: p.block.Name, Err: err})
				}
			}
			if p.split && p.share != 1 {
				cfg, c = cfg.Scale(p.share), c*p.share
			}
			if bs.Overlay != nil {
				before := len(cfg.Warnings)
				if cfg, err = bs.Overlay.Apply(cfg); err != nil {
					return fail("%w", BlockRunError{Block: p.block.Name, Err: err})
				}
				if i == 0 {
					// What applying the overlay set aside; a later block's
					// lines the earlier ones did not say. The rules' own
					// information lines (Config.Notes, VM-20's) are the
					// result's Notes, not these.
					notes := cfg.Notes()
					for _, w := range cfg.Warnings[before:] {
						if !slices.Contains(notes, w) && (b == 0 || !slices.Contains(overlayNotes, w)) {
							overlayNotes = append(overlayNotes, w)
						}
					}
				}
			}
			cfgs[b][i], cash[b][i] = cfg, c
		}
	}
	// The path each scenario's coupled lines are projected on, by block.
	net, gross := make([][][]float64, len(parts)), make([][][]float64, len(parts))
	for b := range parts {
		net[b], gross[b] = make([][]float64, len(cfgs[b])), make([][]float64, len(cfgs[b]))
		for i, cfg := range cfgs[b] {
			net[b][i] = earnedGuess(cfg, months)
			gross[b][i] = net[b][i]
		}
	}
	out := blockSolveResult{Scenarios: bs.Scenarios, Held: bs.Target == nil, Told: toldTolerance(bs.Target), OverlayNotes: overlayNotes}
	stored := map[store.Hash]bool{}
	lines := make([][]map[string]*lineResult, len(parts))
	keys := make([][]map[string]store.Hash, len(parts)) // the coupled values' entries on disk, as lines
	project := func() error {
		for b, p := range parts {
			lines[b] = make([]map[string]*lineResult, len(p.results))
			keys[b] = make([]map[string]store.Hash, len(p.results))
			for i, sc := range bs.Scenarios {
				keys[b][i] = map[string]store.Hash{}
				lines[b][i] = maps.Clone(p.results[i])
				if lines[b][i] == nil { // a block of coupled lines only
					lines[b][i] = map[string]*lineResult{}
				}
				for _, pl := range p.coupled {
					lineOptions := o
					if scoped, ok := p.coupledRefusals[pl.line.Name]; ok {
						lineOptions.RecordFilter, lineOptions.RecordFilterHash = scoped.Filter, scoped.FilterHash
					}
					lr, h, err := pl.projectCoupled(ctx, lineOptions, sh, sc, net[b][i], gross[b][i])
					if err != nil {
						return fmt.Errorf("scenario %d: %w", sc, BlockRunError{Block: p.block.Name, Err: err})
					}
					if h != "" && !stored[h] {
						stored[h] = true
						out.Stored = append(out.Stored, h)
					}
					lines[b][i][pl.line.Name] = lr
					keys[b][i][pl.line.Name] = h
				}
			}
		}
		return nil
	}
	if err := project(); err != nil {
		return fail("%w", err)
	}
	defer func() { // the asset rules' notes (VM-20's), each once, on every answer
		if err == nil {
			var all []*assets.Config
			for _, c := range cfgs {
				all = append(all, c...)
			}
			result.Notes = assets.ConfigNotes(all)
		}
	}()
	// start is each scenario's answer from the previous pass, which a
	// run-off solve under a tolerance above a cent keeps while it still
	// meets the target (assets.RunOffSet.Start), so the earned path is not
	// moved by the answer changing within the tolerance from pass to pass.
	var start []float64
	for {
		segs := make([]assets.Segment, len(parts))
		for b, p := range parts {
			opts := make([]assets.Options, len(cfgs[b]))
			for i := range cfgs[b] {
				liab, err := blockLiability(p.block, lines[b][i])
				if err != nil {
					return fail("%w", BlockRunError{Block: p.block.Name, Err: err})
				}
				opts[i] = assets.Options{ValuationDate: sh.settings.ValuationDate, Months: len(liab), LiabilityCashFlow: liab, OpeningCash: cash[b][i]}
			}
			segs[b] = assets.Segment{Configs: cfgs[b], Options: opts}
		}
		var res assets.SetResult
		var err error
		// The run's worker count bounds the scenarios solved at once (PF2);
		// canceling the run stops the solve at its next trial.
		run := assets.SolveRun{Context: ctx, Workers: o.Workers}
		switch {
		case bs.Target == nil:
			res, err = projectHeld(segs[0].Configs, segs[0].Options)
		case len(segs) == 1:
			target := bs.Target
			if t, ok := target.(assets.RunOffSet); ok && start != nil {
				t.Start = start
				target = t
			}
			res, err = run.SolveSet(segs[0].Configs, segs[0].Options, target)
		default:
			res, err = run.SolveSegments(segs, bs.Target)
		}
		if err != nil {
			return fail("%w", err)
		}
		out.Passes++
		if _, ok := bs.Target.(assets.RunOffSet); ok && anyCoupled && len(segs) == 1 && len(res.Results) == len(bs.Scenarios) {
			start = make([]float64, len(res.Results))
			for i, r := range res.Results {
				if r != nil {
					start[i] = r.SolvedScale()
				}
			}
		}
		if anyCoupled {
			out.Coupled = make([]map[string]*lineResult, len(bs.Scenarios))
			out.CoupledKeys = make([]map[string]store.Hash, len(bs.Scenarios))
			for i := range bs.Scenarios {
				out.Coupled[i] = map[string]*lineResult{}
				out.CoupledKeys[i] = map[string]store.Hash{}
				for b, p := range parts {
					for _, pl := range p.coupled {
						out.Coupled[i][pl.line.Name] = lines[b][i][pl.line.Name]
						out.CoupledKeys[i][pl.line.Name] = keys[b][i][pl.line.Name]
					}
				}
			}
		}
		iterations := out.Iterations + res.Iterations
		out.SetResult = res
		out.Iterations = iterations
		if !anyCoupled {
			out.EarnedSettled = true
			out.Recovery = earnedRecoveryReadback(bs.Recovery, out.Passes, false, 0, 0)
			return out, nil
		}
		segResults := func(b int) []*assets.Result {
			if len(parts) == 1 {
				return res.Results
			}
			if b < len(res.Segments) {
				return res.Segments[b]
			}
			return nil
		}
		complete := res.Settled
		for b := range parts {
			complete = complete && len(segResults(b)) == len(cfgs[b])
		}
		if !complete {
			out.Recovery = earnedRecoveryReadback(bs.Recovery, out.Passes, false, 0, 0)
			return out, nil // the asset solve's own reason: no earned path to read
		}
		move, month := 0.0, 0
		nextNet, nextGross := make([][][]float64, len(parts)), make([][][]float64, len(parts))
		for b := range parts {
			nextNet[b], nextGross[b] = make([][]float64, len(cfgs[b])), make([][]float64, len(cfgs[b]))
			for i, r := range segResults(b) {
				if r == nil || r.Len() < months-1 {
					return fail("scenario %d: the segment's projection is shorter than the horizon", bs.Scenarios[i])
				}
				nextNet[b][i], nextGross[b][i] = earnedPathOf(r, cfgs[b][i].BookYield(), months)
				for _, pp := range [][2][]float64{{net[b][i], nextNet[b][i]}, {gross[b][i], nextGross[b][i]}} {
					if m, mo := largestMove(pp[0], pp[1]); m > move {
						move, month = m, mo
					}
				}
			}
		}
		out.Move, out.Month = move, month
		if move <= earnedTolerance {
			out.EarnedSettled = true
			out.Recovery = earnedRecoveryReadback(bs.Recovery, out.Passes, true, move, month)
			return out, nil
		}
		if out.Passes == maxPasses {
			out.Settled = false
			out.Reason = fmt.Sprintf("the earned rate did not settle in %d passes; largest move %.4f%% a year (month %d); results are the last pass's", out.Passes, 100*move, month)
			out.Recovery = earnedRecoveryReadback(bs.Recovery, out.Passes, true, move, month)
			return out, nil
		}
		for b := range parts {
			if bs.Recovery == EarnedRecoveryMidpointAfterLimit && out.Passes >= maxEarnedPasses {
				net[b], gross[b] = midpointEarnedPaths(net[b], nextNet[b]), midpointEarnedPaths(gross[b], nextGross[b])
			} else {
				net[b], gross[b] = nextNet[b], nextGross[b]
			}
		}
		if err := project(); err != nil {
			return fail("%w", err)
		}
		out.Reprojected++
	}
}

// projectHeld projects each scenario's segment as held (scale 1, as a
// solve projects: unscaled, with market values) against its own liability
// stream: the result of a block "solve" that solves no starting assets,
// settled by construction; Result is the first scenario's.
func projectHeld(cfgs []*assets.Config, opts []assets.Options) (assets.SetResult, error) {
	rs := make([]*assets.Result, len(cfgs))
	for k, c := range cfgs {
		o := opts[k]
		o.Unscaled, o.MarketValues = true, true
		r, err := assets.Project(c.Scale(1), o)
		if err != nil {
			return assets.SetResult{}, err
		}
		rs[k] = r
	}
	r0 := rs[0]
	out := assets.SetResult{SolveResult: assets.SolveResult{Scale: 1, Settled: true, Result: r0,
		StartMarketValue: r0.OpeningMarketValue + r0.OpeningAccruedInterest + r0.OpeningCash}, Results: rs}
	return out, nil
}

// projectCoupled is the line's result in scenario sc on the earned path
// (net, gross), with no output folder: from the run's LCF store when its
// key (which holds the path) is stored, else projected and stored. The
// line's engine is put back on the scenario and earned path it had before
// (projection.Engine.RunSettings), so the solve leaves no setting behind
// for the line's own run.
func (pl *preparedLine) projectCoupled(ctx context.Context, o Options, sh shared, sc int, net, gross []float64) (_ *lineResult, stored store.Hash, err error) {
	saved := pl.engine.RunSettings()
	defer func() {
		if rerr := pl.engine.RestoreRunSettings(saved); rerr != nil && err == nil {
			err = rerr
		}
	}()
	if sc != pl.engine.Scenario() {
		if err := pl.engine.SetScenario(sc); err != nil {
			return nil, "", err
		}
	}
	o.Log, o.Progress = io.Discard, nil
	var k lcfKey
	s := sh.lcf
	if s != nil {
		overlay, err := lineOverlayHash(sh, pl.line.Name)
		if err != nil {
			return nil, "", err
		}
		if k, err = pl.lcfKey(o, sh, overlay, append(slices.Clone(net), gross...), s.sum); err != nil {
			return nil, "", err
		}
		if lr, _, ok := s.get(k, pl.line.Name); ok {
			pl.adopt(lr)
			if s.disk != nil {
				stored = k.Hash()
			}
			return lr, stored, nil
		}
	}
	if err := pl.engine.SetEarnedPath(net, gross); err != nil {
		return nil, "", err
	}
	lr, err := pl.projectLogged(ctx, o, sh, "", "")
	if err != nil {
		return nil, "", err
	}
	if s != nil {
		if s.put(k, lr, pl.line.Name) {
			stored = k.Hash()
		}
	}
	return lr, stored, nil
}
