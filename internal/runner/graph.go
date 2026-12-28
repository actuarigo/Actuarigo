package runner

// The runner's entry points for a run graph (VB01_5a): a model loaded once,
// whose lines a graph node projects one (line, scenario) at a time through
// the LCF store, whose blocks it solves, and whose in-force records it reads
// without projecting. The reporting tree's compiler builds nodes over these;
// the runner never imports the reporting tree.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/reserves"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Model is a model loaded for a run graph: its settings, lines, structure
// and bases, loaded once, and the LCF store its options name. Its methods
// are safe for concurrent use: the projections of one line run one at a
// time (a line's engine holds its scenario).
type Model struct {
	reportingKeys  *reportingProjectionKeys // nil outside the explicit reporting key scope
	recordRefusals *recordRefusals          // nil outside a statutory valuation

	o        Options
	sh       shared
	lines    []projection.Line
	mu       sync.Mutex
	variants map[variant]*lineVariant
	prepared map[string]*preparedLine // by line name and variant (variant.name)
	lineMu   map[string]*sync.Mutex
	// spare are, by line name and variant, the prepared lines a scenario's
	// projection takes while the line's own is busy (scenarioLine).
	spare map[string][]*preparedLine
}

// variant is how a LineRun changes the model's lines: gross of treaties,
// under a sensitivity overlay (a stress file), on a reserve basis override.
type variant struct {
	gross                bool
	sensitivity, reserve string
	interest             string // an interest scenario layout in place of the projection's
	index                ScenarioIndex
}

func (v variant) name(line string) string {
	k := line
	if v.gross {
		k += "|gross"
	}
	if v.sensitivity != "" {
		k += "|sensitivity=" + v.sensitivity
	}
	if v.reserve != "" {
		k += "|reserve=" + v.reserve
	}
	if v.interest != "" {
		k += "|interest=" + v.interest
	}
	switch v.index {
	case ScenarioIndexClear:
		k += "|index=none"
	case ScenarioIndexPair:
		k += "|index=paired"
	}
	return k
}

// lineVariant is a variant's shared set-up and the lines it projects in
// place of the model's (a sensitivity's override assumptions); err is why
// it does not load.
type lineVariant struct {
	sh shared
	// changes are the lines the sensitivity run re-projects
	// (sensitivityRun.project: the lines it names, plans or overlays, a
	// line crediting the earned rate on NIER financials under a financials
	// override, a line reading the pool's earned rate), as projected; nil
	// without one. A line it does not change is the base run's line: its
	// key is the base's, so a stress shares the base LCF node of every
	// other line.
	changes map[string]projection.Line
	err     error
}

// LineRun is one projection a graph node asks for: a line on a scenario
// (0: the line's own), on the records a filter keeps (nil: all of them),
// net or gross of its treaties, under a stress, on a reserve basis.
type LineRun struct {
	Line     string
	Scenario int
	// Filter keeps the records a scoped run projects (Options.RecordFilter);
	// FilterHash names it in the LCF key and is required with a filter.
	Filter     func(*projection.ModelPoint) bool
	FilterHash string
	Gross      bool
	// Sensitivity is a sensitivities file holding one sensitivity (a
	// regime's stress file; VB01_5a) the line is projected under, as a
	// sensitivity run of the file projects it (Options.Sensitivities): the
	// same LCF key, so the graph's stress and the command line's
	// sensitivity run share one store entry. A line the sensitivity run
	// does not re-project is the base run's line (an asset-only stress
	// adds no projection of a line reading no earned rate); an anchored
	// line takes the base run's anchoring factors, as there. One
	// sensitivity of a file of several, by its name, is SensitivityIn's
	// (UP2b: a valuation's prudent estimate, one of the model's
	// sensitivities). "" for none.
	Sensitivity string
	// ReserveBasis is a legacy US statutory settings file the line is
	// projected on, on us_stat, in place of its own reserve (a plan's
	// formula_reserve method: VM-20's net premium reserve); its SHA-256 is
	// in the key (reserve_override, listed only when set). "" for none.
	ReserveBasis string
	// Interest is an interest rate scenario layout YAML the line is
	// projected on in place of the projection's scenarios: block, as a run
	// of a projection naming it (scenarios: {interest: <file>}) projects it:
	// every line and the asset pool read it, and Scenario numbers its
	// scenarios (a reporting plan's named scenario set, VB01_11c). Its
	// hashes are the key's interest_scenarios item, as any scenario file's.
	// "" for the projection's own.
	Interest string
	Index    ScenarioIndex
	// RejectRows projects the line as a run with reject_rows does
	// (Options.RejectRows): a row the in-force reader rejects is passed
	// over and counted in the line's value (LineValue.Rejected), not a
	// stop. A basis that leaves rejected records out and values the rest
	// sets it (IFRS 17); its LCF key is the reject_rows run's.
	RejectRows bool
}

// ScenarioIndex controls whether a named interest set replaces the model's
// index scenarios. A paired layout reads published price levels.
type ScenarioIndex uint8

const (
	ScenarioIndexInherit ScenarioIndex = iota
	ScenarioIndexClear
	ScenarioIndexPair
)

// LoadModel loads the model o names, as Run loads it, without projecting.
// o.Out is ignored: graph nodes write their own outputs (VB01_4a).
func LoadModel(o Options) (*Model, error) {
	return LoadRolledModel(o, nil)
}

// LoadRolledModel loads a graph model whose expected run-off wrote
// header-only holdings at the named inputs. Actual models use LoadModel.
func LoadRolledModel(o Options, emptyHoldings map[string]bool) (*Model, error) {
	if o.Log == nil {
		o.Log = io.Discard
	}
	o.Out, o.Detail = "", ""
	sh, lines, err := loadWithAssetState(o, newRunInputs(), assetLoadState{emptyFiles: emptyHoldings})
	if err != nil {
		return nil, err
	}
	var reportingKeys *reportingProjectionKeys
	if o.ReportingProjectionKeys {
		block, err := reportingStructureKey(sh.structure)
		if err != nil {
			return nil, err
		}
		reportingKeys = &reportingProjectionKeys{block: block}
	}
	if sh.lcf, err = openLCFStore(o.Store, o.Log, runRepeatsKeys(o, sh.settings)); err != nil {
		return nil, err
	}
	m := &Model{reportingKeys: reportingKeys, o: o, sh: sh, lines: lines, variants: map[variant]*lineVariant{}, prepared: map[string]*preparedLine{}, lineMu: map[string]*sync.Mutex{}}
	if o.StatutoryValuation {
		m.recordRefusals = &recordRefusals{byLine: map[refusalLine]map[string]*reserves.Refusal{}}
	}
	return m, nil
}

// StoreOff is the one sentence the model's load says about the result
// store: that a store was named but this build saves nothing in it, its
// results could not be reproduced (a build with local changes, or with no
// version stamp); "" when the store saves results or none was named. It is
// the line LoadModel writes to Options.Log, for a caller that passes the
// runner no log (reporting/period: the runner's other lines stay out of a
// valuation's log).
func (m *Model) StoreOff() string {
	if m.sh.lcf == nil {
		return ""
	}
	return m.sh.lcf.off
}

// Lines are the model's lines of business, in the projection's order.
func (m *Model) Lines() []projection.Line { return slices.Clone(m.lines) }

// Structure is the model's structure as derived (VB01_2c): never nil after
// LoadModel when the projection declares or implies one.
func (m *Model) Structure() *projection.Structure { return m.sh.structure }

// AssetStructure is the structure whose holdings and asset segments are
// available to the valuation. Structure still describes the whole model
// for setting validation and for reporting lines not assigned to an entity.
func (m *Model) AssetStructure() *projection.Structure {
	return m.sh.ownAssets.structure(m.sh.structure)
}

// HoldingsPortfolios are the model's declared portfolios the valuation
// can read, regardless of whether the financials project them.
func (m *Model) HoldingsPortfolios() []projection.AssetPortfolio {
	return m.sh.ownAssets.portfoliosIn(m.sh.settings.Portfolios)
}

// Settings are the model's projection settings.
func (m *Model) Settings() projection.Settings { return m.sh.settings }

// Scenarios are the interest rate scenarios the model's run projects, as Run
// would: the options' or the projection's list; {0} for a run on each line's
// own scenario, {n} for a run on the projection's one scenario n.
func (m *Model) Scenarios() ([]int, error) {
	spec := effectiveScenarios(m.o, m.sh.settings)
	if strings.TrimSpace(spec) == "" {
		return []int{m.sh.scenario}, nil
	}
	pls := make([]*preparedLine, 0, len(m.lines))
	for _, l := range m.lines {
		pl, err := m.line(l.Name, variant{})
		if err != nil {
			return nil, err
		}
		pls = append(pls, pl)
	}
	nums, _, err := scenarioList(spec, pls, m.sh.settings)
	return nums, err
}

// ReadsScenarios reports whether the line's result depends on the scenario;
// a line that reads none has one result (scenario 0 in its key).
func (m *Model) ReadsScenarios(line string) (bool, error) {
	pl, err := m.line(line, variant{})
	if err != nil {
		return false, err
	}
	return readsScenarios(pl), nil
}

// IndexNames lists a line's named index strategies.
func (m *Model) IndexNames(line string) ([]string, error) {
	if l := slices.IndexFunc(m.lines, func(l projection.Line) bool { return l.Name == line }); l >= 0 && !projection.ProductTakesStrategies(m.lines[l].Product) {
		return nil, nil
	}
	pl, err := m.line(line, variant{})
	if err != nil {
		return nil, err
	}
	return pl.basis.IndexNames(projection.ProductBlocks(pl.line.Product)), nil
}

// variantOf is r's variant, the sensitivity dropped for a line it does
// not change.
func (m *Model) variantOf(r LineRun) (variant, error) {
	v := variant{gross: r.Gross, sensitivity: r.Sensitivity, reserve: r.ReserveBasis, interest: r.Interest, index: r.Index}
	if v.sensitivity == "" {
		return v, nil
	}
	m.mu.Lock()
	lv := m.variantLocked(variant{gross: v.gross, sensitivity: v.sensitivity, interest: v.interest, index: v.index})
	m.mu.Unlock()
	if lv.err != nil {
		return v, lv.err
	}
	if _, ok := lv.changes[r.Line]; !ok {
		v.sensitivity = ""
	}
	return v, nil
}

// variantLocked is v's set-up, loaded on first use; the model's lock is
// held.
func (m *Model) variantLocked(v variant) *lineVariant {
	if lv, ok := m.variants[v]; ok {
		return lv
	}
	lv := &lineVariant{sh: m.sh}
	m.variants[v] = lv
	if v.gross {
		lv.sh.treaties = map[string]*reinsurance.Treaties{}
	}
	if v.interest != "" {
		readsIndex := slices.ContainsFunc(m.lines, func(l projection.Line) bool { return projection.ProductTakesStrategies(l.Product) })
		lv.err = lv.interestScenarios(v.interest, v.index, readsIndex)
	}
	if v.sensitivity != "" && lv.err == nil {
		lv.err = lv.sensitivity(m.o, m.lines, v.sensitivity, m.sh)
	}
	if v.reserve != "" && lv.err == nil {
		rb, err := reserves.NewStatutory(v.reserve, m.o.StatutoryValuation)
		if err != nil {
			lv.err = err
		} else {
			bound := maps.Clone(lv.sh.resBasis)
			for _, l := range m.lines {
				// Routed by the line's product, as a line's own us_stat
				// basis is (bindReserves; US4: the VM-20 chapter's NPR).
				bound[l.Name] = rb.ForProduct(l.Product)
			}
			lv.sh.resBasis = bound
			lv.sh.setLabels(m.lines)
		}
	}
	return lv
}

// sensitivity lays the file's one sensitivity over the variant as a
// sensitivity run does (prepareSensitivities, runSensitivities).
func (lv *lineVariant) sensitivity(o Options, lines []projection.Line, path string, base shared) error {
	so := o
	path, name := SplitSensitivity(path)
	so.Sensitivities, so.SensitivitiesRun = path, nil
	if name != "" {
		so.SensitivitiesRun = []string{name} // one of the file's, by its name (UP2b)
	}
	sh := lv.sh
	sh.inputs = newRunInputs() // the graph keeps no run manifest
	check := sh
	if sh.replaceIndex {
		// Validation visits every line, including business omitted from
		// this set. Its ordinary inputs suffice to validate the overlay;
		// prepareLine binds the actual paired paths when a line is run.
		check.settings, check.scenario, check.replaceIndex = base.settings, base.scenario, false
	}
	srs, err := prepareSensitivities(so, check, lines)
	if err != nil {
		return err
	}
	if len(srs) != 1 {
		return fmt.Errorf("%s: a stress file holds one sensitivity, not %d", path, len(srs))
	}
	s := srs[0]
	if s.finCfg != nil {
		sh.finCfg = s.finCfg
		if sh.replaceIndex {
			finPath := s.Financials
			if finPath == "" {
				finPath = o.Financials
			}
			financials := sh
			if s.pool != nil {
				financials.pool = s.pool
			}
			sh.finCfg, err = financials.loadFinancials(finPath)
			if err != nil {
				return err
			}
		}
	}
	if s.pool != nil {
		sh.stressPool = &stressPool{spec: s.pool, strategy: s.Strategy != ""}
	}
	sh.overlays, sh.sensitivity = s.overlays, s.Name
	projected := make([]projection.Line, len(lines))
	lv.changes = map[string]projection.Line{}
	for i, l := range lines {
		projected[i] = l
		over, ok := s.project[l.Name]
		if !ok {
			continue
		}
		projected[i] = over
		lv.changes[l.Name] = over
	}
	sh.bindReserves(projected)
	lv.sh = sh
	return nil
}

// interestScenarios puts the interest scenario file path in place of the
// projection's scenarios: block, as a projection naming it as its
// scenarios: interest projects (every line and the asset pool read it; one
// scenario is a single run on it). The projection's index file stays, and
// must have as many scenarios, when a line reads it (readsIndex: a line
// whose product takes indexed strategies); when none does and the counts
// differ, it is dropped.
func (lv *lineVariant) interestScenarios(path string, index ScenarioIndex, readsIndex bool) error {
	r, err := scenarios.LoadInterestRates(path)
	if err != nil {
		return err
	}
	n := len(r.Scenarios)
	set := lv.sh.settings
	if index != ScenarioIndexInherit {
		set.IndexLevels = nil
		if index == ScenarioIndexPair {
			levels, err := scenarios.LoadIndexLevels(scenarios.PairedIndexLayout(path))
			if err != nil {
				return err
			}
			levels.PriceReturns = true
			set.IndexLevels = &levels
		}
		lv.sh.replaceIndex = true
	}
	if index == ScenarioIndexInherit && lv.sh.valuationIndex != nil {
		set.IndexLevels = valuationIndexOn(lv.sh.valuationIndex, n) // a valuation's own (valuationindex.go)
	}
	set.IndexLevels = flatOn(set.IndexLevels, n) // a valuation's flat index, on the set's paths
	if l := set.IndexLevels; l != nil && !readsIndex && index == ScenarioIndexInherit && len(l.Scenarios) != n {
		set.IndexLevels = nil // no line reads it: its count does not matter
	}
	if l := set.IndexLevels; l != nil && len(l.Scenarios) != n {
		return fmt.Errorf("interest scenarios %s: %d scenarios, and the projection's index file %s has %d", filepath.Base(path), n, filepath.Base(l.LayoutFile), len(l.Scenarios))
	}
	set.InterestRates = &r
	set.ScenarioNums = make([]int, n)
	for i := range set.ScenarioNums {
		set.ScenarioNums[i] = i + 1
	}
	set.ScenarioRun = "1"
	lv.sh.scenario = 1
	if n > 1 {
		set.ScenarioRun = fmt.Sprintf("1-%d", n)
		lv.sh.scenario = 0
	}
	lv.sh.settings = set
	lv.sh.inputs = newRunInputs() // the graph keeps no run manifest
	return nil
}

// line is the prepared line in variant v.
func (m *Model) line(name string, v variant) (*preparedLine, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := v.name(name)
	if pl, ok := m.prepared[key]; ok {
		return pl, nil
	}
	pl, err := m.prepareLocked(name, v)
	if err != nil {
		return nil, err
	}
	m.prepared[key] = pl
	if m.lineMu[key] == nil {
		m.lineMu[key] = &sync.Mutex{}
	}
	return pl, nil
}

// prepareLocked prepares line name under variant v, with m.mu held.
func (m *Model) prepareLocked(name string, v variant) (*preparedLine, error) {
	i := slices.IndexFunc(m.lines, func(l projection.Line) bool { return l.Name == name })
	if i < 0 {
		return nil, fmt.Errorf("line %s is not a line of the model", name)
	}
	lv := m.variantLocked(v)
	if lv.err != nil {
		return nil, lv.err
	}
	line := m.lines[i]
	if over, ok := lv.changes[name]; ok {
		line = over
	}
	pl, err := prepareLine(line, lv.sh)
	if err != nil {
		return nil, err
	}
	pl.reportingKeys = m.reportingKeys
	if m.recordRefusals != nil && pl.plan == nil && pl.resBasis != nil && pl.resBasis.Method == "us_stat" {
		pl.refusalScope = &recordRefusalScope{records: m.recordRefusals, reserve: v.reserve}
	}
	return pl, nil
}

// scenarioLine is the prepared line a projection of scenario sc of line
// name under variant v runs on, held until release: the line's own (pl)
// when it is free, else a spare prepared as it was, so the scenarios of one
// line project side by side, each on its own engine (LIM-VMS-005). A
// spare's set-up at rest is the line's own (scenario, earned path and
// bases are set per projection and put back), so a scenario gives the same
// result on either. The same scenario asked twice waits for the first (the
// second then reads the store). A line that anchors its reserves takes its
// own line only: its factors come from its first projection
// (pl.factors), so its projections stay in order. Scenario 0 (a line run on
// the basis' own scenario) does the same.
func (m *Model) scenarioLine(name string, v variant, sc int, pl *preparedLine) (_ *preparedLine, release func(), err error) {
	if sc <= 0 || (pl.ledger != nil && m.shared(v).anchorsLine(name)) {
		return pl, m.lock(name, v), nil
	}
	key := v.name(name)
	m.mu.Lock()
	same := m.lineMu[key+"#"+strconv.Itoa(sc)]
	if same == nil {
		same = &sync.Mutex{}
		m.lineMu[key+"#"+strconv.Itoa(sc)] = same
	}
	own := m.lineMu[key]
	m.mu.Unlock()
	same.Lock()
	if own.TryLock() {
		return pl, func() { own.Unlock(); same.Unlock() }, nil
	}
	m.mu.Lock()
	var spare *preparedLine
	if n := len(m.spare[key]); n > 0 {
		spare, m.spare[key] = m.spare[key][n-1], m.spare[key][:n-1]
	} else if spare, err = m.prepareLocked(name, v); err != nil {
		m.mu.Unlock()
		same.Unlock()
		return nil, nil, err
	}
	m.mu.Unlock()
	return spare, func() {
		m.mu.Lock()
		if m.spare == nil {
			m.spare = map[string][]*preparedLine{}
		}
		m.spare[key] = append(m.spare[key], spare)
		m.mu.Unlock()
		same.Unlock()
	}, nil
}

// shared is variant v's set-up (loaded by line before).
func (m *Model) shared(v variant) shared {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.variantLocked(v).sh
}

func (m *Model) lock(name string, v variant) func() {
	m.mu.Lock()
	mu := m.lineMu[v.name(name)]
	m.mu.Unlock()
	mu.Lock()
	return mu.Unlock
}

func (m *Model) options(r LineRun) (Options, error) {
	o := m.o
	o.Log, o.Progress = io.Discard, nil
	if r.Filter != nil {
		if r.FilterHash == "" {
			return o, errors.New("a record filter needs its hash, for the LCF key")
		}
		o.RecordFilter, o.RecordFilterHash = r.Filter, r.FilterHash
	}
	o.Gross = r.Gross
	o.RejectRows = o.RejectRows || r.RejectRows
	return o, nil
}

// prepare is r's variant, its prepared line and its options. Under a
// stress, a line reading the asset pool's earned rate is refused unless
// keyOnly (its stressed value is its block's solve under the stress,
// BlockSolve.Sensitivity, VB01_12a; LineKey still names its inputs), and
// an anchored line is given the base run's anchoring factors
// (baseFactors).
func (m *Model) prepare(ctx context.Context, r LineRun, keyOnly bool) (variant, *preparedLine, Options, error) {
	v, err := m.variantOf(r)
	if err != nil {
		return v, nil, Options{}, err
	}
	pl, err := m.line(r.Line, v)
	if err != nil {
		return v, nil, Options{}, err
	}
	if !keyOnly && v.sensitivity != "" && readsPool(pl.basis, m.shared(v).finCfg) {
		// Its stressed value is solved with its block's assets (the earned
		// path settled under the stress): no line run gives it.
		return v, nil, Options{}, fmt.Errorf("line %s reads the asset pool's earned rate: under stress %s its value is its block's solve under the stress (BlockSolve.Sensitivity), not a line run", r.Line, v.sensitivity)
	}
	o, err := m.options(r)
	if err != nil {
		return v, pl, o, err
	}
	if v.sensitivity != "" {
		err = m.baseFactors(ctx, r, v, pl)
	}
	return v, pl, o, err
}

// baseFactors gives the stressed line pl the base run's anchoring factors,
// as a sensitivity run hands each line the base run's (runSingle,
// scenarioSet.run): the base line's (r without the stress) on the model's
// first scenario, from the LCF store or projected (and stored). The base
// line's own factors are left as they were, so its key does not move. A
// line that does not anchor, or already holds its factors, is left alone.
func (m *Model) baseFactors(ctx context.Context, r LineRun, v variant, pl *preparedLine) error {
	sh := m.shared(v)
	unlock := m.lock(r.Line, v)
	need := pl.factors == nil && pl.ledger != nil && sh.anchorsLine(pl.line.Name)
	unlock()
	if !need {
		return nil
	}
	b := r
	b.Sensitivity = ""
	if b.Scenario > 0 && b.Interest != "" {
		b.Scenario = 1 // the first scenario of the file it is projected on
	} else if b.Scenario > 0 {
		reads, err := m.ReadsScenarios(r.Line)
		if err != nil {
			return err
		}
		if reads {
			nums, err := m.Scenarios()
			if err != nil {
				return err
			}
			if len(nums) > 0 && nums[0] > 0 {
				b.Scenario = nums[0] // the base run's factors are its first scenario's
			}
		}
	}
	var blr *lineResult
	if coupled, err := m.ReadsPool(b); err != nil {
		return err
	} else if coupled {
		// A line reading the pool's earned rate: the base held solve's
		// final pass (VB01_12a), never a plain line run, which has no
		// earned path.
		if blr, err = m.heldBase(ctx, b); err != nil {
			return fmt.Errorf("line %s, the base run's anchoring factors: %w", r.Line, err)
		}
	} else {
		bv, bpl, bo, err := m.prepare(ctx, b, false)
		if err != nil {
			return err
		}
		bunlock := m.lock(b.Line, bv)
		saved := bpl.factors
		bval, err := m.projectLocked(ctx, b, bv, bpl, bo)
		bpl.factors = saved
		bunlock()
		if err != nil {
			return fmt.Errorf("line %s, the base run's anchoring factors: %w", r.Line, err)
		}
		blr = bval.lr
	}
	unlock = m.lock(r.Line, v)
	defer unlock()
	if pl.factors == nil && blr.info != nil && blr.info.anchored {
		pl.factors = blr.info.factors
	}
	return nil
}

// heldBase is a line reading the pool's earned rate as the base held solve
// of its block gives it (VB01_12a): b's block solved with no starting
// assets (the segment as held) on b's scenario (the model's first when 0),
// interest file and gross, the block's other lines their base line runs;
// the line's result of the final pass.
func (m *Model) heldBase(ctx context.Context, b LineRun) (*lineResult, error) {
	st := m.sh.structure
	var block *projection.Block
	if st != nil {
		block = st.BlockOf(b.Line)
	}
	if block == nil {
		return nil, fmt.Errorf("line %s reads the asset pool's earned rate and is in no block", b.Line)
	}
	sc := b.Scenario
	if sc == 0 {
		nums, err := m.Scenarios()
		if err != nil {
			return nil, err
		}
		if len(nums) > 0 {
			sc = nums[0]
		}
	}
	results := map[string]*LineValue{}
	for _, name := range block.Lines {
		r := LineRun{Line: name, Interest: b.Interest, Index: b.Index, Gross: b.Gross}
		if coupled, err := m.ReadsPool(r); err != nil {
			return nil, err
		} else if coupled {
			continue
		}
		reads, err := m.ReadsScenarios(name)
		if err != nil {
			return nil, err
		}
		if reads {
			r.Scenario = sc
		}
		v, err := m.ProjectLine(ctx, r)
		if err != nil {
			return nil, err
		}
		results[name] = v
	}
	out, err := m.SolveBlock(ctx, BlockSolve{Block: block.Name, Scenarios: []int{sc}, Interest: b.Interest, Index: b.Index, Gross: b.Gross,
		Results: []map[string]*LineValue{results}})
	if err != nil {
		return nil, err
	}
	if !out.Settled {
		return nil, fmt.Errorf("the base held solve of block %s did not settle: %s", block.Name, out.Reason)
	}
	if len(out.Lines) == 0 || out.Lines[0][b.Line] == nil {
		return nil, fmt.Errorf("the base held solve of block %s gave no value for line %s", block.Name, b.Line)
	}
	return out.Lines[0][b.Line].lr, nil
}

// LineKey is the LCF key (VB01_1c) of the projection r asks for, and its
// listing: every basis that needs the same projection gets the same key.
//
// A line reading the asset pool's earned rate under a stress (ReadsPool)
// has a key too, with no earned path in it: its value is its block's solve
// under the stress, whose node key holds this key.
func (m *Model) LineKey(r LineRun) (store.Hash, string, error) {
	v, pl, o, err := m.prepare(context.Background(), r, true)
	if err != nil {
		return "", "", err
	}
	unlock := m.lock(r.Line, v)
	defer unlock()
	k, err := m.key(pl, o, r, v)
	if err != nil {
		return "", "", err
	}
	return k.Hash(), k.String(), nil
}

// key is the line's key on r's scenario; the caller holds the line's lock.
func (m *Model) key(pl *preparedLine, o Options, r LineRun, v variant) (lcfKey, error) {
	sh := m.shared(v)
	saved := pl.engine.Scenario()
	defer func() {
		if saved != pl.engine.Scenario() && saved > 0 {
			pl.engine.SetScenario(saved)
		}
	}()
	if r.Scenario > 0 && r.Scenario != pl.engine.Scenario() {
		if err := pl.engine.SetScenario(r.Scenario); err != nil {
			return lcfKey{}, err
		}
	}
	overlay, err := lineOverlayHash(sh, pl.line.Name)
	if err != nil {
		return lcfKey{}, err
	}
	var sum func(string) (string, error)
	if sh.lcf != nil {
		sum = sh.lcf.sum
	}
	k, err := pl.lcfKey(o, sh, overlay, nil, sum)
	if err != nil || v.reserve == "" {
		return k, err
	}
	if sum == nil {
		sum = fileSHA256
	}
	k.ReserveOverride, err = sum(v.reserve)
	return k, err
}

// LineValue is one line's projected result, as the LCF store holds it.
type LineValue struct {
	Key      store.Hash
	Line     string
	Scenario int // the scenario it was projected on, 0 for the line's own
	lr       *lineResult
}

// Total is the line's total aggregate.
func (v *LineValue) Total() *projection.Aggregate { return v.lr.res.Groups[projection.TotalGroup] }

// Groups are the line's aggregates by group (plan code), with the total.
func (v *LineValue) Groups() map[string]*projection.Aggregate { return v.lr.res.Groups }

// NetCashFlows is the liability net cash flow by month the statements'
// asset projection receives (financials.LiabilityNetCashFlows).
func (v *LineValue) NetCashFlows() []float64 {
	if t := v.Total(); t != nil {
		return financials.LiabilityNetCashFlows(t)
	}
	return nil
}

// Rejected are the line's rejected records by reason (no reporting unit,
// a bad row, a record the projection refuses); nil when none was rejected.
func (v *LineValue) Rejected() map[string]int {
	if v.lr.info == nil || len(v.lr.info.rejectedReasons) == 0 {
		return nil
	}
	return maps.Clone(v.lr.info.rejectedReasons)
}

// ProjectLine is the projection r asks for, with no output folder: from the
// LCF store when its key is stored, else projected (and stored). The line's
// engine is put back on the scenario it had.
func (m *Model) ProjectLine(ctx context.Context, r LineRun) (_ *LineValue, err error) {
	v, pl, o, err := m.prepare(ctx, r, false)
	if err != nil {
		return nil, err
	}
	pl, release, err := m.scenarioLine(r.Line, v, r.Scenario, pl)
	if err != nil {
		return nil, err
	}
	defer release()
	return m.projectLocked(ctx, r, v, pl, o)
}

// projectLocked is ProjectLine with the line's lock held.
func (m *Model) projectLocked(ctx context.Context, r LineRun, v variant, pl *preparedLine, o Options) (_ *LineValue, err error) {
	sh := m.shared(v)
	saved := pl.engine.RunSettings()
	defer func() {
		if rerr := pl.engine.RestoreRunSettings(saved); rerr != nil && err == nil {
			err = rerr
		}
	}()
	k, err := m.key(pl, o, r, v)
	if err != nil {
		return nil, err
	}
	if r.Scenario > 0 && r.Scenario != pl.engine.Scenario() {
		if err := pl.engine.SetScenario(r.Scenario); err != nil {
			return nil, err
		}
	}
	if s := sh.lcf; s != nil {
		if lr, _, ok := s.get(k, pl.line.Name); ok {
			pl.adopt(lr)
			sh.inputs.noteAbsent(absentOf(pl.line.Name, "in-force file", pl.line.Inforce, lr.absent)...)
			return &LineValue{Key: k.Hash(), Line: r.Line, Scenario: r.Scenario, lr: lr}, nil
		}
	}
	lr, err := pl.projectLogged(ctx, o, sh, "", "")
	if err != nil {
		m.recordFailedLine(r, err)
		return nil, err
	}
	if s := sh.lcf; s != nil {
		s.put(k, lr, pl.line.Name)
	}
	return &LineValue{Key: k.Hash(), Line: r.Line, Scenario: r.Scenario, lr: lr}, nil
}

// RecordsKey is the key of what Records reads for a line: the listing of
// the line's base LCF key (its product, in-force and layout, basis and
// every basis input, treaties, valuation date, reject_rows, keep_records,
// …) and the model's structure files (the block the reader checks), each by
// hash. A run graph node whose output reads the records (a grouping node,
// VB01_7a) puts it in its key. Over-inclusive by design: anything that
// changes the line's projection changes it.
func (m *Model) RecordsKey(line string) (store.Hash, error) {
	_, listing, err := m.LineKey(LineRun{Line: line})
	if err != nil {
		return "", err
	}
	h := sha256.New()
	io.WriteString(h, "records 1\n"+listing)
	files, err := m.InputFiles()
	if err != nil {
		return "", err
	}
	for _, f := range files {
		if f.Role != "structure" {
			continue
		}
		sum, err := fileSHA256(f.Path)
		if err != nil {
			return "", err
		}
		// By content: a period's work folder moves between runs.
		io.WriteString(h, "structure "+sum+"\n")
	}
	return store.Hash(hex.EncodeToString(h.Sum(nil))), nil
}

// StoredLineAt is the value of the line r names stored in the LCF store
// under h (a coupled line's value of a block solve's last pass,
// LineValue.Key from SolveOutcome.Lines), never a projection; false when
// the store does not hold it.
func (m *Model) StoredLineAt(r LineRun, h store.Hash) (_ *LineValue, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	if h == "" {
		return nil, false
	}
	v, pl, _, err := m.prepare(context.Background(), r, false)
	if err != nil {
		return nil, false
	}
	s := m.shared(v).lcf
	if s == nil {
		return nil, false
	}
	unlock := m.lock(r.Line, v)
	defer unlock()
	lr, _, found := s.getHash(h, pl.line.Name)
	if !found {
		return nil, false
	}
	pl.adopt(lr)
	return &LineValue{Key: h, Line: r.Line, Scenario: r.Scenario, lr: lr}, true
}

// StoredLine is the projection r asks for when the LCF store holds it
// under r's key, never projected: ok is false on a miss, on a run with no
// store and on any error (the caller then projects through ProjectLine).
// The run graph's Lookup reads it (a period re-run, VB01_7a).
func (m *Model) StoredLine(r LineRun) (_ *LineValue, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	v, pl, o, err := m.prepare(context.Background(), r, false)
	if err != nil {
		return nil, false
	}
	s := m.shared(v).lcf
	if s == nil {
		return nil, false
	}
	unlock := m.lock(r.Line, v)
	defer unlock()
	k, err := m.key(pl, o, r, v)
	if err != nil {
		return nil, false
	}
	lr, _, found := s.get(k, pl.line.Name)
	if !found {
		return nil, false
	}
	pl.adopt(lr)
	return &LineValue{Key: k.Hash(), Line: r.Line, Scenario: r.Scenario, lr: lr}, true
}

// ReadsPool reports whether r's line reads the asset pool's earned rate
// under r's variant (its stress, interest file, gross): under a stress,
// its value is then its block's solve under the stress (SolveBlock with
// BlockSolve.Sensitivity, SolveOutcome.Lines), never a line run.
func (m *Model) ReadsPool(r LineRun) (bool, error) {
	v, err := m.variantOf(r)
	if err != nil {
		return false, err
	}
	pl, err := m.line(r.Line, v)
	if err != nil {
		return false, err
	}
	return readsPool(pl.basis, m.shared(v).finCfg), nil
}

// Changes reports whether the sensitivity in the stress file changes the
// line: whether a sensitivity run of the file re-projects it (the lines it
// names, plans or overlays, and under a financials override the lines
// crediting the earned rate; the lines reading the pool's earned rate).
// A line it does not change projects as the base run's.
func (m *Model) Changes(stress, line string) (bool, error) {
	m.mu.Lock()
	lv := m.variantLocked(variant{sensitivity: stress})
	m.mu.Unlock()
	if lv.err != nil {
		return false, lv.err
	}
	_, ok := lv.changes[line]
	return ok, nil
}

// Cedes reports whether the line has reinsurance treaties: a run without
// them (LineRun.Gross) projects it as its run with them does, so a step
// before reinsurance takes the line's run after it (US3b question 5).
func (m *Model) Cedes(line string) bool { return m.sh.treaties[line] != nil }

// Treaties are the line's reinsurance treaties as loaded (nil without
// any): a reporting basis reads their names, forms, quota shares and
// effective dates (IFRS 17's reinsurance held). Read only.
func (m *Model) Treaties(line string) *reinsurance.Treaties { return m.sh.treaties[line] }

// ReserveRefusal is the reserve basis override reserve's refusal of the
// line's product (reserves.Basis.RefusesProduct: a us_stat basis with no
// method or no bands for it), nil when it values the product. An override
// that does not load is nil here: its line's run says why.
func (m *Model) ReserveRefusal(line, reserve string) error {
	m.mu.Lock()
	lv := m.variantLocked(variant{reserve: reserve})
	m.mu.Unlock()
	if lv.err != nil {
		return nil
	}
	for _, l := range m.lines {
		if l.Name == line {
			return lv.sh.resBasis[line].RefusesProduct(l.Product)
		}
	}
	return nil
}

// ReserveLoadError is why the reserve basis override reserve does not
// load for the model's lines, nil when it loads (a reporting basis's
// generated net premium reserve basis, said in its own words).
func (m *Model) ReserveLoadError(reserve string) error {
	m.mu.Lock()
	lv := m.variantLocked(variant{reserve: reserve})
	m.mu.Unlock()
	return lv.err
}

// RecordRefusals enumerates the in-force records a reserve method refuses.
// The reserve is an override settings file, or blank for the line's own
// basis.
// It reads both the method's checks before projection and the typed
// refusals recorded by a statutory close's previous projection attempt.
// The callback receives the method, the refused feature and, when given,
// the method's explanation for the close. Whole products are handled by
// ReserveRefusal.
func (m *Model) RecordRefusals(line, reserve string, see func(mp *projection.ModelPoint, method, feature, reason string) error) error {
	m.mu.Lock()
	lv := m.variantLocked(variant{reserve: reserve})
	m.mu.Unlock()
	if lv.err != nil {
		return nil
	}
	rb := lv.sh.resBasis[line]
	pl, err := m.line(line, variant{})
	if err != nil {
		return err
	}
	inspectOptionC := m.o.StatutoryValuation && projection.ProductAllowsStatutoryOptionCInspection(pl.line.Product)
	inspect := inspectOptionC && reserve == ""
	canCheckBasis := rb != nil && pl.basis != nil && rb.RefusesProduct(pl.line.Product) == nil
	if !inspect && !canCheckBasis {
		return nil
	}
	set := m.sh.settings
	start := projection.Config{ValuationDate: set.ValuationDate}.ProjectionStart()
	// The line's treaties, as the projection writes them (one flow per
	// treaty of the line): a method that cannot credit a form refuses.
	var ceded []projection.CededFlows
	if canCheckBasis {
		ceded = pl.engine.NewCashFlows().Ceded
	}
	_, err = m.Records(line, func(mp *projection.ModelPoint) error {
		if inspectOptionC && mp.UniversalLife.DBOption == projection.DBReturnOfPremium {
			if inspect {
				return see(mp, "universal life projection", "death benefit option C", "Actuarigo does not project death benefit option C")
			}
			return nil // the line's own scan handles this projection-wide refusal
		}
		if !canCheckBasis {
			return nil
		}
		policy := func() (*assumptions.PolicyBasis, bool) {
			pb, err := pl.basis.For(policyAt(mp, set, start))
			return &pb, err == nil // an error: the projection says it
		}
		if r := rb.RecordRefusalWithEngine(mp, policy, ceded, pl.engine); r != nil {
			return see(mp, r.Method, r.Feature, r.Reason)
		}
		if r := m.recordRefusals.get(line, reserve, mp.ID); r != nil {
			return see(mp, r.Method, r.Feature, r.Reason)
		}
		return nil
	})
	return err
}

// policyAt is record mp's policy on the clock the engine gives it
// (Engine.policyOf), the projection starting at start.
func policyAt(mp *projection.ModelPoint, set projection.Settings, start time.Time) assumptions.Policy {
	p := mp.Policy()
	if !set.ValuationDate.IsZero() {
		p.Clock.Start = start.Year()*12 + int(start.Month()) - 1
	}
	return p
}

// RecordIndexNames is a reader of the named scenario indices each in-force
// record of the line uses: those of the strategies the projection holds or
// puts its funds in (projection.ModelPoint.UsedStrategies), sorted. A
// record whose allocation does not resolve uses every index of the line's
// basis (IndexNames). nil for a line whose strategies read no named index.
func (m *Model) RecordIndexNames(line string) (func(*projection.ModelPoint) []string, error) {
	if l := slices.IndexFunc(m.lines, func(l projection.Line) bool { return l.Name == line }); l >= 0 && !projection.ProductTakesStrategies(m.lines[l].Product) {
		return nil, nil
	}
	pl, err := m.line(line, variant{})
	if err != nil {
		return nil, err
	}
	if pl.basis == nil {
		return nil, nil
	}
	blocks := projection.ProductBlocks(pl.line.Product)
	byStrategy := pl.basis.StrategyIndexNames(blocks)
	if len(byStrategy) == 0 {
		return nil, nil
	}
	all := pl.basis.IndexNames(blocks)
	set := m.sh.settings
	start := projection.Config{ValuationDate: set.ValuationDate}.ProjectionStart()
	return func(mp *projection.ModelPoint) []string {
		used, ok := mp.UsedStrategies(func() ([]assumptions.StrategyShare, error) {
			return pl.basis.DefaultAllocation(blocks, policyAt(mp, set, start))
		})
		if !ok {
			return all
		}
		var names []string
		for _, s := range used {
			if index := byStrategy[s]; index != "" && !slices.Contains(names, index) {
				names = append(names, index)
			}
		}
		slices.Sort(names)
		return names
	}, nil
}

// SecondaryGuarantees reports whether the line's basis has a
// secondary_guarantees block: a unit rule's basis part reads it from the
// line (projection.Line.SecondaryGuarantees, US2b).
func (m *Model) SecondaryGuarantees(line string) (bool, error) {
	pl, err := m.line(line, variant{})
	if err != nil {
		return false, err
	}
	return pl.basis != nil && hasSecondaryGuarantees(pl.basis), nil
}

// Records reads the line's in-force records, as a projection reads them
// (each checked; a row that fails is skipped and counted by reason), and
// passes each to see. It projects nothing: the compiler counts what each
// scope keeps (VB01_5a's uncovered records) and assigns units with it.
func (m *Model) Records(line string, see func(*projection.ModelPoint) error) (rejected map[string]int, err error) {
	pl, err := m.line(line, variant{})
	if err != nil {
		return nil, err
	}
	if pl.plan != nil {
		return nil, nil // a new business line's records are its plan's new issues, not in-force records
	}
	unlock := m.lock(line, variant{})
	defer unlock()
	src, f, err := pl.openInforce(m.sh)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	src.RequireUniqueIDs("reporting record enumeration and unit assignments")
	if m.o.StatutoryValuation && projection.ProductAllowsStatutoryOptionCInspection(pl.line.Product) {
		src.InspectUnsupportedULOptionC()
	}
	rejected = map[string]int{}
	src.Reject = func(r projection.Rejection) { rejected[r.Reason]++ }
	for {
		mp, err := src.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if err := see(&mp); err != nil {
			return nil, err
		}
	}
	if len(rejected) == 0 {
		rejected = nil
	}
	return rejected, nil
}

// BlockSolve is a block's set solve as a graph node asks for it (VB01_2e,
// VB01_3b): the scenarios, the target with its args and the regime's asset
// overlay (nil for none), on the lines' results in each scenario.
type BlockSolve struct {
	// HoldingsFilter selects the starting holdings, before scaling; nil keeps the segment.
	HoldingsFilter *assets.HoldingsFilter
	Block          string
	Scenarios      []int
	Target         assets.SetTarget
	Overlay        *assets.Overlay
	// Results[i] are the block's lines' values in Scenarios[i], by line.
	Results []map[string]*LineValue
	// Interest is the interest scenario file the scenarios number, in
	// place of the projection's (LineRun.Interest); "" for the projection's.
	Interest string
	// Sensitivity is a stress file the block is solved under (VB01_12a):
	// its liability overlay on every line of the block (Results are the
	// lines' values under it, LineRun.Sensitivity) and its financials on
	// the pool its coupled lines read; the coupled lines are projected
	// under it on each pass. "" for none.
	Sensitivity string
	// Gross solves the block on its lines' gross values: the coupled lines
	// projected without their treaties (LineRun.Gross).
	Gross bool
	// Index controls how the interest set supplies the index paths.
	Index ScenarioIndex
	// Recovery is an explicit earned-rate iteration recovery; zero preserves the original method.
	Recovery EarnedRecovery
	// PVBenefits asks for each scenario's present value of the blocks'
	// benefits net of ceded benefits on the collar's discount path at the
	// answer (SolveOutcome.PVBenefits; US3b, VM-20 6.A.2.a.iii's c), the
	// first BlockSolve's choice for a solve across several. Only a collar
	// target has one; off, nothing is computed.
	PVBenefits bool
}

// SolveOutcome is a block's set solve: the asset solve at the answer and
// its read-back line.
type SolveOutcome struct {
	assets.SetResult
	// Recovery is nil unless a recovery method was explicitly declared.
	Recovery  *EarnedRecoveryReadback
	Scenarios []int
	ReadBack  string
	// Passes are the asset solves the coupled lines' earned path took, and
	// Reprojected the times the coupled lines were projected again on a
	// moved path (blockSolveResult's).
	Passes, Reprojected int
	// Lines are the block's coupled lines' values of the pass the solve
	// ended on, by scenario (in Scenarios' order) then line: under a stress,
	// the stressed lines' values (VB01_12a). Nil without coupled lines.
	Lines []map[string]*LineValue
	// PVBenefits are, by scenario (in Scenarios' order), the present value
	// of the blocks' lines' benefits net of ceded benefits
	// (projection.Aggregate.PVBenefitsAt), each block's on its own
	// segment's collar discount path at the answer
	// (assets.Collar.DiscountFactors), summed, when BlockSolve.PVBenefits
	// asked and the solve settled; nil otherwise. PVGrossBenefits are the
	// same of the benefits before what is ceded.
	PVBenefits, PVGrossBenefits []float64
	// OverlayNotes are what applying the asset overlay set aside, in plain
	// words (blockSolveResult.OverlayNotes).
	OverlayNotes []string
	// LinesRun is the run of Lines' values, Line and Scenario blank: its
	// stress, scenario set and gross, what StoredLineAt reads each back
	// under (with its Key).
	LinesRun LineRun
	// Stored are the LCF store's entries on disk the coupled lines' passes
	// read or wrote (blockSolveResult.Stored): no node's key names them, so
	// a close lists them for retention (EB3 §2.4). Nil without a disk store.
	Stored []store.Hash
}

// SolveKey is the text of a solve in its node's key: the target with its
// discount choice and the asset overlay's hash (assets.SolveKey); never in
// an LCF key.
func SolveKey(t assets.SetTarget, ov *assets.Overlay) string { return assets.SolveKey(t, ov) }

// SolveBlock solves the block's starting assets (solveBlock). The block's
// coupled lines (crediting off the earned rate) are projected by the solve
// itself, through the LCF store. A nil Target solves no starting assets:
// the segment as held, the coupled lines' earned path settled on it.
func (m *Model) SolveBlock(ctx context.Context, bs BlockSolve) (SolveOutcome, error) {
	return m.SolveBlocks(ctx, []BlockSolve{bs}, nil)
}

// SolveBlocks solves several blocks' starting assets under one scale (a
// subgroup, US3a; VM-20 5.B.2): each BlockSolve gives its block, its
// lines' results and its holdings filter, and shares[i] (nil: none) block
// i's share of its segment's starting holdings and opening cash the solve
// starts from (a chapter's asset split, US2b §5, VM-20 7.D.2: a share of 0
// is no starting assets; nil shares leave every segment whole); the target,
// scenarios, overlay, interest file, stress, gross and recovery are the
// first's, which every other must match. One block is SolveBlock; across
// several the target is the collar (assets.SolveSegments) and the coupled
// lines of every block are projected on their own block's earned path.
func (m *Model) SolveBlocks(ctx context.Context, bss []BlockSolve, shares []float64) (SolveOutcome, error) {
	return m.SolveBlocksOn(ctx, bss, shares, nil)
}

// SolveBlocksOn is SolveBlocks with lines[i], when given and not nil, the
// lines of block i the solve is over (US3b: an exclusion test group's
// lines, the block's others holding none of its records): its starting
// assets (its share, when split) are solved for their liabilities alone.
// Nil lines are every line of every block (SolveBlocks).
func (m *Model) SolveBlocksOn(ctx context.Context, bss []BlockSolve, shares []float64, lines [][]string) (SolveOutcome, error) {
	return m.solveBlocksOn(ctx, bss, shares, lines, nil)
}

// SolveBlocksWithRefusals is SolveBlocksOn with each coupled line's record
// filter and hash for the statutory refusals already found by the close.
func (m *Model) SolveBlocksWithRefusals(ctx context.Context, bss []BlockSolve, shares []float64, lines [][]string, filters map[string]LineRun) (SolveOutcome, error) {
	return m.solveBlocksOn(ctx, bss, shares, lines, filters)
}

func (m *Model) solveBlocksOn(ctx context.Context, bss []BlockSolve, shares []float64, lines [][]string, filters map[string]LineRun) (SolveOutcome, error) {
	if len(bss) == 0 {
		return SolveOutcome{}, errors.New("a solve needs a block")
	}
	if shares != nil && len(shares) != len(bss) {
		return SolveOutcome{}, fmt.Errorf("a solve of %d blocks with %d shares", len(bss), len(shares))
	}
	bs := bss[0]
	st := m.sh.structure
	if st == nil {
		return SolveOutcome{}, fmt.Errorf("block %s: the model has no structure", bs.Block)
	}
	for _, o := range bss[1:] {
		if o.Target != bs.Target || o.Overlay != bs.Overlay || o.Interest != bs.Interest || o.Index != bs.Index || o.Sensitivity != bs.Sensitivity || o.Gross != bs.Gross || o.Recovery != bs.Recovery || !slices.Equal(o.Scenarios, bs.Scenarios) {
			return SolveOutcome{}, fmt.Errorf("blocks %s and %s: a solve across blocks takes one target, scenario set, overlay and stress", bs.Block, o.Block)
		}
	}
	v := variant{interest: bs.Interest, index: bs.Index, sensitivity: bs.Sensitivity, gross: bs.Gross}
	m.mu.Lock()
	lv := m.variantLocked(v)
	m.mu.Unlock()
	if lv.err != nil {
		return SolveOutcome{}, lv.err
	}
	sh := lv.sh
	parts := make([]blockPart, len(bss))
	for p, b := range bss {
		var block *projection.Block
		for i := range st.Blocks {
			if st.Blocks[i].Name == b.Block {
				blk := st.Blocks[i]
				block = &blk
			}
		}
		if block == nil {
			return SolveOutcome{}, fmt.Errorf("block %s is not a block of the model", b.Block)
		}
		if p < len(lines) && lines[p] != nil {
			var kept []string
			for _, name := range block.Lines {
				if slices.Contains(lines[p], name) {
					kept = append(kept, name)
				}
			}
			if len(kept) == 0 {
				return SolveOutcome{}, fmt.Errorf("block %s: the solve keeps none of its lines (%s)", b.Block, strings.Join(lines[p], ", "))
			}
			block.Lines = kept
		}
		results := make([]map[string]*lineResult, len(b.Results))
		for i, r := range b.Results {
			results[i] = map[string]*lineResult{}
			for name, v := range r {
				if v != nil {
					results[i][name] = v.lr
				}
			}
		}
		var coupled []*preparedLine
		for _, name := range block.Lines {
			// A line the stress does not change is the base line (variantOf):
			// it reads no pool, which every stress re-projects (Changes).
			lv, err := m.variantOf(LineRun{Line: name, Sensitivity: bs.Sensitivity, Interest: bs.Interest, Index: bs.Index, Gross: bs.Gross})
			if err != nil {
				return SolveOutcome{}, err
			}
			if lv != v {
				continue
			}
			pl, err := m.line(name, v)
			if err != nil {
				return SolveOutcome{}, err
			}
			if readsPool(pl.basis, sh.finCfg) {
				coupled = append(coupled, pl)
			}
		}
		parts[p] = blockPart{block: block, filter: b.HoldingsFilter, results: results, coupled: coupled, coupledRefusals: filters}
		if shares != nil {
			parts[p].share, parts[p].split = shares[p], true
		}
	}
	if bs.Sensitivity != "" && len(bs.Scenarios) > 0 {
		// An anchored coupled line takes the base held solve's factors
		// (baseFactors, heldBase), before its lock is taken below.
		for _, p := range parts {
			for _, pl := range p.coupled {
				r := LineRun{Line: pl.line.Name, Sensitivity: bs.Sensitivity, Interest: bs.Interest, Index: bs.Index, Gross: bs.Gross, Scenario: bs.Scenarios[0]}
				if err := m.baseFactors(ctx, r, v, pl); err != nil {
					return SolveOutcome{}, err
				}
			}
		}
	}
	for _, p := range parts {
		for _, pl := range p.coupled {
			unlock := m.lock(pl.line.Name, v)
			defer unlock()
		}
	}
	o := m.o
	o.Log, o.Progress = io.Discard, nil
	o.Gross = bs.Gross // the coupled lines' key item, as LineRun.Gross gives a line's
	target := bs.Target
	if col, ok := target.(*assets.Collar); ok && bs.PVBenefits && !col.KeepResults {
		keep := *col // the benefits' present values read each scenario's projection at the answer
		keep.KeepResults = true
		target = &keep
	}
	res, err := solveBlocks(ctx, o, sh, parts, blockSolve{Scenarios: bs.Scenarios, Target: target, Overlay: bs.Overlay, HoldingsFilter: bs.HoldingsFilter, Recovery: bs.Recovery})
	if err != nil {
		return SolveOutcome{}, err
	}
	out := SolveOutcome{SetResult: res.SetResult, Recovery: res.Recovery, Scenarios: res.Scenarios, ReadBack: res.ReadBack(), Passes: res.Passes, Reprojected: res.Reprojected, OverlayNotes: res.OverlayNotes, Stored: res.Stored}
	if len(res.Coupled) > 0 {
		out.LinesRun = LineRun{Sensitivity: bs.Sensitivity, Interest: bs.Interest, Index: bs.Index, Gross: bs.Gross}
	}
	if col, ok := target.(*assets.Collar); ok && bs.PVBenefits && res.Settled {
		if out.PVBenefits, out.PVGrossBenefits, err = blockPVBenefits(parts, col, res); err != nil {
			return SolveOutcome{}, err
		}
	}
	for i, byLine := range res.Coupled {
		vals := map[string]*LineValue{}
		for name, lr := range byLine {
			var key store.Hash // the value's entry on disk, read back by StoredLineAt
			if i < len(res.CoupledKeys) {
				key = res.CoupledKeys[i][name]
			}
			vals[name] = &LineValue{Key: key, Line: name, Scenario: res.Scenarios[i], lr: lr}
		}
		out.Lines = append(out.Lines, vals)
	}
	return out, nil
}

// AssetFiles are the statements' asset pool's files as the pool read them
// (each portfolio's holdings and cash flows, then the strategy's universe);
// none without an asset pool. The analysis of change's expected rung maps
// the rolled holdings onto them (VB01_12b).
func (m *Model) AssetFiles() (files []assets.FileInfo) {
	fc := m.sh.finCfg
	if fc == nil || fc.Assets == nil {
		return nil
	}
	a := fc.Assets
	for _, p := range a.Pool.Portfolios {
		files = append(files, p.Files...)
	}
	if s := a.Pool.Strategy; s != nil && s.Universe != nil {
		files = append(files, *s.Universe)
	}
	return files
}

// AssetInputsKey is the hash of every file loading a block's segment reads
// (AssetInputFiles), each by role and contents, in the order loaded, and of
// the opening cash a standalone block's solve starts with (segmentConfig),
// which the structure's key leaves to it (reportingStructureKey): what a
// block solve's key holds of its asset side.
func (m *Model) AssetInputsKey(block, sensitivity string) (string, error) {
	h := sha256.New()
	err := m.assetInputs(block, sensitivity, func(sh shared, role, path, sha string) (err error) {
		if sha == "" {
			if sha, err = sh.lcf.sum(path); err != nil {
				return err
			}
		}
		fmt.Fprintf(h, "%s %s\n", role, sha)
		return nil
	})
	if err != nil {
		return "", err
	}
	for i, b := range m.AssetStructure().Blocks {
		if b.Name != block {
			continue
		}
		if seg, err := blockSegment(m.sh, &m.AssetStructure().Blocks[i]); err == nil {
			fmt.Fprintf(h, "opening_cash %s\n", strconv.FormatFloat(openingCash(&b, seg), 'g', -1, 64))
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// AssetInputFiles are the files loading a block's segment reads (poolFiles:
// its portfolios' and classes' assumptions with their bases, a stress's
// layers, holdings, layouts, strategy and tables). sensitivity is the stress
// the block is solved under ("" for none).
func (m *Model) AssetInputFiles(block, sensitivity string) ([]InputFile, error) {
	var out []InputFile
	err := m.assetInputs(block, sensitivity, func(_ shared, role, path, _ string) error {
		out = append(out, InputFile{Role: role, Path: path})
		return nil
	})
	return out, err
}

// assetInputs calls each with every file loading the block's segment under
// sensitivity reads, in the order loaded, until each fails: none for a block
// with no segment to load, an error for a segment that does not load.
func (m *Model) assetInputs(block, sensitivity string, each func(sh shared, role, path, sha string) error) error {
	st := m.AssetStructure()
	if st == nil {
		return errors.New("the model has no structure")
	}
	i := slices.IndexFunc(st.Blocks, func(b projection.Block) bool { return b.Name == block })
	if i < 0 {
		return fmt.Errorf("block %s is not a block of the model", block)
	}
	m.mu.Lock()
	lv := m.variantLocked(variant{sensitivity: sensitivity})
	m.mu.Unlock()
	if lv.err != nil {
		return lv.err
	}
	if _, err := blockSegment(lv.sh, &st.Blocks[i]); err != nil {
		return nil // no segment to load, so no file: its solve says why
	}
	cfg, _, err := segmentHoldings(lv.sh, &st.Blocks[i])
	if err != nil {
		return err
	}
	poolFiles(cfg, func(role, path, sha string) {
		path = strings.TrimSpace(path)
		if err != nil || path == "" || path == "none" || layout.Builtin(path) {
			return
		}
		err = each(lv.sh, role, path, sha)
	})
	return err
}

// InputFile is one file a model's run reads: its role and absolute path.
type InputFile struct {
	Role, Path string
}

// InputFiles are the files the model's run reads, as run_inputs.csv would
// list them (the record LoadModel's load made, with each line prepared so
// its in-force file and layout are in it), then the structure files the
// projection names (role structure; run_inputs.csv does not list them). A
// reporting period snapshots these (VB01_6a); nothing is projected. A model
// loaded for a valuation prepares its own lines and records only the pool
// files of that valuation's legal entities.
func (m *Model) InputFiles() ([]InputFile, error) {
	for _, l := range m.lines {
		if _, err := m.line(l.Name, variant{}); err != nil {
			return nil, err
		}
	}
	r := m.sh.inputs.root()
	r.mu.Lock()
	out := make([]InputFile, 0, len(r.files))
	seen := map[string]bool{}
	for _, f := range r.files {
		out = append(out, InputFile{Role: f.role, Path: f.path})
		seen[f.path] = true
	}
	r.mu.Unlock()
	if st := m.sh.settings.Structure; st != nil {
		for _, p := range st.Files {
			if abs, err := filepath.Abs(p); err == nil {
				p = abs
			}
			if !seen[p] {
				seen[p] = true
				out = append(out, InputFile{Role: "structure", Path: p})
			}
		}
	}
	// Each block's segment's pool files (VB01_12a), as a statement
	// projecting it records them (recordAssets): a block solve reads them
	// whatever the model's financials, so a period's snapshot holds them
	// (a dry load with financials: none records no asset file). A segment
	// that does not load records nothing here: the solve says why.
	if st := m.AssetStructure(); st != nil && len(st.Segments) > 0 {
		for i := range st.Blocks {
			if st.Blocks[i].Segment == "" {
				continue
			}
			cfg, _, err := segmentHoldings(m.sh, &st.Blocks[i])
			if err != nil {
				continue
			}
			rr := newRunInputs()
			rr.recordAssets(cfg)
			for _, f := range rr.files {
				if !seen[f.path] {
					seen[f.path] = true
					out = append(out, InputFile{Role: f.role, Path: f.path})
				}
			}
		}
	}
	return out, nil
}

// RecordResults are the per-record values of the projection r asks for, as
// its policy_summary.csv writes them: for each column of cols, record id →
// the value's text. The line is projected seriatim (each record its own
// summary row, never a compressed group's), with no LCF store, into a
// scratch folder removed on return. A column the line's policy_summary does
// not have is an error naming it. A unit rule set's result parts read them
// (VB01_12c).
func (m *Model) RecordResults(ctx context.Context, r LineRun, cols []string) (_ map[string]map[string]string, err error) {
	var out map[string]map[string]string
	err = m.seriatim(ctx, r, func(o *Options) { o.PolicySummary = true }, nil, func(dir string) error {
		var err error
		out, err = readSummaryColumns(filepath.Join(dir, "policy_summary.csv"), cols)
		return err
	})
	return out, err
}

// RecordValues projects r seriatim, as RecordResults does, handing each
// record's values (its summary and the numbers a per-record reserve reads
// of its monthly output, projection.RecordValues, in input order) to each
// in memory: nothing is written, and no record's monthly output is kept.
// The VM-20 chapter reads its records' net premium reserves at the
// valuation date this way (US4).
func (m *Model) RecordValues(ctx context.Context, r LineRun, each func(projection.RecordValues) error) error {
	return m.seriatim(ctx, r, func(*Options) {}, each, nil)
}

// RecordMeasures projects r seriatim, as RecordValues does, measuring each
// record's own cash flows after its projection with measure (an aggregate
// of the one record and its model point; called from the workers, so it
// must be safe to share): each record's values carry the measure's numbers
// (projection.RecordValues.Measures). Nothing about the projection changes
// with the measure: IFRS 17's onerous test at initial recognition reads
// each new record's cash flows at a curve this way (IF2a).
func (m *Model) RecordMeasures(ctx context.Context, r LineRun, measure func(*projection.Aggregate, *projection.ModelPoint) ([]float64, error), each func(projection.RecordValues) error) error {
	return m.seriatimWith(ctx, r, func(*Options) {}, each, measure, nil)
}

// seriatim projects the line r asks for seriatim with no LCF store and no
// monthly detail into a scratch folder removed on return, with set's
// options; each, when set, receives every record's result in memory
// (shared.recordValues); after reads the folder before it is removed (nil
// for none).
func (m *Model) seriatim(ctx context.Context, r LineRun, set func(*Options), each func(projection.RecordValues) error, after func(dir string) error) (err error) {
	return m.seriatimWith(ctx, r, set, each, nil, after)
}

// seriatimWith is seriatim with each record's measure (RecordMeasures; nil
// for none).
func (m *Model) seriatimWith(ctx context.Context, r LineRun, set func(*Options), each func(projection.RecordValues) error, measure func(*projection.Aggregate, *projection.ModelPoint) ([]float64, error), after func(dir string) error) (err error) {
	v, pl, o, err := m.prepare(ctx, r, false)
	if err != nil {
		return err
	}
	if pl.line.AllowDuplicateIDs {
		return fmt.Errorf("%s: allow_duplicate_ids is not supported with reporting run-result unit rules; give each benefit stream a unique ID", r.Line)
	}
	unlock := m.lock(r.Line, v)
	defer unlock()
	saved := pl.engine.RunSettings()
	defer func() {
		if rerr := pl.engine.RestoreRunSettings(saved); rerr != nil && err == nil {
			err = rerr
		}
	}()
	if r.Scenario > 0 && r.Scenario != pl.engine.Scenario() {
		if err := pl.engine.SetScenario(r.Scenario); err != nil {
			return err
		}
	}
	dir, err := os.MkdirTemp("", "actuarigo-results-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	o.Seriatim, o.Detail = true, ""
	set(&o)
	sh := m.shared(v)
	sh.recordValues, sh.recordMeasure = each, measure
	if _, err := pl.projectLogged(ctx, o, sh, dir, ""); err != nil {
		m.recordFailedLine(r, err)
		return err
	}
	if after != nil {
		return after(dir)
	}
	return nil
}

// readSummaryColumns reads cols of a policy_summary.csv: column → id → text.
func readSummaryColumns(path string, cols []string) (map[string]map[string]string, error) {
	f, err := yamlx.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rd := yamlx.NewCSVReader(f)
	head, err := rd.Read()
	if err != nil {
		return nil, fmt.Errorf("policy_summary.csv: %w", err)
	}
	at := map[string]int{}
	for i, h := range head {
		at[h] = i
	}
	idCol, ok := at["id"]
	if !ok {
		return nil, fmt.Errorf("policy_summary.csv has no id column")
	}
	out := make(map[string]map[string]string, len(cols))
	idx := make([]int, len(cols))
	for i, c := range cols {
		j, ok := at[c]
		if !ok {
			return nil, fmt.Errorf("policy_summary.csv has no column %s", c)
		}
		idx[i] = j
		out[c] = map[string]string{}
	}
	for {
		row, err := rd.Read()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("policy_summary.csv: %w", err)
		}
		id := row[idCol]
		for i, c := range cols {
			if _, dup := out[c][id]; dup {
				return nil, fmt.Errorf("policy_summary.csv: record %s appears twice", id)
			}
			out[c][id] = row[idx[i]]
		}
	}
}
