package assets

// The asset-side solve (VB01_2e): given a liability net cash flow stream
// (read from the lines' results, never re-projected), a portfolio and its
// strategy on one scenario, find the scale s on the portfolio's starting
// position that a Target asks for. The free variable is the scale (decision
// D10): the holdings (Config.Scale) and the opening cash given in Options
// are multiplied by s together, so the portfolio's mix is kept and only its
// size moves; no cash is derived from liabilities. The required starting
// assets are s × (market value + accrued interest + opening cash).
//
// The first target is RunOff (run-off to zero). VB01_3b adds the collar and
// sufficiency targets and the coupled path.

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/actuarigo/actuarigo/internal/numeric"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Target is what a solve looks for: the scale at which Value is 0.
type Target interface {
	Name() string
	// Value is the quantity whose root is the answer, for a projection of
	// the scaled portfolio.
	Value(r *Result, liab []float64) (float64, error)
	Bracket() numeric.Bracket // the starting bracket for s
}

// SolveInput is a solve's portfolio, projection options and target.
type SolveInput struct {
	// Config is the segment's portfolio, already on the scenario
	// (ForScenario). Solve never changes it.
	Config *Config
	// Options has LiabilityCashFlow set; OpeningCash is the segment's
	// opening_cash (scaled with the holdings; 0 for a pooled segment).
	// Solve projects with Unscaled and MarketValues on.
	Options Options
	Target  Target
	// Overlay, when set, is the regime's asset overlay (VB01_2h), applied to
	// a copy of Config once, before the first iteration: every target reads
	// the overlaid config (the run-off's refusal of borrowing included).
	Overlay *Overlay
}

// SolveResult is what a solve found. When Settled is false, Reason says why
// in a sentence; Scale and Result are then the best point seen, not an
// answer. A settled liquidity-limited run-off names its binding cash month.
type SolveResult struct {
	Scale, StartMarketValue float64
	Iterations              int
	Settled                 bool
	Reason                  string
	Result                  *Result // the projection at the answer
	// Notes are the information lines the solved configs' asset rules
	// carry (VM-20's, Config.Notes), each once, for the close's
	// information and the run's warnings.
	Notes []string
	// Tolerance is the residual tolerance for a run-off or sufficiency
	// solve, in currency units: the one it was told, else half a cent.
	// It does not change the one-cent run-off cash allowance. Zero for any other target.
	Tolerance float64
}

// The run-off solve's numerical choices (methods, not assumptions: these
// are how closely the root is found, not what is assumed).
const (
	// runOffTolerance is the default tolerance in currency units. It
	// applies to the terminal surplus in a no-borrowing run-off.
	runOffTolerance = 0.005
	// runOffCashAllowance is the maximum monthly cash shortfall accepted
	// for rounding when no borrowing is allowed. It is independent of
	// the terminal asset tolerance.
	runOffCashAllowance = 0.01
	// runOffMaxIter is the most projections the root finder makes after
	// the bracket's two ends; regula falsi with bisection fallback halves
	// the bracket at worst, so 60 steps narrow [0, 2] below 1e-17.
	runOffMaxIter = 60
	// runOffFundingMaxIter lets the one-sided search find adjacent scales
	// when liquidity rather than terminal assets determines the answer.
	runOffFundingMaxIter = 192
	// Precision of the funded-side liquidity search, not an allowance on
	// any cash balance or a replacement for the terminal asset tolerance.
	runOffFundingPrecision = 1e-7
	// Before accepting a liquidity hint with terminal surplus, prove a
	// lower scale fails within this distance in opening asset value.
	runOffFundingAssetPrecision = 0.005
	// runOffGrow and runOffWiden widen the starting bracket [0, 2] by ×2 at
	// most 20 times when its ends do not change sign. ExpandBracket widens
	// about the center, 1, so the widest bracket's Hi is 1 + 2^20 =
	// 1,048,577 (its Lo, negative, is held at 0).
	runOffGrow  = 2.0
	runOffWiden = 20
)

// solveTolerance is a target's tolerance (a target may declare its own:
// VB01_3b).
type solveTolerance interface {
	tolerance() numeric.Tolerance
}

// runOffTolerant is a run-off or sufficiency target: the amount its least
// monthly value must come within of 0 (PF3), which the solve reports on
// SolveResult.Tolerance.
type runOffTolerant interface {
	runOffTol() float64
}

// runOffTol is a run-off solve's tolerance: the one told, else
// runOffTolerance. A tolerance of 0 or less (or not a finite number) is not
// told: the caller decides what such a value means before the solve.
func runOffTol(told float64) float64 {
	if told > 0 && !math.IsInf(told, 1) {
		return told
	}
	return runOffTolerance
}

// configChecker is a target that refuses some portfolios before the first
// projection.
type configChecker interface {
	checkConfig(c *Config) error
}

// explainer says, for a solve that did not settle, where the target binds.
type explainer interface {
	explain(r *Result, liab []float64) string
}

// RunOff is the run-off-to-zero target: the starting assets such that the
// portfolio, projected with the liabilities' cash flows under the
// strategy's reinvestment and shortfall rules, is exhausted exactly at the
// end of the liabilities and funds every flow on the way.
//
// Value is the largest cash shortfall (expressed as negative cash) through
// the last liability cash flow when any month cannot be funded. Otherwise
// it is the last liability month's market value plus accrued interest plus
// cash. This can jump at a liquidity threshold when hold-only assets cannot
// fund an earlier payment. The solve then returns the first funded scale,
// even if it has terminal surplus. Sufficiency without borrowing reuses
// this target.
//
// Shortfalls are met by selling, never by borrowing: a strategy whose
// shortfall rule is borrow, or a cash block with a borrowing_limit_pct, is
// refused, but for a borrowing limit of 0, which is no borrowing (its
// beyond_limit sale rule meets every shortfall).
//
// Liabilities that need no starting assets (the portfolio's value above 0
// in every month at scale 0: net inflows throughout) settle at scale 0
// (VB01_11f), and so does a liability stream that is zero in every month
// (OT2d: nothing to fund, projected once at scale 0).
//
// Tolerance is how close to zero the terminal surplus must come for the
// search to stop before locating the funding boundary, in currency units.
// It does not change the one-cent monthly cash allowance. Zero uses
// half a cent for the terminal tolerance.
type RunOff struct {
	Tolerance float64
	// start, when above 0, is the previous answer RunOffSet.Start hands a
	// scenario's solve (runOffGrid keeps it when it still meets the target).
	start float64
}

// startScaler is a target with a previous answer to try (RunOffSet.Start).
type startScaler interface{ startScale() float64 }

func (r RunOff) startScale() float64 { return r.start }
func (s single) startScale() float64 {
	if st, ok := s.t.(startScaler); ok {
		return st.startScale()
	}
	return 0
}

// Name is the target's name in a plan (solve: run_off).
func (RunOff) Name() string { return "run_off" }

// Bracket is [0, 2]; Solve widens it when its ends do not change sign.
func (RunOff) Bracket() numeric.Bracket { return numeric.Bracket{Lo: 0, Hi: 2} }

// Value is the negative cash shortfall or terminal value (see RunOff).
func (RunOff) Value(r *Result, liab []float64) (float64, error) {
	v, _, err := runOffValue(r, liab)
	return v, err
}

func (r RunOff) tolerance() numeric.Tolerance {
	// A cash constraint can make the objective jump instead of crossing
	// zero continuously. Allow enough iterations to resolve that boundary
	// even when it lies near zero within a widened bracket.
	return numeric.Tolerance{AbsF: r.runOffTol(), MaxIter: runOffFundingMaxIter, FromAbove: true}
}

func (r RunOff) runOffTol() float64 { return runOffTol(r.Tolerance) }

// errRunOffBorrows is the run-off target's refusal of a borrowing strategy.
const errRunOffBorrows = "the run-off solve funds shortfalls by selling: set a sale rule in the asset overlay"

// checkConfig refuses a strategy that borrows. Borrowing with a 0% limit
// (shortfall: borrow, cash.borrowing_limit_pct: 0) is no borrowing: every
// shortfall goes to beyond_limit, a sale rule, and is accepted (VB01_11f;
// the overlay's forbid: borrowing reads it the same way).
func (RunOff) checkConfig(c *Config) error {
	noBorrowing := c.Cash.HasBorrowingLimit && c.Cash.BorrowingLimitPct == 0
	switch {
	case noBorrowing:
	case c.Strategy.Shortfall == ShortfallBorrow:
		return fmt.Errorf("%s: the strategy's shortfall is borrow: %s", c.SourceFile, errRunOffBorrows)
	case c.Cash.HasBorrowingLimit:
		return fmt.Errorf("%s: cash.borrowing_limit_pct is set: %s", c.SourceFile, errRunOffBorrows)
	}
	return nil
}

func (RunOff) settlesAtZero() bool { return true }

func (RunOff) explain(r *Result, liab []float64) string {
	v, t, err := runOffValue(r, liab)
	if err != nil {
		return ""
	}
	if !runOffCashFunded(r.Cash[t]) {
		return fmt.Sprintf("cash is short by %.2f at month %d", -r.Cash[t], t+1)
	}
	return fmt.Sprintf("the terminal asset value is %.2f at month %d", v, t+1)
}

// runOffValue returns the largest cash shortfall outside the monthly
// allowance, or the raw terminal asset value if all months are funded.
func runOffValue(r *Result, liab []float64) (float64, int, error) {
	last := lastFlow(liab)
	if last < 0 {
		return 0, -1, errors.New("assets: run-off: the liability cash flow is zero in every month")
	}
	if r.Len() <= last {
		return 0, -1, fmt.Errorf("assets: run-off: a %d-month projection for liabilities to month %d", r.Len(), last+1)
	}
	if at := cashShortfall(r, last); at >= 0 {
		return r.Cash[at], at, nil
	}
	return r.MarketValue[last] + r.AccruedInterest[last] + r.Cash[last], last, nil
}

func runOffCashFunded(cash float64) bool { return cash >= -runOffCashAllowance }

// cashShortfall is the lowest unfunded cash month's index, or -1 if funded.
func cashShortfall(r *Result, last int) int {
	at := -1
	for t := 0; t <= last; t++ {
		if cash := r.Cash[t]; !runOffCashFunded(cash) && (at < 0 || cash < r.Cash[at]) {
			at = t
		}
	}
	return at
}

// lastFlow is the index of the last non-zero entry of liab, −1 for none.
func lastFlow(liab []float64) int {
	for t := len(liab) - 1; t >= 0; t-- {
		if liab[t] != 0 {
			return t
		}
	}
	return -1
}

// Solve finds the scale on the portfolio's starting position at which the
// target's value is 0: the one-scenario case of SolveSet. With an Overlay,
// the solve projects a copy of the config with the overlay applied (once,
// before the first iteration), and the target's checks read that copy.
func Solve(in SolveInput) (SolveResult, error) {
	if in.Config == nil || in.Target == nil {
		return SolveResult{}, errors.New("assets: a solve needs a portfolio and a target")
	}
	cfg := in.Config
	if in.Overlay != nil {
		c, err := in.Overlay.Apply(cfg)
		if err != nil {
			return SolveResult{}, err
		}
		cfg = c
	}
	res, err := SolveSet([]*Config{cfg}, []Options{in.Options}, single{in.Target})
	return res.SolveResult, err
}

// SolveSet finds the one scale on the starting positions of a scenario set
// (cfgs[k] projected with opts[k], each with its own liability stream) at
// which the target's value is 0. Each iteration scales a copy of every
// config by the same s and projects each scenario with its own liability
// stream (the liabilities are never re-projected), serially. A projection
// error stops the solve with that error; a set in which no scale meets the
// target is Settled false with the reason, never a silent zero. A target
// that is per-scenario solves then a statistic (RunOffSet, Sufficiency) is
// solved so, not as one root, its scenarios side by side (SolveRun: here
// on all the machine's cores, never canceled). It is SolveSegments with
// one segment.
func SolveSet(cfgs []*Config, opts []Options, t SetTarget) (SetResult, error) {
	return SolveRun{}.SolveSet(cfgs, opts, t)
}

// SolveRun is how a solve runs inside a run (PF2): what stops it and how
// many of a per-scenario target's scenarios (RunOffSet, Sufficiency) are
// solved at once. Each scenario's solve is the same whatever the bound:
// the same trials in the same order to the same answer, its result in its
// own place, so the set's result does not depend on it.
type SolveRun struct {
	// Context, when canceled, stops the solve at its next trial with the
	// context's error. Nil is never canceled.
	Context context.Context
	// Workers is the most scenarios solved at once: the run's worker
	// count, 0 for all the machine's cores; never more than the set has.
	Workers int
}

// SolveSet is SolveSet run so.
func (sr SolveRun) SolveSet(cfgs []*Config, opts []Options, t SetTarget) (SetResult, error) {
	return solveSet(solveCtl{run: sr}, cfgs, opts, t)
}

// SolveSegments is SolveSegments run so.
func (sr SolveRun) SolveSegments(segs []Segment, t SetTarget) (SetResult, error) {
	res, err := solveSegments(solveCtl{run: sr}, segs, t)
	if err == nil {
		var all []*Config
		for _, sg := range segs {
			all = append(all, sg.Configs...)
		}
		res.Notes = ConfigNotes(all)
	}
	return res, err
}

// solveSet is SolveSet under ctl.
func solveSet(ctl solveCtl, cfgs []*Config, opts []Options, t SetTarget) (SetResult, error) {
	res, err := solveSegments(ctl, []Segment{{Configs: cfgs, Options: opts}}, t)
	if err == nil {
		res.Notes = ConfigNotes(cfgs)
	}
	return res, err
}

// solveCtl is what a solve checks before each projection: the run's
// context, and in one scenario of a per-scenario set, whether a lower
// scenario of the set has failed (stop), which makes this one's result
// unread.
type solveCtl struct {
	run  SolveRun
	stop func() bool
}

// errSetStopped is a scenario's solve stopped because a lower scenario of
// its set failed: the set reports that scenario's error, never this.
var errSetStopped = errors.New("assets: stopped: a lower-numbered scenario of the set failed")

// err is why the solve must not go on, nil when it may.
func (c solveCtl) err() error {
	if ctx := c.run.Context; ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if c.stop != nil && c.stop() {
		return errSetStopped
	}
	return nil
}

// workers is how many of n scenarios are solved at once.
func (c solveCtl) workers(n int) int {
	w := c.run.Workers
	if w <= 0 {
		w = runtime.NumCPU()
	}
	return max(1, min(w, n))
}

// Segment is one block's scenario set in a solve across several blocks
// (US3a; VM-20 5.B.2, VM-22 3.F.5): its configs and projection options by
// scenario, every segment over the same scenarios in the same order.
type Segment struct {
	Configs []*Config
	Options []Options
}

// SolveSegments finds the one scale on the starting positions of several
// segments' scenario sets at which the target's value is 0: each iteration
// scales every segment's configs by the same s and projects each segment's
// scenarios with their own liability streams, serially, segment by
// segment. One segment is SolveSet. With more than one, the target must
// take several segments (segmentsTarget: the collar); any other is an
// error. SetResult.Segments holds each segment's projections at the
// answer.
func SolveSegments(segs []Segment, t SetTarget) (SetResult, error) {
	return SolveRun{}.SolveSegments(segs, t)
}

// segmentsTarget is a set target that takes several segments' scenario
// sets under one scale (the collar, VM-20 5.B.2): rs[b][k] is segment b's
// projection in scenario k. Its methods are the SetTarget's and the
// optional hooks' (setPreparer, setExplainer, settleChecker, reserver,
// and the starting value) over the segments.
type segmentsTarget interface {
	prepareSegments(segs []Segment) error
	valueSegments(rs [][]*Result) (float64, error)
	explainSegments(rs [][]*Result) Binding
	reserveSegments(rs [][]*Result) (float64, error)
	checkSettledSegments(rs [][]*Result) string
	explainReasonSegments(rs [][]*Result) string
	// startSegments are the starting assets of the segments together, on
	// the target's value basis.
	startSegments(rs [][]*Result) float64
}

// solveSegments is SolveSegments without the configs' notes. A run-off or
// sufficiency solve's result carries the tolerance it was solved to.
func solveSegments(ctl solveCtl, segs []Segment, t SetTarget) (SetResult, error) {
	res, err := searchSegments(ctl, segs, t)
	if rt, ok := t.(runOffTolerant); ok && err == nil {
		res.Tolerance = rt.runOffTol()
	}
	return res, err
}

// searchSegments is solveSegments' search.
func searchSegments(ctl solveCtl, segs []Segment, t SetTarget) (SetResult, error) {
	if len(segs) == 0 || t == nil {
		return SetResult{}, errors.New("assets: a solve needs a portfolio and a target")
	}
	multi := len(segs) > 1
	var st segmentsTarget
	if multi {
		var ok bool
		if st, ok = t.(segmentsTarget); !ok {
			return SetResult{}, fmt.Errorf("assets: %s: a solve across several blocks takes the collar target only", t.Name())
		}
	}
	liabs := make([][][]float64, len(segs))
	anyFlow := false
	for b, sg := range segs {
		cfgs, opts := sg.Configs, sg.Options
		if len(cfgs) == 0 {
			return SetResult{}, errors.New("assets: a solve needs a portfolio and a target")
		}
		if len(opts) != len(cfgs) {
			return SetResult{}, fmt.Errorf("assets: a solve of %d scenarios with %d projection options", len(cfgs), len(opts))
		}
		if multi && len(cfgs) != len(segs[0].Configs) {
			return SetResult{}, fmt.Errorf("assets: a solve across several blocks: block %d has %d scenarios, block 1 has %d", b+1, len(cfgs), len(segs[0].Configs))
		}
		liabs[b] = make([][]float64, len(cfgs))
		for k, c := range cfgs {
			if c == nil {
				return SetResult{}, errors.New("assets: a solve needs a portfolio and a target")
			}
			if multi && b > 0 && opts[k].Months != segs[0].Options[k].Months {
				return SetResult{}, errors.New("assets: all segments in a solve must project the same number of months in each scenario")
			}
			liabs[b][k] = opts[k].LiabilityCashFlow
			if liabs[b][k] == nil {
				return SetResult{}, errors.New("assets: a solve needs the liability cash flow (Options.LiabilityCashFlow)")
			}
			if opts[k].Strategy != nil || opts[k].GainsTreatment != nil {
				// Either holds state across months, so each projection would need
				// its own: the solve reads the config's strategy.
				return SetResult{}, errors.New("assets: a solve projects with the portfolio's own strategy: Options.Strategy and Options.GainsTreatment must be nil")
			}
			if ch, ok := t.(configChecker); ok {
				if err := ch.checkConfig(c); err != nil {
					return SetResult{}, err
				}
			}
			anyFlow = anyFlow || lastFlow(liabs[b][k]) >= 0
		}
	}
	if multi {
		if err := st.prepareSegments(segs); err != nil {
			return SetResult{}, err
		}
	} else if p, ok := t.(setPreparer); ok {
		if err := p.prepare(segs[0].Configs, segs[0].Options); err != nil {
			return SetResult{}, err
		}
	}
	if e, ok := t.(eachSolver); ok {
		if multi {
			return SetResult{}, fmt.Errorf("assets: %s: a solve across several blocks takes the collar target only", t.Name())
		}
		return e.solveEach(ctl, segs[0].Configs, segs[0].Options)
	}
	// A target that settles at 0 when the liabilities need no starting
	// assets (the run-off solves) settles at 0 on a liability stream that
	// is zero in every month too (OT2d; VB01_11f's question), below.
	z, ok := t.(zeroSettler)
	zeroSettles := ok && z.settlesAtZero() && !multi
	if !anyFlow && !zeroSettles {
		// Nothing to fund: no scale is the answer, and nothing is projected.
		return SetResult{SolveResult: SolveResult{Reason: t.Name() + ": there is no liability cash flow: it is zero in every month"}}, nil
	}
	tol := numeric.Tolerance{AbsF: runOffTolerance, MaxIter: runOffMaxIter}
	if st, ok := t.(solveTolerance); ok {
		tol = st.tolerance()
	}
	bases := make([][]Config, len(segs)) // the one copy each; Scale copies the holdings it scales
	pos := make([][]Options, len(segs))
	for b, sg := range segs {
		bases[b] = make([]Config, len(sg.Configs))
		pos[b] = make([]Options, len(sg.Configs))
		for k := range sg.Configs {
			bases[b][k] = *sg.Configs[k]
			pos[b][k] = sg.Options[k]
			pos[b][k].Unscaled, pos[b][k].MarketValues = true, trialMarketValues(t)
			pos[b][k].runOff = t.Name() == (RunOff{}).Name()
		}
	}
	// project projects every segment's scenarios at scale s. A trial (the
	// search's) keeps no trade records (Options.trial): the target reads
	// the monthly series only. Every projection the solve returns keeps
	// them: the answer and the no-flow case are projected so, and a result
	// made of a trial's projections is projected again at its scale
	// (recorded).
	project := func(s float64, trial bool) ([][]*Result, error) {
		if err := ctl.err(); err != nil {
			return nil, err
		}
		rs := make([][]*Result, len(bases))
		for b := range bases {
			rs[b] = make([]*Result, len(bases[b]))
			for k := range bases[b] {
				o := pos[b][k]
				o.OpeningCash = s * segs[b].Options[k].OpeningCash
				o.trial = trial
				o.MarketValues = o.MarketValues || !trial // a projection that leaves the solve has every month's
				r, err := Project(bases[b][k].Scale(s), o)
				if err != nil {
					return nil, err
				}
				r.trialScale = s
				rs[b][k] = r
			}
		}
		return rs, nil
	}
	if !anyFlow {
		// Nothing to fund: 0 is the answer, projected once at scale 0.
		rs, err := project(0, false)
		if err != nil {
			return SetResult{}, err
		}
		out := SetResult{SolveResult: SolveResult{Settled: true}}
		out.fill(t, rs)
		return out, nil
	}
	value := func(rs [][]*Result) (float64, error) {
		if multi {
			return st.valueSegments(rs)
		}
		v, err := t.Value(rs[0], liabs[0])
		if err == nil && tol.FromAbove && v < 0 && v >= -tol.AbsF &&
			cashShortfall(rs[0][0], lastFlow(liabs[0][0])) < 0 {
			// A signed terminal residual can be inside the terminal
			// tolerance when the monthly cash test has passed. Tell the
			// one-sided search that this funded trial meets the target.
			return 0, nil
		}
		return v, err
	}
	settleCheck := func(rs [][]*Result) string {
		if multi {
			return st.checkSettledSegments(rs)
		}
		if ch, ok := t.(settleChecker); ok {
			return ch.checkSettled(rs[0])
		}
		return ""
	}
	var last [][]*Result
	var projErr error // the projection's own error, kept unwrapped
	// The scale and projections at which the target's value said the solve
	// cannot go on (an unsettledError: the collar's earned-rate base or
	// starting values): the solve ends Settled false with its reason.
	var stopS float64
	var stopRs [][]*Result
	// The value at scale 0, projected once: the widening clamps every
	// negative Lo to 0, so it would otherwise re-project s = 0 each step.
	var zeroR [][]*Result
	var zeroV float64
	// ExpandBracket hands its endpoints to FindRoot. Reuse its last
	// nonzero projection when the root search asks for that same point.
	var edgeR [][]*Result
	var edgeV float64
	// Headroom can guide the search even when it cannot prove the position
	// of the cash threshold by itself (for example, a flat price region).
	var fundingHint *Result
	allowFundingStop := true
	// At a discontinuity, the closest unfunded scale identifies the cash
	// month that determined the first funded scale.
	belowScale, belowMonth := -1.0, -1
	f := func(s float64) (float64, error) {
		s = max(s, 0) // a negative scale is no portfolio: the widening is held at 0
		if s == 0 && zeroR != nil {
			last = zeroR
			return zeroV, nil
		}
		if tol.FromAbove && edgeR != nil && s == edgeR[0][0].trialScale {
			last = edgeR
			return edgeV, nil
		}
		rs, err := project(s, true)
		if err != nil {
			projErr = err
			return 0, err
		}
		last = rs
		v, err := value(rs)
		if err == nil && tol.FromAbove {
			r := rs[0][0]
			month := cashShortfall(r, lastFlow(liabs[0][0]))
			if month >= 0 {
				v = r.Cash[month] + runOffCashAllowance
			}
			if v < 0 && s > belowScale {
				belowScale, belowMonth = s, month
			} else if v > 0 && belowMonth >= 0 && belowMonth < len(r.fundingRoom)-1 {
				// A late inflow can leave material terminal assets even
				// when cash funding binds earlier. Use that month's
				// remaining sale capacity to approach the boundary.
				room := r.fundingRoom[belowMonth]
				if room >= 0 {
					v = min(v, room)
					if room <= runOffFundingPrecision {
						if allowFundingStop {
							fundingHint, v = r, 0
						} else {
							v = 2 * runOffFundingPrecision
						}
					}
				}
			}
			if s != 0 {
				edgeR, edgeV = rs, v
			}
		}
		if err == nil && s == 0 {
			zeroR, zeroV = rs, v
		}
		var ue *unsettledError
		if errors.As(err, &ue) {
			stopS, stopRs = s, rs
		}
		return v, err
	}
	// recorded is a trial's projections rs projected again at the scale
	// the trial projected them at, with their trade records, for a result
	// that leaves the solve; projections that keep them already (nil for
	// none) are returned as they are.
	recorded := func(rs [][]*Result) ([][]*Result, error) {
		if rs == nil || !rs[0][0].trial {
			return rs, nil
		}
		return project(rs[0][0].trialScale, false)
	}
	// unsettled is the unsettled result at scale s with the reason why,
	// from the projections rs (nil for none), recorded.
	unsettled := func(s float64, rs [][]*Result, why string) (SetResult, error) {
		rs, err := recorded(rs)
		if err != nil {
			return SetResult{}, err
		}
		if rs != nil {
			w := ""
			if multi {
				w = st.explainReasonSegments(rs)
			} else if ex, ok := t.(setExplainer); ok {
				w = ex.explainReason(rs[0], liabs[0])
			}
			if w != "" {
				why += "; " + w
			}
		}
		out := SetResult{SolveResult: SolveResult{Scale: s, Reason: t.Name() + ": " + why}}
		if rs != nil {
			out.fill(t, rs)
		}
		return out, nil
	}
	// stopped is the unsettled result when err is a target's unsettledError
	// (ok false when it is not one).
	stopped := func(err error) (out SetResult, ok bool, rerr error) {
		var ue *unsettledError
		if projErr != nil || !errors.As(err, &ue) {
			return SetResult{}, false, nil
		}
		out, rerr = unsettled(stopS, stopRs, ue.reason)
		return out, true, rerr
	}

	if ss, ok := t.(statedStarter); ok {
		if amount, given := ss.stated(); given {
			// One projection from the stated starting assets, no iteration:
			// the scale that makes the segments' starting assets the amount,
			// read from a projection of no months at scale 1.
			a1 := 0.0
			for b := range bases {
				o := pos[b][0]
				o.Months, o.LiabilityCashFlow, o.OpeningCash, o.trial = 0, nil, segs[b].Options[0].OpeningCash, true
				r, err := Project(bases[b][0].Scale(1), o)
				if err != nil {
					return SetResult{}, err
				}
				a1 += ss.startOf(r)
			}
			switch {
			case amount < 0:
				return unsettled(0, nil, fmt.Sprintf("the stated starting assets %.2f are below 0: a negative starting amount is not available in this version", amount))
			case amount > 0 && !(a1 > 0):
				return unsettled(0, nil, fmt.Sprintf("the portfolio holds no starting assets (%.2f) to scale to the stated amount %.2f", a1, amount))
			}
			sc := 0.0
			if amount > 0 {
				sc = amount / a1
			}
			rs, err := project(sc, false)
			if err != nil {
				return SetResult{}, err
			}
			if why := settleCheck(rs); why != "" {
				return unsettled(sc, rs, why)
			}
			out := SetResult{SolveResult: SolveResult{Scale: sc, Settled: true}}
			out.fill(t, rs)
			return out, nil
		}
	}
	var b numeric.Bracket
	search := f
	// onGrid: a told tolerance above a cent is searched on a grid
	// (runOffGrid, below).
	onGrid := tol.FromAbove && tol.AbsF > runOffCashAllowance && !multi
	// fewer is what a search from the portfolio as held adds to a reason it
	// ends unsettled on: why the last scale it read as too few assets was.
	fewer := func() string { return "" }
	if o, ok := t.(oneStarter); ok && o.startsAtOne() {
		// From the portfolio as held: scale 1 first, then doubling while the
		// value is below 0 or halving while it is above, to a bracket about
		// the answer. A scale whose assets run out (an unsettledError marked
		// low) counts as below 0 and is never where the solve stops.
		type seenAt struct {
			v   float64
			low bool
		}
		seen := map[float64]seenAt{} // each scale is projected once
		unit, top := 1.0, math.NaN() // the starting assets at scale 1; the bracket's upper end once found
		var lowS float64
		var lowRs [][]*Result
		var lowWhy string
		fewer = func() string {
			if lowWhy == "" {
				return ""
			}
			return fmt.Sprintf("; with fewer starting assets (scale %g): %s", lowS, lowWhy)
		}
		search = func(s float64) (float64, error) {
			p, ok := seen[s]
			if !ok {
				v, err := f(s)
				var ue *unsettledError
				switch {
				case err == nil:
					p = seenAt{v: v}
				case projErr == nil && errors.As(err, &ue) && ue.low:
					p = seenAt{low: true}
					lowS, lowRs, lowWhy = s, stopRs, ue.reason
				default:
					return 0, err
				}
				seen[s] = p
			}
			switch {
			case !p.low:
				return p.v, nil
			case math.IsNaN(top):
				return -1, nil // while bracketing only the sign is read
			}
			// Short of the assets at the bracket's upper end, which are about
			// the reserve: the size the root finder steps by.
			return min((s-top)*unit, -1), nil
		}
		fail := func(err error) (SetResult, error) {
			if projErr != nil {
				return SetResult{}, projErr
			}
			if out, ok, rerr := stopped(err); ok {
				return out, rerr
			}
			return SetResult{}, err
		}
		v1, err := search(1)
		if err != nil {
			return fail(err)
		}
		if a := o.startSegments(last); a > 0 {
			unit = a
		}
		lo, hi := 1.0, 1.0
		switch {
		case v1 < 0:
			found := false
			for range runOffWiden {
				hi *= runOffGrow
				v, err := search(hi)
				if err != nil {
					return fail(err)
				}
				if found = v >= 0; found {
					break
				}
				lo = hi
			}
			if !found {
				if lowWhy != "" && lowS == hi {
					return unsettled(hi, lowRs, lowWhy)
				}
				return unsettled(hi, last, fmt.Sprintf("no scale up to %g meets the target", hi))
			}
		case v1 > 0:
			found := false
			for range runOffWiden {
				lo /= runOffGrow
				v, err := search(lo)
				if err != nil {
					return fail(err)
				}
				if found = v <= 0; found {
					break
				}
				hi = lo
			}
			if !found {
				// Above 0 at every scale down to about a millionth of the
				// portfolio: no portfolio at all says whether any is needed.
				v0, err := search(0)
				if err != nil {
					return fail(err)
				}
				if v0 > 0 {
					return unsettled(0, last, "the liabilities need no starting assets: with none the portfolio's value is above 0 in every month")
				}
				lo = 0
			}
		}
		top = hi
		b = numeric.Bracket{Lo: lo, Hi: hi}
	} else {
		// A run-off searched on the tolerance's grid (runOffGrid) starts near
		// its answer: at the previous answer when the target has one
		// (RunOffSet.Start), else at the portfolio as held (scale 1), and
		// brackets from there, not from [0, 2] about 1 (LIM-EBS-021). The
		// grid's answer is the smallest funded grid point above an unfunded
		// one, so where the search starts does not move it; a cent's search
		// (FindRoot) keeps its bracket.
		warm, warmV := 0.0, 0.0
		if onGrid {
			warm = 1
			if st, ok := t.(startScaler); ok {
				if p := st.startScale(); p > 0 && !math.IsInf(p, 0) {
					warm = p
				}
			}
			var err error
			if warmV, err = f(warm); err != nil {
				if out, ok, rerr := stopped(err); ok {
					return out, rerr
				}
				return SetResult{}, err
			}
		}
		v0, err := f(max(t.Bracket().Lo, 0))
		if err != nil {
			if out, ok, rerr := stopped(err); ok {
				return out, rerr
			}
			return SetResult{}, err
		}
		if v0 > 0 {
			if z, ok := t.(zeroSettler); ok && z.settlesAtZero() {
				// The liabilities need no starting assets: 0 is the answer.
				rs, err := recorded(last)
				if err != nil {
					return SetResult{}, err
				}
				out := SetResult{SolveResult: SolveResult{Settled: true}}
				out.fill(t, rs)
				return out, nil
			}
			return unsettled(0, last, "the liabilities need no starting assets: with none the portfolio's value is above 0 in every month")
		}
		start := t.Bracket()
		if onGrid {
			// From the warm scale: funded, [0, warm]; short, doubling until
			// funded, as far as runOffWiden doublings.
			lo, hi := 0.0, warm
			for k := 0; warmV < 0; k++ {
				if k == runOffWiden {
					rs, perr := project(hi, false)
					if perr != nil {
						return SetResult{}, perr
					}
					return unsettled(hi, rs, fmt.Sprintf("no scale up to %g meets the target", hi))
				}
				lo, hi = hi, hi*runOffGrow
				if warmV, err = f(hi); err != nil {
					if projErr != nil {
						return SetResult{}, projErr
					}
					if out, ok, rerr := stopped(err); ok {
						return out, rerr
					}
					return SetResult{}, err
				}
			}
			b = numeric.Bracket{Lo: lo, Hi: hi}
		} else if b, err = numeric.ExpandBracket(f, start, runOffGrow, runOffWiden); err != nil {
			if projErr != nil {
				return SetResult{}, projErr
			}
			if out, ok, rerr := stopped(err); ok {
				return out, rerr
			}
			// The widest bracket ExpandBracket tried (it widens about the center).
			hi := (start.Lo+start.Hi)/2 + (start.Hi-start.Lo)*math.Pow(runOffGrow, runOffWiden)/2
			rs, perr := project(hi, false)
			if perr != nil {
				return SetResult{}, perr
			}
			return unsettled(hi, rs, fmt.Sprintf("no scale up to %g meets the target", hi))
		}
	}
	b.Lo = max(b.Lo, 0)
	searchTol := tol
	if tol.FromAbove {
		searchTol.AbsF = min(tol.AbsF, runOffFundingPrecision)
	}
	var root numeric.RootResult
	var err error
	// gridIn is the grid search (runOffGrid) of the bracket b from the
	// previous answer start (0 for none).
	gridIn := func(b numeric.Bracket, start float64) (numeric.RootResult, error) {
		return runOffGrid(runOffGridIn{
			bracket: b, tol: tol.AbsF, last: lastFlow(liabs[0][0]), start: start,
			seeded: edgeR != nil && edgeR[0][0].trialScale == b.Hi,
			perScale: func() (float64, error) {
				o := pos[0][0]
				o.Months, o.LiabilityCashFlow, o.OpeningCash, o.trial = 0, nil, segs[0].Options[0].OpeningCash, true
				r, err := Project(bases[0][0].Scale(1), o)
				if err != nil {
					projErr = err
					return 0, err
				}
				return startValue(r), nil
			},
			probe: func(s float64) (runOffProbe, error) {
				rs := edgeR // the warm scale's projection, when the grid asks for it again
				if rs == nil || rs[0][0].trialScale != s {
					var err error
					if rs, err = project(s, true); err != nil {
						projErr = err
						return runOffProbe{}, err
					}
				}
				last = rs
				v, err := value(rs)
				if err != nil {
					var ue *unsettledError
					if errors.As(err, &ue) {
						stopS, stopRs = s, rs
					}
					return runOffProbe{}, err
				}
				m := cashShortfall(rs[0][0], lastFlow(liabs[0][0]))
				if m >= 0 && s > belowScale {
					belowScale, belowMonth = s, m
				}
				return runOffProbe{funded: m < 0, value: v, month: m}, nil
			},
			fallback: func() (numeric.RootResult, error) { return numeric.FindRoot(search, b, searchTol) },
		})
	}
	if onGrid {
		// A told tolerance above a cent locates the required assets that
		// closely, on a grid (runOffGrid); fundingHint is the headroom
		// search's, which the grid does not use. A cent (what a tolerance
		// of 0 or less means) is solved to the cent as before.
		fundingHint = nil
		start := 0.0
		if st, ok := t.(startScaler); ok {
			start = st.startScale()
		}
		root, err = gridIn(b, start)
	} else {
		root, err = numeric.FindRoot(search, b, searchTol)
	}
	if err == nil && root.Settled && fundingHint != nil && fundingHint.trialScale == root.X && belowScale < root.X {
		check := math.Nextafter(root.X, belowScale)
		if opening := startValue(fundingHint); opening > 0 {
			check = min(check, root.X*(1-runOffFundingAssetPrecision/opening))
		}
		if check > belowScale {
			// A cash headroom close to zero is a useful hint, but could
			// stay near zero across a wide range. Confirm the scale just
			// below the proposed answer is infeasible. If it also funds
			// the payments, continue from that smaller upper bound.
			var v float64
			v, err = f(check)
			root.Iterations++
			if err == nil && v >= 0 {
				allowFundingStop = false
				fundingHint = nil
				edgeR = nil // the cached objective used the shortcut
				iterations := root.Iterations
				root, err = numeric.FindRoot(search, numeric.Bracket{Lo: belowScale, Hi: check}, searchTol)
				root.Iterations += iterations
			}
		}
	}
	// atRoot is the answer's recorded projection when the island search
	// made it (nil otherwise): the result reuses it.
	var atRoot [][]*Result
	if err == nil && root.Settled && tol.FromAbove && !multi && len(bases[0]) == 1 && bases[0][0].Strategy.MinTrade > 0 {
		// A minimum trade can leave an island of funded scales below the
		// answer: just under a breakpoint, a purchase is skipped and its cash
		// pays later flows that the purchase would have paid only after a
		// costly sale (LIM-EBS-002). Look below each breakpoint of the
		// answer's purchases down to half the answer (owner, 2026-12-08), and
		// from a funded one search down again; repeat from the new answer.
		for range runOffWiden {
			x := root.X
			rx, perr := project(x, false)
			if perr != nil {
				return SetResult{}, perr
			}
			atRoot = rx
			lower, n, ierr := minTradeIsland(x, rx[0][0], bases[0][0].Strategy.MinTrade, project, func(s float64) (bool, error) {
				v, err := f(s)
				return v >= 0, err
			})
			root.Iterations += n
			if ierr != nil || lower <= 0 {
				err = ierr
				break
			}
			// The island's lowest funded scale: 0 is not funded (the search
			// would have settled there).
			keepScale, keepMonth := belowScale, belowMonth
			allowFundingStop, fundingHint, edgeR = false, nil, nil
			belowScale, belowMonth = -1, -1
			if _, err = f(lower); err != nil {
				break
			}
			var r numeric.RootResult
			if onGrid {
				r, err = gridIn(numeric.Bracket{Lo: 0, Hi: lower}, 0)
			} else {
				r, err = numeric.FindRoot(search, numeric.Bracket{Lo: 0, Hi: lower}, searchTol)
			}
			r.Iterations += root.Iterations
			if err != nil || !r.Settled || r.X >= root.X {
				if err == nil && !r.Settled {
					root = r
				} else {
					belowScale, belowMonth = keepScale, keepMonth
				}
				break
			}
			root = r
		}
	}
	if err != nil {
		if projErr != nil {
			return SetResult{}, projErr
		}
		if out, ok, rerr := stopped(err); ok {
			out.Iterations = root.Iterations
			return out, rerr
		}
		return SetResult{}, err
	}
	rs := atRoot
	if rs == nil || rs[0][0].trialScale != root.X {
		if rs, err = project(root.X, false); err != nil {
			return SetResult{}, err
		}
	}
	if !root.Settled {
		out, err := unsettled(root.X, rs, root.Reason+fewer())
		out.Iterations = root.Iterations
		return out, err
	}
	if why := settleCheck(rs); why != "" {
		out, err := unsettled(root.X, rs, why+fewer())
		out.Iterations = root.Iterations
		return out, err
	}
	out := SetResult{SolveResult: SolveResult{Scale: root.X, Iterations: root.Iterations, Settled: true}}
	if tol.FromAbove {
		v, err := value(rs)
		if err != nil {
			return SetResult{}, err
		}
		if v < 0 || (v > tol.AbsF && belowMonth < 0) {
			out, err := unsettled(root.X, rs, "the funded scale did not meet the terminal tolerance")
			out.Iterations = root.Iterations
			return out, err
		}
		if v > tol.AbsF {
			out.Reason = fmt.Sprintf("cash funding binds at month %d; terminal asset surplus %.2f", belowMonth+1, v)
		}
	}
	out.fill(t, rs)
	return out, nil
}

// islandStep is how far under a minimum-trade breakpoint the island search
// looks, as a share of the scale: a method's precision.
const islandStep = 1e-9

// minTradeIsland looks below the answer x (a scale) for an island of funded
// scales that a minimum trade leaves (LIM-EBS-002). Each purchase of x's
// recorded projection atX, by month and template, stops at the scale where its par would
// fall under minTrade: about x × minTrade / par. Nearest first, down to half
// of x (owner, 2026-12-08), it finds a scale just under each such
// breakpoint where the purchase is not made (secant steps on the purchase's
// par, at most four projections) and asks funded there. It returns the first
// funded scale (0 for none) and the projections it made.
func minTradeIsland(x float64, atX *Result, minTrade float64, project func(float64, bool) ([][]*Result, error), funded func(float64) (bool, error)) (float64, int, error) {
	type key struct {
		month    int
		template string
	}
	buys := func(r *Result) map[key]float64 {
		out := map[key]float64{}
		for _, tr := range r.Trades {
			if tr.Kind == KindBuy {
				out[key{tr.Month, tr.Template}] += tr.Par
			}
		}
		return out
	}
	n := 0
	type candidate struct {
		s, par float64
		k      key
	}
	var cs []candidate
	for k, par := range buys(atX) {
		if par < minTrade {
			continue
		}
		if s := x * minTrade / par; s >= x/2 && s < x {
			cs = append(cs, candidate{s, par, k})
		}
	}
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].s != cs[j].s {
			return cs[i].s > cs[j].s
		}
		if cs[i].k.month != cs[j].k.month {
			return cs[i].k.month < cs[j].k.month
		}
		return cs[i].k.template < cs[j].k.template
	})
	for _, c := range cs {
		s, absent := c.s*(1-islandStep), false
		for range 4 {
			r, err := project(s, false)
			n++
			if err != nil {
				return 0, n, err
			}
			p := buys(r[0][0])[c.k]
			if p < minTrade {
				absent = true
				break
			}
			// The secant through (x, its par) and (s, p) to where the par is
			// minTrade, just under it.
			if p == c.par {
				break
			}
			next := (s + (minTrade-p)*(s-x)/(p-c.par)) * (1 - islandStep)
			if !(next < s) || next < x/2 {
				break
			}
			s = next
		}
		if !absent {
			continue
		}
		ok, err := funded(s)
		n++
		if err != nil {
			return 0, n, err
		}
		if ok {
			return s, n, nil
		}
	}
	return 0, n, nil
}

// fill sets a set result's projections, starting assets and per-scenario
// scalars from the projections rs (by segment, then scenario) at its
// scale: Result is the binding scenario's (of the first segment, across
// several).
func (out *SetResult) fill(t SetTarget, segs [][]*Result) {
	out.fillAll(t, segs)
	if c, ok := t.(*Collar); ok && !c.KeepResults {
		out.Results, out.Segments = nil, nil // the scalars by scenario and the binding scenario's Result stay
	}
}

func (out *SetResult) fillAll(t SetTarget, segs [][]*Result) {
	if len(segs) > 1 {
		st := t.(segmentsTarget) // solveSegments checked it
		out.Segments = segs
		out.Results = segs[0]
		out.Binding = st.explainSegments(segs)
		out.PerScenario = out.Binding.PerScenario
		i := out.Binding.Scenario
		if i < 0 || i >= len(segs[0]) {
			i = 0
		}
		out.Result = segs[0][i]
		out.StartMarketValue = 0
		for _, rs := range segs {
			out.StartMarketValue += startValue(rs[0])
		}
		out.StartValue = st.startSegments(segs)
		if v, err := st.reserveSegments(segs); err == nil {
			out.Reserve = v
		}
		if c, ok := t.(*Collar); ok {
			out.ScenarioReserves, out.SegmentReserves = c.scenarioReserves(segs)
		}
		return
	}
	rs := segs[0]
	out.Results = rs
	out.Binding = t.Explain(rs)
	out.PerScenario = out.Binding.PerScenario
	i := out.Binding.Scenario
	if i < 0 || i >= len(rs) {
		i = 0
	}
	out.Result = rs[i]
	// The set's starting assets are the first scenario's: the scenarios
	// share their starting position. The collar, the one set target solved
	// as one root, checks that every scenario starts from the same value
	// (collarStartTolerance) and ends unsettled when one does not.
	out.StartMarketValue = startValue(rs[0])
	out.StartValue = out.StartMarketValue
	if c, ok := t.(*Collar); ok {
		out.StartValue = c.start(rs[0])
		out.ScenarioReserves, _ = c.scenarioReserves(segs)
	}
	if r, ok := t.(reserver); ok {
		if v, err := r.reserve(rs); err == nil {
			out.Reserve = v
		}
	}
}

// marketFree is a target whose value reads no market value after the
// valuation date: its trials need not price the holdings in a month no sale
// reads prices (Options.trial, lazy pricing in Project).
type marketFree interface{ readsNoMarketValues() bool }

// trialMarketValues reports whether t's trial projections need every
// month's market values: all but a marketFree target's.
func trialMarketValues(t SetTarget) bool {
	m, ok := t.(marketFree)
	return !ok || !m.readsNoMarketValues()
}

// startValue is the starting assets of a projection: market value plus
// accrued interest plus opening cash at the valuation date.
func startValue(r *Result) float64 {
	if r == nil {
		return 0
	}
	return r.OpeningMarketValue + r.OpeningAccruedInterest + r.OpeningCash
}

// ---- The set solve (VB01_3b): targets over a scenario set ----

// SetTarget is what a solve over a scenario set looks for: the one scale
// on the starting position at which Value, over every scenario's
// projection, is 0.
type SetTarget interface {
	Name() string
	// Value is the quantity whose root is the answer, for the projections
	// of the scaled portfolio (one result per scenario, with its liability
	// stream).
	Value(results []*Result, liab [][]float64) (float64, error)
	Bracket() numeric.Bracket // the starting bracket for s
	// Explain is the binding scenario and the per-scenario scalars.
	Explain(results []*Result) Binding
}

// Binding is the scenario a set target binds on (an index into the set)
// with its scalar, and every scenario's scalar.
type Binding struct {
	Scenario    int
	Value       float64
	PerScenario []float64
}

// SetResult is what a set solve found: SolveResult's fields (Result is the
// binding scenario's projection at the answer) and the set's own.
type SetResult struct {
	SolveResult
	Results []*Result // each scenario's projection at the answer (the first segment's, across several); nil for a collar without KeepResults
	// Segments are each segment's projections by scenario at the answer,
	// for a solve across several blocks (SolveSegments); nil for one.
	Segments    [][]*Result
	PerScenario []float64 // each scenario's scalar at the answer (Binding.PerScenario)
	// ScenarioReserves are the collar's values by scenario at the answer
	// (the scenario reserve floored and unfloored, its GPVAD and binding
	// month; P6), across several segments their sum's; SegmentReserves
	// each segment's own by scenario (its starting assets plus its own
	// GPVAD), nil for one segment. Nil for another target.
	ScenarioReserves []ScenarioReserve
	SegmentReserves  [][]ScenarioReserve
	Binding          Binding
	// Reserve is the collar's reserve R at the answer (not the starting
	// assets A); 0 for another target.
	Reserve float64
	// StartValue is the starting assets on the target's value basis: the
	// collar's A on its Basis (book or market, VB01_12d); StartMarketValue
	// for every other target.
	StartValue float64
	// Required, Additional and Sufficient are the sufficiency target's: the
	// starting assets required (the statistic of the per-scenario
	// requirements), max(0, Required − held), and Additional == 0.
	// Required and Additional mean nothing when Settled is false: a scenario
	// whose run-off solve neither settled nor needs nothing keeps a
	// requirement of 0 in PerScenario, so the statistic understates; then
	// Sufficient is false and Reason names the scenario.
	Required, Additional float64
	Sufficient           bool
}

// setPreparer is a target that reads the scenario set's configs once,
// before the first projection (a collar's fixed discount paths).
type setPreparer interface {
	prepare(cfgs []*Config, opts []Options) error
}

// eachSolver is a target that is per-scenario solves then a statistic, not
// one root (RunOffSet, Sufficiency).
type eachSolver interface {
	solveEach(ctl solveCtl, cfgs []*Config, opts []Options) (SetResult, error)
}

// setExplainer says, for a set solve that did not settle, where the target
// binds.
type setExplainer interface {
	explainReason(results []*Result, liab [][]float64) string
}

// settleChecker is a target whose root must also pass a check (the
// collar's width): a reason when it does not.
type settleChecker interface {
	checkSettled(results []*Result) string
}

// statedStarter is a target that may be given its starting assets (the
// collar's Amount): stated is the amount and whether it is given, startOf
// a projection's starting assets on the target's basis.
type statedStarter interface {
	stated() (float64, bool)
	startOf(r *Result) float64
}

// zeroSettler is a target that settles at scale 0 when its value there is
// already above 0 (RunOff: the liabilities need no starting assets).
type zeroSettler interface {
	settlesAtZero() bool
}

// oneStarter is a target whose search starts from the portfolio as held,
// scale 1, and brackets outward from it by doubling or halving (the
// collar): the held assets are the natural first guess at the assets a
// reserve needs, and scale 0, where the other targets start, is no
// portfolio at all (for the collar, no earned rate to discount at).
// startSegments is the starting assets on the target's basis.
type oneStarter interface {
	startsAtOne() bool
	startSegments(rs [][]*Result) float64
}

// reserver is a target with a reserve at the answer (the collar's R).
type reserver interface {
	reserve(results []*Result) (float64, error)
}

// unsettledError is a target's reason the set solve cannot go on at a
// scale (the collar's earned-rate base not positive, or scenarios that do
// not share a starting value): SolveSet ends Settled false with the
// reason, never an error and never a settled answer read through it.
//
// low marks a reason that says the starting assets at that scale are too
// few (the collar's earned-rate base ran out): a search that starts from
// the portfolio as held (oneStarter) reads it as a value below 0 and tries
// more assets, and ends on the reason only when no scale it tries is free
// of it.
type unsettledError struct {
	reason string
	low    bool
}

func (e *unsettledError) Error() string { return "assets: " + e.reason }

// single is a one-scenario Target as a SetTarget (Solve).
type single struct{ t Target }

func (s single) Name() string             { return s.t.Name() }
func (s single) Bracket() numeric.Bracket { return s.t.Bracket() }
func (s single) Value(rs []*Result, liab [][]float64) (float64, error) {
	return s.t.Value(rs[0], liab[0])
}
func (s single) Explain(rs []*Result) Binding {
	v, _ := s.t.Value(rs[0], rs[0].LiabilityCashFlow)
	return Binding{Value: v, PerScenario: []float64{v}}
}
func (s single) tolerance() numeric.Tolerance {
	if st, ok := s.t.(solveTolerance); ok {
		return st.tolerance()
	}
	return numeric.Tolerance{AbsF: runOffTolerance, MaxIter: runOffMaxIter}
}

// runOffTol is a run-off target's tolerance, 0 for another target.
func (s single) runOffTol() float64 {
	if rt, ok := s.t.(runOffTolerant); ok {
		return rt.runOffTol()
	}
	return 0
}
func (s single) checkConfig(c *Config) error {
	if ch, ok := s.t.(configChecker); ok {
		return ch.checkConfig(c)
	}
	return nil
}
func (s single) settlesAtZero() bool {
	z, ok := s.t.(zeroSettler)
	return ok && z.settlesAtZero()
}
func (s single) explainReason(rs []*Result, liab [][]float64) string {
	if ex, ok := s.t.(explainer); ok {
		return ex.explain(rs[0], liab[0])
	}
	return ""
}

// The statistics a set target applies over its per-scenario scalars.
const (
	StatisticNone = "none" // one scenario: its scalar
	StatisticMax  = "max"  // the largest
	StatisticCTE  = "cte"  // numeric.CTE at Level
)

// Statistic is a set target's statistic over scenarios: none (one
// scenario), max, or cte at Level (e.g. 0.70). The plan gives it (VB01_2g's
// solve: statistic); there is no default.
type Statistic struct {
	Kind  string
	Level float64 // cte only
}

func (st Statistic) String() string {
	if st.Kind == StatisticCTE {
		return fmt.Sprintf("cte %s", strconv.FormatFloat(st.Level, 'g', -1, 64))
	}
	return st.Kind
}

// check refuses a statistic the target does not take (allowed), or one
// that does not fit n scenarios.
func (st Statistic) check(target string, n int, allowed ...string) error {
	if !slices.Contains(allowed, st.Kind) {
		return fmt.Errorf("assets: %s: statistic %q: use %s", target, st.Kind, strings.Join(allowed, ", "))
	}
	switch {
	case st.Kind == StatisticNone && n != 1:
		return fmt.Errorf("assets: %s: statistic none is one scenario's value, and the set has %d scenarios: give a statistic (%s)", target, n, strings.Join(allowed[1:], ", "))
	case st.Kind == StatisticCTE && !(st.Level > 0 && st.Level < 1):
		return fmt.Errorf("assets: %s: cte level %g is not between 0 and 1", target, st.Level)
	}
	return nil
}

// of is the statistic of xs and the binding index: the scenario itself for
// none, the largest value's for max and cte (the worst scenario in the
// tail).
func (st Statistic) of(xs []float64) (float64, int, error) {
	switch st.Kind {
	case StatisticNone:
		return xs[0], 0, nil
	case StatisticMax:
		v, i := numeric.Max(xs)
		return v, i, nil
	case StatisticCTE:
		v, err := numeric.CTE(xs, st.Level)
		_, i := numeric.Max(xs)
		return v, i, err
	}
	return 0, 0, fmt.Errorf("assets: unknown statistic %q", st.Kind)
}

// RunOffSet is the run-off target over a scenario set with statistic max
// (the SBA's BEL is the highest across scenarios): one run-off solve per
// scenario (RunOff), then the max of their required starting assets; the
// binding scenario is the argmax. It is per-scenario solves then a max,
// not one root: each scenario has its own scale, and Scale and Result are
// the binding scenario's. Settled when every scenario settled; a scenario
// whose liabilities need no starting assets settles at 0 (RunOff) and
// counts as 0 in the max. Tolerance is each scenario's solve's (RunOff's;
// 0 is half a cent). Start, when given, is each scenario's previous answer
// (in the set's order), a coupled block's previous pass (internal/runner):
// under a tolerance above a cent a scenario keeps it while it still
// meets the target (runOffGrid). It is never part of the solve's key
// (SolveKey).
type RunOffSet struct {
	Tolerance float64
	Start     []float64
}

// Name is the target's name in a plan (solve: run_off).
func (RunOffSet) Name() string             { return "run_off" }
func (RunOffSet) Bracket() numeric.Bracket { return RunOff{}.Bracket() }

// Value is the least, over the scenarios, of RunOff's value (not used by
// the solve, which solves each scenario on its own).
func (RunOffSet) Value(rs []*Result, liab [][]float64) (float64, error) {
	least := math.Inf(1)
	for k, r := range rs {
		v, err := RunOff{}.Value(r, liab[k])
		if err != nil {
			return 0, err
		}
		least = min(least, v)
	}
	return least, nil
}

// Explain is each scenario's starting assets and the largest.
func (RunOffSet) Explain(rs []*Result) Binding {
	per := make([]float64, len(rs))
	for k, r := range rs {
		per[k] = startValue(r)
	}
	v, i := numeric.Max(per)
	return Binding{Scenario: i, Value: v, PerScenario: per}
}

func (RunOffSet) checkConfig(c *Config) error { return RunOff{}.checkConfig(c) }

func (r RunOffSet) runOffTol() float64 { return runOffTol(r.Tolerance) }

func (r RunOffSet) solveEach(ctl solveCtl, cfgs []*Config, opts []Options) (SetResult, error) {
	each, err := runOffEach(ctl, cfgs, opts, false, r.Tolerance, r.Start)
	if err != nil {
		return SetResult{}, err
	}
	out := SetResult{PerScenario: make([]float64, len(each)), Results: make([]*Result, len(each))}
	out.Settled = true
	for k, r := range each {
		out.PerScenario[k], out.Results[k] = r.StartMarketValue, r.Result
		out.Iterations += r.Iterations
		if !r.Settled && out.Settled {
			out.Settled, out.Reason = false, fmt.Sprintf("scenario %d of the set: %s", k+1, r.Reason)
		}
	}
	v, i := bindingMax(out.PerScenario, cfgs)
	out.Binding = Binding{Scenario: i, Value: v, PerScenario: out.PerScenario}
	out.Scale, out.StartMarketValue, out.StartValue, out.Result = each[i].Scale, v, v, each[i].Result
	if out.Settled {
		out.Reason = each[i].Reason
	}
	return out, nil
}

// bindingMax is the largest of xs and the index of the scenario that binds:
// among exact ties, the lowest-numbered scenario (Config.Scenario), whatever
// order the set lists them in (owner, 2026-12-02: when scenarios tie for the
// risk margin, the lowest-numbered scenario drives it).
func bindingMax(xs []float64, cfgs []*Config) (float64, int) {
	v, i := numeric.Max(xs)
	if i < 0 {
		return v, i
	}
	for k, x := range xs {
		if x == v && cfgs[k].Scenario < cfgs[i].Scenario {
			i = k
		}
	}
	return v, i
}

// runOffEach is one run-off solve per scenario of the set: RunOff, or for
// sufficiency (net) on a portfolio that borrows, netRunOff. The scenarios
// are solved side by side, at most ctl.workers at once (PF2), each exactly
// as on its own, into its own place. When scenarios fail, the error is the
// lowest-numbered one's, whatever order they ran in: a failure stops the
// scenarios above it at their next trial, and those below it run on, since
// one of them failing would be the error. A panic in a scenario's solve is
// that scenario's error. Every scenario's solve has returned when
// runOffEach does.
func runOffEach(ctl solveCtl, cfgs []*Config, opts []Options, net bool, tol float64, start []float64) ([]SolveResult, error) {
	n := len(cfgs)
	e := &eachRun{ctl: ctl, cfgs: cfgs, opts: opts, net: net, tol: tol, start: start, out: make([]SolveResult, n), errs: make([]error, n)}
	e.lowest.Store(int64(n))
	w := ctl.workers(n)
	if w == 1 {
		for k := range n {
			e.solveScenario(k)
		}
	} else {
		var next atomic.Int64 // the next scenario to solve: they start in the set's order
		var wg sync.WaitGroup
		for range w {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for k := int(next.Add(1) - 1); k < n; k = int(next.Add(1) - 1) {
					e.solveScenario(k) // its recover makes a panic the scenario's error
				}
			}()
		}
		wg.Wait()
	}
	for k, err := range e.errs {
		if err != nil {
			return nil, fmt.Errorf("scenario %d of the set: %w", k+1, err)
		}
	}
	return e.out, nil
}

// eachRun is runOffEach's set: each scenario's result and error in its own
// place, and the lowest failed scenario's index (len(cfgs) for none).
type eachRun struct {
	ctl    solveCtl
	cfgs   []*Config
	opts   []Options
	net    bool
	tol    float64   // each scenario's run-off tolerance (RunOff.Tolerance)
	start  []float64 // each scenario's previous answer (RunOffSet.Start), or nil
	out    []SolveResult
	errs   []error
	lowest atomic.Int64
}

// solveScenario solves scenario k (from 0) of the set, unless a lower
// scenario has already failed. A panic in it is its error.
func (e *eachRun) solveScenario(k int) {
	defer func() {
		if p := recover(); p != nil {
			e.errs[k] = fmt.Errorf("internal error: %v\n%s", p, debug.Stack())
		}
		if e.errs[k] != nil {
			for {
				l := e.lowest.Load()
				if int64(k) >= l || e.lowest.CompareAndSwap(l, int64(k)) {
					break
				}
			}
		}
	}()
	if int64(k) > e.lowest.Load() {
		e.errs[k] = errSetStopped
		return
	}
	var t Target = RunOff{Tolerance: e.tol}
	if k < len(e.start) {
		t = RunOff{Tolerance: e.tol, start: e.start[k]}
	}
	if e.net && borrows(e.cfgs[k]) {
		t = netRunOff{Tolerance: e.tol}
	}
	c := e.ctl
	c.stop = func() bool { return e.lowest.Load() < int64(k) }
	r, err := solveSet(c, e.cfgs[k:k+1], e.opts[k:k+1], single{t})
	e.out[k], e.errs[k] = r.SolveResult, err
}

// Sufficiency is the asset adequacy target (asset adequacy, J-GAAP future
// cash flow analysis): the additional reserve that makes a held amount
// sufficient. Each scenario's requirement is the smallest starting assets
// at which every month's value V(t) is at least 0, RunOff's every-month
// condition, solved per scenario. Sufficiency allows borrowing (VB01_12d,
// Q43): on a portfolio whose strategy borrows (shortfall: borrow, with a
// cash.borrowing_limit_pct other than 0, or none), loans are netted like
// the collar's, V(t) = market value + accrued interest + cash with cash
// below 0 a loan (netRunOff); the projection borrows up to the strategy's
// borrowing_limit_pct and, beyond it, follows strategy.beyond_limit; a
// loan beyond the limit those sales cannot fund counts as unfunded (V(t)
// at most minus the excess, OT2d). On any other portfolio V(t) is RunOff's (cash when cash is below 0, a flow
// the sales could not fund). A scenario whose liabilities need no starting
// assets requires 0. The run-off target (RunOff, RunOffSet) keeps its
// every-month, no-borrowing rule.
// The required assets are the Statistic of the requirements (none for one
// scenario, max or cte); Additional is max(0, Required − Held), and
// Sufficient is Additional == 0 (the gate a plan's when: reads). When a
// scenario neither settles nor needs nothing, its requirement is left at 0:
// the result is Settled false, Sufficient false, and its Required and
// Additional mean nothing.
type Sufficiency struct {
	Held      float64 // the amount held: a number, or a step's output resolved by the plan
	Statistic Statistic
	// Tolerance is each scenario's run-off solve's (RunOff's; 0 is half a
	// cent, PF3).
	Tolerance float64
}

func (s Sufficiency) runOffTol() float64 { return runOffTol(s.Tolerance) }

// Name is the target's name in a plan (solve: sufficiency).
func (Sufficiency) Name() string             { return "sufficiency" }
func (Sufficiency) Bracket() numeric.Bracket { return RunOff{}.Bracket() }

// Value is the least, over the scenarios, of RunOff's value (not used by
// the solve, which solves each scenario on its own).
func (Sufficiency) Value(rs []*Result, liab [][]float64) (float64, error) {
	return RunOffSet{}.Value(rs, liab)
}

// Explain is each scenario's starting assets and the largest.
func (s Sufficiency) Explain(rs []*Result) Binding { return RunOffSet{}.Explain(rs) }

func (s Sufficiency) solveEach(ctl solveCtl, cfgs []*Config, opts []Options) (SetResult, error) {
	if err := s.Statistic.check(s.Name(), len(cfgs), StatisticNone, StatisticMax, StatisticCTE); err != nil {
		return SetResult{}, err
	}
	if math.IsNaN(s.Held) || math.IsInf(s.Held, 0) {
		return SetResult{}, fmt.Errorf("assets: sufficiency: the held amount %g is not a finite number", s.Held)
	}
	each, err := runOffEach(ctl, cfgs, opts, true, s.Tolerance, nil)
	if err != nil {
		return SetResult{}, err
	}
	out := SetResult{PerScenario: make([]float64, len(each)), Results: make([]*Result, len(each))}
	out.Settled = true
	for k, r := range each {
		out.Results[k] = r.Result
		out.Iterations += r.Iterations
		switch {
		case r.Settled: // RunOff's rule: liabilities that need no starting assets settle at 0
			out.PerScenario[k] = r.StartMarketValue
		case lastFlow(opts[k].LiabilityCashFlow) < 0: // nothing to fund
			out.PerScenario[k] = 0
		case out.Settled:
			out.Settled, out.Reason = false, fmt.Sprintf("%s: scenario %d of the set: %s", s.Name(), k+1, r.Reason)
		}
	}
	req, i, err := s.Statistic.of(out.PerScenario)
	if err != nil {
		return SetResult{}, err
	}
	out.Binding = Binding{Scenario: i, Value: out.PerScenario[i], PerScenario: out.PerScenario}
	out.Scale, out.Result = each[i].Scale, each[i].Result
	out.StartMarketValue, out.StartValue, out.Required = req, req, req
	out.Additional = max(0, req-s.Held)
	out.Sufficient = out.Settled && out.Additional == 0
	return out, nil
}

// borrows reports whether c's strategy borrows: shortfall: borrow, unless
// cash.borrowing_limit_pct is 0 (no borrowing: every shortfall goes to the
// beyond_limit sale rule), or a cash block with a borrowing limit.
func borrows(c *Config) bool {
	if c.Cash.HasBorrowingLimit && c.Cash.BorrowingLimitPct == 0 {
		return false
	}
	return c.Strategy.Shortfall == ShortfallBorrow || c.Cash.HasBorrowingLimit
}

// netRunOff is sufficiency's per-scenario target on a portfolio that
// borrows: RunOff with loans netted. Its value is the least, over every
// month up to the last month with a non-zero liability cash flow, of
// V(t) = market value + accrued interest + cash, cash below 0 a loan.
// Borrowing is capped by the strategy (cash.borrowing_limit_pct, then
// strategy.beyond_limit), in the projection; a loan beyond the limit that
// the beyond_limit sales could not fund (Result.BeyondLimit) is unfunded:
// V(t) is at most minus that excess (OT2d, VB01_12d). It takes a strategy
// that borrows, settles at 0 as RunOff does, and is no plan target of its
// own.
type netRunOff struct{ Tolerance float64 }

func (netRunOff) Name() string             { return "sufficiency" }
func (netRunOff) Bracket() numeric.Bracket { return RunOff{}.Bracket() }
func (netRunOff) Value(r *Result, liab []float64) (float64, error) {
	v, _, err := netLeast(r, liab)
	return v, err
}
func (n netRunOff) tolerance() numeric.Tolerance {
	return numeric.Tolerance{AbsF: n.runOffTol(), MaxIter: runOffMaxIter}
}
func (n netRunOff) runOffTol() float64 { return runOffTol(n.Tolerance) }
func (netRunOff) settlesAtZero() bool  { return true }
func (netRunOff) explain(r *Result, liab []float64) string {
	v, t, err := netLeast(r, liab)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("the least monthly value, loans netted, is %.2f at month %d", v, t+1)
}

// netLeast is netRunOff's least V(t) and its index t (month t+1).
func netLeast(r *Result, liab []float64) (float64, int, error) {
	last := lastFlow(liab)
	if last < 0 {
		return 0, -1, errors.New("assets: sufficiency: the liability cash flow is zero in every month")
	}
	if r.Len() <= last {
		return 0, -1, fmt.Errorf("assets: sufficiency: a %d-month projection for liabilities to month %d", r.Len(), last+1)
	}
	least, at := math.Inf(1), -1
	for t := 0; t <= last; t++ {
		v := r.MarketValue[t] + r.AccruedInterest[t] + r.Cash[t]
		if r.BeyondLimit != nil && r.BeyondLimit[t] > 0 {
			// A loan beyond the borrowing limit that the beyond_limit
			// sales could not fund is unfunded, not netted against what
			// is left unsold: V is at most minus the excess, as the
			// run-off's overdraft (OT2d, VB01_12d).
			v = min(v, -r.BeyondLimit[t])
		}
		if v < least {
			least, at = v, t
		}
	}
	return least, at, nil
}

// The discount paths a collar's present values are taken at (the plan's
// discount:, required: VM-20 alone uses two different paths).
const (
	// DiscountEarnedRate is each scenario's own asset earned rate path from
	// the projection at the iteration (Result.DiscountRate: realized gains
	// in it, over the total assets), recomputed every iteration.
	DiscountEarnedRate = "earned_rate"
	// DiscountScenarioColumn is a column (tenor) of each scenario's interest
	// rate scenario file (the portfolio's), × factor + spread: fixed across
	// iterations.
	DiscountScenarioColumn = "scenario_column"
	// DiscountCurve is one market snapshot curve, the same for every
	// scenario.
	DiscountCurve = "curve"
)

// Discount is the path a collar discounts at. Build a curve's with
// CurveDiscount.
type Discount struct {
	Kind string
	// Column is scenario_column's: Tenor, Scalar (the factor) and Spread.
	Column scenarios.RateSource
	// Curve is the snapshot curve's name and Factors its discount factors
	// D(m), m = 0 to at least the projection's months (curve only).
	Curve   string
	Factors []float64
}

// CurveDiscount is the discount at the snapshot curve c through months:
// its spots (with the curve's extrapolation, SpotsTo) as discount factors.
func CurveDiscount(c *scenarios.NamedCurve, months int) (Discount, error) {
	if c == nil {
		return Discount{}, errors.New("assets: collar discount curve: no curve")
	}
	spots, err := c.SpotsTo(months)
	if err != nil {
		return Discount{}, fmt.Errorf("assets: collar discount curve %s: %w", c.Name, err)
	}
	return Discount{Kind: DiscountCurve, Curve: c.Name, Factors: scenarios.Discounts(spots, months)}, nil
}

// Validate checks the discount on its own: a collar without one is refused.
func (d Discount) Validate() error {
	switch d.Kind {
	case "":
		return errors.New("assets: collar: discount is required (earned_rate, scenario_column {tenor, factor, spread} or curve: <snapshot curve>): there is no default")
	case DiscountEarnedRate:
		return nil
	case DiscountScenarioColumn:
		if d.Column.Portfolio || d.Column.Tenor == "" {
			return errors.New("assets: collar discount scenario_column: needs a tenor of the interest rate scenario file")
		}
		if err := d.Column.Validate(); err != nil {
			return fmt.Errorf("assets: collar discount scenario_column: %w", err)
		}
		return nil
	case DiscountCurve:
		if d.Curve == "" || len(d.Factors) == 0 {
			return errors.New("assets: collar discount curve: needs a snapshot curve (CurveDiscount)")
		}
		return nil
	}
	return fmt.Errorf("assets: collar discount %q: use earned_rate, scenario_column or curve", d.Kind)
}

// Key is the discount's text in a solve node's key: the choice and its
// arguments (a curve's factors by their SHA-256). It is never in an LCF key.
func (d Discount) Key() string {
	g := func(x float64) string { return strconv.FormatFloat(x, 'g', -1, 64) }
	switch d.Kind {
	case DiscountScenarioColumn:
		return fmt.Sprintf("scenario_column tenor %s factor %s spread %s", d.Column.Tenor, g(d.Column.Scalar), g(d.Column.Spread))
	case DiscountCurve:
		h := sha256.New()
		var b [8]byte
		for _, x := range d.Factors {
			binary.LittleEndian.PutUint64(b[:], math.Float64bits(x))
			h.Write(b[:])
		}
		return fmt.Sprintf("curve %q %s", d.Curve, hex.EncodeToString(h.Sum(nil)))
	}
	return d.Kind
}

// The collar solve's numerical choices (methods, not assumptions).
const (
	// collarScaleTolerance is the narrowest bracket on s the collar's root
	// finder narrows to. The collar's value is exactly 0 across the collar
	// (a band about 2 × width wide in starting assets), so the search
	// settles by landing in it; this only ends a search that cannot.
	collarScaleTolerance = 1e-12
	// collarMaxIter is the most projections of the set after the bracket's
	// ends: bisection at worst halves [0, 2] below 1e-12 in 41 steps.
	collarMaxIter = 100
	// collarStartTolerance is how far another scenario's starting value may
	// be from the first scenario's, relative to it (absolute below a value
	// of 1): the same portfolio, up to rounding.
	collarStartTolerance = 1e-9
)

// The values a collar's portfolio is taken at (the plan's solve args
// value:, VB01_12d).
const (
	// ValueBook is statement value: each holding's book value (amortized
	// cost, from its holdings row) plus accrued interest plus cash. The
	// default: a VM-20-style accumulated deficiency is on statement value.
	ValueBook = "book"
	// ValueMarket is market value plus accrued interest plus cash (an
	// EBS-style use).
	ValueMarket = "market"
)

// CollarEarnedBaseShareDefault is the default of the plan setting
// collar_earned_base_share (Collar.EarnedBaseShare), declared with it in
// the plan registry (reporting/compile.Register): a method setting (how
// small an earned-rate base is read as none), not a regulatory value.
const CollarEarnedBaseShareDefault = 1e-3

// ObserveEnd uses only the last projected month's discounted asset value.
const ObserveEnd = "end"

// NoEarnedBaseBorrowingRate substitutes the portfolio's configured rate
// for a month with an insufficient earned-rate base.
const NoEarnedBaseBorrowingRate = "borrowing_rate"

// Collar is the collar target (VM-20 DR and SR, VM-22): starting assets
// within a collar of the reserve they produce. For starting assets
// A = s × (value + accrued interest + opening cash) (the scenarios share
// their starting position; value is book or market value, Basis), scenario
// k gives
//
//	GPVAD_k = max_t PV_k(−V_k(t)),   R_k = A + GPVAD_k
//
// where V_k(t) = value + accrued interest + cash at the end of month t,
// after that month's flows and trades (cash below 0 is a borrowing,
// netted: the collar takes a strategy that borrows), over every month of
// the projection, and PV_k discounts from the end of month t to the
// valuation date at Discount. With Observation end (VM-20 4.B), the
// deterministic reserve uses R_k = A − PV_k(V_k(T)) at the last projected
// month T, so later profits can offset earlier shortfalls. GPVAD_k is not floored at 0 (VB01_12d, Q41):
// a scenario whose portfolio is above 0 in every month has a negative
// GPVAD_k, and R_k is below A. The reserve R is R_k (statistic none, one
// scenario) or the CTE of the R_k at the level, over the unfloored values.
// R is not floored either: the regime's minimum applies to the final
// reserve, a step of the plan (a compose max over the collar and the
// minimum), never here. The answer is a scale at which A is within the
// collar of R: between the lesser and the greater of Low × R and High × R
// (bounds), so for a negative R the bounds swap (VM-20 7.D.3: 98% of a
// positive reserve, 102% of a negative one, at the lower end). Given as
// Width, Low is 1 − Width and High 1 + Width, and the test is
// |A − R| ≤ Width × |R|. With UpperAtLeast given, the upper end is the
// largest of that end, UpperAtLeast and 0 (VM-20 7.D.3: the net premium
// reserve net of the due and deferred premium asset, the plan's to give);
// the lower end is unchanged. With PIMR given, A − PIMR is held within the
// ends about R − PIMR (VM-20 7.D.3, the allocated interest maintenance
// reserve of 4.A and 5.F). The reported reserve is R at the answer
// (SetResult.Reserve), not A.
//
// The root finder's value is A less the lower bound below the collar, 0
// within it, and A less the upper bound above it: non-decreasing in s
// where R falls by less than A rises, exactly 0 across the collar. It is
// not continuous: with cte the tail's scenarios can change with s.
//
// With Basis book, each starting holding needs a book value from its
// holdings row: a holding without one (book value not above 0) ends the
// solve Settled false naming the holdings file, never a silent market
// value.
//
// With discount earned_rate, a month whose earned-rate base
// (Result.EarnedRateBase) is not above EarnedBaseShare of the starting
// assets cannot be discounted at the earned rate. NoEarnedBase
// borrowing_rate uses the portfolio's configured monthly borrowing rate
// in such a month. Without a usable rate, or when the discount factor is
// not positive and finite, the solve ends Settled false naming the
// scenario and month. The search starts
// from the portfolio as held (scale 1, oneStarter) and reads such a trial as
// too few assets, so it ends on that reason only when no scale it tries is
// free of it. The empty portfolio (A = 0) has no earned rate at all; its
// deficiencies are taken undiscounted, and it is read only to tell
// liabilities that need no assets, after every smaller scale: no answer has
// A = 0.
//
// A is one number for the set: every scenario must start from the same
// value (to collarStartTolerance), or the solve ends Settled false.
type Collar struct {
	Width float64 // the collar's half width as a share of R (e.g. 0.02): the plan's, never defaulted
	// Low and High are the collar's two ends as factors of R (0.98 and
	// 1.02), in place of Width when either is given (the plan's
	// starting_assets: {collar: {low, high}}).
	Low, High float64
	Statistic Statistic // none or cte
	Discount  Discount  // required
	// Observation is blank for every month, or ObserveEnd for the last.
	Observation string
	// Basis is the value the portfolio is taken at, book or market (the
	// plan's value:; "" is book, the default).
	Basis string
	// EarnedBaseShare is the least earned-rate base, as a share of the
	// starting assets, a month may have for the collar to discount at the
	// earned rate (the plan setting collar_earned_base_share, default
	// CollarEarnedBaseShareDefault). Below it one month's income over the
	// base is no longer a rate (a base of a few cents on 1,000 of assets
	// reads as hundreds of per cent a month), and the deficiencies
	// discounted through it swing as the starting assets move. Required
	// (between 0 and 1) with discount earned_rate.
	EarnedBaseShare float64
	// NoEarnedBase is blank for no substitute, or NoEarnedBaseBorrowingRate.
	NoEarnedBase string
	// Floor, when set, is the least each scenario reserve may be (VM-22
	// 4.B.1: the aggregate cash surrender value): the statistic is then
	// taken over the floored reserves, max(R_k, Floor), and both are kept
	// (SetResult.Scenarios). Nil is no floor, as VM-20 has (Q41).
	Floor *float64
	// UpperAtLeast, when set, is an amount the collar's upper end is never
	// below: the upper end is then the largest of the collar's own (High × R,
	// or (1 + Width) × R; about a negative R the swapped end), UpperAtLeast
	// and 0 (VM-20 7.D.3). It is an amount on the collar's value basis, not
	// a floor on a scenario reserve (Floor). Nil: the collar's own upper end
	// alone. Not read with Amount (no collar).
	UpperAtLeast *float64
	// Amount, when set, is the stated starting assets (VM-22 4.D.1: about
	// the statutory reserve) on the collar's value basis: one projection
	// from it, the scenario reserves reported, no iteration and no collar
	// (Width, Low and High are not read). A negative amount is not
	// available.
	Amount *float64
	// PIMR is the interest maintenance reserve allocated to the
	// liabilities the collar is about (VM-20 7.D.3, with 4.A and 5.F), on
	// the collar's value basis; 0 for none. The collar then holds the
	// starting assets less it within the collar about the reserve less it
	// (the upper end raised to UpperAtLeast as before): A − PIMR between
	// the ends about R − PIMR. The reported reserve is still R, which the
	// valuation reduces by the allocated amount itself.
	PIMR float64
	// KeepResults keeps each scenario's asset projection at the answer in
	// SetResult.Results (and Segments) for a caller that reads them: a
	// coupled line's earned path, the present value of benefits on each
	// scenario's discount path. False keeps only the binding scenario's
	// (SetResult.Result) with the scalars by scenario, so a large
	// stochastic set does not hold every scenario's monthly projection.
	// Not part of the solve's key: the answer does not depend on it.
	KeepResults bool

	// fixed are scenario_column's or curve's factors by segment then
	// scenario, fixed across iterations (prepareSegments).
	fixed [][][]float64
	// noBook is why the book value basis cannot be read (a starting holding
	// without a book value), "" when it can (prepare).
	noBook string
	// segments is how many segments the solve is across (prepareSegments).
	segments int
}

// ScenarioReserve is one scenario's collar values at the answer: the
// scenario reserve floored (Reserve) and unfloored (Unfloored, A +
// GPVAD; the same without a floor), the GPVAD and the month (1 = the end
// of the first month) whose discounted deficiency is the greatest.
type ScenarioReserve struct {
	Reserve, Unfloored, GPVAD float64
	Month                     int
}

// factorsGiven is whether the collar is given as its two ends (Low, High)
// rather than a Width.
func (c *Collar) factorsGiven() bool { return c.Low != 0 || c.High != 0 }

// bounds are the collar's lower and upper ends about the reserve r: the
// lesser and the greater of Low × r and High × r (1 ∓ Width without
// Low and High), the upper end raised to UpperAtLeast and 0 when
// UpperAtLeast is given.
func (c *Collar) bounds(r float64) (lo, hi float64) {
	low, high := 1-c.Width, 1+c.Width
	if c.factorsGiven() {
		low, high = c.Low, c.High
	}
	lo, hi = low*r, high*r
	if lo > hi {
		lo, hi = hi, lo
	}
	if c.UpperAtLeast != nil {
		hi = max(hi, *c.UpperAtLeast, 0)
	}
	return lo, hi
}

// within is whether the starting assets a are within the collar of r,
// both less the allocated PIMR.
func (c *Collar) within(a, r float64) bool {
	a, r = a-c.PIMR, r-c.PIMR
	if c.factorsGiven() || c.UpperAtLeast != nil {
		lo, hi := c.bounds(r)
		return lo <= a && a <= hi
	}
	return math.Abs(a-r) <= c.Width*math.Abs(r)
}

// value is the collar's value basis, book when not given.
func (c *Collar) value() string {
	if c.Basis == "" {
		return ValueBook
	}
	return c.Basis
}

// readsNoMarketValues: on book value the collar's V(t) is book plus
// accrued plus cash (marketFree).
func (c *Collar) readsNoMarketValues() bool { return c.value() == ValueBook }

// start is a projection's starting assets on the collar's value basis.
func (c *Collar) start(r *Result) float64 {
	if c.value() == ValueBook {
		if r == nil {
			return 0
		}
		return r.TotalAssets(-1)
	}
	return startValue(r)
}

// at is the portfolio's value V(t) at the end of month t+1 on the collar's
// value basis, cash netted.
func (c *Collar) at(r *Result, t int) float64 {
	if c.value() == ValueBook {
		return r.TotalAssets(t)
	}
	return r.MarketValue[t] + r.AccruedInterest[t] + r.Cash[t]
}

// Name is the target's name in a plan (solve: collar).
func (*Collar) Name() string { return "collar" }

// Bracket is [0, 2], the interface's; the collar's search does not start
// from it (startsAtOne).
func (*Collar) Bracket() numeric.Bracket { return numeric.Bracket{Lo: 0, Hi: 2} }

func (c *Collar) tolerance() numeric.Tolerance {
	return numeric.Tolerance{AbsX: collarScaleTolerance, MaxIter: collarMaxIter}
}

// Key is the collar's text in a solve node's key: width (or its two ends),
// statistic, the discount choice, the value basis and, with the earned
// rate discount, the earned-rate base share. A chosen observation adds to it.
func (c *Collar) Key() string {
	g := func(x float64) string { return strconv.FormatFloat(x, 'g', -1, 64) }
	width := "width " + g(c.Width)
	if c.factorsGiven() {
		width = "low " + g(c.Low) + " high " + g(c.High)
	}
	k := fmt.Sprintf("collar %s statistic %s discount %s value %s", width, c.Statistic, c.Discount.Key(), c.value())
	if c.Discount.Kind == DiscountEarnedRate {
		k += " earned_base_share " + g(c.EarnedBaseShare)
		if c.NoEarnedBase != "" {
			k += " no_earned_base " + c.NoEarnedBase
		}
	}
	if c.Observation != "" {
		k += " observation " + c.Observation
	}
	if c.PIMR != 0 {
		k += " pimr " + g(c.PIMR)
	}
	return k
}

func (c *Collar) prepare(cfgs []*Config, opts []Options) error {
	return c.prepareSegments([]Segment{{Configs: cfgs, Options: opts}})
}

func (c *Collar) prepareSegments(segs []Segment) error {
	n := len(segs[0].Configs)
	c.segments = len(segs)
	switch {
	case c.Amount != nil:
		if math.IsNaN(*c.Amount) || math.IsInf(*c.Amount, 0) {
			return fmt.Errorf("assets: collar: the stated starting assets %g are not a finite number", *c.Amount)
		}
	case c.factorsGiven():
		if !(c.Low > 0 && c.Low <= 1 && c.High >= 1 && c.Low < c.High) {
			return fmt.Errorf("assets: collar: low %g and high %g: give the collar's ends as factors of the reserve, low between 0 and 1 and high 1 or more (0.98 and 1.02)", c.Low, c.High)
		}
	case !(c.Width > 0 && c.Width < 1):
		return fmt.Errorf("assets: collar: width %g: give the collar's width as a share between 0 and 1 (the plan's solve args; there is no default)", c.Width)
	}
	if err := c.Statistic.check(c.Name(), n, StatisticNone, StatisticCTE); err != nil {
		return err
	}
	if c.Observation != "" && c.Observation != ObserveEnd {
		return fmt.Errorf("assets: collar: observation %q: use %s (blank: every month)", c.Observation, ObserveEnd)
	}
	if err := c.Discount.Validate(); err != nil {
		return err
	}
	if c.NoEarnedBase != "" && (c.NoEarnedBase != NoEarnedBaseBorrowingRate || c.Discount.Kind != DiscountEarnedRate) {
		return fmt.Errorf("assets: collar: no_earned_base %q: use %s with an earned-rate discount (blank: no substitute)", c.NoEarnedBase, NoEarnedBaseBorrowingRate)
	}
	if v := c.value(); v != ValueBook && v != ValueMarket {
		return fmt.Errorf("assets: collar: value %q: use %s or %s", c.Basis, ValueBook, ValueMarket)
	}
	if c.Discount.Kind == DiscountEarnedRate && !(c.EarnedBaseShare > 0 && c.EarnedBaseShare < 1) {
		return fmt.Errorf("assets: collar: earned-rate base share %g: give it as a share between 0 and 1 (the plan setting collar_earned_base_share)", c.EarnedBaseShare)
	}
	if c.Floor != nil && (math.IsNaN(*c.Floor) || math.IsInf(*c.Floor, 0)) {
		return fmt.Errorf("assets: collar: the floor %g is not a finite number", *c.Floor)
	}
	if c.UpperAtLeast != nil && (math.IsNaN(*c.UpperAtLeast) || math.IsInf(*c.UpperAtLeast, 0)) {
		return fmt.Errorf("assets: collar: the amount the collar's upper end is at least, %g, is not a finite number", *c.UpperAtLeast)
	}
	if math.IsNaN(c.PIMR) || math.IsInf(c.PIMR, 0) {
		return fmt.Errorf("assets: collar: the allocated interest maintenance reserve %g is not a finite number", c.PIMR)
	}
	c.noBook = ""
	if c.value() == ValueBook {
		for _, sg := range segs {
			if c.noBook = noBookValue(sg.Configs); c.noBook != "" {
				break
			}
		}
	}
	c.fixed = nil
	switch c.Discount.Kind {
	case DiscountScenarioColumn:
		c.fixed = make([][][]float64, len(segs))
		for b, sg := range segs {
			c.fixed[b] = make([][]float64, len(sg.Configs))
			for k, cfg := range sg.Configs {
				if cfg.InterestRates == nil {
					return fmt.Errorf("assets: collar discount scenario_column: %s reads no interest rate scenario file", cfg.SourceFile)
				}
				rates, err := c.Discount.Column.Path(cfg.InterestRates, cfg.Scenario, sg.Options[k].Months)
				if err != nil {
					return fmt.Errorf("assets: collar discount scenario_column, scenario %d: %w", cfg.Scenario, err)
				}
				// rates[t] is the annual rate at the start of month t+1.
				d := make([]float64, len(rates))
				df := 1.0
				for t, i := range rates {
					if !validAnnualRate(i) {
						return fmt.Errorf("assets: collar discount scenario_column, scenario %d, month %d: the annual rate must be finite and greater than minus 100 percent", cfg.Scenario, t+1)
					}
					df /= math.Pow(1+i, 1.0/12)
					d[t] = df
				}
				c.fixed[b][k] = d
			}
		}
	case DiscountCurve:
		d := c.Discount.Factors[1:] // D(t+1): the end of month t+1
		c.fixed = make([][][]float64, len(segs))
		for b, sg := range segs {
			c.fixed[b] = make([][]float64, len(sg.Configs))
			for k := range sg.Configs {
				c.fixed[b][k] = d
			}
		}
	}
	return nil
}

// noBookValue is why the configs' starting holdings have no book value to
// value at (the first holding without one, naming its holdings file), ""
// when every holding has one.
func noBookValue(cfgs []*Config) string {
	for _, cfg := range cfgs {
		for i := range cfg.Bonds {
			if b := &cfg.Bonds[i]; !(b.BookValue > 0) {
				file := cfg.InforceFile
				if file == "" {
					file = cfg.SourceFile
				}
				return fmt.Sprintf("the collar values the portfolio at book (statement) value, and holding %s in %s has no book value: give its book_value, or value: market", b.ID, file)
			}
		}
	}
	return ""
}

// factors are scenario k's discount factors to the end of each month t
// (month t+1) of r, segment b's (where names the segment and scenario in
// a message).
func (c *Collar) factors(b, k int, r *Result) ([]float64, error) {
	n := r.Len()
	where := fmt.Sprintf("scenario %d of the set", k+1)
	if c.segments > 1 {
		where = fmt.Sprintf("block %d of the subgroup, scenario %d of the set", b+1, k+1)
	}
	if c.Discount.Kind == DiscountEarnedRate {
		d := make([]float64, n)
		a := c.start(r)
		if a == 0 {
			// The empty portfolio has no earned rate (see Collar).
			for t := range d {
				d[t] = 1
			}
			return d, nil
		}
		floor := max(0, c.EarnedBaseShare*a)
		df := 1.0
		for t := range d {
			var rate float64
			if base := r.EarnedRateBase(t); base > floor {
				rate = r.DiscountRate(t)
			} else if c.NoEarnedBase == NoEarnedBaseBorrowingRate && r.borrowingRate != nil {
				rate = r.borrowingRate[t]
			} else {
				why := fmt.Sprintf("%s, month %d: the portfolio's earned-rate base %.6g is not positive there (at most %g of the starting assets %.2f, collar_earned_base_share), so the collar cannot discount at the earned rate; use a scenario_column or curve discount", where, t+1, base, c.EarnedBaseShare, a)
				if c.NoEarnedBase == NoEarnedBaseBorrowingRate {
					why += ". A borrowing rate in the asset rules would let this month be discounted."
				}
				return nil, &unsettledError{reason: why, low: true}
			}
			g := 1 + rate
			df /= g
			if !(g > 0) || math.IsInf(g, 0) || !(df > 0) || math.IsInf(df, 0) {
				return nil, &unsettledError{reason: fmt.Sprintf("%s, month %d: the earned-rate discount factor %g is not a positive finite number, so the collar cannot discount at the earned rate; use a scenario_column or curve discount", where, t+1, df)}
			}
			d[t] = df
		}
		return d, nil
	}
	if c.fixed == nil || b >= len(c.fixed) || k >= len(c.fixed[b]) {
		return nil, errors.New("assets: collar: the discount was not prepared for the scenario set")
	}
	if len(c.fixed[b][k]) < n {
		return nil, fmt.Errorf("assets: collar discount: %d months of factors for a %d-month projection", len(c.fixed[b][k]), n)
	}
	return c.fixed[b][k][:n], nil
}

// DiscountFactors are segment b's (an index into a subgroup's segments, 0
// for one) scenario k's (an index into the set) discount factors on the
// collar's discount, to the end of each month t of the projection r from
// the valuation date: the path the collar discounts its deficiencies at,
// read at the answer by the exclusion tests' PV of benefits (US3b; VM-20
// 6.A.2.a.iii, "the same path of discount rates as used for a").
func (c *Collar) DiscountFactors(b, k int, r *Result) ([]float64, error) { return c.factors(b, k, r) }

// GPVAD is the discounted negative asset value of projection r of
// scenario k (an index into the set), unfloored: the greatest over all
// months, or the last month with Observation end.
// It is the collar's GPVAD_k as it stands (VB01_12d: no floor per scenario).
func (c *Collar) GPVAD(k int, r *Result) (float64, error) {
	g, _, err := c.gpvadSegments(k, []int{0}, []*Result{r})
	return g, err
}

// gpvadSegments is scenario k's GPVAD over the projections rs of the
// segments segs (rs[i] is segment segs[i]'s): the greatest, over months t,
// of the sum over them of each one's discounted −V(t) at its own discount
// path (VM-20 5.B.1–2, VM-22 3.F.5.a), and the month t+1 it is at (the
// first such). With Observation end, only the last month is observed.
// The one loop: a subgroup's sum, each segment's own (one
// segment) and GPVAD.
func (c *Collar) gpvadSegments(k int, segs []int, rs []*Result) (float64, int, error) {
	ds := make([][]float64, len(rs))
	n := -1
	for i, r := range rs {
		d, err := c.factors(segs[i], k, r)
		if err != nil {
			return 0, 0, err
		}
		ds[i] = d
		if n < 0 || len(d) < n {
			n = len(d)
		}
	}
	first := 0
	if c.Observation == ObserveEnd && n > 0 {
		first = n - 1
	}
	g, at := math.Inf(-1), 0
	for t := first; t < n; t++ {
		x := -c.at(rs[0], t) * ds[0][t]
		for b := 1; b < len(rs); b++ {
			x += -c.at(rs[b], t) * ds[b][t]
		}
		if m := max(g, x); m != g {
			at = t + 1
			g = m
		}
	}
	return g, at, nil
}

// segmentsStart is the segments' starting assets A on the collar's basis
// (the sum of each segment's), every scenario of a segment from the same
// value, or why they do not.
func (c *Collar) segmentsStart(rs [][]*Result) (float64, error) {
	var a float64
	for b, seg := range rs {
		ab := c.start(seg[0])
		for k, r := range seg[1:] {
			if v := c.start(r); !(math.Abs(v-ab) <= collarStartTolerance*max(1, math.Abs(ab))) {
				what := ""
				if len(rs) > 1 {
					what = fmt.Sprintf("block %d of the subgroup: ", b+1)
				}
				return 0, &unsettledError{reason: fmt.Sprintf("%sscenario %d of the set starts from %.6f, scenario 1 from %.6f: the collar's starting assets are one number for the set, so every scenario must start from the same portfolio value", what, k+2, v, ab)}
			}
		}
		if b == 0 {
			a = ab
		} else {
			a += ab
		}
	}
	return a, nil
}

// deficiencies are A and, by scenario, GPVAD_k (unfloored) and its month,
// over the segments (rs by segment, then scenario).
func (c *Collar) deficiencies(rs [][]*Result) (a float64, gpvad []float64, months []int, err error) {
	if c.noBook != "" {
		return 0, nil, nil, &unsettledError{reason: c.noBook}
	}
	if a, err = c.segmentsStart(rs); err != nil {
		return 0, nil, nil, err
	}
	n := len(rs[0])
	gpvad, months = make([]float64, n), make([]int, n)
	at := make([]*Result, len(rs))
	all := make([]int, len(rs)) // every segment, in order
	for b := range all {
		all[b] = b
	}
	for k := range n {
		for b := range rs {
			at[b] = rs[b][k]
		}
		if gpvad[k], months[k], err = c.gpvadSegments(k, all, at); err != nil {
			return 0, nil, nil, err
		}
	}
	return a, gpvad, months, nil
}

// floored is the scenario reserves A + GPVAD_k, each floored at Floor when
// it is set.
func (c *Collar) floored(a float64, g []float64) []float64 {
	per := make([]float64, len(g))
	for k, x := range g {
		per[k] = a + x
		if c.Floor != nil {
			per[k] = max(per[k], *c.Floor)
		}
	}
	return per
}

// Value is the root finder's value (see Collar). The reserve is taken as
// A + the statistic of the GPVAD_k, which is the statistic of the
// R_k = A + GPVAD_k (none and cte move with a constant); with a floor, the
// statistic of the floored R_k.
func (c *Collar) Value(rs []*Result, _ [][]float64) (float64, error) {
	return c.valueSegments([][]*Result{rs})
}

func (c *Collar) valueSegments(rs [][]*Result) (float64, error) {
	a, r, err := c.reserveAt(rs)
	if err != nil {
		return 0, err
	}
	a, r = a-c.PIMR, r-c.PIMR // both less the allocated PIMR
	switch lo, hi := c.bounds(r); {
	case a < lo:
		return a - lo, nil
	case a > hi:
		return a - hi, nil
	}
	return 0, nil // within the collar
}

// reserveAt is A and the reserve R it produces.
func (c *Collar) reserveAt(rs [][]*Result) (a, r float64, err error) {
	a, g, _, err := c.deficiencies(rs)
	if err != nil {
		return 0, 0, err
	}
	if c.Floor != nil {
		r, _, err = c.Statistic.of(c.floored(a, g))
		return a, r, err
	}
	d, _, err := c.Statistic.of(g)
	if err != nil {
		return 0, 0, err
	}
	return a, a + d, nil
}

// Explain is each scenario's reserve R_k (floored, with a floor); the
// binding scenario is the largest's (for cte, the worst in the tail).
func (c *Collar) Explain(rs []*Result) Binding { return c.explainSegments([][]*Result{rs}) }

func (c *Collar) explainSegments(rs [][]*Result) Binding {
	a, g, _, err := c.deficiencies(rs)
	if err != nil {
		return Binding{}
	}
	per := c.floored(a, g)
	_, i, _ := c.Statistic.of(per)
	return Binding{Scenario: i, Value: per[i], PerScenario: per}
}

// scenarioReserves are each scenario's values at the answer (rs by
// segment, then scenario), and, across several segments, each segment's
// own: its starting assets plus its own GPVAD (floored at nothing: the
// floor is the subgroup's), nil for one segment.
func (c *Collar) scenarioReserves(rs [][]*Result) ([]ScenarioReserve, [][]ScenarioReserve) {
	a, g, months, err := c.deficiencies(rs)
	if err != nil {
		return nil, nil
	}
	per := c.floored(a, g)
	out := make([]ScenarioReserve, len(g))
	for k := range g {
		out[k] = ScenarioReserve{Reserve: per[k], Unfloored: a + g[k], GPVAD: g[k], Month: months[k]}
	}
	if len(rs) == 1 {
		return out, nil
	}
	own := make([][]ScenarioReserve, len(rs))
	for b, seg := range rs {
		ab := c.start(seg[0])
		own[b] = make([]ScenarioReserve, len(seg))
		for k, r := range seg {
			gb, m, err := c.gpvadSegments(k, []int{b}, []*Result{r})
			if err != nil {
				return out, nil
			}
			own[b][k] = ScenarioReserve{Reserve: ab + gb, Unfloored: ab + gb, GPVAD: gb, Month: m}
		}
	}
	return out, own
}

func (c *Collar) stated() (float64, bool) {
	if c.Amount == nil {
		return 0, false
	}
	return *c.Amount, true
}

func (c *Collar) startOf(r *Result) float64 { return c.start(r) }

func (*Collar) startsAtOne() bool { return true }

func (c *Collar) reserve(rs []*Result) (float64, error) { return c.reserveSegments([][]*Result{rs}) }

func (c *Collar) reserveSegments(rs [][]*Result) (float64, error) {
	_, r, err := c.reserveAt(rs)
	return r, err
}

func (c *Collar) startSegments(rs [][]*Result) float64 {
	var a float64
	for b, seg := range rs {
		if b == 0 {
			a = c.start(seg[0])
		} else {
			a += c.start(seg[0])
		}
	}
	return a
}

func (c *Collar) checkSettled(rs []*Result) string { return c.checkSettledSegments([][]*Result{rs}) }

func (c *Collar) checkSettledSegments(rs [][]*Result) string {
	a, r, err := c.reserveAt(rs)
	var ue *unsettledError
	if errors.As(err, &ue) {
		return ue.reason
	}
	if err != nil {
		return err.Error()
	}
	if c.Amount != nil || c.within(a, r) {
		return ""
	}
	if c.PIMR != 0 {
		lo, hi := c.bounds(r - c.PIMR)
		return fmt.Sprintf("the starting assets %.2f less the allocated interest maintenance reserve %.2f are not between %.2f and %.2f, the collar about the reserve %.2f they produce less it", a, c.PIMR, lo, hi, r)
	}
	if c.factorsGiven() || c.UpperAtLeast != nil {
		lo, hi := c.bounds(r)
		return fmt.Sprintf("the starting assets %.2f are not between %.2f and %.2f, the collar about the reserve %.2f they produce", a, lo, hi, r)
	}
	return fmt.Sprintf("the starting assets %.2f are not within %g of the reserve %.2f they produce", a, c.Width, r)
}

func (c *Collar) explainReason(rs []*Result, _ [][]float64) string {
	return c.explainReasonSegments([][]*Result{rs})
}

func (c *Collar) explainReasonSegments(rs [][]*Result) string {
	a, r, err := c.reserveAt(rs)
	if err != nil {
		return fmt.Sprintf("starting assets %.2f", c.startSegments(rs))
	}
	return fmt.Sprintf("starting assets %.2f, reserve %.2f", a, r)
}

// SolveKey is a solve's text in a solve node's key: the target (its Key,
// when it has one: the collar's discount choice) and the asset overlay's
// SHA-256 ("none" without one). It is never in an LCF key: neither changes
// a liability cash flow.
func SolveKey(t SetTarget, ov *Overlay) string {
	target := t.Name()
	if k, ok := t.(interface{ Key() string }); ok {
		target = k.Key()
	}
	switch s := t.(type) {
	case Sufficiency:
		target += fmt.Sprintf(" held %s statistic %s", strconv.FormatFloat(s.Held, 'g', -1, 64), s.Statistic)
		if s.Tolerance > 0 {
			target += " tolerance " + strconv.FormatFloat(s.runOffTol(), 'g', -1, 64)
		}
	case RunOffSet:
		target += " statistic max"
		if s.Tolerance > 0 {
			target += " tolerance " + strconv.FormatFloat(s.runOffTol(), 'g', -1, 64)
		}
	}
	overlay := "none"
	if ov != nil {
		overlay = ov.SHA256()
	}
	return fmt.Sprintf("solve %s\nasset_overlay %s\n", target, overlay)
}

// runOffProbe is one trial of runOffGrid: whether every month up to the
// last liability cash flow is funded to the cent (runOffCashFunded), the
// target's value (the shortfall, negative, or the terminal assets), and the
// month whose cash is lowest when it is not funded.
type runOffProbe struct {
	funded bool
	value  float64
	month  int
}

// runOffGridIn is what runOffGrid searches: the bracket (unfunded at Lo,
// funded at Hi), the told tolerance, the index of the last liability cash
// flow, the starting assets per unit of scale (perScale, a projection of
// no months), one trial (probe), and the search to use when the portfolio
// has no starting assets to measure by (fallback). start, when above 0, is
// a coupled block's previous answer for the scenario (RunOffSet.Start).
type runOffGridIn struct {
	bracket numeric.Bracket
	tol     float64
	last    int
	start   float64
	// seeded: the bracket's funded end is a trial already made (the warm
	// start's), which the secant starts from; probing it again projects
	// nothing.
	seeded   bool
	perScale func() (float64, error)
	probe    func(s float64) (runOffProbe, error)
	fallback func() (numeric.RootResult, error)
}

// runOffGrid is the run-off search under a told tolerance of a cent or
// more: it locates the required starting assets to within the tolerance,
// and every month of the answer is funded to the cent whatever the
// tolerance. The grid's step is the scale that adds the tolerance in
// starting assets (the holdings', fixed across a coupled block's passes).
// The answer is the smallest funded scale on the grid; when its terminal
// assets are above the tolerance and the grid point below it fails in the
// last liability month (the terminal binds), the step is halved toward that
// point until they are within it; when the point below fails in an earlier
// month, cash funding binds and the surplus stays. Trials are secant steps
// snapped to the grid, a bisection after two on the same side, and the
// search ends only on adjacent points, so the answer depends on which grid
// points are funded, not on the path to it: a coupled block's earned-rate
// loop does not see it move within the tolerance from pass to pass.
//
// A previous answer (start) is kept when it still meets the target: funded
// in every month, the scale one step (the tolerance in starting assets)
// below it not funded, and its terminal assets within the tolerance or that
// lower scale failing before the last liability month. A kept answer is
// within the tolerance of the required assets like any other; it stays
// while the requirement moves within a step, so the loop settles sooner.
// Otherwise its two trials narrow the bracket.
func runOffGrid(in runOffGridIn) (numeric.RootResult, error) {
	a1, err := in.perScale()
	if err != nil {
		return numeric.RootResult{}, err
	}
	if !(a1 > 0) || math.IsInf(a1, 0) {
		return in.fallback()
	}
	it := 0
	probe := func(s float64) (runOffProbe, error) {
		it++
		return in.probe(s)
	}
	h := in.tol / a1
	lo, hi := math.Floor(in.bracket.Lo/h), math.Ceil(in.bracket.Hi/h)
	if p := in.start; p > h && !math.IsInf(p, 0) {
		pp, err := probe(p)
		if err != nil {
			return numeric.RootResult{Iterations: it}, err
		}
		if pp.funded {
			below, err := probe(p - h)
			if err != nil {
				return numeric.RootResult{Iterations: it}, err
			}
			if !below.funded && (pp.value <= in.tol || below.month != in.last) {
				return numeric.RootResult{X: p, Iterations: it, Settled: true}, nil
			}
			hi = min(hi, math.Ceil(p/h))
			if !below.funded {
				lo = max(lo, math.Floor((p-h)/h))
			}
		} else {
			lo = max(lo, math.Floor(p/h))
		}
		if lo >= hi { // a scale the bracket's ends do not agree with: search it whole
			lo, hi = math.Floor(in.bracket.Lo/h), math.Ceil(in.bracket.Hi/h)
		}
	}
	var loP, hiP runOffProbe
	loSeen, hiSeen := false, false
	// The secant runs through the last two trials (on the unfunded side the
	// shortfall is close to linear in the scale, so two trials there point
	// at the boundary), snapped to the grid inside the bracket; a bisection
	// when it cannot, or when the bracket has not halved in two trials.
	var x1, f1, x2, f2 float64
	n := 0
	if hb := in.bracket.Hi / h; in.seeded && hb > lo && hb <= hi {
		p, err := in.probe(in.bracket.Hi) // not a trial: already projected
		if err != nil {
			return numeric.RootResult{Iterations: it}, err
		}
		if p.funded {
			x2, f2, n = hb, p.value, 1
		}
	}
	w0, w1 := hi-lo, hi-lo
	for hi-lo > 1 {
		if it >= runOffFundingMaxIter {
			return numeric.RootResult{X: hi * h, Iterations: it, Reason: fmt.Sprintf("did not settle in %d trials on the tolerance's grid", it)}, nil
		}
		k := math.Floor(lo + (hi-lo)/2)
		if n >= 2 && f1 != f2 && !(n > 3 && hi-lo > w0/2) {
			if x := x2 - f2*(x2-x1)/(f2-f1); x > lo && x < hi && !math.IsNaN(x) {
				k = min(max(math.Round(x), lo+1), hi-1)
			}
		}
		w0, w1 = w1, hi-lo
		p, err := probe(k * h)
		if err != nil {
			return numeric.RootResult{Iterations: it}, err
		}
		x1, f1, x2, f2 = x2, f2, k, p.value
		n++
		if p.funded {
			hi, hiP, hiSeen = k, p, true
		} else {
			lo, loP, loSeen = k, p, true
		}
	}
	loS, hiS := lo*h, hi*h
	if !hiSeen {
		if hiP, err = probe(hiS); err != nil {
			return numeric.RootResult{Iterations: it}, err
		}
		if !hiP.funded {
			return numeric.RootResult{X: hiS, Iterations: it, Reason: "the bracket's funded end is not funded on the tolerance's grid"}, nil
		}
	}
	if hiP.value > in.tol && !loSeen && loS > 0 {
		if loP, err = probe(loS); err != nil {
			return numeric.RootResult{Iterations: it}, err
		}
		loSeen = true
	}
	// The terminal binds: halve toward the unfunded point until the
	// terminal assets are within the tolerance.
	for hiP.value > in.tol && loSeen && loP.month == in.last && it < runOffFundingMaxIter {
		mid := loS + (hiS-loS)/2
		if !(mid > loS && mid < hiS) {
			break
		}
		p, err := probe(mid)
		if err != nil {
			return numeric.RootResult{Iterations: it}, err
		}
		if p.funded {
			hiS, hiP = mid, p
		} else {
			loS, loP = mid, p
		}
	}
	return numeric.RootResult{X: hiS, Iterations: it, Settled: true}, nil
}
