package gui

// sensitivity_stress.go: a portfolio stress on the class and portfolio
// pages (SN3a §1, §2). GET /api/layout/stress?name=&portfolio=[&path=] is
// the page of the stress file of sensitivity name over one portfolio
// (portfolio given) or every portfolio (portfolio ""): one layout, the
// portfolio page's sections that hold portfolio-file keys (Ratings and
// defaults, Sales: the portfolio page's ids and titles), then each class
// type the covered portfolios hold, in New asset class's order
// (classTypes), on that type's own layout (classLayout) with its sections'
// ids prefixed by the type ("cml.credit"). A stress changes assumptions,
// not holdings (§1.3): Holdings, Current balances and Classification are
// left out, and so are the rows that read the holdings file (a holdings
// field's line, a crumb to a companion file); a section left with no
// input goes. A stress's key merges over every class (SN1b §2.4), so a
// key is drawn once, on the first type whose home fits; a later type's
// page has a row leading there (itemElsewhere). A row only some covered
// classes take names them (Takers: "Commercial mortgage loans; not
// Bonds", the run log's line, SN1b §2.4).
//
// The financials page in a sensitivity (§4) is the financials file's
// sections the same way (GET /api/layout/financials): one section per
// schema section, a row per field (sectionsLayout).

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// stressPageType is a class type the stress's page lists: its id (the
// route's), its name and the covered classes of that type.
type stressPageType struct {
	ID      string             `json:"id"`
	Label   string             `json:"label"`
	Classes []stressScopeClass `json:"classes"`
}

// stressPageResp is a portfolio stress's page.
type stressPageResp struct {
	File       string           `json:"file"`
	Every      bool             `json:"every"`
	Portfolios []string         `json:"portfolios"`
	Layout     *pageLayout      `json:"layout"`
	Types      []stressPageType `json:"types"`
}

// stressPortfolioSections are the portfolio page's sections a stress
// draws: the portfolio file's schema section, its id and title on the
// portfolio page (portfolios.js SECTIONS).
var stressPortfolioSections = []sectionAs{{secRatingsDefaults, "ratings", "Ratings and defaults"}, {secSalesCalls, "sales", "Sales"}}

// sectionAs is a schema section drawn as a page section.
type sectionAs struct{ Schema, ID, Title string }

// notStressSections are the class page's sections a stress does not have
// (§1.3: a stress changes assumptions, not holdings).
var notStressSections = []string{asecHoldings, asecBalances, asecClassification}

// sectionsLayout is a schema's sections as pages (as), a row per field of
// the section in the schema's order but those left out (not); a section
// with none is left out.
func sectionsLayout(sch documentSchema, as []sectionAs, not ...string) []layoutSection {
	var out []layoutSection
	for _, a := range as {
		sec := layoutSection{ID: a.ID, Title: a.Title, Blocks: []layoutBlock{}}
		var items []layoutItem
		for _, f := range sch.Fields {
			if f.Section == a.Schema && !slices.Contains(not, f.Key) {
				items = append(items, layoutItem{Kind: itemField, Key: f.Key})
			}
		}
		if len(items) == 0 {
			continue
		}
		sec.Blocks = append(sec.Blocks, layoutBlock{Items: items})
		out = append(out, sec)
	}
	return out
}

// stressPageTypeOf is the class type a stress's page draws a class on:
// its one type (a built-in legacy file, bonds and external, as bonds);
// "" when not known (its keys still apply; it has no page of its own).
func stressPageTypeOf(k assets.ClassSpec) string {
	if t := k.LayerTypes(); len(t) > 0 {
		return t[0]
	}
	return ""
}

// portfolioLayout is the portfolio page's sections that hold the portfolio
// file's keys (Ratings and defaults, Sales), drawn alike on the portfolio
// page and a stress's: sale priority its list of rules (the widget
// priority_rules, its own groups), each rule a sub-page (Sales listed:
// sales/<n>).
func portfolioLayout() *pageLayout {
	port, _ := schemaFor(docPortfolio)
	secs := sectionsLayout(port, stressPortfolioSections)
	for si := range secs {
		for bi := range secs[si].Blocks {
			for ii, it := range secs[si].Blocks[bi].Items {
				if it.Key == "sale_priority" {
					it.Widget, it.Groups = "priority_rules", true
					secs[si].Blocks[bi].Items[ii] = it
					secs[si].Listed = true
				}
			}
		}
	}
	return &pageLayout{Sections: secs}
}

// stressLayout is the page of a stress over the portfolios of scope.
func stressLayout(scope []assets.PortfolioSpec) (*pageLayout, []stressPageType) {
	l := &pageLayout{}
	l.Sections = portfolioLayout().Sections
	// The covered classes, their names in scope order (the takers' words).
	type covered struct {
		name, typ string
		types     []string
	}
	var classes []covered
	byType := map[string][]stressScopeClass{}
	for _, p := range scope {
		for _, k := range p.Classes {
			t := stressPageTypeOf(k)
			// A class by its name; over several portfolios, with its
			// portfolio's ("treaty_a Bonds").
			who := k.Label()
			if len(scope) > 1 {
				who = p.Name + " " + who
			}
			classes = append(classes, covered{who, t, k.LayerTypes()})
			if t != "" {
				byType[t] = append(byType[t], stressScopeClass{Name: k.Label(), Type: t, Route: "#/asset/" + url.PathEscape(k.Label()), Portfolio: p.Name})
			}
		}
	}
	all := make([]string, len(classes))
	for i, c := range classes {
		all[i] = c.name
	}
	takers := func(key string) string {
		var take []string
		for _, c := range classes {
			if c.types == nil || slices.ContainsFunc(c.types, func(t string) bool { return assets.ClassTakes(t, key) }) {
				take = append(take, c.name)
			}
		}
		return takersText(take, all)
	}
	var types []stressPageType
	placed := map[string]bool{}
	for _, t := range classTypes {
		if len(byType[t.ID]) == 0 {
			continue
		}
		types = append(types, stressPageType{ID: t.ID, Label: t.Label, Classes: byType[t.ID]})
		// Keys an earlier type draws: this type's rows lead there.
		earlier := map[string]bool{}
		for k := range placed {
			earlier[k] = true
		}
		for _, sec := range copyLayout(classLayout(t.ID)).Sections {
			if slices.Contains(notStressSections, sec.ID) {
				continue
			}
			sec.ID = t.ID + "." + sec.ID
			var blocks []layoutBlock
			input := false
			for _, b := range sec.Blocks {
				b.Items = stressItems(b.Items, earlier, placed, takers)
				if len(b.Items) == 0 {
					continue
				}
				input = input || stressInput(b.Items)
				blocks = append(blocks, b)
			}
			if !input {
				continue
			}
			sec.Blocks = blocks
			l.Sections = append(l.Sections, sec)
		}
	}
	return l, types
}

// stressItems are a class type's items on a stress's page: no holdings
// field or crumb; a key an earlier type draws (earlier) a row leading
// there; each key drawn recorded (placed) with its takers. A feature's
// chunk keeps its rows the same way, and goes with none left.
func stressItems(items []layoutItem, earlier, placed map[string]bool, takers func(string) string) []layoutItem {
	var out []layoutItem
	for _, it := range items {
		switch it.Kind {
		case itemInforce, itemCrumb:
			continue
		case itemFeature:
			it.Items = stressItems(it.Items, earlier, placed, takers)
			if !hasField(it.Items) {
				// Its keys an earlier type draws: one row leading to
				// that type's switch.
				if i := slices.IndexFunc(it.Items, func(x layoutItem) bool { return x.Kind == itemElsewhere && x.Help == movedHelp }); i >= 0 {
					out = append(out, layoutItem{Kind: itemElsewhere, Key: it.Items[i].Key, Label: featureLabel(it.Feature), Help: movedHelp})
				}
				continue
			}
		case itemField:
			if earlier[it.Key] {
				out = append(out, layoutItem{Kind: itemElsewhere, Key: it.Key, Label: it.Label, Help: movedHelp})
				continue
			}
			placed[it.Key] = true
			it.Takers = takers(it.Key)
		}
		out = append(out, it)
	}
	return out
}

// featureLabel is a class feature's switch label (its name when not one).
func featureLabel(name string) string {
	for _, ft := range classFeatures {
		if ft.Name == name {
			return ft.Label
		}
	}
	return name
}

// movedHelp is the small line of a row leading to a key an earlier class
// type's page draws.
const movedHelp = "Set once for every class type"

// stressInput reports whether items hold an input of the stress's: a
// field, or a row leading to one an earlier type draws.
func stressInput(items []layoutItem) bool {
	for _, it := range items {
		if it.Kind == itemField || it.Kind == itemElsewhere && it.Help == movedHelp || stressInput(it.Items) {
			return true
		}
	}
	return false
}

// stressPage answers GET /api/layout/stress.
func (s *Server) stressPage(r *http.Request) (any, error) {
	q := r.URL.Query()
	path := q.Get("path")
	if path == "" {
		_, ctx, err := s.sensContext()
		if err != nil {
			return nil, err
		}
		path = ctx.Path
		if path == "" {
			path = ctx.Default
		}
	}
	list, err := runner.LoadSensitivities(path)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(x runner.Sensitivity) bool { return x.Name == q.Get("name") })
	if i < 0 {
		return nil, notFound(errors.New("the run has no sensitivity " + q.Get("name")))
	}
	x := list[i]
	out := stressPageResp{Portfolios: []string{}, Types: []stressPageType{}}
	var scope []assets.PortfolioSpec
	if name := q.Get("portfolio"); name == "" {
		if x.AllPortfolios == "" {
			return nil, notFound(errors.New(x.Name + " does not change every portfolio"))
		}
		out.File, out.Every = x.AllPortfolios, true
		scope = s.stressScope("", true)
	} else {
		file, ok := x.Portfolios[name]
		if !ok {
			return nil, notFound(errors.New(x.Name + " does not change " + name))
		}
		out.File = file
		for _, p := range s.stressScope(file, false) {
			if p.Name == name {
				scope = append(scope, p)
			}
		}
	}
	for _, p := range scope {
		out.Portfolios = append(out.Portfolios, p.Name)
	}
	out.Layout, out.Types = stressLayout(scope)
	return out, nil
}

// financialsSectionsAs are the financials file's sections as pages
// (Advanced's labels are drawn only with Advanced on: not a page of a
// sensitivity's, which would have nothing to edit).
var financialsSectionsAs = []sectionAs{{"Investment income", "income", "Investment income"}, {statementsSection, "statements", statementsSection}}

// financialsPage answers GET /api/layout/financials: the financials
// file's sections, one per page. The earned rate by product is a group of
// its own, a row per line of the run (the widget by_line_rates, the lines
// its Options); how the opening assets are scaled a dropdown (four long
// choices).
func (s *Server) financialsPage(_ *http.Request) (any, error) {
	sch, err := schemaFor(docFinancials)
	if err != nil {
		return nil, err
	}
	var lines []choiceItem
	if _, ctx, err := s.sensContext(); err == nil {
		for _, l := range ctx.Lines {
			lines = append(lines, choiceItem{Value: l.Name, Label: l.Name})
		}
	}
	// The legacy asset file (assets:) is not a row: a sensitivity that
	// points it at another file reaches that file from a row of its own
	// (SN3a §4.2).
	secs := sectionsLayout(sch, financialsSectionsAs, "assets")
	for si := range secs {
		var blocks []layoutBlock
		for _, b := range secs[si].Blocks {
			var items []layoutItem
			var own []layoutBlock
			for _, it := range b.Items {
				switch it.Key {
				case "nier_by_line":
					it.Widget, it.Rows, it.Options = "by_line_rates", true, lines
					own = append(own, layoutBlock{Heading: fieldNameOf(sch, it.Key), Items: []layoutItem{it}})
					continue
				case "opening_assets.scale_to":
					it = it.dropdown()
				}
				items = append(items, it)
			}
			b.Items = items
			blocks = append(append(blocks, b), own...)
		}
		secs[si].Blocks = blocks
	}
	return map[string]any{"layout": &pageLayout{Sections: secs}}, nil
}

// fieldNameOf is a schema field's name ("" for none).
func fieldNameOf(sch documentSchema, key string) string {
	for _, f := range sch.Fields {
		if f.Key == key {
			return f.Name
		}
	}
	return ""
}

// sensStrategyReq changes the strategy a sensitivity runs (SN3a §3.2):
// Strategy a model strategy's name or "none", Variant a variant of the
// projection's (sens/strategy_<name>.yaml, written when it does not exist
// yet), neither the projection's own (the key left out: Base; never the
// projection's own name or none, P6).
type sensStrategyReq struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	Strategy string `json:"strategy"`
	Variant  bool   `json:"variant"`
}

// sensStrategy answers POST /api/sensitivities/strategy. A variant file
// left behind by a later choice stays on disk, as a removed sensitivity's
// files do.
func (s *Server) sensStrategy(r *http.Request) (any, error) {
	req, err := decode[sensStrategyReq](r)
	if err != nil {
		return nil, err
	}
	if req.Path == "" {
		_, ctx, err := s.sensContext()
		if err != nil {
			return failed(err), nil
		}
		req.Path = ctx.Path
		if req.Path == "" {
			req.Path = ctx.Default
		}
	}
	// The projection's own strategy (a blank one is none) is Base: never
	// written (P6).
	if rf, err := loadRunFileOrDefault(s.prefs.RunFile); err == nil && !req.Variant && req.Strategy != "" {
		cur := strings.TrimSpace(rf.Strategy)
		if cur == "" {
			cur = "none"
		}
		if strings.EqualFold(req.Strategy, cur) {
			req.Strategy = ""
		}
	}
	list := readSensitivityForms(req.Path)
	i := slices.IndexFunc(list, func(x sensitivityForm) bool { return x.Name == req.Name })
	if i < 0 {
		return failed(fmt.Errorf("the run has no sensitivity %s", req.Name)), nil
	}
	x := &list[i]
	switch {
	case req.Variant:
		if x.StrategyFile != "" && !s.modelStrategy(x.Strategy) && disk.Exists(x.StrategyFile) {
			break // already a variant
		}
		sensDir := filepath.Join(filepath.Dir(req.Path), "sens")
		p := filepath.Join(sensDir, "strategy_"+req.Name+".yaml")
		// A variant this sensitivity had before is reused; one another
		// sensitivity names is not (SN3b): the new one takes the next
		// free name.
		if disk.Exists(p) && !namedByOthers(list, req.Name)[filepath.Clean(p)] {
			x.Strategy, x.StrategyFile = relTo(filepath.Dir(req.Path), p), p
			break // a variant this sensitivity had before
		}
		files, err := s.assetStress(createSensReq{Path: req.Path, Name: req.Name, StrategyVariant: true}, sensDir, x)
		if err != nil {
			return failed(err), nil
		}
		if q := freePath(disk, files[0][0], nil); q != files[0][0] {
			x.repath(files[0][0], filepath.Dir(req.Path), q)
			files[0][0] = q
		}
		if err := disk.MkdirAll(sensDir); err != nil {
			return failed(err), nil
		}
		for _, f := range files {
			if err := disk.Write(f[0], []byte(f[1])); err != nil {
				return failed(err), nil
			}
		}
	case req.Strategy != "":
		if !s.modelStrategy(req.Strategy) {
			return failed(fmt.Errorf("the model has no strategy %s", req.Strategy)), nil
		}
		x.Strategy, x.StrategyFile = req.Strategy, ""
	default:
		x.Strategy, x.StrategyFile = "", ""
		// A sensitivity that would then name nothing keeps an every-product
		// file holding only its format version (written when it has none):
		// it loads and runs as the base (as SN3b's Base does).
		if len(x.Lines) == 0 && x.AllLines == "" && x.Financials == "" && len(x.Portfolios) == 0 && x.AllPortfolios == "" {
			sensDir := filepath.Join(filepath.Dir(req.Path), "sens")
			p := filepath.Join(sensDir, "all_"+req.Name+".yaml")
			if !disk.Exists(p) {
				if err := disk.MkdirAll(sensDir); err != nil {
					return failed(err), nil
				}
				if err := disk.Write(p, []byte(allLinesBody(req.Name))); err != nil {
					return failed(err), nil
				}
			}
			x.AllLines = p
		}
	}
	if err := s.writeSensitivities(req.Path, list); err != nil {
		return failed(err), nil
	}
	return map[string]any{"ok": true, "errors": []string{}, "sensitivity": *x}, nil
}

// strategySectionsAs are a strategy file's sections as pages, in the
// strategy page's order (its Kind, then what the kind takes, then
// Advanced's); YAML only's keys are not drawn.
var strategySectionsAs = []sectionAs{{secStratKind, "kind", secStratKind}, {secBuys, "buys", secBuys}, {secBuckets, "mix", secBuckets},
	{secRebalance, "rebalance", secRebalance}, {secStratCash, "cash", secStratCash}, {secShort, "short", secShort}, {secFromFile, "file", secFromFile},
	{secStratTrade, "trading", secStratTrade}, {secSpreads, "spreads", secSpreads}, {secBoughtCosts, "costs", secBoughtCosts}}

// strategyLayout is a strategy variant's page in a sensitivity (SN3a
// §3.1): the strategy's sections, one per page, each key the standard
// field in sensitivity mode; its lists (what it buys, the mixes by year,
// the buckets) each item a group of kit rows (item_groups), a mix of
// shares by bond or bucket a row per name (map_rates, the names its
// Fields' list's), a cash rate a fixed rate or a tenor's (rate_source),
// the default multiplier by projection year, and the sale priority of
// what it buys its rules (priority_rules, a page of its own, listed).
func strategyLayout() *pageLayout {
	sch, _ := schemaFor(docStrategy)
	secs := sectionsLayout(sch, strategySectionsAs)
	var out []layoutSection
	for _, sec := range secs {
		var own []layoutSection
		var blocks []layoutBlock
		for bi := range sec.Blocks {
			var items []layoutItem
			// A list's groups and a mix's rows are blocks of their own,
			// in the section's order.
			flush := func() {
				if len(items) > 0 {
					blocks = append(blocks, layoutBlock{Items: items})
					items = nil
				}
			}
			for _, it := range sec.Blocks[bi].Items {
				switch it.Key {
				case "templates", "weights_by_projection_year", "targets_by_projection_year", "buckets":
					it.Widget, it.Groups = "item_groups", true
					flush()
					blocks = append(blocks, layoutBlock{Items: []layoutItem{it}})
					continue
				case "weights", "targets":
					it.Widget, it.Rows, it.Fields, it.Unit = "map_rates", true, []string{map[string]string{"weights": "templates", "targets": "buckets"}[it.Key]}, "share"
					flush()
					blocks = append(blocks, layoutBlock{Heading: map[string]string{"weights": "Share of spare cash", "targets": "Target"}[it.Key], Items: []layoutItem{it}})
					continue
				case "cash.rate", "cash.borrowing_rate":
					it.Widget, it.Rows = "rate_source", true
				case "universe.file", "universe.layout",
					"spreads.pbr_rating_table", "spreads.rating_columns": // main's VM-20 spread files (US)
					it = it.tableFile() // a file as the standard field, not a path box
					// (The spread tables are by their rows' declaration,
					// TableShape: the standard field on any page.)
				case "bought_assets.defaults.scalar_by_projection_year":
					it.Grid, it.Unit = "projectionYear", "×"
				case "bought_assets.sale_priority":
					it.Widget, it.Groups = "priority_rules", true
					own = append(own, layoutSection{ID: "sales", Title: "Sale of what it buys", Listed: true, Blocks: []layoutBlock{{Items: []layoutItem{it}}}})
					continue
				}
				items = append(items, it)
			}
			flush()
		}
		sec.Blocks = blocks
		if len(blocks) > 0 {
			out = append(out, sec)
		}
		out = append(out, own...)
	}
	return &pageLayout{Sections: out}
}

// strategyPage answers GET /api/layout/strategy.
func (s *Server) strategyPage(_ *http.Request) (any, error) {
	return map[string]any{"layout": strategyLayout()}, nil
}
