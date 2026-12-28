package gui

// ST2a: Structure › Mapping. One row per product (a line of business) and
// per asset portfolio: its entity and its block. GET /api/structure reads
// the rows from the engine's structure (runner.InspectStructure, after the
// deals' blocks are derived); POST /api/structure/mapping translates the
// rows a page changed (or a CSV file's rows) into the structure documents,
// writing nothing: the page saves them through POST /api/structure. The
// page never computes an assignment.

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// Row kinds, as the CSV writes them.
const (
	mapProduct   = "product"
	mapNewSales  = "new_sales"
	mapPortfolio = "portfolio"
)

// Why a row is set elsewhere (a read-only row), or why an imported row
// was skipped.
const (
	setInDeal  = "deal"  // a deal with its own assets derives its block
	setBySplit = "split" // a holdings column splits the portfolio
)

// mappingRow is one row of the Mapping table.
type mappingRow struct {
	Item   string `json:"item"`
	Kind   string `json:"kind"`   // mapProduct, mapNewSales, mapPortfolio
	Entity string `json:"entity"` // "" in no entity
	// Block is "" for the entity's General block (or, in no entity, none).
	Block string `json:"block"`
	// Blocks are a split portfolio's blocks.
	Blocks []string `json:"blocks,omitempty"`
	// Of is a new-sales line's product; Follows is it too, while the line
	// follows its product's block (listed in no block).
	Of       string `json:"of,omitempty"`
	Follows  string `json:"follows,omitempty"`
	ReadOnly bool   `json:"read_only"`
	Set      string `json:"set,omitempty"`    // a read-only row's reason: setInDeal, setBySplit
	Source   string `json:"source,omitempty"` // its small line, in the engine's words
	SetIn    string `json:"set_in,omitempty"` // the file it is set in
	Href     string `json:"href"`
}

type mappingEntity struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

// mappingChoices are what the row dropdowns offer.
type mappingChoices struct {
	Entities []mappingEntity `json:"entities"`
	// Blocks are each entity's blocks but its General block, by name.
	Blocks map[string][]string `json:"blocks"`
	// Taken are every block's name: a new block takes none of them.
	Taken []string `json:"taken"`
	// None is whether "in no entity" is offered: two or more entities.
	None bool `json:"none"`
	// Implicit: the model names no structure file (one entity, every item
	// in its General block until the first save).
	Implicit bool `json:"implicit"`
}

// mappingModel is what the rows are read against: the model's lines and
// portfolios, the rows set elsewhere (from the engine), and the files.
type mappingModel struct {
	lines      []projection.Line
	portfolios []string
	readOnly   map[string]mappingRow // by rowKey
	derived    []string              // the deal blocks' names
	dealBlocks []projection.Block    // the deal blocks (ST2b's read-only rows)
	derivedSeg []string              // the deal segments' names
	implicit   bool
	// entitiesFile is whether the entities file exists (else the one
	// built entity, labeled Company).
	entitiesFile bool
	segmentsFile string
}

func rowKey(kind, item string) string {
	if kind == mapPortfolio {
		return "portfolio:" + item
	}
	return "line:" + item
}

func newMappingModel(set *projection.Settings, st *projection.Structure, out *structureResponse, entitiesFile bool) *mappingModel {
	mm := &mappingModel{readOnly: map[string]mappingRow{}, implicit: !st.Declared, entitiesFile: entitiesFile, segmentsFile: out.Files["segments"]}
	if set != nil {
		mm.lines = set.Lines
		for _, p := range set.Portfolios {
			mm.portfolios = append(mm.portfolios, p.Name)
		}
	}
	for _, b := range st.Blocks {
		if b.Derived {
			mm.derived = append(mm.derived, b.Name)
			mm.dealBlocks = append(mm.dealBlocks, b)
		}
	}
	for _, g := range st.Segments {
		if g.Derived {
			mm.derivedSeg = append(mm.derivedSeg, g.Name)
		}
	}
	return mm
}

// generalBlock is the name of an entity's General block (D3): general in a
// model of one entity, <entity>_general otherwise.
func generalBlock(entity string, entities int) string {
	if entities <= 1 {
		return projection.DefaultBlock
	}
	return entity + "_" + projection.DefaultBlock
}

// isGeneralBlock is whether b is an entity's General block (D3) in a model
// of entities entities: built, or named as generalBlock names it.
func isGeneralBlock(b *projection.Block, entities int) bool {
	return b.LinesFrom == projection.LinesDefault || b.LinesFrom == projection.LinesNotCeded || b.Name == generalBlock(b.Entity, entities)
}

// dealSource is a deal block's source words as a small line ("From
// deal9.yaml · funds withheld") and the deal file's name.
func dealSource(linesFrom string) (string, string) {
	file, _, _ := strings.Cut(strings.TrimPrefix(linesFrom, "from "), " · ")
	if linesFrom == "" {
		return "From a deal", ""
	}
	return strings.ToUpper(linesFrom[:1]) + linesFrom[1:], file
}

// engineRows are the rows as the engine's structure has them; documents
// say which new-sales lines follow their product (listed in no block).
func (mm *mappingModel) engineRows(st *projection.Structure, documents map[string]map[string]any) []mappingRow {
	d := cloneDocs(documents)
	n := len(st.Entities)
	sole := ""
	if n == 1 {
		sole = st.Entities[0].Name
	}
	general := func(b *projection.Block) bool { return isGeneralBlock(b, n) }
	var rows []mappingRow
	for _, l := range mm.lines {
		r := mappingRow{Item: l.Name, Kind: mapProduct, Href: "#/product/" + pathEsc(l.Name)}
		if l.NewSalesOf != "" {
			r.Kind, r.Of, r.Href = mapNewSales, l.NewSalesOf, "#/newsales/edit/"+pathEsc(l.Name)
		}
		b := st.BlockOf(l.Name)
		switch {
		case b != nil && b.Derived:
			r.ReadOnly, r.Set, r.Entity, r.Block, r.Href = true, setInDeal, b.Entity, b.Name, "#/liabilities/deals"
			r.Source, r.SetIn = dealSource(b.LinesFrom)
			mm.readOnly[rowKey(r.Kind, r.Item)] = r
		case b == nil:
			r.Entity = sole
		case b.InNoEntity():
		default:
			r.Entity = b.Entity
			if !general(b) {
				r.Block = b.Name
			}
		}
		if !r.ReadOnly && r.Kind == mapNewSales && d.blockListing(l.Name) == nil {
			r.Follows = l.NewSalesOf
		}
		rows = append(rows, r)
	}
	for _, p := range mm.portfolios {
		r := mappingRow{Item: p, Kind: mapPortfolio, Href: "#/portfolio/" + pathEsc(p)}
		gs := st.SegmentOf(p)
		var named []*projection.Block
		split, deal := false, (*projection.Block)(nil)
		dealSeg := false
		for _, g := range gs {
			split = split || len(g.Where) > 0
			dealSeg = dealSeg || g.Derived
			for i := range st.Blocks {
				if b := &st.Blocks[i]; b.Segment == g.Name {
					named = append(named, b)
					if b.Derived && deal == nil {
						deal = b
					}
				}
			}
		}
		switch {
		case split:
			r.ReadOnly, r.Set, r.SetIn = true, setBySplit, filepath.Base(mm.segmentsFile)
			r.Href = "#/doc/segments/" + pathEsc(mm.segmentsFile)
			var entities []string
			for _, g := range gs {
				if g.Entity != "" && !slices.Contains(entities, g.Entity) {
					entities = append(entities, g.Entity)
				}
			}
			r.Entity = strings.Join(entities, ", ")
			for _, b := range named {
				if !slices.Contains(r.Blocks, b.Name) {
					r.Blocks = append(r.Blocks, b.Name)
				}
			}
			r.Block = strings.Join(r.Blocks, ", ")
			word := "blocks"
			if len(r.Blocks) == 1 {
				word = "block"
			}
			r.Source = fmt.Sprintf("Split by the holdings' segment column · %d %s", len(r.Blocks), word)
		case deal != nil || dealSeg:
			r.ReadOnly, r.Set, r.Href = true, setInDeal, "#/liabilities/deals"
			if len(gs) > 0 {
				r.Entity = gs[0].Entity
			}
			if deal != nil {
				r.Block = deal.Name
				r.Source, r.SetIn = dealSource(deal.LinesFrom)
			} else {
				r.Source, r.SetIn = dealSource("")
			}
		case len(gs) == 0:
			r.Entity = sole
		default:
			r.Entity = gs[0].Entity
			if len(named) > 0 && !general(named[0]) && !named[0].InNoEntity() {
				r.Block = named[0].Name
			}
		}
		if r.ReadOnly {
			mm.readOnly[rowKey(r.Kind, r.Item)] = r
		}
		rows = append(rows, r)
	}
	return rows
}

// docRows are the rows the documents say, as the engine would read them
// (ST1a's rules: a new-sales line listed nowhere follows its product; an
// item listed nowhere is in the one entity's General block, or in no
// entity); the rows set elsewhere are the engine's. The answer of POST
// /api/structure/mapping, before anything is saved.
func (mm *mappingModel) docRows(d docSet) []mappingRow {
	ents := d.entityNames()
	n := len(ents)
	sole := ""
	if n == 1 {
		sole = ents[0]
	}
	place := func(r *mappingRow, b map[string]any) {
		if b == nil {
			r.Entity = sole
			return
		}
		r.Entity = d.entityOf(b)
		if name := str(b["name"]); name != generalBlock(r.Entity, n) {
			r.Block = name
		}
	}
	var rows []mappingRow
	for _, l := range mm.lines {
		r := mappingRow{Item: l.Name, Kind: mapProduct, Href: "#/product/" + pathEsc(l.Name)}
		if l.NewSalesOf != "" {
			r.Kind, r.Of, r.Href = mapNewSales, l.NewSalesOf, "#/newsales/edit/"+pathEsc(l.Name)
		}
		if ro, ok := mm.readOnly[rowKey(r.Kind, r.Item)]; ok {
			rows = append(rows, ro)
			continue
		}
		b := d.blockListing(l.Name)
		if b == nil && l.NewSalesOf != "" {
			r.Follows = l.NewSalesOf
			b = d.blockListing(l.NewSalesOf)
		}
		place(&r, b)
		rows = append(rows, r)
	}
	for _, p := range mm.portfolios {
		r := mappingRow{Item: p, Kind: mapPortfolio, Href: "#/portfolio/" + pathEsc(p)}
		if ro, ok := mm.readOnly[rowKey(r.Kind, r.Item)]; ok {
			rows = append(rows, ro)
			continue
		}
		g := d.segmentHolding(p)
		switch {
		case g == nil:
			r.Entity = sole
		default:
			r.Entity = d.entityOf(g)
			if b := d.blockNaming(str(g["name"])); b != nil {
				place(&r, b)
			}
		}
		rows = append(rows, r)
	}
	return rows
}

// view puts the rows, the choices and the read-back on out.
func (mm *mappingModel) view(out *structureResponse, documents map[string]map[string]any, rows []mappingRow) {
	d := cloneDocs(documents)
	if rows == nil {
		rows = []mappingRow{}
	}
	out.Rows = rows
	out.Changed = []string{}
	c := mappingChoices{Entities: []mappingEntity{}, Blocks: map[string][]string{}, Taken: slices.Clone(mm.derived), Implicit: mm.implicit}
	names := d.entityNames()
	for _, e := range d.list("entities") {
		name := str(e["name"])
		label := str(e["label"])
		if label == "" {
			label = name
		}
		// The built entity of a model with no entities file.
		if !mm.entitiesFile && name == projection.DefaultEntity && label == name {
			label = "Company"
		}
		c.Entities = append(c.Entities, mappingEntity{name, label})
		c.Blocks[name] = []string{}
	}
	c.None = len(names) >= 2
	for _, b := range d.list("blocks") {
		name, entity := str(b["name"]), d.entityOf(b)
		c.Taken = append(c.Taken, name)
		if _, ok := c.Blocks[entity]; ok && name != generalBlock(entity, len(names)) {
			c.Blocks[entity] = append(c.Blocks[entity], name)
		}
	}
	out.Choices = c
	out.Readback = mappingReadback(rows, len(names))
}

// mappingReadback is the page's read-back: "11 items across 2 entities and
// 5 blocks." and, when some are in no entity, what that means (entities:
// the model's count, which names its General blocks).
func mappingReadback(rows []mappingRow, entities int) string {
	inEntity, blocks := map[string]bool{}, map[string]bool{}
	var none []string
	for _, r := range rows {
		if r.Entity == "" {
			none = append(none, r.Item)
			continue
		}
		for _, e := range strings.Split(r.Entity, ", ") {
			inEntity[e] = true
		}
		if len(r.Blocks) > 0 {
			for _, b := range r.Blocks {
				if b == generalBlock(r.Entity, entities) {
					b = ""
				}
				blocks[r.Entity+"/"+b] = true
			}
		} else {
			blocks[r.Entity+"/"+r.Block] = true
		}
	}
	count := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	text := count(len(rows), "item", "items") + "."
	if len(inEntity) > 0 {
		text = fmt.Sprintf("%s across %s and %s.", count(len(rows), "item", "items"), count(len(inEntity), "entity", "entities"), count(len(blocks), "block", "blocks"))
	}
	switch {
	case len(none) == 1:
		text += " " + none[0] + " is in no entity: projections run it, and valuations leave it out until it is given one."
	case len(none) > 3:
		text += fmt.Sprintf(" %d items are in no entity: projections run them, and valuations leave them out until they are given one.", len(none))
	case len(none) > 1:
		text += " " + joinWords(none) + " are in no entity: projections run them, and valuations leave them out until they are given one."
	}
	return text
}

// joinWords is "A and B", "A, B and C".
func joinWords(xs []string) string {
	if len(xs) < 2 {
		return strings.Join(xs, "")
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}

// ---- the documents --------------------------------------------------------

// docSet is the three structure documents as the page sends them (JSON):
// kind → {kind: [rows]}.
type docSet map[string]map[string]any

// cloneDocs is a deep copy, through JSON (so every list is []any and every
// row map[string]any).
func cloneDocs(documents map[string]map[string]any) docSet {
	out := docSet{}
	raw, _ := json.Marshal(documents)
	json.Unmarshal(raw, &out)
	for _, kind := range []string{"entities", "blocks", "segments"} {
		if out[kind] == nil {
			out[kind] = map[string]any{kind: []any{}}
		}
		if _, ok := out[kind][kind].([]any); !ok {
			out[kind][kind] = []any{}
		}
	}
	return out
}

// pathEsc is a name or path as one route segment.
func pathEsc(s string) string { return url.PathEscape(s) }

func str(v any) string { s, _ := v.(string); return strings.TrimSpace(s) }

func strs(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

func anys(xs []string) []any {
	out := []any{}
	for _, x := range xs {
		out = append(out, x)
	}
	return out
}

func (d docSet) list(kind string) []map[string]any {
	var out []map[string]any
	list, _ := d[kind][kind].([]any)
	for _, x := range list {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func (d docSet) add(kind string, row map[string]any) {
	list, _ := d[kind][kind].([]any)
	d[kind][kind] = append(list, row)
}

func (d docSet) entityNames() []string {
	var out []string
	for _, e := range d.list("entities") {
		out = append(out, str(e["name"]))
	}
	return out
}

// entityOf is a block's or segment's entity: the one it names, or the
// model's one entity.
func (d docSet) entityOf(m map[string]any) string {
	if e := str(m["entity"]); e != "" {
		return e
	}
	if names := d.entityNames(); len(names) == 1 {
		return names[0]
	}
	return ""
}

func (d docSet) named(kind, name string) map[string]any {
	for _, m := range d.list(kind) {
		if str(m["name"]) == name {
			return m
		}
	}
	return nil
}

// dropLine takes a line out of every block's lines; the blocks that listed
// it, by name.
func (d docSet) dropLine(line string) []string {
	var out []string
	for _, b := range d.list("blocks") {
		if lines := strs(b["lines"]); slices.Contains(lines, line) {
			b["lines"] = anys(slices.DeleteFunc(lines, func(l string) bool { return l == line }))
			out = append(out, str(b["name"]))
		}
	}
	return out
}

// dropPortfolio takes a portfolio out of every segment: the segments that
// held it, by name, and those it leaves with none (dropSegments).
func (d docSet) dropPortfolio(portfolio string) (held []string, emptied map[string]bool) {
	emptied = map[string]bool{}
	for _, g := range d.list("segments") {
		if ps := strs(g["portfolios"]); slices.Contains(ps, portfolio) {
			ps = slices.DeleteFunc(ps, func(p string) bool { return p == portfolio })
			g["portfolios"] = anys(ps)
			held = append(held, str(g["name"]))
			if len(ps) == 0 {
				emptied[str(g["name"])] = true
			}
		}
	}
	return held, emptied
}

// dropSegments removes the segments left with no portfolios: the loader
// reads an empty segment as an error. A block naming one is left with none
// (it gets a new one when a portfolio is mapped to it again).
func (d docSet) dropSegments(emptied map[string]bool) {
	if len(emptied) == 0 {
		return
	}
	kept := []any{}
	for _, g := range d.list("segments") {
		if !emptied[str(g["name"])] {
			kept = append(kept, g)
		}
	}
	d["segments"]["segments"] = kept
	for _, b := range d.list("blocks") {
		if emptied[str(b["segment"])] {
			b["segment"] = ""
		}
	}
}

func (d docSet) blockListing(line string) map[string]any {
	for _, b := range d.list("blocks") {
		if slices.Contains(strs(b["lines"]), line) {
			return b
		}
	}
	return nil
}

func (d docSet) blockNaming(segment string) map[string]any {
	for _, b := range d.list("blocks") {
		if segment != "" && str(b["segment"]) == segment {
			return b
		}
	}
	return nil
}

func (d docSet) segmentHolding(portfolio string) map[string]any {
	for _, g := range d.list("segments") {
		if slices.Contains(strs(g["portfolios"]), portfolio) {
			return g
		}
	}
	return nil
}

// ---- POST /api/structure/mapping ----------------------------------------

// mappingChange is a row as the page (or a CSV file) sets it.
type mappingChange struct {
	Item   string `json:"item"`
	Kind   string `json:"kind"`
	Entity string `json:"entity"` // "" in no entity
	Block  string `json:"block"`  // "" the entity's General block
	// Follow and Own are a new-sales line's row menu: follow its product,
	// or be set on its own (listed in its block).
	Follow bool `json:"follow,omitempty"`
	Own    bool `json:"own,omitempty"`
}

// Why an imported row was skipped (beside setInDeal and setBySplit).
const (
	skipMissing  = "missing"   // names an item the model lacks
	skipMarked   = "marked"    // its set_in names a file
	skipOther    = "other"     // names a block of another entity
	skipNoEntity = "no entity" // names a new block and no entity
	skipName     = "name"      // names a new entity or block the loader would refuse
)

// apply translates one changed row into d (base: the rows before the
// change, so a row as it was changes nothing); the reason it was skipped,
// "" when applied.
func (mm *mappingModel) apply(d docSet, ch mappingChange, base map[string]mappingRow) string {
	kind := ch.Kind
	if kind == mapNewSales {
		kind = mapProduct
	}
	key := rowKey(kind, ch.Item)
	cur, ok := base[key]
	if !ok || kind != mapProduct && kind != mapPortfolio {
		return skipMissing
	}
	if cur.ReadOnly {
		return cur.Set
	}
	ents := d.entityNames()
	if ch.Entity == "" && ch.Block != "" {
		switch b := d.named("blocks", ch.Block); {
		case b != nil:
			ch.Entity = d.entityOf(b)
		case len(ents) == 1:
			ch.Entity = ents[0]
		default:
			return skipNoEntity
		}
	}
	if ch.Entity == "" && len(ents) == 1 {
		ch.Entity = ents[0] // in a one-entity model, every item is in it
	}
	follows := cur.Follows != ""
	switch {
	case ch.Follow:
		if cur.Kind != mapNewSales {
			return ""
		}
	case ch.Own:
		if cur.Kind != mapNewSales || !follows {
			return ""
		}
		ch.Entity, ch.Block = cur.Entity, cur.Block
		if ch.Entity == "" {
			return "" // in no entity, following and on its own are one
		}
	case ch.Entity == cur.Entity && ch.Block == cur.Block:
		return "" // as it was
	}
	// A new entity or block takes a name the loader reads: an import's
	// row naming one it would refuse is skipped, never written.
	group := str(d["entities"]["group.name"])
	badName := func(name string) bool { return !productName.MatchString(name) || name == group }
	if ch.Entity != "" && !slices.Contains(ents, ch.Entity) && badName(ch.Entity) {
		return skipName
	}
	if ch.Entity != "" && !ch.Follow && ch.Block != "" && d.named("blocks", ch.Block) == nil && !slices.Contains(mm.derived, ch.Block) && badName(ch.Block) {
		return skipName
	}
	if ch.Entity != "" && !slices.Contains(ents, ch.Entity) {
		mm.addEntity(d, ch.Entity, base)
		ents = d.entityNames()
	}
	var target map[string]any
	if ch.Entity != "" && !ch.Follow {
		name := ch.Block
		if name == "" {
			name = generalBlock(ch.Entity, len(ents))
		}
		if slices.Contains(mm.derived, name) {
			return skipOther
		}
		target = d.named("blocks", name)
		if target == nil {
			target = map[string]any{"name": name, "entity": ch.Entity, "fungibility": projection.FungibilityPooled, "segment": "", "strategy": "", "lines": []any{}}
			d.add("blocks", target)
		} else if d.entityOf(target) != ch.Entity {
			return skipOther
		}
	}
	if kind == mapProduct {
		d.dropLine(ch.Item)
		if target != nil {
			target["lines"] = append(anys(strs(target["lines"])), ch.Item)
		}
		return ""
	}
	// A portfolio: out of every segment, into the block's.
	_, emptied := d.dropPortfolio(ch.Item)
	if target != nil {
		segName := str(target["segment"])
		g := d.named("segments", segName)
		if segName == "" || g == nil && slices.Contains(mm.derivedSeg, segName) {
			// A block with no segment gets one named after it, in its entity.
			used := map[string]bool{}
			for _, x := range d.list("segments") {
				used[str(x["name"])] = true
			}
			for _, x := range mm.derivedSeg {
				used[x] = true
			}
			segName = str(target["name"])
			for used[segName] {
				segName += "_assets"
			}
			target["segment"] = segName
			g = nil
		}
		if g == nil {
			g = map[string]any{"name": segName, "entity": d.entityOf(target), "portfolios": []any{}}
			d.add("segments", g)
		}
		g["portfolios"] = append(anys(strs(g["portfolios"])), ch.Item)
		delete(emptied, segName)
	}
	d.dropSegments(emptied)
	return ""
}

// addEntity adds an entity an import names. A model of one entity becomes
// one of two: what was in the one entity by default (blank entity, listed
// nowhere) is written into it first, so nothing moves.
func (mm *mappingModel) addEntity(d docSet, name string, base map[string]mappingRow) {
	if ents := d.entityNames(); len(ents) == 1 {
		sole := ents[0]
		for _, kind := range []string{"blocks", "segments"} {
			for _, m := range d.list(kind) {
				if str(m["entity"]) == "" {
					m["entity"] = sole
				}
			}
		}
		for _, r := range base {
			if r.ReadOnly || r.Entity != sole || r.Follows != "" {
				continue
			}
			listed := r.Kind == mapPortfolio && d.segmentHolding(r.Item) != nil || r.Kind != mapPortfolio && d.blockListing(r.Item) != nil
			if listed {
				continue
			}
			block := r.Block
			if block == "" {
				block = generalBlock(sole, 1)
			}
			placed := r
			placed.Entity = "" // so the change below applies
			mm.apply(d, mappingChange{Item: r.Item, Kind: r.Kind, Entity: sole, Block: block}, map[string]mappingRow{rowKey(r.Kind, r.Item): placed})
		}
	}
	d.add("entities", map[string]any{"name": name, "label": name})
}

func rowsByKey(rows []mappingRow) map[string]mappingRow {
	out := map[string]mappingRow{}
	for _, r := range rows {
		out[rowKey(r.Kind, r.Item)] = r
	}
	return out
}

// changedKinds are the documents d changes from before.
func changedKinds(before, d docSet) []string {
	out := []string{}
	for _, kind := range []string{"entities", "blocks", "segments"} {
		if !reflect.DeepEqual(before[kind], d[kind]) {
			out = append(out, kind)
		}
	}
	return out
}

func (s *Server) postStructureMapping(r *http.Request) (any, error) {
	req, err := decode[struct {
		Documents map[string]map[string]any `json:"documents"`
		Changes   []mappingChange           `json:"changes"`
		CSV       string                    `json:"csv" path:"file"` // a file to import
	}](r)
	if err != nil {
		return nil, err
	}
	view, mm, err := s.structureView()
	if err != nil {
		return nil, err
	}
	documents := req.Documents
	if documents == nil {
		documents = view.Documents
	}
	before := cloneDocs(documents)
	d := cloneDocs(documents)
	changes := req.Changes
	skipped := map[string]int{}
	if req.CSV != "" {
		var marked []mappingChange
		changes, marked, err = s.readMappingCSV(req.CSV)
		if err != nil {
			return nil, err
		}
		base := rowsByKey(mm.docRows(d))
		for _, ch := range marked {
			kind := ch.Kind
			if kind == mapNewSales {
				kind = mapProduct
			}
			switch r, ok := base[rowKey(kind, ch.Item)]; {
			case !ok:
				skipped[skipMissing]++
			case r.ReadOnly:
				skipped[r.Set]++
			default:
				skipped[skipMarked]++
			}
		}
	}
	// Every row is read against the rows as they were before the changes:
	// a row left as it was changes nothing (a new-sales line exported
	// following its product keeps following it when the product moves).
	base := rowsByKey(mm.docRows(d))
	for _, ch := range changes {
		if why := mm.apply(d, ch, base); why != "" {
			skipped[why]++
		}
	}
	out := view
	out.Documents = d
	mm.view(&out, d, mm.docRows(d))
	out.Changed = changedKinds(before, d)
	if req.CSV != "" {
		out.Note = skipNote(skipped)
	}
	return out, nil
}

// skipNote is the import's one note: "3 rows were skipped: 2 name items not
// in this model, 1 is set in a deal file." ("" when none was).
func skipNote(skipped map[string]int) string {
	words := []struct{ why, one, many string }{
		{skipMissing, "1 names an item not in this model", "%d name items not in this model"},
		{setInDeal, "1 is set in a deal file", "%d are set in a deal file"},
		{setBySplit, "1 is split by its holdings' segment column", "%d are split by their holdings' segment column"},
		{skipMarked, "1 is marked as set in another file", "%d are marked as set in another file"},
		{skipOther, "1 names a block of another entity", "%d name blocks of other entities"},
		{skipNoEntity, "1 names a new block and no entity", "%d name new blocks and no entity"},
		{skipName, "1 gives a new entity or block a name that is not letters, digits, _ and -", "%d give a new entity or block a name that is not letters, digits, _ and -"},
	}
	total := 0
	var parts []string
	for _, w := range words {
		switch n := skipped[w.why]; {
		case n == 1:
			parts = append(parts, w.one)
		case n > 1:
			parts = append(parts, fmt.Sprintf(w.many, n))
		}
		total += skipped[w.why]
	}
	switch total {
	case 0:
		return ""
	case 1:
		return "1 row was skipped: " + strings.Join(parts, ", ") + "."
	}
	return fmt.Sprintf("%d rows were skipped: %s.", total, strings.Join(parts, ", "))
}

// ---- CSV ----------------------------------------------------------------

// mappingColumns are the CSV's columns; set_in names a read-only row's
// file (an import skips the rows that give one).
var mappingColumns = []string{"item", "kind", "entity", "block", "set_in"}

// readMappingCSV reads an import: the rows to apply, and those whose
// set_in names a file (skipped).
func (s *Server) readMappingCSV(path string) (changes, marked []mappingChange, err error) {
	raw, err := s.files().Read(path)
	if err != nil {
		return nil, nil, err
	}
	rd := yamlx.NewCSVReader(bytes.NewReader(raw))
	rd.FieldsPerRecord = -1
	header, err := rd.Read()
	if err != nil {
		return nil, nil, fmt.Errorf("%s: no header row: %w", filepath.Base(path), err)
	}
	col := map[string]int{}
	for i, h := range header {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	var lack []string
	for _, c := range mappingColumns[:4] {
		if _, ok := col[c]; !ok {
			lack = append(lack, c)
		}
	}
	if len(lack) > 0 {
		return nil, nil, fmt.Errorf("%s has no %s column: a mapping file's header names item, kind, entity and block", filepath.Base(path), joinWords(lack))
	}
	cell := func(rec []string, name string) string {
		i, ok := col[name]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	for {
		rec, err := rd.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		ch := mappingChange{Item: cell(rec, "item"), Kind: cell(rec, "kind"), Entity: cell(rec, "entity"), Block: cell(rec, "block")}
		if ch.Item == "" {
			continue
		}
		if cell(rec, "set_in") != "" {
			marked = append(marked, ch)
			continue
		}
		changes = append(changes, ch)
	}
	return changes, marked, nil
}

// getStructureMappingCSV is the mapping as CSV (mappingCSV), as a file.
func (s *Server) getStructureMappingCSV(w http.ResponseWriter, r *http.Request) {
	raw, err := s.mappingCSV()
	if err != nil {
		writeErr(w, err, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="structure_mapping.csv"`)
	w.Write(raw)
}

// mappingExportName is the file Export CSV writes.
const mappingExportName = "structure_mapping.csv"

// postStructureMappingExport is Export CSV (POST /api/structure/mapping/export
// {dir}): mappingCSV written to structure_mapping.csv in dir, a folder the
// page's folder browser picked (structure_mapping_2.csv and on when the
// name is taken, freePath). The server writes it, not the page: a desktop
// window does not download. Answers {path}, the file written.
func (s *Server) postStructureMappingExport(r *http.Request) (any, error) {
	var req struct {
		Dir string `json:"dir" path:"file"`
	}
	if err := readJSON(r, &req); err != nil {
		return nil, err
	}
	if req.Dir == "" || !filepath.IsAbs(req.Dir) {
		return nil, errors.New("choose a folder for the export")
	}
	if fi, err := s.files().Stat(req.Dir); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", req.Dir)
	}
	raw, err := s.mappingCSV()
	if err != nil {
		return nil, err
	}
	path := freePath(s.files(), filepath.Join(req.Dir, mappingExportName), nil)
	if err := s.files().Write(path, raw); err != nil {
		return nil, err
	}
	return map[string]string{"path": path}, nil
}

// mappingCSV is Export CSV's file: the rows as the engine has them; names,
// not labels; blank for none or General.
func (s *Server) mappingCSV() ([]byte, error) {
	view, _, err := s.structureView()
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	cw.Write(mappingColumns)
	for _, row := range view.Rows {
		block := row.Block
		if len(row.Blocks) > 0 {
			block = strings.Join(row.Blocks, ";")
		}
		setIn := ""
		if row.ReadOnly {
			setIn = row.SetIn
			if setIn == "" {
				setIn = "deal"
			}
		}
		cw.Write([]string{row.Item, row.Kind, row.Entity, block, setIn})
	}
	cw.Flush()
	return buf.Bytes(), nil
}

// followersDropped are a built block's lines without the new-sales lines
// whose product it also holds: they follow it (ST1a), listed nowhere.
func followersDropped(lines []projection.Line, blockLines []string) []string {
	out := []string{}
	for _, name := range blockLines {
		i := slices.IndexFunc(lines, func(l projection.Line) bool { return l.Name == name })
		if i >= 0 && lines[i].NewSalesOf != "" && slices.Contains(blockLines, lines[i].NewSalesOf) {
			continue
		}
		out = append(out, name)
	}
	return out
}
