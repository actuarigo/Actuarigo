package gui

// New-sales lines in the GUI (SPEC_44a): a linked new-sales line
// (new_sales_of: its parent) takes its parent's product, in-force layout
// and treaties, and its assumptions when it names none; a new-sales-only
// line has a plan and no in-force file. The pages read lines as written
// (/api/doc) and resolve a linked line's inherited keys for display
// (model.js); the server's readers resolve them here (inheritLines).
// GET /api/new-sales gives a linked or new-sales-only line's card its
// plan's summary and how many inputs its own assumptions set. The new-sales
// steps (SPEC_45, pages/newsales.js) read a plan's keys in order
// (/api/newsales/plan), check a plan before it is written
// (/api/newsales/check), ask which in-force fields to offer
// (/api/newsales/fields) and copy recent sales (/api/newsales/recent,
// inforce.go).

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// reserve is the line's reserve keys as the engine reads them.
func (l lineForm) reserve() projection.ReserveSetting {
	return projection.ReserveSetting{Method: l.ReserveMethod, Anchor: l.ReserveAnchor, AnchorMissingGroups: l.ReserveAnchorMissingGroups, StatutoryBasis: l.StatutoryBasis}
}

// salesOnly reports whether a line projects a sales plan and nothing in
// force (projection.Line.SalesOnly).
func (l lineForm) salesOnly() bool { return l.NewBusiness != "" && l.Inforce == "" }

// inheritLines gives each linked line, for reading, what it takes from its
// parent, by the engine's rule (projection.InheritFromParents): its
// product, in-force layout and treaties, its reserve and nonforfeiture
// bases unless it names its own, and its assumptions when it names none. A
// line whose parent the engine refuses is left as written.
func inheritLines(lines []lineForm) []lineForm {
	in := make([]projection.Line, len(lines))
	for i, l := range lines {
		in[i] = projection.Line{Name: l.Name, Product: l.Product, Inforce: l.Inforce, InforceLayout: l.InforceLayout, Assumptions: l.Assumptions,
			Reserve: l.reserve(), Nonforfeiture: l.Nonforfeiture, NewBusiness: l.NewBusiness, NewSalesOf: l.NewSalesOf}
		for _, p := range treatyPaths(l.Reinsurance) {
			in[i].Reinsurance = append(in[i].Reinsurance, projection.TreatyFile{Path: p})
		}
	}
	inherited, _ := projection.InheritFromParents(in) // the run reports a refused parent
	out := slices.Clone(lines)
	for i := range out {
		l, e := &out[i], inherited[i]
		if l.NewSalesOf == "" {
			continue
		}
		l.Product, l.InforceLayout, l.Assumptions, l.Nonforfeiture = e.Product, e.InforceLayout, e.Assumptions, e.Nonforfeiture
		l.ReserveMethod, l.ReserveAnchor, l.ReserveAnchorMissingGroups, l.StatutoryBasis = e.Reserve.Method, e.Reserve.Anchor, e.Reserve.AnchorMissingGroups, e.Reserve.StatutoryBasis
		l.Reinsurance = nil
		if len(e.Reinsurance) > 0 {
			files := make([]any, len(e.Reinsurance))
			for j, t := range e.Reinsurance {
				files[j] = t.Path
			}
			l.Reinsurance = files
		}
	}
	return out
}

// newSalesResp is a new-sales line's card: its plan's summary ("$50m a
// year from Jan 2027"), or why it cannot be read, and, for a linked line,
// its parent and the inputs its own assumptions set (0 when it reads its
// parent's file).
type newSalesResp struct {
	Line      string `json:"line"`
	Parent    string `json:"parent,omitempty"`
	Plan      string `json:"plan,omitempty"`
	PlanError string `json:"plan_error,omitempty"`
	OwnInputs int    `json:"own_inputs"`
}

func (s *Server) newSales(r *http.Request) (any, error) {
	name := r.URL.Query().Get("line")
	proj := s.modelPath()
	raw, err := projectionLines(proj)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(raw, func(l lineForm) bool { return l.Name == name })
	if i < 0 {
		return nil, fmt.Errorf("the model has no product %s", name)
	}
	l, dir := raw[i], filepath.Dir(proj)
	out := &newSalesResp{Line: name, Parent: l.NewSalesOf}
	if l.NewBusiness == "" {
		out.PlanError = "no sales plan"
	} else if text, err := planSummary(s.files(), resolve(dir, l.NewBusiness)); err != nil {
		out.PlanError = uiErr(err)
	} else {
		out.Plan = text
	}
	if l.NewSalesOf != "" {
		written := s.writtenLines(proj)
		if j := slices.IndexFunc(written, func(w lineForm) bool { return w.Name == name }); j >= 0 && written[j].Assumptions != "" {
			if p := resolve(dir, l.Assumptions); s.files().Exists(p) {
				if b, err := s.files().Read(p); err == nil {
					if v, err := readOverrides(p, b, l.Product); err == nil {
						out.OwnInputs = len(v.overrides)
					}
				}
			}
		}
	}
	return out, nil
}

// writtenLines are the projection's lines as written (no key inherited).
func (s *Server) writtenLines(proj string) []lineForm {
	raw, err := s.files().Read(proj)
	if err != nil {
		return nil
	}
	var p struct {
		Lines []lineForm `yaml:"lines_of_business"`
	}
	if yamlx.Unmarshal(raw, &p) != nil {
		return nil
	}
	return p.Lines
}

// planSummary is a sales plan's first period in words: "$5m a month from
// Feb 2026", "2,400 policies a year from Jan 2027", and "then more" when it
// has more periods.
func planSummary(files Files, path string) (string, error) {
	raw, err := files.Read(path)
	if err != nil {
		return "", err
	}
	if err := yamlx.CheckFinite(raw, path); err != nil {
		return "", err
	}
	var f struct {
		Size   string `yaml:"size"`
		Issues []struct {
			From             string   `yaml:"from"`
			PoliciesPerMonth *float64 `yaml:"policies_per_month" blank:"0" blankclass:"feature"`
			PoliciesPerYear  *float64 `yaml:"policies_per_year" blank:"0" blankclass:"feature"`
		} `yaml:"issues"`
	}
	if err := yamlx.Unmarshal(raw, &f); err != nil {
		return "", err
	}
	if len(f.Issues) == 0 {
		return "", fmt.Errorf("%s has no issues", filepath.Base(path))
	}
	e := f.Issues[0]
	n, per := 0.0, "a year"
	switch {
	case e.PoliciesPerMonth != nil:
		n, per = *e.PoliciesPerMonth, "a month"
	case e.PoliciesPerYear != nil:
		n = *e.PoliciesPerYear
	default:
		return "", fmt.Errorf("%s: its first period gives no count", filepath.Base(path))
	}
	amount := planCount(n) + " policies"
	if f.Size == "annual_premium" || f.Size == "face" {
		amount = "$" + planCount(n)
		if f.Size == "face" {
			amount += " of face"
		}
	}
	from := e.From
	if t, err := time.Parse("2006-01", strings.TrimSpace(e.From)); err == nil {
		from = t.Format("Jan 2006")
	}
	text := fmt.Sprintf("%s %s from %s", amount, per, from)
	if len(f.Issues) > 1 {
		text += ", then more"
	}
	return text, nil
}

// planCount writes a plan's count shortly: 50m, 1.5bn, 2,400.
func planCount(x float64) string {
	short := func(v float64, unit string) string {
		s := fmt.Sprintf("%.1f", v)
		return strings.TrimSuffix(s, ".0") + unit
	}
	switch a := math.Abs(x); {
	case a >= 1e9:
		return short(x/1e9, "bn")
	case a >= 1e6:
		return short(x/1e6, "m")
	case a >= 1e4:
		return short(x/1e3, "k")
	}
	return fmtNum(x)
}

// runBasis loads a liability file as the run does (the run's projection's
// scenarios).
func (s *Server) runBasis(path string) (*assumptions.Basis, error) {
	var opts assumptions.LoadOptions
	if set := s.runSettings(); set != nil && set.HasScenarios() {
		opts = assumptions.LoadOptions{InterestRates: set.InterestRates, IndexLevels: set.IndexLevels}
	}
	return assumptions.LoadBasisWith(path, opts)
}

// salesPlan is GET /api/newsales/plan: a sales plan's keys in the order
// written (runner.ReadPlanParts), for the Sales and Mix steps, and its cells
// file's rows when it names one ({plan, columns, rows}). The editor also
// passes the line being edited so it can name the other users of the mix.
func (s *Server) salesPlan(r *http.Request) (any, error) {
	q := r.URL.Query()
	path := q.Get("path")
	parts, err := runner.ReadPlanParts(path)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"plan": parts, "columns": []string{}, "rows": [][]string{}}
	if line := q.Get("line"); line != "" {
		model := s.modelPath()
		if lines, err := s.parsed.projectionLines(model); err == nil {
			out["shared_with"] = s.salesMixUsers(model, lines, path, line)
		}
	}
	if parts.Cells != "" {
		raw, err := s.files().Read(yamlx.Rel(path, parts.Cells))
		if err != nil {
			out["cells_error"] = uiErr(err)
			return out, nil
		}
		cr := yamlx.NewCSVReader(bytes.NewReader(raw))
		cr.FieldsPerRecord = -1
		recs, err := cr.ReadAll()
		if err != nil || len(recs) == 0 {
			out["cells_error"] = fmt.Sprintf("the cells file cannot be read: %v", err)
			return out, nil
		}
		out["columns"], out["rows"] = recs[0], recs[1:]
	}
	return out, nil
}

// salesCheckReq is POST /api/newsales/check: a plan not yet written (its
// values, as the plan document's, and its cells file's text, when it names
// one), for a line of product on the assumptions at the given path (blank
// or not loading: checked against the product alone), its cells in parent's
// in-force layout when the plan names none.
type salesCheckReq struct {
	Line        string         `json:"line"` // the line's name, in the warnings
	Parent      string         `json:"parent"`
	Product     string         `json:"product"`
	Assumptions string         `json:"assumptions" path:"file"`
	Values      map[string]any `json:"values"`
	Cells       string         `json:"cells"`
	// PlanDir is the folder the plan is (or will be) in: a cells_layout
	// path is relative to it.
	PlanDir string `json:"plan_dir" path:"file"`
	// Layout is the line's in-force layout (relative to the model), the
	// cells' when the plan names none; blank: the parent's.
	Layout string `json:"layout"`
}

// salesCheckResp is the check's answer: the engine's errors, the warnings a
// run of the current projection would give, the number of kinds of policy
// and what each year of the plan issues.
type salesCheckResp struct {
	OK       bool     `json:"ok"`
	Errors   []string `json:"errors"`
	Warnings []string `json:"warnings"`
	Cells    int      `json:"cells"`
	// Years are the plan laid on its own months (runner.PreviewOwn): no
	// projection's date or horizon is read.
	Years []runner.PlanYear `json:"years"`
}

// salesCheck runs a plan not yet written through the engine's checks
// (runner.CheckPlanText, LoadPlan on its text), as if at
// sales_<line>.yaml in its folder.
func (s *Server) salesCheck(r *http.Request) (any, error) {
	req, err := decode[salesCheckReq](r)
	if err != nil {
		return nil, err
	}
	out := salesCheckResp{Errors: []string{}, Warnings: []string{}, Years: []runner.PlanYear{}}
	fail := func(err error) (any, error) {
		out.Errors = append(out.Errors, planWords(splitErr(err))...)
		return out, nil
	}
	planDir := req.PlanDir
	if planDir == "" {
		planDir = filepath.Dir(s.modelPath())
	}
	sch, _ := schemaFor(docPlan)
	text, err := emitGeneric(sch, req.Values, planDir)
	if err != nil {
		return fail(err)
	}
	p, warnings, err := s.loadSalesText(req, filepath.Join(planDir, salesPlanName(req.Line)), text)
	out.Warnings = append(out.Warnings, warnings...)
	if err != nil {
		return fail(err)
	}
	p.Line = req.Line
	out.OK, out.Cells = true, len(p.Cells)
	out.Years = p.PreviewOwn().Years
	return out, nil
}

// loadSalesText reads a plan's text, with the request's cells, as a run
// reads it at planPath: salesCheck's reading, and a kept plan's
// (checkKeptPlan). The warnings are returned with an error too.
func (s *Server) loadSalesText(req salesCheckReq, planPath string, text []byte) (*runner.Plan, []string, error) {
	var (
		err      error
		warnings []string
		layout   *projection.InforceLayout
		proj     = s.modelPath()
		dir      = filepath.Dir(proj)
	)
	if req.Layout != "" {
		if layout, err = projection.LoadInforceLayout(resolve(dir, req.Layout)); err != nil {
			return nil, warnings, err
		}
	} else if req.Parent != "" {
		lines, err := projectionLines(proj)
		if err != nil {
			return nil, warnings, err
		}
		if i := slices.IndexFunc(lines, func(l lineForm) bool { return l.Name == req.Parent }); i >= 0 && lines[i].InforceLayout != "" {
			if layout, err = projection.LoadInforceLayout(resolve(dir, lines[i].InforceLayout)); err != nil {
				return nil, warnings, err
			}
		}
	}
	var basis *assumptions.Basis
	if req.Assumptions != "" {
		if b, err := s.runBasis(resolve(dir, req.Assumptions)); err == nil {
			basis = b
		} else {
			warnings = append(warnings, "The assumptions do not load yet, so the kinds of policy are checked against the product only.")
		}
	}
	// A linked line's cells take what they do not give from the parent's
	// in-force file, as the run does (runner.Inherit), its recent sales
	// counted back from the newest issue date in that file, as Recent
	// issues counts them (no projection's date is read).
	var inh *runner.Inherit
	if req.Parent != "" && layout != nil {
		lines, err := projectionLines(proj)
		if err != nil {
			return nil, warnings, err
		}
		if i := slices.IndexFunc(lines, func(l lineForm) bool { return l.Name == req.Parent }); i >= 0 && lines[i].Inforce != "" {
			inh = &runner.Inherit{Parent: req.Parent, Inforce: resolve(dir, lines[i].Inforce), Layout: layout}
			if sum, err := s.summaryFor("", "", req.Parent); err == nil && sum.issued != nil {
				inh.Valuation = newestIssue(sum.issued)
			}
		}
	}
	p, err := runner.CheckPlanText(planPath, text, []byte(req.Cells), layout, req.Product, basis, inh)
	if err != nil {
		return nil, warnings, errors.New(strings.ReplaceAll(err.Error(), filepath.Dir(planPath)+string(filepath.Separator), ""))
	}
	return p, warnings, nil
}

// salesField is an in-force field as the new-sales steps offer it, with
// the product's default where it declares one.
type salesField struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"`
	Choices []string `json:"choices,omitempty"`
	Default string   `json:"default,omitempty"`
}

// salesFields is GET /api/newsales/fields?product=: the in-force fields the
// steps ask for: the product's needed fields (Every policy, with the
// groups of which one is needed), the characteristics a split may be on
// (a page outside a projection: no projection's months).
func (s *Server) salesFields(r *http.Request) (any, error) {
	product := r.URL.Query().Get("product")
	cat := map[string]projection.CatalogField{}
	for _, c := range projection.Catalog() {
		cat[c.Name] = c
	}
	field := func(n string) salesField {
		c := cat[n]
		f := salesField{Name: c.Name, Label: c.Label, Kind: c.Kind, Choices: c.Choices, Default: c.Default}
		if d, ok := projection.FieldDefault(product, n); ok {
			f.Default = d
		}
		return f
	}
	var needed, chars []salesField
	skip := func(n string) bool {
		return n == "id" || n == "issue_date" || n == "policy_count" || slices.Contains(projection.CellStateFields, n)
	}
	for _, n := range projection.NeededFields(product) {
		if !skip(n) {
			needed = append(needed, field(n))
		}
	}
	oneOf := projection.NeededOneOf(product)
	for _, g := range oneOf {
		for _, n := range g {
			if !slices.ContainsFunc(needed, func(f salesField) bool { return f.Name == n }) {
				needed = append(needed, field(n))
			}
		}
	}
	seen := map[string]bool{}
	for _, n := range append([]string{"plan_code", "sex", "issue_age", "smoker", "uw_class"}, assumptions.BuiltinRuleFields()...) {
		if !seen[n] && cat[n].Name != "" && (projection.TakesLayoutField(product, n) || slices.Contains(projection.NeededFields(product), n)) {
			seen[n] = true
			chars = append(chars, field(n))
		}
	}
	for _, f := range needed {
		if !seen[f.Name] && (len(f.Choices) > 0 || f.Kind == "integer") {
			seen[f.Name] = true
			chars = append(chars, f)
		}
	}
	if oneOf == nil {
		oneOf = [][]string{}
	}
	// No projection's months: a page outside a projection reads no date.
	return map[string]any{"needed": needed, "one_of": oneOf, "characteristics": chars}, nil
}
