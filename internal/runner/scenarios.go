package runner

// Multi-scenario runs. Options.Scenarios names the interest rate scenarios
// to run ("1-3,7", or "all"); each selected line is projected once per
// scenario and the lines are added up into company totals for each one.
//
// A line whose projection reads no interest rate scenario (today, any line
// that is not an FDA, UL or FIA naming an interest rate scenario file, or an
// FIA whose strategies read the index scenarios) gives the same results
// in every scenario, so it is projected once and those results go into
// every scenario's company totals.
//
// Output, under the output folder:
//
//	scenario_summary.csv       one row per scenario and line, and the company total
//	scenario_<n>/              company totals for scenario n, laid out as a single run's
//	scenario_<n>/<line>/       that line's results in scenario n (lines that read the scenarios)
//	<line>/                    the results of a line that reads no scenario, once

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// parseScenarios reads a scenario list (scenarios.ParseList), its errors
// prefixed with "scenarios: ".
func parseScenarios(spec string) (all bool, nums []int, err error) {
	if all, nums, err = scenarios.ParseList(spec); err != nil {
		return false, nil, fmt.Errorf("scenarios: %w", err)
	}
	return all, nums, nil
}

// scenarioList resolves a scenario list against the lines. When the
// projection names the scenarios (scenarios:), every line and the asset
// portfolio read its files: "all" is every scenario in them and the numbers
// must be in them, and a run in which nothing reads the scenarios gives a
// note, not an error. Otherwise (each line on its own deprecated scenario
// keys) "all" is every scenario in the lines' interest rate files, which
// must then have the same number; given numbers must be in every file. At
// least one line must read the scenarios, or every scenario would be the
// same.
func scenarioList(spec string, pls []*preparedLine, set projection.Settings) (nums []int, note string, err error) {
	if set.HasScenarios() {
		if nums, err = scenarios.ResolveList(spec, set.ScenarioCount(), set.ScenarioFile()); err != nil {
			return nil, "", fmt.Errorf("scenarios: %w", err)
		}
		return nums, "", nil // a run that reads none is warned of (unreadScenarios)
	}
	all, nums, err := parseScenarios(spec)
	if err != nil {
		return nil, "", err
	}
	var readers []*preparedLine
	for _, pl := range pls {
		if readsScenarios(pl) {
			readers = append(readers, pl)
		}
	}
	if len(readers) == 0 {
		return nil, "", errors.New("scenarios: no line in this run reads the interest rate scenarios, so every scenario would give the same results; leave scenarios blank")
	}
	if all {
		k := readers[0].engine.Scenarios()
		for _, pl := range readers[1:] {
			if pl.engine.Scenarios() != k {
				return nil, "", fmt.Errorf("scenarios: all is ambiguous: line %s has %d scenarios and line %s has %d; give the numbers to run",
					readers[0].line.Name, k, pl.line.Name, pl.engine.Scenarios())
			}
		}
		nums = make([]int, k)
		for i := range nums {
			nums[i] = i + 1
		}
		return nums, "", nil
	}
	var errs []error
	for _, pl := range readers {
		if top := maxOf(nums); top > pl.engine.Scenarios() {
			errs = append(errs, fmt.Errorf("line %s: scenario %d is not in %s (it has %d)",
				pl.line.Name, top, pl.engine.ScenarioFile(), pl.engine.Scenarios()))
		}
	}
	return nums, "", errors.Join(errs...)
}

// readsScenarios reports whether a line's results depend on the scenario:
// it reads the interest rate scenarios, or (an FIA or IUL) the index
// scenarios. On its own deprecated keys a line reads the interest rate
// scenarios when its basis names a file. On the projection's files, which
// every scenario-reading block is handed, it reads them when something
// takes a tenor: a crediting, MVA, dynamic lapse, dividend accumulation,
// loan or declared rate (Basis.ReadsScenario), or a modco treaty's rate; a
// line that reads none is projected once, as before.
func readsScenarios(pl *preparedLine) bool {
	if pl.engine.UsesIndexScenarios() {
		return true
	}
	if !pl.basis.ScenariosFromProjection {
		return pl.engine.UsesScenarios()
	}
	if !pl.engine.UsesScenarios() {
		return false
	}
	ts := pl.engine.Treaties()
	return pl.basis.ReadsScenario() || ts != nil && ts.ReadsScenario()
}

func maxOf(xs []int) int {
	m := 0
	for _, x := range xs {
		m = max(m, x)
	}
	return m
}

// runScenarios runs the lines once per scenario and adds them up into
// company totals for each (see the top of this file). It returns the
// company results of each scenario when keep is set (a sensitivity run
// reuses them).
func runScenarios(ctx context.Context, o Options, sh shared, lines []projection.Line, began time.Time, keep bool) (*scenarioResults, error) {
	w := o.Log
	var pls []*preparedLine
	for _, line := range lines {
		pl, err := prepareLine(line, sh)
		if err != nil {
			return nil, lineErr(line.Name, err)
		}
		pls = append(pls, pl)
	}
	nums, note, err := scenarioList(o.Scenarios, pls, sh.settings)
	if err != nil {
		return nil, err
	}
	if sh.sensitivity == "" {
		sh.inputs.setScenarios(nums)
	}
	if note != "" {
		fmt.Fprintf(w, "warning     %s\n", note)
	}
	if warn := unreadScenarios(sh.settings, slices.ContainsFunc(pls, readsScenarios), sh.finCfg); warn != "" {
		fmt.Fprintf(w, "warning     %s\n", warn)
	}
	if p := o.Progress; p != nil {
		p.Total.Store(p.Total.Load() * int64(len(nums))) // every scenario projects the records again
	}
	if fin := sh.finCfg; fin != nil && fin.Assets != nil {
		note, err := fin.Assets.CheckExternalScenarios(len(nums))
		if err != nil {
			return nil, err
		}
		if note != "" {
			fmt.Fprintf(w, "assets      %s\n", note)
		}
	}
	set := scenarioSet{out: o.Out, nums: nums, lines: lines, project: map[string]*preparedLine{}, periodStarts: pls[0].engine.PeriodStarts()}
	for _, pl := range pls {
		set.project[pl.line.Name] = pl
	}
	if err := o.startWriting(); err != nil {
		return nil, err
	}
	mode := keepNone
	if keep {
		mode = keepLines
		// With a disk store, every line goes through it (no monthly detail,
		// an output folder): the results kept are the store's, read back by
		// key (keptStored), and only their totals stay in memory.
		set.onDisk = sh.lcf != nil && sh.lcf.disk != nil && strings.TrimSpace(o.Detail) == "" && o.Out != ""
		need, err := checkKept(len(nums), pls, set.onDisk)
		if err != nil {
			return nil, err
		}
		sh.lcf.reserve(need) // the in-memory result store holds what is left of the in-flight limit
	}
	res, err := set.run(ctx, o, sh, mode)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(w, "\n%d lines, %d policies, %d scenarios in %s\n", len(lines), res.totals[0].Records, len(nums), time.Since(began).Round(time.Millisecond))
	if o.Out != "" {
		fmt.Fprintln(w, "wrote each scenario's results to", filepath.Join(o.Out, "scenario_<n>"), "and a summary by scenario to", filepath.Join(o.Out, "scenario_summary.csv"))
	}
	return res, nil
}

// scenarioSet is a multi-scenario run of a set of lines into one output
// folder: the lines in project are projected, and the others' results are
// taken from reuse (a sensitivity reuses the base run's).
type scenarioSet struct {
	out          string
	nums         []int
	lines        []projection.Line // every line, in run order
	project      map[string]*preparedLine
	reuse        *scenarioResults
	periodStarts []time.Time // every engine has the run's dates
	// onDisk is set when the run keeps its lines' results for the
	// sensitivities (keepLines) in the disk store: by key, not in memory.
	onDisk bool
}

// scenarioResults are a multi-scenario run's results.
type scenarioResults struct {
	nums   []int
	totals []*projection.Aggregate // the company total of each scenario
	// company holds each scenario's company results (every line and ALL),
	// and surplus its statements' end surplus by group, when kept: the
	// sensitivities reuse the lines' aggregates and summarise the rest. (A
	// scenario's statements, a few MB with assets, are not kept.)
	company      map[int]projection.RunResult
	surplus      map[int]map[string]float64
	reads        map[string]bool // whether a line's results depend on the scenario
	basisOf      map[string]*assumptions.Basis
	periodStarts []time.Time
	// info is each scenario's line reports (anchoring), by line.
	info map[int]map[string]*lineInfo
	// factors are each anchored line's anchoring factors by group, set on
	// the base run (its first scenario) and applied in every scenario and
	// sensitivity.
	factors map[string]map[string]float64
	// keys are, by scenario and line, the hash a line's result kept for
	// the sensitivities is filed under in the run's disk store (keptStored):
	// company then holds only its totals (summaryOnly). A line not there
	// keeps its aggregate in company.
	keys map[int]map[string]store.Hash
}

// keptRead, when set (by a test), is called with the run's store before
// each line result kept by key is read back from it (keptResult).
var keptRead func(s *lcfStore, h store.Hash, line string)

// keptResult is line's result in scenario sc as a sensitivity run kept it
// in the run's disk store (keptStored), read back by its key: its total and
// the base run's report of the line, as a reused line's. ok is false when
// the line is not kept by key (its aggregate is in company), and read is
// false when it is but its entry cannot be read back (gone, or corrupted:
// lcfStore.getHash logs that), a miss: the sensitivity projects the line
// again.
func (r *scenarioResults) keptResult(s *lcfStore, sc int, line string) (lr *lineResult, ok, read bool) {
	if r == nil {
		return nil, false, false
	}
	h := r.keys[sc][line]
	if h == "" {
		return nil, false, false
	}
	if keptRead != nil {
		keptRead(s, h, line)
	}
	got, _, found := s.getHash(h, line)
	if !found || got.res.Groups[projection.TotalGroup] == nil {
		return nil, true, false
	}
	total := got.res.Groups[projection.TotalGroup]
	return &lineResult{res: projection.RunResult{Groups: map[string]*projection.Aggregate{projection.TotalGroup: total}}, info: r.info[sc][line]}, true, true
}

// keepMode is what a scenario run keeps of each scenario's company results
// (scenarioResults.company and surplus) after writing them.
type keepMode int

const (
	keepNone    keepMode = iota // nothing: no sensitivity follows
	keepLines                   // the lines' aggregates, which the sensitivities reuse (the base run)
	keepSummary                 // the totals only, for the sensitivity summary (a sensitivity's own run)
)

func (set scenarioSet) run(ctx context.Context, o Options, sh shared, keep keepMode) (*scenarioResults, error) {
	w := o.Log
	nums := set.nums
	finCfg := sh.finCfg
	// The asset portfolio, if any, is projected on each scenario's curve:
	// check every scenario is in its file before projecting anything.
	finFor := map[int]*financials.Config{}
	if err := checkAssetScenarios(finCfg, set.project); err != nil {
		return nil, err
	}
	if finCfg != nil {
		for _, sc := range nums {
			c, err := finCfg.ForScenario(sc)
			if err != nil {
				return nil, err
			}
			finFor[sc] = c
		}
	}
	n := sh.settings.RunConfig().HorizonMonths
	periodStarts := set.periodStarts
	out := &scenarioResults{reads: map[string]bool{}, basisOf: map[string]*assumptions.Basis{}, periodStarts: periodStarts,
		info: map[int]map[string]*lineInfo{}, factors: map[string]map[string]float64{}}
	if keep != keepNone {
		out.company, out.surplus = map[int]projection.RunResult{}, map[int]map[string]float64{}
	}

	if keep == keepLines && set.onDisk {
		out.keys = map[int]map[string]store.Hash{}
	}
	defer releaseAll(sh, set.project) // held records live for the scenarios only

	// Lines that read no scenario: projected once, into <out>/<line>/.
	fixed := map[string]*lineResult{}
	for _, line := range set.lines {
		pl := set.project[line.Name]
		if pl == nil {
			out.reads[line.Name] = set.reuse.reads[line.Name]
			out.basisOf[line.Name] = set.reuse.basisOf[line.Name]
			out.factors[line.Name] = set.reuse.factors[line.Name]
			continue
		}
		if set.reuse != nil {
			pl.factors = set.reuse.factors[line.Name]
		}
		out.basisOf[line.Name] = pl.basis
		// A line reading the asset pool's earned rate depends on the pool,
		// projected on each scenario on every line's cash flows.
		reads := readsScenarios(pl) || readsPool(pl.basis, sh.finCfg)
		out.reads[line.Name] = reads
		if reads {
			// Projected in every scenario (and each pass of an earned rate
			// solve): its records are read once and held (heldrecords.go).
			pl.mayRepeat = len(nums) > 1 || readsPool(pl.basis, sh.finCfg)
			pl.printHeader(w) // before the file is read: inforceHash reads it for its hash
			if readsScenarios(pl) {
				fmt.Fprintf(w, "scenarios   %d, from %s\n", len(nums), pl.engine.ScenarioFile())
			} else {
				fmt.Fprintf(w, "scenarios   %d: it reads the asset pool's earned rate, solved in each\n", len(nums))
			}
			continue
		}
		dir := ""
		if set.out != "" {
			dir = filepath.Join(set.out, pl.line.Name)
		}
		// Through the run's LCF store: the line's key holds no scenario
		// number (it reads none), so a later run reuses it too.
		lr, err := pl.projectStored(ctx, o, sh, dir, "scenarios   reads none, so projected once and the same in every scenario", nil, false)
		if err != nil {
			return nil, lineErr(pl.line.Name, err)
		}
		fixed[pl.line.Name] = lr
		out.factors[pl.line.Name] = lr.info.factors
	}

	var summary *scenarioSummary
	if set.out != "" {
		if err := os.MkdirAll(set.out, 0o755); err != nil {
			return nil, err
		}
		var err error
		if summary, err = newScenarioSummary(filepath.Join(set.out, "scenario_summary.csv")); err != nil {
			return nil, err
		}
		defer summary.abort() // finished by close at the end; dropped on an error
	}
	fmt.Fprintf(w, "\n== scenarios %s\n", o.Scenarios)
	// Each line's anchoring factors as the scenarios start: a line reading
	// the earned rate works its factors out again on each pass of the first
	// scenario.
	factors := map[string]map[string]float64{}
	for name, pl := range set.project {
		factors[name] = pl.factors
	}
	// A scenario whose pool runs out (poolRanOut) fails alone in a run of
	// several: it has no results, and the files across scenarios leave it
	// out. first is whether no scenario has finished yet: the lines log
	// their projection in the first scenario that does.
	var failed []int
	var firstErr error
	first := true
	// The reused lines projected again (projectAgain), and the aggregates
	// kept in memory although a disk store is on (keyless).
	prepAgain := map[string]*preparedLine{}
	var keptBytes int64
	for _, sc := range nums {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		scDir := ""
		var watch *outputWatch
		stopWatch := func() {}
		var existed map[string]bool // the scenario's folders that existed before it ran
		if set.out != "" {
			scDir = filepath.Join(set.out, "scenario_"+strconv.Itoa(sc))
			dirs := []string{scDir}
			for _, l := range set.lines {
				dirs = append(dirs, filepath.Join(scDir, l.Name))
			}
			existed = existing(dirs...)
			watch, stopWatch = watchOutputs(scDir)
		}
		warnedAgain := map[string]bool{}
		project := func(line projection.Line, ep *earnedPass) (*lineResult, bool, error) {
			pl, shL, again := set.project[line.Name], sh, false
			if pl == nil {
				// A line the sensitivity reuses: kept by key, read back from
				// the run's store; one whose entry cannot be read back is
				// projected again (projectAgain), written nowhere.
				lr, keyed, read := set.reuse.keptResult(sh.lcf, sc, line.Name)
				switch {
				case !keyed:
					return nil, false, nil
				case read:
					return lr, true, nil
				}
				var err error
				if pl, shL, err = set.projectAgain(sh, line, prepAgain); err != nil {
					return nil, false, lineScenarioErr(line.Name, sc, err)
				}
				again = true
				if !warnedAgain[line.Name] { // once a scenario, not once a pass of the earned rate solve
					fmt.Fprintf(w, "warning     %s: its base result kept in the result store could not be read back for scenario %d; projected again for this sensitivity\n", line.Name, sc)
					warnedAgain[line.Name] = true
				}
			}
			if lr, ok := fixed[line.Name]; ok {
				return lr, true, nil
			}
			if err := pl.engine.SetScenario(sc); err != nil {
				return nil, false, lineErr(line.Name, err)
			}
			pl.fin, pl.scenario = finFor[sc], sc
			dir := ""
			if scDir != "" && !again {
				dir = filepath.Join(scDir, line.Name)
			}
			log := io.Discard // the grouping is the same in every scenario: note it once
			if first && !again {
				log = w
			}
			reads, err := ep.apply(line.Name, pl)
			if err != nil {
				return nil, false, lineScenarioErr(line.Name, sc, err)
			}
			// A line reading the earned rate writes its outputs once, after
			// the solve (earnedPass.outputs).
			dir, kept, err := ep.outputs(o, shL, pl, reads, dir)
			if err != nil {
				return nil, false, lineScenarioErr(line.Name, sc, err)
			}
			if kept != nil {
				return kept, true, nil
			}
			o := o
			if reads && (ep.pass > 1 || ep.writing) || again {
				o.Progress = nil // counted once
			}
			if reads && first && !again { // logged once the earned rate settles
				log, pl.factors, pl.midTermWarned, pl.totalLabelWarned = ep.log(line.Name), factors[line.Name], false, false
				pl.faceChangeNoted = false
			}
			// Through the run's LCF store: keyed by the scenario (and, reading
			// the pool's earned rate, by the pass's path).
			lr, err := pl.throughStore(o, shL, dir, ep, reads, func() (*lineResult, error) {
				return pl.project(ctx, o, shL, dir, log)
			}, func(k lcfKey, lr *lineResult, stored time.Time) error {
				return pl.writeStoredTo(o, log, false, shL, dir, "", k, lr, stored)
			})
			if err != nil {
				return nil, false, lineScenarioErr(line.Name, sc, err)
			}
			if first && !ep.writing && !again { // the writing pass repeats the solve's last
				out.factors[line.Name] = lr.info.factors
				warnHighMinimum(w, lr.res) // the opening minimum cash value is the same in every scenario
			}
			return lr, true, nil
		}
		keys := map[string]store.Hash{} // each line's result's key in the disk store (lineResult.key), its last pass's for a line reading the earned rate
		company, statements, err := sh.buildCompany(sc, set.lines, out, set.reuse, func(line projection.Line, ep *earnedPass) (*lineResult, bool, error) {
			lr, ok, err := project(line, ep)
			if ok && lr != nil {
				keys[line.Name] = lr.key
			}
			return lr, ok, err
		}, finFor[sc], nil, w)
		stopWatch()
		var ro *poolRanOut
		if errors.As(err, &ro) && len(nums) > 1 {
			fmt.Fprintf(w, "earned rate scenario %d: failed in pass %d: %v; no results are written for it, and the files across scenarios leave it out\n", sc, ro.pass, err)
			sh.inputs.solve(earnedSolve{sensitivity: sh.sensitivity, scenario: sc, segment: ro.seg, passes: ro.pass, status: earnedFailed})
			failed = append(failed, sc)
			if firstErr == nil {
				firstErr = err
			}
			if watch != nil { // what this run wrote into its folder (the lines not reading the pool), and nothing else there
				if err := watch.remove(existed); err != nil {
					return nil, err
				}
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		first = false
		out.nums = append(out.nums, sc)
		out.totals = append(out.totals, summaryOnly(company.Groups[projection.TotalGroup]))
		switch {
		case keep == keepLines && set.onDisk:
			if err := set.keyless(sh, company, keys, &keptBytes); err != nil {
				return nil, err
			}
			out.company[sc], out.keys[sc] = keptStored(company, keys), map[string]store.Hash{}
			for name, h := range keys {
				if h != "" {
					out.keys[sc][name] = h
				}
			}
			out.surplus[sc] = endSurplus(statements)
		case keep != keepNone:
			out.company[sc], out.surplus[sc] = kept(company, keep == keepLines), endSurplus(statements)
		}
		if scDir == "" {
			continue
		}
		if err := os.MkdirAll(scDir, 0o755); err != nil {
			return nil, err
		}
		if err := sh.writeCompanyOutputs(scDir, company, n, out.basisOf, set.lines, out.info[sc], statements, finFor[sc], sh.workbookLabelFor(o, "", sc, set.lines), w); err != nil {
			return nil, err
		}
		if err := summary.write(sc, company, statements, func(group string) bool {
			return group == projection.TotalGroup || out.reads[group]
		}, out.info[sc]); err != nil {
			return nil, err
		}
	}

	if len(out.nums) == 0 {
		return nil, firstErr // every scenario's pool ran out
	}
	if len(failed) > 0 {
		label := ""
		if sh.sensitivity != "" {
			label = "sensitivity " + sh.sensitivity + ", "
		}
		note := fmt.Sprintf("%d of %d scenarios failed (the asset pool's base ran out: scenarios %s) and are left out of the files across scenarios", len(failed), len(nums), joinInts(failed))
		fmt.Fprintf(w, "\nwarning     earned rate: %s%s\n", label, note)
		sh.inputs.note("earned_rate", label+note)
	}
	fmt.Fprintf(w, "\n== company total, by scenario\n")
	if len(failed) > 0 {
		plural := "s"
		if len(failed) == 1 {
			plural = ""
		}
		fmt.Fprintf(w, "(%d failed scenario%s left out)\n", len(failed), plural)
	}
	printScenarioTotals(w, out.nums, out.totals, sh)
	if set.out != "" {
		if err := summary.close(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// checkAssetScenarios checks that an asset portfolio projected per scenario
// reads the same interest rate scenarios as every line that reads some:
// scenario n must be the same rate path on both sides (and alm_metrics.csv
// discounts the liabilities on the asset curve). Files are the same when
// their layout and data hash the same.
func checkAssetScenarios(fin *financials.Config, lines map[string]*preparedLine) error {
	if fin == nil || fin.InvestmentIncome != financials.IncomeAssetPortfolio || fin.Assets.InterestRates == nil {
		return nil
	}
	a := fin.Assets.InterestRates
	var names []string
	for name := range lines {
		names = append(names, name)
	}
	sort.Strings(names)
	var errs []error
	for _, name := range names {
		pl := lines[name]
		if pl == nil {
			continue
		}
		r, _ := pl.basis.InterestScenarios()
		if r == nil || (r.LayoutSHA256 == a.LayoutSHA256 && r.DataSHA256 == a.DataSHA256) {
			continue
		}
		errs = append(errs, fmt.Errorf("line %s reads the interest rate scenarios %s, but the asset portfolio (%s) reads %s: "+
			"scenario n would be a different rate path on each side, so point both at the same scenario file",
			name, r.LayoutFile, fin.Assets.SourceFile, a.LayoutFile))
	}
	return errors.Join(errs...)
}

// projectAgain is the line, which a sensitivity reuses, prepared to be
// projected again in a scenario whose kept result could not be read back
// from the run's store (keptResult): on the sensitivity's assumptions (its
// key is the base run's) with the base's anchoring factors, and the shared
// set it is projected on, which records no input (the base run recorded
// them). Prepared once, in prepared.
func (set scenarioSet) projectAgain(sh shared, line projection.Line, prepared map[string]*preparedLine) (*preparedLine, shared, error) {
	sh.inputs = nil
	if pl, ok := prepared[line.Name]; ok {
		return pl, sh, nil
	}
	pl, err := prepareLine(line, sh)
	if err != nil {
		return nil, sh, err
	}
	pl.factors = set.reuse.factors[line.Name]
	prepared[line.Name] = pl
	return pl, sh, nil
}

// addToCompany adds a line's total into the company results, as a group of
// its own and into the company total.
// checkKept checks that the lines' aggregates a run with sensitivities
// keeps for every scenario (keepLines) fit in the in-flight limit, before
// anything is projected. With a disk store (onDisk) they are kept there,
// and only their totals (a few hundred bytes each) stay in memory: the
// run is not refused for them.
func checkKept(scenarios int, pls []*preparedLine, onDisk bool) (need int64, err error) {
	if onDisk {
		return 0, nil
	}
	var each int64
	for _, pl := range pls {
		each += pl.engine.AggregateBytes()
	}
	need, limit := int64(scenarios)*each, projection.InFlightLimit()
	if need > limit {
		return need, keptOverLimit(scenarios, len(pls), need, limit)
	}
	return need, nil
}

// keptOverLimit is the error of a run whose results kept for its
// sensitivities need more than the in-flight limit: checkKept's, before
// anything is projected, and keptStored's count of the lines kept in memory
// although a disk store is on (keyless).
func keptOverLimit(scenarios, lines int, need, limit int64) error {
	return fmt.Errorf("the sensitivities reuse every scenario's line results: %d scenarios × %d lines need about %d MB, over the limit of %d MB: run the sensitivities on fewer scenarios (scenarios, or -scenarios)",
		scenarios, lines, need>>20, limit>>20)
}

// keptScalarBytes is about the memory one kept scenario scalar holds
// (Scalar's fields: two strings, a level, a value, a scenario, a slice).
const keptScalarBytes = int64(unsafe.Sizeof(Scalar{}))

// CheckKeptScenarios checks that the scenario scalars a solve keeps (keep:
// scenarios, US3a P6: values per scenario for each of blocks) fit in the
// in-flight limit, before anything is projected, as checkKept checks a
// run's kept line results; need is the estimate.
func CheckKeptScenarios(scenarios, blocks, values int) (need int64, err error) {
	need, limit := int64(scenarios)*int64(max(blocks, 1))*int64(values)*keptScalarBytes, projection.InFlightLimit()
	if need > limit {
		return need, fmt.Errorf("keeping every scenario's reserve: %d scenarios × %d blocks × %d values need about %d MB, over the limit of %d MB: keep fewer scenarios (leave keep blank) or run on fewer scenarios",
			scenarios, blocks, values, need>>20, limit>>20)
	}
	return need, nil
}

// keyless counts the aggregates a run keeping its results for the
// sensitivities in the disk store (scenarioSet.onDisk) holds in memory
// after all: the lines of a scenario whose result has no key in the store
// (keys; a failed write to the store), each an aggregate (AggregateBytes),
// added to kept and reserved from the store's in-memory map. It fails with
// checkKept's error once kept passes the in-flight limit.
func (set scenarioSet) keyless(sh shared, company projection.RunResult, keys map[string]store.Hash, kept *int64) error {
	lines := map[string]bool{}
	var add int64
	for name := range company.Groups {
		pl := set.project[name]
		if name == projection.TotalGroup || keys[name] != "" || pl == nil {
			continue
		}
		lines[name] = true
		add += pl.engine.AggregateBytes()
	}
	if add == 0 {
		return nil
	}
	*kept += add
	sh.lcf.reserve(add)
	if limit := projection.InFlightLimit(); *kept > limit {
		return keptOverLimit(len(set.nums), len(lines), *kept, limit)
	}
	return nil
}

// kept is a scenario's company results as a sensitivity run keeps them:
// with lines, each line's aggregate, which a sensitivity that does not
// re-project the line reuses month by month; the rest (the company total,
// and every line without lines) as the totals the sensitivity summary
// reads (summaryOnly).
func kept(company projection.RunResult, lines bool) projection.RunResult {
	out := projection.RunResult{Groups: make(map[string]*projection.Aggregate, len(company.Groups))}
	for k, g := range company.Groups {
		if k == projection.TotalGroup || !lines {
			g = summaryOnly(g)
		}
		out.Groups[k] = g
	}
	return out
}

// keptStored is a scenario's company results as a sensitivity run keeps
// them with a disk store: each line whose result is in the store (keys)
// as its totals (summaryOnly), read back by key when a sensitivity reuses
// it (scenarioResults.lineTotal); any other line's aggregate as kept does.
func keptStored(company projection.RunResult, keys map[string]store.Hash) projection.RunResult {
	out := projection.RunResult{Groups: make(map[string]*projection.Aggregate, len(company.Groups))}
	for k, g := range company.Groups {
		if k == projection.TotalGroup || keys[k] != "" {
			g = summaryOnly(g)
		}
		out.Groups[k] = g
	}
	return out
}

// summaryOnly is a's totals that the results kept across scenarios are
// read for (the scenario log's totals, printScenarioTotals, and the
// sensitivity summary, sensitivitySummary.write), without its monthly
// columns: a few hundred bytes, not hundreds of KB, a scenario. They are
// Records, Policies, PV, OpeningReserve, OpeningReserveCredit,
// OpeningYRTCredit, OpeningCededReserve, OpeningCashValue, Chargebacks, Horizon, the FIA
// option budget's PV and its hedge's (OB2) and the secondary guarantees' PV of cost and last
// month's guaranteed zero account value in force (SGAggregate.PVCost,
// EndGuaranteedZeroAV). A value they come to read must be added here.
func summaryOnly(a *projection.Aggregate) *projection.Aggregate {
	s := &projection.Aggregate{Records: a.Records, Policies: a.Policies, PV: a.PV, OpeningReserve: a.OpeningReserve, OpeningReserveCredit: a.OpeningReserveCredit, OpeningYRTCredit: a.OpeningYRTCredit,
		OpeningCededReserve: a.OpeningCededReserve, OpeningCashValue: a.OpeningCashValue, Chargebacks: a.Chargebacks, Horizon: a.Horizon,
		EndInForce: a.EndInForce}
	if a.FIA != nil {
		s.FIA = &projection.FIAAggregate{PVOptionBudget: a.FIA.PVOptionBudget, PVHedgeCost: a.FIA.PVHedgeCost, PVHedgePayoff: a.FIA.PVHedgePayoff}
	}
	if a.SG != nil {
		s.SG = &projection.SGAggregate{PVGuaranteeCost: a.SG.PVGuaranteeCost, GuaranteedZeroAV: []float64{a.SG.EndGuaranteedZeroAV()}}
	}
	return s
}

// endSurplus is each statement's surplus at its end, by group.
func endSurplus(statements []*financials.Statement) map[string]float64 {
	out := map[string]float64{}
	for _, st := range statements {
		if n := st.Len(); n > 0 {
			out[st.Group] = st.Surplus[n-1]
		}
	}
	return out
}

func addToCompany(company projection.RunResult, name string, res projection.RunResult) {
	addAggregate(company, name, res.Groups[projection.TotalGroup])
}

// addAggregate adds a line's total (an aggregate) into the company results,
// its secondary guarantees keyed by the line (<line>_<guarantee>), so the
// company total keeps two lines' guarantees of the same name apart.
func addAggregate(company projection.RunResult, name string, total *projection.Aggregate) {
	c := total.Clone()
	c.KeyGuaranteesByLine(name)
	company.Groups[name] = c
	company.Groups[projection.TotalGroup].Merge(c)
}

// printScenarioTotals prints the company total's PVs and opening values for
// each scenario.
func printScenarioTotals(w io.Writer, nums []int, totals []*projection.Aggregate, sh shared) {
	pvs := make([]projection.FlowPVs, len(totals))
	for i, g := range totals {
		pvs[i] = g.PV.FlowPVs
	}
	cols := summaryPVColumns(pvs)
	fmt.Fprintf(w, "%-10s", "scenario")
	printSummaryHead(w, cols)
	for i, g := range totals {
		fmt.Fprintf(w, "%-10d", nums[i])
		printSummaryRow(w, cols, pvs[i], g.OpeningReserve, g.OpeningCashValue)
	}
	if sh.anyReserves() {
		fmt.Fprintf(w, "(reserves and cash values are at the valuation date, %s)\n", sh.settings.ValuationDate.Format(yamlx.DateLayout))
	}
}

// scenarioSummary writes scenario_summary.csv: for each scenario, a row per
// line and one for the company total.
type scenarioSummary struct {
	csvOut
	header bool // written
	// rejected counts the rows rejected by group, for a run that rejected
	// some (a rejected_records column); set with the header.
	rejected func(group string) int
	// assets is whether the statements take income from an asset
	// portfolio: the company total's row then has its end_market_value,
	// end_cash, realised_gains_total and duration_gap_t0 (other rows blank).
	assets bool
	// chargebacks is whether a line has commission chargebacks: every row
	// then has pv_commission_chargebacks and pv_commissions_net
	// (chargeback_output.go).
	chargebacks bool
}

func newScenarioSummary(path string) (*scenarioSummary, error) {
	out, err := newCSVOut(path)
	if err != nil {
		return nil, err
	}
	return &scenarioSummary{csvOut: out}, nil
}

// write adds a scenario's rows. reads reports whether a group's results
// depend on the scenario. end_capital_and_surplus is blank without
// statements. The header goes with the first scenario's rows, once every
// line has been read: with a rejected_records column when some line
// rejected rows (the same in every scenario: every scenario reads the same
// files).
func (s *scenarioSummary) write(sc int, company projection.RunResult, statements []*financials.Statement, reads func(group string) bool, info map[string]*lineInfo) error {
	if !s.header {
		s.header = true
		head := append([]string{"scenario", "group", "reads_scenario"}, scenarioSummaryCols...)
		if s.rejected = rejectedByLine(info); s.rejected != nil {
			head = append(head, "rejected_records")
		}
		if s.assets = portfolioOf(statements, projection.TotalGroup) != nil; s.assets {
			head = append(head, "end_market_value", "end_cash", "realised_gains_total", "duration_gap_t0")
		}
		if s.chargebacks = anyChargebacks(company); s.chargebacks {
			head = append(head, measureNames(chargebackMeasures)...)
		}
		s.w.Write(head)
	}
	ff := ff6
	surplus := map[string]string{}
	for _, st := range statements {
		if n := st.Len(); n > 0 {
			surplus[st.Group] = ff(st.Surplus[n-1])
		}
	}
	for _, k := range company.GroupKeys() {
		g := company.Groups[k]
		row := append([]string{strconv.Itoa(sc), projection.GroupLabel(k), yn(reads(k))}, summaryRow(scenarioSummaryCols, g, func(name string) string {
			if name == "end_capital_and_surplus" {
				return surplus[k]
			}
			panic("runner: scenario_summary.csv has no column " + name)
		})...)
		if s.rejected != nil {
			row = append(row, strconv.Itoa(s.rejected(k)))
		}
		if s.assets {
			row = append(row, assetSummary(k, statements)...)
		}
		if s.chargebacks {
			row = append(row, measureValues(chargebackMeasures, g)...)
		}
		s.w.Write(row)
	}
	s.w.Flush()
	return s.w.Error()
}

// scenarioSummaryCols are scenario_summary.csv's columns after the
// scenario, group and reads_scenario, before those added for a run's
// features: the summary measures (summarymeasures.go) and the company's
// end capital and surplus.
var scenarioSummaryCols = []string{"records", "policies",
	"pv_premiums", "pv_death_benefits", "pv_surrenders", "pv_annuity_payments", "pv_expenses", "pv_commissions",
	"pv_total_outgo", "pv_outgo_less_premiums", "end_inforce", "horizon_inforce", "horizon_account_value", "opening_reserve", "opening_cash_value", "end_capital_and_surplus",
	"pv_net_after_reinsurance", "opening_reserve_net_of_all_reinsurance", "pv_new_loans", "pv_loan_netting", "pv_loan_write_off",
	"opening_reserve_net_of_coinsurance",
	"pv_annuitizations", "pv_option_budget", "pv_guarantee_cost", "end_guaranteed_zero_av_inforce"}

// portfolioOf is the asset projection behind group's statements (the
// company total's, projection.TotalGroup, is the pool's), or nil.
func portfolioOf(statements []*financials.Statement, group string) *assets.Result {
	for _, st := range statements {
		if st.Group == group {
			return st.Portfolio
		}
	}
	return nil
}

// assetSummary is the asset columns of scenario_summary.csv for a group:
// blank but for the company total.
func assetSummary(group string, statements []*financials.Statement) []string {
	r := portfolioOf(statements, projection.TotalGroup)
	if group != projection.TotalGroup || r == nil || r.Len() == 0 {
		return []string{"", "", "", ""}
	}
	n := r.Len()
	gains := 0.0
	for _, g := range r.RealisedGains {
		gains += g
	}
	gap := ""
	if len(r.Snapshots) > 0 && r.Snapshots[0].Month == 0 {
		if g, ok := r.Snapshots[0].ALM.DurationGap(); ok {
			gap = ff10(g)
		}
	}
	return []string{ff6(r.MarketValue[n-1]), ff6(r.Cash[n-1]), ff6(gains), gap}
}

// joinInts is the numbers, comma separated.
func joinInts(xs []int) string {
	s := make([]string, len(xs))
	for i, x := range xs {
		s[i] = strconv.Itoa(x)
	}
	return strings.Join(s, ", ")
}
