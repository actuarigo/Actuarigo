package gui

// The places beyond the inputs' pages where a model names a table (CL4b
// review 1): its reserve and nonforfeiture bases (each line's, and each
// projection's run file's) and its valuations (the model's valuations:
// list, each valuation file and the files it names: its settings' and
// at_close's asset rules, market data, overlays), followed through every
// YAML file they link, and, for a table no walk reaches, the model's other
// YAML files (tableFallbackUses). Each is a place of tableUses, so This
// model's rows, the browser's Used by, the shared sentence and the table
// page's Used by line read one set of places. A close is never read: the
// walks never enter a valuation's closes folder, a run's output folder or
// the run store, known from the folders' names and the run files alone
// (tableSkip), nothing inside them opened.

import (
	"io/fs"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/modeltables"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/goccy/go-yaml"
)

// tableSkip is what the table walks never enter (modeltables.Skip), worked
// out once per request without opening anything inside: the open model's
// run store and its run files' output folders, and, as the valuation walk
// reaches them, the valuations' closes folders.
func (s *Server) tableSkip() *modeltables.Skip {
	return modeltables.NewSkip(s.walkReader(), s.openModelPath(), s.modelPath())
}

// walkReader is what the table walks read through (modeltables.Reader):
// the server's Files, its parse cache and its cached YAML trees.
func (s *Server) walkReader() modeltables.Reader { return walkReader{s} }

type walkReader struct{ s *Server }

func (w walkReader) Read(path string) ([]byte, error)          { return w.s.files().Read(path) }
func (w walkReader) ReadDir(dir string) ([]fs.DirEntry, error) { return w.s.files().ReadDir(dir) }
func (w walkReader) Exists(path string) bool                   { return w.s.files().Exists(path) }
func (w walkReader) Doc(path string) (any, bool)               { return tableDoc(w.s.files(), path) }
func (w walkReader) ExtendsChain(path string) []string         { return extendsChain(&w.s.parsed, path) }
func (w walkReader) ProjectionChain(path string) []string {
	return projectionChain(w.s.files(), path)
}

func (w walkReader) Lines(path string) ([]modeltables.Line, error) {
	lines, err := w.s.parsed.projectionLines(path)
	out := make([]modeltables.Line, len(lines))
	for i, l := range lines {
		out[i] = modeltables.Line{Name: l.Name, Product: l.Product, Assumptions: l.Assumptions, StatutoryBasis: l.StatutoryBasis, Nonforfeiture: l.Nonforfeiture, Reinsurance: l.Reinsurance}
	}
	return out, err
}

// tableDoc is a YAML file parsed for its table links (plain maps and
// lists), as of its modification time (cachedRead): the walks read each
// file once until it changes. The tree is shared: callers only read it.
func tableDoc(files Files, path string) (any, bool) {
	return cachedRead(files, "tabledoc", path, func(raw []byte) (any, error) {
		var doc any
		if err := yamlx.Unmarshal(raw, &doc, yaml.UseOrderedMap()); err != nil {
			return nil, err
		}
		return plain(doc), nil
	})
}

// placeUsesOf are a place walk's links (modeltables.ReserveLinks,
// ValuationLinks) that keep takes, each in words: owner (the place's
// words) › its label, a file reached through another (a prudent
// estimate's liability file, a market file) named between, the asset
// rules' rows saying themselves; href is the place's page.
func placeUsesOf(links []modeltables.Link, keep func(string) bool, owner func(modeltables.Link) string, href func(modeltables.Link) string) []tableUse {
	var out []tableUse
	for _, ln := range links {
		if !keep(ln.Path) {
			continue
		}
		label, kind := placeLabel(ln.Key, ln.Overlay)
		words := owner(ln) + " › " + label
		if ln.Depth > 0 && !ln.Overlay {
			words = owner(ln) + " › " + filepath.Base(ln.File) + " › " + label
		}
		u := tableUse{Key: ln.Key, Label: label, Path: ln.Path, Words: words, Href: href(ln)}
		if ln.Overlay && kind {
			u.TableHref = "#/doc/" + string(docAssetOverlay) + "/" + url.PathEscape(ln.File) + "/table:" + ln.Key
		}
		if !slices.ContainsFunc(out, func(x tableUse) bool { return x.Words == u.Words && x.Path == u.Path }) {
			out = append(out, u)
		}
	}
	return out
}

// placeLabel is a key's label where a page names it: an asset rules
// file's field (kind: the schema has it, so its table page opens), a
// liability field's, a valuation's, market's or statements file's (the
// fixed earned rate's table); else the key in words.
func placeLabel(key string, overlay bool) (string, bool) {
	kinds := []docKind{docValuation, docMarket, docFinancials}
	if overlay {
		kinds = []docKind{docAssetOverlay}
	} else if f, ok := fieldOfPath(key); ok && f.Label != "" {
		return f.Label, false
	}
	for _, k := range kinds {
		sch, err := schemaFor(k)
		if err != nil {
			continue
		}
		for p := key; p != ""; {
			if i := slices.IndexFunc(sch.Fields, func(f assumptionField) bool { return f.Key == p }); i >= 0 {
				if n := sch.Fields[i].Name; n != "" {
					return n, p == key
				}
				if n := sch.Fields[i].Label; n != "" {
					return n, p == key
				}
			}
			j := strings.LastIndexByte(p, '.')
			if j < 0 {
				break
			}
			p = p[:j]
		}
	}
	return upperFirst(strings.ReplaceAll(strings.ReplaceAll(key, ".", " "), "_", " ")), false
}

// reserveTableUses are the tables the model's reserve and nonforfeiture
// bases name: each line's legacy US statutory settings file and
// nonforfeiture basis, and each projection's run file's nonforfeiture
// basis. A legacy settings file's tables are a place of each product
// naming it, in the model's order ("term › Legacy US statutory
// settings"), on that product's Settings file row (Valuation settings,
// reserverows.js); a nonforfeiture basis's ("Nonforfeiture basis
// nf.yaml › …") on Liabilities' Nonforfeiture basis row.
func (s *Server) reserveTableUses(keep func(string) bool, sk *modeltables.Skip) []tableUse {
	model := s.modelPath()
	if model == "" {
		return nil
	}
	nfRoute := fieldRoute(nonforfeitureRow.route, nonforfeitureRow.id)
	// The products naming each settings file, by the name its places
	// carry (the file's base name), in the model's order.
	settingsOf := map[string][]string{}
	if lines, err := s.parsed.projectionLines(model); err == nil {
		for _, l := range lines {
			if p := strings.TrimSpace(l.StatutoryBasis); p != "" && p != "none" {
				n := filepath.Base(resolve(filepath.Dir(model), p))
				if !slices.Contains(settingsOf[n], l.Name) {
					settingsOf[n] = append(settingsOf[n], l.Name)
				}
			}
		}
	}
	h := settingsRow("statutory-basis")
	var out []tableUse
	add := func(u tableUse) {
		if !slices.ContainsFunc(out, func(x tableUse) bool { return x.Words == u.Words && x.Path == u.Path }) {
			out = append(out, u)
		}
	}
	for _, ln := range modeltables.ReserveLinks(s.walkReader(), model, sk) {
		if !keep(ln.Path) {
			continue
		}
		if ln.Place == modeltables.PlaceNonforfeiture {
			for _, u := range placeUsesOf([]modeltables.Link{ln}, keep, func(ln modeltables.Link) string { return "Nonforfeiture basis " + ln.Name },
				func(modeltables.Link) string { return nfRoute }) {
				add(u)
			}
			continue
		}
		for _, line := range settingsOf[ln.Name] {
			add(tableUse{Key: ln.Key, Label: legacySettingsPlace, Path: ln.Path, Words: line + " › " + legacySettingsPlace,
				Href: fieldRoute("#/product/"+url.PathEscape(line)+"/"+h.section, h.id)})
		}
	}
	return out
}

// legacySettingsPlace is a legacy US statutory settings file's place on
// the product naming it.
const legacySettingsPlace = "Legacy US statutory settings"

// valuationTableUses are the tables the model's valuations name: each
// valuation file (its settings and at_close entries) and every file it
// links (asset rules, market data, overlays), each use a place of the
// valuation, on its page, the valuation named as its pages name it
// (valuationLabel). A curve a close's curves file names is a place
// of that close, by its date, and of each curve row reading it, in the
// row's words ("IFRS 17 › the 2026-03-31 close › Current discount curve",
// on Scenarios and rates). No close is read.
func (s *Server) valuationTableUses(keep func(string) bool, sk *modeltables.Skip) []tableUse {
	model := s.modelPath()
	if model == "" {
		return nil
	}
	links := modeltables.ValuationLinks(s.walkReader(), model, sk)
	if !slices.ContainsFunc(links, func(ln modeltables.Link) bool { return keep(ln.Path) }) {
		return nil
	}
	vals := map[string]*valuationWords{}
	for _, v := range modeltables.Valuations(s.walkReader(), model) {
		vals[v.Name] = s.valuationWordsOf(v)
	}
	label := func(ln modeltables.Link) string {
		if w := vals[ln.Name]; w != nil {
			return w.label
		}
		return ln.Name
	}
	page := func(ln modeltables.Link) string { return "#/valuation/" + url.PathEscape(ln.Name) }
	// A place no branch below finds a row for opens the row that names
	// its key, landed on it (valuationUseHref).
	landed := func(ln modeltables.Link) string {
		basis := ""
		if w := vals[ln.Name]; w != nil {
			basis = w.basis
		}
		return valuationUseHref(ln.Name, basis, ln.Key)
	}
	var out []tableUse
	add := func(u tableUse) {
		if !slices.ContainsFunc(out, func(x tableUse) bool { return x.Words == u.Words && x.Path == u.Path }) {
			out = append(out, u)
		}
	}
	for _, ln := range links {
		if !keep(ln.Path) {
			continue
		}
		if w := vals[ln.Name]; w != nil && ln.Key == "curves" && !ln.Overlay {
			if dates := w.closesOf[filepath.Clean(ln.File)]; len(dates) > 0 {
				for _, d := range dates {
					rows := s.curveRowsOf(w, ln, d)
					if len(rows) == 0 {
						l, _ := placeLabel(ln.Key, false)
						add(tableUse{Key: ln.Key, Label: l, Path: ln.Path, Words: w.label + " › the " + d + " close › " + l,
							Href: page(ln) + "/" + vsecScenarios})
					}
					for _, h := range rows {
						add(tableUse{Key: ln.Key, Label: h.Label, Path: ln.Path, Words: w.label + " › the " + d + " close › " + h.Label,
							Href: valuationHomeHref(ln.Name, h)})
					}
				}
				continue
			}
		}
		// A file the valuation reaches through another (a prudent
		// estimate's liability file): the row that names it, in the
		// page's words, never the file's name.
		if w := vals[ln.Name]; w != nil && ln.Depth > 0 && !ln.Overlay {
			l, _ := placeLabel(ln.Key, false)
			u := tableUse{Key: ln.Key, Label: l, Path: ln.Path, Words: w.label + " › " + l, Href: page(ln)}
			if p, ok := w.linked[filepath.Clean(ln.File)]; ok {
				u.Words, u.Href = w.label+" › "+p.words+" › "+l, p.href
			}
			add(u)
			continue
		}
		// A table the valuation's own file names on a row of its page:
		// the row's label and section.
		// A close's own entry (at_close.<date>.<key>): that close, by its
		// date, then the row.
		if w := vals[ln.Name]; w != nil && ln.Depth == 0 && !ln.Overlay {
			key, at := ln.Key, ""
			if parts := strings.SplitN(key, ".", 3); len(parts) == 3 && parts[0] == "at_close" {
				key, at = parts[2], "the "+parts[1]+" close › "
			}
			homes := valuationHomesFor(w.basis)
			if i := slices.IndexFunc(homes, func(h valuationHome) bool { return h.Key == key && h.Label != "" }); i >= 0 {
				add(tableUse{Key: ln.Key, Label: homes[i].Label, Path: ln.Path, Words: w.label + " › " + at + homes[i].Label, Href: valuationHomeHref(ln.Name, homes[i])})
				continue
			}
			if at != "" {
				l, _ := placeLabel(key, false)
				add(tableUse{Key: ln.Key, Label: l, Path: ln.Path, Words: w.label + " › " + at + l, Href: page(ln)})
				continue
			}
		}
		for _, u := range placeUsesOf([]modeltables.Link{ln}, keep, label, landed) {
			// An asset rules file's table on a row of Assets or
			// Reinvestment: the row's label; its table page stays the
			// rules file's.
			// A key no row shows that is written with a close table row
			// (closeTablesWrittenWith) is that row: one place.
			if w := vals[ln.Name]; w != nil && ln.Overlay {
				row := func(key string) int {
					return slices.IndexFunc(valuationHomesFor(w.basis), func(h valuationHome) bool {
						return (h.In == vinRules || h.In == vinCloseTable) && h.Key == key && h.Label != ""
					})
				}
				i := row(ln.Key)
				if with, ok := closeTablesWrittenWith[ln.Key]; ok && i < 0 {
					if i = row(with); i >= 0 {
						u.Key = with
						if u.TableHref != "" {
							u.TableHref = strings.TrimSuffix(u.TableHref, ln.Key) + with
						}
					}
				}
				if i >= 0 {
					h := valuationHomesFor(w.basis)[i]
					u.Label, u.Words, u.Href = h.Label, w.label+" › "+h.Label, valuationHomeHref(ln.Name, h)
				}
			}
			add(u)
		}
	}
	return out
}

// linkedRowPlace is a file a valuation reaches through a row of its page: the
// row's words ("Prudent-estimate assumptions › us_term") and the row on its page.
type linkedRowPlace struct{ words, href string }

// valuationWords are what Used by reads of a valuation: its label as its
// pages write it, its file read (nil when it cannot be), its basis, and
// the closes whose at_close entry names each curves file (by its clean
// path), in date order.
type valuationWords struct {
	label    string
	basis    string
	setup    *reporting.Setup
	closesOf map[string][]string
	// linked are the files a row of the page names that name tables in
	// turn (a sensitivity row's file and each line's file in it), by clean
	// path.
	linked map[string]linkedRowPlace
}

func (s *Server) valuationWordsOf(v modeltables.Valuation) *valuationWords {
	w := &valuationWords{label: valuationLabel(v.Name, ""), closesOf: map[string][]string{}, linked: map[string]linkedRowPlace{}}
	defer s.linkedRows(v, w)
	setup, _, err := reporting.ReadSetup(v.File, v.Name)
	if err != nil {
		return w
	}
	w.setup, w.basis = &setup, setup.Basis()
	w.label = valuationLabel(v.Name, w.basis)
	for _, d := range slices.Sorted(maps.Keys(setup.AtClose)) {
		if p, _ := setup.AtClose[d][reporting.MarketKey].(string); strings.TrimSpace(p) != "" {
			f := filepath.Clean(resolve(filepath.Dir(v.File), strings.TrimSpace(p)))
			w.closesOf[f] = append(w.closesOf[f], d)
		}
	}
	return w
}

// linkedRows fills w.linked: for each sensitivity row of the valuation's
// basis (the prudent estimate) whose key names a file, that file in the
// row's label, and each line's liability file in it in the row's label and
// the line's name.
func (s *Server) linkedRows(v modeltables.Valuation, w *valuationWords) {
	file, _ := tableDoc(s.files(), v.File)
	doc, _ := file.(map[string]any)
	if doc == nil {
		return
	}
	for _, h := range valuationHomesFor(w.basis) {
		if h.Kind != vkSensitivity {
			continue
		}
		p, _ := lookupPath(doc, h.Key).(string)
		if l := strings.ToLower(strings.TrimSpace(p)); !strings.HasSuffix(l, ".yaml") && !strings.HasSuffix(l, ".yml") {
			continue
		}
		sens := filepath.Clean(resolve(filepath.Dir(v.File), strings.TrimSpace(p)))
		w.linked[sens] = linkedRowPlace{h.Label, valuationHomeHref(v.Name, h)}
		sd, _ := tableDoc(s.files(), sens)
		sm, _ := sd.(map[string]any)
		list, _ := sm["sensitivities"].([]any)
		for _, it := range list {
			m, _ := it.(map[string]any)
			lines, _ := m["lines"].(map[string]any)
			for _, line := range slices.Sorted(maps.Keys(lines)) {
				if f, _ := lines[line].(string); strings.TrimSpace(f) != "" {
					lf := filepath.Clean(resolve(filepath.Dir(sens), strings.TrimSpace(f)))
					if _, ok := w.linked[lf]; !ok {
						w.linked[lf] = linkedRowPlace{h.Label + " › " + line, valuationHomeHref(v.Name, h)}
					}
				}
			}
		}
	}
}

// curveRowsOf are the curve rows of valuation w that, at the
// close on date, read a curve the curves file ln.File names with the table
// ln.Path: each curve setting naming it (the close's own value, else the
// standing one) and each curve a key of the valuation's file names
// (NamedBy). None when no row names it: the caller says the curves file's
// place ("Curves").
func (s *Server) curveRowsOf(w *valuationWords, ln modeltables.Link, date string) []valuationHome {
	if w.setup == nil {
		return nil
	}
	doc, err := s.mergedDoc(ln.File)
	if err != nil || doc == nil {
		return nil
	}
	list, _ := doc["curves"].([]any)
	var names []string
	for _, c := range list {
		m, _ := c.(map[string]any)
		f, _ := m["file"].(string)
		n, _ := m["name"].(string)
		if n != "" && f != "" && filepath.Clean(resolve(filepath.Dir(ln.File), f)) == filepath.Clean(ln.Path) {
			names = append(names, n)
		}
	}
	file, _ := tableDoc(s.files(), w.setup.File)
	fileDoc, _ := file.(map[string]any)
	at := w.setup.CloseValues(date)
	var out []valuationHome
	for _, h := range valuationHomesFor(w.basis) {
		if h.Table != tableCurve {
			continue
		}
		var name string
		switch {
		case h.NamedBy != "":
			name, _ = lookupPath(fileDoc, h.NamedBy).(string)
		case h.In == vinSetting:
			if v, ok := at[h.Key]; ok {
				name, _ = v.Value.(string)
			} else {
				name, _ = w.setup.Settings[w.basis][h.Key].(string)
			}
		}
		if name != "" && slices.Contains(names, name) && !slices.ContainsFunc(out, func(x valuationHome) bool { return x.Label == h.Label }) {
			out = append(out, h)
		}
	}
	return out
}

// valuationUseHref is where a valuation's page shows the input key names
// (12-01 B13): its row's section (and subpage), landed on its row
// (?field=, shell.js land); the valuation's own page when no row shows it.
func valuationUseHref(name, regime, key string) string {
	for _, h := range valuationHomesFor(regime) {
		if h.Expand != nil || h.Item != "" || !homeNamesKey(h, key) {
			continue
		}
		return valuationHomeHref(name, h)
	}
	return "#/valuation/" + url.PathEscape(name)
}

// valuationHomeHref is row h of valuation name's page: its section (and
// subpage), landed on the row (?field=, shell.js land) when the row is one
// row of the page.
func valuationHomeHref(name string, h valuationHome) string {
	base := "#/valuation/" + url.PathEscape(name) + "/" + url.PathEscape(h.Section)
	if h.Sub != "" {
		base += "/" + url.PathEscape(h.Sub)
	}
	if h.Expand != nil || h.Item != "" {
		return base
	}
	return base + "?field=" + url.QueryEscape(homeID(h))
}

// homeNamesKey reports whether a row's input is the valuation's key
// (a key of its asset rules file, of its own file or block, or a setting,
// standing or at a close).
func homeNamesKey(h valuationHome, key string) bool {
	switch h.In {
	case vinRules, vinFile, vinBlock, vinCloseTable:
		return h.Key == key
	case vinSetting:
		if key == "settings."+h.Key {
			return true
		}
		rest, ok := strings.CutPrefix(key, "at_close.")
		return ok && strings.HasSuffix(rest, "."+h.Key)
	}
	return false
}

// tableFallbackUses are, for a table keep takes that no walk found (have),
// the keys of the model's other YAML files that name it (any YAML file
// under the model's folder, its run history left out, as Save model as
// walks them), each a place in words: a table something names is never
// said to be used by nothing.
func (s *Server) tableFallbackUses(keep func(string) bool, have []tableUse, sk *modeltables.Skip) []tableUse {
	root := s.libraryRoot()
	if root == "" {
		return nil
	}
	// Only a file under the model's tables/ folder is listed with no walk
	// reaching it; any other is no row of This model, so the scan (every
	// YAML file of the model) is not made for it.
	tablesDir := filepath.Join(root, "tables") + string(filepath.Separator)
	inner := func(p string) bool { return strings.HasPrefix(p, tablesDir) && keep(p) }
	covered := map[string]bool{}
	for _, u := range have {
		covered[u.Path] = true
	}

	var out []tableUse
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		des, err := s.files().ReadDir(dir)
		if err != nil || depth > shapedMaxDepth {
			return
		}
		// A folder a run wrote or a close holds, known from its own
		// listing, is left before anything in it is opened.
		if slices.ContainsFunc(des, func(d fs.DirEntry) bool {
			n := d.Name()
			return n == runner.IncompleteFile || n == "run_inputs.csv" || n == "period.yaml"
		}) {
			return
		}
		for _, de := range des {
			p := filepath.Join(dir, de.Name())
			if sk.Under(p) || historyName(de.Name()) || strings.HasPrefix(de.Name(), ".") {
				continue
			}
			if de.IsDir() {
				walk(p, depth+1)
				continue
			}
			if !isYAML(p) {
				continue
			}
			doc, ok := tableDoc(s.files(), p)
			if !ok {
				continue
			}
			rel := folderLabel(root, p)
			for _, l := range modeltables.DocTableLinks(doc, "", filepath.Dir(p)) {
				if covered[l.Path] || !inner(l.Path) {
					continue
				}
				label, _ := placeLabel(l.Key, false)
				u := tableUse{Key: l.Key, Label: label, Path: l.Path, Words: rel + " › " + label, generic: true}
				if !slices.ContainsFunc(out, func(x tableUse) bool { return x.Words == u.Words && x.Path == u.Path }) {
					out = append(out, u)
				}
			}
		}
	}
	walk(root, 0)
	return out
}
