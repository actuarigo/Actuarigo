package runner

// The company's asset segments in a run (VB01_4e; decision D11): with
// structure (declared, or a deal with assets), the company's asset
// projection is each segment projected with its blocks' liabilities, summed
// (financials/segments.go), and a line reading the pool's earned rate
// credits off its block's segment (earnedrate.go). A model with neither
// has no segments here: the one company pool on every line, as before.

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
)

// segmentSet is the run's segments, in the structure's order, and the
// segment of each line (its block's).
type segmentSet struct {
	pools  []*segmentPool
	ofLine map[string]string
	notes  []string // the run log's lines on the segments, printed at load
}

// segmentStatements, set by a test, sees scenario sc's company statements
// built on segments (sc 0 in a single run).
var segmentStatements func(sc int, statements []*financials.Statement)

// segmentPool is one segment, loaded for its projection.
type segmentPool struct {
	name        string
	cfg         *assets.Config // its holdings on scenario 1; nil: the run's pool itself (the financials' Assets)
	standalone  bool
	openingCash float64
	account     string
	blocks      []string // the blocks using it
	lines       []string // its blocks' lines
	surplus     bool     // holds the initial surplus: the first pooled segment (per entity: each entity's first)
	surplusAmt  float64  // with initial_surplus per entity: what it holds

	mu         sync.Mutex
	byScenario map[string]*assets.Config // by scenario and scale_to
}

// print writes the run log's lines on the segments: each one's kind and
// lines, and the notes.
func (ss *segmentSet) print(w io.Writer) {
	if ss == nil {
		return
	}
	for _, p := range ss.pools {
		kind := "pooled (opening cash from its liabilities)"
		if p.standalone {
			kind = fmt.Sprintf("standalone (as it stands, opening cash %.2f)", p.openingCash)
		}
		lines := "no lines"
		if len(p.lines) > 0 {
			lines = "lines " + strings.Join(p.lines, ", ")
		}
		fmt.Fprintf(w, "segment     %s: %s; %s; the earned rate of its lines is its own\n", p.name, kind, lines)
	}
	for _, n := range ss.notes {
		fmt.Fprintf(w, "segment     %s\n", n)
	}
}

// multi reports whether the run has more than one segment (the files and
// the run log then name them).
func (ss *segmentSet) multi() bool { return ss != nil && len(ss.pools) > 1 }

// segmentOf is a line's segment, "" when its block names none.
func (ss *segmentSet) segmentOf(line string) string { return ss.ofLine[line] }

func (ss *segmentSet) pool(name string) *segmentPool {
	for _, p := range ss.pools {
		if p.name == name {
			return p
		}
	}
	return nil
}

// assetsFor is the segment's holdings on fin's scenario (fin's own pool
// for a segment that is the whole of it), with scale_to the financials'
// for a pooled segment and none for a standalone one.
func (p *segmentPool) assetsFor(fin *financials.Config) (*assets.Config, error) {
	if p.cfg == nil {
		return fin.Assets, nil
	}
	sc := fin.Assets.Scenario
	key := fmt.Sprintf("%d/%s", sc, fin.Assets.ScaleTo)
	p.mu.Lock()
	defer p.mu.Unlock()
	if c := p.byScenario[key]; c != nil {
		return c, nil
	}
	c, err := p.cfg.ForScenario(sc)
	if err != nil {
		return nil, fmt.Errorf("segment %s: %w", p.name, err)
	}
	cp := *c
	cp.ScaleTo = assets.ScaleNone
	if !p.standalone {
		cp.ScaleTo = fin.Assets.ScaleTo
	}
	if p.byScenario == nil {
		p.byScenario = map[string]*assets.Config{}
	}
	p.byScenario[key] = &cp
	return &cp, nil
}

// loadSegments loads the run's segments when the model has structure
// (declared, or a deal with assets) and the statements project the asset
// pool; otherwise there are none (nil). lines are the lines the run
// selects: a segment holds only those.
func (sh *shared) loadSegments(lines []projection.Line) error {
	sh.segments = nil
	fin := sh.finCfg
	if err := checkEntitySurplus(sh.structure, fin); err != nil {
		return err
	}
	if !hasStructureChecks(&sh.settings, dealsWithAssets(sh.settings.Lines, sh.structureTreaties())) || sh.structure == nil ||
		fin == nil || fin.InvestmentIncome != financials.IncomeAssetPortfolio || fin.Assets == nil {
		return nil
	}
	st := sh.structure
	if fin.Assets.Pool == nil || sh.pool == nil {
		// A legacy asset file is the company pool: it can hold no
		// segment's portfolios and back no standalone block.
		for _, b := range st.Blocks {
			if b.Fungibility == projection.FungibilityStandalone && len(b.Lines) > 0 {
				return fmt.Errorf("structure: block %s is standalone, and the financials name a legacy asset file (%s), which is the company's one pool: list the holdings in the model's asset_portfolios (actuarigo upgrade)", b.Name, fin.SourceFile)
			}
		}
		return nil
	}
	var runPorts []string
	for _, p := range sh.pool.Portfolios {
		runPorts = append(runPorts, p.Name)
	}
	runStrategy := ""
	if sh.pool.Strategy != nil {
		runStrategy = sh.pool.Strategy.Name
	}
	accounts := map[string]string{} // portfolio → a deal's account kind
	for _, d := range dealsWithAssets(sh.settings.Lines, sh.structureTreaties()) {
		accounts[d.assets.Portfolio] = kindWords(d.assets.Kind)
	}
	inRun := map[string]bool{}
	for _, l := range lines {
		inRun[l.Name] = true
	}
	ss := &segmentSet{ofLine: map[string]string{}}
	for _, b := range st.Blocks {
		for _, l := range b.Lines {
			ss.ofLine[l] = b.Segment
		}
	}
	surplus := false
	surplusOf := map[string]bool{} // with initial_surplus per entity: the entities placed
	var standalone []string        // the standalone segments projected
	for _, g := range st.Segments {
		p := &segmentPool{name: g.Name, standalone: true}
		var blocks []projection.Block
		for _, b := range st.Blocks {
			if b.Segment == g.Name {
				blocks = append(blocks, b)
				p.blocks = append(p.blocks, b.Name)
			}
		}
		strategy := ""
		for _, b := range blocks {
			if b.Fungibility == projection.FungibilityPooled {
				p.standalone = false
			}
			if b.Strategy != "" {
				strategy = b.Strategy
			}
			for _, l := range b.Lines {
				if inRun[l] {
					p.lines = append(p.lines, l)
				}
			}
		}
		if len(blocks) == 0 {
			ss.notes = append(ss.notes, fmt.Sprintf("%s is used by no block: projected as it stands (its holdings and opening_cash), with no liabilities", g.Name))
		}
		switch {
		case p.standalone:
			p.openingCash = g.OpeningCash
		case fin.InitialSurplusByEntity != nil && st.Declared:
			// Each entity's surplus goes to its first pooled segment
			// (VB01_12e).
			if amt, ok := fin.InitialSurplusByEntity[g.Entity]; ok && !surplusOf[g.Entity] {
				surplusOf[g.Entity] = true
				p.surplus, p.surplusAmt = true, p.surplusAmt+amt
			}
		case !surplus:
			p.surplus, surplus = true, true
		}
		if strategy == "" {
			strategy = runStrategy
		}
		var ports []string
		for _, name := range runPorts {
			if slices.Contains(g.Portfolios, name) {
				ports = append(ports, name)
			}
		}
		for _, name := range ports {
			if k, ok := accounts[name]; ok {
				p.account = k
			}
		}
		if len(ports) == 0 {
			if len(p.lines) > 0 {
				return fmt.Errorf("structure: segment %s holds portfolios %s, none of which this run selects (the projection's portfolios:), and its blocks have lines", g.Name, joinAnd(g.Portfolios))
			}
			continue // holds nothing in this run
		}
		whole := len(g.Where) == 0 && len(ports) == len(runPorts) && strategy == runStrategy
		if !whole {
			cfg, err := sh.loadSegmentPool(g, ports, strategy)
			if err != nil {
				return err
			}
			p.cfg = cfg
		}
		if p.standalone {
			standalone = append(standalone, g.Name)
		}
		ss.pools = append(ss.pools, p)
	}
	if to := fin.Assets.ScaleTo; to != assets.ScaleNone && to != "" && len(standalone) > 0 {
		// A standalone account is projected as it stands: scale_to is
		// never applied to it, and not silently passed over (VB01_11f).
		noun := "segment"
		if len(standalone) > 1 {
			noun = "segments"
		}
		return fmt.Errorf("structure: opening_assets.scale_to %s (%s) applies to pooled segments only, and the model has standalone %s %s: a standalone account is projected as it stands; set scale_to: none, or make its blocks pooled", to, fin.SourceFile, noun, joinAnd(standalone))
	}
	if len(ss.pools) == 0 {
		return nil
	}
	sh.segments = ss
	return nil
}

// checkEntitySurplus checks initial_surplus given per entity (VB01_12e):
// each entity it names is an entity of the structure with a pooled segment
// (a segment of the entity used by a pooled block) to hold it; one with
// none is an error naming it. Without asset segments declared, a pooled
// block of the entity is its pooled segment. With no structure declared, a
// map whose only key is the default entity is accepted (the scalar form).
func checkEntitySurplus(st *projection.Structure, fin *financials.Config) error {
	if fin == nil || fin.InitialSurplusByEntity == nil {
		return nil
	}
	if st == nil || !st.Declared {
		// No structure declared: the model's one entity is the default, and
		// a map naming only it is the scalar form (VB01_12e QA).
		for _, e := range slices.Sorted(maps.Keys(fin.InitialSurplusByEntity)) {
			if e != projection.DefaultEntity {
				return fmt.Errorf("%s: initial_surplus names entity %s, which is not an entity of the model's structure: the model declares none, so its one entity is %s", fin.SourceFile, e, projection.DefaultEntity)
			}
		}
		return nil
	}
	for _, e := range slices.Sorted(maps.Keys(fin.InitialSurplusByEntity)) {
		if st == nil || !slices.ContainsFunc(st.Entities, func(x projection.Entity) bool { return x.Name == e }) {
			return fmt.Errorf("%s: initial_surplus names entity %s, which is not an entity of the model's structure", fin.SourceFile, e)
		}
		pooled := false
		for _, b := range st.Blocks {
			if b.Entity != e || b.Fungibility != projection.FungibilityPooled {
				continue
			}
			if len(st.Segments) == 0 || b.Segment == "" {
				pooled = true
				break
			}
			if i := slices.IndexFunc(st.Segments, func(g projection.Segment) bool { return g.Name == b.Segment }); i >= 0 && st.Segments[i].Entity == e {
				pooled = true
				break
			}
		}
		if !pooled {
			return fmt.Errorf("%s: initial_surplus gives entity %s a surplus, and %s has no pooled segment to hold it: give the amount to an entity with a pooled block, or make one of its blocks pooled", fin.SourceFile, e, e)
		}
	}
	return nil
}

// loadSegmentPool loads a segment's holdings: its portfolios the run
// selects, under strategy, and with a where only the holdings whose
// segment column it names.
func (sh *shared) loadSegmentPool(g projection.Segment, ports []string, strategy string) (*assets.Config, error) {
	spec, _, err := selectPool(Options{Portfolios: strings.Join(ports, ","), Strategy: strategy}, sh.settings)
	if err != nil {
		return nil, fmt.Errorf("structure: segment %s: %w", g.Name, err)
	}
	if spec == nil {
		return nil, fmt.Errorf("structure: segment %s selects no complete portfolio", g.Name)
	}
	opts := sh.assetOptions()
	opts.Pool = spec
	cfg, err := assets.LoadPool(*spec, opts)
	if err != nil {
		return nil, fmt.Errorf("structure: segment %s: %w", g.Name, err)
	}
	return selectSegmentHoldings(cfg, g, ports)
}

// selectSegmentHoldings applies the engine's segment selection and external-asset refusal.
func selectSegmentHoldings(cfg *assets.Config, g projection.Segment, ports []string) (*assets.Config, error) {
	if len(g.Where) == 0 {
		return cfg, nil
	}
	v := g.Where["segment"]
	if cfg.External != nil {
		return nil, fmt.Errorf("structure: segment %s selects holdings with where:, and its portfolios %s hold external assets, which where does not split: give the account its own portfolio", g.Name, joinAnd(ports))
	}
	cfg.Bonds = slices.DeleteFunc(slices.Clone(cfg.Bonds), func(b assets.Bond) bool { return b.Segment != v })
	return cfg, nil
}

// segmentedFin is fin with the run's segments for the company statements
// of company (lines in run order): each segment's holdings on fin's
// scenario and its blocks' lines summed (the company total itself for a
// segment of every line). fin itself without segments.
func (sh shared) segmentedFin(fin *financials.Config, company projection.RunResult, lines []projection.Line) (*financials.Config, error) {
	ss := sh.segments
	if ss == nil || fin == nil || fin.InvestmentIncome != financials.IncomeAssetPortfolio || fin.Assets == nil {
		return fin, nil
	}
	order := make([]string, len(lines))
	for i, l := range lines {
		order[i] = l.Name
	}
	cp := *fin
	if sh.structure == nil || !sh.structure.Declared {
		// A map naming only the default entity is the scalar form
		// (checkEntitySurplus): the first pooled segment holds the total.
		cp.InitialSurplusByEntity = nil
	}
	cp.Segments = make([]financials.Segment, 0, len(ss.pools))
	for _, p := range ss.pools {
		a, err := p.assetsFor(fin)
		if err != nil {
			return nil, err
		}
		g := financials.Segment{Name: p.name, Assets: a, Standalone: p.standalone, OpeningCash: p.openingCash, Account: p.account, Blocks: p.blocks, Surplus: p.surplus, SurplusAmount: p.surplusAmt}
		names := inOrder(order, p.lines)
		switch {
		case len(names) == 0:
		case len(names) == len(order):
			g.Liabilities = company.Groups[projection.TotalGroup]
		default:
			if g.Liabilities, err = sumStreams(company.Groups, names); err != nil {
				return nil, fmt.Errorf("segment %s: %w", p.name, err)
			}
		}
		cp.Segments = append(cp.Segments, g)
	}
	return &cp, nil
}

// segmentResult is a segment's projection behind the company total's
// statements, or nil.
func segmentResult(statements []*financials.Statement, name string) *financials.SegmentResult {
	for _, st := range statements {
		if st.Group != projection.TotalGroup {
			continue
		}
		for i := range st.Segments {
			if st.Segments[i].Name == name {
				return &st.Segments[i]
			}
		}
	}
	return nil
}
