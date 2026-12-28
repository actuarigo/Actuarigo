package gui

// The full-width table page (UI01_3c): one CSV table file as the page
// shows it (GET /api/table/grid): its header, its rows as written, its key
// columns (the columns before the age column: plan, sex, smoker, ...)
// with the values each holds, its shape in a few words for the source
// field's small line ("sex × smoker × age · 2 × 2 × 81"), and every key in
// the model's products that names the file ("Used by"). A file over the
// GUI's CSV preview limit (yamlx.MaxCSVPreviewBytes) is read only: its
// first rows, too large to edit here. The page writes the table back with
// POST /api/file, as any file the GUI edits.

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/modeltables"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/regimes"
	"github.com/actuarigo/actuarigo/scenarios"
)

// tableGrid is a table file as the table page shows it.
type tableGrid struct {
	Metadata yamlx.TableMetadata `json:"metadata"`
	Tenors   map[string]float64  `json:"tenors,omitempty"`
	Path     string              `json:"path"`
	Name     string              `json:"name"`
	Header   []string            `json:"header"`
	Rows     [][]string          `json:"rows"`
	// Keys are the key columns (indexes into Header), each with its values
	// in the order they first appear; Age the age column's index (-1 for
	// none).
	Keys []tableKey `json:"keys"`
	Age  int        `json:"age"`
	// Select is the number of select columns (dur1, ..., durN) before the
	// ultimate one; 0 for a table of one value column per age.
	Select int `json:"select"`
	// Summary is the table's shape for the source field's small line.
	Summary string `json:"summary"`
	// TooLarge: the file is over the preview limit; Rows are its start and
	// the page is read only.
	TooLarge bool `json:"too_large,omitempty"`
	// UsedBy are the keys of the model's products and asset classes that
	// name the file.
	UsedBy []tableUse `json:"used_by"`
	Error  string     `json:"error,omitempty"`
	// SameReference reports whether the optional reference names this file.
	SameReference bool `json:"same_reference,omitempty"`
	// Shape is the table's shape in words (TB2b: the drawer's preview,
	// the page's read-back): "Rows: attained age 0–120 · Columns:
	// duration 1–25, then ultimate · Varies by sex".
	Shape string `json:"shape"`
	// Input is what the input asked about (?key=) may read (tableedit.go).
	Input *tableInput `json:"input,omitempty"`
	// Source is the file's own "# Source: …" comment line above its header
	// (a shipped table's, VP2c), for the read-back; "" for none.
	Source string `json:"source,omitempty"`
	// Label is a table shipped with the program named in words
	// (shippedTableWords), never by the program's own file; UsedWords
	// what its Table row says of it.
	Label     string `json:"label,omitempty"`
	UsedWords string `json:"used_words,omitempty"`
	// UseWords are, for a library table, what Use this table will do when
	// the model already has a file at its copy's place ("" when it will
	// copy the table): the picker says it before the table is used.
	UseWords string `json:"use_words,omitempty"`
	// Words are a declared shape's read-back sentence, the server's (UP1c:
	// the yearly averages' years); Through the last year it holds
	// ("through 2025"), for the page's field to show beside the table.
	Words   string `json:"words,omitempty"`
	Through string `json:"through,omitempty"`
	// FolderTags are the tags the file's folder under the model's tables/
	// gives where its header has none (D15), for the page to show beside
	// the tag; nil when the header has both, or the folder gives none.
	FolderTags *folderTags `json:"folder_tags,omitempty"`
	// Provenance is where an import took the table from, in one quiet
	// line ("Imported from Q3 assumptions.xlsx on 2026-11-30."; XL2b).
	Provenance string `json:"provenance,omitempty"`
}

// folderTags are a table's kind and what it is for taken from its folder
// ("" for one its header gives), and the words said beside each.
type folderTags struct {
	Kind       string `json:"kind,omitempty"`
	For        string `json:"for,omitempty"`
	FromFolder string `json:"from_folder"`
}

// sourceLine is the "Source: …" line among a table's comment records
// (each record a comment line split at its commas), "" for none.
func sourceLine(recs [][]string) string {
	for _, r := range recs {
		line := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.Join(r, ",")), "#"))
		if len(line) > 7 && strings.EqualFold(line[:7], "source:") {
			return line
		}
	}
	return ""
}

// tableKey is a key column and its values.
type tableKey struct {
	Col    int      `json:"col"`
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

// tableUse is a key of a line's assumptions (or an asset class's file:
// Class) that names a table file.
type tableUse struct {
	Line  string `json:"line"`
	Class string `json:"class,omitempty"`
	// Strategy: a reinvestment strategy's file names it (a spread table,
	// VP1b).
	Strategy string `json:"strategy,omitempty"`
	Key      string `json:"key"`
	Label    string `json:"label"`
	// Path is the table file named (cleaned, absolute).
	Path string `json:"-"`
	// Words are the place in words ("Term 20 › Mortality table"), Href
	// its page with the input brought into view, TableHref the input's
	// table page ("" where the place has none): the browser's and the table
	// page's Used by links (CL4b).
	Words     string `json:"words"`
	Href      string `json:"href,omitempty"`
	TableHref string `json:"table_href,omitempty"`
	// treaty is a treaty's place among the line's treaties (0 first), for
	// its page's route; generic marks a use found only by the scan of the
	// model's YAML files (tableFallbackUses), not by an input's walk.
	// item is an expense's or commission's sub-page under its product
	// ("expenses/2", costItemUses).
	// page is the key of the table page where it is not Key's.
	item    string
	page    string
	treaty  int
	generic bool
}

// tableUsersOf are every key of the model that names the table at path:
// its lines' assumption files and treaties, its asset classes', its
// strategies' and its sensitivities' files (Used by).
func (s *Server) tableUsersOf(path string) []tableUse {
	want := filepath.Clean(path)
	keep := func(p string) bool { return p == want }
	sk := s.tableSkip()
	out := s.inputTableUses(keep, sk)
	// The scan of the model's other YAML files only for a file under its
	// tables/ folder that no walk reaches (no other file is a row of This
	// model with no place).
	if root := s.libraryRoot(); len(out) == 0 && root != "" && strings.HasPrefix(want, filepath.Join(root, "tables")+string(filepath.Separator)) {
		out = s.tableFallbackUses(keep, out, sk)
	}
	return out
}

// tableUses are the keys of the model's documents (as tableUsersOf) that
// name a table file keep takes, each with the file it names.
func (s *Server) tableUses(keep func(string) bool) []tableUse {
	sk := s.tableSkip()
	out := s.inputTableUses(keep, sk)
	return append(out, s.tableFallbackUses(keep, out, sk)...)
}

// inputTableUses are tableUses but the scan of the model's other YAML
// files: the places the walks reach.
func (s *Server) inputTableUses(keep func(string) bool, sk *modeltables.Skip) []tableUse {
	out := lineTableUses(s.walkReader(), s.modelPath(), keep)
	out = append(out, s.classTableUses(keep)...)
	out = append(out, s.strategyTableUses(keep)...)
	out = append(out, s.sensTableUses(keep)...)
	out = append(out, s.reserveTableUses(keep, sk)...)
	out = append(out, s.valuationTableUses(keep, sk)...)
	s.placeUses(out)
	return out
}

// placeUses fills each use's words and links: a product's input on its
// page (#/product/<line>, its row brought into view, and its table page
// table:<key> on the section that places it), a treaty's on the product's
// Reinsurance section, an asset class's and a strategy's on theirs; a
// sensitivity's in words only.
func (s *Server) placeUses(us []tableUse) {
	if len(us) == 0 {
		return
	}
	products := map[string]string{}
	if lines, err := s.parsed.projectionLines(s.modelPath()); err == nil {
		for _, l := range lines {
			products[l.Name] = l.Product
		}
	}
	types := map[string]string{}
	if model := s.modelPath(); model != "" {
		if ps, _, err := modelAssets(s.files(), model); err == nil {
			for _, p := range ps {
				for _, c := range p.Classes {
					types[c.Name] = classTypeOf(filepath.Dir(model), c)
				}
			}
		}
	}
	for i := range us {
		u := &us[i]
		if u.Words != "" {
			continue // a place that says itself (a reserve basis's, a valuation's)
		}
		switch {
		case u.Class != "":
			u.Words = u.Class + " › " + u.Label
			base := "#/asset/" + url.PathEscape(u.Class)
			u.Href = fieldRoute(base, "field-"+u.Key)
			if l := classLayout(types[u.Class]); l != nil {
				if sec := l.sectionIDOf(u.Key); sec != "" {
					u.Href = fieldRoute(base+"/"+sec, "field-"+u.Key)
					u.TableHref = base + "/" + sec + "/table:" + u.Key
				}
			}
		case u.Strategy != "":
			u.Words = u.Strategy + " › " + u.Label
			base := "#/strategy/" + url.PathEscape(u.Strategy)
			u.Href = fieldRoute(base, "field-"+u.Key)
			u.TableHref = base + "/table:" + u.Key
		case u.item != "":
			u.Words = u.Line + " › " + u.Label
			u.Href = "#/product/" + url.PathEscape(u.Line) + "/" + u.item
		case strings.HasPrefix(u.Key, "treaty."):
			u.Words = u.Line + " › " + u.Label
			base := "#/product/" + url.PathEscape(u.Line) + "/" + secReinsurance + "/" + strconv.Itoa(u.treaty)
			u.Href = base
			u.TableHref = base + "/table:" + strings.TrimPrefix(u.Key, "treaty.")
		default:
			u.Words = u.Line + " › " + u.Label
			product, ok := products[u.Line]
			if !ok {
				continue // a sensitivity's ("fda in lapse_up")
			}
			base := "#/product/" + url.PathEscape(u.Line)
			u.Href = fieldRoute(base, "field-"+u.Key)
			if sec := layoutFor(product).sectionIDOf(u.Key); sec != "" {
				if u.page != "" && !unitsFit(u.Path, u.page) {
					u.page = ""
				}
				u.TableHref = base + "/" + sec + "/table:" + cmp.Or(u.page, u.Key)
			}
		}
	}
}

// unitsFit reports whether the table at path declares no units but key's. One
// that declares others does not open as key's table (a page shown read only):
// its block's page edits the file alone.
func unitsFit(path, key string) bool {
	f, err := disk.Open(path)
	if err != nil {
		return true
	}
	defer f.Close()
	m, err := yamlx.ReadTableMetadata(f)
	return err != nil || m.CheckUnits(inputOf(key, false, "").Units) == nil
}

// ageColumn reports whether a header cell names a table's age column (a
// rate table's policy_year, the column its key columns come before).
func ageColumn(c string) bool {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "age", "issue_age", "attained_age", "policy_year":
		return true
	}
	return false
}

// tableGridAt answers GET /api/table/grid?path=.
func (s *Server) tableGridAt(r *http.Request) (any, error) {
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if path == "" {
		return nil, errors.New("path: give a table file")
	}
	// A valuation's curve given by its rates in its curves file (VP2d).
	if g, ok := inlineCurveGrid(path); ok {
		readTenors(&g, false)
		return g, nil
	}
	var g tableGrid
	if r.URL.Query().Get("library") == "1" {
		// A library table (CL4b): its embedded bytes, read only; Used by
		// is the model's copy's, where the model has one.
		t, ok := libraryAt(path)
		if !ok {
			return nil, fmt.Errorf("the library has no table %s", path)
		}
		g = tableGridOf(path, t.raw)
		g.UsedBy = []tableUse{}
		if root := s.libraryRoot(); root != "" && s.files().Exists(libraryCopyPath(root, path)) {
			g.UsedBy = s.tableUsersOf(libraryCopyPath(root, path))
			g.UseWords = libraryUseWords(s.files(), root, t)
		}
	} else {
		g = readTableGrid(path)
		query := r.URL.Query()
		g.SameReference = namesFile(query.Get("reference"), query.Get("reference_dir"), filepath.Clean(path))
		g.UsedBy = s.tableUsersOf(path)
		// A tag the file's folder fills in (D15): the page says so,
		// beside the tag; nothing is written to the file.
		if g.Error == "" {
			if t := modeltables.EffectiveTags(s.libraryRoot(), filepath.Clean(path), g.Metadata); t.KindFromFolder || t.ForFromFolder {
				g.FolderTags = &folderTags{FromFolder: "from its folder"}
				if t.KindFromFolder {
					g.FolderTags.Kind = t.Kind
				}
				if t.ForFromFolder {
					g.FolderTags.For = t.For
				}
			}
		}
	}
	colWord := ""
	var extra []string // additional indexes used in existing files
	if key := strings.TrimSpace(r.URL.Query().Get("key")); key != "" {
		in := inputOf(key, r.URL.Query().Get("class") != "" || r.URL.Query().Get("side") == "holdings", "")
		if r.URL.Query().Get("class") != "" {
			if x, err := s.tableInputAt(r); err == nil {
				in = x.(tableInput)
			}
		}
		g.Input, colWord = &in, in.Columns
		if err := g.Metadata.CheckUnits(in.Units); g.Error == "" && err != nil {
			g.Error = uiErr(err)
		}
		if standard, ok := assumptions.StandardInputOf(key); ok {
			extra = standard.Indexes
		}
		if in.Checked && in.Default != "" {
			extra = append(extra, in.Default)
		}
		if in.Shape != "" {
			gridOfShape(&g, key, in.Shape)
		}
	}
	// A built-in basis's table (in the program's own folder): its name in
	// words.
	if _, _, ok := regimes.In(path); ok {
		if w := shippedTableWords[filepath.Base(path)]; w != "" {
			g.Label, g.UsedWords = w, textShippedTable
		}
	}
	if g.Error == "" {
		readTenors(&g, g.Input != nil && g.Input.Shape == tableSpread)
		g.Shape = shapeWords(g, colWord, extra...)
		if g.Input != nil {
			// A declared shape's own names for its indexes (a cost table's
			// rows: "Year").
			for k, w := range g.Input.IndexWords {
				g.Shape = strings.ReplaceAll(g.Shape, strings.ReplaceAll(k, "_", " "), strings.ToLower(w))
			}
		}
	}
	return g, nil
}

// readTableGrid reads a table file for the page: never more than the
// preview limit.
func readTableGrid(path string) tableGrid {
	f, err := disk.Open(path)
	if err != nil {
		g := newTableGrid(path)
		g.Error = uiErr(err)
		return g
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, yamlx.MaxCSVPreviewBytes+1))
	if err != nil {
		g := newTableGrid(path)
		g.Error = uiErr(err)
		return g
	}
	return tableGridOf(path, raw)
}

// newTableGrid is the grid of the table at path before it is read.
func newTableGrid(path string) tableGrid {
	return tableGrid{Path: path, Name: filepath.Base(path), Header: []string{}, Rows: [][]string{}, Keys: []tableKey{}, Age: -1, UsedBy: []tableUse{}}
}

// tableGridOf is the grid of a table whose bytes are raw (read from path,
// at most one byte past the preview limit), as the page shows it.
func tableGridOf(path string, raw []byte) tableGrid {
	g := newTableGrid(path)
	if len(raw) > yamlx.MaxCSVPreviewBytes {
		g.TooLarge = true
		raw = raw[:bytes.LastIndexByte(raw[:yamlx.MaxCSVPreviewBytes], '\n')+1]
	}
	metadata, body, skipped, err := yamlx.TableMetadataReader(bytes.NewReader(raw))
	if err != nil {
		g.Error = uiErr(err)
		return g
	}
	g.Metadata = metadata
	g.Provenance = modeltables.Provenance(metadata)
	if metadata.Source == "" {
		lead := raw
		for range skipped {
			_, line, _ := bytes.Cut(lead, []byte("\n"))
			lead = line
		}
		var comments [][]string
		for _, line := range strings.Split(strings.TrimPrefix(string(raw[:len(raw)-len(lead)]), "\ufeff"), "\n") {
			comments = append(comments, []string{line})
		}
		g.Source = sourceLine(comments)
	}
	cr := yamlx.NewCSVReader(body)
	cr.FieldsPerRecord = -1
	recs, err := cr.ReadAll()
	if err != nil {
		g.Error = uiErr(err)
		return g
	}
	if len(recs) == 0 {
		// A reporting placeholder can be comment-only. The generic
		// editor displays it read only, and an untouched save keeps it.
		if !bytes.HasPrefix(bytes.TrimSpace(bytes.TrimPrefix(raw, []byte("\ufeff"))), []byte("#")) {
			g.Error = "the file is empty"
		}
		return g
	}
	g.Header = recs[0]
	for _, r := range recs[1:] {
		if len(r) == 1 && strings.TrimSpace(r[0]) == "" {
			continue
		}
		g.Rows = append(g.Rows, r)
	}
	g.Age = slices.IndexFunc(g.Header, ageColumn)
	for i := 0; i < g.Age; i++ {
		k := tableKey{Col: i, Name: strings.TrimSpace(g.Header[i]), Values: []string{}}
		for _, r := range g.Rows {
			if i < len(r) && !slices.Contains(k.Values, r[i]) {
				k.Values = append(k.Values, r[i])
			}
		}
		g.Keys = append(g.Keys, k)
	}
	for _, c := range g.Header {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(c)), "dur") {
			g.Select++
		}
	}
	g.Summary = gridSummary(g)
	return g
}

// readTenors gives the page the tenor ordering used by the engine.
func readTenors(g *tableGrid, spread bool) {
	for col, name := range g.Header {
		index := strings.ToLower(strings.TrimSpace(name))
		if index != assumptions.IndexTenor && !(spread && index == assumptions.IndexYearsToMaturity) {
			continue
		}
		if g.Tenors == nil {
			g.Tenors = make(map[string]float64)
		}
		for _, row := range g.Rows {
			if col >= len(row) {
				continue
			}
			label := strings.TrimSpace(row[col])
			if _, seen := g.Tenors[label]; seen {
				continue
			}
			if index == assumptions.IndexYearsToMaturity {
				if years, err := yamlx.ParseFinite(label); err == nil {
					g.Tenors[label] = years * 12
				}
			} else if tenor, err := scenarios.ParseTenor(strings.ToLower(strings.Join(strings.Fields(label), ""))); err == nil {
				g.Tenors[label] = float64(tenor.Months)
			}
		}
	}
}

// gridSummary is a table's shape in short: its key columns and its age
// column, by name, then how many values each holds, and its select
// period: "plan × sex × issue age · 2 × 2 × 81 · 5 select years".
func gridSummary(g tableGrid) string {
	if g.Age < 0 {
		return fmt.Sprintf("%d rows", len(g.Rows))
	}
	var names, counts []string
	for _, k := range g.Keys {
		names = append(names, strings.ReplaceAll(k.Name, "_", " "))
		counts = append(counts, strconv.Itoa(len(k.Values)))
	}
	ages := map[string]bool{}
	for _, r := range g.Rows {
		if g.Age < len(r) {
			ages[r[g.Age]] = true
		}
	}
	names = append(names, strings.ReplaceAll(strings.TrimSpace(g.Header[g.Age]), "_", " "))
	counts = append(counts, strconv.Itoa(len(ages)))
	out := strings.Join(names, " × ") + " · " + strings.Join(counts, " × ")
	if g.Select > 0 {
		out += fmt.Sprintf(" · %d select %s", g.Select, map[bool]string{true: "year", false: "years"}[g.Select == 1])
	}
	return out
}

// lineTableUses are the keys of the projection's lines' assumption files
// and treaties that name a table file keep takes (each a table file field,
// as written or in any of its rules): modeltables.LineLinks, in the
// pages' words.
func lineTableUses(r modeltables.Reader, proj string, keep func(string) bool) []tableUse {
	out := []tableUse{}
	lines, err := r.Lines(proj)
	if err != nil {
		return out
	}
	products := map[string]string{}
	for _, l := range lines {
		products[l.Name] = l.Product
	}
	for _, ln := range modeltables.LineLinks(r, proj) {
		if !keep(ln.Path) {
			continue
		}
		if ln.Place == modeltables.PlaceTreaty {
			if u := treatyUse(ln); !slices.Contains(out, u) {
				out = append(out, u)
			}
			continue
		}
		key := ln.Key
		if us := costItemUses(r, ln, products[ln.Line]); len(us) > 0 {
			for _, u := range us {
				if !slices.Contains(out, u) {
					out = append(out, u)
				}
			}
			continue
		}
		label := strings.ReplaceAll(key, "_", " ")
		page := ""
		if f, ok := fieldOfPath(key); ok {
			// A block's part with a table page of its own (the improvement's
			// scale) opens that, never the block's.
			if _, ok := assumptions.StandardInputOf(ln.Key); ok && f.NoTablePage && !strings.Contains(ln.Key, "[") {
				page = ln.Key
			}
			key, label = f.Key, lineForm{Name: ln.Line, Product: products[ln.Line]}.layoutLabel(f)
		}
		if !slices.ContainsFunc(out, func(u tableUse) bool { return u.Line == ln.Line && u.Key == key && u.Path == ln.Path }) {
			out = append(out, tableUse{Line: ln.Line, Key: key, Label: label, Path: ln.Path, page: page})
		}
	}
	return out
}

// costItemUses are the expense or commission items of a line's file
// (ln.File) whose rate names the table ln.Path: "Expenses › Home office",
// each on its sub-page (expenses/<n>, commissions/<n>); none for a link
// that is not under an item list.
func costItemUses(r modeltables.Reader, ln modeltables.Link, product string) []tableUse {
	var out []tableUse
	for _, c := range []struct{ list, section, word string }{{expenseItemsKey, secExpenses, "Expense"}, {commissionItemsKey, secCommissions, "Commission"}} {
		list := c.list
		if !strings.HasPrefix(ln.Key, list+".") {
			continue
		}
		f, _ := fieldByKey(list)
		label := lineForm{Name: ln.Line, Product: product}.layoutLabel(f)
		doc, _ := r.Doc(ln.File)
		head, tail, _ := strings.Cut(list, ".")
		m, _ := doc.(map[string]any)
		m, _ = m[head].(map[string]any)
		items, _ := m[tail].([]any)
		for i, it := range items {
			names := slices.ContainsFunc(modeltables.DocTableLinks(it, list, filepath.Dir(ln.File)), func(d modeltables.DocLink) bool {
				return d.Key == ln.Key && d.Path == ln.Path
			})
			if !names {
				continue
			}
			name, _ := it.(map[string]any)["name"].(string)
			if name == "" {
				name = c.word + " " + strconv.Itoa(i+1)
			}
			out = append(out, tableUse{Line: ln.Line, Key: list + "[" + strconv.Itoa(i) + "]" + strings.TrimPrefix(ln.Key, list),
				Label: label + " › " + name, Path: ln.Path, item: c.section + "/" + strconv.Itoa(i)})
		}
	}
	return out
}

// treatyTableLabels are the treaty keys that name a table
// (modeltables.TreatyTableKeys), by their labels on the treaty page.
var treatyTableLabels = map[string]string{"rates": "YRT rates"}

// treatyUse is a treaty's link in the pages' words: "YRT rates of
// yrt_xs_600" on the line.
func treatyUse(ln modeltables.Link) tableUse {
	return tableUse{Line: ln.Line, Key: "treaty." + ln.Key, Label: treatyTableLabels[ln.Key] + " of " + ln.Name, Path: ln.Path, treaty: ln.Treaty}
}

// treatyTableUsers are a line's treaties whose keys name the table want
// (a YRT treaty's rates): "YRT rates of yrt_xs_600" on the line; had are
// the uses already found (a treaty file shared by lines is listed once a
// line).
func treatyTableUsers(l lineForm, projDir, want string, had []tableUse) []tableUse {
	var out []tableUse
	for _, ln := range modeltables.TreatyLinks(disk.Read, l.Name, l.Reinsurance, projDir) {
		if ln.Path != want {
			continue
		}
		if u := treatyUse(ln); !slices.Contains(had, u) && !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	return out
}

// fieldOfPath is the schema field a dotted key path is under: the path
// itself, else its longest leading part that is a field.
func fieldOfPath(path string) (assumptionField, bool) {
	for p := path; p != ""; {
		if f, ok := fieldByKey(p); ok {
			return f, true
		}
		i := strings.LastIndexByte(p, '.')
		if i < 0 {
			break
		}
		p = p[:i]
	}
	return assumptionField{}, false
}

// classTableUses are the keys of the asset classes' assumptions files that
// name a table keep takes (a key's from_table, a rule's):
// modeltables.ClassLinks, labeled as the class page labels them.
func (s *Server) classTableUses(keep func(string) bool) []tableUse {
	out := []tableUse{}
	model := s.modelPath()
	if model == "" {
		return out
	}
	for _, ln := range modeltables.ClassLinks(s.walkReader(), model) {
		key := ln.Key
		if keep(ln.Path) && !slices.ContainsFunc(out, func(u tableUse) bool { return u.Class == ln.Name && u.Key == key && u.Path == ln.Path }) {
			label := strings.ReplaceAll(strings.ReplaceAll(key, ".", " "), "_", " ")
			if f, ok := classField(key); ok && f.Name != "" {
				label = f.Name // the class page's own label ("Default rate")
			}
			out = append(out, tableUse{Class: ln.Name, Key: key, Label: label, Path: ln.Path})
		}
	}
	return out
}

// strategyTableUses are the keys of the model's strategy files that name
// a table keep takes (a spread table, VP1b): modeltables.StrategyLinks,
// labeled as the strategy page labels them.
func (s *Server) strategyTableUses(keep func(string) bool) []tableUse {
	out := []tableUse{}
	model := s.modelPath()
	if model == "" {
		return out
	}
	sch, _ := schemaFor(docStrategy)
	for _, ln := range modeltables.StrategyLinks(s.walkReader(), model) {
		if !keep(ln.Path) {
			continue
		}
		key := ln.Key
		label := strings.ReplaceAll(strings.ReplaceAll(key, ".", " "), "_", " ")
		if i := slices.IndexFunc(sch.Fields, func(f assumptionField) bool { return f.Key == key }); i >= 0 && sch.Fields[i].Name != "" {
			label = sch.Fields[i].Name
		}
		if !slices.ContainsFunc(out, func(u tableUse) bool { return u.Strategy == ln.Name && u.Key == key && u.Path == ln.Path }) {
			out = append(out, tableUse{Strategy: ln.Name, Key: key, Label: label, Path: ln.Path})
		}
	}
	return out
}

// layoutLabel is a field's label on its line's product page.
func (l lineForm) layoutLabel(f assumptionField) string {
	if w := layoutFor(l.Product).labelOf(f.Key); w != "" {
		return w
	}
	return f.Label
}

// namesFile reports whether a path value (a string, a rate table's
// {file, columns}, or a rule list's values) names the file want, relative
// to dir.
func namesFile(v any, dir, want string) bool {
	switch x := v.(type) {
	case string:
		return x != "" && filepath.Clean(resolve(dir, x)) == want
	case map[string]any: // a rate table's {file, columns}
		f, _ := x["file"].(string)
		return namesFile(f, dir, want)
	case []any:
		for _, r := range x {
			if m, ok := r.(map[string]any); ok {
				if namesFile(m["value"], dir, want) {
					return true
				}
			}
		}
	}
	return false
}

// sensTableUses are the keys of the run's sensitivities' liability files
// that name a table keep takes (a sensitivity's own copy, SN2b §5:
// modeltables.SensitivityLinks): each use's line says which sensitivity
// ("fda in lapse_up", "every product in lapse_up").
func (s *Server) sensTableUses(keep func(string) bool) []tableUse {
	out := []tableUse{}
	_, ctx, err := s.sensContext()
	if err != nil || ctx.Path == "" {
		return out
	}
	for _, ln := range modeltables.SensitivityLinks(s.walkReader(), ctx.Path) {
		if !keep(ln.Path) {
			continue
		}
		where := "every product in " + ln.Name
		if ln.Line != "" {
			where = ln.Line + " in " + ln.Name
		}
		key := ln.Key
		label := strings.ReplaceAll(key, "_", " ")
		if f, ok := fieldOfPath(key); ok {
			key, label = f.Key, f.Label
		}
		out = append(out, tableUse{Line: where, Key: key, Label: label, Path: ln.Path})
	}
	return out
}
