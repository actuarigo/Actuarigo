package gui

// The Assets menu (spec 19): the model's asset portfolios and reinvestment
// strategies (asset_portfolios, asset_strategies in the model projection
// file, spec 18a), each file a document of its own (docPortfolio,
// docStrategy).
//
//	GET  /api/portfolios   the portfolios with what they hold, the strategies, who uses each
//	POST /api/portfolios   {action, ...}: create, duplicate, set_tags, add_file, replace_file
//	POST /api/strategies   {action, ...}: create, duplicate, move_weights
//	GET  /api/strategies/universe?path=   a strategy file's purchase universe, row by row
//
// A portfolio exists as soon as it is created: listed, incomplete ("no
// holdings yet") and left out of runs until it has a holdings file that
// loads (18a's rule). Each holdings and cash flow file is read through its
// layout with the assets package's own readers (rows, accepted, rejected,
// par, book and market, or assets and scenarios), the portfolio's external
// holdings checked against its cash flows as a run checks them, and the
// portfolio loaded alone as a pool (assets.LoadPool, no strategy) on the
// projection's valuation date and interest rate scenarios, for the errors a
// run would give. Removing a portfolio, a strategy or a portfolio's file is
// remove.go's (kinds portfolio, strategy, asset_file); data files are
// never deleted. Writes to the model go through changeDoc (the projection
// document, patched).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// Where new portfolio assumptions and strategy files go, beside the model.
const (
	portfolioDir = "assets"
	strategyDir  = "strategies"
)

// Holding kinds in a holdings summary (the wizard's preview).
const (
	holdingBond     = "bond"     // a bond the engine models
	holdingExternal = "external" // cash flows projected outside the engine
)

// assetHoldings is one kind and class of holding: how many, and their par,
// book and market value at the valuation date.
type assetHoldings struct {
	Kind   string  `json:"kind"`
	Class  string  `json:"class"` // the asset_class label, "" when the rows give none
	Count  int     `json:"count"`
	Par    float64 `json:"par"`
	Book   float64 `json:"book"`
	Market float64 `json:"market"`
}

// assetFileForm is a class's holdings, companion or cash flow file as the
// model writes it.
type assetFileForm struct {
	File   string `yaml:"file" json:"file"`
	Layout string `yaml:"layout" json:"layout"`
}

// classForm is one asset class of a portfolio (AC1), paths as written:
// its name, type ("" read from the format), holdings file and format, its
// own assumptions file, companion files and an external class's cash
// flows.
type classForm struct {
	Name        string          `yaml:"name" json:"name"`
	Type        string          `yaml:"type" json:"type"`
	File        string          `yaml:"file" json:"file"`
	Layout      string          `yaml:"layout" json:"layout"`
	Assumptions string          `yaml:"assumptions" json:"assumptions"`
	Companions  []assetFileForm `yaml:"companions" json:"companions"`
	Cashflows   []assetFileForm `yaml:"cashflows" json:"cashflows"`
}

// portfolioForm is a model's asset portfolio, paths as written.
type portfolioForm struct {
	Name        string      `yaml:"name" json:"name"`
	Tags        []string    `yaml:"tags" json:"tags"`
	Classes     []classForm `yaml:"classes" json:"classes"`
	Assumptions string      `yaml:"assumptions" json:"assumptions"` // the portfolio-wide keys
}

// holdings are the portfolio's holdings and companion files, class by
// class (each class's holdings file, then its companions), as the
// portfolio pages list them.
func (p portfolioForm) holdings() []assetFileForm {
	out := []assetFileForm{}
	for _, c := range p.Classes {
		out = append(out, assetFileForm{File: c.File, Layout: c.Layout})
		out = append(out, c.Companions...)
	}
	return out
}

// cashflows are the portfolio's classes' cash flow files.
func (p portfolioForm) cashflows() []assetFileForm {
	var out []assetFileForm
	for _, c := range p.Classes {
		out = append(out, c.Cashflows...)
	}
	return out
}

// files are every file of the portfolio's classes.
func (p portfolioForm) files() []assetFileForm { return append(p.holdings(), p.cashflows()...) }

// strategyForm is a model's reinvestment strategy, its file as written.
type strategyForm struct {
	Name string `yaml:"name" json:"name"`
	File string `yaml:"file" json:"file"`
}

// modelAssets reads a model's portfolios and strategies, whatever else the
// file holds: paths as written.
func modelAssets(files Files, model string) ([]portfolioForm, []strategyForm, error) {
	raw, err := files.Read(model)
	if err != nil {
		return nil, nil, err
	}
	var m struct {
		Portfolios []portfolioForm `yaml:"asset_portfolios"`
		Strategies []strategyForm  `yaml:"asset_strategies"`
	}
	err = yamlx.Unmarshal(raw, &m)
	return m.Portfolios, m.Strategies, err
}

// layoutRef is a file's layout resolved: a path, or a built-in's reserved
// name as it is.
func layoutRef(dir, l string) string {
	if layout.Builtin(l) {
		return l
	}
	return resolve(dir, l)
}

// assetFileRow is one of a portfolio's files as Holdings files lists it.
type assetFileRow struct {
	Role     string `json:"role"` // holdings or cashflows
	File     string `json:"file"` // absolute
	Rel      string `json:"rel"`  // as the model writes it
	Layout   string `json:"layout"`
	Record   string `json:"record"`
	Kind     string `json:"kind"` // the record in words
	Exists   bool   `json:"exists"`
	Rows     int    `json:"rows"`
	Accepted int    `json:"accepted"`
	Rejected int    `json:"rejected"`
	// A holdings file's totals.
	Par    float64 `json:"par"`
	Book   float64 `json:"book"`
	Market float64 `json:"market"`
	// A cash flow file's assets and scenarios (0: one path for every
	// scenario).
	Assets    int      `json:"assets"`
	Scenarios int      `json:"scenarios"`
	Warnings  []string `json:"warnings"`
	// Rejects are its first rejected rows' reasons in words ("Line 227:
	// asset BAD: coupon rate "abc" is not a number"), then a count of the
	// rest; none when no row is rejected.
	Rejects []string `json:"rejects,omitempty"`
	Error   string   `json:"error,omitempty"`
	// Under is the holdings file a schedule, call schedule or penalties
	// file is read beside (the first whose assets it names; "" for none),
	// drawn as its sub-row.
	Under string `json:"under,omitempty"`
}

// portfolioProblems are the cross-file checks a run makes: external
// holdings with no cash flows, cash flows with no holding, flows whose par
// out is more than 0.01% from the holding's par, and IDs in two files.
type portfolioProblems struct {
	NoFlows    idList `json:"no_flows"`
	NoHolding  idList `json:"no_holding"`
	ParMissing idList `json:"par_missing"`
	Duplicates idList `json:"duplicates"`
}

// portfolioRow is one portfolio as the Assets pages list it.
type portfolioRow struct {
	Name        string         `json:"name"`
	Tags        []string       `json:"tags"`
	Assumptions string         `json:"assumptions"` // absolute; "" for none
	BasedOn     string         `json:"based_on,omitempty"`
	Files       []assetFileRow `json:"files"`
	Bonds       int            `json:"bonds"`
	External    int            `json:"external"`
	Mortgages   int            `json:"mortgages"`
	Structured  int            `json:"structured"`
	CMBS        int            `json:"cmbs"` // of Structured, the CMBS tranches (balloon extension reaches them)
	// YellowLine are its structured holdings rated below A
	// (assets.PortfolioInfo.YellowLine, AM3d), the IDs in load order, and
	// YellowLineText the one message (assets.YellowLineMessage); none
	// while it does not load.
	YellowLine     []string `json:"yellow_line"`
	YellowLineText string   `json:"yellow_line_text"`
	Par            float64  `json:"par"`
	Book           float64  `json:"book"`
	Market         float64  `json:"market"`
	// Complete: it has a holdings file and every file exists (18a's
	// rule); Incomplete says why not.
	Complete   bool              `json:"complete"`
	Incomplete string            `json:"incomplete,omitempty"`
	Problems   portfolioProblems `json:"problems"`
	Errors     []string          `json:"errors"` // the pool's load of it alone
	// RowsNote is the page's one quiet note while the run reads its files
	// with Skip bad records off and a file has rejected rows: the run stops
	// at them (also in Errors); "" otherwise.
	RowsNote      string     `json:"rows_note,omitempty"`
	Warnings      []string   `json:"warnings"`
	UsedBy        []string   `json:"used_by"`       // projections that select it
	Only          []string   `json:"only"`          // projections that list it alone
	Sensitivities []string   `json:"sensitivities"` // sensitivities that change it
	Attributes    []string   `json:"attributes"`    // its holdings layouts' declared attributes
	Layouts       []string   `json:"layouts"`       // its holdings layouts (files)
	Classes       []classRow `json:"classes"`       // its asset classes (assetclasses.go)
}

// strategyRow is one strategy as Reinvestment strategies lists it.
type strategyRow struct {
	Name string `json:"name"`
	File string `json:"file"` // absolute
	Kind string `json:"kind"`
	Text string `json:"text"` // the kind in words
	// Buys is what it reinvests in, in words: each template's share of
	// its mix ("60% 10-year A, 40% 5-year BBB"); "" when it names none.
	Buys     string   `json:"buys,omitempty"`
	BasedOn  string   `json:"based_on,omitempty"`
	Universe string   `json:"universe,omitempty"` // absolute
	Layout   string   `json:"layout,omitempty"`
	UsedBy   []string `json:"used_by"`
	Errors   []string `json:"errors"`
}

type portfoliosResp struct {
	Model      string         `json:"model"`
	Portfolios []portfolioRow `json:"portfolios"`
	Strategies []strategyRow  `json:"strategies"`
	// Tags are every tag on the model's portfolios, and LineTags its
	// lines', each sorted.
	Tags     []string `json:"tags"`
	LineTags []string `json:"line_tags"`
	// Income is the current projection's investment income (nier or
	// asset_portfolio; none with no financials; "" when they do not read).
	Income string `json:"income"`
	// Reserved are the names a new portfolio or strategy may not take, in
	// any case: the engine's rules (reservedNames).
	Reserved reservedNames `json:"reserved"`
	Error    string        `json:"error,omitempty"`
}

// reservedNames are the names the engine refuses for a portfolio
// (runner.ReservedPortfolioNames) and a strategy (none), for the pages'
// name dialogs.
type reservedNames struct {
	Portfolio []string `json:"portfolio"`
	Strategy  []string `json:"strategy"`
}

var reserved = reservedNames{Portfolio: runner.ReservedPortfolioNames(), Strategy: []string{projection.StrategyNone}}

func (s *Server) getPortfolios(r *http.Request) (any, error) {
	return s.listPortfolios(), nil
}

// listPortfolios reads the model's portfolios and strategies.
func (s *Server) listPortfolios() portfoliosResp {
	files := s.files()
	out := portfoliosResp{Portfolios: []portfolioRow{}, Strategies: []strategyRow{}, Tags: []string{}, LineTags: []string{}, Reserved: reserved}
	model := s.modelPath()
	out.Model = model
	if model == "" {
		out.Error = uiErr(errNoModel)
		return out
	}
	ps, ss, err := modelAssets(files, model)
	if err != nil {
		out.Error = uiErr(err)
		return out
	}
	dir := filepath.Dir(model)
	set := s.runSettings()
	use := s.assetUse(ps)
	out.Income = s.runIncome()
	skipBad := true
	if rf, err := loadRunFileOrDefault(s.prefs.RunFile); err == nil {
		skipBad = rf.RejectRows
	}
	for _, p := range ps {
		row := summarizePortfolio(files, dir, p, s.holdingsDate())
		if !skipBad {
			if row.RowsNote = rowsStopNote(row.Files); row.RowsNote != "" {
				row.Errors = append(row.Errors, row.RowsNote)
			}
		}
		row.UsedBy, row.Only, row.Sensitivities = orEmpty(use.portfolios[p.Name]), orEmpty(use.only[p.Name]), orEmpty(use.sensPortfolios[p.Name])
		out.Portfolios = append(out.Portfolios, row)
		for _, t := range p.Tags {
			if !slices.Contains(out.Tags, t) {
				out.Tags = append(out.Tags, t)
			}
		}
	}
	scheme := ""
	for _, p := range ps {
		if p.Assumptions != "" {
			if a, err := assets.LoadPortfolioAssumptions(resolve(dir, p.Assumptions), nil); err == nil {
				scheme = a.RatingScheme
				break
			}
		}
	}
	for _, st := range ss {
		row := describeStrategy(files, dir, st, scheme, set)
		row.UsedBy = orEmpty(use.strategies[st.Name])
		out.Strategies = append(out.Strategies, row)
	}
	sort.Strings(out.Tags)
	if lines, err := projectionLineTags(files, model); err == nil {
		out.LineTags = lines
	}
	return out
}

// orEmpty is a list, [] for nil (the page reads .length).
func orEmpty(xs []string) []string {
	if xs == nil {
		return []string{}
	}
	return xs
}

// projectionLineTags are every tag on the model's lines, sorted.
func projectionLineTags(files Files, model string) ([]string, error) {
	raw, err := files.Read(model)
	if err != nil {
		return nil, err
	}
	var m struct {
		Lines []struct {
			Tags []string `yaml:"tags"`
		} `yaml:"lines_of_business"`
	}
	if err := yamlx.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	out := []string{}
	for _, l := range m.Lines {
		for _, t := range l.Tags {
			if !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// runIncome is the current run's financials' investment income: nier,
// asset_portfolio, none when the run has no financials, or "" when the run
// or its financials do not read.
func (s *Server) runIncome() string {
	rf, err := loadRunFileOrDefault(s.prefs.RunFile)
	if err != nil {
		return ""
	}
	income, _, _, _, err := incomeOf(s.prefs.RunFile, rf)
	if err != nil {
		return ""
	}
	return income
}

// assetUse is who uses the model's portfolios and strategies: the
// projections that select each (portfolios: lists it, or is empty and it
// is complete), those that list it alone, the sensitivities that change it,
// and the projections whose strategy each is.
type assetUse struct {
	portfolios, only, sensPortfolios, strategies map[string][]string
}

func (s *Server) assetUse(ps []portfolioForm) assetUse {
	u := assetUse{portfolios: map[string][]string{}, only: map[string][]string{}, sensPortfolios: map[string][]string{}, strategies: map[string][]string{}}
	files := s.files()
	model := s.modelPath()
	dir := filepath.Dir(model)
	projections := s.projections().Projections
	for _, p := range projections {
		rf, ok := readRunFileWith(files, p.RunFile)
		if !ok {
			continue
		}
		for _, pf := range ps {
			complete := portfolioComplete(files, dir, pf) == ""
			if slices.Contains(rf.Portfolios, pf.Name) || len(rf.Portfolios) == 0 && complete {
				u.portfolios[pf.Name] = append(u.portfolios[pf.Name], p.Name)
			}
			if len(rf.Portfolios) == 1 && rf.Portfolios[0] == pf.Name {
				u.only[pf.Name] = append(u.only[pf.Name], p.Name)
			}
		}
		if st := strings.TrimSpace(rf.Strategy); st != "" && st != projection.StrategyNone {
			u.strategies[st] = append(u.strategies[st], p.Name)
		}
	}
	for _, f := range sensitivitiesFiles(files, projections) {
		for _, x := range readSensitivityForms(f) {
			for _, n := range x.PortfolioOrder {
				u.sensPortfolios[n] = append(u.sensPortfolios[n], x.Name)
			}
		}
	}
	return u
}

// sensitivitiesFiles are the sensitivities files the projections name,
// each once, those that exist.
func sensitivitiesFiles(files Files, projections []projectionRow) []string {
	var out []string
	for _, p := range projections {
		if p.Sensitivities == "" {
			continue
		}
		if f := resolve(filepath.Dir(p.RunFile), p.Sensitivities); !slices.Contains(out, f) && files.Exists(f) {
			out = append(out, f)
		}
	}
	return out
}

// portfolioComplete says why a portfolio cannot run ("" when it can): no
// holdings file, or a holdings or cash flow file that is missing.
func portfolioComplete(files Files, dir string, p portfolioForm) string {
	if len(p.Classes) == 0 {
		return "no holdings yet"
	}
	for _, f := range p.files() {
		if f.File == "" || !files.Exists(resolve(dir, f.File)) {
			return filepath.Base(f.File) + " is missing"
		}
	}
	return ""
}

// The cached reads of each portfolio: a pure function of its files, by
// their modification times.
var portfolioCache = struct {
	sync.Mutex
	m map[string]*portfolioEntry
}{m: map[string]*portfolioEntry{}}

type portfolioEntry struct {
	deps map[string]time.Time
	row  portfolioRow
}

func (e *portfolioEntry) fresh(files Files) bool {
	for p, t := range e.deps {
		info, err := files.Stat(p)
		if err != nil || !info.ModTime().Equal(t) {
			return false
		}
	}
	return true
}

// summarizePortfolio reads a portfolio's files and loads it alone as a
// pool, undated (loadPortfolioAlone): no projection's date is read.
func summarizePortfolio(files Files, dir string, p portfolioForm, val time.Time) portfolioRow {
	key, _ := json.Marshal([]any{dir, p, val})
	deps := map[string]time.Time{}
	dep := func(path string) {
		if path == "" || layout.Builtin(path) {
			return
		}
		if info, err := files.Stat(path); err == nil {
			deps[path] = info.ModTime()
		} else {
			deps[path] = time.Time{}
		}
	}
	portfolioCache.Lock()
	e := portfolioCache.m[string(key)]
	portfolioCache.Unlock()
	if e != nil && e.fresh(files) {
		return cloneRow(e.row)
	}
	row := portfolioRow{Name: p.Name, Tags: orEmpty(p.Tags), Files: []assetFileRow{}, Errors: []string{}, Warnings: []string{}, Attributes: []string{}, Layouts: []string{}, YellowLine: []string{},
		Problems: portfolioProblems{NoFlows: newIDList(nil), NoHolding: newIDList(nil), ParMissing: newIDList(nil), Duplicates: newIDList(nil)}}
	if p.Assumptions != "" {
		row.Assumptions = resolve(dir, p.Assumptions)
		dep(row.Assumptions)
		if ext, _ := yamlTop(files, row.Assumptions)[yamlx.ExtendsKey].(string); strings.TrimSpace(ext) != "" {
			row.BasedOn = resolve(filepath.Dir(row.Assumptions), strings.TrimSpace(ext))
		}
	}
	for _, c := range p.Classes { // the load reads each class's assumptions too
		if c.Assumptions != "" {
			dep(resolve(dir, c.Assumptions))
		}
	}
	row.Incomplete = portfolioComplete(files, dir, p)
	row.Complete = row.Incomplete == ""

	pars := map[string]float64{}  // external holdings' par by cash flow key
	idFile := map[string]string{} // asset ID -> its holdings file
	var dups []string             // IDs in two holdings files
	flows := map[string]*assets.ExternalAsset{}
	var reads []*assetFileRead
	for _, f := range p.holdings() {
		fr := readAssetFile(files, dir, "holdings", f, val)
		dep(fr.File)
		dep(fr.layoutPath())
		for _, r := range fr.reads {
			dep(r)
		}
		for _, b := range fr.bonds {
			if other, dup := idFile[b.ID]; dup && other != fr.File {
				dups = append(dups, b.ID)
			}
			idFile[b.ID] = fr.File
			switch {
			case b.IsExternal():
				row.External++
				if k := b.CashflowKey(); k != "" {
					pars[k] = b.Par
				}
			case b.Kind() == assets.KindMortgages:
				row.Mortgages++
			case b.Kind() == assets.KindStructured:
				row.Structured++
				if b.Structured != nil && b.Structured.Structure == "cmbs" {
					row.CMBS++
				}
			default:
				row.Bonds++
			}
		}
		row.Par += fr.Par
		row.Book += fr.Book
		row.Market += fr.Market
		for _, a := range fr.attrs {
			if !slices.Contains(row.Attributes, a) {
				row.Attributes = append(row.Attributes, a)
			}
		}
		if lp := fr.layoutPath(); lp != "" && !slices.Contains(row.Layouts, lp) {
			row.Layouts = append(row.Layouts, lp)
		}
		row.Files = append(row.Files, fr.assetFileRow)
		reads = append(reads, fr)
	}
	underFiles(row.Files, reads)
	row.Classes = classRows(files, dir, p, row.Files)
	for _, f := range p.cashflows() {
		fr := readAssetFile(files, dir, "cashflows", f, val)
		dep(fr.File)
		dep(fr.layoutPath())
		for _, r := range fr.reads {
			dep(r)
		}
		for k, x := range fr.flows {
			flows[k] = x
		}
		row.Files = append(row.Files, fr.assetFileRow)
	}
	// The cross-file checks, as a run makes them.
	if len(p.cashflows()) > 0 || len(pars) > 0 {
		var noFlows, noHolding, missing []string
		for k, par := range pars {
			x := flows[k]
			if x == nil {
				noFlows = append(noFlows, k)
				continue
			}
			for _, path := range x.Paths {
				sum := 0.0
				for t := range path.Len() {
					sum += parOut(path, t)
				}
				if math.Abs(sum-par) > 1e-4*par {
					missing = append(missing, k)
					break
				}
			}
		}
		for k := range flows {
			if _, ok := pars[k]; !ok {
				noHolding = append(noHolding, k)
			}
		}
		row.Problems.NoFlows, row.Problems.NoHolding, row.Problems.ParMissing = newIDList(noFlows), newIDList(noHolding), newIDList(missing)
	}
	row.Problems.Duplicates = newIDList(dups)

	// The run's load of it alone.
	switch {
	case !row.Complete:
	case row.Assumptions == "":
		row.Errors = append(row.Errors, "it has no assumptions file")
	default:
		var rejected []assets.RejectedRow
		c, err := loadPortfolioWith(dir, p, row.Assumptions, val, func(r assets.RejectedRow) { rejected = append(rejected, r) })
		if countAsLoaded(&row, reads, rejected) {
			row.Classes = classRows(files, dir, p, row.Files)
		}
		if err != nil {
			row.Errors = append(row.Errors, uiTexts(err)...)
		} else {
			row.Warnings = append(row.Warnings, firstWarnings(c.Warnings)...)
			if len(c.Pool.YellowLine) > 0 {
				row.YellowLine, row.YellowLineText = c.Pool.YellowLine, assets.YellowLineMessage
			}
		}
	}
	portfolioCache.Lock()
	portfolioCache.m[string(key)] = &portfolioEntry{deps: deps, row: cloneRow(row)}
	portfolioCache.Unlock()
	return row
}

// rowsStopNote says, in words, that a run reading files with Skip bad
// records off stops at their rejected rows (the page loads a portfolio
// alone skipping them); "" when no file has one.
func rowsStopNote(files []assetFileRow) string {
	var parts, why []string
	n := 0
	for _, f := range files {
		if f.Rejected > 0 {
			n += f.Rejected
			parts = append(parts, fmt.Sprintf("%d %s of %s", f.Rejected, plural(f.Rejected, "row", "rows"), filepath.Base(f.File)))
			for _, r := range f.Rejects {
				why = append(why, filepath.Base(f.File)+", "+strings.Replace(r, "Line ", "line ", 1))
			}
		}
	}
	if n == 0 {
		return ""
	}
	out := fmt.Sprintf("A run stops at %s: %s. Correct %s, or turn on Skip bad records under Advanced on the projection's page.",
		plural(n, "a rejected row", "rejected rows"), strings.Join(parts, ", "), plural(n, "it", "them"))
	if len(why) > 0 {
		out += " " + strings.Join(why, "; ") + "."
	}
	return out
}

// loadPortfolioAlone loads portfolio p alone as a pool (no strategy), its
// files and rules checked as a run reads them, undated (PJ1a §5: no
// projection's date or scenarios are read; calibration, maturities and
// cash flows by month are a run's); assumptions is its assumptions file
// (absolute).
func loadPortfolioAlone(dir string, p portfolioForm, assumptions string, val time.Time) (*assets.Config, error) {
	return loadPortfolioWith(dir, p, assumptions, val, nil)
}

// loadPortfolioWith is loadPortfolioAlone, onReject hearing each row the
// load leaves out (assets.PoolSpec.OnReject; nil: none).
func loadPortfolioWith(dir string, p portfolioForm, assumptions string, val time.Time, onReject func(assets.RejectedRow)) (*assets.Config, error) {
	spec := assets.PoolSpec{Source: p.Name, RejectRows: true, OnReject: onReject, Portfolios: []assets.PortfolioSpec{portfolioSpec(dir, p, assumptions)}}
	return assets.LoadPool(spec, assets.LoadOptions{Undated: true, HoldingsDate: val})
}

// countAsLoaded makes each holdings file's counts the load's: a holding the
// file's reader accepts and the portfolio's checks then reject (a call date
// with no price, a sinker's schedule) is rejected on its card too, its
// reason among the card's and its balances out of the card's totals, so
// the card's accepted rows are the holdings the portfolio holds from it.
// The portfolio's counts and totals lose them too. reads are row's
// holdings files, in its Files' order; rejected are the load's rejections.
func countAsLoaded(row *portfolioRow, reads []*assetFileRead, rejected []assets.RejectedRow) (changed bool) {
	rows := row.Files
	for i, fr := range reads {
		if i >= len(rows) || rows[i].Role != "holdings" || len(fr.bonds) == 0 {
			continue
		}
		r := &rows[i]
		extra, dropped := laterRejections(fr.bonds, r.File, rejected)
		if len(extra) == 0 {
			continue
		}
		for _, b := range fr.bonds {
			if !dropped[b.ID] {
				continue
			}
			r.Par -= b.Par
			r.Book -= b.BookValue
			r.Market -= b.MarketValue
			row.Par -= b.Par
			row.Book -= b.BookValue
			row.Market -= b.MarketValue
			switch {
			case b.IsExternal():
				row.External--
			case b.Kind() == assets.KindMortgages:
				row.Mortgages--
			case b.Kind() == assets.KindStructured:
				row.Structured--
				if b.Structured != nil && b.Structured.Structure == "cmbs" {
					row.CMBS--
				}
			default:
				row.Bonds--
			}
		}
		kept := r.Rejects
		if n := len(kept); n > 0 && strings.HasPrefix(kept[n-1], "… and ") {
			kept = kept[:n-1]
		}
		for _, rj := range extra {
			if len(kept) < 5 {
				kept = append(kept, fmt.Sprintf("Line %d: %s", rj.Line, plainMessage(rj.Reason)))
			}
		}
		changed = true
		r.Accepted -= len(extra)
		r.Rejected += len(extra)
		if r.Rejected > len(kept) {
			kept = append(kept, fmt.Sprintf("… and %d more rejected rows", r.Rejected-len(kept)))
		}
		r.Rejects = kept
	}
	return changed
}

// portfolioSpec is the pool's spec of portfolio p, its paths resolved
// against dir; assumptions is its assumptions file (absolute).
func portfolioSpec(dir string, p portfolioForm, assumptions string) assets.PortfolioSpec {
	ps := assets.PortfolioSpec{Name: p.Name, Tags: p.Tags, Assumptions: assumptions}
	refs := func(fs []assetFileForm) []assets.FileRef {
		var out []assets.FileRef
		for _, f := range fs {
			out = append(out, assets.FileRef{File: resolve(dir, f.File), Layout: layoutRef(dir, f.Layout)})
		}
		return out
	}
	for _, c := range p.Classes {
		k := assets.ClassSpec{Name: c.Name, Type: c.Type, Holdings: assets.FileRef{File: resolve(dir, c.File), Layout: layoutRef(dir, c.Layout)},
			Companions: refs(c.Companions), Cashflows: refs(c.Cashflows)}
		if c.Assumptions != "" {
			k.Assumptions = resolve(dir, c.Assumptions)
		}
		ps.Classes = append(ps.Classes, k)
	}
	return ps
}

// underFiles sets each schedule, call schedule and penalties file's Under:
// the first holdings file holding an asset it names (rows and reads are
// the portfolio's holdings files in the same order).
func underFiles(rows []assetFileRow, reads []*assetFileRead) {
	for i, fr := range reads {
		if len(fr.ids) == 0 {
			continue
		}
		names := map[string]bool{}
		for _, id := range fr.ids {
			names[id] = true
		}
		for _, h := range reads {
			if slices.ContainsFunc(h.bonds, func(b assets.Bond) bool { return names[b.ID] }) {
				rows[len(rows)-len(reads)+i].Under = h.File
				break
			}
		}
	}
}

// cloneRow copies a cached row's lists, so a caller's appends stay its own.
func cloneRow(r portfolioRow) portfolioRow {
	r.Files = slices.Clone(r.Files)
	r.Classes = slices.Clone(r.Classes)
	r.Errors, r.Warnings = slices.Clone(r.Errors), slices.Clone(r.Warnings)
	return r
}

// assetFileRead is a file as read: its row, and what the portfolio's
// checks need.
type assetFileRead struct {
	assetFileRow
	bonds []assets.Bond
	flows map[string]*assets.ExternalAsset
	attrs []string
	// ids are the assets a schedule, call schedule or penalties file names.
	ids []string
	// reads are the files its format's fields given by a table read
	// (assets.DerivedFiles): the card's cache watches them too.
	reads []string
}

func (f *assetFileRead) layoutPath() string {
	if layout.Builtin(f.Layout) {
		return ""
	}
	return f.Layout
}

// readAssetFile reads one of a portfolio's files through its layout with
// the assets package's readers, rejected rows counted, not failing. No
// projection's date is read (PJ1a §5): a dated cash flow file is read
// against its own first date (assets.FlowsStart), and a principal schedule's dates
// as the file gives them; what has matured and month-by-month cash flows
// are a run's.
func readAssetFile(files Files, dir, role string, f assetFileForm, val time.Time) *assetFileRead {
	out := &assetFileRead{assetFileRow: assetFileRow{Role: role, File: resolve(dir, f.File), Rel: f.File, Layout: layoutRef(dir, f.Layout), Warnings: []string{}}}
	r := &out.assetFileRow
	switch out.Layout {
	case assets.BuiltinLegacyHoldings:
		r.Record, r.Kind = "legacy_holdings", "Holdings (bonds and external), built-in columns"
	case assets.BuiltinLegacyCashflows:
		r.Record, r.Kind = "legacy_external_cashflows", "External cash flows, built-in columns"
	}
	raw, err := files.Read(r.File)
	if err != nil {
		r.Error = "the file cannot be read: " + uiErr(err)
		if r.Kind == "" {
			r.Record, r.Kind = layoutRecord(out.Layout)
		}
		return out
	}
	r.Exists = true
	// A rejected row's reason, in words, leads the file's warnings; a
	// warning about an asset whose row was rejected is dropped (the reader
	// warns before it finds the row bad).
	var reasons []string
	rejectedIDs := map[string]bool{}
	reject := func(rj layout.Rejection) {
		r.Rejected++
		if m := rejectedAsset.FindStringSubmatch(rj.Reason); m != nil {
			rejectedIDs[m[1]] = true
		}
		if len(reasons) < 5 {
			reasons = append(reasons, fmt.Sprintf("Line %d: %s", rj.Line, plainMessage(rj.Reason)))
		}
	}
	defer func() {
		if r.Rejected == 0 {
			return
		}
		kept := slices.DeleteFunc(slices.Clone(r.Warnings), func(w string) bool {
			m := rejectedAsset.FindStringSubmatch(w)
			return m != nil && rejectedIDs[m[1]]
		})
		if r.Rejected > len(reasons) {
			reasons = append(reasons, fmt.Sprintf("… and %d more rejected rows", r.Rejected-len(reasons)))
		}
		r.Rejects, r.Warnings = reasons, kept
	}()
	var l *layout.Layout
	if r.Record == "" {
		if f.Layout == "" {
			r.Error = "it has no format: choose one"
			return out
		}
		if l, err = assets.LoadLayout(out.Layout); err != nil {
			r.Error = uiErr(err)
			return out
		}
		r.Record = l.Catalog().RecordName()
		if wc := wizardCatalogOf(r.Record); wc != nil {
			r.Kind = wc.Name
		}
		out.attrs = l.Attributes()
		out.reads = assets.DerivedFiles(l)
	}
	switch {
	case r.Record == "legacy_holdings":
		out.bonds, err = assets.ReadBonds(bytes.NewReader(raw))
	case r.Record == assets.RecordBondHoldings && role == "holdings":
		var warns []string
		out.bonds, warns, err = assets.ReadBondHoldings(bytes.NewReader(raw), l, reject, val)
		r.Warnings = firstWarnings(warns)
	case r.Record == assets.RecordMortgageHoldings && role == "holdings":
		var warns []string
		out.bonds, warns, err = assets.ReadMortgageHoldings(bytes.NewReader(raw), l, reject, val)
		r.Warnings = firstWarnings(warns)
	case r.Record == assets.RecordStructuredHoldings && role == "holdings":
		var warns []string
		out.bonds, warns, err = assets.ReadStructuredHoldings(bytes.NewReader(raw), l, reject, val)
		r.Warnings = firstWarnings(warns)
	case r.Record == assets.RecordExternalHoldings && role == "holdings":
		out.bonds, err = assets.ReadExternalHoldings(bytes.NewReader(raw), l, reject, val)
	case r.Record == assets.RecordPrincipalSchedule && role == "holdings":
		var by map[string]float64
		if by, err = assets.ReadPrincipalSchedule(bytes.NewReader(raw), l, time.Time{}, reject); err == nil {
			r.Assets = len(by)
			for id := range by {
				out.ids = append(out.ids, id)
			}
		}
	case r.Record == assets.RecordMortgagePenalties && role == "holdings":
		var ids []string
		if ids, err = assets.ReadMortgagePenalties(bytes.NewReader(raw), l, reject); err == nil {
			r.Assets, out.ids = len(ids), ids
		}
	case r.Record == assets.RecordBondCallSchedule && role == "holdings":
		var ids []string
		if ids, err = assets.ReadBondCallSchedule(bytes.NewReader(raw), l, reject); err == nil {
			r.Assets, out.ids = len(ids), ids
		}
	case r.Record == "legacy_external_cashflows":
		out.flows, err = assets.ReadExternalCashFlows(bytes.NewReader(raw), assets.FlowsStart(raw, nil))
	case r.Record == assets.RecordExternalCashflows && role == "cashflows":
		var warns []string
		out.flows, warns, err = assets.ReadExternalFlows(bytes.NewReader(raw), l, assets.FlowsStart(raw, l), reject)
		r.Warnings = firstWarnings(warns)
	default:
		err = fmt.Errorf("its format reads %s, not a portfolio's %s file", r.Kind, map[string]string{"holdings": "holdings", "cashflows": "cash flow"}[role])
	}
	if err != nil {
		r.Error = uiErr(err)
		return out
	}
	if r.Record == assets.RecordPrincipalSchedule || r.Record == assets.RecordBondCallSchedule || r.Record == assets.RecordMortgagePenalties {
		r.Accepted = dataRows(raw) - r.Rejected
	} else if out.bonds != nil || role == "holdings" {
		r.Accepted = len(out.bonds)
		for i := range out.bonds {
			r.Par += out.bonds[i].Par
			r.Book += out.bonds[i].BookValue
			r.Market += out.bonds[i].MarketValue
		}
	} else {
		r.Assets = len(out.flows)
		for _, x := range out.flows {
			for sc := range x.Paths {
				r.Scenarios = max(r.Scenarios, sc)
			}
		}
		r.Accepted = dataRows(raw) - r.Rejected
	}
	r.Rows = r.Accepted + r.Rejected
	return out
}

// rejectedAsset is the asset a reader's rejection or warning names.
var rejectedAsset = regexp.MustCompile(`^asset ([^:]*): `)

// layoutRecord is a layout's record and its name in words, "" when it
// does not read.
func layoutRecord(path string) (string, string) {
	if path == "" || layout.Builtin(path) {
		return "", ""
	}
	l, err := assets.LoadLayout(path)
	if err != nil {
		return "", ""
	}
	rec := l.Catalog().RecordName()
	if wc := wizardCatalogOf(rec); wc != nil {
		return rec, wc.Name
	}
	return rec, rec
}

// dataRows counts a CSV's lines past its header that hold something.
func dataRows(raw []byte) int {
	n := 0
	for i, l := range strings.Split(string(raw), "\n") {
		if i > 0 && strings.TrimSpace(l) != "" {
			n++
		}
	}
	return n
}

// strategyKindText is a strategy in words, the strategy page's names for
// the kinds: "Invest new money by weight in 6 bonds".
func strategyKindText(kind string, buys int) string {
	switch kind {
	case assets.StrategyNone:
		return "Hold to maturity: buy nothing, keep cash in cash"
	case assets.StrategyNewMoney:
		return fmt.Sprintf("Invest new money by weight in %d %s", buys, plural(buys, "bond", "bonds"))
	case assets.StrategyTargetMix:
		return fmt.Sprintf("Rebalance to a target mix of %d %s", buys, plural(buys, "bond", "bonds"))
	case "":
		return "No kind yet"
	}
	return kind
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// describeStrategy reads a strategy file: its kind in words, its universe
// and its check on the pool's rating scheme.
func describeStrategy(files Files, dir string, st strategyForm, scheme string, set *projection.Settings) strategyRow {
	row := strategyRow{Name: st.Name, File: resolve(dir, st.File), UsedBy: []string{}, Errors: []string{}}
	top := yamlTop(files, row.File)
	if top == nil {
		row.Errors = append(row.Errors, filepath.Base(row.File)+" cannot be read")
		row.Text = strategyKindText("", 0)
		return row
	}
	if ext, _ := top[yamlx.ExtendsKey].(string); strings.TrimSpace(ext) != "" {
		row.BasedOn = resolve(filepath.Dir(row.File), strings.TrimSpace(ext))
	}
	// The kind and the purchases as the chain gives them.
	if doc, _, _, err := yamlx.LoadMergedWith(row.File, assets.FileOptions(assets.StrategyPathKeys, nil)); err == nil {
		if n := doc.Get("kind"); n != nil && n.IsStr {
			row.Kind = strings.ToLower(strings.TrimSpace(n.Str))
		}
		row.Buys = buysWords(doc)
		if u := doc.Get("universe"); u != nil {
			if f := u.Get("file"); f != nil && f.IsStr {
				row.Universe = yamlx.Rel(row.File, strings.TrimSpace(f.Str))
			}
			if l := u.Get("layout"); l != nil && l.IsStr {
				row.Layout = layoutRef(filepath.Dir(row.File), strings.TrimSpace(l.Str))
			}
		}
	}
	buys := 0
	if info, err := checkStrategyFile(row.File, scheme, set); err != nil {
		row.Errors = append(row.Errors, uiTexts(err)...)
	} else if info != nil && info.Universe != nil {
		buys = info.Universe.Stats.Accepted
	}
	if buys == 0 {
		if t, ok := mergedList(row.File, "templates"); ok {
			buys = t
		}
	}
	row.Text = strategyKindText(row.Kind, buys)
	return row
}

// buysWords is what a strategy (its file's tree, its chain merged)
// reinvests in, in words: each share of its mix (weights, or a constant
// mix's targets) by its template's term and rating, largest first, cash
// as cash: "60% 10-year A, 40% 5-year BBB". "" when it gives no mix.
func buysWords(doc *yamlx.Node) string {
	mix := doc.Get("weights")
	if mix == nil || mix.Kind != yamlx.MapNode {
		mix = doc.Get("targets")
	}
	if mix == nil || mix.Kind != yamlx.MapNode {
		return ""
	}
	what := map[string]string{} // template name -> "10-year A"
	if ts := doc.Get("templates"); ts != nil {
		for _, t := range ts.Items {
			n := t.Get("name")
			if n == nil || !n.IsStr {
				continue
			}
			var parts []string
			if y := t.Get("term_years"); y != nil && !y.IsStr {
				parts = append(parts, y.Raw+"-year")
			}
			if r := t.Get("rating"); r != nil && r.IsStr {
				parts = append(parts, strings.TrimSpace(r.Str))
			}
			if len(parts) > 0 {
				what[n.Str] = strings.Join(parts, " ")
			}
		}
	}
	type share struct {
		x    float64
		name string
	}
	var shares []share
	for i, k := range mix.Keys {
		v := mix.Values[i]
		if v == nil || v.IsStr {
			continue
		}
		x, err := yamlx.ParseFinite(v.Raw)
		if err != nil || x == 0 {
			continue
		}
		name := what[k]
		switch {
		case strings.EqualFold(k, "cash"):
			name = "cash"
		case name == "":
			name = k // a template the file describes no further: its name
		}
		shares = append(shares, share{x, name})
	}
	sort.SliceStable(shares, func(i, j int) bool { return shares[i].x > shares[j].x })
	var out []string
	for _, sh := range shares {
		out = append(out, shareWord(sh.x)+" "+sh.name)
	}
	return strings.Join(out, ", ")
}

// mergedList is the length of a strategy file's list key, as its chain
// gives it.
func mergedList(path, key string) (int, bool) {
	doc, _, _, err := yamlx.LoadMergedWith(path, assets.FileOptions(assets.StrategyPathKeys, nil))
	if err != nil {
		return 0, false
	}
	text, _ := doc.Canonical()
	var m map[string]any
	if yamlx.Unmarshal(text, &m) != nil {
		return 0, false
	}
	l, ok := m[key].([]any)
	return len(l), ok
}

// checkStrategyFile checks a strategy file on the pool's rating scheme and
// the projection's scenarios (set nil: none). No date is read (PJ1a §5):
// what it buys and when is a run's.
func checkStrategyFile(path, scheme string, set *projection.Settings) (*assets.StrategyInfo, error) {
	var opts assets.LoadOptions
	if set != nil {
		opts = assets.LoadOptions{InterestRates: set.InterestRates}
	}
	return assets.CheckStrategy(path, scheme, time.Time{}, opts)
}

// ---- changes ---------------------------------------------------------------

type portfoliosReq struct {
	Action string   `json:"action"`
	Name   string   `json:"name"` // the portfolio (or strategy) acted on, or the new one's name
	Tags   []string `json:"tags"`
	// Start is how a new portfolio's assumptions start: blank, copy or
	// extend From's; How is a duplicate's: copy, share or extend.
	Start string `json:"start"`
	From  string `json:"from"`
	How   string `json:"how"`
	// Kind is a new strategy's kind; Start, for a buying kind, its first
	// table: ladder or empty.
	Kind string `json:"kind"`
	// A portfolio's file: its role (holdings or cashflows), the file and
	// its layout (absolute, or a built-in's name); Old is the file a
	// Replace replaces.
	Role   string `json:"role"`
	File   string `json:"file" path:"file"`
	Layout string `json:"layout" path:"file"`
	Old    string `json:"old" path:"file"`
}

func (s *Server) postPortfolios(r *http.Request) (any, error) {
	req, err := decode[portfoliosReq](r)
	if err != nil {
		return nil, err
	}
	if err := s.changePortfolios(req); err != nil {
		return failed(err), nil
	}
	return map[string]any{"ok": true, "errors": []string{}, "list": s.listPortfolios()}, nil
}

func (s *Server) postStrategies(r *http.Request) (any, error) {
	req, err := decode[portfoliosReq](r)
	if err != nil {
		return nil, err
	}
	if err := s.changeStrategies(req); err != nil {
		return failed(err), nil
	}
	return map[string]any{"ok": true, "errors": []string{}, "list": s.listPortfolios()}, nil
}

// reservedPortfolio reports whether a name may not be a portfolio's, in
// any case: it would be an output column suffix beside the classes' (18a).
// The engine's rule (runner.ReservedPortfolioName).
func reservedPortfolio(name string) bool { return runner.ReservedPortfolioName(name) }

// checkTags checks tags: letters, digits, _ and -.
func checkTags(tags []string) error {
	for _, t := range tags {
		if !productName.MatchString(t) {
			return fmt.Errorf("tag %q may use only letters, digits, _ and -", t)
		}
	}
	return nil
}

// newPortfolioFile writes a new portfolio assumptions file for name: the
// defaults, a copy of from's (absolute), or a file extending it.
func (s *Server) newPortfolioFile(dir, name, start, from string) (string, error) {
	path := filepath.Join(dir, portfolioDir, name+"_assumptions.yaml")
	if s.files().Exists(path) {
		return "", fmt.Errorf("%s already exists: choose another name", path)
	}
	v := upgrade.Current(upgrade.KindPortfolio)
	var body string
	switch start {
	case "", "blank":
		body = fmt.Sprintf("# Portfolio assumptions for %s, saved by the Actuarigo GUI: its rating scheme, default method\n# and sale priority (each asset class has its own assumptions). Paths are relative to this file.\n\nformat_version: %d\n\nratings: {scheme: letters}\ndefaults:\n  method: par_decrement\n", name, v)
	case "copy":
		var err error
		if body, err = rebaseCopy(s.files(), from, path, assets.PortfolioPathKeys); err != nil {
			return "", err
		}
	case "extend":
		body = extendStub(from, path, "Portfolio assumptions for", name, v)
	default:
		return "", fmt.Errorf("unknown start %q: blank, copy or extend", start)
	}
	if err := s.files().Write(path, []byte(body)); err != nil {
		return "", err
	}
	return path, nil
}

// changePortfolios carries out a portfolio change on the model.
func (s *Server) changePortfolios(req portfoliosReq) error {
	model := s.modelPath()
	if model == "" {
		return errNoModel
	}
	if s.run.isRunning() {
		return errors.New("a run is in progress: change the portfolios when it has finished")
	}
	dir := filepath.Dir(model)
	ps, _, err := modelAssets(s.files(), model)
	if err != nil {
		return err
	}
	find := func(name string) int {
		return slices.IndexFunc(ps, func(p portfolioForm) bool { return p.Name == name })
	}
	newName := func(n string) error {
		switch {
		case !productName.MatchString(n):
			return fmt.Errorf("name %q may use only letters, digits, _ and -", n)
		case reservedPortfolio(n):
			return fmt.Errorf("%q names a sector or an output column: choose another name", n)
		case slices.ContainsFunc(ps, func(p portfolioForm) bool { return strings.EqualFold(p.Name, n) }):
			return fmt.Errorf("name %q is already used", n)
		}
		return nil
	}
	switch req.Action {
	case "create":
		if err := newName(req.Name); err != nil {
			return err
		}
		if err := checkTags(req.Tags); err != nil {
			return err
		}
		raw, _, err := readDoc(s.files(), model)
		if err != nil {
			return err
		}
		// Asked before its assumptions file is written.
		if err := s.baseListRefused(docReq{Kind: docProjection, Path: model, Values: map[string]any{"asset_portfolios": []any{req.Name}}}, raw); err != nil {
			return err
		}
		from := ""
		if req.Start == "copy" || req.Start == "extend" {
			i := find(req.From)
			if i < 0 || ps[i].Assumptions == "" {
				return fmt.Errorf("no portfolio %q with assumptions to start from", req.From)
			}
			from = resolve(dir, ps[i].Assumptions)
		}
		path, err := s.newPortfolioFile(dir, req.Name, req.Start, from)
		if err != nil {
			return err
		}
		ps = append(ps, portfolioForm{Name: req.Name, Tags: req.Tags, Classes: []classForm{}, Assumptions: relTo(dir, path)})
	case "duplicate":
		i := find(req.From)
		if i < 0 {
			return fmt.Errorf("the model has no portfolio %s", req.From)
		}
		if err := newName(req.Name); err != nil {
			return err
		}
		// The holdings files are not copied: the new one starts with none.
		p := portfolioForm{Name: req.Name, Tags: slices.Clone(ps[i].Tags), Classes: []classForm{}, Assumptions: ps[i].Assumptions}
		if req.How != "share" {
			if ps[i].Assumptions == "" {
				return fmt.Errorf("%s has no assumptions file to %s", req.From, req.How)
			}
			path, err := s.newPortfolioFile(dir, req.Name, req.How, resolve(dir, ps[i].Assumptions))
			if err != nil {
				return err
			}
			p.Assumptions = relTo(dir, path)
		}
		ps = append(ps, p)
	case "set_tags":
		i := find(req.Name)
		if i < 0 {
			return fmt.Errorf("the model has no portfolio %s", req.Name)
		}
		if err := checkTags(req.Tags); err != nil {
			return err
		}
		ps[i].Tags = req.Tags
	case "add_file", "replace_file":
		i := find(req.Name)
		if i < 0 {
			return fmt.Errorf("the model has no portfolio %s", req.Name)
		}
		if req.File == "" {
			return errors.New("choose a file")
		}
		if req.Layout == "" {
			return errors.New("choose the file's format")
		}
		rec := ""
		switch req.Layout {
		case assets.BuiltinLegacyHoldings:
			rec = "legacy_holdings"
		case assets.BuiltinLegacyCashflows:
			rec = "legacy_external_cashflows"
		default:
			if rec, _ = layoutRecord(req.Layout); rec == "" {
				return fmt.Errorf("%s does not load as an asset file format", filepath.Base(req.Layout))
			}
		}
		// The part the file plays is its record's Role in layoutCatalogs,
		// the list that draws Holdings' Add buttons: a record offered
		// there is one a portfolio takes, and nothing else is.
		role := ""
		switch rec {
		case "legacy_holdings":
			role = "holdings"
		case "legacy_external_cashflows":
			role = "cashflows"
		default:
			if wc := wizardCatalogOf(rec); wc != nil {
				role = wc.Role
			}
		}
		if role == "" {
			return fmt.Errorf("%s reads %s files, not holdings or cash flows", filepath.Base(req.Layout), rec)
		}
		lay := req.Layout
		if !layout.Builtin(lay) {
			lay = relTo(dir, lay)
		}
		entry := assetFileForm{File: relInside(dir, req.File), Layout: lay}
		all := ps[i].files()
		same := func(f assetFileForm, path string) bool { return resolve(dir, f.File) == filepath.Clean(path) }
		if req.Action == "replace_file" {
			cur, set, ok := ps[i].fileEntry(role, func(f assetFileForm) bool { return same(f, req.Old) })
			if !ok {
				return fmt.Errorf("%s has no %s file %s of that kind to replace", req.Name, role, filepath.Base(req.Old))
			}
			if !same(cur, req.File) && slices.ContainsFunc(all, func(f assetFileForm) bool { return same(f, req.File) }) {
				return fmt.Errorf("%s reads %s already", req.Name, filepath.Base(req.File))
			}
			set(entry)
		} else {
			if slices.ContainsFunc(all, func(f assetFileForm) bool { return same(f, req.File) }) {
				return fmt.Errorf("%s reads %s already", req.Name, filepath.Base(req.File))
			}
			if err := addClassFile(&ps, i, dir, rec, entry); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("unknown action %q", req.Action)
	}
	return s.writePortfolios(model, ps)
}

// writePortfolios writes the model's asset_portfolios.
func (s *Server) writePortfolios(model string, ps []portfolioForm) error {
	return s.changeDoc(docProjection, model, func(v map[string]any) {
		items := []any{}
		for _, p := range ps {
			m := map[string]any{"name": p.Name, "assumptions": p.Assumptions}
			if len(p.Tags) > 0 {
				m["tags"] = anyList(p.Tags)
			}
			m["classes"] = classItems(p.Classes)
			items = append(items, m)
		}
		v["asset_portfolios"] = items
	})
}

// classItems are a portfolio's classes as the model writes them, blank
// keys left out.
func classItems(cs []classForm) []any {
	out := []any{}
	for _, c := range cs {
		m := map[string]any{"name": c.Name}
		if c.Type != "" {
			m["type"] = c.Type
		}
		m["file"], m["layout"] = c.File, c.Layout
		if c.Assumptions != "" {
			m["assumptions"] = c.Assumptions
		}
		if len(c.Companions) > 0 {
			m["companions"] = fileItems(c.Companions)
		}
		if len(c.Cashflows) > 0 {
			m["cashflows"] = fileItems(c.Cashflows)
		}
		out = append(out, m)
	}
	return out
}

// fileEntry is the portfolio's file of role (holdings: a class's holdings
// or companion file; cashflows: a class's cash flow file) that match
// picks, and how to set it; ok false for none.
func (p *portfolioForm) fileEntry(role string, match func(assetFileForm) bool) (cur assetFileForm, set func(assetFileForm), ok bool) {
	for i := range p.Classes {
		c := &p.Classes[i]
		if role == "cashflows" {
			for j := range c.Cashflows {
				if match(c.Cashflows[j]) {
					return c.Cashflows[j], func(f assetFileForm) { c.Cashflows[j] = f }, true
				}
			}
			continue
		}
		if h := (assetFileForm{File: c.File, Layout: c.Layout}); match(h) {
			return h, func(f assetFileForm) { c.File, c.Layout = f.File, f.Layout }, true
		}
		for j := range c.Companions {
			if match(c.Companions[j]) {
				return c.Companions[j], func(f assetFileForm) { c.Companions[j] = f }, true
			}
		}
	}
	return assetFileForm{}, nil, false
}

// addClassFile adds a file to portfolio i of ps by its record rec: a
// holdings record (or the built-in legacy holdings) is a new class, named
// after the file (unique in the model); a companion record joins the first
// class whose type takes it; cash flows the first external class (or one
// read through the built-in legacy layout).
func addClassFile(ps *[]portfolioForm, i int, dir, rec string, f assetFileForm) error {
	p := &(*ps)[i]
	typeOf := func(c classForm) string { return classTypeOf(dir, c) }
	switch rec {
	case assets.RecordBondHoldings, assets.RecordMortgageHoldings, assets.RecordStructuredHoldings, assets.RecordExternalHoldings, "legacy_holdings":
		// The file's name as it is (AC1b: a class name is any one line of
		// text), unique in the model in any case.
		name := strings.TrimSpace(strings.TrimSuffix(filepath.Base(f.File), filepath.Ext(f.File)))
		if name == "" {
			name = "class"
		}
		taken := func(n string) bool {
			for _, q := range *ps {
				if slices.ContainsFunc(q.Classes, func(c classForm) bool { return strings.EqualFold(c.Name, n) }) {
					return true
				}
			}
			return false
		}
		for k, stem := 2, name; taken(name); k++ {
			name = fmt.Sprintf("%s %d", stem, k)
		}
		p.Classes = append(p.Classes, classForm{Name: name, File: f.File, Layout: f.Layout})
		return nil
	case assets.RecordExternalCashflows, "legacy_external_cashflows":
		for j := range p.Classes {
			if c := &p.Classes[j]; c.Layout == assets.BuiltinLegacyHoldings || typeOf(*c) == assets.ClassExternal {
				c.Cashflows = append(c.Cashflows, f)
				return nil
			}
		}
		return fmt.Errorf("%s has no external holdings to read cash flows for: add the external holdings file first", p.Name)
	}
	for j := range p.Classes {
		if c := &p.Classes[j]; slices.Contains(assets.ClassCompanions(typeOf(*c)), rec) {
			c.Companions = append(c.Companions, f)
			return nil
		}
	}
	return fmt.Errorf("%s has no holdings that take a %s file: add their holdings file first", p.Name, rec)
}

func fileItems(fs []assetFileForm) []any {
	out := []any{}
	for _, f := range fs {
		out = append(out, map[string]any{"file": f.File, "layout": f.Layout})
	}
	return out
}

func anyList(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

// newStrategyBody is a new strategy file's text: kind none needs nothing
// more; a buying kind starts with its shortfall rule and a cash rate (it can
// leave cash negative, so it needs one), and what a bought bond costs is the
// portfolio's (no bought_assets). start "ladder" adds the simple corporate
// ladder (A-rated 2, 5, 7, 10 and 20 years, 20% each; for target_mix a
// bucket per bond, 20% each), priced off spreads (the spread table, relative
// to the new file; "" for none); start "" or "empty" leaves what it buys to
// its page: the file does not load until it has it.
func newStrategyBody(name, kind, start, spreads string) (string, error) {
	v := upgrade.Current(upgrade.KindStrategy)
	head := fmt.Sprintf("# Reinvestment strategy %s, saved by the Actuarigo GUI: what the pool does with cash.\n# Paths are relative to this file.\n\nformat_version: %d\n\n", name, v)
	switch kind {
	case assets.StrategyNone:
		return head + "kind: none\n", nil
	case assets.StrategyNewMoney, assets.StrategyTargetMix:
	default:
		return "", fmt.Errorf("internal error: unknown kind %q: none, invest_new_money or target_mix", kind)
	}
	var b strings.Builder
	b.WriteString(head + "kind: " + kind + "\n")
	switch start {
	case "", "empty":
	case "ladder":
		terms := []int{2, 5, 7, 10, 20}
		b.WriteString("templates:\n")
		for _, t := range terms {
			fmt.Fprintf(&b, "  - {name: corp_a_%dy, term_years: %d, frequency: 2, rating: A}\n", t, t)
		}
		b.WriteString("weights: {")
		for _, t := range terms {
			fmt.Fprintf(&b, "corp_a_%dy: 0.2, ", t)
		}
		b.WriteString("cash: 0}\n")
		if kind == assets.StrategyTargetMix {
			b.WriteString("buckets:\n")
			lo := 0
			for _, t := range terms {
				fmt.Fprintf(&b, "  - {name: years_%d_%d, term_band: [%d, %d], templates: [corp_a_%dy]}\n", lo, t, lo, t, t)
				lo = t
			}
			b.WriteString("targets: {")
			lo = 0
			for i, t := range terms {
				if i > 0 {
					b.WriteString(", ")
				}
				fmt.Fprintf(&b, "years_%d_%d: 0.2", lo, t)
				lo = t
			}
			b.WriteString("}\ntolerance: 0.05\n")
		}
		if spreads != "" {
			b.WriteString("spreads: {table: " + yamlString(spreads) + "}\n")
		}
	default:
		return "", fmt.Errorf("unknown start %q: ladder or empty", start)
	}
	b.WriteString("shortfall: sell_pro_rata\ncash: {rate: 0}   # what cash earns: a rate, or {tenor: 3m, spread: 0} on the scenarios\n")
	return b.String(), nil
}

// modelSpreads is the new money spread table of the model's first strategy
// that has one (absolute), or "".
func modelSpreads(files Files, dir string, ss []strategyForm) string {
	for _, st := range ss {
		file := resolve(dir, st.File)
		doc, _, _, err := yamlx.LoadMergedWith(file, assets.FileOptions(assets.StrategyPathKeys, nil))
		if err != nil {
			continue
		}
		if n := doc.At("spreads.table"); n != nil && n.IsStr && strings.TrimSpace(n.Str) != "" {
			if p := yamlx.Rel(file, strings.TrimSpace(n.Str)); files.Exists(p) {
				return p
			}
		}
	}
	return ""
}

// changeStrategies carries out a strategy change on the model.
func (s *Server) changeStrategies(req portfoliosReq) error {
	model := s.modelPath()
	if model == "" {
		return errNoModel
	}
	if s.run.isRunning() {
		return errors.New("a run is in progress: change the strategies when it has finished")
	}
	dir := filepath.Dir(model)
	_, ss, err := modelAssets(s.files(), model)
	if err != nil {
		return err
	}
	find := func(name string) int {
		return slices.IndexFunc(ss, func(x strategyForm) bool { return x.Name == name })
	}
	if req.Action == "move_weights" {
		i := find(req.Name)
		if i < 0 {
			return fmt.Errorf("the model has no strategy %s", req.Name)
		}
		return s.moveWeights(model, resolve(dir, ss[i].File))
	}
	switch {
	case !productName.MatchString(req.Name):
		return fmt.Errorf("name %q may use only letters, digits, _ and -", req.Name)
	case projection.ReservedStrategyName(req.Name):
		return errors.New("none means no strategy: choose another name")
	case slices.ContainsFunc(ss, func(x strategyForm) bool { return strings.EqualFold(x.Name, req.Name) }):
		return fmt.Errorf("name %q is already used", req.Name)
	}
	path := filepath.Join(dir, strategyDir, req.Name+".yaml")
	if s.files().Exists(path) {
		return fmt.Errorf("%s already exists: choose another name", path)
	}
	var body string
	switch req.Action {
	case "create":
		spreads := ""
		if req.Start == "ladder" {
			if p := modelSpreads(s.files(), dir, ss); p != "" {
				spreads = relTo(filepath.Dir(path), p)
			}
		}
		if body, err = newStrategyBody(req.Name, req.Kind, req.Start, spreads); err != nil {
			return err
		}
	case "duplicate":
		i := find(req.From)
		if i < 0 {
			return fmt.Errorf("the model has no strategy %s", req.From)
		}
		src := resolve(dir, ss[i].File)
		switch req.How {
		case "extend":
			body = extendStub(src, path, "Reinvestment strategy", req.Name, upgrade.Current(upgrade.KindStrategy))
		case "", "copy":
			if body, err = rebaseCopy(s.files(), src, path, assets.StrategyPathKeys); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unknown duplicate %q: copy or extend", req.How)
		}
	default:
		return fmt.Errorf("unknown action %q", req.Action)
	}
	if err := s.files().Write(path, []byte(body)); err != nil {
		return err
	}
	ss = append(ss, strategyForm{Name: req.Name, File: relTo(dir, path)})
	if err := s.writeStrategies(model, ss); err != nil {
		s.files().Remove(path)
		return err
	}
	return nil
}

// writeStrategies writes the model's asset_strategies.
func (s *Server) writeStrategies(model string, ss []strategyForm) error {
	return s.changeDoc(docProjection, model, func(v map[string]any) {
		items := []any{}
		for _, x := range ss {
			items = append(items, map[string]any{"name": x.Name, "file": x.File})
		}
		v["asset_strategies"] = items
	})
}

// checkPortfolioInRun checks a portfolio assumptions file as a run reads
// it: each of the model's portfolios on it loaded alone as a pool (its
// holdings layouts' attributes are what its rules may name), else the
// file alone.
// The file is read at path, in the place of the model's file as.
func (s *Server) checkPortfolioInRun(as, path string) error {
	model := s.modelPath()
	if model == "" {
		return checkDoc(nil, docPortfolio, path)
	}
	ps, _, _ := modelAssets(s.files(), model)
	dir := filepath.Dir(model)
	abs, _ := filepath.Abs(as)
	checked := false
	for _, p := range ps {
		if p.Assumptions == "" || resolve(dir, p.Assumptions) != abs || portfolioComplete(s.files(), dir, p) != "" {
			continue
		}
		checked = true
		if as != path {
			p.Assumptions = path
		}
		if row := summarizePortfolio(s.files(), dir, p, s.holdingsDate()); len(row.Errors) > 0 {
			return errors.New(strings.Join(row.Errors, "\n"))
		}
	}
	if checked {
		return nil
	}
	return checkDoc(nil, docPortfolio, path)
}

// checkStrategyInRun checks a strategy file on the model's rating scheme
// (its first portfolio's that loads) and the projection's valuation date
// and scenarios.
func (s *Server) checkStrategyInRun(path string) error {
	model := s.modelPath()
	scheme := ""
	var set *projection.Settings
	if model != "" {
		ps, _, _ := modelAssets(s.files(), model)
		for _, p := range ps {
			if p.Assumptions != "" {
				if a, err := assets.LoadPortfolioAssumptions(resolve(filepath.Dir(model), p.Assumptions), nil); err == nil {
					scheme = a.RatingScheme
					break
				}
			}
		}
		set = s.runSettings()
	}
	_, err := checkStrategyFile(path, scheme, set)
	return err
}

// universeRow is a purchase universe row as the strategy page shows it.
type universeRow struct {
	Name       string   `json:"name"`
	TermYears  float64  `json:"term_years"`
	CouponType string   `json:"coupon_type"`
	Frequency  int      `json:"frequency"`
	Rating     string   `json:"rating"`
	Spread     *float64 `json:"spread"`
	AssetClass string   `json:"asset_class"`
	Weight     *float64 `json:"weight"` // its weight column
	Bucket     string   `json:"bucket"`
}

// universeResp is a strategy's purchase universe: the file and its layout,
// its rows, or why they cannot be read.
type universeResp struct {
	File    string        `json:"file"`
	Layout  string        `json:"layout"`
	Builtin bool          `json:"builtin"`
	Rows    []universeRow `json:"rows"`
	Error   string        `json:"error,omitempty"`
	// Costs are what a bought bond costs when the strategy gives no
	// bought_assets: the portfolio's, or nil with no model portfolio.
	Costs *portfolioCosts `json:"costs"`
}

// portfolioCosts are a portfolio's investment expense, default rate and
// default multiplier as its page reads them (rules: [{when, value}]), for
// the strategy page's "blank: the portfolio's".
type portfolioCosts struct {
	Portfolio         string `json:"portfolio"`
	InvestmentExpense any    `json:"investment_expense"`
	DefaultRate       any    `json:"default_rate"`
	Scalars           any    `json:"scalars"`
}

// costPortfolio is the portfolio whose costs what a strategy buys takes:
// the first, in model order, of those the current projection selects (all
// the model's when it names none) that has an assumptions file and a
// class, its costs its first class's (as the pool reads them, AC1: blank
// for a class with no assumptions file); nil for none.
func (s *Server) costPortfolio() *portfolioCosts {
	model := s.modelPath()
	if model == "" {
		return nil
	}
	ps, _, _ := modelAssets(s.files(), model)
	var picked []string
	if run := s.prefs.RunFile; run != "" {
		if rf, err := loadRunFileOrDefault(run); err == nil {
			picked = rf.Portfolios
		}
	}
	for _, p := range ps {
		if p.Assumptions == "" || len(picked) > 0 && !slices.Contains(picked, p.Name) {
			continue
		}
		if len(p.Classes) == 0 {
			continue
		}
		if p.Classes[0].Assumptions == "" {
			return &portfolioCosts{Portfolio: p.Name}
		}
		d, err := s.loadDoc(docAssetClass, resolve(filepath.Dir(model), p.Classes[0].Assumptions), "")
		if err != nil || !d.Exists {
			continue
		}
		return &portfolioCosts{Portfolio: p.Name, InvestmentExpense: d.Values["investment_expense"], DefaultRate: d.Values["defaults.rate"], Scalars: d.Values["defaults.scalar_by_projection_year"]}
	}
	return nil
}

// strategyUniverse is GET /api/strategies/universe?path=: the purchase
// universe a strategy file names (through its chain), read through its
// layout as the strategy reads it.
func (s *Server) strategyUniverse(r *http.Request) (any, error) {
	path := r.URL.Query().Get("path")
	out := universeResp{Rows: []universeRow{}, Costs: s.costPortfolio()}
	row := describeStrategy(s.files(), filepath.Dir(path), strategyForm{Name: "", File: path}, "", nil)
	out.File, out.Layout = row.Universe, row.Layout
	out.Builtin = row.Layout == assets.BuiltinPurchaseUniverse
	if out.File == "" {
		return out, nil
	}
	rows, err := assets.ReadUniverseRows(out.File, out.Layout)
	if err != nil {
		out.Error = uiErr(err)
		return out, nil
	}
	for _, x := range rows {
		out.Rows = append(out.Rows, universeRow{Name: x.Name, TermYears: x.TermYears, CouponType: x.CouponType, Frequency: x.Frequency, Rating: x.Rating,
			Spread: x.Spread, AssetClass: x.AssetClass, Weight: x.Weight, Bucket: x.Bucket})
	}
	return out, nil
}

// moveWeights moves a strategy's weights from its universe's weight column
// to the strategy file's weights: (the YAML), by row name, and stops its
// format reading the column, so the universe file itself is never
// rewritten (a row weighted in both places is an error). Refused for the
// built-in format, and for a format another strategy reads too.
func (s *Server) moveWeights(model, path string) error {
	dir := filepath.Dir(model)
	_, ss, err := modelAssets(s.files(), model)
	if err != nil {
		return err
	}
	row := describeStrategy(s.files(), filepath.Dir(path), strategyForm{File: path}, "", nil)
	switch {
	case row.Universe == "":
		return errors.New("the strategy has no file of what it buys: choose one on its page")
	case row.Layout == assets.BuiltinPurchaseUniverse || layout.Builtin(row.Layout):
		return errors.New("the built-in format reads the file's share column: give the file a format of its own first (Assets › File formats › New file format…)")
	}
	abs, _ := filepath.Abs(path)
	for _, st := range ss {
		if f, _ := filepath.Abs(resolve(dir, st.File)); f != abs {
			if other := describeStrategy(s.files(), dir, st, "", nil); other.Layout == row.Layout {
				return fmt.Errorf("strategy %s reads its file of what it buys through %s too: give this file a format of its own first", st.Name, filepath.Base(row.Layout))
			}
		}
	}
	rows, err := assets.ReadUniverseRows(row.Universe, row.Layout)
	if err != nil {
		return err
	}
	weights := map[string]any{}
	for _, x := range rows {
		if x.Weight != nil {
			weights[x.Name] = *x.Weight
		}
	}
	if len(weights) == 0 {
		return errors.New("the file's share column is empty: nothing to move")
	}
	raw, err := s.files().Read(row.Layout)
	if err != nil {
		return err
	}
	p, err := yamlx.NewPatch(raw)
	if err != nil {
		return err
	}
	if err := p.Delete("fields.weight"); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(row.Layout), err)
	}
	if err := s.changeDoc(docStrategy, path, func(v map[string]any) {
		m, _ := v["weights"].(map[string]any)
		if m == nil {
			m = map[string]any{}
		}
		for k, w := range weights {
			m[k] = w
		}
		v["weights"] = m
	}); err != nil {
		return err
	}
	if err := s.files().Write(row.Layout, p.Bytes()); err != nil {
		return err
	}
	if _, err := assets.LoadLayout(row.Layout); err != nil {
		s.files().Write(row.Layout, raw)
		return fmt.Errorf("%s does not load without its share column: %w", filepath.Base(row.Layout), err)
	}
	return nil
}

// holdingsDate is the valuation date the asset pages read holdings files
// at: the run's projection's, read from its own file (ownDate, as a
// projection's own dates are read), the date a run uses, so a field read
// from a table along a holding index shows the value a run uses. Nothing
// else on the pages is placed in time. Zero when the file gives none: the
// table's first row.
func (s *Server) holdingsDate() time.Time {
	p := s.runProjectionPath()
	if p == "" {
		return time.Time{}
	}
	d, err := yamlx.ParseDate(ownDate(s.files(), p, "valuation_date"))
	if err != nil {
		return time.Time{}
	}
	return d
}
