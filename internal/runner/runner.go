// Package runner runs a full projection: every line of business in the
// projection YAML, company totals, and the financial statements. The
// command-line tool and the GUI both call Run.
package runner

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/buildstamp"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// Options control one run. Paths are as given (relative to the working
// directory); "none" turns off the nonforfeiture or financials basis.
type Options struct {
	// unitRules, when set, makes each line's aggregates come out per reporting
	// unit instead of per plan code (VB01_1f); unitYearEnd is the entity's
	// fiscal year end; unitResults the per-record run results its result
	// parts read (VB01_12c; a record with none has no unit). Not reachable
	// from a user file: the reporting tree and tests set it.
	unitRules   *projection.UnitRules
	unitYearEnd projection.MonthDay
	unitResults projection.UnitResults

	// RunFile is the run file the options were read from (RunFile.Options),
	// recorded in run_inputs.csv; "" for none.
	RunFile    string
	Projection string // projection settings YAML, including the lines of business
	Lines      string // comma-separated lines to run; blank runs every line
	// Portfolios are the model's asset portfolios to pool, comma-separated;
	// blank pools every complete one. Strategy is the pool's strategy, a
	// name in the model's asset_strategies; blank or none is none.
	// (portfolios.go)
	Portfolios string
	Strategy   string
	// Scenarios are the interest rate scenarios to run: numbers and ranges
	// such as "1-3,7", or "all". Blank runs the projection's
	// scenarios.run (effectiveScenarios). See scenarios.go.
	Scenarios     string
	Nonforfeiture string // nonforfeiture basis YAML, or "none", for lines that set none of their own
	Financials    string // financial statement assumptions YAML, or "none"
	Out           string // output directory; blank prints totals only
	Detail        string // policy IDs for monthly detail, comma-separated, or "all"
	PolicySummary bool   // write policy_summary.csv for each line
	// Seriatim projects every in-force record on its own. Otherwise records
	// whose projections are the same are grouped first (projection.Engine.Group).
	Seriatim bool
	// Sensitivities is a sensitivities YAML (sensitivities.go): after the
	// base run, each sensitivity re-projects the lines it names on their
	// override assumptions. Blank runs none.
	Sensitivities string
	// SensitivitiesRun names the sensitivities of that file to run; empty
	// runs all of them. A name the file does not have is an error.
	SensitivitiesRun []string
	// RecordFilter, when set, keeps only the in-force records it returns
	// true for, applied in the in-force reader before grouping: a scope by
	// in-force fields or issue date (VB01_5a). RecordFilterHash names it in
	// the LCF key (scope) and is required with it. Records it drops are not
	// rejected records. Not reachable from a user file: the reporting
	// tree's compiler sets it.
	RecordFilter     func(*projection.ModelPoint) bool
	RecordFilterHash string
	// Gross projects every line without its reinsurance treaties (a plan's
	// reinsurance: gross); the LCF key says so.
	Gross bool
	// RejectRows skips in-force rows that fail to load, writing them to
	// the line's rejected_records.csv, instead of stopping the run at the
	// first.
	RejectRows bool
	// ReportingProjectionKeys scopes structural LCF dependencies to the parsed
	// topology. Segment opening cash belongs to asset solves and snapshots, not
	// uncoupled liability projections. Ordinary CLI keys keep their raw file hashes.
	ReportingProjectionKeys bool
	// Valuation loads the lines as a valuation does (reserveSetting): each
	// line's reserve is what the valuation needs, not its product's
	// reserve_method.
	Valuation bool
	// StatutoryValuation counts reserve refusals in a US statutory close
	// and values each line on its legacy US statutory settings.
	StatutoryValuation bool
	// CommissionYear1 totals, in each line's aggregates, the commissions
	// of policy year 1 net of their chargebacks (projection.Aggregate.Year1):
	// an IFRS 17 close's acquisition cash flows; the cash value at death
	// (projection.Aggregate.DeathCash): its investment component on death;
	// and the death benefit in force (projection.Aggregate.DBInForce): its
	// death-benefit coverage units. Listed in the LCF key when set.
	CommissionYear1 bool
	// LoadReport writes each line's load_report.csv (loadreport.go): what
	// was read from its in-force file. The command line and run files
	// default it to on. (Beside the other flags, so Select fits in
	// Options' 384 bytes.)
	LoadReport bool
	// Select is what the run selects by structure (runscope.go, ST1b):
	// every line and portfolio of the entities and blocks it names, in
	// union with Lines and Portfolios; nil selects by neither.
	Select *StructureSelection
	// ValuationIndex is a valuation's own index scenarios, read with
	// Valuation only (valuationindex.go): a valuation never reads the
	// index file the model's projection names; nil is a flat index.
	ValuationIndex *ValuationIndex

	// Store is the LCF store's folder (lcfstore.go): a line whose result
	// is stored there under its key is written from it, not projected,
	// and each line projected is stored. "" for none: every line is
	// projected.
	Store   string
	Workers int // parallel workers (0 = all CPUs)
	Batch   int // policies per batch (0 = projection.DefaultBatchSize)
	Log     io.Writer
	// Version is the build's version, printed in the statements workbook's
	// footnote ("" is "dev").
	Version string
	// Progress, when set, counts the run's records as it goes, for a caller
	// that reports on it while the run is going (the GUI's stop message).
	Progress *Progress

	markStart func() error // Run's: marks the output folder incomplete (startWriting)
	// keepStreamed keeps, in each line's result, the files its projection
	// streams (lineResult.streamed), so the result can be written again
	// without projecting.
	keepStreamed bool
}

// startWriting is called as a run is about to write its output folder: it
// marks the folder incomplete (RUN_INCOMPLETE.txt) until the run finishes.
func (o Options) startWriting() error {
	if o.markStart == nil {
		return nil
	}
	return o.markStart()
}

// Progress counts a run's records as it goes. Total is the in-force rows of
// the lines run (not new business), counted when the run starts, times the
// scenarios run; Done is the records of those lines projected so far. The
// sensitivities, after the base run, are not counted.
type Progress struct {
	Total, Done atomic.Int64
}

// lineRun is one line of business after projection.
type lineRun struct {
	line   projection.Line
	basis  *assumptions.Basis
	result *lineResult
	reads  bool // whether its results depend on the scenario (readsScenarios)
}

// Run projects every selected line of business and adds them up into company
// totals, writing progress and summary tables to o.Log.
func Run(ctx context.Context, o Options) (err error) {
	if o.Log == nil {
		o.Log = io.Discard
	}
	began := time.Now()
	// The run's record of the build that made it and when (CL2a): the
	// first line of its log, and run_inputs.csv's and run_manifest.yaml's
	// program, started and finished.
	rec := runRecord{program: buildstamp.Stamp(o.Version), started: runClock()}
	fmt.Fprintln(o.Log, rec.logLine())
	if o.Out != "" {
		// The output folder is marked when the run starts writing it, after
		// its inputs have loaded: a run that stops at a bad input writes
		// nothing.
		var done func(error) error
		o.markStart = func() error {
			if done != nil {
				return nil
			}
			var merr error
			done, merr = markIncomplete(o.Out, began)
			return merr
		}
		defer func() {
			if done == nil {
				return
			}
			// A panic is not a finished run: the marker stays, with the
			// reason, and the panic goes on to whoever recovers it.
			if p := recover(); p != nil {
				done(fmt.Errorf("the run stopped on an internal error: %v", p))
				panic(p)
			}
			err = done(err) // err: Run's result
		}()
	}
	inputs := newRunInputs()
	inputs.add("run", o.RunFile)
	checkInputs, stopWatch := watchInputs(inputs)
	defer stopWatch()
	sh, lines, err := load(o, inputs)
	if err != nil {
		return err
	}
	if err := checkClasses(o, sh, lines); err != nil { // before any line projects (EM_2b)
		return err
	}
	if sh.lcf, err = openLCFStore(o.Store, o.Log, runRepeatsKeys(o, sh.settings)); err != nil {
		return err
	}
	if err := projectRun(ctx, o, sh, lines, began); err != nil {
		return err
	}
	if err := checkInputs(); err != nil {
		return err
	}
	if err := inputs.writeSolves(o.Out); err != nil {
		return err
	}
	rec.finished = runClock()
	if err := inputs.write(o.Out, rec); err != nil {
		return err
	}
	if err := writeManifest(o.Out, inputs, rec, lines, sh.scenario); err != nil {
		return err
	}
	inputs.warnSolves(o.Log, o.Out)
	return nil
}

// projectRun projects a loaded run: its lines, on every scenario run, and
// then its sensitivities, writing their outputs.
func projectRun(ctx context.Context, o Options, sh shared, lines []projection.Line, began time.Time) (err error) {
	w := o.Log
	o.Scenarios = effectiveScenarios(o, sh.settings)
	if o.Progress != nil {
		for _, l := range lines {
			if !l.SalesOnly() {
				o.Progress.Total.Add(int64(countRows(l.Inforce, l.InforceLayout)))
			}
		}
	}

	set := sh.settings
	date, years := "valuation date "+set.ValuationDate.Format(yamlx.DateLayout), fmt.Sprintf("%d years", set.HorizonYears)
	if set.ValuationDate.IsZero() {
		date = "no valuation date" // a model that has none (MF1a)
	}
	if set.HorizonYears == 0 {
		years = "no horizon"
	}
	fmt.Fprintf(w, "projection  %s, %s, %s  (%s, sha256 %.12s)\n", date, years, set.TimeStep, set.SourceFile, set.SourceSHA256)
	if set.HasScenarios() {
		var parts []string
		if r := set.InterestRates; r != nil {
			parts = append(parts, fmt.Sprintf("interest %s (data sha256 %.12s)", r.LayoutFile, r.DataSHA256))
		}
		if l := set.IndexLevels; l != nil {
			parts = append(parts, fmt.Sprintf("index %s (data sha256 %.12s)", l.LayoutFile, l.DataSHA256))
		}
		fmt.Fprintf(w, "scenarios   %s; run %s\n", strings.Join(parts, ", "), set.ScenarioRun)
		if warn := indexLengthWarning(set.IndexLevels, set.RunConfig().HorizonMonths); warn != "" {
			fmt.Fprintf(w, "warning     %s\n", warn)
		}
	}
	if sh.selected != "" {
		fmt.Fprintln(w, sh.selected)
	}
	for _, n := range sh.notes {
		fmt.Fprintf(w, "warning     %s\n", n)
	}
	for _, f := range sh.structureFindings {
		if f.Level != FindingOK {
			fmt.Fprintf(w, "structure   %s: %s\n", f.Level, f.Text)
		}
	}
	for _, u := range basisUse(lines, sh.nfBasis) {
		fmt.Fprintf(w, "nonforf.    %s  (%s, sha256 %.12s)%s\n", u.basis.Label(), u.basis.SourceFile, u.basis.SourceSHA256, u.lines)
	}
	if sh.finCfg != nil {
		fmt.Fprintf(w, "statements  %s; reserves %s  (%s, sha256 %.12s)\n", sh.finCfg.IncomeBasis(), sh.reserveMethods(lines), sh.finCfg.SourceFile, sh.finCfg.SourceSHA256)
		if tax := sh.finCfg.TaxBasis(); tax != "" {
			fmt.Fprintf(w, "statements  %s\n", tax)
		}
		for _, warn := range sh.finCfg.Warnings {
			fmt.Fprintf(w, "warning     %s: %s\n", sh.finCfg.SourceFile, warn)
		}
		if a := sh.finCfg.Assets; a != nil {
			printPool(w, a, sh.poolNotes)
			sh.inputs.noteAbsent(poolAbsent(a)...)
			for _, note := range a.ExternalNotes(set.RunConfig().HorizonMonths) {
				fmt.Fprintf(w, "assets      %s\n", note)
			}
		}
	}
	sh.segments.print(w)
	if sh.pool != nil && (sh.finCfg == nil || sh.finCfg.Assets == nil) {
		fmt.Fprintf(w, "warning     the projection selects asset portfolios, but the statements do not read them (they need financials with investment_income: asset_portfolio)\n")
	}
	if len(lines) == 0 {
		// A selection by structure holding no product (runScope.empty):
		// the run writes its empty totals and is done.
		_, err = runSingle(ctx, o, sh, lines, map[string]projection.Line{}, nil, began)
		return err
	}
	var sens []*sensitivityRun
	if o.Sensitivities != "" {
		// Every sensitivity loads before anything is projected.
		if sens, err = prepareSensitivities(o, sh, lines); err != nil {
			return err
		}
	}
	// The rates built from the scenarios, checked on every scenario the
	// run projects before any record is projected (ratecheck.go).
	if err := checkBuiltRates(o, sh, lines); err != nil {
		return err
	}
	keep := len(sens) > 0
	var base *scenarioResults
	if strings.TrimSpace(o.Scenarios) != "" {
		base, err = runScenarios(ctx, o, sh, lines, began, keep)
	} else {
		project := map[string]projection.Line{}
		for _, l := range lines {
			project[l.Name] = l
		}
		base, err = runSingle(ctx, o, sh, lines, project, nil, began)
	}
	if err != nil || !keep {
		return err
	}
	o.Progress = nil
	return runSensitivities(ctx, o, sh, lines, base, sens, began)
}

// runSingle projects the lines in project (by name; a line there may be on
// other assumptions than the run's) and adds them, and the results of the
// other lines taken from reuse, into company totals, writing them to o.Out.
// It returns the company results as scenario 0.
func runSingle(ctx context.Context, o Options, sh shared, lines []projection.Line, project map[string]projection.Line, reuse *scenarioResults, began time.Time) (*scenarioResults, error) {
	if err := o.startWriting(); err != nil {
		return nil, err
	}
	w := o.Log
	set := sh.settings
	n := set.RunConfig().HorizonMonths
	out := &scenarioResults{nums: []int{0}, reads: map[string]bool{}, basisOf: map[string]*assumptions.Basis{},
		company: map[int]projection.RunResult{}, surplus: map[int]map[string]float64{},
		info: map[int]map[string]*lineInfo{0: {}}, factors: map[string]map[string]float64{}}
	if reuse != nil {
		out.periodStarts = reuse.periodStarts
	}
	prepared := map[string]*preparedLine{} // each line set up once, for every earned rate pass
	defer releaseAll(sh, prepared)         // the records held for the passes
	company, statements, err := sh.buildCompany(0, lines, out, reuse, func(line projection.Line, ep *earnedPass) (*lineResult, bool, error) {
		l, ok := project[line.Name]
		if !ok {
			out.basisOf[line.Name] = reuse.basisOf[line.Name]
			out.factors[line.Name] = reuse.factors[line.Name]
			return nil, false, nil
		}
		var base map[string]float64
		if reuse != nil {
			base = reuse.factors[line.Name]
		}
		lr, starts, err := runLine(ctx, o, l, sh, base, ep, prepared)
		if err != nil {
			return nil, false, lineErr(line.Name, err)
		}
		out.periodStarts = starts
		out.reads[line.Name] = lr.reads
		out.basisOf[line.Name] = lr.basis
		out.factors[line.Name] = lr.result.info.factors
		return lr.result, true, nil
	}, sh.finCfg, func(company projection.RunResult) {
		if reuse == nil {
			if warn := unreadScenarios(set, readsAny(out.reads), sh.finCfg); warn != "" {
				fmt.Fprintf(w, "\nwarning     %s\n", warn)
			}
		}
		// Company totals, by line of business. The initial surplus is held at
		// company level only.
		fmt.Fprintf(w, "\n== company, by line of business\n")
		printGroups(w, company, sh)
	}, w)
	if err != nil {
		return nil, err
	}
	if statements != nil {
		printStatements(w, statements[len(statements)-1], set)
	}
	out.company[0], out.surplus[0] = kept(company, true), endSurplus(statements)
	out.totals = []*projection.Aggregate{company.Groups[projection.TotalGroup]}
	fmt.Fprintf(w, "\n%d lines, %d policies in %s\n", len(lines), company.Groups[projection.TotalGroup].Records, time.Since(began).Round(time.Millisecond))

	if o.Out == "" {
		return out, nil
	}
	if err := os.MkdirAll(o.Out, 0o755); err != nil {
		return nil, err
	}
	if err := sh.writeCompanyOutputs(o.Out, company, n, out.basisOf, lines, out.info[0], statements, sh.finCfg, sh.workbookLabelFor(o, "", sh.scenario, lines), w); err != nil {
		return nil, err
	}
	fmt.Fprintln(w, "wrote company totals by line to", o.Out, "and each line's results to", filepath.Join(o.Out, "<line>"))
	return out, nil
}
