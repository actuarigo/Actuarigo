package gui

// Running a valuation (VP3a, D25, P10): POST /api/valuation/run?name=…
// takes the valuation's current close's inputs as saved (the close's
// refresh, period.Period.Refresh) and runs it (period.Period.Run), as one
// job on the projections' one slot (a second run is the same "a run is in
// progress" a projection gives). The run panel (web/shell.js) shows it by
// the valuation's label; its log is the engine's information lines and
// what was not calculated, in the basis's labels (reportingWords.plain).
// What a blank leaves not calculated never stops the run: it ends done,
// "with <n> things not calculated". The one stop is a file the run names
// that cannot be found or read, said as the file (file_error, the run
// panel's red). A close with a calculation that failed (IV1a, D1: one
// that failed, one skipped for it, or an input present and refused) ends
// failed, with its date and count, its failures first in the log; any
// other failure is the engine's message in plain words.
//
// Everything acts on the valuation named (valuationSetup,
// period.LoadValuation), never the model's first.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/goccy/go-yaml"
)

// valuationJob is the run state's kind for a valuation's run.
const valuationJob = "valuation"

// The run's words.
const (
	valuationRunTaking   = "Taking the inputs of the %s close as saved"
	valuationRunFirst    = "Making the first close, %s, from the inputs as saved"
	valuationRunRunning  = "Calculating the %s close"
	valuationRunNotCalc  = "Not calculated: %s"
	valuationRunSigned   = "The %s close is signed off, so its results stay as they are."
	valuationRunNewClose = "Make a new close on Methodology to run again"
	valuationRunHoldings = "The holdings file %s (portfolio %s) cannot be found"
	valuationRunFile     = "The file %s %s"
	// valuationRunFailed is one calculation that failed, listed first in
	// the run's log (IV1a).
	valuationRunFailed = "Failed: %s"
)

// notCalculatedNote is the end of a run that left n things uncalculated
// ("" for none): said after "done in <time>".
func notCalculatedNote(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "with 1 thing not calculated"
	}
	return fmt.Sprintf("with %d things not calculated", n)
}

// runValuationRoute is POST /api/valuation/run?name=…: as valuationHandle,
// but a model that does not load for a file it names that cannot be found
// or read (its own scenario file, an in-force file) is the run's one stop,
// said in the run panel as that file, never the loader's message (VP3a QA
// 1); any other refusal is valuationHandle's.
func (s *Server) runValuationRoute(r *http.Request) (any, error) {
	if !s.reportingOn() {
		return nil, notFound(period.ErrNoReporting)
	}
	name := r.URL.Query().Get("name")
	if name == "" {
		return nil, notFound(fmt.Errorf("name the valuation"))
	}
	vc, err := s.valuationContext(name)
	if err != nil {
		if text, file := valuationRunError(s.modelPath(), nil, s.programFiles(name, nil), err); file {
			return s.stoppedValuationRun(name, text)
		}
		return nil, err
	}
	v, err := s.runValuation(r, vc)
	if err != nil {
		// A file the run names that cannot be found or read, before it
		// starts (the valuation's own file): the panel's one stop too.
		if text, file := valuationRunError(s.modelPath(), vc.words, s.programFiles(name, vc), err); file {
			return s.stoppedValuationRun(name, text)
		}
		return nil, vc.words.plainError(err)
	}
	return v, nil
}

// stoppedValuationRun is a valuation's run that stops before it starts on
// a file that cannot be found or read: a job on the shared slot that ends
// at once with that file as its error (file_error), so the run panel says
// it in its red.
func (s *Server) stoppedValuationRun(name, text string) (any, error) {
	rs := &s.run
	if !rs.claim(func() {}, nil) {
		return nil, s.activeRunConflict()
	}
	label := valuationLabelOf(s.modelPath(), name)
	var seq int
	rs.finish(func() {
		rs.kind, rs.name, rs.valuation = valuationJob, label, name
		rs.resultHref = "#/valuation/" + name + "/" + vsecResults
		rs.queue, rs.progress, rs.reportingProgress = nil, nil, nil
		rs.stopped, rs.out, rs.runFile = "", "", ""
		rs.err, rs.fileError = text, true
		rs.began = time.Now()
		rs.log.Reset()
		fmt.Fprintln(&rs.log, text)
		rs.seq++
		seq = rs.seq
	})
	return map[string]any{"kind": valuationJob, "name": name, "label": label, "seq": seq, "instance": rs.instance}, nil
}

// valuationLabelOf is the valuation name's label when its model does not
// load: its basis read from its own file where that loads, else its name
// alone (period.ValuationLabel).
func valuationLabelOf(model, name string) string {
	view, _ := valuationModelView(model)
	if view == nil {
		return valuationLabel(name, "")
	}
	if v, err := period.ValuationOf(*view, name); err == nil {
		if setup, err := reporting.LoadSetupOrTemplate(v.File, v.Name); err == nil {
			return valuationLabel(name, setup.Basis())
		}
	}
	return valuationLabel(name, "")
}

// runNoDate is Run's answer for a valuation with no close on a model with
// no valuation date of its own.
const runNoDate = "Type the first close's date in New close…: this model has no valuation date of its own."

// runNoClose is Run's answer for a close the valuation does not have.
const runNoClose = "The valuation has no %s close."

// runValuation is POST /api/valuation/run?name=…[&close=<date>]: the
// valuation's current close (or the close named, a re-opened one Results
// offers Run for) refreshed from its inputs as saved and run, in the
// background.
func (s *Server) runValuation(r *http.Request, vc *valuationCtx) (any, error) {
	ctx, cancel := context.WithCancel(context.Background())
	rs := &s.run
	if !rs.claim(cancel, nil) {
		cancel()
		return nil, s.activeRunConflict()
	}
	model := s.modelPath()
	fail := func(err error) (any, error) {
		rs.unclaim()
		cancel()
		return nil, err
	}
	st, err := valuationModelSettings(model)
	if err != nil {
		return fail(err)
	}
	setup, err := period.LoadValuation(st, vc.name)
	if err != nil {
		return fail(namingFile(setup.File, err))
	}
	f, err := s.periodFolder(setup, nil, true)
	if err != nil {
		return fail(err)
	}
	// The current close: the last of the valuation's closes; with none,
	// the first is made at the page's date (period.PageCloseDate).
	date, current, earlier := vc.date, (*period.Period)(nil), false
	idx, err := period.Scan(setup.Periods)
	if err != nil {
		return fail(err)
	}
	if n := len(idx.Periods); n > 0 {
		date = idx.Periods[n-1].Date
		if want := r.URL.Query().Get("close"); want != "" {
			x, ok := idx.Get(want)
			if !ok {
				return fail(fmt.Errorf(runNoClose, want))
			}
			date, earlier = x.Date, x.Date != idx.Periods[n-1].Date
		}
		if current, err = f.Get(date); err != nil {
			return fail(err)
		}
	}
	if shownDate(date) == "" {
		// No close and no valuation date of the model's own: the first
		// close's date is asked for in words, never the zero date.
		return fail(errors.New(runNoDate))
	}
	label := valuationLabel(vc.name, vc.regime)
	rs.mu.Lock()
	rs.kind, rs.name, rs.valuation = valuationJob, label, vc.name
	rs.resultHref = "#/valuation/" + vc.name + "/" + vsecResults
	if earlier {
		rs.resultHref += "?close=" + date
	}
	rs.queue = nil
	rs.err, rs.stopped, rs.out, rs.runFile = "", "", setup.Periods, ""
	rs.began, rs.ended = time.Now(), time.Time{}
	rs.progress = nil
	rs.reportingProgress = map[string]rungraph.ProgressEvent{}
	rs.log.Reset()
	rs.seq++
	seq := rs.seq
	rs.mu.Unlock()
	words := vc.words
	named := s.programFiles(vc.name, vc)
	solved := sbaBlocks(vc)
	members := slices.Clone(vc.members.Blocks)
	var notes func([]closeCause) []resultsMissing
	if decl, ok := valuationResultsDecls[vc.regime]; ok && decl.rollForward != nil {
		notes = func(causes []closeCause) []resultsMissing { return s.wholeCloseNotes(vc, causes) }
	}
	run := func(ctx context.Context) error {
		market, _ := setup.Market(date)
		err := s.valuationRunOf(ctx, &valuationRun{f: f, st: st, model: model, name: vc.name, date: date, p: current, words: words, market: market, solved: solved, members: members, notes: notes, index: compile.ValuationIndex(vc.setup, date)})
		if err == nil || errors.Is(err, context.Canceled) {
			return err
		}
		if text, section, ok := settingNoValueStop(err, words, vc.regime, valuationLabel(vc.name, vc.regime)); ok {
			fmt.Fprintln(rs, text)
			rs.mu.Lock()
			rs.quietNote = text
			if section != "" {
				rs.quietLink, rs.quietHref = "Go to "+sectionTitle(section), "#/valuation/"+vc.name+"/"+section
			}
			rs.mu.Unlock()
			return nil
		}
		var failed *closeFailedStop
		if errors.As(err, &failed) {
			return failed
		}
		var signed *signedClose
		if errors.As(err, &signed) {
			note := fmt.Sprintf(valuationRunSigned, signed.date)
			fmt.Fprintln(rs, note)
			rs.mu.Lock()
			rs.quietNote, rs.quietLink, rs.quietHref = note, valuationRunNewClose, "#/valuation/"+vc.name+"/"+vsecMethodology
			rs.mu.Unlock()
			return nil
		}
		text, file := valuationRunError(model, words, named, err)
		rs.mu.Lock()
		rs.fileError = file
		rs.mu.Unlock()
		return errors.New(text)
	}
	go s.reportingJobInBackground(ctx, cancel, run)
	return map[string]any{"kind": valuationJob, "name": vc.name, "label": label, "date": date, "seq": seq, "instance": rs.instance}, nil
}

// signedClose is a current close signed off: not run, said quietly.
type signedClose struct{ date string }

func (e *signedClose) Error() string { return fmt.Sprintf(valuationRunSigned, e.date) }

// valuationRun is one run of a valuation's current close.
type valuationRun struct {
	f     *period.Folder
	st    projection.Settings
	model string
	name  string
	date  string
	p     *period.Period // nil: the valuation has no close yet
	words *reportingWords
	// market is the curves file the close reads ("" for none).
	market string
	// solved are the valuation's scenario-based blocks: their segments'
	// holdings are what the run reads (missingHoldings).
	solved []string
	// members are every block the valuation covers: a standalone one among
	// them reads its segment's holdings for its deficit (missingHoldings).
	members []string
	// index is the index scenarios the valuation names for the close
	// (compile.ValuationIndex): what a model it loads reads.
	index *runner.ValuationIndex
	// notes, for a basis whose Results says every cause of the whole close
	// (a roll-forward, IFRS 17), are the notes Results shows for the
	// close's causes: the run's count is theirs, so the panel and the page
	// agree (walk 10); nil: the count is the causes'.
	notes func([]closeCause) []resultsMissing
}

// valuationRunStart is called as a valuation's run starts; a test
// replaces it to hold a run (HoldRunsForTest).
var valuationRunStart = func(context.Context) {}

// valuationRunTaken is called once the close has taken its inputs, before
// it is calculated; a test replaces it to stop a run there.
var valuationRunTaken = func(context.Context) {}

// The status of a close whose last run did not finish on the inputs it
// took (VP3a): stopped, or failed.
const (
	lastRunStopped    = "its last run was stopped"
	lastRunUnfinished = "its last run did not finish"
)

// lastRunWords says why the valuation name's current close has no
// complete run on its inputs: the app's own last run of it, when that was
// it (stopped or failed), else that its last run did not finish.
func (s *Server) lastRunWords(name string) string {
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	if s.run.kind == valuationJob && s.run.valuation == name && s.run.stopped != "" {
		return lastRunStopped
	}
	return lastRunUnfinished
}

func (s *Server) valuationRunOf(ctx context.Context, v *valuationRun) error {
	rs := &s.run
	valuationRunStart(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := missingHoldings(v.st, v.model, v.solved, v.members, v.index); err != nil {
		return err
	}
	// The close's curves file and the tables and scenario files it names:
	// one that cannot be found or read is the one stop too, before the run
	// (the engine would leave the curves' results not calculated instead).
	if v.market != "" {
		if _, err := scenarios.LoadSnapshot(v.market); err != nil {
			if _, file := valuationRunError(v.model, nil, nil, err); file {
				return err
			}
		}
	}
	p := v.p
	switch {
	case p == nil:
		fmt.Fprintf(rs, valuationRunFirst+"\n", v.date)
		var err error
		if p, err = v.f.New(period.Model{Projection: v.model}, v.date, "none"); err != nil {
			return err
		}
	case !p.Open():
		// Sign-off is not on the pages (P1): the run is not a failure;
		// it says so quietly, with the way forward (VP3a QA 1).
		return &signedClose{date: v.date}
	default:
		fmt.Fprintf(rs, valuationRunTaking+"\n", v.date)
		// A close made before a Rename records the valuation's old name
		// (open question 13): it is this valuation's close (it is in its
		// closes folder), so it takes the name the model lists now.
		if err := p.RefreshFromModel(v.name); err != nil {
			return err
		}
	}
	valuationRunTaken(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	fmt.Fprintf(rs, valuationRunRunning+"\n", v.date)
	res, err := p.Run(ctx)
	if err != nil {
		return err
	}
	entries, err := closeEntries(p.Dir)
	if err != nil {
		return err
	}
	// A close with a failure (IV1a, D1) fails: its failures are listed
	// first; a stopped run keeps its own label.
	var failed *period.CloseFailed
	if ctx.Err() == nil {
		failed, _ = res.Failure(v.date).(*period.CloseFailed)
	}
	var lines []string
	if failed != nil {
		lines = v.words.failureLines(v.model, res)
	}
	info, causes := v.words.closeCauses(entries)
	var notCalc []string
	for _, c := range causes {
		notCalc = append(notCalc, c.text)
	}
	lines = append(lines, info...)
	for _, c := range notCalc {
		// A cause the close also says as information (an IFRS 17 close
		// that formed no cohorts) is logged once.
		if !slices.Contains(info, c) {
			lines = append(lines, c)
		}
	}
	// The count the run ends with: the notes Results shows, where the
	// basis says every cause it can link (walk 10); the log keeps every
	// line. A close whose causes give Results no note keeps their count,
	// so the run never ends a plain "done" with something not calculated.
	count := len(notCalc)
	if v.notes != nil {
		if n := len(v.notes(causes)); n > 0 {
			count = n
		}
	}
	// (VX2) A results workbook the run could not write: said, never a stop.
	if res.WorkbookNotWritten != "" {
		lines = append(lines, res.WorkbookNotWritten)
	}
	for _, l := range lines {
		fmt.Fprintln(rs, l)
	}
	if failed != nil {
		return &closeFailedStop{text: failed.Headline()}
	}
	rs.mu.Lock()
	if ctx.Err() == nil {
		rs.doneNote = notCalculatedNote(count)
		// The build the close recorded, and now (CL2a's run line).
		rs.ranWith = ranWith(p.Meta.Engine, time.Now())
	}
	rs.mu.Unlock()
	return nil
}

// closeFailedStop is a close that ran with a failed calculation (IV1a,
// D1): the run fails, said by the close's date and its count.
type closeFailedStop struct{ text string }

func (e *closeFailedStop) Error() string { return e.text }

// failureLines are the run's failures, each once: first each refused
// input, as its file relative to the model and the loader's own message;
// then the calculations that failed themselves for another reason, in the
// basis's words (those skipped for them are in the count).
func (w *reportingWords) failureLines(model string, res *period.RunResult) []string {
	var out []string
	if res == nil {
		return out
	}
	add := func(text string) {
		if line := fmt.Sprintf(valuationRunFailed, text); !slices.Contains(out, line) {
			out = append(out, line)
		}
	}
	for _, r := range res.Refused {
		if r.File == "" {
			add(r.Message)
		} else {
			add(modelRel(model, r.File) + ": " + r.Message)
		}
	}
	if res.Report == nil {
		return out
	}
	for _, n := range res.Report.Nodes {
		if n.State != rungraph.Failed || slices.ContainsFunc(res.Refused, func(r compile.Refused) bool { return strings.Contains(n.Error, r.Message) }) {
			continue
		}
		add(w.plain(n.Error))
	}
	return out
}

// closeEntries are a run close's requirements file read as entries:
// its information lines, its requirements with what they say is missing
// and the nodes they leave not computed, and its failed nodes.
func closeEntries(dir string) ([]period.RequirementEntry, error) {
	raw, err := disk.Read(filepath.Join(dir, period.RequirementsFile))
	if err != nil {
		return nil, err
	}
	return period.DecodeRequirementEntries(raw)
}

// missingHoldings is the one stop before a valuation's run: a holdings
// file (or its companion or cash flow file) that cannot be found, of a
// portfolio the run reads: the segments of the valuation's scenario-based
// blocks (blocks), and of its standalone blocks among members (each reads
// its segment's holdings for its deficit, compile.HeldAccount), each by
// the runner's own lookup of the segment a block's solve reads
// (runner.Model.SegmentPortfolios). A projection
// leaves such a portfolio out; a valuation's run is stopped and names it
// (P10's one stop). A portfolio nothing in the valuation reads stops
// nothing; a model that does not load has every portfolio checked (the
// run cannot go on, and a file it names is said as the file). A blank file
// is not a file named.
func missingHoldings(st projection.Settings, model string, blocks, members []string, index *runner.ValuationIndex) error {
	if len(blocks) == 0 && len(members) == 0 {
		return nil
	}
	var read map[string]bool // nil: every portfolio
	if m, err := valuationModelAt(model, index); err == nil {
		blocks = slices.Clone(blocks)
		if sh := m.Structure(); sh != nil {
			for _, b := range sh.Blocks {
				if b.Fungibility == projection.FungibilityStandalone && slices.Contains(members, b.Name) && !slices.Contains(blocks, b.Name) {
					blocks = append(blocks, b.Name)
				}
			}
		}
		if len(blocks) == 0 {
			return nil
		}
		read = map[string]bool{}
		for _, b := range blocks {
			ports, err := m.SegmentPortfolios(b)
			if err != nil {
				continue // the block's solve says why
			}
			for _, p := range ports {
				read[p] = true
			}
		}
	}
	for _, p := range st.Portfolios {
		if read != nil && !read[p.Name] {
			continue
		}
		for _, c := range p.Classes {
			for _, f := range c.Files() {
				if strings.TrimSpace(f.File) != "" && !portfolioFileExists(f.File) {
					return &runFileStop{text: fmt.Sprintf(valuationRunHoldings, modelRel(model, f.File), p.Name)}
				}
			}
		}
	}
	return nil
}

// portfolioFileExists reports whether a portfolio's file is there (the
// engine's test, runner's portfolioExists).
func portfolioFileExists(path string) bool { return disk.Exists(path) }

// runFileStop is a file the run names that cannot be found or read, said
// in words.
type runFileStop struct{ text string }

func (e *runFileStop) Error() string { return e.text }

// fileSaid matches the engine's sentence on a file that cannot be found
// or read (yamlx.FileError).
var fileSaid = regexp.MustCompile(`the file (\S+) (cannot be found|cannot be read)`)

// valuationRunError is a failed run's message as the run panel shows it,
// and whether it is a file that cannot be found or read: a file named
// relative to the model's folder, a file in the close's own work folder
// by its name; anything else the engine's message in the basis's labels
// (reportingWords.plain) and the page's words (uiErr).
func valuationRunError(model string, words *reportingWords, named map[string]string, err error) (string, bool) {
	var stop *runFileStop
	if errors.As(err, &stop) {
		return stop.text, true
	}
	var fe *yamlx.FileError
	if errors.As(err, &fe) {
		how := "cannot be read"
		if errors.Is(fe.Err, os.ErrNotExist) {
			how = "cannot be found"
		}
		return fileWords(model, named, fe.Path, how), true
	}
	if m := fileSaid.FindStringSubmatch(err.Error()); m != nil {
		return fileWords(model, named, m[1], m[2]), true
	}
	return uiErr(words.plainError(err)), false
}

// fileWords says a file that cannot be found or read: a file the program
// writes for the valuation by what it is (named: its path → its words,
// "The file for valuation EBS"), a user's file by its path relative to
// the model (P2, D14).
func fileWords(model string, named map[string]string, path, how string) string {
	if what, ok := named[filepath.Clean(path)]; ok {
		return what + " " + how
	}
	if what, ok := programCurveWords(named, path); ok {
		return what + " " + how
	}
	return fmt.Sprintf(valuationRunFile, modelRel(model, path), how)
}

// settingNoValue is the engine's refusal of a setting written with no
// value: its label.
var settingNoValue = regexp.MustCompile(`settings: [a-z0-9_]+: ([a-z0-9_]+): (?:(?:entities|blocks)\.([^:\s]+): )?(?:<nil>|"")?\s*is not a `)

// settingNoValueWords says it: the valuation's file, the setting, what to
// enter.
const settingNoValueWords = "%s gives no value for the %s; leave it out or enter %s."

// settingNoValueStop is a setting written with no value by hand (the top
// value, a block's or an entity's, empty or ""), which the engine refuses:
// said as the valuation's file, by the setting's label and member, with
// the section that holds it; false for any other error. It is a plain stop
// (the file can be read), not the red of a file that cannot (QA 3).
func settingNoValueStop(err error, words *reportingWords, regime, label string) (text, section string, ok bool) {
	m := settingNoValue.FindStringSubmatch(err.Error())
	if m == nil {
		return "", "", false
	}
	what := fmt.Sprintf(valuationFileWords, label)
	setting := strings.ReplaceAll(m[1], "_", " ")
	if words != nil {
		setting = words.settingWords(m[1])
	}
	setting = labelInSentence(setting, false)
	enter := "a value"
	if strings.HasSuffix(setting, "rate") {
		enter = "a rate"
	}
	if m[2] != "" {
		setting += " of " + m[2]
	}
	return fmt.Sprintf(settingNoValueWords, what, setting, enter), valuationSectionOf(regime, vinSetting+":"+m[1]), true
}

// sectionTitle is a valuation page's section's title.
func sectionTitle(id string) string {
	for _, s := range valuationSectionInfo {
		if s.ID == id {
			return s.Title
		}
	}
	return ""
}

// The program's own files of a valuation, by what they are.
const (
	valuationFileWords = "The file for valuation %s"
	rulesFileWords     = "The asset rules saved on Assets and Reinvestment"
)

// programFiles are the files the program writes for the valuation name
// (its own file, its SBA asset rules), by their paths, with the words
// that name them; vc nil when the valuation does not load.
func (s *Server) programFiles(name string, vc *valuationCtx) map[string]string {
	model := s.modelPath()
	out := map[string]string{}
	label := valuationLabelOf(model, name)
	if vc != nil {
		label = valuationLabel(name, vc.regime)
		if rules := valuationRulesFile(vc); rules != "" {
			out[filepath.Clean(rules)] = rulesFileWords
		}
		// The curves the pages write on Scenarios and rates (VP2d).
		out[curvesDirKey], out[regimeKey] = programCurvesDir(vc), vc.regime
	}
	if view, _ := valuationModelView(model); view != nil {
		if v, err := period.ValuationOf(*view, name); err == nil {
			out[filepath.Clean(v.File)] = fmt.Sprintf(valuationFileWords, label)
		}
	}
	return out
}

// modelRel is path relative to the model's folder when it is under it;
// a file in a close's work folder (a run's materialized copy) by its name.
func modelRel(model, path string) string {
	if i := strings.Index(filepath.ToSlash(path), "/"+period.WorkFolder+"/"); i >= 0 && strings.Contains(filepath.ToSlash(path), ".tmp/") {
		return filepath.Base(path)
	}
	if rel, err := filepath.Rel(filepath.Dir(model), path); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return filepath.Base(path)
}

// ---- freshness: which of a valuation's inputs changed --------------------

// changedInputs are the labels of the valuation's own inputs (its file's
// keys, its basis settings, its per-close values at date and its SBA asset
// rules) whose values differ between old and now, the texts of one of its
// files: in the placement table's order. file says which file the texts
// are (vinFile and vinSetting: the valuation's file; vinRules: its rules).
func changedInputs(vc *valuationCtx, rules bool, old, now []byte, date string) []string {
	var a, b map[string]any
	if yaml.Unmarshal(old, &a) != nil || yaml.Unmarshal(now, &b) != nil {
		return nil
	}
	var out []string
	for _, h := range valuationHomes {
		if h.Basis != "" && h.Basis != vc.regime || h.ReadOnly {
			continue
		}
		var x, y any
		switch {
		case rules && h.In == vinRules:
			x, y = lookupPath(a, h.Key), lookupPath(b, h.Key)
		case !rules && h.In == vinFile:
			x, y = a[h.Key], b[h.Key]
		case !rules && h.In == vinSetting && h.PerClose:
			x, y = closeValueOf(a, date, h.Key), closeValueOf(b, date, h.Key)
		case !rules && h.In == vinSetting:
			x, y = lookupPath(a, "settings."+h.Key), lookupPath(b, "settings."+h.Key)
		default:
			continue
		}
		// A blank the page saves as a value (the cost of capital rate's 0,
		// VP2d) is that value: no change.
		if h.BlankSaves != nil {
			if x == nil {
				x = h.BlankSaves
			}
			if y == nil {
				y = h.BlankSaves
			}
		}
		if !reflect.DeepEqual(sameNumbers(x), sameNumbers(y)) {
			out = append(out, changeLabel(h))
		}
	}
	// The close's curves file named or changed (the pages write it on
	// Scenarios and rates): the curves (QA 3).
	if !rules && !reflect.DeepEqual(closeValueOf(a, date, "market"), closeValueOf(b, date, "market")) {
		out = append(out, curvesItem)
	}
	return out
}

// sameNumbers is a parsed YAML value with every number a float64, so a
// value written 5000 and 5000.0 compares the same.
func sameNumbers(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = sameNumbers(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = sameNumbers(e)
		}
		return out
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case uint64:
		return float64(x)
	case float32:
		return float64(x)
	}
	return v
}

// closeValueOf is a per-close value as a close on date reads it: the
// entry on date, else the latest earlier one that gives it, whole
// (reporting.Setup.CloseValues' rule).
func closeValueOf(doc map[string]any, date, key string) any {
	at, _ := doc["at_close"].(map[string]any)
	best, found := "", any(nil)
	for d, e := range at {
		entry, _ := e.(map[string]any)
		v, ok := entry[key]
		if !ok || d > date || d < best {
			continue
		}
		best, found = d, v
	}
	return found
}

// changeLabel is an input's label as a status names it: the placement
// table's label, a method by its group's.
func changeLabel(h valuationHome) string {
	if h.Label != "Method" {
		return h.Label
	}
	// Named once by its path: the subpage it is on, else its group (a
	// group that is itself "Method" says nothing more).
	prefix := h.Group
	for _, s := range valuationSubsFor(h.Basis) {
		if h.Sub != "" && s.ID == h.Sub && s.Section == h.Section {
			prefix = s.Label
		}
	}
	if prefix == "" || prefix == h.Label {
		return h.Label
	}
	return prefix + " method"
}

// changedWords says a close's changed inputs in a few words: "Cost of
// capital rate changed", "A and B changed", "A and 2 other inputs
// changed"; "" for none.
// removedWords says the files a close read that are gone: "A removed",
// "A and B removed", "A and 2 other files removed"; "" for none.
func removedWords(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0] + " removed"
	case 2:
		return items[0] + " and " + labelInSentence(items[1], false) + " removed"
	}
	return fmt.Sprintf("%s and %d other files removed", items[0], len(items)-1)
}

func changedWords(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0] + " changed"
	case 2:
		return items[0] + " and " + labelInSentence(items[1], false) + " changed"
	}
	return fmt.Sprintf("%s and %d other inputs changed", items[0], len(items)-1)
}
