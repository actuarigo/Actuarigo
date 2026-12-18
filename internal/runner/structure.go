package runner

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// Structure derivation and partition checks (VB01_2c). Structure is mostly
// derived: a deal with its own assets is a block, the lines naming that
// deal are its lines, the holdings of its portfolio are its segment, and
// everything else is the general block and segment. Anything the model
// declares (blocks.yaml, segments.yaml) wins and is shown as "set here".
// Nothing but the run log reads the result yet (VB01_3c aggregates by it).

// Finding levels.
const (
	FindingOK    = "ok"
	FindingWarn  = "warn"
	FindingError = "error"
)

// Finding is one sentence about the structure, for the run log and the
// Structure page.
type Finding struct {
	Level string // FindingOK, FindingWarn or FindingError
	Text  string
}

// centTolerance is the most a segment total may differ from its portfolio's
// market value: half a cent.
const centTolerance = 0.005

// dealOf is a deal file with assets, the lines naming it, in line order.
type dealOf struct {
	file   string // the treaty file's path
	assets *reinsurance.DealAssets
	lines  []string
}

// DealsWithAssets lists the deal files with assets that the lines name, in
// the order the lines first name them.
func dealsWithAssets(lines []projection.Line, treaties map[string]*reinsurance.Treaties) []*dealOf {
	var out []*dealOf
	for _, l := range lines {
		ts := treaties[l.Name]
		if ts == nil {
			continue
		}
		var seen []string
		for _, t := range ts.Treaties {
			if t.Assets == nil || slices.Contains(seen, t.File) {
				continue
			}
			seen = append(seen, t.File)
			i := slices.IndexFunc(out, func(d *dealOf) bool { return d.file == t.File })
			if i < 0 {
				out = append(out, &dealOf{file: t.File, assets: t.Assets})
				i = len(out) - 1
			}
			out[i].lines = append(out[i].lines, l.Name)
		}
	}
	return out
}

// HasStructureChecks reports whether the checks can fail a run: the model
// declares structure, or a deal has assets. With neither, structure is the
// invisible default.
func hasStructureChecks(set *projection.Settings, deals []*dealOf) bool {
	return (set.Structure != nil && set.Structure.Declared) || len(deals) > 0
}

// deriveStructure builds the model's structure in the handoff's order, never
// overriding anything declared, and returns the partition checks' findings.
// pool is the loaded holdings (nil when none are loaded: the holding checks
// are then left out). With no declared structure and no deal with assets it
// returns the settings' structure unchanged and no findings.
func deriveStructure(set *projection.Settings, treaties map[string]*reinsurance.Treaties, pool *assets.Config) (*projection.Structure, []Finding) {
	base := set.Structure
	if base == nil {
		return nil, nil
	}
	deals := dealsWithAssets(set.Lines, treaties)
	if !hasStructureChecks(set, deals) {
		return base, nil
	}
	st := cloneStructure(base)
	var fs []Finding
	add := func(level, format string, a ...any) { fs = append(fs, Finding{level, fmt.Sprintf(format, a...)}) }

	// A line naming two deal files with assets is not guessed.
	dealCount := map[string][]string{} // line → deal file names
	for _, d := range deals {
		for _, l := range d.lines {
			dealCount[l] = append(dealCount[l], fileStem(d.file))
		}
	}
	unassigned := map[string]bool{}
	for _, l := range set.Lines {
		if names := dealCount[l.Name]; len(names) > 1 {
			unassigned[l.Name] = true
			add(FindingError, "line %s cedes to two deals with their own assets, %s: say its block in blocks.yaml", l.Name, joinAnd(names))
		}
	}
	declared := func(line string) *projection.Block {
		for i := range st.Blocks {
			if st.Blocks[i].LinesFrom == projection.LinesSetHere && slices.Contains(st.Blocks[i].Lines, line) {
				return &st.Blocks[i]
			}
		}
		return nil
	}
	blockNames := map[string]bool{}
	for _, b := range st.Blocks {
		blockNames[b.Name] = true
	}
	segNames := map[string]bool{}
	for _, g := range st.Segments {
		segNames[g.Name] = true
	}

	for _, d := range deals {
		stem := fileStem(d.file)
		port := d.assets.Portfolio
		if !slices.ContainsFunc(set.Portfolios, func(p projection.AssetPortfolio) bool { return p.Name == port }) {
			add(FindingError, "deal %s: assets portfolio %q is not one of the model's asset_portfolios", filepath.Base(d.file), port)
			continue
		}
		// The deal's segment: a declared segment holding the whole portfolio,
		// else one made of the portfolio (taking it from the default segment).
		segName := ""
		for _, g := range st.Segments {
			if !g.Default && len(g.Where) == 0 && slices.Contains(g.Portfolios, port) {
				segName = g.Name
				break
			}
		}
		segEntity := ""
		var lines []string
		for _, l := range d.lines {
			if !unassigned[l] && declared(l) == nil {
				lines = append(lines, l)
			}
		}
		if segName == "" && !declaredPortfolio(st, port) {
			segEntity = oneEntity(st)
			if segEntity == "" {
				add(FindingError, "deal %s: the model has several entities: declare a segment of portfolio %s and say its entity", filepath.Base(d.file), port)
				continue
			}
			segName = uniqueStructName(port, segNames)
			segNames[segName] = true
			for i := range st.Segments {
				if st.Segments[i].Default {
					st.Segments[i].Portfolios = slices.DeleteFunc(slices.Clone(st.Segments[i].Portfolios), func(p string) bool { return p == port })
				}
			}
			st.Segments = append(st.Segments, projection.Segment{Derived: true, Name: segName, Entity: segEntity, Portfolios: []string{port}})
		} else if segName == "" {
			// Declared only with a where: the deal does not pick a segment.
			add(FindingWarn, "deal %s: portfolio %s is split into segments by where: say the deal's block and segment in blocks.yaml", filepath.Base(d.file), port)
			continue
		}
		g := segmentByName(st, segName)
		if len(lines) > 0 {
			bn := uniqueStructName(stem, blockNames)
			blockNames[bn] = true
			st.Blocks = append(st.Blocks, projection.Block{Derived: true, Name: bn, Entity: g.Entity, Fungibility: projection.FungibilityStandalone,
				Segment: segName, Lines: lines, LinesFrom: fmt.Sprintf("from %s · %s", filepath.Base(d.file), kindWords(d.assets.Kind))})
		}
		// Declared blocks holding this deal's lines keep their own segment.
		for _, l := range d.lines {
			if b := declared(l); b != nil && b.Segment != segName {
				text := fmt.Sprintf("block %s holds %s %s's lines but uses segment %s", b.Name, d.assets.Kind, port, orNone(b.Segment))
				if !slices.ContainsFunc(fs, func(f Finding) bool { return f.Text == text }) {
					add(FindingWarn, "%s", text)
				}
			}
		}
	}

	// Everything else: the general block (or, with two or more entities,
	// the unassigned block: ST1a), minus the lines a deal took.
	built := func(b *projection.Block) bool {
		return b.LinesFrom == projection.LinesDefault || b.LinesFrom == projection.LinesUnassigned
	}
	taken := map[string]bool{}
	for i := range st.Blocks {
		if !built(&st.Blocks[i]) {
			for _, l := range st.Blocks[i].Lines {
				taken[l] = true
			}
		}
	}
	for i := 0; i < len(st.Blocks); i++ {
		b := &st.Blocks[i]
		if !built(b) {
			continue
		}
		b.Lines = slices.DeleteFunc(slices.Clone(b.Lines), func(l string) bool { return taken[l] || unassigned[l] })
		if b.LinesFrom == projection.LinesDefault {
			b.LinesFrom = projection.LinesNotCeded
		}
		if len(b.Lines) == 0 {
			st.Blocks = slices.Delete(st.Blocks, i, i+1) // an empty default is not shown
			i--
		}
	}
	for i := 0; i < len(st.Segments); i++ {
		g := st.Segments[i]
		if g.Default && len(g.Portfolios) == 0 {
			st.Segments = slices.Delete(st.Segments, i, i+1)
			i--
		}
	}
	fs = append(fs, checkPartitions(set, st, pool)...)
	return st, fs
}

// checkPartitions checks the derived structure: every line in exactly one
// block, every holding in exactly one segment, a block's entity and its
// segment's entity agree, segments reconcile to their portfolios' market
// value, and empty blocks and segments. Each check says ok when it passes.
func checkPartitions(set *projection.Settings, st *projection.Structure, pool *assets.Config) []Finding {
	var fs []Finding
	add := func(level, format string, a ...any) { fs = append(fs, Finding{level, fmt.Sprintf(format, a...)}) }

	bad := 0
	for _, l := range set.Lines {
		var in []string
		for _, b := range st.Blocks {
			if slices.Contains(b.Lines, l.Name) {
				in = append(in, b.Name)
			}
		}
		switch {
		case len(in) == 0:
			add(FindingError, "line %s is in no block: say its block in blocks.yaml", l.Name)
			bad++
		case len(in) > 1:
			add(FindingError, "line %s is in blocks %s: a line is in exactly one block", l.Name, joinAnd(in))
			bad++
		}
	}
	if bad == 0 {
		add(FindingOK, "every line is in exactly one block")
	}
	// With two or more entities, a line or portfolio no block or segment
	// holds is in no entity (ST1a): it projects, and never stops a run.
	for _, l := range set.Lines {
		if st.BlockOf(l.Name).InNoEntity() {
			add(FindingWarn, "line %s is in no entity: projections run it, valuations leave it out", l.Name)
		}
	}
	for _, p := range set.Portfolios {
		for _, g := range st.SegmentOf(p.Name) {
			if g.Entity == "" {
				add(FindingWarn, "portfolio %s is in no entity: projections run it, valuations leave it out", p.Name)
				break
			}
		}
	}

	bad = 0
	for _, b := range st.Blocks {
		if b.Segment == "" {
			continue
		}
		g := segmentByName(st, b.Segment)
		if g != nil && g.Entity != b.Entity {
			add(FindingError, "block %s is in entity %s but its segment %s is in entity %s", b.Name, b.Entity, g.Name, g.Entity)
			bad++
		}
	}
	if bad == 0 {
		add(FindingOK, "every block and its segment are in one entity")
	}

	// A segment is projected once, under one strategy and one opening rule
	// (VB01_4e): its blocks must agree on both.
	for _, g := range st.Segments {
		var strategies, fung []string
		var users []string
		for _, b := range st.Blocks {
			if b.Segment != g.Name {
				continue
			}
			users = append(users, b.Name)
			if b.Strategy != "" && !slices.Contains(strategies, b.Strategy) {
				strategies = append(strategies, b.Strategy)
			}
			if !slices.Contains(fung, b.Fungibility) {
				fung = append(fung, b.Fungibility)
			}
		}
		if len(strategies) > 1 {
			add(FindingError, "segment %s is used by blocks %s with different strategies, %s: a segment is projected under one strategy", g.Name, joinAnd(users), joinAnd(strategies))
		}
		if len(fung) > 1 {
			add(FindingError, "segment %s is used by blocks %s, some standalone and some pooled: a standalone account is not shared with pooled blocks", g.Name, joinAnd(users))
		}
	}

	for _, b := range st.Blocks {
		if len(b.Lines) == 0 {
			add(FindingWarn, "block %s has no lines", b.Name)
		}
	}
	for _, g := range st.Segments {
		for k := range g.Where {
			if k != "segment" {
				add(FindingError, "segment %s: where names column %q, but only segment is read from holdings", g.Name, k)
			}
		}
	}

	if pool == nil {
		return fs
	}
	// Holdings: each in exactly one segment.
	file := func(p string) string {
		if pool.Pool != nil {
			for _, pi := range pool.Pool.Portfolios {
				if pi.Name == p {
					for _, f := range pi.Files {
						if f.Role == "holdings" {
							return f.File
						}
					}
				}
			}
		}
		return p
	}
	count := map[string]int{}        // segment → holdings
	segMV := map[[2]string]float64{} // segment, portfolio → market value
	portMV := map[string]float64{}
	var portOrder []string
	bad = 0
	for _, h := range pool.Bonds {
		if _, ok := portMV[h.Portfolio]; !ok {
			portOrder = append(portOrder, h.Portfolio)
		}
		portMV[h.Portfolio] += h.MarketValue
		var in []string
		for _, g := range st.Segments {
			if !slices.Contains(g.Portfolios, h.Portfolio) {
				continue
			}
			if v, ok := g.Where["segment"]; ok && v != h.Segment {
				continue
			}
			if len(g.Where) > 0 && g.Where["segment"] == "" {
				continue // a where on another column selects nothing
			}
			in = append(in, g.Name)
		}
		switch len(in) {
		case 1:
			count[in[0]]++
			segMV[[2]string{in[0], h.Portfolio}] += h.MarketValue
		case 0:
			add(FindingError, "holding %s in %s (portfolio %s) is in no segment: its segment value %q matches no segment's where", h.ID, file(h.Portfolio), h.Portfolio, h.Segment)
			bad++
		default:
			add(FindingError, "holding %s in %s (portfolio %s) is in segments %s: a holding is in exactly one segment", h.ID, file(h.Portfolio), h.Portfolio, joinAnd(in))
			bad++
		}
	}
	if bad == 0 {
		add(FindingOK, "every holding is in exactly one segment")
	}
	for _, g := range st.Segments {
		if count[g.Name] == 0 {
			add(FindingWarn, "segment %s has no holdings", g.Name)
		}
	}
	bad = 0
	for _, p := range portOrder {
		sum := 0.0
		for _, g := range st.Segments {
			if slices.Contains(g.Portfolios, p) {
				sum += segMV[[2]string{g.Name, p}]
			}
		}
		if math.Abs(sum-portMV[p]) > centTolerance {
			add(FindingError, "segments of portfolio %s hold a market value of %.2f but the portfolio's is %.2f", p, sum, portMV[p])
			bad++
		}
	}
	if bad == 0 && len(portOrder) > 0 {
		add(FindingOK, "segments reconcile to their portfolios' market value")
	}
	return fs
}

// structureFailure is the error a run fails with: the error findings, when
// the model declares structure or a deal has assets (nil otherwise).
func structureFailure(set *projection.Settings, deals []*dealOf, fs []Finding) error {
	if !hasStructureChecks(set, deals) {
		return nil
	}
	var msgs []string
	for _, f := range fs {
		if f.Level == FindingError {
			msgs = append(msgs, f.Text)
		}
	}
	if len(msgs) == 0 {
		return nil
	}
	return fmt.Errorf("structure: %s", strings.Join(msgs, "; "))
}

func cloneStructure(s *projection.Structure) *projection.Structure {
	out := *s
	out.Entities = slices.Clone(s.Entities)
	out.Blocks = slices.Clone(s.Blocks)
	for i := range out.Blocks {
		out.Blocks[i].Lines = slices.Clone(out.Blocks[i].Lines)
	}
	out.Segments = slices.Clone(s.Segments)
	for i := range out.Segments {
		out.Segments[i].Portfolios = slices.Clone(out.Segments[i].Portfolios)
	}
	return &out
}

func segmentByName(st *projection.Structure, name string) *projection.Segment {
	for i := range st.Segments {
		if st.Segments[i].Name == name {
			return &st.Segments[i]
		}
	}
	return nil
}

// declaredPortfolio reports whether a declared (non-default) segment holds
// the portfolio.
func declaredPortfolio(st *projection.Structure, p string) bool {
	return slices.ContainsFunc(st.Segments, func(g projection.Segment) bool { return !g.Default && slices.Contains(g.Portfolios, p) })
}

func oneEntity(st *projection.Structure) string {
	if len(st.Entities) == 1 {
		return st.Entities[0].Name
	}
	return ""
}

func uniqueStructName(name string, used map[string]bool) string {
	for used[name] {
		name += "_deal"
	}
	return name
}

// fileStem is a file's base name without its extension.
func fileStem(path string) string {
	b := filepath.Base(path)
	return strings.TrimSuffix(b, filepath.Ext(b))
}

func kindWords(kind string) string {
	if kind == reinsurance.AssetsFundsWithheld {
		return "funds withheld account"
	}
	return "trust account"
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

func joinAnd(list []string) string {
	switch len(list) {
	case 0:
		return ""
	case 1:
		return list[0]
	}
	return strings.Join(list[:len(list)-1], ", ") + " and " + list[len(list)-1]
}

// deriveStructure derives the run's structure and runs the partition checks
// (the function above, with the holdings loaded when the checks apply). A
// run fails on an error only when the model declares structure or a deal
// has assets, and on an intercompany deal the structure cannot carry
// (checkIntercompany). The holdings checked are the run's selected pool and
// every deal's portfolio, selected or not (checkPool, VB01_13a).
func (sh *shared) deriveStructure(rejectRows bool) error {
	deals := dealsWithAssets(sh.settings.Lines, sh.structureTreaties())
	sh.structure = sh.settings.Structure
	sh.intercompany = intercompanyDeals(sh.settings.Lines, sh.treaties)
	if !hasStructureChecks(&sh.settings, deals) {
		// An intercompany deal needs declared entities: with none, the
		// check refuses it.
		return checkIntercompany(sh.settings.Lines, sh.structure, sh.intercompany)
	}
	if sh.noAssets {
		// A valuation reading no holdings: the checks without them (as
		// with no pool loaded), so its model's holdings never stop it.
		sh.structure, sh.structureFindings = deriveStructure(&sh.settings, sh.structureTreaties(), nil)
		if err := structureFailure(&sh.settings, deals, sh.structureFindings); err != nil {
			return err
		}
		return checkIntercompany(sh.settings.Lines, sh.structure, sh.intercompany)
	}
	var pool *assets.Config
	if sh.pool != nil && len(sh.pool.Portfolios) > 0 {
		var err error
		if pool, err = assets.LoadPool(*sh.pool, sh.assetOptions()); err != nil {
			return fmt.Errorf("structure: the holdings do not load: %w", err)
		}
	}
	// A deal's portfolio the run does not select is loaded on its own for
	// the checks (VB01_13a): its failure is a finding, never the run's.
	type unchecked struct {
		portfolio string
		err       error
	}
	var failed []unchecked
	for _, p := range dealPortfolios(sh.pool, &sh.settings, deals) {
		if !sh.ownAssets.keepsPortfolio(p.Name) {
			continue
		}
		spec := assets.PoolSpec{Source: sh.settings.SourceFile, ValuationDate: sh.settings.ValuationDate, RejectRows: rejectRows,
			Portfolios: []assets.PortfolioSpec{portfolioSpec(p)}}
		sh.ownAssets.scopePool(&spec)
		one, err := assets.LoadPool(spec, sh.assetOptions())
		if err != nil {
			failed = append(failed, unchecked{p.Name, err})
			continue
		}
		if pool == nil {
			pool = &assets.Config{Pool: &assets.PoolInfo{}}
		}
		pool.Bonds = append(pool.Bonds, one.Bonds...)
		if pool.Pool != nil && one.Pool != nil {
			pool.Pool.Portfolios = append(pool.Pool.Portfolios, one.Pool.Portfolios...)
		}
	}
	sh.structure, sh.structureFindings = deriveStructure(&sh.settings, sh.structureTreaties(), pool)
	for _, u := range failed {
		sh.structureFindings = uncheckedPortfolio(sh.structureFindings, sh.structure, deals, u.portfolio, u.err)
	}
	if err := structureFailure(&sh.settings, deals, sh.structureFindings); err != nil {
		return err
	}
	return checkIntercompany(sh.settings.Lines, sh.structure, sh.intercompany)
}

// dealPortfolios are the model's portfolios, in model order, that a deal
// with assets on a line this run projects names (deals: sh.treaties holds
// the run's lines only, so -lines is respected) and that the run's
// selection leaves out: a deal's assets are part of the model whether or
// not the run selects its portfolio (VB01_13a). A deal's portfolio that is
// not the model's is left out here: deriveStructure says so.
func dealPortfolios(selected *assets.PoolSpec, set *projection.Settings, deals []*dealOf) []projection.AssetPortfolio {
	var out []projection.AssetPortfolio
	for _, p := range set.Portfolios {
		if selected != nil && slices.ContainsFunc(selected.Portfolios, func(s assets.PortfolioSpec) bool { return s.Name == p.Name }) {
			continue
		}
		if slices.ContainsFunc(deals, func(d *dealOf) bool { return d.assets.Portfolio == p.Name }) {
			out = append(out, p)
		}
	}
	return out
}

// uncheckedPortfolio adds to fs, for each deal naming portfolio, a warning
// that the portfolio (not selected by the run) does not load and its
// segment's holdings are unchecked, in place of the segment's "has no
// holdings" warning.
func uncheckedPortfolio(fs []Finding, st *projection.Structure, deals []*dealOf, portfolio string, err error) []Finding {
	var segs []string
	if st != nil {
		for _, g := range st.Segments {
			if slices.Contains(g.Portfolios, portfolio) {
				segs = append(segs, g.Name)
			}
		}
	}
	fs = slices.DeleteFunc(fs, func(f Finding) bool {
		return f.Level == FindingWarn && slices.ContainsFunc(segs, func(g string) bool { return f.Text == "segment "+g+" has no holdings" })
	})
	seg := "its segment"
	if len(segs) > 0 {
		seg = "segment " + joinAnd(segs)
	}
	for _, d := range deals {
		if d.assets.Portfolio == portfolio {
			fs = append(fs, Finding{FindingWarn, fmt.Sprintf("deal %s: portfolio %s, which this run does not select, does not load (%v): %s is unchecked",
				filepath.Base(d.file), portfolio, err, seg)})
		}
	}
	return fs
}

// pathExists reports whether path names a file that exists.
func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
