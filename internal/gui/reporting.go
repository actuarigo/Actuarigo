package gui

// Reporting routes are deliberately a seam over the reporting runtime. The
// shared session options are also used by the CLI; no valuation lives here.
import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/regimes"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/reporting/session"
	"github.com/goccy/go-yaml"
)

// reportingRoutes are the declared stresses' route (Sensitivities) and
// the period page's (pages/period.js, unreachable since VP3c, kept with it
// for the series that rebuilds sign-off on a valuation's page, P1). Each
// acts on a valuation by name (reportingName); the Reporting menu's setup
// save and Periods list went with their pages (VP3c).
func (s *Server) reportingRoutes() {
	s.mux.HandleFunc("GET /api/reporting/stresses", s.reportingHandle(s.reportingStresses))
	s.mux.HandleFunc("GET /api/reporting/setup", s.reportingHandle(s.reportingSetup))
	s.mux.HandleFunc("GET /api/reporting/periods/{date}", s.reportingHandle(s.reportingPeriod))
	s.mux.HandleFunc("POST /api/reporting/periods/{date}/refresh", s.reportingHandle(s.refreshReportingPeriod))
	s.mux.HandleFunc("POST /api/reporting/periods/{date}/run", s.reportingHandle(s.startReportingPeriod))
	s.mux.HandleFunc("POST /api/reporting/periods/{date}/verify", s.reportingHandle(s.startReportingVerify))
	s.mux.HandleFunc("GET /api/reporting/periods/{date}/graph", s.reportingHandle(s.reportingGraph))
	s.mux.HandleFunc("GET /api/reporting/periods/{date}/results", s.reportingHandle(s.reportingResults))
	s.mux.HandleFunc("GET /api/reporting/periods/{date}/requirements", s.reportingHandle(s.reportingRequirements))
	s.mux.HandleFunc("GET /api/reporting/periods/{date}/movements", s.reportingHandle(s.reportingMovements))
	s.mux.HandleFunc("POST /api/reporting/periods/{date}/sign", s.reportingHandle(s.signReportingPeriod))
	s.mux.HandleFunc("POST /api/reporting/periods/{date}/reopen", s.reportingHandle(s.reopenReportingPeriod))
	s.mux.HandleFunc("GET /api/reporting/node", s.reportingHandle(s.reportingNode))
}
func (s *Server) reportingHandle(fn func(*http.Request) (any, error)) http.HandlerFunc {
	return handle(func(r *http.Request) (any, error) {
		if !s.reportingOn() {
			return nil, notFound(period.ErrNoReporting)
		}
		v, err := fn(r)
		// Every engine message the pages show reads in plain words, by the
		// labels the plans declare (UI02).
		words := s.reportingWordsOf(reportingName(r))
		if err != nil {
			return nil, words.plainError(err)
		}
		if v == nil {
			return v, nil
		}
		if done, ok := v.(wordsDone); ok {
			return done.v, nil
		}
		return words.response(v)
	})
}

// wordsDone is a route's answer already in plain words, each part in the
// words of the valuation it was read from (the declared stresses, which
// read every valuation): reportingHandle sends it as it is.
type wordsDone struct{ v any }

// reportingName is the valuation a reporting route acts on: the request's
// valuation=, by name (period.ValuationOf: with one valuation the name may
// be left out, with several the error names them, as the CLI's -valuation).
func reportingName(r *http.Request) string {
	if r == nil {
		return ""
	}
	return r.URL.Query().Get("valuation")
}

// valuationSetup is the model's valuation named name, its file loaded (a
// file not written yet read as the template): the lookup by name
// (period.ValuationOf) every page of a valuation acts through (VP1); a
// model with none is ErrNoReporting, an unknown name an error naming the
// model's valuations.
func valuationSetup(set *projection.Settings, name string) (reporting.Setup, error) {
	if set == nil || !set.ReportingOn() {
		return reporting.Setup{}, period.ErrNoReporting
	}
	v, err := period.ValuationOf(*set, name)
	if err != nil {
		return reporting.Setup{}, err
	}
	return reporting.LoadSetupOrTemplate(v.File, v.Name)
}

// reportingFolder is the closes folder of the model's valuation named name
// (reportingName), its file loaded (valuationSetup).
func (s *Server) reportingFolder(name string, log io.Writer) (*period.Folder, reporting.Setup, error) {
	st, err := projection.LoadSettings(s.modelPath())
	if err != nil {
		return nil, reporting.Setup{}, err
	}
	if !st.ReportingOn() {
		return nil, reporting.Setup{}, notFound(period.ErrNoReporting)
	}
	setup, err := valuationSetup(&st, name)
	if err != nil {
		return nil, setup, err
	}
	f, err := s.periodFolder(setup, log, log != nil)
	return f, setup, err
}

// periodFolder opens setup's closes folder with the shared session
// options, the engine's progress lines written to log (nil for none); with
// track, each node's progress event is kept on the run state of the next
// run (seq) while that run is a reporting job (reportingJobKind).
func (s *Server) periodFolder(setup reporting.Setup, log io.Writer, track bool) (*period.Folder, error) {
	options := session.Options(s.version, log, nil)
	if track {
		s.run.mu.Lock()
		seq := s.run.seq + 1
		s.run.mu.Unlock()
		options.Progress = func(event rungraph.ProgressEvent) {
			s.run.mu.Lock()
			defer s.run.mu.Unlock()
			if s.run.running && s.run.seq == seq && reportingJobKind(s.run.kind) {
				if s.run.reportingProgress == nil {
					s.run.reportingProgress = map[string]rungraph.ProgressEvent{}
				}
				s.run.reportingProgress[event.ID] = event
			}
		}
	}
	return period.Open(setup, s.modelPath(), options)
}

// reportingJobKind reports whether a run state's kind is a reporting job
// on the shared slot (a period's run or verify, a valuation's run), not a
// projection.
func reportingJobKind(kind string) bool {
	return kind == "period" || kind == "period_verify" || kind == valuationJob
}

func (s *Server) reportingPlans(setup reporting.Setup) ([]*plan.Plan, error) {
	return compile.LoadPlans(setup, compile.StoreBuiltins(setup.StoreFolder(s.modelPath())))
}
func reportingNotice(p *plan.Plan) (bool, string) { return p.Notice() }
func (s *Server) reportingSetup(r *http.Request) (any, error) {
	_, setup, err := s.reportingFolder(reportingName(r), nil)
	if err != nil {
		return nil, err
	}
	ps, err := s.reportingPlans(setup)
	if err != nil {
		return nil, err
	}
	bases := []period.SetupBasisReadback{}
	for _, p := range ps {
		bases = append(bases, period.SetupBasisReadback{Regime: p.Regime, Label: p.Label})
	}
	raw, err := s.files().Read(setup.File)
	if errors.Is(err, os.ErrNotExist) && len(setup.Sources) == 0 {
		raw = reporting.SetupTemplateBytes()
		err = nil
	}
	if err != nil {
		return nil, err
	}
	// Per-close settings are drawn as the close the page edits reads them
	// (EB2a §6.2), through the path a close takes (compile.PreviewSetup).
	settings := setup.Settings
	if st, err := projection.LoadSettings(s.modelPath()); err == nil {
		if at, err := compile.PreviewSetup(st, setup, ps, period.PageCloseDate(setup, st)); err == nil {
			settings = at.Settings
		}
	}
	var horizon *int
	if setup.HorizonGiven {
		horizon = &setup.HorizonYears
	}
	// The basis's own key (us_stat:, US2b §4), as the file writes it.
	var choices map[string]any
	var doc map[string]any
	if setup.Regime != "" && yamlx.Decode(raw, &doc) == nil {
		if v, ok := doc[setup.Regime].(map[string]any); ok {
			choices = map[string]any{setup.Regime: v}
		}
	}
	return s.decorateReportingSetup(setup, ps, &period.SetupReadback{File: setup.File, Content: string(raw), Bases: bases, Settings: settings, Choices: choices, Periods: setup.Periods,
		HorizonYears: horizon, HorizonBlank: reporting.DefaultHorizonYears}, r.URL.Query().Get("period"))
}

// reportingCloseDate is the close the setup page's per-close settings are
// drawn under and saved to (EB2a §6.2, period.PageCloseDate); "" when the
// model does not load.
func (s *Server) reportingCloseDate(setup reporting.Setup) string {
	st, err := projection.LoadSettings(s.modelPath())
	if err != nil {
		return ""
	}
	return period.PageCloseDate(setup, st)
}

// valuationRequest is the setup page's save (the shape it has had: bases,
// and settings and scope by regime, and periods) written as the valuation
// file's keys (P11): its one basis, its standing settings, each per-close
// setting under the at_close entry of the close the page draws, its
// entities and its closes folder. The run store is the model's: a store
// sent has no place.
func (s *Server) valuationRequest(setup reporting.Setup, req map[string]any) (map[string]any, error) {
	out := map[string]any{}
	basis := setup.Basis()
	for k, v := range req {
		switch k {
		case "bases":
			list, _ := v.([]any)
			if len(list) > 1 {
				return nil, fmt.Errorf("a valuation has one basis, not %d", len(list))
			}
			basis = ""
			out["basis"] = nil
			if len(list) == 1 {
				basis = fmt.Sprint(list[0])
				out["basis"] = basis
			}
		case "periods":
			out["closes"] = v
		case "store", "settings", "scope":
		default:
			out[k] = v
		}
	}
	regime := setup.Regime
	var decls map[string]plan.SettingDecl
	// switched: the basis is changed to one the old basis's settings are
	// not for (the compiler's own regime check, StrayRegimes): the save
	// takes them out of settings: and each at_close entry (its curves file
	// kept), so the new basis's check never names a setting the page no
	// longer shows (OT2c, EB2a question 7). A basis turned off keeps them.
	switched := false
	if basis != "" {
		full := basis
		if !regimes.Bare(basis) {
			full = yamlx.Resolve(filepath.Dir(setup.File), basis)
		}
		ps, err := s.reportingPlans(reporting.Setup{Bases: []string{full}})
		if err != nil {
			return nil, err
		}
		regime, decls = ps[0].Regime, map[string]plan.SettingDecl{}
		for _, d := range append(slices.Clone(ps[0].Registered), ps[0].Settings...) {
			decls[d.Name] = d
		}
		switched = setup.Regime != "" && len(compile.StrayRegimes(map[string]map[string]any{setup.Regime: nil}, ps)) > 0
	}
	if switched {
		if len(setup.Settings[setup.Regime]) > 0 {
			out["settings"] = nil
		}
		dropped := map[string]any{}
		for d, entry := range setup.AtClose {
			keys := map[string]any{}
			for k := range entry {
				if k != reporting.MarketKey {
					keys[k] = nil
				}
			}
			if len(keys) > 0 {
				dropped[d] = keys
			}
		}
		if len(dropped) > 0 {
			out["at_close"] = dropped
		}
	}
	if all, ok := req["settings"].(map[string]any); ok && regime != "" {
		if v, sent := all[regime]; sent && v == nil {
			out["settings"] = nil
		}
		if mine, ok := all[regime].(map[string]any); ok {
			standing, perClose := map[string]any{}, map[string]any{}
			for k, v := range mine {
				if decls[k].PerClose {
					perClose[k] = v
				} else {
					standing[k] = v
				}
			}
			if len(standing) > 0 {
				if switched { // the old basis's settings out, leaf by leaf
					for k := range setup.Settings[setup.Regime] {
						if _, kept := standing[k]; !kept {
							standing[k] = nil
						}
					}
				}
				out["settings"] = standing
			}
			if date := s.reportingCloseDate(setup); len(perClose) > 0 && date != "" {
				at, _ := out["at_close"].(map[string]any)
				if at == nil {
					at = map[string]any{}
				}
				entry, _ := at[date].(map[string]any)
				if entry == nil {
					entry = map[string]any{}
				}
				maps.Copy(entry, perClose)
				at[date] = entry
				out["at_close"] = at
			}
		}
	}
	if all, ok := req["scope"].(map[string]any); ok && regime != "" {
		if v, sent := all[regime]; sent {
			out["entities"] = nil
			if sc, ok := v.(map[string]any); ok && sc["entities"] != nil {
				out["entities"] = sc["entities"]
			}
		}
	}
	return out, nil
}

func readReportingPeriodFacts(files Files, p *period.Period) (any, error) {
	return p.ReadPeriodFacts(period.ReadbackOptions{ReadFile: files.Read})
}
func (s *Server) currentReportingPeriod(r *http.Request) (*period.Period, error) {
	f, _, err := s.reportingFolder(reportingName(r), nil)
	if err != nil {
		return nil, err
	}
	date := r.PathValue("date")
	if date == "" {
		date = r.URL.Query().Get("period")
	}
	return f.Get(date)
}
func (s *Server) reportingPeriod(r *http.Request) (any, error) {
	p, err := s.currentReportingPeriod(r)
	if err != nil {
		return nil, err
	}
	return s.reportingPageFacts(reportingName(r), p)
}
func (s *Server) refreshReportingPeriod(r *http.Request) (any, error) {
	release, err := s.holdJob("A period refresh")
	if err != nil {
		return nil, err
	}
	defer release()
	p, err := s.currentReportingPeriod(r)
	if err != nil {
		return nil, err
	}
	req, err := decode[struct {
		Files map[string][]string `json:"files"`
	}](r)
	if err != nil {
		return nil, err
	}
	if req.Files == nil {
		req.Files, err = p.Files()
		if err != nil {
			return nil, err
		}
	}
	if err = p.Refresh(req.Files); err != nil {
		return nil, err
	}
	return s.reportingPeriodFacts(p)
}
func (s *Server) signReportingPeriod(r *http.Request) (any, error) {
	release, err := s.holdJob("A sign-off")
	if err != nil {
		return nil, err
	}
	defer release()
	p, err := s.currentReportingPeriod(r)
	if err != nil {
		return nil, err
	}
	req, err := decode[struct {
		By string `json:"by"`
	}](r)
	if err != nil {
		return nil, err
	}
	if err = p.Sign(req.By); err != nil {
		action, readErr := p.SignAction()
		if readErr == nil && !action.Available && action.Reason != "" {
			return nil, errors.New(action.Reason)
		}
		return nil, err
	}
	return s.reportingPeriodFacts(p)
}
func (s *Server) reopenReportingPeriod(r *http.Request) (any, error) {
	release, err := s.holdJob("A re-open")
	if err != nil {
		return nil, err
	}
	defer release()
	f, _, err := s.reportingFolder(reportingName(r), nil)
	if err != nil {
		return nil, err
	}
	req, err := decode[struct {
		Reason string `json:"reason"`
	}](r)
	if err != nil {
		return nil, err
	}
	p, err := f.Reopen(r.PathValue("date"), req.Reason)
	if err != nil {
		return nil, err
	}
	return s.reportingPeriodFacts(p)
}
func (s *Server) startReportingPeriod(r *http.Request) (any, error) {
	return s.startReportingJob(r, false)
}
func (s *Server) startReportingVerify(r *http.Request) (any, error) {
	return s.startReportingJob(r, true)
}
func (s *Server) startReportingJob(r *http.Request, verify bool) (any, error) {
	ctx, cancel := context.WithCancel(context.Background())
	rs := &s.run
	if !rs.claim(cancel, nil) {
		return nil, s.activeRunConflict()
	}
	f, setup, err := s.reportingFolder(reportingName(r), rs)
	if err != nil {
		rs.unclaim()
		cancel()
		return nil, err
	}
	p, err := f.Get(r.PathValue("date"))
	if err != nil {
		rs.unclaim()
		cancel()
		return nil, err
	}
	rs.mu.Lock()
	rs.kind, rs.name, rs.valuation = "period", "Period "+p.Date, setup.Name
	rs.resultHref = "#/period/" + p.Date + "/results"
	if verify {
		rs.kind, rs.name = "period_verify", "Verify period "+p.Date
		rs.resultHref = "#/period/" + p.Date + "/close"
	}
	rs.queue = nil
	rs.err, rs.stopped, rs.out, rs.runFile = "", "", p.Dir, s.modelPath()
	rs.began, rs.ended = time.Now(), time.Time{}
	rs.progress = nil
	rs.reportingProgress = map[string]rungraph.ProgressEvent{}
	rs.log.Reset()
	rs.seq++
	rs.mu.Unlock()
	run := func(ctx context.Context) error { _, err := p.Run(ctx); return err }
	if verify {
		run = func(ctx context.Context) error {
			target, err := p.Signed()
			if err != nil {
				return err
			}
			v, err := f.Verify(ctx, p.Date)
			if err == nil {
				summary := fmt.Sprintf("Period %s reproduces: %d files the same to the bit.", p.Date, v.Files)
				fmt.Fprintln(rs, summary)
				current, readErr := p.Signed()
				if readErr != nil {
					return readErr
				}
				rs.mu.Lock()
				if ctx.Err() == nil && target != "" && current == target {
					rs.resultSummary, rs.resultSigned = summary, target
				}
				rs.mu.Unlock()
			}
			return err
		}
	}
	go s.reportingJobInBackground(ctx, cancel, run)
	kind := "period"
	if verify {
		kind = "period_verify"
	}
	return map[string]any{"kind": kind, "date": p.Date, "out": p.Dir}, nil
}
func (s *Server) reportingJobInBackground(ctx context.Context, cancel context.CancelFunc, run func(context.Context) error) {
	defer cancel()
	err := guard(func() error { return run(ctx) })
	s.run.finish(func() {
		if err == nil && ctx.Err() != nil {
			err = ctx.Err()
		}
		if err != nil {
			s.run.resultSummary, s.run.resultSigned = "", ""
			if errors.Is(err, context.Canceled) {
				s.run.stopped = "stopped by the user"
			} else {
				s.run.err = statusError(err)
			}
			// A valuation's run stopped: the panel says so; its log does
			// not end in the engine's "context canceled" (VP3a).
			if !(s.run.kind == valuationJob && errors.Is(err, context.Canceled)) {
				fmt.Fprintf(&s.run.log, "\n%s\n", err)
			}
		}
	})
}

func readReportingYAML(files Files, path string) (map[string]any, error) {
	raw, err := files.Read(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	var v map[string]any
	err = yaml.Unmarshal(raw, &v)
	return v, err
}
func (s *Server) reportingRequirements(r *http.Request) (any, error) {
	p, err := s.currentReportingPeriod(r)
	if err != nil {
		return nil, err
	}
	return p.ReadRequirements(s.reportingReadbackOptions())
}
func readReportingCSV(files Files, path string) ([][]string, error) {
	f, err := files.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return [][]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return yamlx.NewCSVReader(f).ReadAll()
}
func (s *Server) reportingMovements(r *http.Request) (any, error) {
	p, err := s.currentReportingPeriod(r)
	if err != nil {
		return nil, err
	}
	return p.ReadMovements(s.reportingReadbackOptions())
}

type reportingScalar = period.ReportingScalar

// readReportingNodeFiles reads the period's written nodes; ids, when
// given, are the only ones read.
func readReportingNodeFiles(fs Files, p *period.Period, ids ...string) ([]map[string]any, error) {
	readback, err := p.ReadNodes(period.ReadbackOptions{ReadFile: fs.Read, Open: fs.Open, Glob: func(pattern string) ([]string, error) { return globFiles(fs, pattern) }, Nodes: ids})
	if err != nil {
		return nil, err
	}
	nodes := []map[string]any{}
	for _, o := range readback {
		parts := map[string]any{}
		if o.Path != nil {
			parts["path.csv"] = reportingPathRows(o.Path, o.PathMonths)
		}
		for name, path := range o.Parts {
			parts[name] = reportingPathRows(path)
		}
		var scenarios any
		if o.Scenarios != nil {
			rows := []any{}
			for _, row := range o.Scenarios.Rows {
				rows = append(rows, map[string]any{"name": row.Name, "scenario": row.Scenario, "values": row.Values})
			}
			scenarios = map[string]any{"columns": o.Scenarios.Columns, "rows": rows, "named": o.Scenarios.Named, "note": o.Scenarios.Note}
		}
		nodes = append(nodes, map[string]any{"id": o.ID, "key": o.Key, "engine": o.Engine, "scalars": o.Scalars, "notes": o.Notes, "scenarios": scenarios, "parts": parts, "solver": o.SolverReadback, "cost_of_capital": o.CostOfCapitalReadback, "not_computed": o.NotComputed, "successful_no_scalar": o.SuccessfulNoScalar, "path_months": o.PathMonths, "monthly_path": o.MonthlyPath, "path_not_computed": o.PathNotComputed, "run_off_terminals": o.RunOffTerminals})
	}
	return nodes, nil
}

func reportingPathRows(values []float64, grids ...[]int) [][]string {
	var months []int
	if len(grids) > 0 {
		months = grids[0]
	}
	rows := [][]string{{"year", "value"}}
	if months != nil {
		rows[0][0] = "month"
	}
	for year, value := range values {
		if months != nil {
			year = months[year]
		}
		rows = append(rows, []string{strconv.Itoa(year), strconv.FormatFloat(value, 'g', -1, 64)})
	}
	return rows
}
func (s *Server) reportingNode(r *http.Request) (any, error) {
	p, err := s.currentReportingPeriod(r)
	if err != nil {
		return nil, err
	}
	requested := r.URL.Query().Get("id")
	canonical := requested
	graph, err := s.reportingDisplayGraph(p)
	if err != nil {
		return nil, err
	}
	if graph != nil {
		if target, ok := graph.Aliases[requested]; ok {
			canonical = target
		}
	}
	// Only the node asked for is read, not every node's files.
	nodes, err := readReportingNodeFiles(s.files(), p, canonical)
	if err != nil {
		return nil, err
	}
	for _, node := range nodes {
		if node["id"] == canonical {
			out := map[string]any{}
			for key, value := range node {
				out[key] = value
			}
			out["requested_id"], out["canonical_id"] = requested, canonical
			// The drawer's words: the node's title, each scalar's label and
			// owner; ids, the alias, the key and the engine are its closed
			// Technical details.
			words := s.reportingWordsOf(reportingName(r))
			out["title"] = words.nodeTitle(canonical)
			labelled := []map[string]any{}
			if scalars, ok := node["scalars"].([]reportingScalar); ok {
				for _, sc := range scalars {
					owner := sc.Owner
					if sc.Level != "" && owner != "" {
						owner = sc.Level + " " + owner
					}
					labelled = append(labelled, map[string]any{"name": sc.Name, "label": words.scalar(sc.Name), "owner": owner, "value": sc.Value})
				}
			}
			out["scalars"] = labelled
			technical := map[string]any{"id": canonical, "key": node["key"], "engine": node["engine"]}
			if requested != canonical {
				technical["requested_id"] = requested
			}
			out["technical"] = technical
			delete(out, "key")
			delete(out, "engine")
			return out, nil
		}
	}
	return nil, notFound(errors.New("node has no written result"))
}

// Graph states come from typed engine observations and the retained snapshot,
// including nodes without scalar files. No success is inferred.
func (s *Server) reportingGraph(r *http.Request) (any, error) {
	p, err := s.currentReportingPeriod(r)
	if err != nil {
		return nil, err
	}
	s.run.mu.Lock()
	live := s.run.running && s.run.kind == "period" && s.run.name == "Period "+p.Date
	seq := s.run.seq
	var events []rungraph.ProgressEvent
	if live {
		for _, event := range s.run.reportingProgress {
			events = append(events, event)
		}
	}
	s.run.mu.Unlock()
	if live {
		return s.liveReportingGraph(p, seq, events)
	}
	view, graph, err := s.reportingDisplayInspection(p)
	if err != nil {
		return nil, err
	}
	nodes, err := p.ReadNodes(s.reportingReadbackOptions())
	if err != nil {
		return nil, err
	}
	runtime, err := p.ReadProgress(s.reportingReadbackOptions())
	if err != nil {
		return nil, err
	}
	events = []rungraph.ProgressEvent{}
	if runtime != nil {
		events = runtime.Nodes
	}
	return period.BuildGraph(view, graph, nodes, events), nil
}

// reportingLive is the period run going on's graph inputs, kept between
// the run panel's ticks: the snapshot's inspection is read once per run
// and a node's files once, when the run's progress says it has finished.
// The states themselves are the run's progress events, held in memory.
var reportingLive struct {
	sync.Mutex
	dir   string
	seq   int
	view  *period.Inspection
	graph *period.DisplayGraph
	nodes map[string]period.NodeReadback
}

func (s *Server) liveReportingGraph(p *period.Period, seq int, events []rungraph.ProgressEvent) (any, error) {
	c := &reportingLive
	c.Lock()
	defer c.Unlock()
	if c.view == nil || c.dir != p.Dir || c.seq != seq {
		view, graph, err := s.reportingDisplayInspection(p)
		if err != nil {
			return nil, err
		}
		c.dir, c.seq, c.view, c.graph, c.nodes = p.Dir, seq, view, graph, map[string]period.NodeReadback{}
	}
	var finished []string
	for _, e := range events {
		if _, read := c.nodes[e.ID]; !read && (e.State == "done" || e.State == "cached" || e.State == "finished") {
			finished = append(finished, e.ID)
		}
	}
	if len(finished) > 0 {
		options := s.reportingReadbackOptions()
		options.Nodes = finished
		nodes, err := p.ReadNodes(options)
		if err != nil {
			return nil, err
		}
		for _, n := range nodes {
			c.nodes[n.ID] = n
		}
		for _, id := range finished { // written or not, it is not read again this run
			if _, ok := c.nodes[id]; !ok {
				c.nodes[id] = period.NodeReadback{ID: id}
			}
		}
	}
	nodes := make([]period.NodeReadback, 0, len(c.nodes))
	for _, n := range c.nodes {
		nodes = append(nodes, n)
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })
	return period.BuildGraph(c.view, c.graph, nodes, events), nil
}
func (s *Server) reportingReadbackOptions() period.ReadbackOptions {
	return period.ReadbackOptions{ReadFile: s.files().Read, Open: s.files().Open, Glob: func(pattern string) ([]string, error) { return globFiles(s.files(), pattern) }}
}
func (s *Server) reportingResults(r *http.Request) (any, error) {
	p, err := s.currentReportingPeriod(r)
	if err != nil {
		return nil, err
	}
	bases, err := p.ReadResults(s.reportingReadbackOptions())
	if err != nil {
		return nil, err
	}
	nodes, err := s.reportingNodeFiles(p)
	if err != nil {
		return nil, err
	}
	return map[string]any{"bases": bases, "nodes": nodes}, nil
}

// The output composition, its component order and the aggregate nodes are
// declared by the plan. The GUI never adds balances or guesses EBS labels.
func reportingWaterfall(pl *plan.Plan, rows []any) []any { return period.Waterfall(pl, rows) }

// holdJob claims the shared job slot (the one Run and Verify claim) for a
// short write, what, so no run starts while it writes and it is refused,
// in the same words, while a run goes on. release gives the slot back;
// call it once the write is done. The run's status, kind and evidence are
// left as they were.
func (s *Server) holdJob(what string) (release func(), err error) {
	rs := &s.run
	if !rs.job.claim(func() {}, func() { rs.holding = what }) {
		return nil, s.activeRunConflict()
	}
	return func() {
		rs.mu.Lock()
		rs.running, rs.holding = false, ""
		rs.mu.Unlock()
	}, nil
}

// Both directions of the shared slot name the job that already owns it.
func (s *Server) activeRunConflict() error {
	s.run.mu.Lock()
	name, holding := s.run.name, s.run.holding
	s.run.mu.Unlock()
	if holding != "" {
		return conflict(fmt.Errorf("%s is in progress; wait a moment and try again", holding))
	}
	if name == "" {
		name = "the current run"
	}
	return conflict(fmt.Errorf("a run is in progress: %s; wait for it to finish or stop it", name))
}

func reportingMovementDecls(p *plan.Plan) []any {
	out := []any{}
	for _, m := range p.Movements {
		out = append(out, map[string]any{"name": m.Name, "rows": m.Rows})
	}
	return out
}
func reportingInputChanges(changes []period.Change) []any {
	out := []any{}
	for _, c := range changes {
		out = append(out, map[string]any{"role": c.Role, "file": c.File, "was": c.Was, "now": c.Now})
	}
	return out
}
func reportingHistory(history []period.Reopening) []any {
	out := []any{}
	for _, h := range history {
		out = append(out, map[string]any{"reason": h.Reason, "at": h.At, "signed": h.Signed})
	}
	return out
}

func reportingYAML(path string) (map[string]any, error) { return readReportingYAML(disk, path) }
func (s *Server) reportingYAML(path string) (map[string]any, error) {
	return readReportingYAML(s.files(), path)
}
func reportingCSV(path string) ([][]string, error) { return readReportingCSV(disk, path) }
func (s *Server) reportingCSV(path string) ([][]string, error) {
	return readReportingCSV(s.files(), path)
}
func reportingNodeFiles(p *period.Period) ([]map[string]any, error) {
	return readReportingNodeFiles(disk, p)
}
func (s *Server) reportingNodeFiles(p *period.Period) ([]map[string]any, error) {
	return readReportingNodeFiles(s.files(), p)
}

func reportingPeriodFacts(p *period.Period) (any, error) { return readReportingPeriodFacts(disk, p) }
func (s *Server) reportingPeriodFacts(p *period.Period) (any, error) {
	return readReportingPeriodFacts(s.files(), p)
}

// patchSetupText patches only the submitted top-level keys of a setup
// file's text (raw): untouched comments and inherited keys survive. The
// setup save and the structure save (ST2b: a rename kept in step) share it.
func patchSetupText(raw []byte, req map[string]any) ([]byte, error) {
	allowed := map[string]bool{}
	for _, k := range []string{"format_version", "extends", "basis", "entities", "horizon_years", "closes", "settings", "at_close", "history_from", "reserves", "nonforfeiture", "financials", "us_stat"} {
		allowed[k] = true
	}
	for k := range req {
		if !allowed[k] {
			return nil, fmt.Errorf("unknown valuation file key %s", k)
		}
	}
	return patchLeaves(raw, req)
}

// patchLeaves patches a YAML file's text (raw) at the leaves of req (a map
// expanded to its leaf paths; nil removes a key): untouched comments and
// keys survive. The valuation file's saves (patchSetupText) and a
// valuation's SBA asset rules file (VP1) share it. A value wrapped in
// wholeValue is written whole at its key, not expanded: a block of keys in
// place of a plain value the file gives.
func patchLeaves(raw []byte, req map[string]any) ([]byte, error) {
	var err error
	// Expand maps to leaf paths so edits preserve comments within settings,
	// including when the page sends its complete unchanged settings object.
	keys := []string{}
	values := map[string]any{}
	var leaves func(string, any)
	leaves = func(key string, v any) {
		if m, ok := v.(map[string]any); ok && len(m) > 0 {
			names := []string{}
			for k := range m {
				names = append(names, k)
			}
			sort.Strings(names)
			for _, k := range names {
				leaves(key+"."+k, m[k])
			}
			return
		}
		keys = append(keys, key)
		values[key] = v
	}
	top := []string{}
	for k := range req {
		top = append(top, k)
	}
	sort.Strings(top)
	for _, k := range top {
		leaves(k, req[k])
	}
	changed := map[string]bool{}
	for _, k := range keys {
		changed[k] = true
	}
	before := raw
	raw, err = yamlx.ExpandFlowParents(raw, keys)
	if err != nil {
		return nil, err
	}
	next, err := patchFields(raw, keys, changed, func(key, ind string) (string, error) {
		parts := strings.Split(key, ".")
		v := values[key]
		if w, ok := v.(wholeValue); ok {
			v = w.v
		}
		b, e := yaml.Marshal(map[string]any{parts[len(parts)-1]: v})
		if e != nil {
			return "", e
		}
		_, value, _ := strings.Cut(strings.TrimRight(string(b), "\n"), ":")
		lines := strings.Split(value, "\n")
		for i := 1; i < len(lines); i++ {
			lines[i] = ind + lines[i]
		}
		return strings.Join(lines, "\n"), nil
	}, func(key string) bool { return values[key] == nil })
	if err != nil {
		return nil, err
	}
	// Comments on list items follow their items; a list the comments
	// cannot follow is written as patched.
	if kept, err := yamlx.PreserveListComments(before, next); err == nil {
		next = kept
	}
	return next, nil
}

// wholeValue is a value patchLeaves writes whole at its key (a block of
// keys replacing a plain value), never expanded to its leaves.
type wholeValue struct{ v any }
