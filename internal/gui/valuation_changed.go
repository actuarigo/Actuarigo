package gui

// What changed since the last close: the inputs that differ between the
// chosen close and the
// close before it, read back from the two closes' inputs.csv and the run
// store (period.DifferencesFrom). Each input is named as the pages name
// it (a product's assumptions by the product's name, a table by its name,
// the schema's document labels), and says how it differs. A changed YAML
// file opens its differences as rows: the input's label (the schema's,
// schema.go and documents.go; a key with no label by its key, in the
// monospace face, at the end), the value at the earlier close and at this
// one. A changed table, in-force, holdings or scenario file says each
// close's row count and size, and a table its shape in words (the table
// page's, shapeWords). Nothing is recomputed and no close's folder, nor
// any file of the model, is read or written: every value is the closes'
// own bytes in the store. The Analysis of change lists them under the
// steps that swap them (changeInputsOf); Results lists them whole
// (valuationCloses.Changed).

import (
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/regimes"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
	"github.com/goccy/go-yaml"
)

// The words (VP D28: "close", never "period").
const (
	changedLink      = "What changed"
	changedHeading   = "Inputs that differ from the %s close"
	changedNone      = "No input differs between the %s close and this one."
	changedToggle    = "Inputs that differ"
	changedStepNone  = "No input differs in this step."
	changedOther     = "Other inputs that differ"
	changedChanged   = "Changed"
	changedAdded     = "Added"
	changedRemoved   = "Removed"
	changedClose     = "%s close"
	changedInput     = "Input"
	changedGone      = "The %s close's copy of this file is no longer kept, so its values are not shown."
	changedSame      = "Only its comments or layout differ."
	changedUnread    = "Its values cannot be read one by one, so they are not compared."
	changedRows      = "Rows"
	changedSize      = "Size"
	changedShape     = "Shape"
	changedScenarios = "Scenarios"
	// What an input is, by its role, where no page names it by its
	// owner.
	changedAssumptions = "%s assumptions"
	changedInforce     = "%s in-force file"
	changedLayout      = "%s in-force file format"
	changedHoldings    = "%s holdings"
	changedHoldFormat  = "%s holdings file format"
	changedPortfolio   = "%s portfolio assumptions"
	changedClass       = "%s class assumptions"
	changedStrategy    = "%s reinvestment strategy"
	changedCalculation = "%s calculation"
	changedProjection  = "Projection settings"
	changedValuation   = "Valuation settings"
	changedStructure   = "Structure"
	changedReserves    = "Reserve basis"
	changedNonforfeit  = "Nonforfeiture basis"
	changedFinancials  = "Financial statements"
	changedMarket      = "Market data"
	changedOpening     = "Opening balances"
)

// changedOtherRow is the Analysis of change's last line's name, under
// which the inputs no step of the basis swaps are listed.
const changedOtherRow = "other_inputs"

// closeInputs is the inputs that differ between the earlier close and the
// chosen one, each by its Key: the heading, the one sentence when none
// does, the columns of an input's rows (the input, then each close) and
// the inputs, in path order.
type closeInputs struct {
	Link    string         `json:"link"`
	Heading string         `json:"heading"`
	Empty   string         `json:"empty,omitempty"`
	Columns []string       `json:"columns"`
	Inputs  []changedEntry `json:"inputs"`
	diffs   []period.InputDifference
}

// changedEntry is one input that differs: its name as the pages name it
// (Name, "" when none does: File alone, in the monospace face), its file
// as the model names it, how it differs (Change in words, State the
// engine's word), and what opens beneath it: its rows, or one sentence
// (its earlier copy gone, only its comments differ).
type changedEntry struct {
	Key    string       `json:"key"`
	Name   string       `json:"name,omitempty"`
	File   string       `json:"file"`
	Change string       `json:"change"`
	State  string       `json:"state"`
	Rows   []changedRow `json:"rows,omitempty"`
	Note   string       `json:"note,omitempty"`
}

// changedRow is one input of a file, or one fact of a data file: its
// label (Mono: the key, no label existing), its value at each close (a
// dash where it has none).
type changedRow struct {
	Label string `json:"label"`
	Mono  bool   `json:"mono,omitempty"`
	Was   string `json:"was"`
	Now   string `json:"now"`
}

// changeInputs is the Analysis of change's inputs: each step's (by its
// line's name; every step, an empty one says StepNone), the inputs no
// step swaps (the line Other), the toggle's words and the whole list the
// keys are of.
type changeInputs struct {
	Toggle   string              `json:"toggle"`
	StepNone string              `json:"step_none"`
	Steps    map[string][]string `json:"steps"`
	List     *closeInputs        `json:"list"`
}

// closeInputsOf are the inputs that differ between the close idx.Periods
// [chosen] and the close before it; nil for a first close, or when either
// close's record cannot be read (nothing to say, never a refusal).
func (s *Server) closeInputsOf(vc *valuationCtx, idx *period.Index, chosen int) *closeInputs {
	if idx == nil || chosen < 0 || chosen >= len(idx.Periods) {
		return nil
	}
	prior, found := priorEntry(idx, chosen)
	if !found {
		return nil
	}
	e := idx.Periods[chosen]
	f, err := period.Open(vc.setup, s.modelPath(), session.Options(s.version, nil, nil))
	if err != nil {
		return nil
	}
	was, err := f.GetEntry(prior)
	if err != nil {
		return nil
	}
	now, err := f.GetEntry(e)
	if err != nil {
		return nil
	}
	d, err := now.DifferencesFrom(was)
	if err != nil {
		return nil
	}
	out := &closeInputs{Link: changedLink, Heading: fmt.Sprintf(changedHeading, prior.Date), Inputs: []changedEntry{}, diffs: d.Inputs,
		Columns: []string{changedInput, fmt.Sprintf(changedClose, prior.Date), fmt.Sprintf(changedClose, e.Date)}}
	if len(d.Inputs) == 0 {
		out.Empty = fmt.Sprintf(changedNone, prior.Date)
	}
	for _, x := range d.Inputs {
		out.Inputs = append(out.Inputs, changedEntryOf(vc, d, x))
	}
	return out
}

// changedEntryOf is one input that differs, in words.
func changedEntryOf(vc *valuationCtx, d *period.Differences, x period.InputDifference) changedEntry {
	in := x.Later
	if in == nil {
		in = x.Earlier
	}
	e := changedEntry{Key: x.Path, File: x.Path, State: x.Change}
	e.Name, e.File = inputName(vc, d, x, in.File)
	switch x.Change {
	case period.DiffAdded:
		e.Change = changedAdded
		return e
	case period.DiffRemoved:
		e.Change = changedRemoved
		return e
	}
	e.Change = changedChanged
	if !d.Kept(x.Earlier) || !d.Kept(x.Later) {
		date := d.Earlier
		if d.Kept(x.Earlier) {
			date = d.Later
		}
		e.Note = fmt.Sprintf(changedGone, date)
		return e
	}
	switch ext := strings.ToLower(filepath.Ext(in.File)); {
	case ext == ".csv" || dataRole(x.Role) && ext != ".yaml" && ext != ".yml":
		e.Rows = changedDataRows(d, x)
	case ext == ".yaml" || ext == ".yml":
		rows, note := yamlRows(d, x)
		e.Rows, e.Note = rows, note
	default:
		e.Rows = []changedRow{{Label: changedSize, Was: sizeWords(x.Earlier.Size), Now: sizeWords(x.Later.Size)}}
	}
	return e
}

// dataRole says whether a role's files are data (a table, in-force,
// holdings or scenarios), said by their rows and size, never value by
// value (a scenario file's YAML definition, its format, is a settings
// file: its values compared).
func dataRole(role string) bool {
	switch role {
	case "table", "inforce", "holdings", "scenarios":
		return true
	}
	return false
}

// inputName is an input's name as the pages name it, and its file as the
// model names it: a product's assumptions, in-force file and its format by
// the product's (line's) name, an asset class's and a portfolio's files by
// theirs, a table by its name (its header's, CL4a, else the library's),
// a built-in basis's file by its basis, the model's other files by what
// they are; "" where nothing names it (its file alone).
func inputName(vc *valuationCtx, d *period.Differences, x period.InputDifference, file string) (string, string) {
	same := func(p string) bool { return p != "" && filepath.Clean(p) == filepath.Clean(file) }
	var owners []string
	add := func(name string) {
		if !slices.Contains(owners, name) {
			owners = append(owners, name)
		}
	}
	named := func(format string) string {
		if len(owners) == 0 {
			return ""
		}
		return fmt.Sprintf(format, joinAnd(owners))
	}
	set := &vc.set
	switch x.Role {
	case "assumptions", "inforce", "layout", "reinsurance":
		format := map[string]string{"assumptions": changedAssumptions, "inforce": changedInforce, "layout": changedLayout}[x.Role]
		for _, l := range set.Lines {
			switch {
			case x.Role == "assumptions" && same(l.Assumptions), x.Role == "inforce" && same(l.Inforce), x.Role == "layout" && same(l.InforceLayout):
				add(l.Name)
			case x.Role == "reinsurance" && slices.ContainsFunc(l.Reinsurance, func(t projection.TreatyFile) bool { return same(t.Path) }):
				add(l.Name)
			}
		}
		if x.Role == "reinsurance" {
			return documentSchemas[docReinsurance].Label, x.Path
		}
		if x.Role == "layout" && len(owners) == 0 {
			for _, p := range set.Portfolios {
				for _, c := range p.Classes {
					if same(c.Layout) {
						add(c.Name)
					}
				}
			}
			return named(changedHoldFormat), x.Path
		}
		return named(format), x.Path
	case "holdings":
		for _, p := range set.Portfolios {
			for _, c := range p.Classes {
				if same(c.File) {
					add(c.Name)
				}
			}
		}
		if len(owners) == 0 {
			for _, p := range set.Portfolios {
				for _, c := range p.Classes {
					if same(c.Layout) {
						add(c.Name)
					}
				}
			}
			return named(changedHoldFormat), x.Path
		}
		return named(changedHoldings), x.Path
	case "portfolio":
		for _, p := range set.Portfolios {
			if same(p.Assumptions) {
				add(p.Name)
			}
		}
		if len(owners) > 0 {
			return named(changedPortfolio), x.Path
		}
		for _, p := range set.Portfolios {
			for _, c := range p.Classes {
				if same(c.Assumptions) {
					add(c.Name)
				}
			}
		}
		return named(changedClass), x.Path
	case "strategy":
		for _, st := range set.Strategies {
			if same(st.File) {
				add(st.Name)
			}
		}
		return named(changedStrategy), x.Path
	case "table":
		return tableNameOf(d, x, file), x.Path
	case period.RolePlan:
		if name, dir, ok := regimes.In(file); ok {
			rel, _ := filepath.Rel(dir, file)
			if w := shippedTableWords[filepath.Base(file)]; w != "" {
				return w, filepath.ToSlash(rel)
			}
			return fmt.Sprintf(changedCalculation, strings.ToUpper(name)), filepath.ToSlash(rel)
		}
		return "", x.Path
	case "scenarios":
		if same(set.ScenarioFile()) || strings.EqualFold(filepath.Ext(file), ".yaml") {
			return projectionMeta["scenarios.interest"].Name, x.Path
		}
		return "", x.Path
	}
	return map[string]string{period.RoleModel: changedProjection, period.RoleSetup: changedValuation, "structure": changedStructure,
		"reserves": changedReserves, "nonforfeiture": changedNonforfeit, "financials": changedFinancials, "input:market": changedMarket,
		"opening": changedOpening}[x.Role], x.Path
}

// tableNameOf is a table's name: its header's (CL4a), at the later close
// (else the earlier), else the library's for a copy of a library table;
// "" for none.
func tableNameOf(d *period.Differences, x period.InputDifference, file string) string {
	for _, in := range []*period.Input{x.Later, x.Earlier} {
		if f := tableFactsOf(d, in, file); f.name != "" {
			return f.name
		}
	}
	return libraryNameOf(file)
}

// tableFacts are what a data file's bytes give: its rows and its
// scenarios (-1 not known, or no scenario column), and for a table its
// name and its shape in words.
type tableFacts struct {
	rows, scenarios int
	name, shape     string
}

// factsCache keeps each blob's facts: a blob's bytes never change.
var factsCache = struct {
	sync.Mutex
	m map[store.Hash]tableFacts
}{m: map[store.Hash]tableFacts{}}

// tableFactsOf reads a recorded input's facts (cached by its hash); none
// when its bytes are gone.
func tableFactsOf(d *period.Differences, in *period.Input, file string) tableFacts {
	if in == nil || !d.Kept(in) {
		return tableFacts{rows: -1, scenarios: -1}
	}
	factsCache.Lock()
	f, ok := factsCache.m[in.Hash]
	factsCache.Unlock()
	if ok {
		return f
	}
	f = readFacts(d, in, file)
	factsCache.Lock()
	if len(factsCache.m) > 512 {
		clear(factsCache.m)
	}
	factsCache.m[in.Hash] = f
	factsCache.Unlock()
	return f
}

// readFacts reads a data file's facts from the store: a CSV's records
// counted (the header and comment lines aside), its scenarios too where
// its header has a scenario column; a table's name and shape as the table
// page reads them, from its first preview's worth.
func readFacts(d *period.Differences, in *period.Input, file string) tableFacts {
	f := tableFacts{rows: -1, scenarios: -1}
	r, err := d.Open(in)
	if err != nil {
		return f
	}
	defer r.Close()
	if !strings.EqualFold(filepath.Ext(file), ".csv") {
		return f
	}
	head, err := io.ReadAll(io.LimitReader(r, yamlx.MaxCSVPreviewBytes+1))
	if err != nil {
		return f
	}
	if g := tableGridOf(file, head); g.Error == "" {
		f.name = g.Metadata.Name
		readTenors(&g, false) // as the table page reads one with no input (tableGridAt)
		f.shape = shapeWords(g, "")
	}
	cr := yamlx.NewCSVReader(io.MultiReader(bytes.NewReader(head), r))
	cr.FieldsPerRecord = -1
	n, col := 0, -1
	seen := map[string]bool{}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return tableFacts{rows: -1, scenarios: -1, name: f.name, shape: f.shape}
		}
		if len(rec) == 1 && strings.TrimSpace(rec[0]) == "" || strings.HasPrefix(strings.TrimSpace(rec[0]), "#") {
			continue
		}
		if n == 0 {
			col = slices.IndexFunc(rec, func(c string) bool { return strings.EqualFold(strings.TrimSpace(c), "scenario") })
		} else if col >= 0 && col < len(rec) {
			seen[strings.TrimSpace(rec[col])] = true
		}
		n++
	}
	f.rows = max(n-1, 0)
	if col >= 0 {
		f.scenarios = len(seen)
	}
	return f
}

// changedDataRows are a data file's facts at each close: its rows, its
// scenarios (a file with a scenario column), its size and, for a table,
// its shape.
func changedDataRows(d *period.Differences, x period.InputDifference) []changedRow {
	a, b := tableFactsOf(d, x.Earlier, x.Earlier.File), tableFactsOf(d, x.Later, x.Later.File)
	count := func(n int) string {
		if n < 0 {
			return resultsDash
		}
		return fmt.Sprintf("%d", n)
	}
	rows := []changedRow{}
	if a.rows >= 0 || b.rows >= 0 {
		rows = append(rows, changedRow{Label: changedRows, Was: count(a.rows), Now: count(b.rows)})
	}
	if a.scenarios >= 0 || b.scenarios >= 0 {
		rows = append(rows, changedRow{Label: changedScenarios, Was: count(a.scenarios), Now: count(b.scenarios)})
	}
	rows = append(rows, changedRow{Label: changedSize, Was: sizeWords(x.Earlier.Size), Now: sizeWords(x.Later.Size)})
	if x.Role == "table" || x.Role == period.RolePlan {
		or := func(s string) string {
			if s == "" {
				return resultsDash
			}
			return s
		}
		rows = append(rows, changedRow{Label: changedShape, Was: or(a.shape), Now: or(b.shape)})
	}
	return rows
}

// sizeWords is a file's size as a page says it.
func sizeWords(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d bytes", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
}

// yamlRows are a changed YAML file's inputs that differ, read from the
// two closes' copies (yamlDiff).
func yamlRows(d *period.Differences, x period.InputDifference) (rows []changedRow, note string) {
	read := func(in *period.Input) []byte {
		r, err := d.Open(in)
		if err != nil {
			return nil
		}
		defer r.Close()
		raw, err := io.ReadAll(io.LimitReader(r, yamlx.MaxYAMLBytes+1))
		if err != nil {
			return nil
		}
		return raw
	}
	return yamlDiff(x.Role, read(x.Earlier), read(x.Later))
}

// yamlDiff are the inputs that differ between two copies of a YAML file
// of a role, down to the values that changed (each map followed to its
// leaves, a list of named items by each item's name): each by its label
// as its page shows it (labelsFor), its value in the earlier copy and in
// the later; a value with no label after, by its key path. note is the
// one sentence in their place: only comments or layout differ, or a copy
// does not read as YAML.
func yamlDiff(role string, wasRaw, nowRaw []byte) (rows []changedRow, note string) {
	parse := func(raw []byte) (yaml.MapSlice, bool) {
		if raw == nil || yamlx.CheckYAML(raw, "") != nil {
			return nil, false
		}
		var doc yaml.MapSlice
		if err := yaml.UnmarshalWithOptions(raw, &doc, yaml.UseOrderedMap()); err != nil {
			return nil, false
		}
		return doc, true
	}
	was, ok1 := parse(wasRaw)
	now, ok2 := parse(nowRaw)
	if !ok1 || !ok2 {
		return nil, changedUnread
	}
	label := labelsFor(role)
	a, b := map[string]any{}, map[string]any{}
	paths := map[string][]yamlSeg{}
	var keys []string
	collect := func(into map[string]any) func([]yamlSeg, any) {
		return func(segs []yamlSeg, v any) {
			k := segPath(segs, false)
			into[k] = v
			if _, seen := paths[k]; !seen {
				paths[k] = segs
				keys = append(keys, k)
			}
		}
	}
	yamlLeaves(now, nil, collect(b))
	yamlLeaves(was, nil, collect(a))
	var named, bare []changedRow
	for _, k := range keys {
		va, inA := a[k]
		vb, inB := b[k]
		ta, tb := changedValue(va, inA), changedValue(vb, inB)
		if ta == tb {
			continue
		}
		if l := leafLabel(label, paths[k]); l != "" {
			named = append(named, changedRow{Label: l, Was: ta, Now: tb})
		} else {
			bare = append(bare, changedRow{Label: k, Mono: true, Was: ta, Now: tb})
		}
	}
	rows = append(named, bare...)
	if len(rows) == 0 {
		return nil, changedSame
	}
	return rows, ""
}

// yamlSeg is one step of a value's path in a YAML file: a key, or a named
// list item by its name.
type yamlSeg struct {
	key  string
	item bool
}

// segPath is a path as text: keys joined by ".", an item by its name in
// brackets ("curves[rf].values.10y"); schema, the schema's form, an item
// as "[]" ("curves[].values.10y").
func segPath(segs []yamlSeg, schema bool) string {
	var b strings.Builder
	for i, s := range segs {
		switch {
		case s.item && schema:
			b.WriteString("[]")
		case s.item:
			b.WriteString("[" + s.key + "]")
		default:
			if i > 0 {
				b.WriteString(".")
			}
			b.WriteString(s.key)
		}
	}
	return b.String()
}

// yamlLeaves calls emit with each leaf value of node and its path: a map
// is followed into each key (an empty one is a value), a list whose every
// element is a map with its own name into each item, any other list or
// scalar is a value.
func yamlLeaves(node any, segs []yamlSeg, emit func([]yamlSeg, any)) {
	at := func(s yamlSeg) []yamlSeg { return append(slices.Clone(segs), s) }
	switch x := node.(type) {
	case yaml.MapSlice:
		if len(x) == 0 {
			emit(segs, x)
			return
		}
		for _, it := range x {
			yamlLeaves(it.Value, at(yamlSeg{key: fmt.Sprint(it.Key)}), emit)
		}
	case []any:
		names := itemNames(x)
		if names == nil {
			emit(segs, x)
			return
		}
		for i, e := range x {
			yamlLeaves(e, at(yamlSeg{key: names[i], item: true}), emit)
		}
	default:
		emit(segs, node)
	}
}

// itemNames are a list's items' names when every item is a map with a
// name of its own, distinct; nil otherwise.
func itemNames(list []any) []string {
	if len(list) == 0 {
		return nil
	}
	var names []string
	for _, e := range list {
		m, ok := e.(yaml.MapSlice)
		if !ok {
			return nil
		}
		name := ""
		for _, it := range m {
			if fmt.Sprint(it.Key) == "name" {
				if _, scalar := it.Value.(string); scalar {
					name = it.Value.(string)
				}
			}
		}
		if name == "" || slices.Contains(names, name) {
			return nil
		}
		names = append(names, name)
	}
	return names
}

// leafLabel is a value's label: its own key's label, or, under a key
// whose whole value is one input (a map of tenors, a member table, a
// product's input with an operator), that input's label and the rest of
// the path; each named item on the way first, by its name ("rf › Rates by
// tenor › 10y"). "" for a value with none (shown by its path).
func leafLabel(label func([]yamlSeg) (string, bool), segs []yamlSeg) string {
	for i := len(segs); i > 0; i-- {
		if segs[i-1].item {
			continue
		}
		l, whole := label(segs[:i])
		if l == "" {
			continue
		}
		if i < len(segs) && !whole {
			return "" // a list or block of inputs: the value is none of its own
		}
		var words []string
		for _, s := range segs[:i] {
			if s.item {
				words = append(words, s.key)
			}
		}
		words = append(words, l)
		for _, s := range segs[i:] {
			words = append(words, s.key)
		}
		return strings.Join(words, " › ")
	}
	return ""
}

// changedValue is a value as the rows show it: a scalar as written, a list
// or a map in YAML's one-line form, a dash where the file has none.
func changedValue(v any, present bool) string {
	if !present || v == nil {
		return resultsDash
	}
	switch v.(type) {
	case yaml.MapSlice, []any, map[string]any:
		raw, err := yaml.MarshalWithOptions(v, yaml.Flow(true))
		if err != nil {
			return fmt.Sprint(v)
		}
		return strings.TrimSpace(string(raw))
	}
	return fmt.Sprint(v)
}

// labelsFor is the labels of a role's files' keys, by a value's path, and
// whether the key's whole value is one input (a map under it is that
// input's): a valuation file's as the valuation page shows them (the
// placement table: its file's keys, its basis settings under settings:,
// its per-close values under at_close.<date>: with the date, its basis
// block), an SBA asset rules file's the same way; the schema's for the
// document kinds a file of that role is (documents.go, a list's items
// too); the product pages' for a product's assumptions (placeOf).
func labelsFor(role string) func([]yamlSeg) (string, bool) {
	kinds := map[string][]docKind{
		"reinsurance":    {docReinsurance},
		"portfolio":      {docPortfolio, docAssetClass},
		"strategy":       {docStrategy},
		"financials":     {docFinancials},
		period.RoleModel: {docProjection},
		period.RoleSetup: {docValuation},
		"structure":      {docEntities, docBlocks, docSegments},
		"input:market":   {docMarket},
		period.RoleNamed: {docMarket},
	}[role] // any other role's files: no schema of their own
	type entry struct {
		label string
		whole bool
	}
	labels := map[string]entry{}
	put := func(key, label string, whole bool) {
		if _, ok := labels[key]; !ok && label != "" {
			labels[key] = entry{label, whole}
		}
	}
	perClose := map[string]entry{}
	if role == period.RoleSetup || role == period.RolePlan {
		for _, h := range valuationHomes {
			if h.ReadOnly || h.Label == "" {
				continue
			}
			whole := h.Per != ""
			switch {
			case role == period.RolePlan && h.In == vinRules:
				put(h.Key, changeLabel(h), whole)
			case role == period.RoleSetup && (h.In == vinFile || h.In == vinBlock):
				put(h.Key, changeLabel(h), whole)
			case role == period.RoleSetup && h.In == vinSetting && h.PerClose:
				if _, ok := perClose[h.Key]; !ok {
					perClose[h.Key] = entry{changeLabel(h), whole}
				}
			case role == period.RoleSetup && h.In == vinSetting:
				put("settings."+h.Key, changeLabel(h), whole)
			}
		}
		if role == period.RoleSetup {
			perClose[reporting.MarketKey] = entry{changedMarket, false}
		}
	}
	containers := []string{kindList, kindBlock, kindItems}
	for _, k := range kinds {
		sch, err := schemaFor(k)
		if err != nil {
			continue
		}
		for _, f := range sch.Fields {
			// A valuation file's settings and per-close values are its
			// inputs', never one input.
			if role == period.RoleSetup && (f.Key == "settings" || f.Key == "at_close") {
				continue
			}
			put(f.Key, f.Label, !slices.Contains(containers, f.Kind))
			for _, it := range f.Item {
				put(f.Key+"[]."+it.Key, it.Label, !slices.Contains(containers, it.Kind))
			}
		}
	}
	return func(segs []yamlSeg) (string, bool) {
		if role == period.RoleSetup && len(segs) >= 3 && segs[0].key == "at_close" {
			if e, ok := perClose[segPath(segs[2:], true)]; ok {
				return e.label + " at " + segs[1].key, e.whole
			}
			return "", false
		}
		key := segPath(segs, true)
		if e, ok := labels[key]; ok {
			return e.label, e.whole
		}
		if role == "assumptions" {
			if p, ok := placeOf(key); ok {
				return p.label, true
			}
		}
		return "", false
	}
}

// ladderFile says whether a ladder's input file (relative to the root the
// ladder's inputs share, aoc/inputs.go) is the close's input file (its
// absolute path in inputs.csv): the one ends the other.
func ladderFile(ladder, file string) bool {
	l, f := "/"+strings.TrimPrefix(filepath.ToSlash(filepath.Clean(ladder)), "/"), filepath.ToSlash(filepath.Clean(file))
	return strings.HasSuffix(f, l)
}

// changeInputsOf are the Analysis of change's inputs, from the ladder:
// each step lists the inputs that differ which it swaps, by the roles
// it both selects and changed (as its line says, stepWords), or because
// the ladder carries the file at this close's copy from that step on (the
// expected step: only those, its other inputs rolled forward from the
// earlier close); the inputs no step swaps are the last line's.
func changeInputsOf(list *closeInputs, ladder *period.LadderReadback) (*changeInputs, []string) {
	out := &changeInputs{Toggle: changedToggle, StepNone: changedStepNone, Steps: map[string][]string{}, List: list}
	rungs := ladder.Rungs
	steps := rungs[1 : len(rungs)-1]
	for _, r := range steps {
		out.Steps[r.Row] = []string{}
	}
	var other []string
	for _, x := range list.diffs {
		found := false
		for _, r := range steps {
			swapped := x.Later != nil && slices.ContainsFunc(r.Inputs, func(in period.LadderInput) bool {
				return in.Changed && in.Hash == x.Later.Hash && ladderFile(in.File, x.Later.File)
			})
			if !swapped && r.Row != "expected" {
				swapped = slices.Contains(r.SelectedRoles, x.Role) && slices.Contains(r.ChangedRoles, x.Role)
			}
			if swapped {
				out.Steps[r.Row] = append(out.Steps[r.Row], x.Path)
				found = true
			}
		}
		if !found {
			other = append(other, x.Path)
		}
	}
	if len(other) > 0 {
		out.Steps[changedOtherRow] = other
	}
	return out, other
}
