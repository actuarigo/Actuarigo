package runner

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// A run's selection by structure (ST1b): a run file's entities: and
// blocks: select every line and portfolio in those entities and blocks,
// resolved against the model's structure as the run sees it (the loader's
// defaults, then deriveStructure) each time the run loads, in union with
// lines: and portfolios:.

// StructureSelection is what a run selects by structure: entities and
// blocks of the model, each comma-separated, like Options.Lines. Options
// holds it by pointer (nil: none), so Options keeps its size.
type StructureSelection struct {
	Entities string
	Blocks   string
	// Own: the selection is a valuation's own entities. A line it holds
	// that does not load stops the run, as in a run of every line; else it
	// is left out with a note. Other entities' lines and asset segments
	// are never loaded for the valuation.
	Own bool
	// NoAssets: the valuation reads no asset holdings (no step of its
	// plans reads them, plan.ReadsHoldings). The structure checks then
	// load no holdings, so a holding the valuation does not read (one
	// matured by the valuation date) never stops it. Ignored when the
	// run's statements earn income on the asset portfolio: its lines may
	// then read the pool.
	NoAssets bool
}

// readsNoAssets reports whether the run is a valuation reading no asset
// holdings (StructureSelection.NoAssets) whose statements do not earn
// income on the asset portfolio. Financials that do not load are left to
// the run's own load, which says why (the holdings are then read as
// before).
func readsNoAssets(o Options) bool {
	if o.Select == nil || !o.Select.NoAssets {
		return false
	}
	if o.Financials == "" || o.Financials == "none" {
		return true
	}
	cfg, err := financials.LoadConfig(o.Financials)
	return err == nil && cfg.InvestmentIncome != financials.IncomeAssetPortfolio
}

// runScope is a selection by structure resolved against the model.
type runScope struct {
	lines      []projection.Line // the selected lines, in model order
	portfolios []string          // the selected blocks' segments' portfolios, in model order
	// split are the run log's and the findings' sentences on the
	// portfolios a selected block's segment holds only part of (where).
	split []string
	// by says what was selected, for the run log's opening.
	by []string
	// named are the entities and blocks named, as "entity Reinsurer A".
	named []string
	// from is the selected block each portfolio is reached through (the
	// first, in the order named).
	from map[string]string
	// notes are the run log's sentences on names the model does not have
	// (each selects nothing: it never stops a run).
	notes []string
	// view is the model the selection was resolved against.
	view *scopeView
	// assets is the legal entity scope of a valuation, nil for a
	// projection. It includes segments without liability blocks.
	assets *valuationAssets
}

// valuationAssets is the asset scope of a valuation. A nil scope holds the
// entire model, including portfolios without an assigned entity.
type valuationAssets struct {
	entities, portfolios map[string]bool
	foreignSegments      map[string]map[string]bool // portfolio → segment-column values owned elsewhere
}

func (a *valuationAssets) keepsEntity(name string) bool {
	return a == nil || a.entities[name]
}

func (a *valuationAssets) keepsPortfolio(name string) bool {
	return a == nil || a.portfolios[name]
}

func (a *valuationAssets) portfoliosIn(ps []projection.AssetPortfolio) []projection.AssetPortfolio {
	if a == nil {
		return ps
	}
	return slices.DeleteFunc(slices.Clone(ps), func(p projection.AssetPortfolio) bool {
		return !a.keepsPortfolio(p.Name)
	})
}

// splitPortfolios records the row tags that belong elsewhere in a portfolio
// split between this valuation and another entity. An ambiguous tag remains
// subject to the ordinary partition check.
func (a *valuationAssets) splitPortfolios(st *projection.Structure) {
	a.foreignSegments = map[string]map[string]bool{}
	for name := range a.portfolios {
		own := map[string]bool{}
		for _, g := range st.SegmentOf(name) {
			if a.keepsEntity(g.Entity) {
				own[g.Where["segment"]] = true
			}
		}
		for _, g := range st.SegmentOf(name) {
			tag := g.Where["segment"]
			if a.keepsEntity(g.Entity) || tag == "" || own[tag] || own[""] {
				continue
			}
			if a.foreignSegments[name] == nil {
				a.foreignSegments[name] = map[string]bool{}
			}
			a.foreignSegments[name][tag] = true
		}
	}
}

func (a *valuationAssets) scopePool(spec *assets.PoolSpec) {
	if a == nil || spec == nil {
		return
	}
	for i := range spec.Portfolios {
		p := &spec.Portfolios[i]
		p.OmitSegments = a.foreignSegments[p.Name]
	}
}

func (a *valuationAssets) structure(st *projection.Structure) *projection.Structure {
	if a == nil || st == nil {
		return st
	}
	out := *st
	out.Entities = slices.DeleteFunc(slices.Clone(st.Entities), func(e projection.Entity) bool { return !a.keepsEntity(e.Name) })
	out.Blocks = slices.DeleteFunc(slices.Clone(st.Blocks), func(b projection.Block) bool { return !a.keepsEntity(b.Entity) })
	out.Segments = slices.DeleteFunc(slices.Clone(st.Segments), func(s projection.Segment) bool { return !a.keepsEntity(s.Entity) })
	return &out
}

// scopeView is the model's structure as a selection resolves against it
// (scopeStructure): the structure of a run of every line, the treaties it
// was derived with, and the lines whose treaty files do not load (each
// then cedes to no deal for the structure).
type scopeView struct {
	st       *projection.Structure
	treaties map[string]*reinsurance.Treaties
	failed   map[string]error
}

// empty is the run log's sentence on a selection holding no product:
// nothing is projected, its portfolios (ports of them) included. A nil
// scope (a selection by line, of a model with no products) names nothing.
func (sc *runScope) empty(ports int) string {
	var named []string
	if sc != nil {
		named = sc.named
	}
	verb := "holds"
	if len(named) > 1 {
		verb = "hold"
	}
	what := "there is nothing to project"
	if ports > 0 {
		what = "there are no liabilities, so nothing is projected (" + plural(ports, "portfolio") + " left unprojected)"
	}
	if len(named) == 0 {
		return "This projection selects no products: " + what + "."
	}
	return fmt.Sprintf("This projection selects %s, which %s no products: %s.", joinAnd(named), verb, what)
}

// splitList is a comma-separated list's names, trimmed, each once, blanks
// dropped.
func splitList(spec string) []string {
	var out []string
	for _, s := range strings.Split(spec, ",") {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// resolveScope resolves the run's selection by structure, nil when it
// selects by neither entity nor block. The lines are the lines o.Lines
// names, the lines of every named block and of every block of every named
// entity; the portfolios the selected blocks' segments' (o.Portfolios are
// selectScopedPool's). A named entity or block the model does not have
// selects nothing, with a note (it never stops a run: the Entities page
// may have removed it); a block in no entity cannot be named. A named
// block that would come from a deal file that does not load is an error:
// a file the run points at cannot be read.
func resolveScope(o Options, set *projection.Settings) (*runScope, error) {
	return resolveScopeIn(o, set, func() *scopeView { return scopeStructure(set) })
}

// resolveScopeIn is resolveScope against the structure structure gives,
// asked for only when the run selects by entity or block.
func resolveScopeIn(o Options, set *projection.Settings, structure func() *scopeView) (*runScope, error) {
	if o.Select == nil {
		return nil, nil
	}
	entities, blocks := splitList(o.Select.Entities), splitList(o.Select.Blocks)
	if len(entities) == 0 && len(blocks) == 0 && !o.Select.Own {
		return nil, nil
	}
	named, err := selectLines(set.Lines, o.Lines)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(o.Lines) == "" {
		named = nil
	}
	view := structure()
	st := view.st
	sc := &runScope{from: map[string]string{}, view: view}
	if o.Select.Own {
		sc.assets = &valuationAssets{entities: map[string]bool{}, portfolios: map[string]bool{}}
	}
	var chosen []*projection.Block
	var labels []string
	for _, e := range entities {
		i := slices.IndexFunc(st.Entities, func(x projection.Entity) bool { return x.Name == e })
		if i < 0 {
			sc.notes = append(sc.notes, fmt.Sprintf("entity %s is not one of the model's entities: it selects nothing", e))
			continue
		}
		if sc.assets != nil {
			sc.assets.entities[e] = true
		}
		labels = append(labels, st.Entities[i].Label)
		sc.named = append(sc.named, "entity "+st.Entities[i].Label)
		for k := range st.Blocks {
			if st.Blocks[k].Entity == e && !slices.Contains(chosen, &st.Blocks[k]) {
				chosen = append(chosen, &st.Blocks[k])
			}
		}
	}
	if len(labels) > 0 {
		sc.by = append(sc.by, "by entity: "+strings.Join(labels, ", "))
	}
	for _, b := range blocks {
		// A block in no entity (lines no entity holds) is not a block the
		// model declares: it cannot be named.
		k := slices.IndexFunc(st.Blocks, func(x projection.Block) bool { return x.Name == b && x.Entity != "" })
		if k < 0 {
			// The block a deal file would make, when that file does not load.
			for _, l := range set.Lines {
				for _, f := range l.Reinsurance {
					if view.failed[l.Name] != nil && fileStem(f.Path) == b {
						return nil, fmt.Errorf("This projection selects block %s, which comes from the deal file %s, and that file does not load: %w", b, filepath.Base(f.Path), view.failed[l.Name])
					}
				}
			}
			sc.notes = append(sc.notes, fmt.Sprintf("block %s is not one of the model's blocks: it selects nothing", b))
			continue
		}
		sc.named = append(sc.named, "block "+b)
		if !slices.Contains(chosen, &st.Blocks[k]) {
			chosen = append(chosen, &st.Blocks[k])
		}
	}
	if len(blocks) > 0 {
		sc.by = append(sc.by, "by block: "+strings.Join(blocks, ", "))
	}
	if len(labels) == 0 && len(entities) > 0 {
		sc.by = append([]string{"by entity: " + strings.Join(entities, ", ")}, sc.by...)
	}
	if len(named) > 0 {
		sc.by = append(sc.by, "by product: "+strings.Join(lineNames(named), ", "))
	}
	if ps := splitList(o.Portfolios); len(ps) > 0 {
		sc.by = append(sc.by, "by portfolio: "+strings.Join(ps, ", "))
	}

	in := map[string]bool{}
	for _, l := range named {
		in[l.Name] = true
	}
	ports := map[string]bool{}
	for _, b := range chosen {
		for _, l := range b.Lines {
			in[l] = true
		}
		g := segmentByName(st, b.Segment)
		if g == nil {
			continue
		}
		for _, p := range g.Portfolios {
			if len(g.Where) > 0 && !ports[p] {
				sc.split = append(sc.split, fmt.Sprintf("%s is split by its segment column; this run holds the whole portfolio", p))
			}
			ports[p] = true
			if _, ok := sc.from[p]; !ok {
				sc.from[p] = b.Name
			}
		}
	}
	for _, l := range set.Lines {
		if in[l.Name] {
			sc.lines = append(sc.lines, l)
		} else if err := view.failed[l.Name]; err != nil {
			// It may belong to a selected deal's block: say it was not read as such.
			sc.notes = append(sc.notes, fmt.Sprintf("product %s is in no deal's block for this selection, because its treaty file does not load: %v", l.Name, err))
		}
	}
	if sc.assets != nil {
		for _, g := range st.Segments {
			if sc.assets.keepsEntity(g.Entity) {
				for _, name := range g.Portfolios {
					sc.assets.portfolios[name] = true
				}
			}
		}
		sc.assets.splitPortfolios(st)
		ports = sc.assets.portfolios
	}
	for _, p := range set.Portfolios {
		if ports[p.Name] {
			sc.portfolios = append(sc.portfolios, p.Name)
		}
	}
	return sc, nil
}

// lineNames are the lines' names.
func lineNames(lines []projection.Line) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = l.Name
	}
	return out
}

// scopeStructure is the model's structure as a run of every line derives
// it (deriveStructure, with every line's treaties): a deal with its own
// assets is a block whatever the run selects. The holding checks are left
// out (no pool): the run's own derivation makes them. A line whose treaty
// files do not load cedes to no deal here (view.failed): a product the
// selection leaves out never stops the run, and one it holds stops it when
// the run loads its treaties.
func scopeStructure(set *projection.Settings) *scopeView {
	treaties, failed := lineTreatiesEach(set, set.Lines, true)
	st, _ := deriveStructure(set, treaties, nil)
	if st == nil {
		st = &projection.Structure{}
	}
	return &scopeView{st: st, treaties: treaties, failed: failed}
}

// selectScopedPool is selectPool for a run selecting by structure: the
// portfolios o.Portfolios names (each must be complete, as selectPool's)
// and the scope's (an incomplete one is left out with a note, as when a
// run selects every portfolio), in model order; nil when none is selected.
func selectScopedPool(o Options, set projection.Settings, sc *runScope) (*assets.PoolSpec, []string, error) {
	set.Portfolios = sc.assets.portfoliosIn(set.Portfolios)
	if err := checkPortfolioNames(set); err != nil {
		return nil, nil, err
	}
	var picked []projection.AssetPortfolio
	if spec := strings.TrimSpace(o.Portfolios); spec != "" {
		var err error
		if picked, err = namedPortfolios(set, spec); err != nil {
			return nil, nil, err
		}
	}
	var notes []string
	for _, name := range sc.portfolios {
		if slices.ContainsFunc(picked, func(p projection.AssetPortfolio) bool { return p.Name == name }) {
			continue
		}
		i := slices.IndexFunc(set.Portfolios, func(p projection.AssetPortfolio) bool { return p.Name == name })
		if p := set.Portfolios[i]; !p.Complete(portfolioExists) {
			notes = append(notes, fmt.Sprintf("portfolio %s is left out: %s", p.Name, incomplete(p, portfolioExists)))
		} else {
			picked = append(picked, p)
		}
	}
	sortModelOrder(set, picked)
	spec, notes, err := poolOf(o, set, picked, notes)
	sc.assets.scopePool(spec)
	return spec, notes, err
}

// opening is the run log's opening sentence on the selection:
// "Selected by entity: Reinsurer A (3 products, 3 portfolios)".
func (sc *runScope) opening(lines int, pool *assets.PoolSpec) string {
	ports := 0
	if pool != nil {
		ports = len(pool.Portfolios)
	}
	return fmt.Sprintf("Selected %s (%s, %s)", strings.Join(sc.by, "; "), plural(lines, "product"), plural(ports, "portfolio"))
}

// ScopeModel is a model as a run's selection resolves against it: its
// lines as a run loads them and the structure a run of every line derives
// (ST3b: the projection page's Runs menu and Home read selections through
// it, so they say what a run would select).
type ScopeModel struct {
	set projection.Settings
	// Lines are the model's lines, in model order (old-form new business
	// as its own line, as a run loads it).
	Lines []projection.Line
	// Structure is the model's structure (scopeStructure).
	Structure *projection.Structure
	view      *scopeView
}

// LoadScopeModel reads the projection file as a run reads it for its
// selection: its settings, its old-form new business as lines, and the
// structure of a run of every line.
func LoadScopeModel(projectionFile string) (*ScopeModel, error) {
	set, err := projection.LoadSettings(projectionFile)
	if err != nil {
		return nil, err
	}
	if set.Lines, _, err = oldFormLines(set.Lines); err != nil {
		return nil, fmt.Errorf("%s: %w", projectionFile, err)
	}
	view := scopeStructure(&set)
	return &ScopeModel{set: set, Lines: set.Lines, Structure: view.st, view: view}, nil
}

// ScopeResolution is what a run's selection holds.
type ScopeResolution struct {
	// ByStructure: the selection names an entity or a block.
	ByStructure bool
	// Lines are the lines selected: by structure in model order, by
	// product in the order named.
	Lines []string
	// Portfolios are the selected blocks' segments' portfolios, in model
	// order (none for a selection by product: the run file's portfolios
	// and the statements decide those); From is the block each is
	// reached through.
	Portfolios []string
	From       map[string]string
	// Split are the sentences on portfolios a selected block's segment
	// holds only part of (the run log's).
	Split []string
	// Missing are the run log's sentences on named entities and blocks
	// the model does not have (each selects nothing).
	Missing []string
}

// Resolve resolves o's selection (Select, Lines and Portfolios) as a run
// loads it: by structure through resolveScope, else the lines o.Lines
// names (every line when none). A selection by structure holding no
// products is not an error, here or in a run (runScope.empty).
func (m *ScopeModel) Resolve(o Options) (*ScopeResolution, error) {
	sc, err := resolveScopeIn(o, &m.set, func() *scopeView { return m.view })
	if err != nil {
		return nil, err
	}
	if sc == nil {
		lines, err := selectLines(m.set.Lines, o.Lines)
		if err != nil {
			return nil, err
		}
		return &ScopeResolution{Lines: lineNames(lines), Portfolios: []string{}, From: map[string]string{}}, nil
	}
	return &ScopeResolution{ByStructure: true, Lines: lineNames(sc.lines), Portfolios: append([]string{}, sc.portfolios...), From: sc.from, Split: sc.split, Missing: sc.notes}, nil
}
