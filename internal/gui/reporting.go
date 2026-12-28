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
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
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

// reportingRoutes are the declared stresses' route (Sensitivities) and a
// valuation's closes' sign-off, re-open and Check (CL1a). Each acts on a
// valuation by name (reportingName). The old period page's routes went
// with it (CL1b, P11): its read-backs, refresh and run.
func (s *Server) reportingRoutes() {
	s.mux.HandleFunc("GET /api/reporting/stresses", s.reportingHandle(s.reportingStresses))
	s.mux.HandleFunc("POST /api/reporting/periods/{date}/verify", s.reportingHandle(s.startReportingVerify))
	s.mux.HandleFunc("POST /api/reporting/periods/{date}/sign", s.reportingHandle(s.signReportingPeriod))
	s.mux.HandleFunc("POST /api/reporting/periods/{date}/reopen", s.reportingHandle(s.reopenReportingPeriod))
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
	setup, _, err := reporting.ReadSetupOrTemplate(v.File, v.Name)
	return setup, err
}

// reportingFolder is the closes folder of the model's valuation named name
// (reportingName), its file loaded as a run loads it: one its page is to
// put right (reporting.Repair) is refused.
func (s *Server) reportingFolder(name string, log io.Writer) (*period.Folder, reporting.Setup, error) {
	st, err := valuationModelSettings(s.modelPath())
	if err != nil {
		return nil, reporting.Setup{}, err
	}
	if !st.ReportingOn() {
		return nil, reporting.Setup{}, notFound(period.ErrNoReporting)
	}
	setup, err := valuationSetup(&st, name)
	if err == nil {
		setup, err = reporting.LoadSetupOrTemplate(setup.File, setup.Name)
	}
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
	options.Exhibits = s.exhibits()
	if track {
		plans, _ := s.reportingPlans(setup) // none: the step is said without its label
		s.run.mu.Lock()
		seq := s.run.seq + 1
		s.run.reportingPlans = plans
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

// reportingCloseDate is the close the setup page's per-close settings are
// drawn under and saved to (EB2a §6.2, period.PageCloseDate); "" when the
// model does not load.
func (s *Server) reportingCloseDate(setup reporting.Setup) string {
	if _, err := valuationModelSettings(s.modelPath()); err != nil {
		return ""
	}
	return period.PageCloseDate(setup)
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
	// takes them out of settings: and each at_close entry (its curves and
	// actuals files kept), so the new basis's check never names a setting the page no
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
				if !slices.Contains(reporting.CloseFileKeys, k) {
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
	// A blank name signs (nothing is required, CL1a): the engine needs
	// one, so a blank is recorded as signedNoName, which the pages say as
	// no name.
	by := strings.TrimSpace(req.By)
	if by == "" {
		by = signedNoName
	}
	if err = p.Sign(by); err != nil {
		action, readErr := p.SignAction()
		if readErr == nil && !action.Available && action.Reason != "" {
			text, _ := signRefusal(action.Reason)
			return nil, errors.New(text)
		}
		return nil, err
	}
	// The name used, filled in next time (the preferences file, not the
	// model).
	s.prefs.SignedBy = strings.TrimSpace(req.By)
	s.savePrefs()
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
	// A blank reason re-opens (nothing is required, CL1a): the engine
	// needs one, so a blank is recorded as reopenNoReason.
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = reopenNoReason
	}
	p, err := f.Reopen(r.PathValue("date"), reason)
	if err != nil {
		return nil, err
	}
	return s.reportingPeriodFacts(p)
}

// startReportingVerify is a close's Check (CL1a): the close checked
// against what was signed, on the shared job slot.
func (s *Server) startReportingVerify(r *http.Request) (any, error) {
	return s.startReportingJob(r)
}

// startReportingJob starts a close's Verify as the run panel's job.
func (s *Server) startReportingJob(r *http.Request) (any, error) {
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
	target, err := p.Signed()
	if err != nil {
		rs.unclaim()
		cancel()
		return nil, err
	}
	words := s.reportingWordsOf(setup.Name)
	rs.mu.Lock()
	// A valuation's Check (CL1a): named and led back in its words, and
	// bound to the signature it checks.
	rs.kind, rs.name, rs.valuation, rs.closeDate = "period_verify", fmt.Sprintf(checkName, p.Date), setup.Name, p.Date
	rs.closeSigned = target
	rs.resultHref = "#/valuation/" + setup.Name + "/" + vsecResults + "?close=" + p.Date
	rs.queue = nil
	rs.err, rs.stopped, rs.out, rs.runFile = "", "", p.Dir, s.modelPath()
	rs.began, rs.ended = time.Now(), time.Time{}
	rs.progress = nil
	rs.reportingProgress = map[string]rungraph.ProgressEvent{}
	rs.log.Reset()
	rs.seq++
	rs.mu.Unlock()
	run := func(ctx context.Context) error {
		v, err := f.Verify(ctx, p.Date)
		if err != nil && ctx.Err() == nil {
			// What differs, or why it could not be checked: one line
			// in words, said quietly (a finding, not a failure).
			if text, quiet := checkWords(words, p.Date, v, err); quiet {
				fmt.Fprintln(rs, text)
				rs.mu.Lock()
				rs.quietNote = text
				rs.mu.Unlock()
				return nil
			} else if text != "" {
				// The check itself failed: the panel and the log say so
				// in its worded sentence, not the engine's error.
				return plainErr{text, err}
			}
		}
		if err == nil {
			summary, _ := checkWords(words, p.Date, v, nil)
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
	go s.reportingJobInBackground(ctx, cancel, run)
	return map[string]any{"kind": "period_verify", "date": p.Date, "out": p.Dir}, nil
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

func (s *Server) reportingReadbackOptions() period.ReadbackOptions {
	return period.ReadbackOptions{ReadFile: s.files().Read, Open: s.files().Open, Glob: func(pattern string) ([]string, error) { return globFiles(s.files(), pattern) }}
}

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

func reportingPeriodFacts(p *period.Period) (any, error) { return readReportingPeriodFacts(disk, p) }
func (s *Server) reportingPeriodFacts(p *period.Period) (any, error) {
	return readReportingPeriodFacts(s.files(), p)
}

// patchSetupText patches only the submitted top-level keys of a setup
// file's text (raw): untouched comments and inherited keys survive. The
// setup save and the structure save (ST2b: a rename kept in step) share it.
func patchSetupText(raw []byte, req map[string]any) ([]byte, error) {
	allowed := valuationFileKeys()
	for k := range req {
		if !allowed[k] {
			return nil, fmt.Errorf("unknown valuation file key %s", k)
		}
	}
	return patchLeaves(raw, req)
}

// valuationFileKeys are the top-level keys a valuation's page may save:
// every key of the valuation file's shape in its loader
// (reporting.ValuationFileShape), and the format version and extends
// every file takes.
func valuationFileKeys() map[string]bool {
	allowed := map[string]bool{yamlx.FormatVersionKey: true, yamlx.ExtendsKey: true}
	shape := reflect.TypeOf(reporting.ValuationFileShape())
	for i := 0; i < shape.NumField(); i++ {
		if k, _ := yamlTag(shape.Field(i)); k != "" {
			allowed[k] = true
		}
	}
	return allowed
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
		// Every number plain (plainFloats: 30000000, never 3e+07).
		b, e := yaml.MarshalWithOptions(map[string]any{parts[len(parts)-1]: v}, plainFloats)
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
	return yamlx.KeepSource(before, next, nil), nil // what the save leaves as it was, in the file's own text
}

// wholeValue is a value patchLeaves writes whole at its key (a block of
// keys replacing a plain value), never expanded to its leaves.
type wholeValue struct{ v any }
