package runner

// The asset pool's earned rate as a crediting source: crediting method
// earned (FDA, UL, ISWL) on asset_portfolio financials, and earned_rate:
// portfolio (an FIA's or IUL's fixed strategy declared rate and a renewal's
// option budget). Both read the one path below (readsPool). The statements project the pool after the
// lines, from their cash flows, so a line that reads the pool's earned rate
// is solved as a fixed point over the run, not inside the month loop:
//
//  1. Pass 1 projects every line, those reading the earned rate on a
//     starting guess: the scenario's 5-year rate moved to the pool's book
//     yield at the valuation date (the book yield, flat, when the pool reads
//     no interest rate scenario or it has no 5y tenor); then the statements
//     project the pool on the lines' cash flows.
//  2. Each later pass projects the lines reading the earned rate again on
//     the pool's earned rate path of the pass before, reusing the other
//     lines' pass-1 results, and projects the pool again.
//  3. The run settles at the first pass (from the second) in which no
//     month's earned rate moves by more than earnedTolerance from the pass
//     before, and keeps that pass's results. A scenario still moving after
//     maxEarnedPasses keeps its last pass's results, and is flagged
//     (not_settled) in the run log, run_inputs.csv and
//     earned_rate_solve.csv; the run goes on. A scenario whose pool's
//     base runs out (checkBase) fails alone in a run of several
//     (failed: no results, left out of the files across scenarios); a
//     single run stops.
//  4. The passes project the reading lines with no output folder; their
//     outputs are written once, from the pass the solve ended on
//     (earnedPass.outputs).
//
// The paths the lines read (projection.Engine.SetEarnedPath) are, at time
// index 0 (a term or policy year starting in projection month 1), the
// pool's book yield at the valuation date (assets.Config.BookYield), and at
// t ≥ 1 the pool's earned rate in projection month t, the month before,
// annualised: net (net investment income plus recognised realised gains
// and losses) or gross (interest income, amortisation and cash interest
// less borrowing cost), each over the bonds' book value plus accrued
// interest plus positive cash at the start of the month
// (assets.Result.CreditingRate). Both come from the same pool result; the
// run settles when neither moves. asset_cashflows.csv's earned_rate keeps
// its own definition. Each scenario of a multi-scenario run, and each
// sensitivity, is solved on its own.
//
// With structure (declared, or a deal with assets; VB01_4e, decision D11)
// the pool is the line's block's segment: each segment is projected with
// its own blocks' liabilities (segments.go, financials/segments.go), a line
// reads its segment's path, starting from that segment's book yield, and a
// pass projects every segment once. The run settles when no segment's
// path moves by more than earnedTolerance; with more than one segment,
// earned_rate_solve.csv has a segment column and a row per segment, and a
// pool's base running out names its segment.

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// earnedTolerance is the most a month's earned rate (annual) may move
// between two passes for the run to settle: one basis point. A variable
// only so a test can make a run that never settles.
var earnedTolerance = 0.0001

// EarnedTolerance sets earnedTolerance for a test of another package
// (reporting/compile: a stressed block solve that does not settle) and
// returns the value before. Never called outside tests.
func EarnedTolerance(tol float64) (was float64) {
	was, earnedTolerance = earnedTolerance, tol
	return was
}

// earnedGroup is the pool the earned rate is read from without structure:
// the company total's (ALL). With structure (VB01_4e), a line reads its
// block's segment's projection instead (earnedPass.segments).
const earnedGroup = projection.TotalGroup

const (
	// maxEarnedPasses is the most passes a run takes to settle.
	maxEarnedPasses = 20
	// guessTenor is the scenario tenor the starting guess follows.
	guessTenor = "5y"
)

// earnedPass is one pass of the solve, for one scenario (0 in a single
// run): the earned rate path the lines read, and which lines read it.
type earnedPass struct {
	pass int // 1, 2, ...
	// paths are the net and gross paths the lines read this pass, by
	// segment ("" for the company pool, without structure; VB01_4e), in
	// order; a segment's is missing in pass 1 until a line of it asks.
	paths map[string]*earnedRates
	order []string
	// segments are the run's segments (nil without structure): a line
	// reads its block's segment's path.
	segments *segmentSet
	fin      *financials.Config
	months   int
	reads    map[string]bool          // the lines that read the path
	logs     map[string]*bytes.Buffer // this pass's run log of each line that reads it
	// status is how the solve ended: earnedSettled or earnedNotSettled
	// (solveEarned).
	status string
	// results are each reading line's results in the latest pass, and
	// writing is set once the solve has ended, for the pass that writes
	// their outputs (outputs).
	results map[string]*lineResult
	writing bool
}

// earnedApplied, set by a test, sees each path a line is given: the line,
// its segment ("" without structure) and the net path.
var earnedApplied func(line, segment string, net []float64)

// earnedRates are the net and gross earned rate paths of a pool.
type earnedRates struct{ net, gross []float64 }

// The statuses of a scenario's solve in earned_rate_solve.csv.
const (
	earnedSettled    = "settled"
	earnedNotSettled = "not_settled"
	earnedFailed     = "failed" // the pool's base ran out (poolRanOut): no results
)

// earnedSolve is one row of earned_rate_solve.csv: how the earned rate
// solve of a scenario (0 in a single run) of a sensitivity ("" for the
// base run) ended, after passes, with the largest move in the last pass
// and its projection month.
type earnedSolve struct {
	sensitivity string
	scenario    int
	segment     string // with more than one segment (VB01_4e), else ""
	passes      int
	move        float64
	month       int
	status      string
}

// solve records a scenario's earned rate solve for earned_rate_solve.csv.
func (r *runInputs) solve(s earnedSolve) {
	if r = r.root(); r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.solves = append(r.solves, s)
}

// flagged is the number of solves recorded that did not settle, and that
// failed.
func (r *runInputs) flagged() (notSettled, failed int) {
	if r == nil {
		return 0, 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.solves {
		switch s.status {
		case earnedNotSettled:
			notSettled++
		case earnedFailed:
			failed++
		}
	}
	return notSettled, failed
}

// earnedSolveFile is earned_rate_solve.csv's name, at the run's root.
const earnedSolveFile = "earned_rate_solve.csv"

// writeSolves writes earned_rate_solve.csv into dir when some line read the
// earned rate (a solve was recorded): one row per scenario, and per
// sensitivity × scenario, solved, in the order solved. The scenario is
// blank in a single run.
func (r *runInputs) writeSolves(dir string) error {
	if r == nil || dir == "" {
		return nil
	}
	r.mu.Lock()
	solves := slices.Clone(r.solves)
	r.mu.Unlock()
	if len(solves) == 0 {
		return nil
	}
	head := []string{"sensitivity", "scenario", "passes", "largest_move", "month", "status"}
	segment := slices.ContainsFunc(solves, func(s earnedSolve) bool { return s.segment != "" })
	if segment {
		head = slices.Insert(head, 2, "segment")
	}
	return writeCSV(filepath.Join(dir, earnedSolveFile), head, func(w *csv.Writer) error {
		for _, s := range solves {
			sc, move, month := "", "", ""
			if s.scenario != 0 {
				sc = strconv.Itoa(s.scenario)
			}
			if s.month > 0 {
				move, month = strconv.FormatFloat(s.move, 'f', 10, 64), strconv.Itoa(s.month)
			}
			row := []string{s.sensitivity, sc, strconv.Itoa(s.passes), move, month, s.status}
			if segment {
				row = slices.Insert(row, 2, s.segment)
			}
			w.Write(row)
		}
		return nil
	})
}

// warnSolves is the run's final warning line when some scenario's earned
// rate solve did not settle or failed: the counts and the file to look at
// (out, the run's output folder, "" for none).
func (r *runInputs) warnSolves(w io.Writer, out string) {
	notSettled, failed := r.flagged()
	if notSettled+failed == 0 {
		return
	}
	scenarios := func(n int) string {
		if n == 1 {
			return "1 scenario"
		}
		return strconv.Itoa(n) + " scenarios"
	}
	var parts []string
	if notSettled > 0 {
		parts = append(parts, scenarios(notSettled)+" did not settle")
	}
	if failed > 0 {
		parts = append(parts, scenarios(failed)+" failed (the asset pool ran out)")
	}
	where := "earned_rate_solve.csv (written with -out)"
	if out != "" {
		where = filepath.Join(out, earnedSolveFile)
	}
	fmt.Fprintf(w, "\nwarning     earned rate: %s; see %s and the run log\n", strings.Join(parts, ", "), where)
}

func newEarnedPass(fin *financials.Config, months int, segments *segmentSet) *earnedPass {
	return &earnedPass{pass: 1, paths: map[string]*earnedRates{}, segments: segments, fin: fin, months: months, reads: map[string]bool{},
		logs: map[string]*bytes.Buffer{}, results: map[string]*lineResult{}}
}

// segmentOf is the segment whose path a line reads: "" without structure.
func (ep *earnedPass) segmentOf(line string) string {
	if ep.segments == nil {
		return ""
	}
	return ep.segments.segmentOf(line)
}

// pool is the holdings of segment seg ("": the company pool) on the
// pass' scenario.
func (ep *earnedPass) pool(seg string) (*assets.Config, error) {
	if ep.fin == nil || ep.fin.Assets == nil {
		return nil, errPortfolioNoPool
	}
	if ep.segments == nil {
		return ep.fin.Assets, nil
	}
	p := ep.segments.pool(seg)
	if p == nil {
		return nil, fmt.Errorf("segment %s holds none of the run's asset portfolios", seg)
	}
	return p.assetsFor(ep.fin)
}

// readsIn are the lines reading segment seg's path.
func (ep *earnedPass) readsIn(seg string) map[string]bool {
	if ep.segments == nil {
		return ep.reads
	}
	out := map[string]bool{}
	for l := range ep.reads {
		if ep.segmentOf(l) == seg {
			out[l] = true
		}
	}
	return out
}

// outputs is where a line projects in this pass, for its output folder dir
// ("" for none), when it reads the pool's earned rate (reads): the passes
// of the solve project with no output folder; once it has ended (writing),
// a line whose files are streamed while it projects (streams) projects
// once more on the path it ended on, into dir, and any other line's files
// are written now from its kept results, which it returns (kept). A line
// that reads no earned rate projects into dir.
func (ep *earnedPass) outputs(o Options, sh shared, pl *preparedLine, reads bool, dir string) (projectDir string, kept *lineResult, err error) {
	switch {
	case !reads:
		return dir, nil, nil
	case !ep.writing:
		return "", nil, nil
	}
	k := ep.results[pl.line.Name]
	if k == nil {
		k = &lineResult{}
	}
	if dir == "" {
		return "", k, nil
	}
	if pl.streams(o) {
		return dir, nil, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", nil, err
	}
	if pl.plan == nil { // a file from an earlier run, as project drops it
		if err := os.Remove(filepath.Join(dir, "rejected_records.csv")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", nil, err
		}
	}
	return "", k, pl.writeLine(o, sh, dir, k)
}

// keyPath is the path line, reading the pool's earned rate, is keyed by
// in this pass (lcfKey.Earned): its segment's (segmentOf; the company
// pool's without structure) net path, then gross path; nil before the
// pass has a path for that segment (apply sets it).
func (ep *earnedPass) keyPath(line string) []float64 {
	if ep == nil {
		return nil
	}
	p := ep.paths[ep.segmentOf(line)]
	if p == nil || p.net == nil {
		return nil
	}
	return append(slices.Clone(p.net), p.gross...)
}

// iterating reports whether some line read the path.
func (ep *earnedPass) iterating() bool { return len(ep.reads) > 0 }

// apply gives the line's engine the pass' path when the line reads the
// pool's earned rate, and reports whether it does.
func (ep *earnedPass) apply(name string, pl *preparedLine) (bool, error) {
	if !readsPool(pl.basis, ep.fin) {
		return false, nil
	}
	seg := ep.segmentOf(name)
	if ep.segments != nil && seg == "" {
		return false, fmt.Errorf("line %s reads the asset pool's earned rate, and its block has no segment: give the block a segment (blocks.yaml)", name)
	}
	p := ep.paths[seg]
	if p == nil {
		a, err := ep.pool(seg)
		if err != nil {
			return false, err
		}
		g := earnedGuess(a, ep.months)
		p = &earnedRates{g, g}
		ep.paths[seg] = p
		ep.order = append(ep.order, seg)
	}
	ep.reads[name] = true
	if earnedApplied != nil {
		earnedApplied(name, seg, p.net)
	}
	return true, pl.engine.SetEarnedPath(p.net, p.gross)
}

// log is the run log of the line's projection in this pass, kept until
// the run settles (flush).
func (ep *earnedPass) log(name string) io.Writer {
	b := &bytes.Buffer{}
	ep.logs[name] = b
	return b
}

// flush writes the settled pass' run log of each line that read the path,
// in run order.
func (ep *earnedPass) flush(w io.Writer, lines []projection.Line) {
	for _, l := range lines {
		if b := ep.logs[l.Name]; b != nil {
			w.Write(b.Bytes())
		}
	}
}

// earnedGuess is pass 1's path: the pool's book yield at the valuation
// date at time index 0, moved with the scenario's 5-year rate after (flat
// when the pool reads no interest rate scenario, or it has no 5y tenor).
// A block's solve (assetsolve.go) applies the same rule to its segment's
// portfolio.
func earnedGuess(a *assets.Config, months int) []float64 {
	by := a.BookYield()
	out := make([]float64, months)
	for t := range out {
		out[t] = by
	}
	r := a.InterestRates
	if r == nil || a.Scenario < 1 || a.Scenario > len(r.Scenarios) {
		return out
	}
	k, err := scenarios.TenorIndex(r.Tenors, guessTenor)
	if err != nil {
		return out
	}
	sc := r.Scenarios[a.Scenario-1]
	r0 := sc.Rate(0, k)
	for t := range out {
		out[t] = by + sc.Rate(t, k) - r0
	}
	return out
}

// earnedPath is the net and gross paths the pool's projection r gives
// (see the top of this file), a being its holdings at the valuation date.
func earnedPath(a *assets.Config, r *assets.Result, months int) (net, gross []float64, err error) {
	if r == nil || r.Len() < months-1 {
		return nil, nil, errPortfolioNoPool
	}
	net, gross = earnedPathOf(r, a.BookYield(), months)
	return net, gross, nil
}

// earnedPathOf is the net and gross earned rate paths of the asset
// projection r over months (r runs at least months−1 months): bookYield,
// the portfolio's book yield at the valuation date, at time index 0, and at
// t ≥ 1 r's crediting rate in projection month t, annualised. earnedPath
// reads it from the pool behind the statements; a block's solve
// (assetsolve.go) from its segment's projection.
func earnedPathOf(r *assets.Result, bookYield float64, months int) (net, gross []float64) {
	net, gross = make([]float64, months), make([]float64, months)
	net[0] = bookYield
	gross[0] = net[0]
	for t := 1; t < months; t++ {
		n, _ := r.CreditingRate(t-1, false)
		g, _ := r.CreditingRate(t-1, true)
		net[t], gross[t] = math.Pow(1+n, 12)-1, math.Pow(1+g, 12)-1
	}
	return net, gross
}

// largestMove is the largest move between two paths and the projection
// month it is in (time index t is month t+1).
func largestMove(a, b []float64) (move float64, month int) {
	for t := range a {
		if d := math.Abs(a[t] - b[t]); d > move || month == 0 {
			move, month = d, t+1
		}
	}
	return move, month
}

// readsPool reports whether a line on basis reads the asset pool's earned
// rate under the financials fin: an FIA's or IUL's earned_rate: portfolio,
// or a crediting earned_rate on asset_portfolio financials. A crediting
// earned_rate on NIER financials reads the flat NIER, set when the line is prepared.
func readsPool(basis *assumptions.Basis, fin *financials.Config) bool {
	return basis.ReadsPortfolio() || basis.ReadsEarnedRate() && fin != nil && fin.InvestmentIncome == financials.IncomeAssetPortfolio
}

// errPortfolioNoPool is a line reading the pool's earned rate in a run
// whose statements project no asset pool (checkPortfolioSource catches it
// at load).
var errPortfolioNoPool = errors.New("the line reads the asset pool's earned rate (earned_rate: portfolio, of a strategy, or of a crediting rate on asset_portfolio financials), and the statements project no asset pool")

// checkPortfolioSource is the load check of a line whose strategies read
// the asset pool's earned rate: the projection must select an asset pool
// and the statements must earn its income (investment_income:
// asset_portfolio).
func checkPortfolioSource(sh shared, basis *assumptions.Basis) error {
	what := "earned_rate: portfolio reads the asset pool's earned rate"
	if !basis.ReadsPortfolio() {
		what = "a crediting earned_rate on asset_portfolio financials reads the asset pool's earned rate"
	}
	fin := sh.finCfg
	switch {
	case fin == nil:
		return fmt.Errorf("%s, so give financials with investment_income: %s (not -financials none)", what, financials.IncomeAssetPortfolio)
	case fin.InvestmentIncome != financials.IncomeAssetPortfolio:
		return fmt.Errorf("%s, but the financials' investment_income is %s: use %s, on the projection's asset pool", what, fin.InvestmentIncome, financials.IncomeAssetPortfolio)
	case fin.Assets == nil:
		return fmt.Errorf("%s, but the projection has no asset pool: name its holdings in asset_portfolios", what)
	}
	return nil
}

// checkBase fails a pool whose crediting base (assets.Result.
// CreditingBase) is at most 0 in a month t whose earned rate a reading line
// reads: one with policies in force at the start of month t+1 (the rate is
// read by the periods starting then). There is no fallback rate.
//
// seg names the segment whose pool it is ("" for the company pool).
func checkBase(r *assets.Result, company projection.RunResult, reads map[string]bool, sc, months int, seg string) error {
	for t := 0; t+1 < months && t < r.Len(); t++ {
		if r.CreditingBase(t) > 0 {
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(reads)) {
			g := company.Groups[name]
			if g == nil || t+1 >= len(g.InForce) || g.InForce[t+1] <= 0 {
				continue
			}
			in := ""
			if sc != 0 {
				in = fmt.Sprintf(" in scenario %d", sc)
			}
			if seg != "" {
				return &poolRanOut{fmt.Errorf("line %s reads segment %s's earned rate, and%s segment %s's base (book value, accrued interest and positive cash) is %s at the start of projection month %d, with the line's policies in force after it: the earned rate has no base, and there is no fallback rate. Give the segment assets for the horizon (a reinvestment strategy, or a shorter horizon)",
					name, seg, in, seg, strconv.FormatFloat(r.CreditingBase(t), 'f', 2, 64), t+1), 0, ""}
			}
			return &poolRanOut{fmt.Errorf("line %s reads the asset pool's earned rate, and%s the pool's base (book value, accrued interest and positive cash) is %s at the start of projection month %d, with the line's policies in force after it: the earned rate has no base, and there is no fallback rate. Give the pool assets for the horizon (a reinvestment strategy, or a shorter horizon)",
				name, in, strconv.FormatFloat(r.CreditingBase(t), 'f', 2, 64), t+1), 0, ""}
		}
	}
	return nil
}

// poolRanOut is checkBase's error: the pool's base ran out in a month a
// reading line reads, in the solve's pass pass. A multi-scenario run fails
// only that scenario (scenarioSet.run); a single run stops.
type poolRanOut struct {
	err  error
	pass int
	seg  string // the segment whose pool ran out, with more than one (VB01_4e)
}

func (e *poolRanOut) Error() string { return e.err.Error() }

// checkPoolCash looks for negative cash in the pool's projection with no
// cash.borrowing_rate (it borrows for nothing): an error when a line reads
// the earned rate (reads), else a warning in the run log and
// run_inputs.csv. It names the scenario (sc, 0 in a single run), the first
// month and the amount.
//
// a is the pool's holdings and seg the segment it is of ("" for the
// company pool).
func (sh shared) checkPoolCash(r *assets.Result, a *assets.Config, reads bool, sc int, seg string, w io.Writer) error {
	if r == nil || a == nil || a.Cash.BorrowingRate != nil {
		return nil
	}
	for t, c := range r.Cash {
		if c >= 0 {
			continue
		}
		in := ""
		if sc != 0 {
			in = fmt.Sprintf("scenario %d: ", sc)
		}
		pool, its := "the asset pool's", "the pool's"
		if seg != "" {
			pool, its = "segment "+seg+"'s", "segment "+seg+"'s"
		}
		msg := fmt.Sprintf("%s%s cash is negative (%s) at the end of projection month %d, and the strategy gives no cash.borrowing_rate, so it borrows at no cost", in, pool, strconv.FormatFloat(c, 'f', 2, 64), t+1)
		if reads {
			return fmt.Errorf("%s, and a line reads %s earned rate: give cash.borrowing_rate", msg, its)
		}
		fmt.Fprintf(w, "warning     %s: give cash.borrowing_rate\n", msg)
		sh.inputs.note("warning", msg)
		return nil
	}
	return nil
}

// checkEarnedIncome refuses a crediting earned_rate's income gross on NIER
// financials: the NIER is one given rate, with nothing to split into net
// and gross.
func checkEarnedIncome(fin *financials.Config, basis *assumptions.Basis) error {
	if fin == nil || fin.InvestmentIncome == financials.IncomeAssetPortfolio {
		return nil
	}
	for _, c := range basis.CreditingRules() {
		for _, src := range []scenarios.RateSource{c.Stub, c.Issue, c.Renewal} {
			if src.Portfolio && src.Gross {
				return fmt.Errorf("crediting earned_rate income gross: the financials' investment_income is %s, one given rate with no net and gross to choose between; remove income, or use %s", fin.InvestmentIncome, financials.IncomeAssetPortfolio)
			}
		}
	}
	return nil
}

// earnedNote is the run log's and run_inputs.csv's line on a settled
// solve: the passes and the largest move in the last.
func earnedNote(passes int, move float64, month int) string {
	return fmt.Sprintf("settled in %d passes; largest move in the last %.4f%% a year (month %d)", passes, 100*move, month)
}

// solveEarned runs project, a pass over the lines, until the asset pool's
// earned rate settles (see the top of this file), for scenario sc (0 in a
// single run) on fin. Each pass returns the company results and the
// statements; the settled pass' are returned, with the last pass. When
// some line reads the earned rate, each pass is logged to w and the
// settled solve recorded in run_inputs.csv.
func (sh shared) solveEarned(sc int, fin *financials.Config, w io.Writer, project func(ep *earnedPass) (projection.RunResult, []*financials.Statement, error)) (projection.RunResult, []*financials.Statement, *earnedPass, error) {
	months := sh.settings.RunConfig().HorizonMonths
	ep := newEarnedPass(fin, months, sh.segments)
	multi := sh.segments.multi()
	// segMove is a pool's next path and its largest move from this pass'.
	type segMove struct {
		seg   string
		a     *assets.Config
		r     *assets.Result
		next  *earnedRates
		move  float64
		month int
	}
	for {
		company, statements, err := project(ep)
		if err != nil || !ep.iterating() {
			return company, statements, ep, err
		}
		var moves []segMove
		for _, seg := range ep.order {
			m := segMove{seg: seg}
			if ep.segments == nil {
				m.a, m.r = fin.Assets, portfolioOf(statements, earnedGroup)
			} else {
				if m.a, err = ep.pool(seg); err != nil {
					return company, statements, ep, err
				}
				if sr := segmentResult(statements, seg); sr != nil {
					m.r = sr.Result
				}
			}
			next, nextGross, err := earnedPath(m.a, m.r, months)
			if err != nil {
				return company, statements, ep, err
			}
			m.next = &earnedRates{next, nextGross}
			moves = append(moves, m)
		}
		in, label := "", ""
		if sh.sensitivity != "" {
			label = "sensitivity " + sh.sensitivity + ", "
		}
		if sc != 0 {
			in = fmt.Sprintf("scenario %d: ", sc)
			label += fmt.Sprintf("scenario %d, ", sc)
		}
		move, month, at := 0.0, 0, ""
		for k := range moves {
			m := &moves[k]
			named := ""
			if ep.segments != nil {
				named = m.seg
			}
			if err := checkBase(m.r, company, ep.readsIn(m.seg), sc, months, named); err != nil {
				if ro, ok := err.(*poolRanOut); ok {
					ro.pass = ep.pass
					if multi {
						ro.seg = m.seg
					}
				}
				return company, statements, ep, err
			}
			cur := ep.paths[m.seg]
			m.move, m.month = largestMove(cur.net, m.next.net)
			if mv, mo := largestMove(cur.gross, m.next.gross); mv > m.move {
				m.move, m.month = mv, mo
			}
			if k == 0 || m.move > move {
				move, month = m.move, m.month
				if multi {
					at = ", segment " + m.seg
				}
			}
		}
		record := func(status string) {
			ep.status = status
			if !multi {
				sh.inputs.solve(earnedSolve{sh.sensitivity, sc, "", ep.pass, move, month, status})
				return
			}
			for _, m := range moves {
				sh.inputs.solve(earnedSolve{sh.sensitivity, sc, m.seg, ep.pass, m.move, m.month, status})
			}
		}
		if ep.pass == 1 {
			for _, m := range moves {
				seg := ""
				if multi {
					seg = ", segment " + m.seg + ","
				}
				fmt.Fprintf(w, "earned rate %spass 1%s on the starting guess (the pool's book yield %.4f%%, moving with the scenario's %s rate where the pool reads one); the pool's earned rate moved up to %.4f%% a year from it (month %d)\n",
					in, seg, 100*m.a.BookYield(), guessTenor, 100*m.move, m.month)
			}
		} else {
			fmt.Fprintf(w, "earned rate %spass %d: largest move %.4f%% a year (month %d)%s\n", in, ep.pass, 100*move, month, at)
			if move <= earnedTolerance {
				note := earnedNote(ep.pass, move, month)
				fmt.Fprintf(w, "earned rate %s%s\n", in, note)
				sh.inputs.note("earned_rate", label+note)
				record(earnedSettled)
				return company, statements, ep, nil
			}
		}
		if ep.pass == maxEarnedPasses {
			// Kept and flagged: the run goes on with the last pass's results.
			note := fmt.Sprintf("did not settle in %d passes; largest move %.4f%% a year (month %d)%s; results are the last pass's", ep.pass, 100*move, month, at)
			fmt.Fprintf(w, "earned rate %s%s\n", in, note)
			sh.inputs.note("earned_rate", label+note)
			record(earnedNotSettled)
			return company, statements, ep, nil
		}
		ep.pass++
		for _, m := range moves {
			ep.paths[m.seg] = m.next
		}
		ep.logs = map[string]*bytes.Buffer{}
	}
}
