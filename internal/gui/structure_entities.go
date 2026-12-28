package gui

// ST2b: Structure › Entities. The group, the legal entities and their
// blocks, on the structure documents GET /api/structure sends. POST
// /api/structure/entities translates one change the page makes (a field
// set, an entity or block added, renamed or removed) into the documents,
// writing nothing, like Mapping's POST /api/structure/mapping; it answers
// the edits a rename or removal makes (entityEdit), which the page keeps
// and sends with its save. POST /api/structure (postStructure) then keeps
// every other file naming them in step: the reporting setup's scope and
// per-member settings and every projection's entities: and blocks:
// (structureEditFiles), all written together or none.

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
)

// entityEdit is a rename or removal of an entity or a block: what the
// other files naming it follow on save.
type entityEdit struct {
	Kind   string `json:"kind"` // "entity" or "block" (Remove's own: editLine, editTreaty, editIFRS17Block)
	Name   string `json:"name"`
	To     string `json:"to,omitempty"` // a rename's new name
	Remove bool   `json:"remove,omitempty"`
}

// entitiesView is what the Entities page draws, read from the documents.
type entitiesView struct {
	Group    *structureGroup `json:"group"` // nil: no group
	Entities []entityRow     `json:"entities"`
	Blocks   []blockRow      `json:"blocks"`
	// Jurisdictions are the values the model's entities give, each once:
	// the Jurisdiction cell's suggestions.
	Jurisdictions []string `json:"jurisdictions"`
	Strategies    []string `json:"strategies"`
	// Taken are every entity's, block's and the group's names: a new or
	// renamed one takes none of them.
	Taken []string `json:"taken"`
}

type entityRow struct {
	Name         string `json:"name"`
	Label        string `json:"label"` // as the page shows it: the label, else the name
	OwnLabel     string `json:"own_label"`
	Jurisdiction string `json:"jurisdiction"`
	YearEnd      string `json:"year_end"`
	Currency     string `json:"currency"`
	// YearEndError is the loader's check of the year end in plain words,
	// "" when it is a real date (or blank).
	YearEndError string `json:"year_end_error,omitempty"`
}

type blockRow struct {
	Name       string `json:"name"`
	Entity     string `json:"entity"`
	Standalone bool   `json:"standalone"`
	Strategy   string `json:"strategy"`
	Products   int    `json:"products"`
	Portfolios int    `json:"portfolios"`
	// General is the entity's General block (D3): its name and entity are
	// not edited, and it is neither renamed nor removed.
	General bool `json:"general"`
	// ReadOnly is a deal's block, its Source the small line ("From
	// deal9.yaml · funds withheld").
	ReadOnly bool   `json:"read_only"`
	Source   string `json:"source,omitempty"`
}

// entitiesOf reads the page's view from the documents d and the rows the
// engine and the documents say (rows).
func (mm *mappingModel) entitiesOf(d docSet, rows []mappingRow, strategies []string) entitiesView {
	v := entitiesView{Entities: []entityRow{}, Blocks: []blockRow{}, Jurisdictions: []string{}, Strategies: slices.Clone(strategies), Taken: slices.Clone(mm.derived)}
	if v.Strategies == nil {
		v.Strategies = []string{}
	}
	if name := str(d["entities"]["group.name"]); name != "" {
		v.Group = &structureGroup{Name: name, Label: str(d["entities"]["group.label"])}
		v.Taken = append(v.Taken, v.Group.Name)
	}
	n := len(d.entityNames())
	for _, e := range d.list("entities") {
		r := entityRow{Name: str(e["name"]), OwnLabel: str(e["label"]), Jurisdiction: str(e["jurisdiction"]), YearEnd: str(e["year_end"]), Currency: str(e["currency"])}
		r.Label = r.OwnLabel
		if r.Label == "" {
			r.Label = r.Name
		}
		if !mm.entitiesFile && r.Name == projection.DefaultEntity && r.Label == r.Name {
			r.Label = "Company" // the built entity (ST2a's Mapping says the same)
		}
		if r.YearEnd != "" {
			if err := projection.YearEndError(r.YearEnd); err != nil {
				// The loader's message, its key in the page's words.
				r.YearEndError = strings.Replace(uiErr(err), "year_end ", "Year end ", 1)
			}
		}
		if r.Jurisdiction != "" && !slices.Contains(v.Jurisdictions, r.Jurisdiction) {
			v.Jurisdictions = append(v.Jurisdictions, r.Jurisdiction)
		}
		v.Entities = append(v.Entities, r)
		v.Taken = append(v.Taken, r.Name)
	}
	count := func(entity, block string, general bool) (products, portfolios int) {
		for _, r := range rows {
			in := r.Entity == entity && (r.Block == block || general && r.Block == "")
			if len(r.Blocks) > 0 {
				in = slices.Contains(r.Blocks, block)
			}
			if !in || r.Entity == "" && !r.ReadOnly {
				continue
			}
			if r.Kind == mapPortfolio {
				portfolios++
			} else {
				products++
			}
		}
		return
	}
	for _, b := range d.list("blocks") {
		r := blockRow{Name: str(b["name"]), Entity: d.entityOf(b), Standalone: str(b["fungibility"]) == projection.FungibilityStandalone, Strategy: str(b["strategy"])}
		r.General = r.Name == generalBlock(r.Entity, n)
		r.Products, r.Portfolios = count(r.Entity, r.Name, r.General)
		v.Blocks = append(v.Blocks, r)
		v.Taken = append(v.Taken, r.Name)
	}
	for _, b := range mm.dealBlocks {
		r := blockRow{Name: b.Name, Entity: b.Entity, Standalone: b.Fungibility == projection.FungibilityStandalone, Strategy: b.Strategy, ReadOnly: true}
		r.Source, _ = dealSource(b.LinesFrom)
		r.Products, r.Portfolios = count(b.Entity, b.Name, false)
		v.Blocks = append(v.Blocks, r)
	}
	return v
}

// entityChange is one change the page makes. Op: group (Name, Label: the
// group; a blank name, none), add_entity (Name), set_entity (Name, Field:
// label, jurisdiction, year_end or currency, Value; blank leaves the key
// out), rename_entity (Name, To), remove_entity (Name), add_block (Name,
// Entity), set_block (Name, Field: entity, standalone or strategy, Value),
// rename_block (Name, To), remove_block (Name).
type entityChange struct {
	Op     string `json:"op"`
	Name   string `json:"name"`
	To     string `json:"to"`
	Label  string `json:"label"`
	Entity string `json:"entity"`
	Field  string `json:"field"`
	Value  string `json:"value"`
}

// nameProblem is why a new or renamed entity, block or group name cannot
// be used, "" when it can (the loader's name rule, productName's; not
// taken).
func (v entitiesView) nameProblem(name, kind string) string {
	switch {
	case name == "":
		return "give the " + kind + " a name"
	case !productName.MatchString(name):
		return fmt.Sprintf("a %s name may use only letters, digits, _ and - (%s)", kind, name)
	case slices.Contains(v.Taken, name):
		return name + " is already the name of an entity, block or the group"
	}
	return ""
}

// applyEntity translates ch into d; the edits it makes for the other
// files.
func (mm *mappingModel) applyEntity(d docSet, ch entityChange, view entitiesView) ([]entityEdit, error) {
	ch.Name, ch.To = strings.TrimSpace(ch.Name), strings.TrimSpace(ch.To)
	n := len(d.entityNames())
	entity := d.named("entities", ch.Name)
	block := d.named("blocks", ch.Name)
	needEntity := func() error {
		if entity == nil {
			return fmt.Errorf("the model has no entity %s", ch.Name)
		}
		return nil
	}
	needBlock := func() error {
		if block == nil {
			if slices.Contains(mm.derived, ch.Name) {
				return fmt.Errorf("%s is set in its deal file", ch.Name)
			}
			return fmt.Errorf("the model has no block %s", ch.Name)
		}
		if str(block["name"]) == generalBlock(d.entityOf(block), n) && ch.Op != "set_block" {
			return errors.New("an entity's General block is neither renamed nor removed")
		}
		return nil
	}
	switch ch.Op {
	case "group":
		// The documents hold the group as its two keys (group.name,
		// group.label), as the document schema reads it.
		name, label := strings.TrimSpace(ch.Name), strings.TrimSpace(ch.Label)
		if name != "" && name != str(d["entities"]["group.name"]) {
			if why := view.nameProblem(name, "group"); why != "" {
				return nil, errors.New(why)
			}
			// A group's name is no segment's either (the loader's rule).
			if d.named("segments", name) != nil {
				return nil, errors.New(name + " is already the name of a pool of assets in this model")
			}
		}
		if name == "" {
			label = ""
		}
		for key, v := range map[string]string{"group.name": name, "group.label": label} {
			if v == "" {
				d["entities"][key] = nil
			} else {
				d["entities"][key] = v
			}
		}
	case "add_entity":
		if why := view.nameProblem(ch.Name, "entity"); why != "" {
			return nil, errors.New(why)
		}
		mm.addEntity(d, ch.Name, rowsByKey(mm.docRows(d)))
	case "set_entity":
		if err := needEntity(); err != nil {
			return nil, err
		}
		if !slices.Contains([]string{"label", "jurisdiction", "year_end", "currency"}, ch.Field) {
			return nil, fmt.Errorf("internal error: an entity has no %q", ch.Field)
		}
		if v := strings.TrimSpace(ch.Value); v != "" {
			entity[ch.Field] = v
		} else {
			delete(entity, ch.Field)
		}
	case "rename_entity":
		if err := needEntity(); err != nil {
			return nil, err
		}
		if why := view.nameProblem(ch.To, "entity"); why != "" {
			return nil, errors.New(why)
		}
		entity["name"] = ch.To
		if str(entity["label"]) == ch.Name {
			entity["label"] = ch.To
		}
		for _, kind := range []string{"blocks", "segments"} {
			for _, m := range d.list(kind) {
				if str(m["entity"]) == ch.Name {
					m["entity"] = ch.To
				}
			}
		}
		edits := []entityEdit{{Kind: "entity", Name: ch.Name, To: ch.To}}
		// Its General block is named after it: renamed with it, so it
		// stays its General block.
		if g := d.named("blocks", generalBlock(ch.Name, n)); n > 1 && g != nil && d.named("blocks", generalBlock(ch.To, n)) == nil {
			g["name"] = generalBlock(ch.To, n)
			edits = append(edits, entityEdit{Kind: "block", Name: generalBlock(ch.Name, n), To: generalBlock(ch.To, n)})
		}
		return edits, nil
	case "remove_entity":
		if err := needEntity(); err != nil {
			return nil, err
		}
		if n <= 1 {
			return nil, errors.New("a model keeps at least one entity")
		}
		edits := []entityEdit{{Kind: "entity", Name: ch.Name, Remove: true}}
		// Its blocks and segments go; their products and portfolios are
		// then in no entity (ST1a), or, when one entity is left, in that
		// one (a model of one entity holds everything: the save's plan
		// says so, structureMoves).
		for _, kind := range []string{"blocks", "segments"} {
			kept := []any{}
			for _, m := range d.list(kind) {
				if str(m["entity"]) == ch.Name {
					if kind == "blocks" {
						edits = append(edits, entityEdit{Kind: "block", Name: str(m["name"]), Remove: true})
					}
					continue
				}
				kept = append(kept, m)
			}
			d[kind][kind] = kept
		}
		kept := []any{}
		for _, m := range d.list("entities") {
			if str(m["name"]) != ch.Name {
				kept = append(kept, m)
			}
		}
		d["entities"]["entities"] = kept
		return edits, nil
	case "add_block":
		if why := view.nameProblem(ch.Name, "block"); why != "" {
			return nil, errors.New(why)
		}
		e := strings.TrimSpace(ch.Entity)
		if d.named("entities", e) == nil {
			return nil, fmt.Errorf("the model has no entity %s", e)
		}
		d.add("blocks", map[string]any{"name": ch.Name, "entity": e, "fungibility": projection.FungibilityPooled, "segment": "", "strategy": "", "lines": []any{}})
	case "set_block":
		if err := needBlock(); err != nil {
			return nil, err
		}
		v := strings.TrimSpace(ch.Value)
		switch ch.Field {
		case "entity":
			if str(block["name"]) == generalBlock(d.entityOf(block), n) {
				return nil, errors.New("an entity's General block stays in its entity")
			}
			if d.named("entities", v) == nil {
				return nil, fmt.Errorf("the model has no entity %s", v)
			}
			block["entity"] = v
			// A block's segment is in the same entity (the loader's rule):
			// it moves with the block, unless another block shares it, when
			// the block leaves the pool instead (the others keep it).
			if g := d.named("segments", str(block["segment"])); g != nil {
				shared := false
				for _, b := range d.list("blocks") {
					if str(b["name"]) != str(block["name"]) && str(b["segment"]) == str(block["segment"]) {
						shared = true
					}
				}
				if shared {
					block["segment"] = ""
				} else {
					g["entity"] = v
				}
			}
		case "standalone":
			block["fungibility"] = projection.FungibilityPooled
			if v == "true" {
				block["fungibility"] = projection.FungibilityStandalone
			}
		case "strategy":
			block["strategy"] = v
		default:
			return nil, fmt.Errorf("internal error: a block has no %q", ch.Field)
		}
	case "rename_block":
		if err := needBlock(); err != nil {
			return nil, err
		}
		if why := view.nameProblem(ch.To, "block"); why != "" {
			return nil, errors.New(why)
		}
		block["name"] = ch.To
		return []entityEdit{{Kind: "block", Name: ch.Name, To: ch.To}}, nil
	case "remove_block":
		if err := needBlock(); err != nil {
			return nil, err
		}
		// Its products and portfolios go to their entity's General block,
		// as Mapping moves them (apply).
		e := d.entityOf(block)
		base := rowsByKey(mm.docRows(d))
		for _, r := range mm.docRows(d) {
			if r.ReadOnly || r.Follows != "" || r.Entity != e || r.Block != ch.Name {
				continue
			}
			mm.apply(d, mappingChange{Item: r.Item, Kind: r.Kind, Entity: e, Block: ""}, base)
		}
		kept := []any{}
		for _, m := range d.list("blocks") {
			if str(m["name"]) != ch.Name {
				kept = append(kept, m)
			}
		}
		d["blocks"]["blocks"] = kept
		return []entityEdit{{Kind: "block", Name: ch.Name, Remove: true}}, nil
	default:
		return nil, fmt.Errorf("internal error: unknown change %q", ch.Op)
	}
	return nil, nil
}

func (s *Server) postStructureEntities(r *http.Request) (any, error) {
	req, err := decode[struct {
		Documents map[string]map[string]any `json:"documents"`
		Change    entityChange              `json:"change"`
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
	edits, err := mm.applyEntity(d, req.Change, mm.entitiesOf(d, mm.docRows(d), view.Strategies))
	if err != nil {
		return nil, err
	}
	out := view
	out.Documents = d
	mm.view(&out, d, mm.docRows(d))
	out.EntitiesView = mm.entitiesOf(d, out.Rows, view.Strategies)
	out.Changed = changedKinds(before, d)
	if edits == nil {
		edits = []entityEdit{}
	}
	out.Edits = edits
	return out, nil
}

// ---- the other files a save keeps in step ---------------------------------

// structurePlan is what a save with edits also writes, as the page's
// dialog says it: Also, one sentence ("This also updates 2 projections and
// the valuation settings."), "" when nothing beyond the structure files;
// Refused, why it cannot be saved as it is (nothing refuses it today: a
// projection left selecting nothing is said in Also, and still saves).
type structurePlan struct {
	Also        string   `json:"also"`
	Projections []string `json:"projections"`
	Setup       bool     `json:"setup"`
	Refused     []string `json:"refused"`
}

// renamed applies edits of kind to names, in order: a rename replaces the
// name, a removal drops it.
func renamed(names []string, edits []entityEdit, kind string) []string {
	out := slices.Clone(names)
	for _, e := range edits {
		if e.Kind != kind {
			continue
		}
		for i := 0; i < len(out); i++ {
			if out[i] != e.Name {
				continue
			}
			if e.Remove {
				out = slices.Delete(out, i, i+1)
				i--
			} else {
				out[i] = e.To
			}
		}
	}
	return out
}

// structureEditFiles are the files beyond the structure files a save with
// edits rewrites: the reporting setup (setup, "" for none) and every
// projection of the model, each through the document patcher, written
// nowhere.
func (s *Server) structureEditFiles(edits []entityEdit, setups []string) ([]yamlx.FileChange, structurePlan, error) {
	plan := structurePlan{Projections: []string{}, Refused: []string{}}
	var changes []yamlx.FileChange
	if len(edits) == 0 {
		return nil, plan, nil
	}
	var leftEmpty []string // a sentence for each projection left selecting nothing
	leftGroups, notFollowed := map[string]bool{}, map[string]bool{}
	for _, pr := range s.projections().Projections {
		emptied := ""
		text, err := s.changedDocText(docRun, pr.RunFile, func(v map[string]any) {
			had := strs(v["entities"])
			hadBlocks := strs(v["blocks"])
			entities, blocks := renamed(had, edits, "entity"), renamed(hadBlocks, edits, "block")
			if slices.Equal(had, entities) && slices.Equal(hadBlocks, blocks) {
				return
			}
			if len(had)+len(hadBlocks) > 0 && len(entities)+len(blocks) == 0 && len(strs(v["lines"])) == 0 {
				// An empty selection runs every product, so the names stay:
				// the projection selects nothing (a run of it says so and
				// projects nothing) until it is given something else.
				emptied = fmt.Sprintf("Projection %s runs only %s, so it will run nothing until it is given another entity, block or product.", pr.Name, joinWords(append(had, hadBlocks...)))
				return
			}
			if len(had) > 0 || v["entities"] != nil {
				v["entities"] = anys(entities)
			}
			if len(hadBlocks) > 0 || v["blocks"] != nil {
				v["blocks"] = anys(blocks)
			}
		})
		if err != nil {
			continue // a projection that does not load names nothing here
		}
		if emptied != "" {
			leftEmpty = append(leftEmpty, emptied)
			continue
		}
		if before, err := s.files().Read(pr.RunFile); err == nil && string(before) != string(text) {
			plan.Projections = append(plan.Projections, pr.Name)
			changes = append(changes, yamlx.FileChange{Path: pr.RunFile, Data: text})
		}
	}
	for _, setup := range setups {
		if !s.files().Exists(setup) {
			continue
		}
		raw, err := s.files().Read(setup)
		if err != nil {
			return nil, plan, err
		}
		text, changed, err := setupText(raw, edits)
		if err != nil {
			return nil, plan, fmt.Errorf("the valuation settings could not be kept in step: %w", err)
		}
		var named struct {
			USStat any `yaml:"us_stat"`
		}
		if yamlx.Unmarshal(raw, &named) == nil {
			usStat, readable := usStatBlock(named.USStat)
			if !readable && slices.ContainsFunc(edits, func(e entityEdit) bool { return e.Kind == "block" }) {
				notFollowed[filepath.Base(setup)] = true
			}
			_, left := vm20GroupsRenamed(usStat, edits)
			for _, b := range left {
				leftGroups[b] = true
			}
			leftEmpty = append(leftEmpty, namesakeGone(usStat, edits)...)
			leftEmpty = append(leftEmpty, namedAsRenamed(usStat, edits)...)
		}
		if changed {
			plan.Setup = true
			changes = append(changes, yamlx.FileChange{Path: setup, Data: text})
		}
	}
	surplus, dropped, err := s.surplusEdits(edits, setups)
	if err != nil {
		return nil, plan, err
	}
	changes = append(changes, surplus...)
	var parts []string
	switch len(plan.Projections) {
	case 0:
	case 1:
		parts = append(parts, "1 projection")
	default:
		parts = append(parts, fmt.Sprintf("%d projections", len(plan.Projections)))
	}
	if plan.Setup {
		parts = append(parts, "the valuation settings")
	}
	if len(surplus) > 0 {
		parts = append(parts, "the initial surplus in the financial statements")
	}
	if len(parts) > 0 {
		plan.Also = "This also updates " + joinWords(parts) + "."
	}
	if len(dropped) > 0 {
		plan.Also += fmt.Sprintf(" The initial surplus given for %s is removed.", joinWords(dropped))
	}
	for _, b := range slices.Sorted(maps.Keys(leftGroups)) {
		leftEmpty = append(leftEmpty, fmt.Sprintf(textLeavesGroups, b))
	}
	if files := slices.Sorted(maps.Keys(notFollowed)); len(files) > 0 {
		leftEmpty = append(leftEmpty, fmt.Sprintf(textNotFollowed, joinWords(files)))
	}
	if len(leftEmpty) > 0 {
		plan.Also = strings.TrimSpace(plan.Also + " " + strings.Join(leftEmpty, " "))
	}
	return changes, plan, nil
}

// Edit kinds setupText follows beside an entity's and a block's: a
// product (a per-line setting's member and its IFRS 17 facts), a
// reinsurance treaty (its IFRS 17 facts) and a block's IFRS 17 facts
// alone (a block Remove leaves holding none of the model's products).
const (
	editLine        = "line"
	editTreaty      = "treaty"
	editIFRS17Block = "ifrs17 block"
)

// adequacyKey is asset adequacy's key, under us_stat: and in a close's
// entry: its choices and its files, each by entity.
const adequacyKey = "asset_adequacy"

// textLeavesGroups is said of a block removed that VM-20's lists name.
const textLeavesGroups = "Block %s leaves the VM-20 groups, certifications and amounts that name it."

// textNotFollowed is said of valuation files whose US statutory choices are
// written in a form the program does not read.
const textNotFollowed = "The US statutory choices in %s cannot be read, so the names in them stay as they are."

// textNamesakeGone is said when the first of two exclusion test groups of
// one name goes with its last block: what is given for the name is its
// (repairNote), and goes, though a group of that name stays.
const textNamesakeGone = "Exclusion test group “%[1]s” goes with %[2]s. The other group named “%[1]s” stays, without what was given for the one removed: %[3]s."

// The words for what the elections mark a group as.
var electionWords = map[string]string{
	"set_certified":   "certified for the stochastic exclusion test",
	"det_certified":   "certified for the deterministic exclusion test",
	"non_material_sg": "secondary guarantee marked not material",
}

// namesakeGone are textNamesakeGone's lines, none where nothing is given
// for the name.
func namesakeGone(usStat map[string]any, edits []entityEdit) []string {
	vm20, _ := usStat["vm20"].(map[string]any)
	elections, _ := vm20["elections"].(map[string]any)
	removed := map[string]string{} // a first group left with no block → the blocks that go
	seen, stays := map[string]bool{}, map[string]bool{}
	var order []string
	for _, x := range asList(vm20["exclusion_groups"]) {
		g, _ := x.(map[string]any)
		name := strings.TrimSpace(fmt.Sprint(g["name"]))
		before := asStrings(g["blocks"])
		after := renamed(before, edits, "block")
		switch {
		case !seen[name] && len(before) > 0 && len(after) == 0:
			removed[name] = "block " + joinWords(before)
			if len(before) > 1 {
				removed[name] = "blocks " + joinWords(before)
			}
			order = append(order, name)
		case len(after) > 0:
			stays[name] = true
		}
		seen[name] = true
	}
	var out []string
	for _, name := range order {
		if !stays[name] {
			continue
		}
		var given []string
		for _, key := range reporting.GroupElections {
			if slices.Contains(asStrings(elections[key]), name) {
				given = append(given, electionWords[key])
			}
		}
		for _, x := range asList(vm20["amounts"]) {
			a, _ := x.(map[string]any)
			if strings.TrimSpace(fmt.Sprint(a["group"])) != name {
				continue
			}
			for _, f := range []struct{ key, label string }{{"additional_amount", textAdditional}, {"pimr", textPIMR}} {
				if v := a[f.key]; v != nil {
					given = append(given, f.label+" "+amountAsTyped(v))
				}
			}
		}
		if len(given) > 0 {
			out = append(out, fmt.Sprintf(textNamesakeGone, name, removed[name], strings.Join(given, ", ")))
		}
	}
	return out
}

// amountAsTyped is a file's number as typed, never in powers of ten.
func amountAsTyped(v any) string {
	if f, err := yamlx.ParseFinite(fmt.Sprint(v)); err == nil {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// textNamedAsOwn is said of an exclusion test group of the file that a
// renamed block's own group (<block>/<category>) would share a name with:
// the close would stop on it (compile.ownGroupNameTaken).
const textNamedAsOwn = "Exclusion test group “%s” is named as block %s's own groups are. Give the group another name, or the valuation may not close."

// namedAsRenamed are textNamedAsOwn's lines for the blocks renamed that no
// group of the file lists.
func namedAsRenamed(usStat map[string]any, edits []entityEdit) []string {
	vm20, _ := usStat["vm20"].(map[string]any)
	var out []string
	for _, e := range edits {
		if e.Kind != "block" || e.Remove {
			continue
		}
		groups := asList(vm20["exclusion_groups"])
		if slices.ContainsFunc(groups, func(x any) bool {
			g, _ := x.(map[string]any)
			return slices.Contains(renamed(asStrings(g["blocks"]), edits, "block"), e.To)
		}) {
			continue // in a group: it has none of its own
		}
		for _, x := range groups {
			g, _ := x.(map[string]any)
			name := strings.TrimSpace(fmt.Sprint(g["name"]))
			if strings.HasPrefix(yamlx.IDFileName(name), yamlx.IDFileName(e.To+"/")) {
				out = append(out, fmt.Sprintf(textNamedAsOwn, name, e.To))
			}
		}
	}
	return out
}

// usStatBlock is a valuation file's us_stat: value as its block of keys,
// and whether it, and its vm20:, are written as one (or not given).
func usStatBlock(v any) (map[string]any, bool) {
	block, ok := v.(map[string]any)
	if !ok {
		return nil, v == nil
	}
	_, ok = block["vm20"].(map[string]any)
	return block, ok || block["vm20"] == nil
}

// vm20GroupsRenamed are the lists of a valuation file's us_stat: block that
// name blocks, by path, as the block edits leave them (only those changed;
// nil: nothing left): the stochastic reserve sets and exclusion test
// groups, by their blocks, and the elections and amounts for a group no one
// named, "<block>/<category>". left are the blocks removed that they named.
// A set or group left with no block goes, with what names it.
func vm20GroupsRenamed(usStat map[string]any, edits []entityEdit) (lists map[string]any, left []string) {
	lists = map[string]any{}
	vm20, _ := usStat["vm20"].(map[string]any)
	const at = "us_stat.vm20."
	drop := func(before, after []string, edits []entityEdit) {
		if len(after) < len(before) {
			for _, e := range edits {
				if e.Kind == "block" && e.Remove && !slices.Contains(left, e.Name) && slices.Contains(before, e.Name) {
					left = append(left, e.Name)
				}
			}
		}
	}
	own, gone := map[string]bool{}, map[string]bool{} // the exclusion test groups the file names; those left with no block
	for _, key := range []string{"subgroups", "exclusion_groups"} {
		var kept []any
		changed := false
		for _, x := range asList(vm20[key]) {
			g, _ := x.(map[string]any)
			name := strings.TrimSpace(fmt.Sprint(g["name"]))
			before := asStrings(g["blocks"])
			after := renamed(before, edits, "block")
			// Of two groups of one name (a file its page is to put right) what
			// names it is the first's (repairNote).
			names := key == "exclusion_groups" && !own[name]
			if key == "exclusion_groups" {
				own[name] = true
			}
			if slices.Equal(before, after) {
				kept = append(kept, x)
				continue
			}
			changed = true
			drop(before, after, edits)
			if len(after) == 0 {
				gone[name] = gone[name] || names
				continue
			}
			next := maps.Clone(g)
			next["blocks"] = after
			kept = append(kept, next)
		}
		if changed {
			lists[at+key] = nilIfEmpty(kept)
		}
	}
	// group is a group's name after the edits, "" when it is gone.
	group := func(name string) string {
		block, category, ok := strings.Cut(name, "/")
		switch {
		case gone[name]:
			return ""
		case own[name] || !ok:
			return name
		}
		after := renamed([]string{block}, edits, "block")
		if len(after) == 0 {
			drop([]string{block}, after, edits)
			return ""
		}
		return after[0] + "/" + category
	}
	elections, _ := vm20["elections"].(map[string]any)
	for _, key := range reporting.GroupElections {
		before := asStrings(elections[key])
		var after []string
		for _, name := range before {
			if name = group(name); name != "" {
				after = append(after, name)
			}
		}
		if !slices.Equal(before, after) {
			lists[at+"elections."+key] = nilIfEmpty(after)
		}
	}
	var amounts []any
	changed := false
	for _, x := range asList(vm20["amounts"]) {
		a, _ := x.(map[string]any)
		before := strings.TrimSpace(fmt.Sprint(a["group"]))
		after := group(before)
		if after != before {
			changed = true
			if after == "" {
				continue
			}
			a = maps.Clone(a)
			a["group"] = after
		}
		amounts = append(amounts, a)
	}
	if changed {
		lists[at+"amounts"] = nilIfEmpty(amounts)
	}
	return lists, left
}

// setupText is a valuation file's text (raw) with the edits made, changed
// false when they change nothing in it. Only what the file itself writes
// is changed (a key it inherits through extends is left). Its entity list
// (entities:) is rewritten in place; a per-member setting's renamed member
// (its entities:, blocks: or lines: map, under settings: or a close's
// at_close: entry), an asset adequacy entity's (asset_adequacy:, under
// us_stat: or a close's entry) and an IFRS 17 fact's (ifrs17: lines:,
// treaties: or blocks:) is renamed on its own line, a removed one deleted
// (and in the VM-20 lists naming blocks: vm20GroupsRenamed), the comments
// around them kept. A close's per-line setting left with no member is
// written with an empty map, so that close still gives every product
// blank rather than taking an earlier entry's values.
func setupText(raw []byte, edits []entityEdit) ([]byte, bool, error) {
	// A file of Windows line endings keeps them, on the lines written too.
	if n := bytes.Count(raw, []byte("\r\n")); n > 0 && n == bytes.Count(raw, []byte("\n")) {
		text, changed, err := setupText(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), edits)
		if err != nil || !changed {
			return raw, false, err
		}
		return bytes.ReplaceAll(text, []byte("\n"), []byte("\r\n")), true, nil
	}
	// A setting that is not a member map is read loosely, as any.
	var loose struct {
		Entities []any                     `yaml:"entities"`
		Settings map[string]any            `yaml:"settings"`
		AtClose  map[string]map[string]any `yaml:"at_close"`
		IFRS17   map[string]any            `yaml:"ifrs17"`
		USStat   any                       `yaml:"us_stat"`
	}
	if err := yamlx.Unmarshal(raw, &loose); err != nil {
		return nil, false, err
	}
	var entities []any
	if len(loose.Entities) > 0 {
		var names []string
		for _, x := range loose.Entities {
			names = append(names, fmt.Sprint(x))
		}
		if after := renamed(names, edits, "entity"); !slices.Equal(names, after) {
			entities = anys(after)
		}
	}
	var moves []yamlx.Move
	patch := map[string]any{} // patchSetupText's: a removed member nil
	set := func(path []string, v any) {
		m := patch
		for _, p := range path[:len(path)-1] {
			next, ok := m[p].(map[string]any)
			if !ok {
				next = map[string]any{}
				m[p] = next
			}
			m = next
		}
		m[path[len(path)-1]] = v
	}
	// The maps holding settings: the standing ones, then each close's.
	holders := map[string]map[string]any{"settings": loose.Settings}
	for date, entry := range loose.AtClose {
		holders["at_close."+date] = entry
	}
	// A map of named members: its path, the map, the kinds of edit its
	// names follow; for a close's per-line setting also the setting's path
	// and map (emptied, it is written with an empty map).
	type place struct {
		base    []string
		members map[string]any
		kinds   []string
		close   []string
		setting map[string]any
	}
	var places []place
	for _, at := range slices.Sorted(maps.Keys(holders)) {
		for key, value := range holders[at] {
			member, ok := value.(map[string]any)
			if !ok {
				continue
			}
			for group, kind := range map[string]string{"entities": "entity", "blocks": "block", "lines": editLine} {
				members, ok := member[group].(map[string]any)
				if !ok {
					continue
				}
				p := place{base: append(strings.Split(at, "."), key, group), members: members, kinds: []string{kind}}
				if group == "lines" && at != "settings" {
					p.close, p.setting = append(strings.Split(at, "."), key), member
				}
				places = append(places, p)
			}
		}
	}
	for group, kinds := range map[string][]string{"lines": {editLine}, "treaties": {editTreaty}, "blocks": {"block", editIFRS17Block}} {
		if members, ok := loose.IFRS17[group].(map[string]any); ok {
			places = append(places, place{base: []string{"ifrs17", group}, members: members, kinds: kinds})
		}
	}
	usStat, _ := usStatBlock(loose.USStat) // one that is no block keeps its names (structureEditFiles says so)
	// Asset adequacy's choices and each close's files for it, by entity.
	if members, ok := usStat[adequacyKey].(map[string]any); ok {
		places = append(places, place{base: []string{"us_stat", adequacyKey}, members: members, kinds: []string{"entity"}})
	}
	for date, entry := range loose.AtClose {
		if members, ok := entry[adequacyKey].(map[string]any); ok {
			places = append(places, place{base: []string{"at_close", date, adequacyKey}, members: members, kinds: []string{"entity"}})
		}
	}
	groups, _ := vm20GroupsRenamed(usStat, edits)
	for path, v := range groups {
		set(strings.Split(path, "."), v)
	}
	memberMaps := map[string]map[string]any{} // a member map's path → the map
	for _, p := range places {
		memberMaps[strings.Join(p.base, ".")] = p.members
		gone := 0
		for name := range p.members {
			final := []string{name}
			for _, kind := range p.kinds {
				final = renamed(final, edits, kind)
			}
			path := append(slices.Clone(p.base), name)
			switch {
			case len(final) == 0:
				set(path, nil)
				gone++
			case final[0] != name:
				moves = append(moves, yamlx.Move{From: strings.Join(path, "."), To: strings.Join(append(slices.Clone(p.base), final[0]), ".")})
			}
		}
		if p.close != nil && gone > 0 && gone == len(p.members) && len(p.setting) == 1 {
			set(p.close, wholeValue{map[string]any{"lines": map[string]any{}}})
		}
	}
	if entities == nil && len(moves) == 0 && len(patch) == 0 {
		return raw, false, nil
	}
	text := raw
	if len(moves) > 0 {
		slices.SortFunc(moves, func(a, b yamlx.Move) int { return strings.Compare(a.From, b.From) })
		next, _, err := yamlx.RewriteMoves(text, moves)
		if err != nil {
			// A member's new name the map already has (a swap): written
			// as removals, then additions, one of which may take a name removed.
			for _, m := range moves {
				set(strings.Split(m.From, "."), nil)
			}
			for _, m := range moves {
				parts := strings.Split(m.From, ".")
				members := memberMaps[strings.Join(parts[:len(parts)-1], ".")]
				set(strings.Split(m.To, "."), members[parts[len(parts)-1]])
			}
		} else {
			text = next
		}
	}
	if len(patch) > 0 {
		next, err := patchSetupText(text, patch)
		if err != nil {
			return nil, false, err
		}
		text = next
	}
	if entities != nil {
		next, err := yamlx.ExpandFlowParents(text, []string{"entities"})
		if err != nil {
			return nil, false, err
		}
		p, err := yamlx.NewPatch(next)
		if err != nil {
			return nil, false, err
		}
		if err := p.Set("entities", func(string) string { return " " + flow(entities) }, nil); err != nil {
			return nil, false, err
		}
		text = p.Bytes()
	}
	return text, true, nil
}
