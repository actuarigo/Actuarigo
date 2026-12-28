package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/modeltables"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/reserves"
	"github.com/goccy/go-yaml"
)

func (s *Server) routes() {
	m := s.mux
	s.reportingRoutes()
	s.valuationRoutes()
	s.valuationsRoutes()
	s.structureRoutes()
	s.productReserveRoutes()
	m.HandleFunc("POST /api/ping", handle(s.ping))
	m.HandleFunc("POST /api/unsaved", handle(s.postUnsaved))    // the page's unsaved mark, for the window (window.go)
	m.HandleFunc("POST /api/open-link", handle(s.postOpenLink)) // an outside link, in the system browser (window.go)
	m.HandleFunc("POST /api/pick", handle(s.postPick))          // the window's own Open dialog, when it has one (window.go)
	m.HandleFunc("POST /api/bye", handle(func(r *http.Request) (any, error) {
		s.tabs.bye(r.URL.Query().Get("id"), time.Now())
		return "ok", nil
	}))
	m.HandleFunc("GET /api/state", handle(s.getState))
	m.HandleFunc("GET /api/run-file", handle(s.getRunFile))
	m.HandleFunc("POST /api/run-file", handle(s.selectRunFile))
	m.HandleFunc("POST /api/models/open", handle(s.postOpenModel))      // open a model folder (models.go)
	m.HandleFunc("GET /api/models/recent", handle(s.getRecentModels))   // Recent models (models.go)
	m.HandleFunc("POST /api/models/recent", handle(s.postRecentModels)) // one taken off the list
	m.HandleFunc("GET /api/models/start", handle(s.getStartScreen))     // the start screen (startscreen.go)
	m.HandleFunc("POST /api/models/new", handle(s.postNewModel))        // New model (makemodel.go)
	m.HandleFunc("POST /api/models/copy", handle(s.postCopyModel))      // Save model as
	m.HandleFunc("POST /api/check", handle(s.check))
	m.HandleFunc("POST /api/run", handle(s.startRun))
	m.HandleFunc("POST /api/run/stop", handle(s.stopRun))
	m.HandleFunc("POST /api/run/queue", handle(s.startQueue))
	m.HandleFunc("GET /api/run/status", handle(s.runStatus))
	m.HandleFunc("GET /api/browse", s.browse)
	m.HandleFunc("GET /api/file", handle(s.getFile))
	m.HandleFunc("POST /api/file", handle(s.putFile))
	m.HandleFunc("GET /api/outputs", handle(s.outputs))
	m.HandleFunc("GET /api/runs", handle(s.runs))
	m.HandleFunc("GET /api/csv", handle(s.csvPreview))
	m.HandleFunc("POST /api/reveal", handle(s.reveal))
	m.HandleFunc("POST /api/open", handle(s.openOutput))
	m.HandleFunc("POST /api/sensitivities/create", handle(s.createSensitivity))
	m.HandleFunc("GET /api/sensitivities/effects", handle(s.sensitivityEffects))
	m.HandleFunc("GET /api/sensitivities/changes", handle(s.sensitivityChanges))
	m.HandleFunc("POST /api/sensitivities/target", handle(s.sensitivityTarget))
	m.HandleFunc("GET /api/sensitivities/lost-item", handle(s.lostItemOf))
	m.HandleFunc("POST /api/sensitivities/lost-item", handle(s.repairLostItem))
	m.HandleFunc("POST /api/sensitivities/rename", handle(s.sensitivityRename))
	m.HandleFunc("GET /api/layout/every", handle(s.everyProductLayout))
	m.HandleFunc("GET /api/layout/stress", handle(s.stressPage))
	m.HandleFunc("GET /api/layout/financials", handle(s.financialsPage))
	m.HandleFunc("GET /api/layout/strategy", handle(s.strategyPage))
	m.HandleFunc("POST /api/sensitivities/strategy", handle(s.sensStrategy))
	m.HandleFunc("GET /api/sensitivities/asset-scope", handle(s.assetScope))
	m.HandleFunc("POST /api/sensitivities/result", handle(s.sensitivityResult))
	m.HandleFunc("GET /api/schema", handle(s.getSchema))
	m.HandleFunc("GET /api/doc", handle(s.getDoc))
	m.HandleFunc("POST /api/doc", handle(s.saveDoc))
	m.HandleFunc("POST /api/doc/preview", handle(s.previewDoc))
	m.HandleFunc("GET /api/templates", handle(s.getTemplates))
	m.HandleFunc("GET /api/inforce/summary", handle(s.inforceSummary))
	m.HandleFunc("GET /api/new-sales", handle(s.newSales))
	m.HandleFunc("GET /api/newsales/recent", handle(s.recentIssues))
	m.HandleFunc("GET /api/newsales/plan", handle(s.salesPlan))
	m.HandleFunc("POST /api/newsales/plan", handle(s.saveSalesPlan))
	m.HandleFunc("POST /api/newsales/check", handle(s.salesCheck))
	m.HandleFunc("GET /api/newsales/fields", handle(s.salesFields))
	m.HandleFunc("POST /api/inforce/keep-preview", handle(s.keepPreview))
	m.HandleFunc("POST /api/inforce/attach", handle(s.attachInforce))
	m.HandleFunc("GET /api/layouts", handle(s.layouts))
	m.HandleFunc("GET /api/layouts/open", handle(s.layoutOpen))
	m.HandleFunc("GET /api/layouts/catalogs", handle(s.layoutCatalogs))
	m.HandleFunc("GET /api/layouts/assets", handle(s.assetLayouts))
	m.HandleFunc("POST /api/layouts/duplicate", handle(s.duplicateAssetLayout))
	m.HandleFunc("POST /api/layouts/sniff", handle(s.layoutSniff))
	m.HandleFunc("POST /api/layouts/preview", handle(s.layoutPreview))
	m.HandleFunc("POST /api/layouts/save", handle(s.layoutSave))
	m.HandleFunc("POST /api/layouts/attribute", handle(s.declareAttribute))
	m.HandleFunc("GET /api/help", handle(s.getHelp))
	m.HandleFunc("GET /help/img/{file}", s.getHelpImage)
	m.HandleFunc("GET /api/search-index", handle(s.searchIndex))
	m.HandleFunc("GET /api/generators", handle(s.listGenerators))
	m.HandleFunc("POST /api/generate", handle(s.startGenerate))
	m.HandleFunc("GET /api/generate/status", handle(s.generateStatus))
	m.HandleFunc("GET /api/home", handle(s.getHome))
	m.HandleFunc("GET /api/projections", handle(s.getProjections))
	m.HandleFunc("POST /api/projections", handle(s.postProjections))
	m.HandleFunc("GET /api/projection/scope", handle(s.getProjectionScope))
	m.HandleFunc("GET /api/scenario-sets", handle(s.getScenarioSets))
	m.HandleFunc("POST /api/scenario-sniff", handle(s.postScenarioSniff))
	m.HandleFunc("POST /api/scenario-save", handle(s.postScenarioSave))
	m.HandleFunc("POST /api/remove", handle(s.remove))
	m.HandleFunc("POST /api/assets/starter", handle(s.starterAssets))
	m.HandleFunc("GET /api/portfolios", handle(s.getPortfolios))
	m.HandleFunc("POST /api/portfolios", handle(s.postPortfolios))
	m.HandleFunc("GET /api/portfolios/holdings", handle(s.getHoldingsTable))
	m.HandleFunc("POST /api/products", handle(s.postProducts))
	m.HandleFunc("POST /api/asset-classes", handle(s.postAssetClasses))
	m.HandleFunc("GET /api/asset-classes/summary", handle(s.assetClassSummary))
	m.HandleFunc("POST /api/strategies", handle(s.postStrategies))
	m.HandleFunc("POST /api/describe", handle(s.describe))
	m.HandleFunc("POST /api/charges/coi-check", handle(s.chargesCOICheck))
	m.HandleFunc("GET /api/table/describe", handle(s.tableDescribe))
	m.HandleFunc("GET /api/table/grid", handle(s.tableGridAt))
	m.HandleFunc("GET /api/table/input", handle(s.tableInputAt))
	m.HandleFunc("GET /api/library", handle(s.libraryList))
	m.HandleFunc("POST /api/library/use", handle(s.libraryUse))
	m.HandleFunc("POST /api/table/write", handle(s.tableWrite))
	m.HandleFunc("POST /api/table/take-back", handle(s.tableTakeBack))
	m.HandleFunc("POST /api/table/check", handle(s.tableCheck))
	m.HandleFunc("GET /api/tables", handle(s.tablesBrowse))
	m.HandleFunc("POST /api/tables/add", handle(s.tablesAdd))
	m.HandleFunc("POST /api/tables/pick", handle(s.tablePick))
	m.HandleFunc("GET /api/tables/export", handle(s.tablesExportStart))
	m.HandleFunc("POST /api/tables/export", handle(s.tablesExport))
	m.HandleFunc("POST /api/tables/import", handle(s.tablesImport))
	m.HandleFunc("POST /api/tables/import/apply", handle(s.tablesImportApply))
	m.HandleFunc("GET /api/strategies/universe", handle(s.strategyUniverse))
	m.HandleFunc("GET /api/deals", handle(s.getDeals))
	m.HandleFunc("POST /api/deals", handle(s.postDeals))
	m.HandleFunc("POST /api/reinsurance/check", handle(s.reinsuranceCheck))
	m.HandleFunc("POST /api/rate-table/check", handle(s.rateTableCheck))
}

// resolve reads a path as written in a file in the folder base
// (yamlx.Resolve).
func resolve(base, p string) string { return yamlx.Resolve(base, p) }

// tableIn is a table key's value read in the folder dir: a file resolved
// against it, a flat rate (assumptions.FlatRate) as written.
func tableIn(dir, p string) string {
	if _, ok := assumptions.FlatRate(p); ok {
		return strings.TrimSpace(p)
	}
	return resolve(dir, p)
}

// relTo writes an absolute path relative to base when it can, so saved
// configs keep working when the folder is moved or shared (yamlx.RelTo).
func relTo(base, p string) string { return yamlx.RelTo(base, p) }

// relInside is relTo for a file inside base only: one outside it stays
// absolute, so it keeps working when the model folder moves without it.
func relInside(base, p string) string {
	if r := relTo(base, p); r != ".." && !strings.HasPrefix(r, "../") {
		return r
	}
	return p
}

func (s *Server) getState(r *http.Request) (any, error) {
	wd, _ := os.Getwd()
	on := s.reportingOn()
	return map[string]any{"run_file": s.prefs.RunFile, "cwd": wd, "product_types": productTypeList(), "projection": s.modelPath(), "model_open": s.openModelPath() != "", "run_projection": s.runProjectionPath(), "menus": shownMenus(), "hidden_routes": hiddenRoutes(), "reporting_on": on, "about": s.about(), "window": s.inWindow(), "title": s.title()}, nil
}

// projectionForm is the projection YAML as the page edits it: paths as
// written, relative to the projection file.
type projectionForm struct {
	ValuationDate string `yaml:"valuation_date" json:"valuation_date"`
	HorizonYears  int    `yaml:"horizon_years" json:"horizon_years" blank:"50" blankclass:"feature"`
	TimeStep      string `yaml:"time_step" json:"time_step"`
	// CashFlowTiming is τ, the share of the month gone when every cash flow
	// is paid; nil leaves the key out (the default, 0.5).
	CashFlowTiming *float64   `yaml:"cash_flow_timing,omitempty" json:"cash_flow_timing" blank:"0" blankclass:"feature"`
	Lines          []lineForm `yaml:"lines_of_business" json:"lines"`
}

type lineForm struct {
	AllowDuplicateIDs bool   `yaml:"allow_duplicate_ids,omitempty" json:"allow_duplicate_ids,omitempty"`
	Name              string `yaml:"name" json:"name"`
	Product           string `yaml:"product,omitempty" json:"product"`
	Inforce           string `yaml:"inforce,omitempty" json:"inforce"`               // "" on a new-sales line
	InforceLayout     string `yaml:"inforce_layout,omitempty" json:"inforce_layout"` // a linked line's is its parent's
	Assumptions       string `yaml:"assumptions,omitempty" json:"assumptions"`       // a linked line's default is its parent's
	// The product's reserve method and the keys that go with it
	// (projection.ReserveSetting); blank is no reserve.
	ReserveMethod              string `yaml:"reserve_method,omitempty" json:"reserve_method,omitempty"`
	ReserveAnchor              string `yaml:"reserve_anchor,omitempty" json:"reserve_anchor,omitempty"`
	ReserveAnchorMissingGroups string `yaml:"reserve_anchor_missing_groups,omitempty" json:"reserve_anchor_missing_groups,omitempty"`
	StatutoryBasis             string `yaml:"statutory_basis,omitempty" json:"statutory_basis,omitempty"`
	Nonforfeiture              string `yaml:"nonforfeiture,omitempty" json:"nonforfeiture,omitempty"` // blank uses the run's
	Ledger                     string `yaml:"ledger,omitempty" json:"ledger,omitempty"`               // optional: the line's ledger CSV
	// Reinsurance is the key as written: a treaty file (a string; blank or
	// none is none), or a list of them, each a path or {file,
	// allowance_overrides} (treatyPaths reads the files).
	Reinsurance any    `yaml:"reinsurance,omitempty" json:"reinsurance,omitempty"`
	NewBusiness string `yaml:"new_business,omitempty" json:"new_business,omitempty"` // a new-sales line's sales plan (on an in-force line: the old form)
	NewSalesOf  string `yaml:"new_sales_of,omitempty" json:"new_sales_of,omitempty"` // a linked new-sales line's parent
	// KeepRecords are the rules on the rows the line uses (keep_records),
	// as written; nil: every row.
	KeepRecords []map[string]any `yaml:"keep_records,omitempty" json:"keep_records,omitempty"`

	FundByDepositYear string `yaml:"fund_by_deposit_year,omitempty" json:"fund_by_deposit_year,omitempty"` // optional: the line's fund by deposit year CSV
}

// treatyPaths are the treaty files a line's reinsurance key names, as
// written: none for a blank key or none, one for a file, the list's files
// for a list.
func treatyPaths(v any) []string { return modeltables.TreatyPaths(v) }

func readProjection(path string) (projectionForm, error) {
	var p projectionForm
	raw, err := disk.Read(path)
	if err != nil {
		return p, err
	}
	if err := yamlx.CheckFinite(raw, path); err != nil {
		return p, err
	}
	err = yamlx.NewDecoder(raw, yaml.DisallowUnknownField()).Decode(&p)
	return p, err
}

// projectionLines reads a projection's lines of business, whatever else the
// file has (scenarios, new business): paths as written, a linked line's
// inherited keys filled in from its parent (inheritLines).
func projectionLines(path string) ([]lineForm, error) {
	raw, err := disk.Read(path)
	if err != nil {
		return nil, err
	}
	return linesOf(raw)
}

// linesOf is projectionLines on the file's bytes.
func linesOf(raw []byte) ([]lineForm, error) {
	var p struct {
		Lines []lineForm `yaml:"lines_of_business"`
	}
	err := yamlx.Unmarshal(raw, &p)
	return inheritLines(p.Lines), err
}

// runFileResp is a run file and its projection, for the page's forms.
type runFileResp struct {
	Path              string          `json:"path"`
	Exists            bool            `json:"exists"`
	Run               runner.RunFile  `json:"run"`
	Projection        *projectionForm `json:"projection"`
	ProjectionPath    string          `json:"projection_path"` // absolute
	ProjectionError   string          `json:"projection_error,omitempty"`
	ProjectionMissing bool            `json:"projection_missing,omitempty"`
	// Layouts are the in-force layouts in the inforce/ folder next to the
	// projection YAML, relative to it, for the lines' layout choices.
	Layouts []string `json:"layouts"`
}

// loadRunFileOrDefault reads a run file, or gives the defaults when it does
// not exist yet.
func loadRunFileOrDefault(path string) (runner.RunFile, error) {
	rf, err := runner.LoadRunFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return runner.DefaultRunFile(), nil
	}
	return rf, err
}

// getRunFile reads a run file (path, or the current one) and what its page
// offers; it changes nothing.
func (s *Server) getRunFile(r *http.Request) (any, error) {
	resp, err := s.runFileFor(r.URL.Query().Get("path"), r.URL.Query().Get("projection"))
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// selectRunFile ({path}) makes a run file the current projection, saved in
// the preferences, and answers as getRunFile does.
func (s *Server) selectRunFile(r *http.Request) (any, error) {
	req, err := decode[pathReq](r)
	if err != nil {
		return nil, err
	}
	resp, err := s.runFileFor(req.Path, "")
	if err != nil {
		return nil, err
	}
	s.prefs.RunFile = resp.Path
	s.savePrefs()
	return resp, nil
}

// runFileFor reads a run file (the current one when path is ""), with the
// model's layouts and basis files and its projection; projection, when
// given, stands in for the projection file the run file names.
func (s *Server) runFileFor(path, projection string) (runFileResp, error) {
	if path == "" {
		path = s.prefs.RunFile
	}
	path, _ = filepath.Abs(path)
	resp := runFileResp{Path: path, Run: runner.DefaultRunFile()}
	if rf, err := runner.LoadRunFile(path); err == nil {
		resp.Run, resp.Exists = rf, true
	} else if !errors.Is(err, os.ErrNotExist) {
		return runFileResp{}, err
	} else if m := s.heldModel(path); m != "" {
		resp.Run.Projection = relTo(filepath.Dir(path), m) // no projection: the model
	}
	// The page may ask for a different projection file than the run file names.
	projRel := resp.Run.Projection
	if projection != "" {
		projRel = relTo(filepath.Dir(path), projection)
		resp.Run.Projection = projRel
	}
	resp.ProjectionPath = resolve(filepath.Dir(path), projRel)
	resp.Layouts = []string{}
	// The layouts are the model's: those next to the
	// projection holding the lines (a projection's own file, in
	// projections/, holds none).
	pdir := filepath.Dir(modelOf(&s.parsed, s.files(), resp.ProjectionPath))
	for _, l := range layoutsIn(pdir) {
		resp.Layouts = append(resp.Layouts, relTo(pdir, l))
	}
	if p, err := readProjection(modelOf(&s.parsed, s.files(), resp.ProjectionPath)); err == nil {
		resp.Projection = &p
	} else if errors.Is(err, os.ErrNotExist) {
		resp.ProjectionMissing = true
	} else {
		resp.ProjectionError = uiErr(err)
	}
	return resp, nil
}

// saveReq names the run file Check and Run read, as saved.
type saveReq struct {
	Path string `json:"path" path:"file"`
	// SkipSensitivities runs (or checks) without the run file's
	// sensitivities (the "Run sensitivities" box on Projections › Settings unticked).
	SkipSensitivities bool `json:"skip_sensitivities,omitempty"`
	// NoSave is what the page sends: the run file is read as it is on disk
	// (the page saves its documents through /api/doc first).
	NoSave bool `json:"no_save,omitempty"`
}

func (s *Server) check(r *http.Request) (any, error) {
	req, err := decode[saveReq](r)
	if err != nil {
		return nil, err
	}
	rf, err := runner.LoadRunFile(req.Path)
	if err == nil {
		err = missingInforce(req.Path, rf)
	}
	if err == nil {
		opt := rf.Options(req.Path)
		if req.SkipSensitivities {
			opt.Sensitivities = ""
		}
		err = runner.Check(opt)
	}
	return map[string]any{"ok": err == nil, "errors": uiTexts(err), "messages": uiMessagesOrEmpty(err)}, nil
}

// missingInforce names the lines a run would include that have no product
// type or no in-force file yet (a product just created on the assumptions
// page). A blank input never stops a run: it loads as none (the project rules,
// "Nothing is required"). The lines are read as the engine reads them
// (projection.LoadSettings: extends, scenarios and linked lines followed);
// a projection it refuses is its error, unless a line is only unfinished,
// which is said in the page's words.
func missingInforce(runPath string, rf runner.RunFile) error {
	path := resolve(filepath.Dir(runPath), rf.Projection)
	inRun := func(name string) bool { return len(rf.Lines) == 0 || slices.Contains(rf.Lines, name) }
	var errs []error
	_, err := projection.LoadSettings(path)
	if err == nil {
		return nil
	}
	// The engine refuses a line with no product type or in-force file;
	// name such lines from the file as written.
	unfinished := false
	lines := mergedLines(path)
	for _, l := range lines {
		if !inRun(l.Name) {
			continue
		}
		if strings.TrimSpace(l.Product) == "" && l.NewSalesOf == "" {
			errs = append(errs, fmt.Errorf("product %s: choose a product type", l.Name))
			unfinished = true
		}
		if strings.TrimSpace(l.Inforce) == "" && !l.salesOnly() { // a new-sales line has none
			errs = append(errs, fmt.Errorf("product %s has no in-force file: choose one, or untick it to leave it out of the run", l.Name))
			unfinished = true
		}
	}
	if !unfinished {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// mergedLines are a projection's lines as written, through the bases it
// extends (yamlx.LoadMerged: paths relative to the projection), linked
// lines given what they inherit; nil when they cannot be read.
func mergedLines(path string) []lineForm {
	doc, _, _, err := yamlx.LoadMerged(path, projection.SettingsPathKeys)
	if err != nil {
		return nil
	}
	n := doc.Get("lines_of_business")
	if n == nil {
		return nil
	}
	text, _ := n.Canonical()
	var lines []lineForm
	if yamlx.Unmarshal(text, &lines) != nil {
		return nil
	}
	return inheritLines(lines)
}

func splitErr(err error) []string {
	if err == nil {
		return []string{}
	}
	// errors.Join'd errors become one message each; a single error keeps its
	// line breaks (YAML errors quote the offending lines).
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		var out []string
		for _, e := range j.Unwrap() {
			out = append(out, splitErr(e)...)
		}
		return out
	}
	return []string{err.Error()}
}

// ping is an open page's sign of life, with its tab's id ({"id": …}).
func (s *Server) ping(r *http.Request) (any, error) {
	req, _ := decode[struct {
		ID string `json:"id"`
	}](r) // an empty body is a page without an id
	s.tabs.ping(req.ID, time.Now())
	return "ok", nil
}

// runState is the one run the GUI can have going at a time.
type runState struct {
	job
	reportingProgress map[string]rungraph.ProgressEvent
	reportingPlans    []*plan.Plan // the job's plans, for its step in words (progressStep)
	kind              string       // projection or period, on the one shared job slot
	name              string
	// valuation is the valuation a period run or verify runs (VP2a: Home's row says Running).
	valuation string
	// closeDate is the close a period run or verify (a valuation's Check,
	// CL1a) acts on.
	closeDate string
	// closeSigned is the signature a Check compared the close against:
	// its line shows only while the close is still signed with it.
	closeSigned string
	// holding names a short write holding the slot (holdJob), "" for none:
	// the status does not show it as a run, a refused run names it.
	holding       string
	log           bytes.Buffer
	err           string
	out           string
	resultSummary string // actual successful Verify outcome, never derived from the log
	resultSigned  string // signed target that the summary verified
	resultHref    string // an explicit result page for jobs other than projections
	// doneNote is what a valuation's run that finished left not
	// calculated, in words ("with 2 things not calculated"; VP3a), "" for
	// nothing; fileError: the run stopped on a file that cannot be found
	// or read.
	doneNote  string
	fileError bool
	// quietNote is a valuation's run that did not run and is no failure
	// (its close is signed off), said quietly with the way forward
	// (quietLink, quietHref).
	quietNote, quietLink, quietHref string
	// ranWith is the run line of the last run that finished: the build
	// that made it and when (CL2a, ranWith), "" for none.
	ranWith string
	// afterFirst is a line the log takes after the run's first line (the
	// runner's stamp line, CL2a): the run file a projection runs.
	afterFirst string
	// runFile is the run file of the run going on, or of the last one
	// (absolute), so a page names its projection.
	runFile string
	stopped string // how far a run the user stopped got; "" when it was not stopped
	// progress counts the run's records, for the stop message.
	progress *runner.Progress
	// seq counts the runs started, so a page following the log knows a
	// new one (the next of a queue) began.
	seq      int
	instance string // a new server starts a fresh job sequence
	// queue is the queue of runs going on, or the last one, until another
	// run starts; nil for none (POST /api/run/queue).
	queue *runQueue
}

// claim resets optional result evidence for every accepted shared job. Queue
// projections also reset it in beginRun when the next projection starts.
func (rs *runState) claim(cancel context.CancelFunc, start func()) bool {
	return rs.job.claim(cancel, func() {
		rs.resultSummary, rs.resultSigned = "", ""
		rs.doneNote, rs.fileError = "", false
		rs.quietNote, rs.quietLink, rs.quietHref = "", "", ""
		rs.ranWith, rs.afterFirst = "", ""
		if start != nil {
			start()
		}
	})
}

// runQueue is a list of run files run one after another (Home's "Run
// what's out of date"): Done of Runs have ended, Current is running
// (Runs[Done]).
type runQueue struct {
	Runs    []string      `json:"runs"`
	Done    int           `json:"done"`
	Total   int           `json:"total"`
	Current string        `json:"current"`
	Failed  []queueFailed `json:"failed"`
	Active  bool          `json:"active"`
}

// queueFailed is a run of a queue that failed, and why.
type queueFailed struct {
	RunFile string `json:"run_file"`
	Error   string `json:"error"`
}

// Write appends to the run log; the runner writes its progress here. The
// runner's first write is its stamp line (CL2a), the log's first line:
// the line kept for after it (afterFirst) follows it.
func (rs *runState) Write(p []byte) (int, error) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	n, err := rs.log.Write(p)
	if rs.afterFirst != "" {
		rs.log.WriteString(rs.afterFirst)
		rs.afterFirst = ""
	}
	return n, err
}

func (s *Server) startRun(r *http.Request) (any, error) {
	req, err := decode[saveReq](r)
	if err != nil {
		return nil, err
	}
	// Claim the run before reading its files: stop cancels a claimed run
	// that is still loading them.
	rs := &s.run
	ctx, cancel := context.WithCancel(context.Background())
	if !rs.claim(cancel, nil) {
		return nil, s.activeRunConflict()
	}
	opt, err := s.runOptions(req)
	if err != nil {
		rs.unclaim()
		cancel()
		return nil, err
	}
	rs.mu.Lock()
	rs.queue = nil
	rs.mu.Unlock()
	s.beginRun(&opt, req.Path)
	go s.runInBackground(ctx, cancel, opt)
	return map[string]string{"out": opt.Out}, nil
}

// beginRun records the start of a claimed run: its output folder, a new
// log, and the run's log and progress set on opt.
func (s *Server) beginRun(opt *runner.Options, path string) {
	rs := &s.run
	s.rememberOutput(opt.Out, path)
	rs.mu.Lock()
	rs.kind, rs.name, rs.resultHref = "projection", path, ""
	rs.resultSummary, rs.resultSigned = "", ""
	rs.doneNote, rs.fileError = "", false
	rs.quietNote, rs.quietLink, rs.quietHref = "", "", ""
	rs.ranWith = ""
	rs.err, rs.stopped, rs.out, rs.began, rs.ended = "", "", opt.Out, time.Now(), time.Time{}
	rs.runFile = absPath(path)
	rs.progress = &runner.Progress{}
	rs.log.Reset()
	// The run file follows the runner's first line, its stamp (CL2a).
	rs.afterFirst = fmt.Sprintf("run file    %s\n", path)
	rs.seq++
	rs.mu.Unlock()
	opt.Log, opt.Progress = rs, rs.progress
}

// absPath is p made absolute, or p as given when it cannot be.
func absPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

type queueReq struct {
	Runs []saveReq `json:"runs"`
}

// startQueue runs the request's run files one after another, in order,
// each as POST /api/run would. The queue holds the one run for its whole
// length: no other run or queue starts while it goes on. A run that fails
// does not stop it; Stop stops the run going on and the rest.
func (s *Server) startQueue(r *http.Request) (any, error) {
	req, err := decode[queueReq](r)
	if err != nil {
		return nil, err
	}
	if len(req.Runs) == 0 {
		return nil, errors.New("no projection to run")
	}
	rs := &s.run
	ctx, cancel := context.WithCancel(context.Background())
	q := &runQueue{Total: len(req.Runs), Failed: []queueFailed{}, Active: true}
	for _, x := range req.Runs {
		q.Runs = append(q.Runs, x.Path)
	}
	start := func() {
		rs.queue, rs.err, rs.stopped, rs.out, rs.runFile, rs.began, rs.ended = q, "", "", "", "", time.Now(), time.Time{}
		rs.seq++
	}
	if !rs.claim(cancel, start) {
		return nil, s.activeRunConflict()
	}
	go s.queueInBackground(ctx, cancel, q, req.Runs)
	return map[string]any{"total": q.Total}, nil
}

// queueInBackground runs a queue's run files in order, recording each
// one's end as a single run's (recordEnd), and ends the queue when the
// last has ended or the user stopped it. A panic outside a run's
// projection fails that run, and the queue goes on.
func (s *Server) queueInBackground(ctx context.Context, cancel context.CancelFunc, q *runQueue, runs []saveReq) {
	defer cancel()
	rs := &s.run
	for i, req := range runs {
		if ctx.Err() != nil {
			break
		}
		rs.mu.Lock()
		q.Current, rs.out, rs.runFile = req.Path, "", absPath(req.Path) // its out is known once it reads
		rs.mu.Unlock()
		var opt runner.Options
		err := guard(func() (err error) {
			if opt, err = s.runOptions(req); err != nil {
				return err
			}
			s.beginRun(&opt, req.Path)
			return runProjection(ctx, opt)
		})
		if opt.Log != nil { // it began: its log goes into its folder
			s.recordEnd(err, opt.Out)
		}
		rs.mu.Lock()
		q.Done = i + 1
		if err != nil && !errors.Is(err, context.Canceled) {
			q.Failed = append(q.Failed, queueFailed{RunFile: req.Path, Error: statusError(err)})
			if opt.Log == nil {
				rs.err = statusError(err)
			}
		}
		rs.mu.Unlock()
	}
	rs.finish(func() {
		q.Active, q.Current = false, ""
		if ctx.Err() != nil && rs.stopped == "" {
			rs.stopped = "stopped by the user"
		}
	})
}

// runOptions reads the run file a run request names.
func (s *Server) runOptions(req saveReq) (runner.Options, error) {
	rf, err := runner.LoadRunFile(req.Path)
	if err == nil {
		err = missingInforce(req.Path, rf)
	}
	if err != nil {
		return runner.Options{}, err
	}
	opt := rf.Options(req.Path)
	opt.Version = s.version
	if req.SkipSensitivities {
		opt.Sensitivities = ""
	}
	if opt.Out == "" {
		return runner.Options{}, errors.New("choose an output folder")
	}
	if opt.Store == "" {
		opt.Store = storeFolder(opt.Projection)
	}
	return opt, nil
}

// storeFolder is the result store (the LCF store) of a GUI run on the
// model file projectionFile, when its run file names none: store/ in the
// model's folder (decision D3), the store every valuation of the model
// shares (EB2a §4).
func storeFolder(projectionFile string) string {
	return reporting.DefaultStore(projectionFile)
}

// runInBackground runs opt and records how it ended. A panic anywhere in the
// run becomes the run's error ("internal error", with the stack in the run
// log), so the app keeps serving. The run log is written into the output
// folder whatever the outcome.
func (s *Server) runInBackground(ctx context.Context, cancel context.CancelFunc, opt runner.Options) {
	defer cancel()
	s.endRun(guard(func() error { return runProjection(ctx, opt) }), opt.Out)
}

// runProjection runs a projection; a test replaces it to hold a run.
var runProjection = runner.Run

// HoldRunsForTest makes every run wait (a valuation's before it takes its
// inputs), before it projects, until release
// is called or the run is stopped: the browser tests' run in progress.
// restore puts runs back as they were. Only tests call it.
func HoldRunsForTest() (release, restore func()) {
	held := make(chan struct{})
	var once sync.Once
	prev := runProjection
	runProjection = func(ctx context.Context, opt runner.Options) error {
		select {
		case <-held:
		case <-ctx.Done():
		}
		return prev(ctx, opt)
	}
	prevValuation := valuationRunStart
	valuationRunStart = func(ctx context.Context) {
		select {
		case <-held:
		case <-ctx.Done():
		}
	}
	return func() { once.Do(func() { close(held) }) }, func() { runProjection, valuationRunStart = prev, prevValuation }
}

// endRun records a finished run's outcome and writes its log, and ends
// the run.
func (s *Server) endRun(err error, out string) {
	s.recordEnd(err, out)
	// Ended only now, with its log on disk: the page then reads it whole,
	// and the app does not quit before it is written.
	s.run.finish(nil)
}

// recordEnd records a run's outcome and writes its log into its output
// folder.
func (s *Server) recordEnd(err error, out string) {
	rs := &s.run
	ranWith := ""
	if err == nil {
		ranWith = runFolderRanWith(disk, out, time.Time{})
	}
	rs.mu.Lock()
	// A run that wrote nothing to its log still names its run file.
	rs.log.WriteString(rs.afterFirst)
	rs.afterFirst, rs.ranWith = "", ranWith
	if errors.Is(err, context.Canceled) {
		rs.stopped = fmt.Sprintf("stopped by the user after %d of %d records", rs.progress.Done.Load(), rs.progress.Total.Load())
		fmt.Fprintf(&rs.log, "\nSTOPPED: %s\n", rs.stopped)
	} else if err != nil {
		rs.err = statusError(err)
		fmt.Fprintf(&rs.log, "\nERROR: %s\n", err)
	}
	logText := rs.log.String()
	var done int64
	if rs.progress != nil {
		done = rs.progress.Done.Load()
	}
	took, began := rs.elapsed(), rs.began
	rs.mu.Unlock()
	if err == nil {
		s.recordSpeed(out, done, took, began)
	}
	disk.Write(filepath.Join(out, "run_log.txt"), []byte(logText))
}

// statusError is what the status shows of a run's error: an internal error's
// first line, its stack being in the run log.
func statusError(err error) string {
	if msg := err.Error(); strings.Contains(msg, "internal error") {
		if i := strings.IndexByte(msg, '\n'); i >= 0 {
			return uiText(msg[:i]).Text + " (the details are in the run log)"
		}
	}
	return uiErr(err)
}

func (s *Server) stopRun(r *http.Request) (any, error) {
	s.run.stop()
	return "ok", nil
}

// runStatus answers with the run's state and its log from since on, copied
// under the lock and written after it is released, so a slow client cannot
// hold up the run's log writes.
func (s *Server) runStatus(r *http.Request) (any, error) {
	since, _ := strconv.Atoi(r.URL.Query().Get("since"))
	rs := &s.run
	rs.mu.Lock()
	b := rs.log.Bytes()
	if since < 0 || since > len(b) {
		since = 0
	}
	resp := map[string]any{
		"kind": rs.kind, "name": rs.name,
		"running": rs.running && rs.holding == "", "log": string(b[since:]), "next": len(b),
		"error": rs.err, "stopped": rs.stopped, "out": rs.out, "run_file": rs.runFile, "started": !rs.began.IsZero(),
		"elapsed": fmtElapsed(rs.elapsed()), "seq": rs.seq, "instance": rs.instance,
	}
	if !rs.running && rs.err == "" && rs.stopped == "" && rs.resultSummary != "" && rs.resultSigned != "" {
		resp["result_summary"], resp["result_signed"] = rs.resultSummary, rs.resultSigned
	}
	if rs.resultHref != "" {
		resp["result_href"] = rs.resultHref
	}
	if !rs.running && rs.err == "" && rs.stopped == "" && rs.doneNote != "" {
		resp["done_note"] = rs.doneNote
	}
	if !rs.running && rs.err == "" && rs.stopped == "" && rs.ranWith != "" {
		resp["ran_with"] = rs.ranWith
	}
	if !rs.running && rs.err == "" && rs.stopped == "" && rs.quietNote != "" {
		resp["quiet_note"], resp["quiet_link"], resp["quiet_href"] = rs.quietNote, rs.quietLink, rs.quietHref
	}
	if rs.err != "" && rs.fileError {
		resp["file_error"] = true
	}
	if rs.running && reportingJobKind(rs.kind) {
		if step := progressStep(rs.reportingPlans, rs.reportingProgress); step != "" {
			resp["step"] = step
		}
	}
	if rs.queue != nil {
		q := *rs.queue
		q.Failed = slices.Clone(q.Failed)
		resp["queue"] = q
	}
	rs.mu.Unlock()
	return resp, nil
}

type entry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
}

// place is a shortcut in the file picker: a label and a folder.
type place struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

// browse lists a folder for the page's file picker: its entries, its
// parent, and the shortcuts (places). dir may start with ~ (the home
// folder) and may name a file: its folder is listed with the file picked
// (file). A dir that does not exist walks up to the nearest folder that
// does, unless exact is set (a path typed in the picker): then it is an
// error. A folder that cannot be listed for want of permission answers 400
// with permission set, so the picker can say how to allow it.
func (s *Server) browse(w http.ResponseWriter, r *http.Request) {
	files := s.files()
	readQueryPaths(r)
	q := r.URL.Query()
	dir, exact := strings.TrimSpace(q.Get("dir")), q.Get("exact") != ""
	home := s.homeFolder()
	dir = s.expandHome(dir)
	if dir == "" {
		dir, _ = os.Getwd()
	}
	dir, _ = filepath.Abs(dir)
	file := ""
	if fi, err := files.Stat(dir); err == nil && !fi.IsDir() {
		dir, file = filepath.Dir(dir), filepath.Base(dir)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		browseErr(w, err)
		return
	} else if err != nil && exact {
		writeErr(w, fmt.Errorf("%s does not exist", dir), http.StatusBadRequest)
		return
	}
	// Walk up to the nearest folder that exists.
	for {
		if fi, err := files.Stat(dir); err == nil && fi.IsDir() {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	des, err := files.ReadDir(dir)
	if err != nil {
		browseErr(w, err)
		return
	}
	out := []entry{} // an empty folder lists none, not null
	for _, de := range des {
		if strings.HasPrefix(de.Name(), ".") {
			continue
		}
		out = append(out, entry{Name: de.Name(), Dir: de.IsDir()})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	parent := filepath.Dir(dir)
	if parent == dir {
		parent = ""
	}
	writeJSON(w, map[string]any{"dir": dir, "parent": parent, "parent_name": folderName(parent), "file": file, "entries": out,
		"sep": string(filepath.Separator), "home": home, "places": s.places(files, home)})
}

// folderName is a folder's name for the picker's Up row: its last part, or
// the whole path at a root (/, C:\).
func folderName(p string) string {
	if b := filepath.Base(p); p != "" && b != string(filepath.Separator) && b != "." && !strings.HasSuffix(p, string(filepath.Separator)) {
		return b
	}
	return p
}

// places are the picker's shortcuts that exist: the model folder (the
// projection's), the home folder and its Desktop, Documents and
// Downloads, and on Windows every drive.
func (s *Server) places(files Files, home string) []place {
	var out []place
	add := func(label, p string) {
		if fi, err := files.Stat(p); p != "" && err == nil && fi.IsDir() {
			out = append(out, place{label, p})
		}
	}
	if p := s.modelPath(); p != "" {
		add("Model folder", filepath.Dir(p))
	}
	if home != "" {
		add("Home", home)
		for _, d := range []string{"Desktop", "Documents", "Downloads"} {
			add(d, filepath.Join(home, d))
		}
	}
	if runtime.GOOS == "windows" {
		for c := 'A'; c <= 'Z'; c++ {
			add(string(c)+`:\`, string(c)+`:\`)
		}
	}
	return out
}

// expandHome is p with a leading ~ read as the home folder (homeFolder),
// as the file picker reads it.
func (s *Server) expandHome(p string) string {
	home := s.homeFolder()
	if home != "" && (p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`)) {
		return filepath.Join(home, p[1:])
	}
	return p
}

// browseErr answers a folder the picker cannot read; permission marks a
// permission error (macOS asks for access to Desktop, Documents and
// Downloads).
func browseErr(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(map[string]any{"error": uiErr(err), "permission": errors.Is(err, fs.ErrPermission)})
}

func (s *Server) getFile(r *http.Request) (any, error) {
	path := r.URL.Query().Get("path")
	fi, err := disk.Stat(path)
	if err != nil {
		return nil, err
	}
	if fi.Size() > 2<<20 {
		return nil, errors.New("file is too large to edit here (over 2 MB)")
	}
	raw, err := disk.Read(path)
	if err != nil {
		return nil, err
	}
	return map[string]string{"path": path, "content": string(raw)}, nil
}

type fileReq struct {
	Path    string `json:"path" path:"file"`
	Content string `json:"content"`
	Kind    string `json:"kind"`
}

// putFile saves a config file from the editor, then loads it the way a run
// would, so mistakes show up straight away.
func (s *Server) putFile(r *http.Request) (any, error) {
	req, err := decode[fileReq](r)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(req.Path) {
		return nil, errors.New("internal error: path must be absolute")
	}
	if err := disk.MkdirAll(filepath.Dir(req.Path)); err != nil {
		return nil, err
	}
	if err := disk.Write(req.Path, []byte(req.Content)); err != nil {
		return nil, err
	}
	if req.Kind == string(docStrategy) {
		// As the strategy page's Save checks it: on the model's rating scheme.
		err = s.checkInRun(docStrategy, req.Path)
	} else {
		err = validate(req.Kind, req.Path)
	}
	return map[string]any{"ok": err == nil, "errors": uiTexts(err), "messages": uiMessagesOrEmpty(err)}, nil
}

// validate loads a config file with the loader a run would use.
func validate(kind, path string) error {
	var err error
	switch kind {
	case "assumptions":
		_, err = assumptions.LoadBasis(path)
	case "inforce_layout":
		_, err = projection.LoadInforceLayout(path)
	case "nonforfeiture":
		_, err = reserves.LoadUSSNFL(path)
	case "statutory_basis": // a product's legacy US statutory settings file (Edit as text, PJ2b)
		_, err = reserves.NewStatutory(path, false)
	case "financials":
		_, err = financials.LoadConfig(path)
	case "projection":
		_, err = projection.LoadSettings(path)
	case "asset_layout":
		_, err = assets.LoadLayout(path)
	case string(docPortfolio), string(docAssetClass), string(docStrategy):
		err = checkDoc(nil, docKind(kind), path)
	}
	return err
}

type outFile struct {
	Path    string    `json:"path"` // relative to the output folder, with /
	Size    int64     `json:"size"`
	Written time.Time `json:"written"`
	Earlier bool      `json:"earlier,omitempty"`
}

func (s *Server) outputs(r *http.Request) (any, error) {
	dir := r.URL.Query().Get("dir")
	var files []outFile
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if strings.HasSuffix(p, ".tmp") {
			return nil // an output file a run is writing (runner.outFile)
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		files = append(files, outFile{Path: filepath.ToSlash(rel), Size: fi.Size(), Written: fi.ModTime()})
		if len(files) >= 5000 {
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.markEarlierOutputs(dir, files)
	return map[string]any{"dir": dir, "files": files}, nil
}

// csvPreview returns the first rows of a CSV file.
// maxPreviewLine is the longest line a CSV preview shows.
const maxPreviewLine = 64 << 10

func (s *Server) csvPreview(r *http.Request) (any, error) {
	path := r.URL.Query().Get("path")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 5000 {
		limit = 500
	}
	// column and value keep the header and the rows whose column holds
	// the value (a deal's rows of reinsurance_deals.csv).
	column, value := r.URL.Query().Get("column"), r.URL.Query().Get("value")
	f, err := disk.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// Read at most yamlx.MaxCSVPreviewBytes, whole lines only, and stop
	// before a line longer than maxPreviewLine: a preview of a huge file, or
	// of one with no line breaks, is its start, with a note.
	raw, err := io.ReadAll(io.LimitReader(f, yamlx.MaxCSVPreviewBytes+1))
	if err != nil {
		return nil, err
	}
	note := ""
	if len(raw) > yamlx.MaxCSVPreviewBytes {
		raw = raw[:yamlx.MaxCSVPreviewBytes]
		cut := bytes.LastIndexByte(raw, '\n') + 1
		note = fmt.Sprintf("The file is larger than %d MB: this is its start.", yamlx.MaxCSVPreviewBytes>>20)
		if len(raw)-cut > maxPreviewLine { // the line cut off is itself too long
			note = fmt.Sprintf("Line %d is longer than %d KB: the preview stops before it.", bytes.Count(raw[:cut], []byte("\n"))+1, maxPreviewLine>>10)
		}
		raw = raw[:cut]
	}
	for start := 0; start < len(raw); {
		end := bytes.IndexByte(raw[start:], '\n')
		if end < 0 {
			end = len(raw) - start
		}
		if end > maxPreviewLine {
			raw = raw[:start]
			note = fmt.Sprintf("Line %d is longer than %d KB: the preview stops before it.", bytes.Count(raw, []byte("\n"))+1, maxPreviewLine>>10)
			break
		}
		start += end + 1
	}
	cr := yamlx.NewCSVReader(bytes.NewReader(raw))
	cr.FieldsPerRecord = -1
	var rows [][]string
	more := note != ""
	at := -1
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if column != "" {
			if len(rows) == 0 {
				if at = slices.Index(rec, column); at < 0 {
					return nil, fmt.Errorf("%s has no column %s", filepath.Base(path), column)
				}
			} else if at >= len(rec) || rec[at] != value {
				continue
			}
		}
		if len(rows) > limit {
			more = true
			break
		}
		rows = append(rows, rec)
	}
	return map[string]any{"rows": rows, "more": more, "note": note}, nil
}

func (s *Server) reveal(r *http.Request) (any, error) {
	req, err := decode[pathReq](r)
	if err != nil {
		return nil, err
	}
	if err := revealPath(req.Path); err != nil {
		return nil, err
	}
	return "ok", nil
}

// openOutput opens a workbook a run wrote (financial_statements.xlsx) with
// the system's default application: an .xlsx inside an output folder the
// app knows (outputFile).
func (s *Server) openOutput(r *http.Request) (any, error) {
	req, err := decode[pathReq](r)
	if err != nil {
		return nil, err
	}
	path, err := s.outputFile(req.Path)
	if err != nil {
		return nil, err
	}
	if err := s.opener(path); err != nil {
		return nil, internal(fmt.Errorf("%s could not be opened (%v): use Show in folder", filepath.Base(path), err))
	}
	return "ok", nil
}

// outputFile checks that path is a workbook (.xlsx) inside an output folder
// the app knows (the remembered output folders and the run file's out),
// with .. and symbolic links resolved, and returns it resolved.
func (s *Server) outputFile(path string) (string, error) {
	if path == "" || !strings.EqualFold(filepath.Ext(path), ".xlsx") {
		return "", fmt.Errorf("%q is not a workbook (.xlsx): only a run's workbook opens from here", path)
	}
	real, err := resolvedPath(path)
	if err != nil {
		return "", err
	}
	roots := append([]string{s.runFileOut()}, s.prefs.Outputs...)
	for _, root := range roots {
		if root == "" {
			continue
		}
		rr, err := resolvedPath(root)
		if err != nil {
			continue
		}
		if inside(rr, real) {
			return real, nil
		}
	}
	if s.inCloses(real) {
		return real, nil
	}
	return "", fmt.Errorf("%s is not in an output folder of this app", path)
}

// inCloses is whether real (resolved) is inside the closes folder of one of
// the open model's valuations: a close's results workbook (VX3).
func (s *Server) inCloses(real string) bool {
	model := s.modelPath()
	if model == "" {
		return false
	}
	st, err := valuationModelSettings(model) // the valuations' closes: read as a valuation reads the model
	if err != nil {
		return false
	}
	for _, v := range st.Reporting {
		setup, _, err := reporting.ReadSetup(v.File, v.Name)
		if err != nil || setup.Periods == "" {
			continue
		}
		if rr, err := resolvedPath(setup.Periods); err == nil && inside(rr, real) {
			return true
		}
	}
	return false
}

// resolvedPath is path made absolute, cleaned and with its symbolic links
// resolved.
func resolvedPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func fmtElapsed(d time.Duration) string {
	if d < time.Second {
		return d.Round(time.Millisecond).String()
	}
	return d.Round(100 * time.Millisecond).String()
}
