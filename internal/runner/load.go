package runner

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/reserves"
)

// load reads the projection settings, the shared bases and each line's
// reserve basis, and picks the lines to run.
func load(o Options, inputs *runInputs) (shared, []projection.Line, error) {
	return loadWithAssetState(o, inputs, assetLoadState{})
}

type assetLoadState struct {
	emptyFiles map[string]bool
	trackFiles bool
}

func loadWithAssetState(o Options, inputs *runInputs, state assetLoadState) (sh shared, lines []projection.Line, err error) {
	sh.inputs = inputs
	sh.assetState = state
	sh.notesOwner = &notesOwners{by: map[string]*preparedLine{}}
	sh.held = &heldBudget{}
	sh.prepared = newPreparedHoldings()
	if err := projection.CheckRunSizes(o.Workers, o.Batch); err != nil {
		return sh, nil, err
	}
	if o.Valuation {
		// A valuation names its own index scenarios (valuationindex.go).
		set, err := projection.LoadSettingsWithoutIndex(o.Projection)
		if err != nil {
			return sh, nil, err
		}
		sh.settings = *set
	} else if sh.settings, err = projection.LoadSettings(o.Projection); err != nil {
		return sh, nil, err
	}
	if o.Valuation {
		if sh.valuationIndex, sh.settings.IndexLevels, err = valuationIndexLevels(o.ValuationIndex, &sh.settings); err != nil {
			return sh, nil, err
		}
	}
	run := inputs.scoped(scopeRun) // every result reads the projection and its scenario files
	run.addAll("projection", sh.settings.SourceFiles)
	if r := sh.settings.InterestRates; r != nil {
		run.addHashed("scenarios", r.LayoutFile, r.LayoutSHA256)
		run.addHashed("scenarios", r.DataFile, r.DataSHA256)
	}
	index := sh.settings.IndexLevels
	if sh.valuationIndex != nil {
		index = sh.valuationIndex // a valuation's named set, whatever its runs read (valuationindex.go)
	}
	if l := index; l != nil && l.LayoutFile != "" {
		run.addHashed("scenarios", l.LayoutFile, l.LayoutSHA256)
		run.addHashed("scenarios", l.DataFile, l.DataSHA256)
	}
	sh.scenario = singleScenario(o, sh.settings)
	if sh.settings.Lines, sh.notes, err = oldFormLines(sh.settings.Lines); err != nil {
		return sh, nil, fmt.Errorf("%s: %w", o.Projection, err)
	}
	sh.newBusiness = map[string]bool{}
	for _, l := range sh.settings.Lines {
		if l.SalesOnly() {
			sh.newBusiness[l.Name] = true
		}
	}
	scope, err := resolveScope(o, &sh.settings)
	if err != nil {
		return sh, nil, err
	}
	if scope != nil {
		// A selection by structure never stops for a product it brings in
		// that does not load (left out, with a note), nor for holding no
		// product (the run projects its portfolios, or nothing).
		var left []string
		// Only selected lines need record-dependent band checks. Reuse the
		// checked sets for eligibility, reserve loading and projection.
		scope.view.checkMappedBands(&sh.settings, scope.lines)
		if o.Select.Own {
			// A valuation's own lines: one that does not load stops it, as
			// in a run of every line (PF1d).
			lines, sh.ownAssets = scope.lines, scope.assets
		} else {
			lines, left = sh.loadable(o, scope)
		}
		sh.notes = append(sh.notes, scope.notes...)
		sh.notes = append(sh.notes, left...)
		if !o.Gross {
			sh.scopeTreaties = scope.view.treaties
		}
	} else if lines, err = selectLines(sh.settings.Lines, o.Lines); err != nil {
		return sh, nil, err
	}
	if st := sh.settings.Structure; st != nil {
		run.addAll("structure", st.Files) // what a line is in, and what backs it
	}
	sh.notes = append(sh.notes, partialRunWarnings(sh.settings.Lines, lines)...)
	if err := sh.loadLineSettings(o, scope, lines); err != nil {
		return sh, nil, err
	}
	if o.RecordFilter != nil && o.RecordFilterHash == "" {
		return sh, nil, errors.New("a record filter needs its hash, for the LCF key")
	}
	sh.bindReserves(lines)
	if sh.ledgers, err = loadLedgers(lines, sh); err != nil {
		return sh, nil, err
	}
	sh.recordLines(lines)
	for _, l := range lines {
		sh.anchors = sh.anchors || sh.anchorsLine(l.Name)
	}
	if err := sh.selectPortfolios(o, scope); err != nil {
		return sh, nil, err
	}
	// A selection holding no product projects nothing: statements are
	// built on liabilities, so its portfolios are not projected alone. A
	// model with no products (MF1a) is one too.
	nothing := len(lines) == 0
	if nothing {
		ports := 0
		if sh.pool != nil {
			ports = len(sh.pool.Portfolios)
		}
		if scope != nil {
			sh.selected = scope.opening(0, sh.pool)
		}
		sh.notes = append(sh.notes, scope.empty(ports))
		sh.pool, sh.poolNotes = nil, nil
	}
	sh.noAssets = readsNoAssets(o)
	if err := sh.deriveStructure(o.RejectRows); err != nil {
		return sh, nil, err
	}
	if scope != nil {
		if !nothing {
			sh.selected = scope.opening(len(lines), sh.pool)
		}
		for _, s := range scope.split {
			sh.structureFindings = append(sh.structureFindings, Finding{FindingWarn, s})
		}
	}
	if o.Financials != "none" && !nothing {
		if sh.finCfg, err = sh.loadFinancials(o.Financials); err != nil {
			return sh, nil, err
		}
		sh.recordFinancials()
	}
	if err := sh.loadSegments(lines); err != nil {
		return sh, nil, err
	}
	if o.Detail != "" && o.Out == "" {
		return sh, nil, fmt.Errorf("detail needs an output directory")
	}
	if err := checkGuaranteeKeys(lines, func(l projection.Line) (*assumptions.Basis, error) { return loadBasis(l, sh) }); err != nil {
		return sh, nil, err
	}
	if err := checkIULOptionIndices(lines, sh); err != nil {
		return sh, nil, err
	}
	return sh, lines, nil
}

// loadLineSettings loads what the lines name beside their assumptions: the
// treaties, reserve bases and nonforfeiture bases a line is checked and set
// up on (checkLineBasis, lineEngine), with their notes. scope is the run's
// selection by structure, nil for none.
func (sh *shared) loadLineSettings(o Options, scope *runScope, lines []projection.Line) error {
	// Reinsurance has no run default: a line names its own file or has none.
	// Its treaties are read before its reserve: a valuation reads the
	// product's reserve method for a treaty that reads the reserve.
	var err error
	if scope == nil {
		sh.treaties, err = lineTreaties(&sh.settings, lines)
	} else {
		sh.treaties = make(map[string]*reinsurance.Treaties, len(lines))
		for _, l := range lines {
			sh.treaties[l.Name] = scope.view.treaties[l.Name]
		}
		err = treatyErrors(lines, scope.view.failed)
	}
	if err != nil {
		return err
	}
	if o.Valuation {
		for _, ts := range sh.treaties {
			if ts != nil {
				ts.AtClose = true
			}
		}
	}
	if sh.resBasis, err = lineReserves(o, lines, sh.treaties); err != nil {
		return err
	}
	for _, l := range lines {
		if !o.Valuation && reserves.NoStatutoryBasis(l.Reserve) {
			sh.notes = append(sh.notes, noStatutoryBasisNote(l.Name))
		}
		if rb := sh.resBasis[l.Name]; rb != nil && rb.Method == "us_stat" {
			sh.notes = append(sh.notes, fmt.Sprintf("line %s: reserves on method us_stat (%s): %s", l.Name, rb.SourceFile, yamlx.UnvettedNote))
			for _, n := range rb.Notes(l.Product) {
				sh.notes = append(sh.notes, fmt.Sprintf("line %s: %s", l.Name, n))
			}
		}
	}
	// An endowment line takes a nonforfeiture basis only when it names its
	// own (USL01_2b): the run's does not apply to it.
	nfFile := func(l projection.Line) string {
		if l.Product == projection.ProductEndowment && l.Nonforfeiture == "" {
			return "none"
		}
		return l.Nonforfeiture
	}
	if sh.nfBasis, err = lineBases(lines, o.Nonforfeiture, nfFile, reserves.LoadUSSNFL); err != nil {
		return err
	}
	if o.Gross {
		sh.treaties = map[string]*reinsurance.Treaties{}
	}
	return nil
}

// selectPortfolios picks the run's asset portfolios (sh.pool), by structure
// under scope; no holding is read.
func (sh *shared) selectPortfolios(o Options, scope *runScope) (err error) {
	if scope == nil {
		sh.pool, sh.poolNotes, err = selectPool(o, sh.settings)
	} else {
		sh.pool, sh.poolNotes, err = selectScopedPool(o, sh.settings, scope)
	}
	return err
}

// singleScenario is the projection's one scenario, which a single run is
// on; 0 with none, or with several.
func singleScenario(o Options, set projection.Settings) int {
	if strings.TrimSpace(o.Scenarios) == "" && set.HasScenarios() && len(set.ScenarioNums) == 1 {
		return set.ScenarioNums[0]
	}
	return 0
}

// checkIULOptionIndices checks each shared legacy US statutory settings
// file against the indices in the model's layout and on its IUL lines. A
// partial run can use a file shared with an unselected line that declares
// its own index.
func checkIULOptionIndices(lines []projection.Line, sh shared) error {
	reserveFile := func(line projection.Line) string { return line.Reserve.StatutoryBasis }
	sharedWithUnselected := map[string]bool{}
	if len(lines) < len(sh.settings.Lines) {
		selected := map[string]bool{}
		for _, line := range lines {
			selected[line.Name] = true
		}
		for _, line := range sh.settings.Lines {
			if !selected[line.Name] && projection.ProductTakesIndexedULOptionPricing(line.Product) {
				sharedWithUnselected[reserveFile(line)] = true
			}
		}
	}
	checked := map[string]bool{}
	for _, line := range lines {
		rb := sh.resBasis[line.Name]
		names := rb.IULOptionIndices()
		if len(names) == 0 || checked[rb.SourceFile] || sharedWithUnselected[rb.SourceFile] {
			continue
		}
		checked[rb.SourceFile] = true
		known := map[string]bool{}
		if layout := sh.settings.IndexLevels; layout != nil {
			for _, name := range layout.Indices {
				known[name] = true
			}
		}
		if !slices.ContainsFunc(names, func(name string) bool { return !known[name] }) {
			continue
		}
		for _, candidate := range lines {
			if !projection.ProductTakesIndexedULOptionPricing(candidate.Product) || reserveFile(candidate) != rb.SourceFile {
				continue
			}
			basis, err := assumptions.LoadBasisWith(candidate.Assumptions, sh.basisOptions(candidate))
			if err != nil {
				return lineErr(candidate.Name, err)
			}
			for _, name := range basis.IndexNames(projection.ProductBlocks(candidate.Product)) {
				known[name] = true
			}
		}
		for _, name := range names {
			if !known[name] {
				return fmt.Errorf("%s: ag35_pricing.by_index: unknown indexed universal life index %q", rb.SourceFile, name)
			}
		}
	}
	return nil
}

// checkGuaranteeKeys refuses two lines whose secondary guarantees would
// share a column in the company results, where each is keyed
// <line>_<guarantee> (projection.Aggregate.KeyGuaranteesByLine): line x
// with guarantee y_z and line x_y with guarantee z. Only a line whose name
// starts with another's and _ can collide, so only those lines' bases are
// read (basis); one that fails to load is left to its own load to report.
func checkGuaranteeKeys(lines []projection.Line, basis func(projection.Line) (*assumptions.Basis, error)) error {
	var maybe []projection.Line
	for _, a := range lines {
		for _, b := range lines {
			if a.Name != b.Name && (strings.HasPrefix(b.Name, a.Name+"_") || strings.HasPrefix(a.Name, b.Name+"_")) &&
				projection.ProductTakes(a.Product, projection.SecondaryGuaranteeFields[0]) {
				maybe = append(maybe, a)
				break
			}
		}
	}
	if len(maybe) < 2 {
		return nil
	}
	type keyed struct{ line, guarantee string }
	seen := map[string]keyed{}
	var errs []error
	for _, l := range maybe {
		b, err := basis(l)
		if err != nil {
			continue
		}
		var ul *assumptions.UniversalLife
		switch {
		case b.UniversalLife != nil:
			ul = b.UniversalLife
		case b.IndexedUniversalLife != nil:
			ul = b.IndexedUniversalLife.UL
		}
		if ul == nil {
			continue
		}
		for _, g := range ul.SecondaryGuarantees {
			key := l.Name + "_" + g.Name
			if o, ok := seen[key]; ok && o.line != l.Name {
				errs = append(errs, fmt.Errorf("lines %s (guarantee %s) and %s (guarantee %s) would share the company results' guarantee columns, keyed %s (<line>_<guarantee>): rename a line or a guarantee",
					o.line, o.guarantee, l.Name, g.Name, key))
				continue
			}
			seen[key] = keyed{l.Name, g.Name}
		}
	}
	return errors.Join(errs...)
}

// Check loads every input a run would use (settings, shared bases, and each
// selected line set up as Run sets it up: assumptions, engine, treaties,
// earned rates, in-force layout and header, or sales plan) without
// projecting anything, and runs Run's class check (checkClasses), the one
// read of the in-force records it makes. With scenarios, it checks every
// line has them.
func Check(o Options) error {
	var errs []error
	if strings.TrimSpace(o.Scenarios) != "" {
		if _, _, err := parseScenarios(o.Scenarios); err != nil {
			errs = append(errs, err)
		}
	}
	sh, lines, err := load(o, nil)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	o.Scenarios = effectiveScenarios(o, sh.settings)
	if err := checkClasses(o, sh, lines); err != nil {
		errs = append(errs, err)
	}
	var pls []*preparedLine
	for _, line := range lines {
		pl, err := checkLine(line, sh)
		if err != nil {
			errs = append(errs, lineErr(line.Name, err))
			continue
		}
		pls = append(pls, pl)
	}
	if o.Sensitivities != "" {
		if _, err := prepareSensitivities(o, sh, lines); err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil || strings.TrimSpace(o.Scenarios) == "" {
		return err
	}
	_, _, err = scenarioList(o.Scenarios, pls, sh.settings)
	return err
}

// checkLine sets a line up as Run does (prepareLine) and, for an in-force
// line, reads its in-force file's header through the reader Run uses
// (inforceReader); no record is read.
func checkLine(line projection.Line, sh shared) (*preparedLine, error) {
	pl, err := prepareLine(line, sh)
	if err != nil || pl.plan != nil {
		return pl, err
	}
	f, err := yamlx.Open(line.Inforce)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := pl.inforceReader(f, sh); err != nil {
		return nil, err
	}
	return pl, nil
}

// lineLayout is the layout a line's records are read in: an in-force
// line's in-force layout, or a new-sales line's plan's cells layout, with
// the plan loaded (nil for an in-force line). An in-force layout reads
// the records as the basis takes them (InforceLayout.ForBasis).
func lineLayout(line projection.Line, basis *assumptions.Basis, inh *Inherit) (*projection.InforceLayout, *Plan, error) {
	if line.SalesOnly() {
		p, err := loadLinePlan(line, basis, inh)
		if err != nil {
			return nil, nil, err
		}
		return p.Layout, p, nil
	}
	l, err := projection.LoadInforceLayout(line.InforceLayout)
	if err != nil {
		return nil, nil, err
	}
	return l.ForBasis(basis), nil, nil
}

// loadBasis loads a line's liability assumptions and checks them, and the
// line's reserve method, against the line's product type.
func loadBasis(line projection.Line, sh shared) (*assumptions.Basis, error) {
	opts := sh.basisOptions(line)
	// The line's checks run with the basis' own (assumptions.LoadOptions
	// Check), so a file's errors come in one report.
	opts.Check = func(basis *assumptions.Basis) error { return checkLineBasis(line, sh, basis) }
	basis, err := assumptions.LoadBasisWith(line.Assumptions, opts)
	if err != nil {
		return nil, err
	}
	sh.lineIn(line.Name).basis(basis)
	if ov, ok := sh.overlays[line.Name]; ok {
		basis.Name += "+" + ov.sensitivity
	}
	return basis, nil
}

// checkLineBasis checks a line's basis against its product type, its
// nonforfeiture basis, financials, treaties and reserve method; every
// error, joined. A treaty's errors name its file.
func checkLineBasis(line projection.Line, sh shared, basis *assumptions.Basis) error {
	var errs []error
	errs = append(errs, projection.CheckBasis(line.Product, basis))
	if nf := sh.nfBasis[line.Name]; nf != nil && !nf.TakesModifiedPremiums() {
		errs = append(errs, projection.CheckModifiedPremiums(line.Product, basis))
	}
	if sh.nfBasis[line.Name] == nil && basis.ElectsETI() {
		errs = append(errs, errNoETIBasis)
	}
	if basis.PolicyLoans != nil && sh.finCfg != nil {
		if err := sh.finCfg.CheckLoans(); err != nil { // policy loans: not yet with an asset portfolio
			errs = append(errs, lineErr(line.Name, err))
		}
	}
	if readsPool(basis, sh.finCfg) {
		errs = append(errs, checkPortfolioSource(sh, basis))
	}
	errs = append(errs, checkEarnedIncome(sh.finCfg, basis))
	if ts := sh.treaties[line.Name]; ts != nil {
		if err := projection.CheckTreaties(line.Product, ts); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", ts.SourceFile, err))
		}
		errs = append(errs, projection.CheckTreatyScenarios(ts, basis), projection.CheckTreatyReserves(ts, sh.resBasis[line.Name] != nil))
	}
	if rb := sh.resBasis[line.Name]; rb != nil {
		cashValues := projection.ProductTakesAccountValue(line.Product) || sh.nfBasis[line.Name] != nil || len(basis.CashValues.Values()) > 0
		errs = append(errs, rb.CheckLine(line.Product, cashValues), rb.CheckMortality(line.Product, basis))
	}
	errs = append(errs, reserves.ResolveMinimumRates(basis)) // the Model 805 minimum cash value rates (reserves/us_model805.go)
	return errors.Join(errs...)
}

// errNoETIBasis refuses extended term on a line with no nonforfeiture
// basis: its term NSPs price the cover, so no policy could take it (the
// engine refuses each policy; this says so before the run).
var errNoETIBasis = errors.New("eti_election is 1 but the line has no nonforfeiture basis, so no policy can take extended term. Choose a nonforfeiture basis, or set eti_election to 0 (a lapse takes the cash value)")

// checkTreatyFields checks the in-force layout maps every field a line's
// treaties read (the attributes their rules vary by, and treaty).
func checkTreatyFields(ts *reinsurance.Treaties, layout *projection.InforceLayout) error {
	if ts == nil {
		return nil
	}
	var errs []error
	for _, t := range ts.Treaties {
		for _, f := range t.Fields() {
			if !slices.Contains(projection.FieldNames(), f) {
				continue // an in-force attribute: checkAttributes
			}
			if !layout.Maps(f) {
				errs = append(errs, fmt.Errorf("%s: treaty %s reads in-force field %s, which layout %q (%s) does not map", ts.SourceFile, t.Name, f, layout.Name, layout.SourceFile))
			}
		}
	}
	return errors.Join(errs...)
}

// lineReserves builds each line's reserve basis from the setting it is
// projected on (reserveSetting), each setting once.
func lineReserves(o Options, lines []projection.Line, treaties map[string]*reinsurance.Treaties) (map[string]*reserves.Basis, error) {
	bySetting := map[projection.ReserveSetting]*reserves.Basis{}
	out := map[string]*reserves.Basis{}
	for _, l := range lines {
		s := reserveSetting(o, l, treaties[l.Name])
		b, ok := bySetting[s]
		if !ok {
			var err error
			if b, err = reserves.New(s, o.StatutoryValuation); err != nil {
				return nil, lineErr(l.Name, err)
			}
			bySetting[s] = b
		}
		out[l.Name] = b
	}
	return out, nil
}

// reserveSetting is the reserve a line is projected on. A projection uses
// its product's (reserve_method). A valuation does what the valuation
// needs: a US statutory one values the product on the legacy method with
// its statutory_basis, whatever its reserve_method; otherwise it reads the
// product's reserve_method only when the line's treaties read the reserve
// (projection.TreatiesReadReserve), and holds no reserve else.
func reserveSetting(o Options, l projection.Line, ts *reinsurance.Treaties) projection.ReserveSetting {
	switch {
	case !o.Valuation:
		return l.Reserve
	case o.StatutoryValuation && l.Reserve.StatutoryBasis != "":
		return projection.ReserveSetting{Method: "us_stat", StatutoryBasis: l.Reserve.StatutoryBasis}
	case projection.TreatiesReadReserve(ts):
		return l.Reserve
	}
	return projection.ReserveSetting{}
}

// noStatutoryBasisNote is the run's information on a product on legacy US
// statutory with no settings file.
func noStatutoryBasisNote(line string) string {
	return line + ": Legacy US statutory has no settings file, so no reserve is calculated."
}

// lineBases loads each line's basis of one kind (nonforfeiture): the
// line's own file (own), or the run's (runDefault) when it names none. "none" is no basis (nil). Each file is read once, and the
// run's only when a line uses it.
func lineBases[T any](lines []projection.Line, runDefault string, own func(projection.Line) string, load func(string) (*T, error)) (map[string]*T, error) {
	byPath := map[string]*T{}
	out := map[string]*T{}
	for _, l := range lines {
		path := own(l)
		if path == "" {
			path = runDefault
		}
		if path == "none" {
			out[l.Name] = nil
			continue
		}
		b, ok := byPath[path]
		if !ok {
			var err error
			if b, err = load(path); err != nil {
				return nil, lineErr(l.Name, err)
			}
			byPath[path] = b
		}
		out[l.Name] = b
	}
	return out, nil
}

// lineTreaties loads the treaty files the lines name, each once by path,
// and gives each line its treaties: its files' joined in list order, with
// its allowance overrides (reinsurance.Join); nil for a line with none.
// Each line's treaty set is checked as a set, with the line's product
// (projection.CheckTreatySet), and band by band: on the line's own policies
// when the check needs them (bandTreaties), else at the largest shares. Every
// line's errors are reported together, line by line.
func lineTreaties(set *projection.Settings, lines []projection.Line) (map[string]*reinsurance.Treaties, error) {
	out, failed := lineTreatiesEach(set, lines, false)
	if err := treatyErrors(lines, failed); err != nil {
		return nil, err
	}
	return out, nil
}

func treatyErrors(lines []projection.Line, failed map[string]error) error {
	var errs []error
	for _, l := range lines {
		if err := failed[l.Name]; err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// lineTreatiesEach is lineTreaties line by line: each line's treaties, and
// for each line whose files do not load or join, its error (failed).
func lineTreatiesEach(set *projection.Settings, lines []projection.Line, structureOnly bool) (out map[string]*reinsurance.Treaties, failed map[string]error) {
	byPath := map[string]*reinsurance.Treaties{}
	bad := map[string]error{}
	out, failed = map[string]*reinsurance.Treaties{}, map[string]error{}
	for _, l := range lines {
		var links []reinsurance.Link
		var lineErrs []error
		for _, f := range l.Reinsurance {
			ts, ok := byPath[f.Path]
			if !ok && bad[f.Path] == nil {
				var err error
				if ts, err = reinsurance.Load(f.Path); err != nil {
					bad[f.Path] = err
				} else {
					byPath[f.Path] = ts
				}
			}
			if err := bad[f.Path]; err != nil {
				lineErrs = append(lineErrs, err)
				continue
			}
			links = append(links, reinsurance.Link{Treaties: ts, AllowanceOverrides: f.AllowanceOverrides, OverridesFile: set.SourceFile})
		}
		if len(lineErrs) > 0 {
			failed[l.Name] = fmt.Errorf("line %s: %w", l.Name, errors.Join(lineErrs...))
			continue
		}
		ts, err := joinTreaties(set, l, links, structureOnly, nil)
		if err != nil {
			failed[l.Name] = err
			continue
		}
		out[l.Name] = ts
	}
	return out, failed
}

// JoinLineTreaties checks a set without records: a share read from them is
// unknown, and adds nothing to a band.
func JoinLineTreaties(line, product string, links []reinsurance.Link) (*reinsurance.Treaties, error) {
	return joinTreaties(&projection.Settings{}, projection.Line{Name: line, Product: product}, links, false, nil)
}

// JoinTreatiesForLine joins and checks the treaties as a run does. Return
// the set even on a validation error so the editor can draw its ladders. set
// is the line's projection.
func JoinTreatiesForLine(set *projection.Settings, l projection.Line, links []reinsurance.Link, bounds *reinsurance.ShareBounds) (*reinsurance.Treaties, error) {
	return joinTreaties(set, l, links, false, bounds)
}

func joinTreaties(set *projection.Settings, l projection.Line, links []reinsurance.Link, structureOnly bool, bounds *reinsurance.ShareBounds) (*reinsurance.Treaties, error) {
	line, product := l.Name, l.Product
	ts, err := reinsurance.Join(links)
	if err != nil {
		return nil, lineErr(line, err)
	}
	if ts != nil {
		if ts.Dated() {
			ts = ts.On(calendarOf(set))
		}
		if ts.NeedsRecords() {
			if structureOnly {
				return ts, projection.CheckTreatySet(line, product, ts)
			}
			ts = bandTreaties(set, l, ts, bounds)
		}
		// Each message names the line.
		if err := errors.Join(projection.CheckTreatySet(line, product, ts), ts.CheckBands(line)); err != nil {
			return ts, err
		}
	}
	return ts, nil
}

// basisLines is a basis and the lines that use it, as the run log names
// them: "" when every line does.
type basisLines[T any] struct {
	basis *T
	lines string
}

// basisUse lists the distinct bases of one kind the lines use, in line
// order.
func basisUse[T any](lines []projection.Line, byLine map[string]*T) []basisLines[T] {
	var out []basisLines[T]
	users := map[*T][]string{}
	for _, l := range lines {
		b := byLine[l.Name]
		if b == nil {
			continue
		}
		if users[b] == nil {
			out = append(out, basisLines[T]{basis: b})
		}
		users[b] = append(users[b], l.Name)
	}
	for i := range out {
		if u := users[out[i].basis]; len(u) < len(lines) {
			out[i].lines = "  for lines " + strings.Join(u, ", ")
		}
	}
	return out
}

// reserveMethods names the reserve method of each line for the statement
// header: one name when every line uses the same.
func (sh shared) reserveMethods(lines []projection.Line) string {
	if sh.labels.reserve != "(by line)" {
		return sh.labels.reserve
	}
	var parts []string
	for _, l := range lines {
		parts = append(parts, l.Name+": "+sh.labelsFor(l.Name).reserve)
	}
	return "by line (" + strings.Join(parts, "; ") + ")"
}

// selectLines picks the lines named in spec (all of them when spec is blank).
// NoLines among them names no line: spec "none" selects no lines.
func selectLines(all []projection.Line, spec string) ([]projection.Line, error) {
	if strings.TrimSpace(spec) == "" {
		return all, nil
	}
	byName := map[string]projection.Line{}
	for _, l := range all {
		byName[l.Name] = l
	}
	var out []projection.Line
	seen := map[string]bool{}
	for _, name := range strings.Split(spec, ",") {
		name = strings.TrimSpace(name)
		if name == NoLines {
			continue
		}
		l, ok := byName[name]
		if !ok {
			return nil, fmt.Errorf("-lines: no line of business %q in the projection YAML", name)
		}
		if !seen[name] {
			out = append(out, l)
			seen[name] = true
		}
	}
	return out, nil
}

// loadable are the lines of a selection by structure that load, in order,
// and a run-log note for each left out: a line the selection brings in
// (not one lines: names) whose assumptions, treaty, reserve or
// nonforfeiture file cannot be found or read, or whose in-force file is
// not there. Such a line is left out as a run of every portfolio leaves
// out an incomplete one; a line lines: names still stops the run.
func (sh shared) loadable(o Options, scope *runScope) (keep []projection.Line, notes []string) {
	named := splitList(o.Lines)
	for _, l := range scope.lines {
		if slices.Contains(named, l.Name) {
			keep = append(keep, l)
			continue
		}
		if err := sh.lineLoads(o, l, scope.view); err != nil {
			notes = append(notes, fmt.Sprintf("product %s is left out: %v", l.Name, err))
			continue
		}
		keep = append(keep, l)
	}
	return keep, notes
}

// lineLoads is the first error of loading the files line l names, nil
// when each loads.
func (sh shared) lineLoads(o Options, l projection.Line, view *scopeView) error {
	one := []projection.Line{l}
	if err := view.failed[l.Name]; err != nil {
		return err
	}
	if l.Reserve != (projection.ReserveSetting{}) {
		if _, err := lineReserves(o, one, view.treaties); err != nil {
			return err
		}
	}
	if l.Nonforfeiture != "" {
		if _, err := lineBases(one, o.Nonforfeiture, func(l projection.Line) string { return l.Nonforfeiture }, reserves.LoadUSSNFL); err != nil {
			return err
		}
	}
	if l.Inforce == "" && l.NewBusiness == "" {
		return fmt.Errorf("line %s has no in-force file", l.Name)
	}
	if l.Inforce != "" {
		if _, err := os.Stat(l.Inforce); err != nil {
			return fmt.Errorf("line %s: the in-force file %s cannot be found", l.Name, l.Inforce)
		}
	}
	if l.Assumptions != "" {
		if _, err := assumptions.LoadBasisWith(l.Assumptions, sh.basisOptions(l)); err != nil {
			return err
		}
	}
	return nil
}
