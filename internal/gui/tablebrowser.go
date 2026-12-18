package gui

// The table browser (CL4b, P26, P27): one list of the tables a user can
// choose from, in three places, each narrowing left to right (where, group,
// table; the details are the table page's own describe call, GET
// /api/table/grid): This folder (the folder an input reads from, opened
// from an input only), This model (the tables the model's documents name,
// found by the Used-by walk, tableUses, and every file under the model's
// tables/ folder, by tag: D14, a blank tag filled from its folder, D15) and
// the Library (CL4a's list, by tag). GET
// /api/tables answers it, every label, count and sentence worked out here.
// The same browser is the Tables view (no input behind it: This model and
// the Library). Nothing here writes a file: using a library table is POST
// /api/library/use.

import (
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/modeltables"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The browser's places.
const (
	placeFolder  = "folder"
	placeShaped  = "shaped"
	placeModel   = "model"
	placeLibrary = "library"
)

// The browser's words, the page shows them as given.
var browserWords = map[string]string{
	"use_library":  "Using it puts a copy in this model's tables folder.",
	"used_none":    "Nothing in this model yet",
	"own_only":     "This input keeps its table in the assumptions file: start a New table.",
	"pick":         "Pick a table to see it here.",
	"no_results":   "No table matches.",
	"no_page":      "Nothing in this model names this table, so no page opens it yet.",
	"elsewhere":    "None of the places that use it has a page that opens this table, so it is changed in its file.",
	"read_only":    "A shipped table is read only here. Add it to this model to change the model's copy.",
	"search_place": "Search every table",
	// XL2b: Re-import from a workbook….
	"reimport_pick": "Bring in the next version of the workbook these tables came from. Its tables are matched by name.",
	"reimport_none": "No table in this model records a workbook it was imported from. Bring tables in with Import from Excel… first.",
}

// The small labels a table's row may carry (besides its kind's words).
const (
	smallNow      = "In use here"
	smallInModel  = "In this model"
	smallNotUsed  = "Not used"
	smallNotFound = "File not found"
)

// browserTable is one table as the browser lists it in a place.
type browserTable struct {
	Place string `json:"place"`
	Group string `json:"group"`
	// Path is the file (absolute) for a folder's or the model's table, the
	// path under tables/ for a library table.
	Path string `json:"path"`
	// Name is the header's name, else the file's name (Mono).
	Name     string `json:"name"`
	Mono     bool   `json:"mono,omitempty"`
	FileName string `json:"file_name"`
	// Small is the row's small label: its kind's words, or one of the
	// facts (In use here, In this model, Not used, File not found).
	Small     string `json:"small,omitempty"`
	Kind      string `json:"kind"`
	KindLabel string `json:"kind_label"`
	For       string `json:"for,omitempty"`
	// Tagged is the kind and what it is for, in words ("Mortality, life").
	Tagged string `json:"tagged"`
	// Where is the details' second line: the header's source, else the
	// file's path (from the model's folder where it is in it).
	Where string `json:"where"`
	// Found is where a search result is ("Library › Mortality › Life").
	Found   string `json:"found"`
	Missing bool   `json:"missing,omitempty"`
	Now     bool   `json:"now,omitempty"`
	// InModel: a library table the model has a copy of (File).
	InModel bool   `json:"in_model,omitempty"`
	File    string `json:"file,omitempty"`
	// Folder is the model's table's folder (its path from the model's
	// folder), for the details when Where is its source ("" otherwise:
	// Where shows the path).
	Folder string `json:"folder,omitempty"`
	// Uses is how many places use it; Shared the sentence said before
	// changing a table used in more than one.
	Uses   int    `json:"uses"`
	Shared string `json:"shared,omitempty"`
	// Search is what the search box matches: name, file name, tags,
	// source, lower case.
	Search string `json:"search"`
}

// browserGroup is one entry of the Group column: a heading (a kind with
// what its tables are for under it, not chosen itself) or a group (Sub:
// under a heading).
type browserGroup struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Heading bool   `json:"heading,omitempty"`
	Sub     bool   `json:"sub,omitempty"`
	Mono    bool   `json:"mono,omitempty"`
}

// browserPlace is one entry of the Where column, its groups and tables.
type browserPlace struct {
	ID     string         `json:"id"`
	Label  string         `json:"label"`
	Groups []browserGroup `json:"groups"`
	Tables []browserTable `json:"tables"`
	// Empty is what the Table column says when the place has no table.
	Empty string `json:"empty,omitempty"`
}

// browserOpen is what the browser opens on.
type browserOpen struct {
	Place string `json:"place"`
	Group string `json:"group"`
	Path  string `json:"path,omitempty"`
}

// browserResp is GET /api/tables' answer.
type browserResp struct {
	Places []browserPlace `json:"places"`
	Open   browserOpen    `json:"open"`
	Counts string         `json:"counts"`
	// For is the input's place in words, the sheet's head beside "Choose
	// a table" ("Term 20 › Mortality table"; "" for none).
	For   string            `json:"for,omitempty"`
	Kind  string            `json:"kind,omitempty"`
	Model bool              `json:"model"`
	Words map[string]string `json:"words"`
	Kinds []libraryKind     `json:"kinds"`
	// Workbooks are the workbooks the model's tables record as their
	// source (the Tables view's Re-import from a workbook… lists them,
	// D9).
	Workbooks []modeltables.WorkbookSource `json:"workbooks,omitempty"`
}

// tablesBrowse answers GET /api/tables?folder=&cur=&key=&view=: the
// browser's places for an input (folder: the folder it reads from; cur: the
// file it names now, absolute; key: its key, whose declared kind leads the
// Library and whose declared shape lists the model's tables of that shape
// in This folder's place) or, with view=1, for the Tables view (This model
// and the Library).
func (s *Server) tablesBrowse(r *http.Request) (any, error) {
	q := r.URL.Query()
	view := q.Get("view") == "1"
	folder := strings.TrimSpace(q.Get("folder"))
	cur := strings.TrimSpace(q.Get("cur"))
	if cur != "" {
		cur = filepath.Clean(cur)
	}
	key := strings.TrimSpace(q.Get("key"))
	kind := ""
	if f, ok := fieldOfPath(key); ok && key != "" {
		kind = f.TableKind
	}
	root := s.libraryRoot()
	resp := browserResp{Places: []browserPlace{}, Kind: kind, Model: root != "", Words: browserWords, Kinds: tableKindChoices()}
	model := s.modelTables(root, cur)
	lib := libraryPlace(library(), root, cur, kind, s.files())
	if !view {
		if shaped, ok := s.shapedFiles(key, folder); ok {
			resp.Places = append(resp.Places, shapedPlace(shaped, root, cur, model))
		} else if folder != "" {
			resp.Places = append(resp.Places, folderPlace(folder, root, cur, model))
		}
	}
	resp.Places = append(resp.Places, model, lib)
	nm, nl := len(model.Tables), len(lib.Tables)
	resp.Counts = strconv.Itoa(nm) + " " + plural(nm, "table", "tables") + " in this model, " + strconv.Itoa(nl) + " in the library"
	resp.Open = openOn(resp.Places, cur, kind)
	if view {
		// The Tables view opens on This model (item 4), however few
		// tables it has.
		resp.Open = browserOpen{Place: placeModel}
		if len(model.Tables) > 0 {
			resp.Open.Group = model.Tables[0].Group
		}
		if root != "" {
			listed := make([]modeltables.ModelTable, 0, len(model.Tables))
			for _, t := range model.Tables {
				listed = append(listed, modeltables.ModelTable{File: t.Path})
			}
			resp.Workbooks = modeltables.Workbooks(s.files(), root, listed)
		}
	}
	resp.For = s.inputWords(key, strings.TrimSpace(q.Get("line")), strings.TrimSpace(q.Get("class")))
	return resp, nil
}

// inputWords is an input's place in words: its product's line or asset
// class and its label there ("Term 20 › Mortality table"), else its label
// alone; "" for no key.
func (s *Server) inputWords(key, line, class string) string {
	if key == "" {
		return ""
	}
	if class != "" {
		if f, ok := classField(key); ok && f.Name != "" {
			return class + " › " + f.Name
		}
		return class
	}
	f, ok := fieldOfPath(key)
	label := ""
	if ok {
		label = f.Label
	}
	if line == "" {
		return label
	}
	if lines, err := s.parsed.projectionLines(s.modelPath()); err == nil && ok {
		for _, l := range lines {
			if l.Name == line {
				label = l.layoutLabel(f)
			}
		}
	}
	if label == "" {
		return line
	}
	return line + " › " + label
}

// sharedWords is what the Tables view says before a change to a table used
// in n places (more than one): "A change here applies to all four places
// that use this table."
func sharedWords(n int) string {
	if n < 2 {
		return ""
	}
	if n == 2 {
		return "A change here applies to both places that use this table."
	}
	return "A change here applies to all " + countWord(n) + " places that use this table."
}

// taggedWords is a kind and what it is for, in words ("Mortality, life").
func taggedWords(kindLabel, forWords string) string {
	if forWords == "" {
		return kindLabel
	}
	return kindLabel + ", " + forWords
}

// searchWords is what the search matches of a table, lower case.
func searchWords(parts ...string) string {
	return strings.ToLower(strings.Join(parts, " "))
}

// folderLabel is a folder as the browser names it: its path from the
// model's folder root, else its own path (a folder outside the model).
func folderLabel(root, dir string) string {
	if root != "" {
		if rel, err := filepath.Rel(root, dir); err == nil && !strings.HasPrefix(rel, "..") {
			if rel == "." {
				return filepath.Base(root)
			}
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(dir)
}

// modelTableMeta is what a file's header lines say (nothing for a file not
// on the disk, or with no header).
func modelTableMeta(files Files, p string) (yamlx.TableMetadata, bool) {
	f, err := files.Open(p)
	if err != nil {
		return yamlx.TableMetadata{}, false
	}
	defer f.Close()
	m, _ := yamlx.ReadTableMetadata(f)
	return m, true
}

// modelTables is This model: every table the model's documents name (the
// Used-by walk, tableUses: inputs, treaties, sensitivities, reserve bases
// and valuations) and every CSV file under its tables/ folder, each once,
// grouped by tag as the Library is (D14; a blank tag filled from the file's
// folder under tables/, modeltables.EffectiveTags), with the count of the
// places that use it (the same places Used by lists). A named file not on
// the disk is listed with "File not found"; a file nothing names "Not
// used". cur is the file the input names now.
func (s *Server) modelTables(root, cur string) browserPlace {
	pl := browserPlace{ID: placeModel, Label: "This model", Groups: []browserGroup{}, Tables: []browserTable{}, Empty: "This model has no tables yet."}
	if root == "" {
		pl.Empty = "No model is open."
		return pl
	}
	files := s.files()
	order, unnamed, all := s.modelTableFiles(root)
	uses := map[string]int{}
	for p, us := range all {
		uses[p] = len(us)
	}
	add := func(p string, n int, notUsed bool) {
		t := browserTable{Place: placeModel, Path: p, FileName: filepath.Base(p), Uses: n}
		m, ok := modelTableMeta(files, p)
		t.Missing = !ok
		tags := modeltables.EffectiveTags(root, p, m)
		t.Kind = tags.Kind
		t.KindLabel = tableKindLabels[t.Kind]
		t.For = tags.For
		t.Tagged = taggedWords(t.KindLabel, t.For)
		t.Name, t.Mono = m.Name, m.Name == ""
		if t.Mono {
			t.Name = t.FileName
		}
		rel := folderLabel(root, p)
		folder := folderLabel(root, filepath.Dir(p))
		t.Where = rel
		if m.Source != "" {
			// The folder moves to the details when the source takes
			// the Where line (D14).
			t.Where, t.Folder = m.Source, folder
		}
		t.Now = cur != "" && p == cur
		switch {
		case t.Missing:
			t.Small = smallNotFound
		case t.Now:
			t.Small = smallNow
		case notUsed:
			t.Small = smallNotUsed
		default:
			t.Small = t.KindLabel
		}
		t.Shared = sharedWords(n)
		t.Search = searchWords(t.Name, t.FileName, t.KindLabel, t.For, m.Source, folder)
		pl.Tables = append(pl.Tables, t)
	}
	for _, p := range order {
		add(p, uses[p], false)
	}
	for _, p := range unnamed {
		add(p, uses[p], uses[p] == 0)
	}
	// By tag, as the Library (D14): each kind, under it what its tables
	// are for (in the order of their words), Other last; in a group, by
	// name.
	sort.SliceStable(pl.Tables, func(i, j int) bool {
		a, b := pl.Tables[i], pl.Tables[j]
		if fa, fb := strings.ToLower(a.For), strings.ToLower(b.For); fa != fb {
			return fa < fb
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	items := make([]tagItem, len(pl.Tables))
	for i, t := range pl.Tables {
		items[i] = tagItem{Kind: t.Kind, For: t.For}
	}
	groups, ranked, groupOf, foundOf := tagGroups(items, "")
	pl.Groups = groups
	byTag := make([]browserTable, 0, len(pl.Tables))
	for _, i := range ranked {
		t := pl.Tables[i]
		t.Group, t.Found = groupOf[i], "This model › "+foundOf[i]
		byTag = append(byTag, t)
	}
	pl.Tables = byTag
	return pl
}

// modelTableFiles are This model's files (modelTables' rows): the files
// the model's documents name (the Used-by walk, tableUses), each once in
// the walk's order, then every CSV under its tables/ folder no document
// names; with the places that use each (uses, by file: every use the walk
// finds, the scan of the model's other YAML files included).
func (s *Server) modelTableFiles(root string) (named, unnamed []string, uses map[string][]tableUse) {
	uses = map[string][]tableUse{}
	listed := map[string]bool{}
	for _, u := range s.tableUses(func(string) bool { return true }) {
		// A file only the scan of other YAML files finds (an in-force
		// file, a scenario file) is listed only when it is under tables/.
		if !u.generic && !listed[u.Path] {
			listed[u.Path] = true
			named = append(named, u.Path)
		}
		uses[u.Path] = append(uses[u.Path], u)
	}
	for _, p := range modeltables.TableFiles(s.files().ReadDir, root) {
		if !listed[p] {
			unnamed = append(unnamed, p)
		}
	}
	return named, unnamed, uses
}

// folderPlace is This folder: the CSV files in the folder an input reads
// from (the model's own row for each where it has one).
func folderPlace(folder, root, cur string, model browserPlace) browserPlace {
	label := folderLabel(root, folder)
	pl := browserPlace{ID: placeFolder, Label: "This folder", Groups: []browserGroup{{ID: label, Label: label, Mono: true}}, Tables: []browserTable{}, Empty: "No tables in this folder."}
	des, err := disk.ReadDir(folder)
	if err != nil {
		return pl
	}
	for _, de := range des {
		if de.IsDir() || !strings.EqualFold(filepath.Ext(de.Name()), ".csv") || strings.HasPrefix(de.Name(), ".") {
			continue
		}
		p := filepath.Join(folder, de.Name())
		pl.Tables = append(pl.Tables, listedTable(placeFolder, label, "This folder", p, cur, model))
	}
	sort.SliceStable(pl.Tables, func(i, j int) bool { return strings.ToLower(pl.Tables[i].Name) < strings.ToLower(pl.Tables[j].Name) })
	return pl
}

// shapedPlace is an input of a declared shape's first place (UP1c): the
// model's tables of that shape, by folder.
func shapedPlace(files []shapedTableFile, root, cur string, model browserPlace) browserPlace {
	pl := browserPlace{ID: placeShaped, Label: "Tables of this kind", Groups: []browserGroup{}, Tables: []browserTable{}, Empty: "No tables of this kind in the model yet."}
	for _, f := range files {
		g := folderLabel(root, filepath.Dir(f.Path))
		pl.Tables = append(pl.Tables, listedTable(placeShaped, g, "Tables of this kind › "+g, f.Path, cur, model))
		if !slices.ContainsFunc(pl.Groups, func(x browserGroup) bool { return x.ID == g }) {
			pl.Groups = append(pl.Groups, browserGroup{ID: g, Label: g, Mono: true})
		}
	}
	return pl
}

// listedTable is a file of This folder or of an input's shape: the model's
// row for it where This model lists it, else its own header's.
func listedTable(place, group, found, p, cur string, model browserPlace) browserTable {
	if i := slices.IndexFunc(model.Tables, func(t browserTable) bool { return t.Path == p }); i >= 0 {
		t := model.Tables[i]
		t.Place, t.Group, t.Found = place, group, found
		return t
	}
	t := browserTable{Place: place, Group: group, Path: p, FileName: filepath.Base(p), Found: found}
	m, _ := modelTableMeta(disk, p)
	t.Kind = m.KindOrOther()
	t.KindLabel = tableKindLabels[t.Kind]
	t.For = m.For
	t.Tagged = taggedWords(t.KindLabel, m.For)
	t.Name, t.Mono = m.Name, m.Name == ""
	if t.Mono {
		t.Name = t.FileName
	}
	t.Where = filepath.ToSlash(p)
	if m.Source != "" {
		t.Where = m.Source
	}
	t.Now = cur != "" && p == cur
	t.Small = t.KindLabel
	if t.Now {
		t.Small = smallNow
	}
	t.Search = searchWords(t.Name, t.FileName, t.KindLabel, t.For, m.Source)
	return t
}

// libraryGroupID is a library group's id: a kind, or a kind and what its
// tables are for ("" for its Other).
func libraryGroupID(kind string, forWords *string) string {
	if forWords == nil {
		return "kind:" + kind
	}
	return "kind:" + kind + "/for:" + strings.ToLower(*forWords)
}

// tagItem is a table's tags, as tagGroups groups it.
type tagItem struct{ Kind, For string }

// tagGroups groups tables by tag, as the Library and This model show them:
// each kind in CL4a's order (Other last; first, a kind, leading), a kind
// whose tables say what they are for a heading over each "for" (in the
// tables' order) and its Other last (the tables with no "for"). It gives
// the groups, the tables' indexes in the order they are listed (kind by
// kind, each kind's in the tables' order), and each table's group and
// where it is under the place ("Mortality › Life").
func tagGroups(items []tagItem, first string) (groups []browserGroup, order []int, groupOf, foundOf []string) {
	groups = []browserGroup{}
	groupOf, foundOf = make([]string, len(items)), make([]string, len(items))
	kinds := slices.Clone(yamlx.TableKinds)
	if i := slices.Index(kinds, first); i > 0 {
		kinds = append([]string{first}, slices.Delete(kinds, i, i+1)...)
	}
	for _, k := range kinds {
		var fors []string
		other, seen := false, false
		for _, t := range items {
			if t.Kind != k {
				continue
			}
			seen = true
			if t.For == "" {
				other = true
			} else if !slices.ContainsFunc(fors, func(f string) bool { return strings.EqualFold(f, t.For) }) {
				fors = append(fors, t.For)
			}
		}
		if !seen {
			continue
		}
		label := tableKindLabels[k]
		if len(fors) == 0 {
			groups = append(groups, browserGroup{ID: libraryGroupID(k, nil), Label: label})
		} else {
			groups = append(groups, browserGroup{ID: "head:" + k, Label: label, Heading: true})
			for _, f := range fors {
				groups = append(groups, browserGroup{ID: libraryGroupID(k, &f), Label: upperFirst(f), Sub: true})
			}
			if other {
				none := ""
				groups = append(groups, browserGroup{ID: libraryGroupID(k, &none), Label: tableKindLabels[yamlx.TableKindOther], Sub: true})
			}
		}
		for i, t := range items {
			if t.Kind != k {
				continue
			}
			g := libraryGroupID(k, nil)
			found := label
			if len(fors) > 0 {
				f := t.For
				g = libraryGroupID(k, &f)
				if f == "" {
					found += " › " + tableKindLabels[yamlx.TableKindOther]
				} else {
					found += " › " + upperFirst(f)
				}
			}
			order = append(order, i)
			groupOf[i], foundOf[i] = g, found
		}
	}
	return groups, order, groupOf, foundOf
}

// libraryPlace is the Library by tag (tagGroups). A table with no kind is
// under Other.
func libraryPlace(lib []libraryTable, root, cur, first string, files Files) browserPlace {
	pl := browserPlace{ID: placeLibrary, Label: "Library", Groups: []browserGroup{}, Tables: []browserTable{}}
	items := make([]tagItem, len(lib))
	for i, t := range lib {
		items[i] = tagItem{Kind: t.Kind, For: t.For}
	}
	groups, order, groupOf, foundOf := tagGroups(items, first)
	pl.Groups = groups
	for _, i := range order {
		t := lib[i]
		e := browserTable{Place: placeLibrary, Group: groupOf[i], Path: t.Path, Name: t.Name, FileName: filepath.Base(t.Path), Kind: t.Kind, KindLabel: t.KindLabel,
			For: t.For, Tagged: taggedWords(t.KindLabel, t.For), Where: t.Source, Found: "Library › " + foundOf[i], Search: searchWords(t.Name, filepath.Base(t.Path), t.KindLabel, t.For, t.Source)}
		if e.Where == "" {
			e.Where = t.Path
		}
		if root != "" {
			copyAt := libraryCopyPath(root, t.Path)
			if fi, err := files.Stat(copyAt); err == nil && fi.Mode().IsRegular() {
				e.InModel, e.File = true, copyAt
				e.Small = smallInModel
			}
			if cur != "" && copyAt == cur {
				e.Now, e.Small = true, smallNow
			}
		}
		pl.Tables = append(pl.Tables, e)
	}
	return pl
}

// openOn is what the browser opens on: the table the input names now (in
// the first place that lists it); with none, the first place with a table
// among This folder (or an input's shape) and This model, else the Library
// (on the input's declared kind's first group, else its first group).
func openOn(places []browserPlace, cur, kind string) browserOpen {
	if cur != "" {
		for _, p := range places {
			for _, t := range p.Tables {
				if t.Now {
					return browserOpen{Place: p.ID, Group: t.Group, Path: t.Path}
				}
			}
		}
	}
	for _, p := range places {
		if p.ID == placeLibrary {
			continue
		}
		if len(p.Tables) > 0 {
			return browserOpen{Place: p.ID, Group: p.Tables[0].Group}
		}
	}
	for _, p := range places {
		if p.ID != placeLibrary {
			continue
		}
		for _, g := range p.Groups {
			if !g.Heading && (kind == "" || strings.HasPrefix(g.ID, "kind:"+kind)) {
				return browserOpen{Place: p.ID, Group: g.ID}
			}
		}
		for _, g := range p.Groups {
			if !g.Heading {
				return browserOpen{Place: p.ID, Group: g.ID}
			}
		}
	}
	return browserOpen{Place: placeModel}
}
