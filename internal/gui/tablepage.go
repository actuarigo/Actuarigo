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
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/regimes"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/goccy/go-yaml"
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
	// Words are a declared shape's read-back sentence, the server's (UP1c:
	// the yearly averages' years); Through the last year it holds
	// ("through 2025"), for the page's field to show beside the table.
	Words   string `json:"words,omitempty"`
	Through string `json:"through,omitempty"`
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
	g := readTableGrid(path)
	g.UsedBy = tableUsers(&s.parsed, s.modelPath(), path)
	g.UsedBy = append(g.UsedBy, s.classTableUsers(path)...)
	g.UsedBy = append(g.UsedBy, s.strategyTableUsers(path)...)
	g.UsedBy = append(g.UsedBy, s.sensTableUsers(path)...)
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
	g := tableGrid{Path: path, Name: filepath.Base(path), Header: []string{}, Rows: [][]string{}, Keys: []tableKey{}, Age: -1, UsedBy: []tableUse{}}
	f, err := disk.Open(path)
	if err != nil {
		g.Error = uiErr(err)
		return g
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, yamlx.MaxCSVPreviewBytes+1))
	if err != nil {
		g.Error = uiErr(err)
		return g
	}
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

// tableUsers are the keys of the projection's lines' assumption files
// that name the table at path (each a table file field, as written or in
// any of its rules).
func tableUsers(c *parseCache, proj, path string) []tableUse {
	out := []tableUse{}
	lines, err := c.projectionLines(proj)
	if err != nil {
		return out
	}
	want := filepath.Clean(path)
	for _, l := range lines {
		out = append(out, treatyTableUsers(l, filepath.Dir(proj), want, out)...)
		if l.Assumptions == "" {
			continue
		}
		file := resolve(filepath.Dir(proj), l.Assumptions)
		raw, err := disk.Read(file)
		if err != nil {
			continue
		}
		var doc any
		if yaml.UnmarshalWithOptions(raw, &doc, yaml.UseOrderedMap()) != nil {
			continue
		}
		dir := filepath.Dir(file)
		for _, key := range docTableUses(plain(doc), "", dir, want) {
			label := strings.ReplaceAll(key, "_", " ")
			if f, ok := fieldOfPath(key); ok {
				key, label = f.Key, l.layoutLabel(f)
			}
			if !slices.ContainsFunc(out, func(u tableUse) bool { return u.Line == l.Name && u.Key == key }) {
				out = append(out, tableUse{Line: l.Name, Key: key, Label: label})
			}
		}
	}
	return out
}

// treatyTableLabels are the treaty keys that name a table, by their
// labels on the treaty page.
var treatyTableLabels = map[string]string{"rates": "YRT rates"}

// treatyTableUsers are a line's treaties whose keys name the table want
// (a YRT treaty's rates): "YRT rates of yrt_xs_600" on the line; had are
// the uses already found (a treaty file shared by lines is listed once a
// line).
func treatyTableUsers(l lineForm, projDir, want string, had []tableUse) []tableUse {
	var out []tableUse
	for _, rel := range treatyPaths(l.Reinsurance) {
		file := resolve(projDir, rel)
		raw, err := disk.Read(file)
		if err != nil {
			continue
		}
		var doc struct {
			Treaties []map[string]any `yaml:"treaties"`
		}
		if yaml.Unmarshal(raw, &doc) != nil {
			continue
		}
		for _, t := range doc.Treaties {
			name, _ := t["name"].(string)
			for key, label := range treatyTableLabels {
				if !slices.ContainsFunc(docTableUses(map[string]any{key: t[key]}, "", filepath.Dir(file), want), func(k string) bool { return k == key || strings.HasPrefix(k, key+".") }) {
					continue
				}
				u := tableUse{Line: l.Name, Key: "treaty." + key, Label: label + " of " + name}
				if !slices.Contains(had, u) && !slices.Contains(out, u) {
					out = append(out, u)
				}
			}
		}
	}
	return out
}

// docTableUses are the dotted keys under which a parsed YAML document (v,
// at prefix) names the file want (a string resolving to it, relative to
// dir): a key's own value, a {file, columns} mapping's file, a
// from_table anywhere (a rule's, a block leaf's), a rule list's values.
// A list's items count under the list's key.
func docTableUses(v any, prefix, dir, want string) []string {
	var out []string
	switch x := v.(type) {
	case string:
		if prefix != "" && strings.HasSuffix(strings.ToLower(x), ".csv") && namesFile(x, dir, want) {
			out = append(out, prefix)
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			p := k
			if prefix != "" {
				p = prefix + "." + k
			}
			// A table named under file, from_table, table or value counts as
			// the key holding it.
			if k == "file" || k == "from_table" || k == "value" {
				p = prefix
			}
			out = append(out, docTableUses(x[k], p, dir, want)...)
		}
	case []any:
		for _, it := range x {
			out = append(out, docTableUses(it, prefix, dir, want)...)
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

// classTableUsers are the asset classes whose assumptions file names the
// table at path (a key's from_table, a rule's).
func (s *Server) classTableUsers(path string) []tableUse {
	out := []tableUse{}
	model := s.modelPath()
	if model == "" {
		return out
	}
	ps, _, err := modelAssets(s.files(), model)
	if err != nil {
		return out
	}
	want := filepath.Clean(path)
	for _, p := range ps {
		for _, c := range p.Classes {
			if c.Assumptions == "" {
				continue
			}
			file := resolve(filepath.Dir(model), c.Assumptions)
			raw, err := disk.Read(file)
			if err != nil {
				continue
			}
			var doc any
			if yaml.UnmarshalWithOptions(raw, &doc, yaml.UseOrderedMap()) != nil {
				continue
			}
			for _, key := range docTableUses(plain(doc), "", filepath.Dir(file), want) {
				if !slices.ContainsFunc(out, func(u tableUse) bool { return u.Class == c.Name && u.Key == key }) {
					label := strings.ReplaceAll(strings.ReplaceAll(key, ".", " "), "_", " ")
					if f, ok := classField(key); ok && f.Name != "" {
						label = f.Name // the class page's own label ("Default rate")
					}
					out = append(out, tableUse{Class: c.Name, Key: key, Label: label})
				}
			}
		}
	}
	return out
}

// strategyTableUsers are the keys of the model's strategy files that name
// the table at path (a spread table, VP1b), labelled as the strategy page
// labels them.
func (s *Server) strategyTableUsers(path string) []tableUse {
	out := []tableUse{}
	model := s.modelPath()
	if model == "" {
		return out
	}
	_, sts, err := modelAssets(s.files(), model)
	if err != nil {
		return out
	}
	sch, _ := schemaFor(docStrategy)
	want := filepath.Clean(path)
	for _, st := range sts {
		if st.File == "" {
			continue
		}
		file := resolve(filepath.Dir(model), st.File)
		raw, err := disk.Read(file)
		if err != nil {
			continue
		}
		var doc any
		if yaml.UnmarshalWithOptions(raw, &doc, yaml.UseOrderedMap()) != nil {
			continue
		}
		for _, key := range docTableUses(plain(doc), "", filepath.Dir(file), want) {
			label := strings.ReplaceAll(strings.ReplaceAll(key, ".", " "), "_", " ")
			if i := slices.IndexFunc(sch.Fields, func(f assumptionField) bool { return f.Key == key }); i >= 0 && sch.Fields[i].Name != "" {
				label = sch.Fields[i].Name
			}
			if !slices.ContainsFunc(out, func(u tableUse) bool { return u.Strategy == st.Name && u.Key == key }) {
				out = append(out, tableUse{Strategy: st.Name, Key: key, Label: label})
			}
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

// sensTableUsers are the run's sensitivities' liability files that name
// the table at path (a sensitivity's own copy, SN2b §5): each use's line
// says which sensitivity ("fda in lapse_up", "every product in lapse_up").
func (s *Server) sensTableUsers(path string) []tableUse {
	out := []tableUse{}
	_, ctx, err := s.sensContext()
	if err != nil || ctx.Path == "" {
		return out
	}
	list, err := runner.LoadSensitivities(ctx.Path)
	if err != nil {
		return out
	}
	want := filepath.Clean(path)
	add := func(file, where string) {
		raw, err := disk.Read(file)
		if err != nil {
			return
		}
		var doc any
		if yaml.UnmarshalWithOptions(raw, &doc, yaml.UseOrderedMap()) != nil {
			return
		}
		for _, key := range docTableUses(plain(doc), "", filepath.Dir(file), want) {
			label := strings.ReplaceAll(key, "_", " ")
			if f, ok := fieldOfPath(key); ok {
				key, label = f.Key, f.Label
			}
			out = append(out, tableUse{Line: where, Key: key, Label: label})
		}
	}
	for _, x := range list {
		if x.AllLines != "" {
			add(x.AllLines, "every product in "+x.Name)
		}
		for _, line := range x.LineOrder {
			if f := x.Lines[line]; f != "" {
				add(f, line+" in "+x.Name)
			}
		}
	}
	return out
}
