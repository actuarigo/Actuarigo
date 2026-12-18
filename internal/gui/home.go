package gui

// Home (SPEC_H1b): the model at a glance, one row per projection reading
// left to right: what it projects (its products, by mode), what backs it
// (investment income, portfolios, strategy), which scenarios, and what
// came out (its last run, and whether its results still match its
// inputs: freshness.go), with the sensitivities it runs (GET /api/home).
// Built from projections() (the rows, their chains, scenario sets and last
// runs), the model's lines through inheritLines, the portfolios' complete
// rule and the scenario sets' cached counts (describeSet). A file of one
// projection that does not read is said on that projection's field
// (error), never as a failed answer. Nothing is written.

import (
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/goccy/go-yaml"
)

// homeProduct is one product as a projection runs it: a line with no
// parent in the model, with its linked new-sales lines.
type homeProduct struct {
	Line    string `json:"line"`
	Product string `json:"product"`
	Label   string `json:"label"`
	// Mode is what the projection runs of it: inforce, sales or both
	// (productMode).
	Mode       string   `json:"mode"`
	SalesLines []string `json:"sales_lines"` // the linked lines it runs
	AlsoIn     []string `json:"also_in"`     // other projections running it
}

// homeAssets is what backs a projection: its financials' investment
// income, and under asset_portfolio its portfolios and strategy.
type homeAssets struct {
	Income   string   `json:"income"` // nier, asset_portfolio or none
	NIERRate *float64 `json:"nier_rate,omitempty"`
	// NIERTable is the table the rate is read from by projection year
	// (nier: {from_table: file}), its name without the folder or .csv.
	NIERTable      string   `json:"nier_table,omitempty"`
	Portfolios     []string `json:"portfolios"`
	EveryPortfolio bool     `json:"every_portfolio"`
	Strategy       string   `json:"strategy"` // "" for none
	// AlsoIn are the other projections on the same portfolios and
	// strategy, or under nier on the same financials file.
	AlsoIn []string `json:"also_in"`
	Error  string   `json:"error,omitempty"`
	share  string   // what AlsoIn compares
}

// homeScenarios are a projection's scenario sets and the scenarios it
// runs: Count of the Total in its interest rate set (else its index set).
type homeScenarios struct {
	InterestSet string   `json:"interest_set"`
	IndexSet    string   `json:"index_set"`
	Run         string   `json:"run"`
	Count       int      `json:"count"`
	Total       int      `json:"total"`
	AlsoIn      []string `json:"also_in"` // shared_with
	Error       string   `json:"error,omitempty"`
	// PastEnd: the set reads, but the scenarios chosen go past its end,
	// so the run would stop; Error says so in plain words.
	PastEnd bool `json:"past_end,omitempty"`
}

type homeProjection struct {
	Name          string        `json:"name"`
	RunFile       string        `json:"run_file"`
	Current       bool          `json:"current"`
	ValuationDate string        `json:"valuation_date"`
	HorizonYears  int           `json:"horizon_years"`
	Products      []homeProduct `json:"products"`
	EveryLine     bool          `json:"every_line"`
	// Scope is the entity or block it runs (ST3b), nil when it runs
	// everything or products ticked.
	Scope     *homeScope    `json:"scope,omitempty"`
	Assets    homeAssets    `json:"assets"`
	Scenarios homeScenarios `json:"scenarios"`
	// Sensitivities are the names it runs: sensitivities_run, else every
	// one in its file; SensitivitiesError when that file does not read.
	Sensitivities      []string   `json:"sensitivities"`
	SensitivitiesError string     `json:"sensitivities_error,omitempty"`
	Out                string     `json:"out"` // absolute: the run status' out names the row running
	LastRun            *runFolder `json:"last_run"`
	// Freshness is whether the last run's results match its inputs now
	// (freshness.go).
	Freshness freshness `json:"freshness"`
	Warning   string    `json:"warning,omitempty"`
	// Editable, Removable and RemoveWhy are the projection's (projectionRow):
	// the row's ⋯ menu offers Rename only when editable, and Remove says
	// why when it cannot be done.
	Editable  bool   `json:"editable"`
	Removable bool   `json:"removable"`
	RemoveWhy string `json:"remove_why,omitempty"`
}

// homeScope is a projection on an entity or a block: its name and how
// many products it resolves to now.
type homeScope struct {
	Label    string `json:"label"`
	Products int    `json:"products"`
}

type homeResp struct {
	Model string `json:"model"` // the model's name (modelName)
	// NoModel: no model is open; Home is the start screen (MF1b).
	NoModel     bool             `json:"no_model,omitempty"`
	Projections []homeProjection `json:"projections"`
	Error       string           `json:"error,omitempty"`
	// Summary is the heading's count line (homeSummary).
	Summary string `json:"summary"`
	// Valuations are the model's valuations (VP2a), absent when it lists
	// none (D7); ValuationNote the line under them carrying the bases'
	// notes; NewValuation whether "New valuation" is offered (not in a
	// build that hides the Assets menu, P13).
	Valuations    []homeValuation `json:"valuations,omitempty"`
	ValuationNote string          `json:"valuation_note,omitempty"`
	NewValuation  bool            `json:"new_valuation"`
	// WindowNote is the one note on the browser fallback (DW1, window.go):
	// the window could not start and the page opened in the browser.
	WindowNote string `json:"window_note,omitempty"`
}

func (s *Server) getHome(r *http.Request) (any, error) {
	return s.home(), nil
}

// productMode is what a projection runs of a product (pm.mode in
// pages/projection_model.js, lineMode in model.js): with linked new-sales
// lines, the line itself when listed and its new sales when any linked
// line is listed; without, the line when listed, as sales when it is a
// new-sales-only line. "" when it runs neither.
func productMode(l lineForm, linked []lineForm, listed func(string) bool) string {
	if len(linked) == 0 {
		switch {
		case !listed(l.Name):
			return ""
		case l.salesOnly():
			return "sales"
		}
		return "inforce"
	}
	own := listed(l.Name)
	sales := slices.ContainsFunc(linked, func(x lineForm) bool { return listed(x.Name) })
	switch {
	case own && sales:
		return "both"
	case own:
		return "inforce"
	case sales:
		return "sales"
	}
	return ""
}

// homeProducts are the products a projection runs (its run file's lines;
// none listed: every line), in model order.
func homeProducts(lines []lineForm, runLines []string) []homeProduct {
	listed := func(n string) bool { return len(runLines) == 0 || slices.Contains(runLines, n) }
	has := func(n string) bool { return slices.ContainsFunc(lines, func(p lineForm) bool { return p.Name == n }) }
	out := []homeProduct{}
	for _, l := range lines {
		if l.NewSalesOf != "" && has(l.NewSalesOf) {
			continue // a row of its parent's
		}
		var linked []lineForm
		for _, x := range lines {
			if x.NewSalesOf == l.Name {
				linked = append(linked, x)
			}
		}
		mode := productMode(l, linked, listed)
		if mode == "" {
			continue
		}
		p := homeProduct{Line: l.Name, Product: l.Product, Label: productLabel(l.Product), Mode: mode, SalesLines: []string{}, AlsoIn: []string{}}
		for _, x := range linked {
			if listed(x.Name) {
				p.SalesLines = append(p.SalesLines, x.Name)
			}
		}
		out = append(out, p)
	}
	return out
}

// productLabel is a product type's label, else its id.
func productLabel(id string) string {
	for _, p := range productTypeList() {
		if p.ID == id {
			return p.Label
		}
	}
	return id
}

// modelLines are the model's lines as written, linked lines given what
// they inherit.
func modelLines(files Files, model string) ([]lineForm, error) {
	raw, err := files.Read(model)
	if err != nil {
		return nil, err
	}
	var p struct {
		Lines []lineForm `yaml:"lines_of_business"`
	}
	if err := yaml.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	return inheritLines(p.Lines), nil
}

// home reads the model's projections for Home.
func (s *Server) home() (resp homeResp) {
	files := s.files()
	list := s.projections()
	resp = homeResp{Projections: []homeProjection{}, NewValuation: !hiddenItem("assets"), WindowNote: s.windowNote()}
	if list.Model == "" || s.openModelPath() == "" {
		// No model open: the start screen (MF1b, P7), no error.
		resp.NoModel = true
		resp.Summary = homeSummary(nil, nil)
		return resp
	}
	defer func() {
		resp.Valuations, resp.ValuationNote = s.homeValuations()
		resp.Summary = homeSummary(resp.Projections, resp.Valuations)
	}()
	resp.Model = modelName(list.Model)
	lines, err := modelLines(files, list.Model)
	if err != nil {
		resp.Error = uiErr(err)
	}
	dir := filepath.Dir(list.Model)
	ps, _, _ := modelAssets(files, list.Model)
	var complete []string
	for _, p := range ps {
		if portfolioComplete(files, dir, p) == "" {
			complete = append(complete, p.Name)
		}
	}
	scopes := map[string]*runner.ScopeModel{} // by projection file, read once
	for _, row := range list.Projections {
		hp := homeProjection{Name: row.Name, RunFile: row.RunFile, Current: row.Current, ValuationDate: row.ValuationDate,
			Products: homeProducts(lines, row.Lines), EveryLine: len(row.Lines) == 0, Sensitivities: []string{},
			Out: row.Out, LastRun: row.LastRun, Warning: row.Warning,
			Editable: row.Editable, Removable: row.Removable, RemoveWhy: row.RemoveWhy}
		hp.HorizonYears, _ = strconv.Atoi(ownDate(files, row.ProjectionFile, "horizon_years"))
		hp.Assets = homeAssetsOf(row, complete)
		hp.Scenarios = homeScenariosOf(files, row)
		hp.Scenarios.AlsoIn = orEmpty(list.SharedWith[row.RunFile])
		hp.Sensitivities, hp.SensitivitiesError = homeSensitivities(row)
		hp.Freshness = s.freshnessOf(files, row.LastRun, dir, s.version)
		if len(row.rf.Entities) > 0 || len(row.rf.Blocks) > 0 {
			s.homeScope(files, &hp, row, lines, scopes)
		}
		resp.Projections = append(resp.Projections, hp)
	}
	for i := range resp.Projections {
		p := &resp.Projections[i]
		for _, q := range resp.Projections {
			if q.RunFile == p.RunFile {
				continue
			}
			for j := range p.Products {
				if slices.ContainsFunc(q.Products, func(x homeProduct) bool { return x.Line == p.Products[j].Line }) {
					p.Products[j].AlsoIn = append(p.Products[j].AlsoIn, q.Name)
				}
			}
			if p.Assets.share != "" && q.Assets.share == p.Assets.share {
				p.Assets.AlsoIn = append(p.Assets.AlsoIn, q.Name)
			}
		}
	}
	return resp
}

// incomeOf is a run file's financials' investment income (nier,
// asset_portfolio, or none when it names no financials), the nier rate
// under nier (a number) or the table it is read from ({from_table: file},
// the file as written), and the financials file (absolute; "" for none).
func incomeOf(runFile string, rf runner.RunFile) (income string, rate *float64, table, fin string, err error) {
	if rf.Financials == "" || rf.Financials == "none" {
		return "none", nil, "", "", nil
	}
	fin, _ = filepath.Abs(resolve(filepath.Dir(runFile), rf.Financials))
	doc, _, _, err := yamlx.LoadMerged(fin, nil)
	if err != nil {
		return "", nil, "", fin, err
	}
	income = financials.IncomeNIER
	if n := doc.Get("investment_income"); n != nil && n.IsStr {
		// Read as the statements loader reads it: trimmed, any case.
		income = strings.TrimSpace(n.Str)
		if v, err := yamlx.Choice("investment_income", n.Str, financials.IncomeNIER, financials.IncomeAssetPortfolio); err == nil {
			income = v
		}
	}
	if n := doc.Get("nier"); income == financials.IncomeNIER && n != nil && n.Kind == yamlx.ScalarNode {
		if v, err := yamlx.ParseFinite(n.Raw); err == nil {
			rate = &v
		}
	}
	if n := doc.Get("nier").Get(yamlx.FromTableKey); income == financials.IncomeNIER && n != nil && n.IsStr {
		table = strings.TrimSpace(n.Str)
	}
	return income, rate, table, fin, nil
}

// homeAssetsOf is what backs a projection; complete are the model's
// portfolios a run selects when its run file lists none.
func homeAssetsOf(row projectionRow, complete []string) homeAssets {
	a := homeAssets{Portfolios: []string{}, AlsoIn: []string{}}
	income, rate, table, fin, err := incomeOf(row.RunFile, row.rf)
	if err != nil {
		a.Error = uiErr(err)
		return a
	}
	a.Income, a.NIERRate = income, rate
	if table != "" {
		a.NIERTable = strings.TrimSuffix(filepath.Base(table), filepath.Ext(table))
	}
	switch income {
	case financials.IncomeNIER:
		a.share = "nier " + fin
	case financials.IncomeAssetPortfolio:
		a.EveryPortfolio = len(row.rf.Portfolios) == 0
		a.Portfolios = append([]string{}, row.rf.Portfolios...) // never null on the page
		if a.EveryPortfolio {
			a.Portfolios = append(a.Portfolios, complete...)
		}
		if st := strings.TrimSpace(row.rf.Strategy); !projection.ReservedStrategyName(st) {
			a.Strategy = st
		}
		sorted := slices.Clone(a.Portfolios)
		slices.Sort(sorted)
		a.share = "portfolios " + strings.Join(sorted, ",") + " strategy " + a.Strategy
	}
	return a
}

// homeScenariosOf are a projection's scenario sets and how many of their
// scenarios it runs.
func homeScenariosOf(files Files, row projectionRow) homeScenarios {
	sc := homeScenarios{InterestSet: row.InterestSet, IndexSet: row.IndexSet, Run: row.Scenarios}
	path, kind := row.InterestFile, "interest"
	if path == "" {
		path, kind = row.IndexFile, "index"
	}
	if path == "" {
		return sc
	}
	set := describeSet(files, path, kind)
	if set.Error != "" {
		sc.Error = set.Error
		return sc
	}
	sc.Total = set.Count
	all, nums, err := scenarios.ParseList(row.Scenarios)
	switch {
	case err != nil:
		sc.Error = uiErr(err)
	case all:
		sc.Count = sc.Total
	default:
		for _, n := range nums {
			if n >= 1 && n <= sc.Total {
				sc.Count++
			}
		}
		// The run refuses a number past the set's end (scenarios.ResolveList).
		if _, err := scenarios.ResolveList(row.Scenarios, sc.Total, path); err != nil {
			first := slices.IndexFunc(nums, func(n int) bool { return n > sc.Total })
			sc.PastEnd = true
			sc.Error = fmt.Sprintf("The set has %d %s; scenario %d is past its end, so the run would stop.", sc.Total, plural(sc.Total, "scenario", "scenarios"), nums[first])
		}
	}
	return sc
}

// homeSensitivities are the sensitivities a projection runs, or why its
// sensitivities file does not read.
func homeSensitivities(row projectionRow) ([]string, string) {
	if row.Sensitivities == "" {
		return []string{}, ""
	}
	if len(row.SensitivitiesRun) > 0 {
		return slices.Clone(row.SensitivitiesRun), ""
	}
	got, err := runner.LoadSensitivities(resolve(filepath.Dir(row.RunFile), row.Sensitivities))
	if err != nil {
		return []string{}, uiErr(err)
	}
	out := []string{}
	for _, x := range got {
		out = append(out, x.Name)
	}
	return out, ""
}

// homeScope fills a projection selecting by entity or block (ST3b) from
// the runner's resolution: its products, and for one entity or one block
// (the Runs menu's picks) that name with the product count. Its
// freshness is out of date when the products it resolves to are not
// those its last run ran (Structure › Mapping moved one in or out).
func (s *Server) homeScope(files Files, hp *homeProjection, row projectionRow, lines []lineForm, scopes map[string]*runner.ScopeModel) {
	m, ok := scopes[row.ProjectionFile]
	if !ok {
		m, _ = runner.LoadScopeModel(row.ProjectionFile)
		scopes[row.ProjectionFile] = m
	}
	if m == nil {
		return // the run says why
	}
	sc, err := projectionScope(m, scopeSel{Entities: row.rf.Entities, Blocks: row.rf.Blocks, Lines: row.rf.Lines, Portfolios: row.rf.Portfolios})
	if err != nil {
		return
	}
	hp.EveryLine = false
	hp.Products = []homeProduct{}
	if len(sc.Lines) > 0 {
		hp.Products = homeProducts(lines, sc.Lines)
	}
	var label string
	if kind, name, _ := strings.Cut(sc.Pick, ":"); kind == "entity" {
		label = scopeLabels{m.Structure}.entity(name)
	} else if kind == "block" {
		label = scopeLabels{m.Structure}.block(name)
	}
	if label != "" {
		hp.Scope = &homeScope{Label: label, Products: sc.Products}
	}
	scopeFreshness(files, &hp.Freshness, row.LastRun, sc.Lines, label)
}

// scopeFreshness marks an up-to-date projection on an entity or block out
// of date when its last run's lines (its manifest's) are not the lines it
// resolves to now.
func scopeFreshness(files Files, fr *freshness, last *runFolder, now []string, label string) {
	if last == nil || fr.State != freshUpToDate && fr.State != freshOutOfDate {
		return
	}
	man := readRunManifest(files, last.Dir)
	if man == nil {
		return
	}
	ran := map[string]bool{}
	for _, r := range man.Results {
		if name, ok := baseLine(r.ID); ok {
			ran[name] = true
		}
	}
	same := len(ran) == len(now)
	for _, n := range now {
		same = same && ran[n]
	}
	if same {
		return
	}
	what := "the products this projection runs changed"
	if label != "" {
		what = "the products in " + label + " changed"
	}
	fr.Changes = append([]freshChange{{File: "Structure › Mapping", Role: "structure", How: "changed"}}, fr.Changes...)
	if fr.State == freshUpToDate {
		fr.State, fr.Title = freshOutOfDate, ""
	}
	fr.First = what
	if fr.Title == "" {
		fr.Title = what
	} else {
		fr.Title = what + "\n" + fr.Title
	}
}
