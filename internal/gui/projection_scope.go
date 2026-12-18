package gui

// The projection page's Runs menu (ST3b): what a projection runs, one of
// everything in the model, one entity, one block, or the products ticked
// (Custom), and the read-back of what that resolves to
// (GET /api/projection/scope). Every resolution is the runner's own
// (runner.LoadScopeModel, ScopeModel.Resolve): the page never works out
// what a block holds. Home reads the same (homeScope).

import (
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// The menu's values: everything, an entity or a block (by name), the
// products ticked, and a run file the menu cannot express (hand-written:
// several entities or blocks, or one with products or portfolios named
// beside it).
const (
	scopeAll    = "all"
	scopeCustom = "custom"
	scopeFile   = "file"
)

// scopeItem is one entry of the Runs menu, or a rule between entries.
type scopeItem struct {
	Value string `json:"value,omitempty"`
	Label string `json:"label,omitempty"`
	// Small is the muted words on the entry's right ("3 products").
	Small string `json:"small,omitempty"`
	// Closed is what the closed field reads when the entry is picked
	// ("Reinsurer A › Deal 7").
	Closed string `json:"closed,omitempty"`
	Indent bool   `json:"indent,omitempty"` // a block, under its entity
	Rule   bool   `json:"rule,omitempty"`
	// Lines are the lines the entry resolves to (an entity or a block).
	Lines []string `json:"lines,omitempty"`
}

type scopePortfolio struct {
	Name string `json:"name"`
	From string `json:"from"` // the block's words ("Deal 7")
}

// scopeResp is the menu and the selection asked about, resolved.
type scopeResp struct {
	Items []scopeItem `json:"items"`
	// Pick is the selection's menu value; Closed the closed field's words.
	Pick   string `json:"pick"`
	Closed string `json:"closed"`
	// Lines are the lines the selection runs, in model order; Products
	// how many products they are (a product with linked new-sales lines
	// is one, as on the tick list and Home).
	Lines      []string         `json:"lines"`
	Products   int              `json:"products"`
	Portfolios []scopePortfolio `json:"portfolios"`
	Readback   string           `json:"readback"`
	// Note is the one quiet line on a run file the menu cannot express.
	Note string `json:"note,omitempty"`
	// Saved is the run file's own selection (with saved=1): entities,
	// blocks, lines and portfolios as written.
	Saved *scopeSel `json:"saved,omitempty"`
}

// scopeSel is a selection as a run file writes it.
type scopeSel struct {
	Entities   []string `json:"entities"`
	Blocks     []string `json:"blocks"`
	Lines      []string `json:"lines"`
	Portfolios []string `json:"portfolios"`
}

func (sel scopeSel) options() runner.Options {
	o := runner.Options{Lines: strings.Join(sel.Lines, ","), Portfolios: strings.Join(sel.Portfolios, ",")}
	if len(sel.Entities) > 0 || len(sel.Blocks) > 0 {
		o.Select = &runner.StructureSelection{Entities: strings.Join(sel.Entities, ","), Blocks: strings.Join(sel.Blocks, ",")}
	}
	return o
}

// getProjectionScope answers GET /api/projection/scope: the Runs menu of
// the run file's model (run=, else the current projection) and the
// selection asked (entities=, blocks=, lines=, portfolios=, each
// comma-separated), or with saved=1 the run file's own.
func (s *Server) getProjectionScope(r *http.Request) (any, error) {
	q := r.URL.Query()
	run := q.Get("run")
	if run == "" {
		run = s.prefs.RunFile
	}
	if run == "" {
		return nil, errNoModel
	}
	rf, ok := readRunFileWith(s.files(), run)
	if !ok && s.files().Exists(run) {
		return nil, fmt.Errorf("%s is not a run file", filepath.Base(run))
	}
	if !ok {
		rf = runner.DefaultRunFile()
	}
	sel := scopeSel{Entities: rf.Entities, Blocks: rf.Blocks, Lines: rf.Lines, Portfolios: rf.Portfolios}
	if q.Get("saved") == "" {
		sel = scopeSel{Entities: splitWords(q.Get("entities")), Blocks: splitWords(q.Get("blocks")), Lines: splitWords(q.Get("lines")), Portfolios: splitWords(q.Get("portfolios"))}
	}
	m, err := runner.LoadScopeModel(resolve(filepath.Dir(run), rf.Projection))
	if err != nil {
		return nil, uiError(err)
	}
	out, err := projectionScope(m, sel)
	if err != nil {
		return nil, err
	}
	if q.Get("saved") != "" {
		saved := sel
		for _, l := range []*[]string{&saved.Entities, &saved.Blocks, &saved.Lines, &saved.Portfolios} {
			*l = orEmpty(*l)
		}
		out.Saved = &saved
	}
	return out, nil
}

// uiError is err in the page's words.
func uiError(err error) error { return fmt.Errorf("%s", uiErr(err)) }

// splitWords is a comma-separated list's words, trimmed, blanks dropped.
func splitWords(s string) []string {
	var out []string
	for _, w := range strings.Split(s, ",") {
		if w = strings.TrimSpace(w); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// scopeLabels names the model's entities and blocks as the structure
// pages do: an entity by its label (the built one "Company"), a block by
// its name, an entity's General block "General".
type scopeLabels struct {
	st *projection.Structure
}

func (lb scopeLabels) entity(name string) string {
	for _, e := range lb.st.Entities {
		if e.Name == name {
			if e.Name == projection.DefaultEntity && e.Label == e.Name && len(lb.st.Entities) == 1 {
				return "Company" // the built entity (ST2a's Mapping says the same)
			}
			if e.Label != "" {
				return e.Label
			}
			return e.Name
		}
	}
	return name
}

func (lb scopeLabels) block(name string) string {
	for i := range lb.st.Blocks {
		if b := &lb.st.Blocks[i]; b.Name == name && b.Entity != "" && isGeneralBlock(b, len(lb.st.Entities)) {
			return "General" // as Mapping and the block view name it
		}
	}
	return name
}

// blockEntity is the entity a block is in ("" for none).
func (lb scopeLabels) blockEntity(name string) string {
	for _, b := range lb.st.Blocks {
		if b.Name == name {
			return b.Entity
		}
	}
	return ""
}

// scopeDeclared is whether the menu offers entities and blocks: a model
// of two or more entities, or of one with a block it declares or a deal
// derives (not only the General block every model has).
func scopeDeclared(st *projection.Structure) bool {
	if len(st.Entities) > 1 {
		return true
	}
	return slices.ContainsFunc(st.Blocks, func(b projection.Block) bool {
		return b.Entity != "" && b.LinesFrom != projection.LinesDefault && b.LinesFrom != projection.LinesNotCeded
	})
}

// productCount is how many products lines are: a linked new-sales line
// whose product is in the model counts with it (homeProducts' rows).
func productCount(model []projection.Line, lines []string) int {
	has := func(n string) bool {
		return slices.ContainsFunc(model, func(l projection.Line) bool { return l.Name == n })
	}
	seen := map[string]bool{}
	for _, name := range lines {
		key := name
		if i := slices.IndexFunc(model, func(l projection.Line) bool { return l.Name == name }); i >= 0 && model[i].NewSalesOf != "" && has(model[i].NewSalesOf) {
			key = model[i].NewSalesOf
		}
		seen[key] = true
	}
	return len(seen)
}

// countWords: "No products", "1 product", "3 products".
func countWords(n int, one, many string) string {
	if n == 0 {
		return "No " + many
	}
	return fmt.Sprintf("%d %s", n, plural(n, one, many))
}

// projectionScope is the menu of m's structure and sel resolved.
func projectionScope(m *runner.ScopeModel, sel scopeSel) (scopeResp, error) {
	st := m.Structure
	lb := scopeLabels{st}
	all := make([]string, len(m.Lines))
	for i, l := range m.Lines {
		all[i] = l.Name
	}
	resolveLines := func(o runner.Options) ([]string, error) {
		r, err := m.Resolve(o)
		if err != nil {
			return nil, err
		}
		return r.Lines, nil
	}
	out := scopeResp{Lines: []string{}, Portfolios: []scopePortfolio{}}
	out.Items = append(out.Items, scopeItem{Value: scopeAll, Label: "Everything in the model", Closed: "Everything in the model", Small: countWords(productCount(m.Lines, all), "product", "products")}, scopeItem{Rule: true})
	if scopeDeclared(st) {
		for _, e := range st.Entities {
			lines, err := resolveLines(runner.Options{Select: &runner.StructureSelection{Entities: e.Name}})
			if err != nil {
				return out, uiError(err)
			}
			label := lb.entity(e.Name)
			out.Items = append(out.Items, scopeItem{Value: "entity:" + e.Name, Label: label, Closed: label, Small: countWords(productCount(m.Lines, lines), "product", "products"), Lines: lines})
			for _, b := range st.Blocks {
				if b.Entity != e.Name {
					continue
				}
				lines, err := resolveLines(runner.Options{Select: &runner.StructureSelection{Blocks: b.Name}})
				if err != nil {
					return out, uiError(err)
				}
				out.Items = append(out.Items, scopeItem{Value: "block:" + b.Name, Label: lb.block(b.Name), Closed: label + " › " + lb.block(b.Name), Indent: true,
					Small: countWords(productCount(m.Lines, lines), "product", "products"), Lines: lines})
			}
		}
		out.Items = append(out.Items, scopeItem{Rule: true})
	}
	out.Items = append(out.Items, scopeItem{Value: scopeCustom, Label: "Custom…", Small: "Tick them yourself"})

	// The selection: the menu entry it is, else a file the menu cannot
	// express.
	out.Pick = scopeFile
	switch {
	case len(sel.Entities) == 0 && len(sel.Blocks) == 0:
		out.Pick = scopeCustom
		if len(sel.Lines) == 0 && len(sel.Portfolios) == 0 {
			out.Pick = scopeAll
		}
	case len(sel.Lines) == 0 && len(sel.Portfolios) == 0 && len(sel.Entities)+len(sel.Blocks) == 1:
		want := "entity:" + strings.Join(sel.Entities, "")
		if len(sel.Blocks) == 1 {
			want = "block:" + sel.Blocks[0]
		}
		if slices.ContainsFunc(out.Items, func(it scopeItem) bool { return it.Value == want }) {
			out.Pick = want
		}
	}
	r, err := m.Resolve(sel.options())
	if err != nil {
		// A block whose deal file does not load: the run says the same.
		out.Pick, out.Closed = scopeFile, "Custom"
		out.Note = scopeFileNote(lb, sel)
		out.Readback = uiErr(err)
		return out, nil
	}
	out.Lines = orEmpty(r.Lines)
	if !r.ByStructure && len(sel.Lines) > 0 {
		// In model order, as the run's lines are written.
		out.Lines = slices.DeleteFunc(slices.Clone(all), func(n string) bool { return !slices.Contains(r.Lines, n) })
	}
	out.Products = productCount(m.Lines, out.Lines)
	for _, p := range r.Portfolios {
		out.Portfolios = append(out.Portfolios, scopePortfolio{Name: p, From: lb.block(r.From[p])})
	}
	products := countWords(out.Products, "product", "products")
	ports := countWords(len(out.Portfolios), "portfolio", "portfolios")
	if out.Products == 0 {
		products = "no products"
	}
	if len(out.Portfolios) == 0 {
		ports = "no portfolios"
	}
	switch kind, name, _ := strings.Cut(out.Pick, ":"); kind {
	case scopeAll:
		out.Closed = "Everything in the model"
		out.Readback = fmt.Sprintf("Runs every product in the model: %s.", products)
	case scopeCustom:
		out.Closed = fmt.Sprintf("Custom (%s)", countWords(out.Products, "product", "products"))
		out.Readback = fmt.Sprintf("Runs %s. A product added to the model later is not included until it is ticked here.", products)
	case "entity", "block":
		what := lb.entity(name)
		out.Closed = what
		if kind == "block" {
			what = lb.block(name)
			out.Closed = lb.entity(lb.blockEntity(name)) + " › " + what
		}
		out.Readback = fmt.Sprintf("Runs everything in %s: %s and %s. A product added to %s later is included without changing this projection.", what, products, ports, what)
		if out.Products == 0 {
			// A run of no products projects nothing (runner: runScope.empty).
			out.Readback = fmt.Sprintf("%s holds no products, so a run of this projection projects nothing. A product added to %s later is included without changing this projection.", what, what)
		}
	default:
		out.Closed = "Custom"
		out.Note = scopeFileNote(lb, sel)
		out.Readback = fmt.Sprintf("Runs %s and %s.", products, ports)
		if r.ByStructure && out.Products == 0 {
			out.Readback = "Runs no products, so a run of this projection projects nothing."
		}
	}
	// An entity or block the model no longer has (removed on Structure ›
	// Entities) selects nothing; the run says the same.
	var gone []string
	for _, e := range sel.Entities {
		if !slices.ContainsFunc(st.Entities, func(x projection.Entity) bool { return x.Name == e }) {
			gone = append(gone, e)
		}
	}
	for _, b := range sel.Blocks {
		if !slices.ContainsFunc(st.Blocks, func(x projection.Block) bool { return x.Name == b && x.Entity != "" }) {
			gone = append(gone, b)
		}
	}
	switch len(gone) {
	case 0:
	case 1:
		out.Readback += " " + gone[0] + " is no longer in the model, so it selects nothing."
	default:
		out.Readback += " " + joinAnd(gone) + " are no longer in the model, so they select nothing."
	}
	// ST1b's sentence starts with the portfolio's name, kept as written.
	for _, x := range r.Split {
		out.Readback += " " + x + "."
	}
	return out, nil
}

// scopeFileNote is the quiet line on a run file the menu cannot express:
// "This projection's file selects Deal 7 and Deal 9. Picking anything
// here replaces that."
func scopeFileNote(lb scopeLabels, sel scopeSel) string {
	var names []string
	for _, e := range sel.Entities {
		names = append(names, lb.entity(e))
	}
	for _, b := range sel.Blocks {
		names = append(names, lb.block(b))
	}
	names = append(names, sel.Lines...)
	names = append(names, sel.Portfolios...)
	return fmt.Sprintf("This projection's file selects %s. Picking anything here replaces that.", joinAnd(names))
}

// traditionalLifeProducts are the product types valued as traditional life
// (projection.ProductStatLife: preneed, whole life, term, endowment): the
// projection page's Liabilities shows the run's nonforfeiture basis only
// while one of them runs.
func traditionalLifeProducts() []string {
	var out []string
	for _, p := range products {
		if projection.ProductStatLife(p.ID) {
			out = append(out, p.ID)
		}
	}
	return out
}
