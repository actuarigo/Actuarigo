package gui

// The search index (GET /api/search-index): everything the magnifier on the
// bar finds, each entry with where it lands. Built from what the server
// already has: the menus, the field tables (assumptionFields through
// liabilitySchema, documentSchemas), the projection's lines, each line's
// assumption file, the sensitivities file and the scenario choices. A field
// lands on the item whose Shows holds it (menus.go); liability and treaty
// fields on each line's product page and its treaties' drawers. The page matches
// as you type (web/globalsearch.js) on each entry's haystack, the same
// parts the rail search reads (web/search.js).

import (
	"io/fs"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/goccy/go-yaml"
)

// searchEntry is one thing the magnifier finds.
type searchEntry struct {
	// Kind is what it is: item (a menu item), line, field, section, file,
	// sensitivity or index. Choosing a field also hands the page the
	// words, so its rail search narrows to it (a field's haystack is the
	// rail search's).
	Kind     string `json:"kind"`
	Menu     string `json:"menu"`               // the bar menu it is under: "liabilities"
	Item     string `json:"item"`               // the menu item: "liabilities/products"
	Title    string `json:"title"`              // what the row says: "Lapse rates"
	Detail   string `json:"detail,omitempty"`   // where it is, muted: "Lapse"
	Haystack string `json:"haystack,omitempty"` // what the words are matched in, lower case; sent once per Group
	Route    string `json:"route"`              // where choosing it goes: "#/product/term?s=field-lapse.rates_by_policy_year"
	Line     string `json:"line,omitempty"`     // the line it belongs to, for the row's chips
	Feature  string `json:"feature,omitempty"`
	Advanced bool   `json:"advanced,omitempty"` // listed only while the Advanced switch is on
	// Group joins one thing's entries on several lines (a field, a section,
	// a table file) into one row with the lines as chips. Its entries
	// match the same words, so only the first carries the haystack (the
	// index's size grows with the lines).
	Group string `json:"group,omitempty"`
}

func (s *Server) searchIndex(r *http.Request) (any, error) {
	entries := s.buildSearchIndex()
	seen := map[string]bool{}
	for i := range entries {
		if g := entries[i].Group; g != "" {
			if seen[g] {
				entries[i].Haystack = ""
			}
			seen[g] = true
		}
	}
	return map[string]any{"entries": entries}, nil
}

// fieldRoute is the hash route of a page with an element to land on.
func fieldRoute(base, id string) string {
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	return base + sep + "s=" + url.QueryEscape(id)
}

// haystack joins the parts a search matches, lower case.
func haystack(parts ...string) string {
	var keep []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			keep = append(keep, p)
		}
	}
	return strings.ToLower(strings.Join(keep, " "))
}

// fieldHaystack is what the rail search matches a field on
// (searcher.haystack in web/search.js): its name, label, help, section,
// key, its search terms, its feature's label, its names for some products
// and its items' names.
func fieldHaystack(f assumptionField) string {
	parts := []string{f.Name, f.Label, f.Help, f.Section, f.Key, f.Terms}
	if i := slices.IndexFunc(features, func(x feature) bool { return x.Name == f.Feature }); i >= 0 {
		parts = append(parts, features[i].Label)
	}
	for _, p := range products {
		if n := f.Names[p.ID]; n != "" {
			parts = append(parts, n)
		}
	}
	for _, it := range f.Item {
		parts = append(parts, it.Name)
	}
	return haystack(parts...)
}

// nameFor is a field's name for a product (searcher's fieldName).
func nameFor(f assumptionField, product string) string {
	if n := layoutFor(product).labelOf(f.Key); n != "" {
		return n
	}
	if n := f.Names[product]; n != "" {
		return n
	}
	if f.Name != "" {
		return f.Name
	}
	return f.Key
}

// takenBy reports whether a product takes a liability field (the form's
// takes).
func takenBy(f assumptionField, product string) bool {
	return product == "" || len(f.Products) == 0 || slices.Contains(f.Products, product)
}

// showsField is the item whose Shows holds a field of a document kind,
// with its menu; nil when none does.
func showsField(kind docKind, f assumptionField) (*menu, *menuItem) {
	for mi := range menus {
		for ii := range menus[mi].Items {
			it := &menus[mi].Items[ii]
			if hiddenItem(it.ID) {
				continue
			}
			for _, sh := range it.Shows {
				if sh.Kind == kind && sh.holds(f) {
					return &menus[mi], it
				}
			}
		}
	}
	return nil, nil
}

// holds reports whether a shown part holds a field.
func (sh shown) holds(f assumptionField) bool {
	switch {
	case len(sh.Sections) == 0 && len(sh.Keys) == 0:
		return true
	case len(sh.Keys) > 0:
		return slices.Contains(sh.Keys, f.Key)
	}
	return slices.Contains(sh.Sections, f.Section)
}

// sectionID is a form section's element id (form.js's sectionBox).
func sectionID(sec string) string {
	var b strings.Builder
	dash := false
	for _, r := range sec {
		if r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	return "section-" + b.String()
}

// readCache keeps what a file was read as, by its path and modification
// time, so the index reads a file again only once it changes.
var readCache = struct {
	sync.Mutex
	m map[string]readCached
}{m: map[string]readCached{}}

type readCached struct {
	mtime time.Time
	v     any
}

// cachedRead is read(path) as of the file's modification time; nil when
// the file cannot be read.
func cachedRead[T any](files Files, what, path string, read func([]byte) (T, error)) (T, bool) {
	var zero T
	fi, err := files.Stat(path)
	if err != nil {
		return zero, false
	}
	key := what + "|" + path
	readCache.Lock()
	c, ok := readCache.m[key]
	readCache.Unlock()
	if ok && c.mtime.Equal(fi.ModTime()) {
		v, ok := c.v.(T)
		return v, ok
	}
	raw, err := files.Read(path)
	if err != nil {
		return zero, false
	}
	v, err := read(raw)
	if err != nil {
		return zero, false
	}
	readCache.Lock()
	readCache.m[key] = readCached{fi.ModTime(), v}
	readCache.Unlock()
	return v, true
}

// fileValues are the file names a value holds: a path, or a Varying
// value's rules' paths.
func fileValues(v any) []string {
	var out []string
	add := func(x any) {
		if p, ok := x.(string); ok && p != "" && p != "none" && filepath.Ext(p) != "" {
			out = append(out, p)
		}
	}
	switch x := v.(type) {
	case []rule:
		for _, r := range x {
			add(r.Value)
		}
	case []any:
		for _, r := range x {
			if m, ok := r.(map[string]any); ok {
				add(m["value"])
			}
		}
	default:
		add(v)
	}
	return out
}

// fileKinds are the liability field kinds whose values name files.
var fileKinds = []string{kindPath, kindVPath, kindCorridor, kindRateTable}

// lineKeyHome is where a key of a line's entry in the model is set.
type lineKeyHome struct{ route, id string }

// basisCard is the current projection's Basis and statements card
// (projection.js).
var basisCard = lineKeyHome{route: "#/projection", id: "basis-card"}

// lineKeyHomes say where each key of a line's entry in the model is set:
// on the line's product page (id: the element landed on; "" is the page
// itself) or on another page (route). A line's own reserve basis,
// nonforfeiture basis and ledger are projection-file keys with no field
// on the product page: they are indexed per line, with the files they
// name, landing on the projection page's Basis and statements card
// (basisCard; TestLineKeysHaveHomes).
var lineKeyHomes = map[string]lineKeyHome{
	"allow_duplicate_ids": {id: "allow-duplicate-ids"}, // Policies › In-force file
	"name":                {},
	"product":             {},
	"assumptions":         {}, // the page's header; Save as… under Advanced
	"inforce":             {route: "#/liabilities/inforce"},
	"inforce_layout":      {route: "#/liabilities/inforce"},
	"reinsurance":         {id: sectionID("Reinsurance")},
	"reserves":            basisCard,
	"nonforfeiture":       basisCard,
	"ledger":              basisCard,
	"new_business":        {},                         // a new-sales line's plan; on an in-force line the old form, noted on its page (product.js)
	"new_sales_of":        {},                         // drawn on the products page (a linked card under its parent) and the chooser
	"tags":                {},                         // labels for selection (spec 18a; drawn by spec 19)
	"keep_records":        {id: "load-filter-switch"}, // Policies › In-force file › Load filter (policies.js, keeprows.js)

	"fund_by_deposit_year": basisCard,
}

// lineIndex is a line's part of the index: the line, its fields and
// sections, the files its assumptions name, its treaties, and its own
// reserve basis, nonforfeiture basis and ledger (on the projection page).
func (s *Server) lineIndex(liab documentSchema, dir string, l lineForm) []searchEntry {
	var out []searchEntry
	page := "#/product/" + url.PathEscape(l.Name)
	productLabel := l.Product
	if i := slices.IndexFunc(products, func(p productTypeInfo) bool { return p.ID == l.Product }); i >= 0 {
		productLabel = products[i].Label
	}
	out = append(out, searchEntry{Kind: "line", Menu: "liabilities", Item: "liabilities/products", Title: l.Name, Detail: productLabel,
		Haystack: haystack(l.Name, productLabel, l.Product), Route: page})
	var values map[string]any
	if l.Assumptions != "" {
		values, _ = cachedRead(s.files(), "liability", resolve(dir, l.Assumptions), parseAssumptions)
	}
	secs := map[string]bool{"Reinsurance": true, "Policies": true}
	if sch, err := schemaFor(docProjection); err == nil {
		for _, lf := range sch.Fields {
			if lf.Key != "lines_of_business" {
				continue
			}
			for _, f := range lf.Item {
				if lineKeyHomes[f.Key] != basisCard {
					continue
				}
				route := fieldRoute(basisCard.route, basisCard.id)
				out = append(out, searchEntry{Kind: "field", Menu: "pages", Item: "projection", Title: f.Name, Detail: "Basis and statements",
					Haystack: fieldHaystack(f), Route: route, Line: l.Name, Group: "line:" + f.Key})
				if p := lineValue(l, f.Key); p != "" && p != "none" {
					name := filepath.Base(p)
					out = append(out, searchEntry{Kind: "file", Menu: "pages", Item: "projection", Title: name, Detail: f.Name + " · " + l.Name,
						Haystack: haystack(name, f.Name), Route: route, Line: l.Name, Group: "file:" + name + ":" + f.Key})
				}
			}
		}
	}
	layout := layoutFor(l.Product)
	for _, f := range liab.Fields {
		if !takenBy(f, l.Product) {
			continue
		}
		group := layout.sectionOf(f.Key)
		if group == "" && !slices.ContainsFunc(layout.Header, func(it layoutItem) bool { return it.Key == f.Key }) {
			continue // not on the page (a legacy key)
		}
		if group != "" {
			secs[group] = true
		}
		route := fieldRoute(page, "field-"+f.Key)
		out = append(out, searchEntry{Kind: "field", Menu: "liabilities", Item: "liabilities/products", Title: nameFor(f, l.Product), Detail: group,
			Haystack: fieldHaystack(f), Route: route, Line: l.Name, Feature: f.Feature, Advanced: f.Section == advanced, Group: "field:" + f.Key + ":" + nameFor(f, l.Product)})
		if !slices.Contains(fileKinds, f.Kind) || values == nil {
			continue
		}
		for _, p := range fileValues(values[f.Key]) {
			name := filepath.Base(p)
			out = append(out, searchEntry{Kind: "file", Menu: "liabilities", Item: "liabilities/products", Title: name, Detail: nameFor(f, l.Product),
				Haystack: haystack(name, nameFor(f, l.Product)), Route: route, Line: l.Name, Feature: f.Feature, Advanced: f.Section == advanced, Group: "file:" + name + ":" + f.Key})
		}
	}
	for _, sec := range layout.Sections {
		if secs[sec.Title] {
			out = append(out, searchEntry{Kind: "section", Menu: "liabilities", Item: "liabilities/products", Title: sec.Title, Detail: "Section",
				Haystack: haystack(sec.Title), Route: page + "/" + sec.ID, Line: l.Name, Group: "section:" + sec.Title})
		}
	}
	// Each treaty file, on the Reinsurance section; each treaty's fields,
	// the ones its form takes, in its drawer there (reinsurance.js).
	section := page + "/" + secReinsurance
	sch, _ := schemaFor(docReinsurance)
	var item []assumptionField
	for _, f := range sch.Fields {
		if f.Key == "treaties" {
			item = f.Item
		}
	}
	for _, file := range treatyPaths(l.Reinsurance) {
		path := resolve(dir, file)
		name := filepath.Base(path)
		out = append(out, searchEntry{Kind: "file", Menu: "liabilities", Item: "liabilities/products", Title: name, Detail: "Treaties file",
			Haystack: haystack(name, "treaties reinsurance"), Route: section, Line: l.Name, Group: "file:" + name + ":reinsurance"})
		values, _ := cachedRead(s.files(), "reinsurance", path, func(raw []byte) (map[string]any, error) { return parseGeneric(sch.Fields, raw) })
		treaties, _ := values["treaties"].([]any)
		for _, x := range treaties {
			t, _ := x.(map[string]any)
			tname, _ := t["name"].(string)
			form, _ := t["form"].(string)
			if tname == "" {
				continue
			}
			route := section + "?treaty=" + url.QueryEscape(tname)
			for _, f := range item {
				if f.Legacy || f.DependsOn != nil && f.DependsOn.Key == "form" && !slices.Contains(f.DependsOn.Values, form) {
					continue
				}
				out = append(out, searchEntry{Kind: "field", Menu: "liabilities", Item: "liabilities/products", Title: f.Name, Detail: "Reinsurance · " + tname,
					Haystack: fieldHaystack(f) + " " + strings.ToLower(tname), Route: route + "&field=" + url.QueryEscape(f.Key), Line: l.Name, Group: "treaty:" + tname + ":" + f.Key})
			}
		}
	}
	return out
}

// lineValue is a line's file for a key of its entry in the model.
func lineValue(l lineForm, key string) string {
	switch key {
	case "reserves":
		return l.Reserves
	case "nonforfeiture":
		return l.Nonforfeiture
	case "ledger":
		return l.Ledger
	case "fund_by_deposit_year":
		return l.FundByDepositYear
	}
	return ""
}

// appHelpPages are the app's own help pages (web/help/, help.js) the
// magnifier finds, each under the bar menu whose pages link to it.
var appHelpPages = []struct{ id, title, file, menu string }{
	{"help/operators", "Replace, scale or add to the base", "operators.md", "sensitivities"},
	{"help/asset_portfolios", "Asset portfolios", "asset_portfolios.md", "assets"},
	{"help/strategies", "Reinvestment strategies", "strategies.md", "assets"},
	{"help/projection_includes", "Choosing what a projection includes", "projection_includes.md", "projections"},
}

// buildSearchIndex is the whole index, in no particular order (the page
// groups and orders the matches).
func (s *Server) buildSearchIndex() []searchEntry {
	out := []searchEntry{}
	// Menu items (a conditional one while the page shows it: Deals, while
	// the model has a deal).
	for _, m := range shownMenus() {
		for _, it := range m.Items {
			if it.Conditional && !s.hasDeals() {
				continue
			}
			out = append(out, searchEntry{Kind: "item", Menu: m.ID, Item: it.ID, Title: it.Label, Detail: it.Description,
				Haystack: haystack(it.Label, it.Description, m.Label), Route: "#/" + it.ID})
		}
	}

	// The app's own help pages a menu's pages link to.
	for _, hp := range appHelpPages {
		raw, _ := fs.ReadFile(webFS, "web/help/"+hp.file)
		out = append(out, searchEntry{Kind: "item", Menu: hp.menu, Item: hp.id, Title: hp.title, Detail: "Help",
			Haystack: haystack(hp.title, "help", string(raw)), Route: "#/" + hp.id})
	}

	// Documents shown on a menu item: their fields.
	runPath := s.prefs.RunFile
	rf, _ := loadRunFileOrDefault(runPath)
	runDir := filepath.Dir(runPath)
	finPath := ""
	if rf.Financials != "" && rf.Financials != "none" {
		finPath = resolve(runDir, rf.Financials)
	}
	// A portfolio's or strategy's field lands on the first one's page.
	ps, ss := []portfolioForm{}, []strategyForm{}
	if model := s.modelPath(); model != "" {
		ps, ss, _ = modelAssets(s.files(), model)
	}
	for _, kind := range []docKind{docSensitivities, docFinancials, docProjection, docRun, docPortfolio, docStrategy} {
		sch, _ := schemaFor(kind)
		for _, f := range sch.Fields {
			if kind == docStrategy && f.Key == "templates" && !s.reportingOn() {
				f.Item = slices.DeleteFunc(slices.Clone(f.Item), func(item assumptionField) bool { return item.Key == "sba_category" })
			}
			m, it := showsField(kind, f)
			// A strategy's YAML-only keys are on no page.
			if it == nil || kind == docStrategy && f.Section == secStratYAML {
				continue
			}
			route := fieldRoute("#/"+it.ID, "field-"+f.Key)
			detail := f.Section
			if detail == "General" {
				detail = it.Label
			}
			switch {
			case kind == docFinancials:
				// Every key but the old ones is on Settings itself; those
				// are in the financials file (Advanced there).
				detail = "Financial statements"
				if f.Section == advanced || finPath == "" {
					route = fieldRoute("#/"+it.ID, "field-financials")
				}
			case kind == docPortfolio && len(ps) > 0:
				route = fieldRoute("#/portfolio/"+url.PathEscape(ps[0].Name), "field-"+f.Key)
				detail = "Portfolio assumptions"
			case kind == docStrategy && len(ss) > 0:
				route = fieldRoute("#/strategy/"+url.PathEscape(ss[0].Name), "field-"+f.Key)
				detail = "Strategy · " + f.Section
			}
			out = append(out, searchEntry{Kind: "field", Menu: m.ID, Item: it.ID, Title: f.Name, Detail: detail,
				Haystack: fieldHaystack(f), Route: route, Feature: f.Feature, Advanced: f.Section == advanced})
		}
	}

	// The lines: their fields, sections, files and treaties; the in-force
	// files and layouts they read.
	proj := s.modelPath()
	var lines []lineForm
	if proj != "" {
		lines, _ = projectionLines(proj)
	}
	dir := filepath.Dir(proj)
	liab := liabilitySchema()
	inforce := map[string][]string{}
	var inforceOrder []string
	for _, l := range lines {
		out = append(out, s.lineIndex(liab, dir, l)...)
		if l.Inforce != "" {
			p := resolve(dir, l.Inforce)
			if inforce[p] == nil {
				inforceOrder = append(inforceOrder, p)
			}
			inforce[p] = append(inforce[p], l.Name)
		}
	}
	for _, p := range inforceOrder {
		name := filepath.Base(p)
		out = append(out, searchEntry{Kind: "file", Menu: "liabilities", Item: "liabilities/inforce", Title: name, Detail: "In-force file · " + strings.Join(inforce[p], ", "),
			Haystack: haystack(name, "in-force file", strings.Join(inforce[p], " ")), Route: fieldRoute("#/liabilities/inforce", "inforce-"+name)})
	}
	if proj != "" {
		for _, l := range describeLayouts(&s.parsed, dir, lines) {
			title := l.Name
			if title == "" {
				title = filepath.Base(l.Path)
			}
			detail := "File format"
			if len(l.Lines) > 0 {
				detail += " · " + strings.Join(l.Lines, ", ")
			}
			out = append(out, searchEntry{Kind: "file", Menu: "liabilities", Item: "liabilities/formats", Title: title, Detail: detail,
				Haystack: haystack(l.Name, filepath.Base(l.Path), "in-force file format", strings.Join(l.Lines, " ")), Route: fieldRoute("#/liabilities/formats", "layout-"+filepath.Base(l.Path))})
		}
	}
	// The asset layouts in formats/assets/: documents of their own.
	if proj != "" {
		for _, p := range assetLayoutsIn(dir) {
			raw, err := s.files().Read(p)
			if err != nil {
				continue
			}
			l := describeAssetLayout(raw, p)
			title := l.Name
			if title == "" {
				title = l.File
			}
			detail := "File format"
			if l.Kind != "" {
				detail += " · " + l.Kind
			}
			out = append(out, searchEntry{Kind: "file", Menu: "assets", Item: "assets/formats", Title: title, Detail: detail,
				Haystack: haystack(l.Name, l.File, "asset file format", l.Kind), Route: fieldRoute("#/assets/formats", "asset-layout-"+l.File)})
		}
	}

	out = append(out, s.assetEntries(ps, ss)...)
	out = append(out, s.sensitivityEntries(runDir, rf.Sensitivities, dir, lines)...)

	// This projection's scenario sets (to its Settings card), its index
	// names, and every set in the model's folder (to Economics › Scenario
	// sets).
	c := s.scenarioChoices()
	cur := s.currentName()
	if f, _ := c["interest_file"].(string); f != "" {
		out = append(out, searchEntry{Kind: "file", Menu: "pages", Item: "projection", Title: setName(f), Detail: "Interest rate scenarios in " + cur,
			Haystack: haystack(setName(f), filepath.Base(f), "interest rate scenarios scenario set"), Route: fieldRoute("#/projection", "field-scenarios.interest")})
	}
	if f, _ := c["index_file"].(string); f != "" {
		out = append(out, searchEntry{Kind: "file", Menu: "pages", Item: "projection", Title: setName(f), Detail: "Index scenarios in " + cur,
			Haystack: haystack(setName(f), filepath.Base(f), "index scenarios scenario set"), Route: fieldRoute("#/projection", "field-scenarios.index")})
	}
	if idx, _ := c["indices"].([]string); len(idx) > 0 {
		for _, n := range idx {
			out = append(out, searchEntry{Kind: "index", Menu: "pages", Item: "projection", Title: n, Detail: "Index scenarios in " + cur,
				Haystack: haystack(n, "index"), Route: fieldRoute("#/projection", "field-scenarios.index")})
		}
	}
	if proj != "" {
		for _, p := range scenarioLayoutsIn(&s.parsed, s.files(), dir) {
			kind := "Interest rate scenario set"
			if setKind(yamlTop(s.files(), p)) == "index" {
				kind = "Index scenario set"
			}
			out = append(out, searchEntry{Kind: "file", Menu: "economics", Item: "economics/sets", Title: setName(p), Detail: kind + " · " + filepath.Base(p),
				Haystack: haystack(setName(p), filepath.Base(p), strings.ToLower(kind)), Route: "#/economics/sets"})
		}
	}
	// Nothing that lands on a page the build's scope hides, or is filed
	// under a menu it hides (scope.go).
	return slices.DeleteFunc(out, func(e searchEntry) bool { return hiddenItem(e.Item) || hiddenItem(e.Menu) })
}

// assetEntries are the model's portfolios (with their holdings and cash
// flow files) and strategies, and the tags on lines and portfolios.
func (s *Server) assetEntries(ps []portfolioForm, ss []strategyForm) []searchEntry {
	var out []searchEntry
	model := s.modelPath()
	dir := filepath.Dir(model)
	tagged := map[string][]string{} // tag -> what carries it
	var tags []string
	tag := func(t, what string) {
		if tagged[t] == nil {
			tags = append(tags, t)
		}
		tagged[t] = append(tagged[t], what)
	}
	for _, p := range ps {
		route := "#/portfolio/" + url.PathEscape(p.Name)
		out = append(out, searchEntry{Kind: "portfolio", Menu: "assets", Item: "assets/portfolios", Title: p.Name, Detail: "Asset portfolio" + tagsText(p.Tags),
			Haystack: haystack(p.Name, "asset portfolio", strings.Join(p.Tags, " ")), Route: route})
		for _, f := range p.files() {
			name := filepath.Base(f.File)
			out = append(out, searchEntry{Kind: "file", Menu: "assets", Item: "assets/holdings", Title: name, Detail: "Holdings file · " + p.Name,
				Haystack: haystack(name, "holdings file cash flows", p.Name), Route: "#/assets/holdings?portfolio=" + url.QueryEscape(p.Name)})
		}
		for _, t := range p.Tags {
			tag(t, "portfolio "+p.Name)
		}
		for _, c := range p.Classes {
			out = append(out, classEntries(dir, c)...)
		}
	}
	for _, st := range ss {
		out = append(out, searchEntry{Kind: "strategy", Menu: "assets", Item: "assets/strategies", Title: st.Name, Detail: "Reinvestment strategy · " + filepath.Base(resolve(dir, st.File)),
			Haystack: haystack(st.Name, "reinvestment strategy", filepath.Base(st.File)), Route: "#/strategy/" + url.PathEscape(st.Name)})
	}
	raw, _ := s.files().Read(model)
	var m struct {
		Lines []struct {
			Name string   `yaml:"name"`
			Tags []string `yaml:"tags"`
		} `yaml:"lines_of_business"`
	}
	_ = yaml.Unmarshal(raw, &m)
	for _, l := range m.Lines {
		for _, t := range l.Tags {
			tag(t, "product "+l.Name)
		}
	}
	for _, t := range tags {
		out = append(out, searchEntry{Kind: "tag", Menu: "pages", Item: "projection", Title: t, Detail: "Tag · " + strings.Join(tagged[t], ", "),
			Haystack: haystack(t, "tag", strings.Join(tagged[t], " ")), Route: fieldRoute("#/projection", "products-card")})
	}
	return out
}

// tagsText is " · a, b" for tags, "" for none.
func tagsText(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	return " · " + strings.Join(tags, ", ")
}

// sensitivityEntries are the run's sensitivities, each with the names of
// the fields its overrides set ("Mortality scale, Lapse scale"), landing
// on its page (SN3b §4).
func (s *Server) sensitivityEntries(runDir, rel, projDir string, lines []lineForm) []searchEntry {
	path := filepath.Join(runDir, "sensitivities.yaml")
	if rel != "" {
		path = resolve(runDir, rel)
	}
	var file struct {
		Sensitivities []struct {
			Name       string        `yaml:"name"`
			Lines      yaml.MapSlice `yaml:"lines"`
			Financials string        `yaml:"financials"`
		} `yaml:"sensitivities"`
	}
	raw, err := s.files().Read(path)
	if err != nil || yaml.UnmarshalWithOptions(raw, &file, yaml.UseOrderedMap()) != nil {
		return nil
	}
	productOf := map[string]string{}
	for _, l := range lines {
		productOf[l.Name] = l.Product
	}
	sdir := filepath.Dir(path)
	var out []searchEntry
	for _, sn := range file.Sensitivities {
		var names []string
		add := func(n string) {
			if !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
		for _, item := range sn.Lines {
			line, _ := item.Key.(string)
			file := ""
			switch v := item.Value.(type) {
			case string:
				file = v
			case yaml.MapSlice:
				for _, kv := range v {
					if k, _ := kv.Key.(string); k == "assumptions" {
						file, _ = kv.Value.(string)
					}
				}
			}
			if file == "" {
				continue
			}
			for _, n := range s.overrideNames(resolve(sdir, file), productOf[line]) {
				add(n)
			}
		}
		if sn.Financials != "" {
			for _, n := range s.financialsOverrideNames(resolve(sdir, sn.Financials)) {
				add(n)
			}
		}
		out = append(out, searchEntry{Kind: "sensitivity", Menu: "sensitivities", Item: "sensitivities/all", Title: sn.Name, Detail: strings.Join(names, ", "),
			Haystack: haystack(sn.Name, strings.Join(names, " ")), Route: "#/sensitivity/" + url.PathEscape(sn.Name)})
	}
	return out
}

// overrideNames are the names of the liability fields an override file
// sets, a decrement's scale or addition named with its decrement ("Lapse
// scale", as the Sensitivities page says it).
func (s *Server) overrideNames(path, product string) []string {
	keys, ok := cachedRead(s.files(), "overrides:"+product, path, func(raw []byte) ([]string, error) {
		ov, err := readOverrides(path, raw, product)
		if err != nil {
			return nil, err
		}
		return ov.overrides, nil
	})
	if !ok {
		return nil
	}
	var out []string
	for _, k := range keys {
		i := slices.IndexFunc(assumptionFields, func(f assumptionField) bool { return f.Key == k })
		if k == "basis_name" || i < 0 {
			continue
		}
		f := assumptionFields[i]
		n := nameFor(f, product)
		if f.Composite != "" && f.Role != "" && f.Role != roleBase {
			c := strings.NewReplacer(".", " ", "_", " ").Replace(f.Composite)
			n = strings.ToUpper(c[:1]) + c[1:] + " " + strings.ToLower(n[:1]) + n[1:]
		}
		out = append(out, n)
	}
	return out
}

// financialsOverrideNames are the names of the financials fields a
// sensitivity's financials file sets: its own keys when it extends the
// run's, else every key it sets.
func (s *Server) financialsOverrideNames(path string) []string {
	own, ok := cachedRead(s.files(), "own", path, func(raw []byte) (map[string]any, error) {
		var m map[string]any
		err := yaml.Unmarshal(raw, &m)
		return m, err
	})
	if !ok {
		return nil
	}
	sch, _ := schemaFor(docFinancials)
	var out []string
	for _, f := range sch.Fields {
		if childSets(own, f.Key) {
			out = append(out, f.Name)
		}
	}
	return out
}

// classEntries are an asset class and its inputs: each holdings field and
// class file key its type's page draws (classLayout, from assetHomes),
// landing on its section with the row brought into view (a holdings
// field's row is inforce-<field>, a class file key's field-<key>).
func classEntries(dir string, c classForm) []searchEntry {
	typ := classTypeOf(dir, c)
	base := "#/asset/" + url.PathEscape(c.Name)
	out := []searchEntry{{Kind: "class", Menu: "assets", Item: "assets/classes", Title: c.Name, Detail: "Asset class · " + classTypeLabel(typ),
		Haystack: haystack(c.Name, "asset class", classTypeLabel(typ)), Route: base}}
	l := classLayout(typ)
	if l == nil {
		return out
	}
	sch, _ := schemaFor(docAssetClass)
	for _, sec := range l.Sections {
		one := pageLayout{Sections: []layoutSection{sec}}
		var items []layoutItem
		// The rows that place an input: a switch's rows, not the switch,
		// a formula line, a read-back, a crumb or another page's value.
		one.walk(func(it layoutItem, _ string) {
			if it.Kind == itemField || it.Kind == itemInforce {
				items = append(items, it)
			}
		})
		{
			for _, it := range items {
				title, id := it.Label, "field-"+it.Key
				if it.Kind == itemInforce {
					id = "inforce-" + it.Key
				} else if title == "" {
					for _, f := range sch.Fields {
						if f.Key == it.Key {
							title = f.Name
						}
					}
				}
				if title == "" {
					title = it.Key
				}
				out = append(out, searchEntry{Kind: "field", Menu: "assets", Item: "assets/classes", Title: title, Detail: c.Name + " · " + sec.Title,
					Haystack: haystack(title, c.Name, sec.Title), Route: fieldRoute(base+"/"+sec.ID, id)})
			}
		}
	}
	return out
}
