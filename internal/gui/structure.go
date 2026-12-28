package gui

// VB02_1c: the one editing surface for structure. Assignments, sources and
// checks come from the runner; this service does not project any cash flows.

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

type structureEntity struct {
	Name         string   `json:"name"`
	Label        string   `json:"label"`
	YearEnd      string   `json:"year_end"`
	Currency     string   `json:"currency"`
	Jurisdiction string   `json:"jurisdiction"`
	Bases        []string `json:"bases"`
}

// structureGroup is the group every entity consolidates into (ST1a): where
// a page names the consolidation, it uses the label.
type structureGroup struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

func (s *Server) structureRoutes() {
	s.mux.HandleFunc("GET /api/structure", handle(s.getStructure))
	s.mux.HandleFunc("POST /api/structure", handle(s.postStructure))
	s.mux.HandleFunc("POST /api/structure/check", handle(s.getStructure))
	s.mux.HandleFunc("GET /api/structure/product", handle(s.structureProduct))
	s.mux.HandleFunc("GET /api/structure/block", handle(s.structureBlock))
	s.mux.HandleFunc("POST /api/structure/mapping", handle(s.postStructureMapping))
	s.mux.HandleFunc("POST /api/structure/entities", handle(s.postStructureEntities))
	s.mux.HandleFunc("GET /api/structure/mapping.csv", s.getStructureMappingCSV)
	s.mux.HandleFunc("POST /api/structure/mapping/export", handle(s.postStructureMappingExport))
}

type structureBlock struct {
	Name        string   `json:"name"`
	Entity      string   `json:"entity"`
	Fungibility string   `json:"fungibility"`
	Segment     string   `json:"segment"`
	Strategy    string   `json:"strategy"`
	Lines       []string `json:"lines"`
	Source      string   `json:"source"`
	Editable    bool     `json:"editable"`
}
type structureFinding struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}
type structureResponse struct {
	Readback             string                    `json:"readback"`
	Group                *structureGroup           `json:"group"` // nil when the model names none
	Entities             []structureEntity         `json:"entities"`
	Blocks               []structureBlock          `json:"blocks"`
	Segments             []map[string]any          `json:"segments"`
	Findings             []structureFinding        `json:"findings"`
	StopNote             string                    `json:"stop_note,omitempty"` // the one note: what stops a run, "" when nothing
	UnassignedLines      []string                  `json:"unassigned_lines"`
	UnassignedPortfolios []string                  `json:"unassigned_portfolios"`
	Strategies           []string                  `json:"strategies"`
	Files                map[string]string         `json:"files"`
	Documents            map[string]map[string]any `json:"documents"`
	// Mapping (ST2a): a row per product and portfolio, the choices its
	// dropdowns offer; after POST /api/structure/mapping, the kinds of
	// document it changed and the import's one note.
	Rows    []mappingRow   `json:"rows"`
	Choices mappingChoices `json:"choices"`
	Changed []string       `json:"changed"`
	Note    string         `json:"note,omitempty"`
	// Entities (ST2b): the page's view of the documents, and after POST
	// /api/structure/entities the renames and removals the change made.
	EntitiesView entitiesView `json:"entities_view"`
	Edits        []entityEdit `json:"edits"`
	// Plan is a save's dry run (ST2b): the other files it rewrites.
	Plan *structurePlan `json:"plan,omitempty"`
	// setups are the model's valuation files, in the model's order (none
	// without valuations): a rename reaches each.
	setups []string
}

func structureEditable(b projection.Block) bool { return !b.Derived }

func (s *Server) inspectStructure() (*projection.Settings, *runner.StructureInspection, error) {
	set, _, err := s.parsed.settings(s.modelPath())
	if err != nil {
		view, err := projection.InspectSettings(s.modelPath())
		if view.Structure == nil {
			return nil, nil, err
		}
		return view, &runner.StructureInspection{Structure: view.Structure}, err
	}
	var portfolios []string
	for _, p := range set.Portfolios {
		portfolios = append(portfolios, p.Name)
	}
	v, err := runner.InspectStructure(runner.Options{Projection: s.modelPath(), Nonforfeiture: "none", Financials: "none", Portfolios: strings.Join(portfolios, ",")})
	if v.Structure == nil {
		// A structure-only transaction can leave the projection's bytes unchanged.
		// Its settings cache does not track the owned structure files. When full
		// inspection cannot load them, read the current partial loader truth rather
		// than reviving cached entities whose owned rows may have been deleted.
		fresh, freshErr := projection.InspectSettings(s.modelPath())
		if fresh.Structure == nil {
			return fresh, v, errors.Join(err, freshErr)
		}
		set = *fresh
		v.Structure = fresh.Structure
		err = errors.Join(err, freshErr)
	}
	return &set, v, err
}

// getStructure is the structure as the engine reads it, with or without a
// reporting: key (ST2a: Structure is always shown).
func (s *Server) getStructure(r *http.Request) (any, error) {
	out, _, err := s.structureView()
	if err != nil {
		return nil, err
	}
	return out, nil
}

// structureView is getStructure's answer and the model the Mapping rows
// are read against (structure_mapping.go).
func (s *Server) structureView() (structureResponse, *mappingModel, error) {
	set, inspected, loadErr := s.inspectStructure()
	return s.structureViewOf(set, inspected, loadErr)
}

// structureViewOf is structureView on an inspection already made.
func (s *Server) structureViewOf(set *projection.Settings, inspected *runner.StructureInspection, loadErr error) (structureResponse, *mappingModel, error) {
	if inspected == nil || inspected.Structure == nil {
		return structureResponse{}, nil, loadErr
	}
	st := inspected.Structure
	out := structureResponse{Entities: []structureEntity{}, Blocks: []structureBlock{}, Segments: []map[string]any{}, Findings: []structureFinding{}, UnassignedLines: []string{}, UnassignedPortfolios: []string{}, Strategies: []string{}, Files: map[string]string{}, Documents: map[string]map[string]any{}}
	for _, f := range inspected.Findings {
		out.Findings = append(out.Findings, structureFinding{f.Level, f.Text})
	}
	if loadErr != nil {
		out.Findings = append(out.Findings, structureFinding{"warn", uiErr(loadErr)})
	}
	for _, e := range st.Entities {
		out.Entities = append(out.Entities, structureEntity{e.Name, e.Label, e.YearEnd, e.Currency, e.Jurisdiction, []string{}})
	}
	if g := st.Group; g != nil {
		out.Group = &structureGroup{g.Name, g.Label}
	}
	// Each entity's bases: those of every valuation that covers it, each
	// valuation read by its name (VP3c: no page reads only the first).
	var valuations []projection.Valuation
	if set != nil {
		valuations = set.Reporting
	}
	for _, v := range valuations {
		setup, err := valuationSetup(set, v.Name)
		if err != nil {
			continue
		}
		plans, err := s.reportingPlans(setup)
		if err != nil {
			out.Findings = append(out.Findings, structureFinding{"warn", uiErr(err)})
			continue
		}
		for _, p := range plans {
			members, err := compile.EffectiveScope(setup, p, st, set.Lines)
			if err != nil {
				out.Findings = append(out.Findings, structureFinding{"warn", uiErr(err)})
				continue
			}
			label := p.Label
			if label == "" {
				label = p.Regime
			}
			for i := range out.Entities {
				if slices.Contains(members.Entities, out.Entities[i].Name) && !slices.Contains(out.Entities[i].Bases, label) {
					out.Entities[i].Bases = append(out.Entities[i].Bases, label)
				}
			}
		}
	}
	for _, b := range st.Blocks {
		source := b.LinesFrom
		if source == "" {
			source = projection.LinesSetHere
		}
		out.Blocks = append(out.Blocks, structureBlock{b.Name, b.Entity, b.Fungibility, b.Segment, b.Strategy, b.Lines, source, structureEditable(b)})
		if b.LinesFrom == projection.LinesDefault || b.LinesFrom == projection.LinesNotCeded || b.LinesFrom == projection.LinesUnassigned {
			out.UnassignedLines = append(out.UnassignedLines, b.Lines...)
		}
	}
	for _, l := range set.Lines {
		if st.BlockOf(l.Name) == nil {
			out.UnassignedLines = append(out.UnassignedLines, l.Name)
		}
	}
	for _, g := range st.Segments {
		out.Segments = append(out.Segments, map[string]any{"name": g.Name, "entity": g.Entity, "portfolios": g.Portfolios, "where": g.Where, "opening_cash": g.OpeningCash, "editable": !g.Derived, "source": func() string {
			if g.Derived {
				for _, b := range st.Blocks {
					if b.Derived && b.Segment == g.Name {
						return b.LinesFrom
					}
				}
				return "from deal"
			}
			if len(g.Where) > 0 {
				return "from the holdings column segment"
			}
			if g.Default {
				return "default"
			}
			return "set here"
		}()})
	}
	for _, p := range set.Portfolios {
		gs := st.SegmentOf(p.Name)
		if len(gs) == 0 || len(gs) == 1 && gs[0].Default {
			out.UnassignedPortfolios = append(out.UnassignedPortfolios, p.Name)
		}
	}
	for _, a := range set.Strategies {
		out.Strategies = append(out.Strategies, a.Name)
	}
	proj, err := s.loadDoc(docProjection, s.modelPath(), "")
	if err != nil {
		return structureResponse{}, nil, err
	}
	for _, kind := range []docKind{docEntities, docBlocks, docSegments} {
		key := string(kind)
		p, _ := proj.Values["structure."+key].(string)
		if p != "" {
			p = resolve(filepath.Dir(s.modelPath()), p)
		} else {
			p = filepath.Join(filepath.Dir(s.modelPath()), key+".yaml")
		}
		out.Files[key] = p
		if s.files().Exists(p) {
			d, err := s.loadDoc(kind, p, "")
			if err != nil {
				return structureResponse{}, nil, err
			}
			out.Documents[key] = d.Values
		} else {
			out.Documents[key] = map[string]any{key: []any{}}
		}
	}
	// A default becomes explicit only when the user edits its file. Derived
	// deal blocks stay absent from editable documents and retain their source.
	if !s.files().Exists(out.Files["entities"]) {
		es := []any{}
		for _, e := range st.Entities {
			es = append(es, map[string]any{"name": e.Name, "label": e.Label, "year_end": e.YearEnd, "currency": e.Currency})
		}
		out.Documents["entities"]["entities"] = es
	}
	if !s.files().Exists(out.Files["blocks"]) {
		bs := []any{}
		for _, b := range st.Blocks {
			// The block in no entity (ST1a) is built, never a file's row: saving
			// it would name no entity.
			// A new-sales line its product's block holds follows it (ST1a): it
			// is listed nowhere, so saving keeps it following (ST2a).
			if structureEditable(b) && !b.InNoEntity() {
				bs = append(bs, map[string]any{"name": b.Name, "entity": b.Entity, "fungibility": b.Fungibility, "segment": b.Segment, "strategy": b.Strategy, "lines": followersDropped(set.Lines, b.Lines)})
			}
		}
		out.Documents["blocks"]["blocks"] = bs
	}
	if !s.files().Exists(out.Files["segments"]) {
		gs := []any{}
		for _, g := range st.Segments {
			if !g.Default && !g.Derived {
				gs = append(gs, map[string]any{"name": g.Name, "entity": g.Entity, "portfolios": g.Portfolios, "where": g.Where, "opening_cash": g.OpeningCash})
			}
		}
		if len(gs) == 0 {
			for _, g := range st.Segments {
				if g.Derived || g.Entity == "" { // the segment in no entity (ST1a) is built
					continue
				}
				gs = append(gs, map[string]any{"name": g.Name, "entity": g.Entity, "portfolios": g.Portfolios})
			}
		}
		out.Documents["segments"]["segments"] = gs
	}
	out.StopNote = structureStopNote(out.Findings, loadErr != nil)
	mm := newMappingModel(set, st, &out, s.files().Exists(out.Files["entities"]))
	mm.view(&out, out.Documents, mm.engineRows(st, out.Documents))
	out.EntitiesView = mm.entitiesOf(cloneDocs(out.Documents), out.Rows, out.Strategies)
	out.Edits = []entityEdit{}
	if set != nil {
		for _, v := range set.Reporting {
			out.setups = append(out.setups, v.File)
		}
	}
	return out, mm, nil
}

func (s *Server) postStructure(r *http.Request) (any, error) {
	release, err := s.holdJob("The structure save")
	if err != nil {
		return nil, err
	}
	defer release()
	modelPath := s.modelPath()
	req, err := decode[struct {
		Documents map[string]map[string]any `json:"documents"`
		// Edits are the Entities page's renames and removals (ST2b): every
		// other file naming them is kept in step. Dry answers the plan
		// (the files beyond the structure files it rewrites), writing
		// nothing.
		Edits []entityEdit `json:"edits"`
		Dry   bool         `json:"dry"`
	}](r)
	if err != nil {
		return nil, err
	}
	view, mm, err := s.structureView()
	if err != nil {
		return nil, err
	}
	// Reject attempts to overwrite a deal-derived block through the API as
	// well as through its read-only controls.
	if values := req.Documents["blocks"]; values != nil {
		for _, b := range view.Blocks {
			if b.Editable {
				continue
			}
			if rows, ok := values["blocks"].([]any); ok {
				for _, row := range rows {
					m, _ := row.(map[string]any)
					if m["name"] == b.Name {
						unchanged := false
						if previous, ok := view.Documents["blocks"]["blocks"].([]any); ok {
							for _, old := range previous {
								n, _ := old.(map[string]any)
								if n["name"] == b.Name && reflect.DeepEqual(m, n) {
									unchanged = true
								}
							}
						}
						if !unchanged {
							return nil, errors.New(b.Name + " is derived: edit its deal file")
						}
					}
				}
			}
		}
	}
	// Synthesized deal segments are never editable documents, including when
	// an API client submits a row under their name. Declared segments adopted by
	// a deal remain owned entries and may be edited or removed here.
	if values := req.Documents["segments"]; values != nil {
		rows, _ := values["segments"].([]any)
		for _, segment := range view.Segments {
			if segment["editable"] != false {
				continue
			}
			for _, row := range rows {
				m, _ := row.(map[string]any)
				if m["name"] == segment["name"] {
					return nil, errors.New(fmt.Sprint(segment["name"]) + " is derived: edit its deal file")
				}
			}
		}
	}
	// Complete affected owned references before rendering any destination. A
	// deleted entity releases its owned blocks and segments; a deleted segment
	// clears the owned block's segment assignment. Lines and portfolios then
	// become unassigned/default through the engine's normal inspection.
	documents := req.Documents
	if documents == nil {
		documents = map[string]map[string]any{}
	}
	rows := func(kind string) []any {
		if values, ok := documents[kind]; ok {
			list, _ := values[kind].([]any)
			return list
		}
		list, _ := view.Documents[kind][kind].([]any)
		return list
	}
	removed := func(kind string) map[string]bool {
		names := map[string]bool{}
		for _, row := range rows(kind) {
			if m, ok := row.(map[string]any); ok {
				name, _ := m["name"].(string)
				names[name] = true
			}
		}
		out := map[string]bool{}
		previous, _ := view.Documents[kind][kind].([]any)
		for _, row := range previous {
			if m, ok := row.(map[string]any); ok {
				name, _ := m["name"].(string)
				if !names[name] {
					out[name] = true
				}
			}
		}
		return out
	}
	ensure := func(kind string) {
		if _, ok := documents[kind]; ok {
			return
		}
		// Copy the API values before coordination; view is the immutable ownership
		// snapshot used above and may be needed for unchanged derived rows.
		values := map[string]any{}
		for key, value := range view.Documents[kind] {
			values[key] = value
		}
		list := []any{}
		for _, row := range rows(kind) {
			m, _ := row.(map[string]any)
			copy := map[string]any{}
			for key, value := range m {
				copy[key] = value
			}
			list = append(list, copy)
		}
		values[kind] = list
		documents[kind] = values
	}
	removedEntities := removed("entities")
	for _, kind := range []string{"blocks", "segments"} {
		kept := []any{}
		changed := false
		for _, row := range rows(kind) {
			m, _ := row.(map[string]any)
			entity, _ := m["entity"].(string)
			if removedEntities[entity] || entity == "" && len(view.Entities) == 1 && removedEntities[view.Entities[0].Name] && len(rows("entities")) == 0 {
				changed = true
				continue
			}
			kept = append(kept, row)
		}
		if changed {
			ensure(kind)
			documents[kind][kind] = kept
		}
	}
	removedSegments := removed("segments")
	for _, row := range rows("blocks") {
		m, _ := row.(map[string]any)
		segment, _ := m["segment"].(string)
		if removedSegments[segment] {
			ensure("blocks")
			for _, owned := range rows("blocks") {
				b, _ := owned.(map[string]any)
				if b["name"] == m["name"] {
					b["segment"] = ""
				}
			}
		}
	}
	// Nothing moves that was not moved. A blocks or segments file the
	// model does not have yet is drawn from the engine's defaults (every
	// product in the one entity's General block, every portfolio in its
	// pool). Once the model has two entities those defaults are gone, so
	// they are written with the save (a blocks file naming the default
	// pool with it).
	if len(rows("entities")) >= 2 {
		for _, kind := range []string{"blocks", "segments"} {
			if _, sent := documents[kind]; !sent && !s.files().Exists(view.Files[kind]) && len(rows(kind)) > 0 {
				ensure(kind)
			}
		}
	}
	var changes []yamlx.FileChange
	for _, kind := range []docKind{docEntities, docBlocks, docSegments} {
		key := string(kind)
		values, ok := documents[key]
		if !ok {
			continue
		}
		path := view.Files[key]
		raw, err := s.structureText(kind, path, values)
		if err != nil {
			return nil, err
		}
		changes = append(changes, yamlx.FileChange{Path: path, Data: raw})
	}
	// The other files naming a renamed or removed entity or block (ST2b),
	// checked with the rest before anything is written.
	others, plan, err := s.structureEditFiles(req.Edits, view.setups)
	if err != nil {
		return nil, err
	}
	// Removing an entity that leaves one: its products and portfolios
	// are then in the one left, and the dialog says so before saving.
	if moves := structureMoves(view, removedEntities, rows("entities")); moves != "" {
		plan.Also = strings.TrimSpace(plan.Also + " " + moves)
	}
	if req.Dry {
		after := cloneDocs(view.Documents)
		maps.Copy(after, cloneKinds(documents))
		if why := s.signedCloseWarning(modelPath, mm.movedFrom(cloneDocs(view.Documents), after, req.Edits)); why != "" {
			plan.Also = strings.TrimSpace(plan.Also + " " + why)
		}
		out := view
		out.Plan = &plan
		return out, nil
	}
	if len(plan.Refused) > 0 {
		return nil, conflict(errors.New(strings.Join(plan.Refused, "; ")))
	}
	if len(changes) > 0 {
		before, err := s.files().Read(modelPath)
		if err != nil {
			return nil, err
		}
		structure, _ := parsedDoc(before)["structure"].(map[string]any)
		if structure == nil {
			structure = map[string]any{}
		}
		for key := range documents {
			if path, ok := view.Files[key]; ok {
				structure[key] = relTo(filepath.Dir(modelPath), path)
			}
		}
		// Structure owns only these references. The general projection schema
		// intentionally omits reporting; its whole-document fallback must never
		// decide which unrelated model keys this transaction keeps.
		patch, err := yamlx.NewPatch(before)
		if err != nil {
			return nil, err
		}
		if err := patch.Set("structure", func(string) string { return " " + flow(structure) }, nil); err != nil {
			return nil, err
		}
		raw, err := yamlx.PatchSourceValues(before, patch.Bytes())
		if err != nil {
			return nil, err
		}
		changes = append(changes, yamlx.FileChange{Path: modelPath, Data: raw})
		for _, c := range others {
			if !slices.ContainsFunc(changes, func(x yamlx.FileChange) bool { return x.Path == c.Path }) {
				changes = append(changes, c)
			}
		}
		if err := yamlx.WriteFileSet(s.files(), changes); err != nil {
			return nil, err
		}
	}

	return s.getStructure(r)
}

// structureText is a structure file's text with values, the text it has
// kept but for what they change.
func (s *Server) structureText(kind docKind, path string, values map[string]any) ([]byte, error) {
	raw, _, err := s.emitDoc(docReq{Kind: kind, Path: path, Values: values})
	if err != nil || !s.files().Exists(path) {
		return raw, err
	}
	before, err := s.files().Read(path)
	if err != nil {
		return nil, err
	}
	if raw, err = yamlx.PatchNamedSequence(before, raw, string(kind)); err != nil {
		return nil, err
	}
	if kind == docEntities {
		// The group (ST1a) is the entities file's other key.
		return patchGroup(raw, str(values["group.name"]), str(values["group.label"]))
	}
	return raw, nil
}

// structureProduct is the "Belongs to" row of a product page (?line=) and
// of a portfolio's page (?portfolio=), ST3a: the entity and block it is in,
// and where the row leads. Always answered, whether or not the model has a
// reporting: key.
func (s *Server) structureProduct(r *http.Request) (any, error) {
	set, v, err := s.inspectStructure()
	if v == nil || v.Structure == nil {
		return nil, err
	}
	st := v.Structure
	line, portfolio := r.URL.Query().Get("line"), r.URL.Query().Get("portfolio")
	small := "Set on Structure › Mapping"
	var blocks []*projection.Block
	if portfolio != "" {
		for _, g := range st.SegmentOf(portfolio) {
			for i := range st.Blocks {
				if st.Blocks[i].Segment == g.Name && !slices.Contains(blocks, &st.Blocks[i]) {
					blocks = append(blocks, &st.Blocks[i])
				}
			}
		}
	} else if b := st.BlockOf(line); b != nil {
		blocks = append(blocks, b)
	}
	blocks = slices.DeleteFunc(blocks, (*projection.Block).InNoEntity)
	if len(blocks) == 0 {
		return map[string]string{"text": "In no entity", "href": "#/structure/mapping", "small": small}, nil
	}
	view, _, _ := s.structureViewOf(set, v, err)
	label := func(b *projection.Block) string {
		for _, e := range view.EntitiesView.Entities {
			if e.Name == b.Entity {
				return e.Label
			}
		}
		return b.Entity
	}
	name := func(b *projection.Block) string {
		if isGeneralBlock(b, len(st.Entities)) {
			return "General"
		}
		return b.Name
	}
	if len(blocks) > 1 {
		// A portfolio split by a holdings column is in several blocks: the
		// view of none of them is its own.
		var names []string
		for _, b := range blocks {
			names = append(names, name(b))
		}
		return map[string]string{"text": label(blocks[0]) + " · " + strings.Join(names, ", "), "href": "#/structure/mapping", "small": small}, nil
	}
	b := blocks[0]
	kind := "pooled"
	if b.Fungibility == projection.FungibilityStandalone {
		kind = "standalone"
	}
	text := fmt.Sprintf("%s · %s (%s)", label(b), name(b), kind)
	// A new-sales line that follows its product (listed in no block).
	for _, row := range view.Rows {
		if row.Item == line && row.Kind == mapNewSales && row.Follows != "" {
			text = fmt.Sprintf("%s · %s, following %s", label(b), name(b), row.Follows)
		}
	}
	if line != "" && s.lineReadsPool(line) {
		small += " · crediting off " + b.Segment + "'s earned rate"
	}
	return map[string]string{"text": text, "href": "#/structure/block/" + pathEsc(b.Name), "small": small}, nil
}

// structurePoolCache keeps which lines credit off their pool's earned
// rate, read from one model load, while the files it read are unchanged:
// the product page asks on every visit, and a full model load is slow.
var structurePoolCache struct {
	sync.Mutex
	key   string
	reads map[string]bool
}

// lineReadsPool is whether line credits off its segment's earned rate
// (runner.Model.ReadsPool), false when the model does not load.
func (s *Server) lineReadsPool(line string) bool {
	options := runner.Options{Projection: s.modelPath(), Nonforfeiture: "none", Financials: "none"}
	if run, err := loadRunFileOrDefault(s.prefs.RunFile); err == nil {
		options = run.Options(s.prefs.RunFile)
		options.Projection = s.modelPath()
		options.Store = ""
	}
	files := []string{s.modelPath(), s.prefs.RunFile, options.Financials}
	if set, _, err := s.parsed.settings(s.modelPath()); err == nil {
		for _, l := range set.Lines {
			files = append(files, l.Assumptions)
		}
	}
	var key strings.Builder
	for _, f := range files {
		key.WriteString(f)
		if fi, err := s.files().Stat(f); err == nil {
			fmt.Fprintf(&key, "@%d/%d", fi.ModTime().UnixNano(), fi.Size())
		}
		key.WriteString(";")
	}
	c := &structurePoolCache
	c.Lock()
	defer c.Unlock()
	if c.reads == nil || c.key != key.String() {
		c.key, c.reads = key.String(), map[string]bool{}
		if model, err := runner.LoadModel(options); err == nil {
			if set, _, err := s.parsed.settings(s.modelPath()); err == nil {
				for _, l := range set.Lines {
					c.reads[l.Name], _ = model.ReadsPool(runner.LineRun{Line: l.Name})
				}
			}
		}
	}
	return c.reads[line]
}

// holdingBlocks follows the exact segment selection used by partition
// checks, and returns the block names rather than inferring ownership in JS.
func holdingBlocks(st *projection.Structure, portfolio, segment string) []string {
	var out []string
	if st == nil {
		return out
	}
	for _, g := range st.Segments {
		if !slices.Contains(g.Portfolios, portfolio) {
			continue
		}
		if len(g.Where) > 0 && (g.Where["segment"] == "" || g.Where["segment"] != segment) {
			continue
		}
		for _, b := range st.Blocks {
			if b.Segment == g.Name {
				out = append(out, b.Name)
			}
		}
	}
	return out
}

// patchGroup writes the entities file's group: (raw, the file's text after
// its entities were patched): name and label in place, the key left out
// when there is no name.
func patchGroup(raw []byte, name, label string) ([]byte, error) {
	var own struct {
		Group map[string]any `yaml:"group"`
	}
	if err := yamlx.Unmarshal(raw, &own); err != nil {
		return nil, err
	}
	if str(own.Group["name"]) == name && str(own.Group["label"]) == label {
		return raw, nil
	}
	patch, err := yamlx.NewPatch(raw)
	if err != nil {
		return nil, err
	}
	if name == "" {
		err = patch.Delete("group")
	} else {
		err = patch.Set("group", func(ind string) string {
			text := "\n" + ind + "  name: " + yamlString(name)
			if label != "" {
				text += "\n" + ind + "  label: " + yamlString(label)
			}
			return text
		}, []string{"format_version"})
	}
	if err != nil {
		return nil, err
	}
	return patch.Bytes(), nil
}

// structureMoves is the sentence on a save that removes entities and
// leaves one: what was in a removed entity is in the one left afterwards
// (a model of one entity holds everything, so its valuations take them);
// "" for any other save.
func structureMoves(view structureResponse, removed map[string]bool, left []any) string {
	if len(removed) == 0 || len(left) != 1 {
		return ""
	}
	m, _ := left[0].(map[string]any)
	stays := str(m["label"])
	if stays == "" {
		stays = str(m["name"])
	}
	var items []string
	for _, r := range view.Rows {
		if removed[r.Entity] {
			items = append(items, r.Item)
		}
	}
	switch len(items) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("%s moves to %s, the one entity left, and its valuations then include it.", items[0], stays)
	}
	return fmt.Sprintf("%s move to %s, the one entity left, and its valuations then include them.", joinWords(items), stays)
}
