package projection

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// Structure objects (VB01_1d): which lines and asset portfolios belong to
// which block and entity. Three optional files, named by the projection's
// structure: block (entities, blocks, segments); a model that names none
// gets one entity, one pooled block of every line and one segment of every
// portfolio, built here and never shown. Nothing reads the objects yet;
// this file loads, defaults and checks them in themselves (VB01_2c checks
// them against in-force, holdings and deal files).

// Names of the objects built when a model does not declare them.
const (
	DefaultEntity  = "company"
	DefaultBlock   = "general"
	DefaultSegment = "general"
	// UnassignedBlock and UnassignedSegment hold, in a model of two or more
	// entities, the lines and portfolios no declared block or segment holds
	// (ST1a): they are in no entity. They project; valuations leave them
	// out.
	UnassignedBlock   = "unassigned"
	UnassignedSegment = "unassigned"
)

// Fungibility of a block: whether its assets are its own (standalone: a
// trust, a funds-withheld account) or pooled with the rest of the company's.
const (
	FungibilityStandalone = "standalone"
	FungibilityPooled     = "pooled"
)

// LinesFrom values: where a block's lines were assigned. VB01_2c adds the
// derived sources.
const (
	LinesSetHere = "set here"
	LinesDefault = "default"
	// LinesNotCeded is the default block's source once structure is derived
	// (VB01_2c); a deal's block says "from <file> · trust account".
	LinesNotCeded = "default: not ceded to any deal"
	// LinesUnassigned is the source of the unassigned block's lines: in
	// none of a model's two or more entities (ST1a).
	LinesUnassigned = "not in an entity"
)

// defaultYearEnd is an entity's fiscal year end when it gives none.
const defaultYearEnd = "12-31"

// Entity is a legal entity: a fiscal calendar and a currency label.
type Entity struct {
	Name     string
	Label    string // free text for the GUI; the name when none is given
	YearEnd  string // MM-DD, the fiscal year end; default 12-31
	Currency string // a label only (no FX); "" for none
	// Jurisdiction is a label only (ST1a): it changes no calculation; ""
	// for none. Left out of the JSON when blank, so a structure key over a
	// model that gives none is as before.
	Jurisdiction string `json:",omitempty"`
	// YearEndGiven is true when the entities file states year_end (a
	// reporting rule set reading the fiscal year needs it; the default
	// serves every other use).
	YearEndGiven bool
}

// Block is a set of lines whose assets are managed together (pooled) or on
// their own (standalone).
type Block struct {
	// Derived identifies a block synthesized from a deal, rather than an owned structure entry.
	Derived     bool `yaml:"-"`
	Name        string
	Entity      string
	Fungibility string // FungibilityStandalone or FungibilityPooled
	Segment     string // the segment holding the block's assets, "" for none
	Strategy    string // an asset_strategies name, "" for none
	Lines       []string
	// LinesFrom is LinesSetHere for a block that lists its lines, the
	// source of a derived assignment (VB01_2c), LinesDefault for a built
	// block; "" for a declared block that lists none.
	LinesFrom string
}

// Segment is a set of asset portfolios (whole, or the holdings a where
// selects) belonging to one entity.
type Segment struct {
	Name       string
	Entity     string
	Portfolios []string
	// Where limits the segment to holdings whose reserved column equals
	// the value (checked against the holdings in VB01_2c).
	Where map[string]string
	// OpeningCash is the cash held in the segment's account at the
	// valuation date: read only for a segment of a standalone block.
	OpeningCash float64
	// Default is true for the segment built when the model leaves some
	// portfolio in none (VB01_2c's derivation moves a deal's portfolio out).
	Default bool
	// Derived identifies a segment synthesized from a deal; explicit adopted segments remain owned.
	Derived bool `yaml:"-"`
}

// Group is the one group every entity of the model consolidates into
// (ST1a): the engine's consolidation level, given a name. A model has at
// most one; entities are flat (no entity owns another).
type Group struct {
	Name  string
	Label string // free text for the GUI; the name when none is given
}

// Structure is a model's entities, blocks and segments. Declared is false
// when the projection names none of the three files (everything is a
// default).
type Structure struct {
	// Group is the entities file's group, nil when it names none (left out
	// of the JSON then, so a structure key is as before).
	Group    *Group `json:",omitempty"`
	Entities []Entity
	Blocks   []Block
	Segments []Segment
	Declared bool
	// Files are the structure files read (entities, blocks, segments, in
	// that order; absolute when the projection's path is), for a reporting
	// period's snapshot (VB01_6a).
	Files []string
}

// BlockOf is the block a line is in, nil for a line in none.
func (st *Structure) BlockOf(line string) *Block {
	for i := range st.Blocks {
		if slices.Contains(st.Blocks[i].Lines, line) {
			return &st.Blocks[i]
		}
	}
	return nil
}

// SegmentOf are the segments a portfolio is in: more than one when where
// splits it, none for a portfolio in no segment.
func (st *Structure) SegmentOf(portfolio string) []*Segment {
	var out []*Segment
	for i := range st.Segments {
		if slices.Contains(st.Segments[i].Portfolios, portfolio) {
			out = append(out, &st.Segments[i])
		}
	}
	return out
}

// InNoEntity reports whether the block is in none of the model's entities:
// the unassigned block of a model of two or more entities (ST1a).
func (b *Block) InNoEntity() bool { return b != nil && b.Entity == "" }

// EntityOf is the entity a block is in, nil when it names none.
func (st *Structure) EntityOf(b *Block) *Entity {
	if b == nil {
		return nil
	}
	for i := range st.Entities {
		if st.Entities[i].Name == b.Entity {
			return &st.Entities[i]
		}
	}
	return nil
}

// YearEndError is the check of an entity's year_end, the loader's own
// (the Entities page shows its message, ST2b): nil when ye is a real month
// and day as MM-DD.
func YearEndError(ye string) error {
	// 2001 is not a leap year: 02-29 is refused.
	if _, err := time.Parse("2006-01-02", "2001-"+ye); err != nil {
		return fmt.Errorf("year_end %q must be a real month and day as MM-DD (02-29 is not allowed)", ye)
	}
	return nil
}

// The three files' keys.
type entitiesDoc struct {
	// Group is optional: the group every entity consolidates into.
	Group *struct {
		Name  *string `yaml:"name"`
		Label *string `yaml:"label"` // optional; default the name
	} `yaml:"group"`
	Entities []struct {
		Name         *string `yaml:"name"`
		Label        *string `yaml:"label"`        // optional; default the name
		YearEnd      *string `yaml:"year_end"`     // optional; MM-DD, default 12-31
		Currency     *string `yaml:"currency"`     // optional; a label only
		Jurisdiction *string `yaml:"jurisdiction"` // optional; a label only
	} `yaml:"entities"`
}

type segmentsDoc struct {
	Segments []struct {
		Name        *string           `yaml:"name"`
		Entity      *string           `yaml:"entity"`
		Portfolios  []string          `yaml:"portfolios"`
		Where       map[string]string `yaml:"where"`                                       // optional
		OpeningCash *float64          `yaml:"opening_cash" blank:"0" blankclass:"feature"` // optional; default 0
	} `yaml:"segments"`
}

type blocksDoc struct {
	Blocks []struct {
		Name        *string  `yaml:"name"`
		Entity      *string  `yaml:"entity"`
		Fungibility *string  `yaml:"fungibility"`
		Segment     *string  `yaml:"segment"`
		Strategy    *string  `yaml:"strategy"`
		Lines       []string `yaml:"lines"`
	} `yaml:"blocks"`
}

// EntitiesFileShape, BlocksFileShape and SegmentsFileShape are zero values
// of the structs the files decode into, for the GUI's document schemas.
func EntitiesFileShape() any { return entitiesDoc{} }
func BlocksFileShape() any   { return blocksDoc{} }
func SegmentsFileShape() any { return segmentsDoc{} }

// structureBlock is the projection's structure: block.
type structureBlock struct {
	Entities *string `yaml:"entities"`
	Blocks   *string `yaml:"blocks"`
	Segments *string `yaml:"segments"`
}

// uniqueName is name, or name with _default added until no declared object
// of the kind uses it.
func uniqueName(name string, used map[string]bool) string {
	for used[name] {
		name += "_default"
	}
	return name
}

// loadStructure reads the structure: block's files, defaults what they
// leave out and checks it all, collecting every error. s.Lines,
// s.Portfolios and s.Strategies are loaded already.
func (s *Settings) loadStructure(sb *structureBlock, dir string) []error {
	var errs []error
	st := &Structure{Declared: sb != nil && (sb.Entities != nil || sb.Blocks != nil || sb.Segments != nil)}
	s.Structure = st

	// load reads one of the three files (nil: not named) into v.
	load := func(key string, p *string, v any) bool {
		if p == nil {
			return false
		}
		where := "structure." + key
		path, err := pathKey(dir, "structure", key, *p)
		if err != nil {
			errs = append(errs, err)
			return false
		}
		if _, err := yamlx.LoadWith(path, yamlx.Options{}, v); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", where, err))
			return false
		}
		st.Files = append(st.Files, path)
		return true
	}
	var sbk structureBlock
	if sb != nil {
		sbk = *sb
	}
	var ed entitiesDoc
	var bd blocksDoc
	var sd segmentsDoc
	hasE, hasB, hasS := load("entities", sbk.Entities, &ed), load("blocks", sbk.Blocks, &bd), load("segments", sbk.Segments, &sd)

	// Entities.
	seen := map[string]bool{}
	if hasE {
		if len(ed.Entities) == 0 {
			errs = append(errs, fmt.Errorf("structure.entities: %w", yamlx.Missing("entities", "at least one entity")))
		}
		for i, e := range ed.Entities {
			where := fmt.Sprintf("structure.entities[%d]", i)
			if e.Name == nil {
				errs = append(errs, yamlx.Missing(where+".name"))
				continue
			}
			name, err := checkName(where, "entity", *e.Name, seen, func(string) string { return "" })
			if err != nil {
				errs = append(errs, err)
			}
			ent := Entity{Name: name, Label: name, YearEnd: defaultYearEnd}
			if e.Label != nil && strings.TrimSpace(*e.Label) != "" {
				ent.Label = strings.TrimSpace(*e.Label)
			}
			if e.YearEnd != nil {
				ye := strings.TrimSpace(*e.YearEnd)
				if err := YearEndError(ye); err != nil {
					errs = append(errs, fmt.Errorf("%s (%s): %w", where, name, err))
				} else {
					ent.YearEnd, ent.YearEndGiven = ye, true
				}
			}
			if e.Currency != nil {
				ent.Currency = strings.TrimSpace(*e.Currency)
			}
			if e.Jurisdiction != nil {
				j := strings.TrimSpace(*e.Jurisdiction)
				if utf8.RuneCountInString(j) > reinsurance.MaxLabel {
					errs = append(errs, fmt.Errorf("%s (%s): jurisdiction %q is longer than %d characters", where, name, j, reinsurance.MaxLabel))
				}
				ent.Jurisdiction = j
			}
			st.Entities = append(st.Entities, ent)
		}
	} else {
		st.Entities = []Entity{{Name: DefaultEntity, Label: DefaultEntity, YearEnd: defaultYearEnd}}
	}
	// The group: optional, the consolidation of every entity.
	if hasE && ed.Group != nil {
		where := "structure.entities.group"
		if ed.Group.Name == nil {
			errs = append(errs, yamlx.Missing(where+".name"))
		} else {
			name, err := checkName(where, "group", *ed.Group.Name, map[string]bool{}, func(string) string { return "" })
			if err != nil {
				errs = append(errs, err)
			}
			st.Group = &Group{Name: name, Label: name}
			if ed.Group.Label != nil && strings.TrimSpace(*ed.Group.Label) != "" {
				st.Group.Label = strings.TrimSpace(*ed.Group.Label)
			}
		}
	}
	entityNames := map[string]bool{}
	for _, e := range st.Entities {
		entityNames[e.Name] = true
	}
	// entityOf reads an object's entity: the one named, or the sole entity.
	entityOf := func(where, kind string, given *string) string {
		if given == nil || strings.TrimSpace(*given) == "" {
			if len(st.Entities) == 1 {
				return st.Entities[0].Name
			}
			errs = append(errs, fmt.Errorf("%s: say which entity the %s is in (entity), the model has %d", where, kind, len(st.Entities)))
			return ""
		}
		n := strings.TrimSpace(*given)
		if !entityNames[n] {
			errs = append(errs, fmt.Errorf("%s: entity %q is not one of the entities (%s)", where, n, strings.Join(names(st.Entities, func(e Entity) string { return e.Name }), ", ")))
		}
		return n
	}

	// Segments.
	portfolioNames := map[string]bool{}
	for _, p := range s.Portfolios {
		portfolioNames[p.Name] = true
	}
	segSeen := map[string]bool{}
	usedCash := map[string]bool{} // segments that gave opening_cash
	for i, g := range sd.Segments {
		where := fmt.Sprintf("structure.segments[%d]", i)
		if g.Name == nil {
			errs = append(errs, yamlx.Missing(where+".name"))
			continue
		}
		name, err := checkName(where, "segment", *g.Name, segSeen, func(string) string { return "" })
		if err != nil {
			errs = append(errs, err)
		}
		seg := Segment{Name: name, Entity: entityOf(where+" ("+name+")", "segment", g.Entity), Where: g.Where}
		if len(g.Portfolios) == 0 {
			errs = append(errs, fmt.Errorf("%s (%s): portfolios is empty (name the asset_portfolios it holds)", where, name))
		}
		for _, p := range g.Portfolios {
			p = strings.TrimSpace(p)
			if !portfolioNames[p] {
				errs = append(errs, fmt.Errorf("%s (%s): portfolio %q is not one of the model's asset_portfolios", where, name, p))
			}
			seg.Portfolios = append(seg.Portfolios, p)
		}
		for k, v := range g.Where {
			if strings.TrimSpace(k) == "" || strings.TrimSpace(v) == "" {
				errs = append(errs, fmt.Errorf("%s (%s): where needs a column and a value, such as {segment: tr07}", where, name))
				break
			}
		}
		if g.OpeningCash != nil {
			seg.OpeningCash = *g.OpeningCash
			usedCash[name] = true
		}
		st.Segments = append(st.Segments, seg)
	}
	// A portfolio in two segments only when each has a where.
	for _, p := range s.Portfolios {
		var in []Segment
		for _, g := range st.Segments {
			if slices.Contains(g.Portfolios, p.Name) {
				in = append(in, g)
			}
		}
		if len(in) < 2 {
			continue
		}
		var bare []string
		for _, g := range in {
			if len(g.Where) == 0 {
				bare = append(bare, g.Name)
			}
		}
		if len(bare) > 0 {
			errs = append(errs, fmt.Errorf("portfolio %s is in segments %s: a portfolio is in two segments only when each has a where (%s has none)",
				p.Name, joinAnd(names(in, func(g Segment) string { return g.Name })), joinAnd(bare)))
		}
	}
	// groupNotIn checks the group's name is not one of used's declared
	// names (kind is "an entity", "a block" or "a segment"), then marks it
	// used, so no built object of the kind takes it.
	groupNotIn := func(kind string, used map[string]bool) {
		if st.Group == nil {
			return
		}
		if used[st.Group.Name] {
			errs = append(errs, fmt.Errorf("structure.entities.group: group name %q is also the name of %s: a group's name is not an entity's, block's or segment's", st.Group.Name, kind))
		}
		used[st.Group.Name] = true
	}
	groupNotIn("an entity", seen)
	groupNotIn("a segment", segSeen)
	// The default segment: every portfolio not in a declared segment.
	var spare []string
	for _, p := range s.Portfolios {
		if !slices.ContainsFunc(st.Segments, func(g Segment) bool { return slices.Contains(g.Portfolios, p.Name) }) {
			spare = append(spare, p.Name)
		}
	}
	defSegment := ""
	if !hasS || len(spare) > 0 {
		switch {
		case len(st.Entities) == 1:
			defSegment = uniqueName(DefaultSegment, segSeen)
			st.Segments = append(st.Segments, Segment{Name: defSegment, Entity: st.Entities[0].Name, Portfolios: spare, Default: true})
		case len(spare) == 0:
		case len(st.Entities) >= 2:
			// Two or more entities: the portfolios are in no entity, and
			// never stop a run (ST1a, the UI02 rule).
			defSegment = uniqueName(UnassignedSegment, segSeen)
			st.Segments = append(st.Segments, Segment{Name: defSegment, Portfolios: spare, Default: true})
		default:
			// An entities file listing none (already an error).
			errs = append(errs, fmt.Errorf("%d entities but no segments for %s: say which entity each portfolio is in", len(st.Entities), joinAnd(spare)))
		}
	}

	// Blocks.
	blockSeen := map[string]bool{}
	lineNames := map[string]bool{}
	for _, l := range s.Lines {
		lineNames[l.Name] = true
	}
	strategyNames := map[string]bool{}
	for _, t := range s.Strategies {
		strategyNames[t.Name] = true
	}
	for i, b := range bd.Blocks {
		where := fmt.Sprintf("structure.blocks[%d]", i)
		if b.Name == nil {
			errs = append(errs, yamlx.Missing(where+".name"))
			continue
		}
		name, err := checkName(where, "block", *b.Name, blockSeen, func(string) string { return "" })
		if err != nil {
			errs = append(errs, err)
		}
		w := where + " (" + name + ")"
		blk := Block{Name: name, Entity: entityOf(w, "block", b.Entity)}
		switch {
		case b.Fungibility == nil:
			errs = append(errs, yamlx.Missing(where+".fungibility", "standalone or pooled"))
		default:
			f, err := yamlx.Choice(w+": fungibility", *b.Fungibility, FungibilityStandalone, FungibilityPooled)
			if err != nil {
				errs = append(errs, err)
			}
			blk.Fungibility = f
		}
		if b.Segment != nil && strings.TrimSpace(*b.Segment) != "" {
			blk.Segment = strings.TrimSpace(*b.Segment)
			g := segmentNamed(st.Segments, blk.Segment)
			switch {
			case g == nil:
				errs = append(errs, fmt.Errorf("%s: segment %q is not one of the segments", w, blk.Segment))
			case blk.Entity != "" && g.Entity != blk.Entity:
				errs = append(errs, fmt.Errorf("%s: segment %s is in entity %s but the block is in entity %s: a block's segment is in the same entity", w, g.Name, g.Entity, blk.Entity))
			}
			if usedCash[blk.Segment] && blk.Fungibility == FungibilityPooled {
				errs = append(errs, fmt.Errorf("%s: segment %s gives opening_cash, which only a standalone block reads (a pooled block's cash comes from its liabilities)", w, blk.Segment))
			}
		}
		if b.Strategy != nil && strings.TrimSpace(*b.Strategy) != "" {
			blk.Strategy = strings.TrimSpace(*b.Strategy)
			if !strategyNames[blk.Strategy] {
				errs = append(errs, fmt.Errorf("%s: strategy %q is not one of the model's asset_strategies", w, blk.Strategy))
			}
		}
		for _, l := range b.Lines {
			l = strings.TrimSpace(l)
			if !lineNames[l] {
				errs = append(errs, fmt.Errorf("%s: line %q is not one of the model's lines_of_business", w, l))
			}
			blk.Lines = append(blk.Lines, l)
		}
		if len(blk.Lines) > 0 {
			blk.LinesFrom = LinesSetHere
		}
		st.Blocks = append(st.Blocks, blk)
	}
	// A line is in exactly one block.
	for _, l := range s.Lines {
		var in []string
		for _, b := range st.Blocks {
			if slices.Contains(b.Lines, l.Name) {
				in = append(in, b.Name)
			}
		}
		if len(in) > 1 {
			errs = append(errs, fmt.Errorf("line %s is in blocks %s: a line is in exactly one block", l.Name, joinAnd(in)))
		}
	}
	// New sales follow their product (ST1a): a linked new-sales line no
	// declared block lists is in its product's block. One whose product is
	// in no declared block is a loose line, as any other.
	for _, l := range s.Lines {
		if l.NewSalesOf == "" || st.BlockOf(l.Name) != nil {
			continue
		}
		if b := st.BlockOf(l.NewSalesOf); b != nil {
			b.Lines = append(b.Lines, l.Name)
		}
	}
	groupNotIn("a block", blockSeen)
	// The default block: every line not in a declared block.
	var loose []string
	for _, l := range s.Lines {
		if !slices.ContainsFunc(st.Blocks, func(b Block) bool { return slices.Contains(b.Lines, l.Name) }) {
			loose = append(loose, l.Name)
		}
	}
	if !hasB || len(loose) > 0 {
		switch {
		case len(st.Entities) == 1:
			st.Blocks = append(st.Blocks, Block{Name: uniqueName(DefaultBlock, blockSeen), Entity: st.Entities[0].Name, Fungibility: FungibilityPooled,
				Segment: defSegment, Lines: loose, LinesFrom: LinesDefault})
		case len(loose) == 0:
		case len(st.Entities) >= 2:
			// Two or more entities: the lines are in no entity, pooled with
			// the unassigned portfolios when there are any, and never stop
			// a run (ST1a, the UI02 rule).
			st.Blocks = append(st.Blocks, Block{Name: uniqueName(UnassignedBlock, blockSeen), Fungibility: FungibilityPooled,
				Segment: defSegment, Lines: loose, LinesFrom: LinesUnassigned})
		default:
			// An entities file listing none (already an error).
			errs = append(errs, fmt.Errorf("%d entities but no blocks for %s: say which entity each line is in", len(st.Entities), joinAnd(loose)))
		}
	}
	return errs
}

func segmentNamed(list []Segment, name string) *Segment {
	for i := range list {
		if list[i].Name == name {
			return &list[i]
		}
	}
	return nil
}

func names[T any](list []T, f func(T) string) []string {
	out := make([]string, len(list))
	for i, x := range list {
		out[i] = f(x)
	}
	return out
}

// joinAnd is "a", "a and b", "a, b and c".
func joinAnd(list []string) string {
	switch len(list) {
	case 0:
		return ""
	case 1:
		return list[0]
	}
	return strings.Join(list[:len(list)-1], ", ") + " and " + list[len(list)-1]
}

// CheckStructureFile loads one structure file on its own (kind is
// "entities", "blocks" or "segments"), strictly: its keys and types, and
// its extends chain. The checks of names, entities and references need the
// model and are LoadSettings'.
func CheckStructureFile(kind, path string) error {
	var v any
	switch kind {
	case "entities":
		v = &entitiesDoc{}
	case "blocks":
		v = &blocksDoc{}
	case "segments":
		v = &segmentsDoc{}
	default:
		return fmt.Errorf("%q is not a structure file", kind)
	}
	_, err := yamlx.LoadWith(path, yamlx.Options{}, v)
	return err
}
