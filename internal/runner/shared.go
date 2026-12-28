package runner

import (
	"strings"
	"sync"
	"sync/atomic"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/reserves"
	"github.com/actuarigo/actuarigo/scenarios"
)

// shared holds what every line of business in a run uses, and each line's
// reserve and nonforfeiture bases.
type shared struct {
	// valuationIndex is a valuation's own index (valuationindex.go): the
	// set it names, or a flat index; nil for a model not loaded as a
	// valuation's.
	valuationIndex *scenarios.IndexLevels
	replaceIndex   bool
	assetState     assetLoadState
	// recordValues, when set, receives every record's values (its summary
	// and the numbers a per-record reserve reads, never its monthly flows,
	// projection.RecordValues) in memory as the projection goes
	// (Model.RecordValues, US4); set only on the copy one seriatim
	// projection reads.
	recordValues func(projection.RecordValues) error
	// recordMeasure, with recordValues, measures each record's own cash
	// flows in the worker (projection.RunOptions.RecordMeasure,
	// Model.RecordMeasures); nil for none.
	recordMeasure func(*projection.Aggregate, *projection.ModelPoint) ([]float64, error)
	settings      projection.Settings
	resBasis      map[string]*reserves.Basis  // by line name; nil when the line holds no reserves
	nfBasis       map[string]*reserves.USSNFL // by line name; nil when the line has no nonforfeiture basis
	finCfg        *financials.Config
	treaties      map[string]*reinsurance.Treaties // by line name; nil when the line has no reinsurance
	labels        basisLabels                      // for ALL: the reserve, nonforfeiture and reinsurance bases every line uses, or "(by line)"
	ledgers       map[string]*Ledger               // by line name; nil when the line has no ledger
	// anchors reports whether some line anchors its reserves to its
	// ledger: aggregate summaries then carry the anchoring columns.
	anchors bool
	// newBusiness names the lines that project a sales plan (SalesOnly:
	// linked new-sales lines and new-sales-only lines, newbusiness.go).
	newBusiness map[string]bool
	// notes are the run log's warnings on the lines as loaded: the old form
	// of new_business, a linked line run without its parent or the reverse.
	notes []string
	// scenario is the one scenario a single run projects every line and the
	// asset portfolio on, when the projection names the scenarios
	// (scenarios:) and its run is one number with no -scenarios override;
	// 0 otherwise (a projection that names no scenarios, or a
	// multi-scenario run).
	scenario int
	// selected is the run log's opening sentence on a selection by
	// structure (runscope.go); "" for a run that selects by neither
	// entity nor block.
	selected string
	// scopeTreaties are, in a run selecting by structure, every line's
	// treaties as the selection read them (scopeView): the structure is
	// derived with them, so a deal's block is a block whatever the run
	// selects. nil otherwise (structureTreaties: the run's own).
	scopeTreaties map[string]*reinsurance.Treaties
	// ownAssets limits a valuation's asset reads to its legal entities.
	// A projection uses its usual portfolio selection instead.
	ownAssets *valuationAssets
	// noAssets: a valuation reading no holdings (StructureSelection.
	// NoAssets, readsNoAssets): the structure checks load none.
	noAssets bool
	// overlays are, in a sensitivity with all_lines, what each line merges
	// over its assumptions (alllines.go); nil otherwise.
	overlays map[string]lineOverlay
	// sensitivity names the sensitivity the lines are projected for; ""
	// in the base run.
	sensitivity string
	// pool is the asset pool the projection selects (portfolios.go), nil
	// when it selects no portfolio; poolNotes are the run log's notes on
	// the selection.
	pool      *assets.PoolSpec
	poolNotes []string
	// stressPool is a stress's asset pool a block solve's segments take
	// (VB01_12a; set on a run graph's stress variant only), nil otherwise.
	stressPool *stressPool
	// prepared keeps each segment's holdings loaded and calibrated once a
	// run (preparedholdings.go); nil loads them each time.
	prepared *preparedHoldings
	// structure is the model's structure as derived (structure.go, VB01_2c)
	// and structureFindings the partition checks' sentences; the structure
	// is the settings' when the model declares none and no deal has assets.
	structure         *projection.Structure
	structureFindings []Finding
	// intercompany are the deals ceded between two entities of the model
	// (intercompany.go, VB01_4c); nil when no deal names intercompany:.
	intercompany []*IntercompanyDeal
	// segments are the company's asset segments with structure
	// (segments.go, VB01_4e); nil without.
	segments *segmentSet
	// inputs are the files the run read (runinputs.go); nil records none.
	inputs *runInputs
	// inputScope names the sensitivity whose files are being loaded before
	// the sensitivity runs (prepareSensitivities), for the manifest's
	// attribution (manifest.go).
	inputScope string
	// lcf is the run's LCF store (lcfstore.go); in memory only when the run names none.
	lcf *lcfStore
	// notesOwner records, by line, the prepared line whose projection logs
	// the reserve method's notes on its model points (us_stat's AG IX), so
	// the run logs them once per line: the base run's, not again in each
	// sensitivity (a copy of shared shares it); nil logs every line's.
	notesOwner *notesOwners
	// held counts the bytes the run's held in-force records take of the
	// in-flight limit (heldrecords.go); nil holds none.
	held *heldBudget
}

// notesOwners is shared.notesOwner.
type notesOwners struct {
	mu sync.Mutex
	by map[string]*preparedLine
}

// claim reports whether pl's projection logs its line's notes: the first
// prepared line of the name to ask holds the line, and keeps it (its
// earned-rate passes log again, into the pass' own log). A nil
// notesOwners lets every line log.
func (n *notesOwners) claim(name string, pl *preparedLine) bool {
	if n == nil {
		return true
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if owner, ok := n.by[name]; ok {
		return owner == pl
	}
	n.by[name] = pl
	return true
}

// engineRuns counts the line projections (engine.Run) the package has
// made, so a test can show a solve projects no line (VB01_2e); engineRan,
// when set (by a test), is called with the line's name at each count, so
// a test of the LCF store sees each line projected, whatever path it took
// (VB01_11a).
var (
	engineRuns atomic.Int64
	engineRan  func(line string)
)

// EngineRuns is the line projections the package has made (engineRuns):
// a test of another package (reporting/compile) shows with it what a run
// graph projected. Never read outside tests.
func EngineRuns() int64 { return engineRuns.Load() }

// recordsProjected counts the records the package's line projections have
// accepted and projected (each record once per projection, grouped or
// seriatim), so a test sees how often a close projects each record
// (IF2a: a record recognized in the period twice, a carried one once).
var recordsProjected atomic.Int64

// RecordsProjected is the records the package's line projections have
// projected (recordsProjected). Never read outside tests.
func RecordsProjected() int64 { return recordsProjected.Load() }

// readsAny reports whether some line's results depend on the scenario.
func readsAny(reads map[string]bool) bool {
	for _, r := range reads {
		if r {
			return true
		}
	}
	return false
}

// assetsReadScenarios reports whether the statements' asset portfolio
// reads interest rate scenarios.
func assetsReadScenarios(fin *financials.Config) bool {
	return fin != nil && fin.Assets != nil && fin.Assets.InterestRates != nil
}

// assetOptions are the asset loader's options for the run: the
// projection's interest rate scenarios, and the pool it selects.
func (sh shared) assetOptions() assets.LoadOptions {
	pool := sh.pool
	if pool == nil {
		pool = &assets.PoolSpec{} // a run's: no portfolio selected
	}
	return assets.LoadOptions{InterestRates: sh.settings.InterestRates, Pool: pool, EmptyRolledHoldings: sh.assetState.emptyFiles, TrackHoldingInputs: sh.assetState.trackFiles}
}

// loadFinancials loads a statements config for the run: its asset
// portfolio on the projection's scenario files, and on the run's one
// scenario in a single run on the projection's scenarios; checked against
// the valuation date.
func (sh shared) loadFinancials(path string) (*financials.Config, error) {
	opts := sh.assetOptions()
	noOwnedAssets := sh.ownAssets != nil && len(sh.ownAssets.portfolios) == 0
	if noOwnedAssets {
		// A shared financials file may name an asset pool even for an
		// entity without a single portfolio. Read its settings without
		// loading the other entities' portfolios.
		opts.Pool = nil
	}
	cfg, err := financials.LoadConfigWith(path, opts)
	if err != nil {
		return nil, err
	}
	if err := sh.checkFinancials(cfg); err != nil {
		return nil, err
	}
	if noOwnedAssets && cfg.InvestmentIncome == financials.IncomeAssetPortfolio {
		sh.companyIn().addAll("financials", cfg.SourceFiles)
		return nil, nil // no asset statements for this valuation
	}
	if sh.scenario > 0 {
		return cfg.ForScenario(sh.scenario)
	}
	return cfg, nil
}

// checkFinancials checks a statements config against the projection: its
// valuation date and its lines.
func (sh shared) checkFinancials(cfg *financials.Config) error {
	if err := cfg.CheckValuationDate(sh.settings.ValuationDate); err != nil {
		return err
	}
	var names []string
	for _, l := range sh.settings.Lines {
		names = append(names, l.Name)
	}
	return cfg.CheckLines(names)
}

// loadOptions are the liability assumption loader's options for the run:
// the projection's scenario files (none when it names none). A scenario
// set's own index paths (replaceIndex) carry only the indices its
// valuation's records use (UA1e).
func (sh shared) loadOptions() assumptions.LoadOptions {
	s := sh.settings
	return assumptions.LoadOptions{InterestRates: s.InterestRates, IndexLevels: s.IndexLevels, IndexSubset: sh.replaceIndex}
}

// effectiveScenarios is the scenario list the run projects as a
// multi-scenario run: the -scenarios (or run file) override when given,
// else the projection's scenarios.run when it is more than one scenario;
// "" for a single run (see shared.scenario).
func effectiveScenarios(o Options, set projection.Settings) string {
	if spec := strings.TrimSpace(o.Scenarios); spec != "" {
		return spec
	}
	if set.HasScenarios() && len(set.ScenarioNums) > 1 {
		return set.ScenarioRun
	}
	return ""
}

// anchorsLine reports whether a line's reserve basis anchors to its ledger.
// A new business line never does: nothing of it is in force at the
// valuation date, so its reserves are its basis' own.
func (sh shared) anchorsLine(line string) bool {
	rb := sh.resBasis[line]
	return rb != nil && rb.Anchor && !sh.newBusiness[line]
}

// labelsFor returns the basis labels for a group: a line's own reserve and
// nonforfeiture bases, or for ALL the ones every line uses (or "(by line)").
func (sh shared) labelsFor(group string) basisLabels {
	lb := sh.labels
	if rb, ok := sh.resBasis[group]; ok {
		lb.reserve, lb.reserveSHA = "none", ""
		if rb != nil {
			lb.reserve, lb.reserveSHA = rb.Name(), rb.SourceSHA256
		}
	}
	if nf, ok := sh.nfBasis[group]; ok {
		lb.nonforf, lb.nonforfSHA = "none", ""
		if nf != nil {
			lb.nonforf, lb.nonforfSHA = nf.Label().String(), nf.SourceSHA256
		}
	}
	if _, ok := sh.resBasis[group]; ok { // a line: its own reinsurance
		lb.reinsurance, lb.reinsuranceSHA = "none", ""
		if ts := sh.treaties[group]; ts != nil {
			lb.reinsurance, lb.reinsuranceSHA = ts.SourceFile, ts.SourceSHA256
		}
	}
	return lb
}

// bindReserves gives each line its own copy of its reserve basis at the
// line's discount_rate (reserves.Basis.ForLine: pv_cash_flows takes no rate
// of its own), read from the line's assumptions as it loads them, a
// sensitivity's overlays included, and works out ALL's labels again. lines
// are the lines as projected (a sensitivity's own assumptions). A line whose
// assumptions do not load keeps the file's basis: its own load reports the
// error. prepareLine binds again from the basis it loads, so the engine's
// rate is always the basis'; this binding is for the labels and the run log
// written before the lines load.
func (sh *shared) bindReserves(lines []projection.Line) {
	bound := make(map[string]*reserves.Basis, len(sh.resBasis))
	for name, rb := range sh.resBasis {
		bound[name] = rb
	}
	for _, l := range lines {
		rb := bound[l.Name]
		if rb != nil && (rb.Method == "us_stat" || rb.Method == "account_value" || rb.Method == "cash_value") { // routes by the line's product; labels a UL or IUL line's account or cash value
			bound[l.Name] = rb.ForProduct(l.Product)
			continue
		}
		if rb == nil || rb.Method != "pv_cash_flows" {
			continue
		}
		if basis, err := assumptions.LoadBasisWith(l.Assumptions, sh.basisOptions(l)); err == nil {
			sh.lineIn(l.Name).basis(basis)
			bound[l.Name] = rb.ForLine(basis.DiscountRate)
		}
	}
	sh.resBasis = bound
	sh.setLabels(lines)
}

// setLabels works out ALL's labels: the bases every line uses, or "(by
// line)".
func (sh *shared) setLabels(lines []projection.Line) {
	sh.labels = basisLabels{reserve: "none", nonforf: "none", reinsurance: "none"}
	for i, l := range lines {
		lb := sh.labelsFor(l.Name)
		if i == 0 {
			sh.labels = lb
			continue
		}
		if lb.reserve != sh.labels.reserve || lb.reserveSHA != sh.labels.reserveSHA {
			sh.labels.reserve, sh.labels.reserveSHA = "(by line)", ""
		}
		if lb.nonforf != sh.labels.nonforf || lb.nonforfSHA != sh.labels.nonforfSHA {
			sh.labels.nonforf, sh.labels.nonforfSHA = "(by line)", ""
		}
		if lb.reinsurance != sh.labels.reinsurance || lb.reinsuranceSHA != sh.labels.reinsuranceSHA {
			sh.labels.reinsurance, sh.labels.reinsuranceSHA = "(by line)", ""
		}
	}
}

// anyReserves reports whether some line holds reserves or cash values.
func (sh shared) anyReserves() bool {
	for _, rb := range sh.resBasis {
		if rb != nil {
			return true
		}
	}
	for _, nf := range sh.nfBasis {
		if nf != nil {
			return true
		}
	}
	return false
}

// structureTreaties are the treaties the run's structure is derived with:
// every line's in a run selecting by structure (scopeTreaties), else the
// run's lines'.
func (sh shared) structureTreaties() map[string]*reinsurance.Treaties {
	if sh.scopeTreaties != nil {
		return sh.scopeTreaties
	}
	return sh.treaties
}
