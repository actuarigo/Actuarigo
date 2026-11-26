package gui

// Home's valuations (VP2a): the Valuations section above the projections
// (homeValuations, on GET /api/home), the "New valuation" dialog's offer
// (GET /api/valuations/new) and its Create, and a row's Rename and Remove
// (POST /api/valuations). Every status, date, count and sentence a row or
// the dialog shows is said here; the page shows them. Each write holds the
// job slot as every reporting write does (holdJob), and writes the model's
// projection file and the valuation's file together (yamlx.WriteFileSet).

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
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

// nonName are the characters a name may not use (projectionName's rule).
var nonName = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func (s *Server) valuationsRoutes() {
	s.mux.HandleFunc("GET /api/valuations/new", handle(s.newValuationOffer))
	s.mux.HandleFunc("POST /api/valuations", handle(s.changeValuations))
}

// valuationsFolder is the folder beside the model a new valuation's file
// is written in: valuations/<name>.yaml, its closes valuations/<name>/closes
// (reporting.DefaultCloses).
const valuationsFolder = "valuations"

// valuationHeadlines are each basis's headline result on Home: the step of
// its plan whose entity values the row adds up, and the result's label. A
// basis with none shows a dash. sum: the entities' values added up (P10:
// US statutory's statutory reserve after reinsurance, UP3); else a single
// entity's alone.
var valuationHeadlines = map[string]struct {
	step, label string
	sum         bool
}{
	"ebs":     {step: "tp_entity", label: "Technical provisions"},
	"us_stat": {step: "reserve_entity", label: "Statutory reserve", sum: true},
}

// The states of a valuation's row, in the words projections use.
const (
	valNotRun    = "not_run"
	valRunning   = "running"
	valUpToDate  = "up_to_date"
	valOutOfDate = "out_of_date"
)

// homeValuation is one row of Home's Valuations section.
type homeValuation struct {
	Name string `json:"name"`
	// Label is the name as a page writes it (period.ValuationLabel); Sub
	// the basis's label, the entities and the count of blocks.
	Label string `json:"label"`
	Sub   string `json:"sub"`
	// Date is the current close's date ("" with no close); DateSub
	// "previous <date>", "first close" or "No close yet".
	Date    string `json:"date,omitempty"`
	DateSub string `json:"date_sub"`
	// State is not_run, running, up_to_date or out_of_date; Status its
	// words, Why the hover text.
	State  string `json:"state"`
	Status string `json:"status"`
	Why    string `json:"why,omitempty"`
	// Headline is the basis's headline result with its label, "" for a
	// dash; Results the page it opens.
	Headline string `json:"headline,omitempty"`
	Results  string `json:"results,omitempty"`
	Href     string `json:"href"`
	// Error is a file of the valuation that cannot be found or read, in
	// words; FileError says it as a file (the kit's file note).
	Error     string `json:"error,omitempty"`
	FileError bool   `json:"file_error,omitempty"`
	basis     string // the basis's label, for the note's line
	note      string // the basis's unvetted note (yamlx.UnvettedNote)
	ran       string // when the close's last complete run finished (Results' line, VP3b)
}

// homeValuations are the model's valuations as Home's rows, in the model's
// order, and the one line carrying the bases' notes; none for a model
// listing no valuation (D7).
func (s *Server) homeValuations() ([]homeValuation, string) {
	model := s.modelPath()
	if model == "" || !s.reportingOn() {
		return nil, ""
	}
	st, err := projection.LoadSettings(model)
	if err != nil {
		rows := s.unloadedValuations(model, err)
		return rows, valuationNotes(rows)
	}
	runningName := s.runningValuation()
	out := []homeValuation{}
	for _, v := range st.Reporting {
		out = append(out, s.homeValuationOf(&st, v, runningName))
	}
	return out, valuationNotes(out)
}

// valuationSubLine is a row's line beneath its name: the basis's label,
// the entities it covers (those its file lists, a blank list every
// entity, less those an earlier valuation on the basis holds) and its
// count of blocks (left out when it is not known).
func valuationSubLine(st *projection.Settings, setup reporting.Setup, regime, basis string, blocks int, blocksKnown bool) string {
	var sub []string
	if basis != "" {
		sub = append(sub, basis)
	}
	labels := entityLabels(st)
	ents := []string{}
	listed, all := setup.Scope[regime].Entities, setup.Scope[regime].Entities == nil
	if st.Structure != nil && !impliedEntity(st) {
		for _, e := range st.Structure.Entities {
			if _, held := setup.HeldElsewhere[e.Name]; !held && (all || slices.Contains(listed, e.Name)) {
				ents = append(ents, labels[e.Name])
			}
		}
	}
	if len(ents) > 0 {
		sub = append(sub, strings.Join(ents, ", "))
	}
	if blocksKnown {
		sub = append(sub, numbered(blocks, "block", "blocks"))
	}
	return strings.Join(sub, " · ")
}

// unloadedValuations are Home's rows when the model does not load for a
// file it names that cannot be found or read (VP3a QA 1): each valuation
// the model lists, its one red the file (the run's one stop, said as
// Run says it); none for any other refusal, or a model listing no
// valuation (a model with no valuation is unchanged).
func (s *Server) unloadedValuations(model string, err error) []homeValuation {
	text, file := valuationRunError(model, nil, nil, err)
	if !file {
		return nil
	}
	view, _ := projection.InspectSettings(model)
	if view == nil {
		return nil
	}
	var out []homeValuation
	for _, v := range view.Reporting {
		out = append(out, s.unloadedRow(model, view, v, text))
	}
	return out
}

// unloadedRow is a valuation's row when its model does not load: what its
// own file and its closes folder say (its basis, entities, blocks, the
// current close's date, the basis's note), with the model's file as its
// one red; what needs the model (its status, its headline) is not said
// rather than said wrongly.
func (s *Server) unloadedRow(model string, view *projection.Settings, v projection.Valuation, text string) homeValuation {
	row := homeValuation{Name: v.Name, Label: period.ValuationLabel(v.Name, ""), Href: "#/valuation/" + v.Name, Error: text, FileError: true}
	setup, err := reporting.LoadSetupOrTemplate(v.File, v.Name)
	if err != nil {
		return row
	}
	if held, err := compile.WithHeld(*view, setup); err == nil {
		setup = held
	}
	regime, blocks, known := setup.Regime, 0, false
	if plans, err := s.reportingPlans(setup); err == nil && len(plans) > 0 {
		p := plans[0]
		regime, row.basis = p.Regime, p.Label
		if on, note := reportingNotice(p); on {
			row.note = note
		}
		if view.Structure != nil {
			if m, err := compile.EffectiveScope(setup, p, view.Structure); err == nil {
				blocks, known = len(m.Blocks), true
			}
		}
	}
	row.Label = period.ValuationLabel(v.Name, regime)
	row.Sub = valuationSubLine(view, setup, regime, row.basis, blocks, known)
	if idx, err := period.Scan(setup.Periods); err == nil {
		row.DateSub = "No close yet"
		if n := len(idx.Periods); n > 0 {
			row.Date, row.DateSub = idx.Periods[n-1].Date, "first close"
			if n > 1 {
				row.DateSub = "previous " + idx.Periods[n-2].Date
			}
		}
	}
	return row
}

// runningValuation is the name of the valuation a reporting job going on
// runs, "" for none.
func (s *Server) runningValuation() string {
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	if s.run.running && s.run.holding == "" && reportingJobKind(s.run.kind) {
		return s.run.valuation
	}
	return ""
}

// valuationNotes is the line under the section: each basis's note once,
// "<basis>: <note>." in the rows' order.
func valuationNotes(rows []homeValuation) string {
	seen := map[string]bool{}
	var parts []string
	for _, r := range rows {
		if r.note == "" || seen[r.basis] {
			continue
		}
		seen[r.basis] = true
		text := strings.TrimSpace(r.note)
		if !strings.HasSuffix(text, ".") {
			text += "."
		}
		parts = append(parts, r.basis+": "+text)
	}
	return strings.Join(parts, " ")
}

func (s *Server) homeValuationOf(st *projection.Settings, v projection.Valuation, runningName string) homeValuation {
	// The label its own file's basis gives it, the name's alone until then
	// (one label for the row, the panel and the messages, QA 3).
	row := homeValuation{Name: v.Name, Label: period.ValuationLabel(v.Name, ""), Href: "#/valuation/" + v.Name, State: valNotRun, Status: "Not run", DateSub: "No close yet"}
	// A file the model's list names that cannot be found: the one thing
	// said, as a file (the kit's file note).
	if !s.files().Exists(v.File) {
		row.Error, row.FileError = "The file for valuation "+period.ValuationLabel(v.Name, "")+" cannot be found", true
		// Its closes and status cannot be read: not said (VP3a QA 2).
		row.State, row.Status, row.DateSub = "", "", ""
		return row
	}
	vc, err := s.valuationContext(v.Name)
	if err != nil {
		row.Error, row.FileError = uiErr(err), true
		// Its closes and status cannot be read: not said (VP3a QA 2).
		row.State, row.Status, row.DateSub = "", "", ""
		return row
	}
	row.Label = period.ValuationLabel(v.Name, vc.regime)
	row.basis = "No basis"
	if vc.plan != nil {
		row.basis = vc.plan.Label
		if on, text := reportingNotice(vc.plan); on {
			row.note = text
		}
	}
	row.Sub = valuationSubLine(st, vc.setup, vc.regime, row.basis, len(vc.members.Blocks), vc.membersKnown)
	idx, err := period.Scan(vc.setup.Periods)
	if err != nil {
		row.Error = uiErr(err)
		return row
	}
	if n := len(idx.Periods); n > 0 {
		cur := idx.Periods[n-1]
		row.Date, row.DateSub = cur.Date, "first close"
		if n > 1 {
			row.DateSub = "previous " + idx.Periods[n-2].Date
		}
		s.valuationStatus(&row, vc, cur)
	}
	if runningName == v.Name {
		row.State, row.Status, row.Why = valRunning, "Running", ""
	}
	return row
}

// valuationStatus sets a row's status and headline from its current close:
// not run while it has no results; else up to date, ran at the time its
// run finished, or out of date with the first input that changed since
// the close took its inputs (or the close's own note).
func (s *Server) valuationStatus(row *homeValuation, vc *valuationCtx, cur period.Entry) {
	if cur.State == period.StateDraft {
		return
	}
	// A close's run is complete on its inputs when it wrote its
	// requirements, the run's last file; taking inputs (a refresh) and
	// starting a run remove it (period.Refresh, period.Run). A close with
	// results and no requirements had its last run stopped or failed
	// after it took its inputs: out of date, no headline (VP3a).
	fi, err := s.files().Stat(filepath.Join(cur.Dir, period.RequirementsFile))
	if err != nil {
		why := s.lastRunWords(vc.name)
		// An input changed since, said beside it.
		if f, err := period.Open(vc.setup, s.modelPath(), session.Options(s.version, nil, nil)); err == nil {
			if p, err := f.Get(cur.Date); err == nil {
				if words := s.closeChangeWords(vc, p, cur.Date); words != "" {
					why += "; " + words
				}
			}
		}
		row.State, row.Status, row.Why = valOutOfDate, "Out of date · "+why, why
		return
	}
	ran := fi.ModTime().Local().Format("2006-01-02 15:04")
	row.State, row.Status, row.ran = valUpToDate, "Up to date · ran "+ran, ran
	if cur.State == period.StateInterrupted {
		row.State, row.Status, row.Why = valOutOfDate, "Out of date · "+cur.Note, cur.Note
		return
	}
	f, err := period.Open(vc.setup, s.modelPath(), session.Options(s.version, nil, nil))
	if err != nil {
		return
	}
	p, err := f.Get(cur.Date)
	if err != nil {
		return
	}
	switch {
	case cur.State == period.StateNeedsRerun:
		row.State, row.Status, row.Why = valOutOfDate, "Out of date · "+cur.Note, cur.Note
	default:
		if words := s.closeChangeWords(vc, p, cur.Date); words != "" {
			row.State, row.Status, row.Why = valOutOfDate, "Out of date · "+words, words
		}
	}
	if head, ok := valuationHeadlines[vc.regime]; ok {
		if results, err := p.ReadResults(period.ReadbackOptions{ReadFile: s.files().Read}); err == nil {
			// Only a single read-back is shown, as the engine wrote it: a
			// valuation of several entities has one figure per entity and
			// no total of its own (that needs the engine), so a dash.
			var found []float64
			whole := true
			for _, b := range results {
				for _, r := range b.Rows {
					if r.Step != head.step {
						continue
					}
					if r.Computed && r.Value != nil {
						found = append(found, *r.Value)
					} else {
						whole = false
					}
				}
			}
			if whole && head.sum && len(found) > 1 {
				total := 0.0
				for _, x := range found {
					total += x
				}
				found = []float64{total}
			}
			if whole && len(found) == 1 {
				row.Headline = head.label + " " + amountText(found[0])
				row.Results = row.Href + "/results"
			}
		}
	}
}

// closeChangeWords are the close's input changes since it took its
// inputs, in the user's words, "" for none. What moves no number of the
// close is no change: another valuation's entry in the model's list, and
// a valuation's file moved by a Rename (closeModelSame, setupMoved).
func (s *Server) closeChangeWords(vc *valuationCtx, p *period.Period, date string) string {
	changes, err := p.InputsChanged()
	if err != nil {
		return ""
	}
	model := s.modelPath()
	changes = slices.DeleteFunc(changes, func(c period.Change) bool {
		switch {
		case filepath.Clean(c.File) == filepath.Clean(model):
			return c.Now != "" && s.closeModelSame(model, p.Meta.Valuation, vc.name, c.Was)
		case c.Role == period.RoleSetup:
			return s.setupMoved(model, c)
		}
		return false
	})
	if len(changes) == 0 {
		return ""
	}
	return s.changesWords(vc, date, changes)
}

// entityLabels are the model's entities' labels by name (the name where
// none is given).
func entityLabels(st *projection.Settings) map[string]string {
	out := map[string]string{}
	if st.Structure == nil {
		return out
	}
	for _, e := range st.Structure.Entities {
		out[e.Name] = e.Label
		if e.Label == "" {
			out[e.Name] = e.Name
		}
	}
	return out
}

// numbered is "1 block", "3 blocks", "1,200 blocks".
func numbered(n int, one, many string) string {
	return thousands(int64(n)) + " " + plural(n, one, many)
}

// homeSummary is the page heading's count line: the valuations (when the
// model lists any) and the projections, then how many of each are out of
// date or not run ("2 valuations · 1 projection · 1 valuation not run");
// "all up to date" when nothing is.
func homeSummary(projections []homeProjection, valuations []homeValuation) string {
	parts := []string{}
	if len(valuations) > 0 {
		parts = append(parts, numbered(len(valuations), "valuation", "valuations"))
	}
	parts = append(parts, numbered(len(projections), "projection", "projections"))
	stale, notRun := 0, 0
	for _, p := range projections {
		switch p.Freshness.State {
		case "out_of_date", "failed", "untracked":
			stale++
		case "not_run":
			notRun++
		}
	}
	vStale, vNotRun, vRunning, vUnread := 0, 0, 0, 0
	for _, v := range valuations {
		switch v.State {
		case valOutOfDate:
			vStale++
		case valNotRun:
			vNotRun++
		case valRunning:
			vRunning++
		case "":
			vUnread++
		}
	}
	status := []string{}
	// With valuations beside them the projections' counts carry their noun,
	// as the valuations' do; with none, the line reads as it always has.
	switch {
	case len(valuations) == 0:
		if stale > 0 {
			status = append(status, strconv.Itoa(stale)+" out of date")
		}
		if notRun > 0 {
			status = append(status, strconv.Itoa(notRun)+" not run yet")
		}
	default:
		if stale > 0 {
			status = append(status, numbered(stale, "projection", "projections")+" out of date")
		}
		if notRun > 0 {
			status = append(status, numbered(notRun, "projection", "projections")+" not run")
		}
	}
	if vStale > 0 {
		status = append(status, numbered(vStale, "valuation", "valuations")+" out of date")
	}
	if vNotRun > 0 {
		status = append(status, numbered(vNotRun, "valuation", "valuations")+" not run")
	}
	// A valuation running is neither up to date nor out of date yet (VP3a).
	if vRunning > 0 {
		status = append(status, numbered(vRunning, "valuation", "valuations")+" running")
	}
	// A valuation whose status cannot be read is not known to be up to
	// date (QA 3).
	if vUnread > 0 {
		status = append(status, numbered(vUnread, "valuation", "valuations")+" could not be read")
	}
	if len(status) == 0 && len(projections)+len(valuations) > 0 {
		status = append(status, "all up to date")
	}
	return strings.Join(append(parts, status...), " · ")
}

// ---- New valuation -------------------------------------------------------

// valuationBasis is a basis the dialog offers: its name, label and, for
// each of the model's entities already in another valuation on it, which
// (in words, beside its tick).
type valuationBasis struct {
	ID    string            `json:"id"`
	Label string            `json:"label"`
	Held  map[string]string `json:"held"`
	// Ticked are the entities ticked when the basis is chosen: those no
	// other valuation on it holds.
	Ticked []string `json:"ticked"`
	// NoneTicked is what Create covers on this basis with no entity
	// ticked, in words.
	NoneTicked string `json:"none_ticked"`
}

// offerRow is one of the dialog's rows: its label, small print and what a
// blank means, in words. The legal entities' and the date's are their
// declared homes' (valuationHomes).
type offerRow struct {
	Label string `json:"label"`
	Small string `json:"small,omitempty"`
	Blank string `json:"blank,omitempty"`
}

type valuationEntity struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

// valuationOffer is GET /api/valuations/new's answer.
type valuationOffer struct {
	Bases    []valuationBasis  `json:"bases"`
	Entities []valuationEntity `json:"entities"`
	// Implied is a model declaring no legal entity: its one implied entity
	// is shown ticked, and a valuation of it lists none.
	Implied bool     `json:"implied"`
	Date    string   `json:"date"`
	Taken   []string `json:"taken"`
	// Rows are the dialog's rows' words: name, basis, entities, date.
	Rows map[string]offerRow `json:"rows"`
	// NoBasis says, when the program offers no basis, why the dialog asks
	// nothing.
	NoBasis string `json:"no_basis,omitempty"`
}

// declaredHome is the declared home of the input in:key.
func declaredHome(in, key string) valuationHome {
	for _, h := range append(slices.Clone(newValuationHomes), valuationHomes...) {
		if h.In == in && h.Key == key {
			return h
		}
	}
	return valuationHome{}
}

// askRow is a declared input's words as New valuation asks it.
func askRow(h valuationHome) offerRow {
	r := offerRow{Label: h.Label, Small: h.Small, Blank: h.Blank}
	if h.Ask != "" {
		r.Label, r.Small = h.Ask, h.AskSmall
	}
	if h.AskBlank != "" {
		r.Blank = h.AskBlank
	}
	return r
}

func (s *Server) newValuationOffer(_ *http.Request) (any, error) {
	model := s.modelPath()
	if model == "" {
		return nil, errNoModel
	}
	st, err := projection.LoadSettings(model)
	if err != nil {
		return nil, err
	}
	out := valuationOffer{Bases: []valuationBasis{}, Entities: []valuationEntity{}, Taken: []string{}, Date: modelDate(st.ValuationDate)}
	out.Implied = impliedEntity(&st)
	date := askRow(declaredHome(vinClose, "date"))
	date.Blank = fmt.Sprintf(date.Blank, out.Date) // the model's own date, filled in
	out.Rows = map[string]offerRow{
		"name":     askRow(declaredHome(vinList, "name")),
		"basis":    askRow(declaredHome(vinFile, "basis")),
		"entities": askRow(declaredHome(vinFile, "entities")),
		"date":     date,
	}
	labels := entityLabels(&st)
	if st.Structure != nil {
		for _, e := range st.Structure.Entities {
			out.Entities = append(out.Entities, valuationEntity{Name: e.Name, Label: labels[e.Name]})
		}
	}
	if len(out.Entities) == 0 {
		out.Entities = append(out.Entities, valuationEntity{Name: projection.DefaultEntity, Label: projection.DefaultEntity})
	}
	for _, v := range st.Reporting {
		out.Taken = append(out.Taken, v.Name)
	}
	for _, p := range s.builtinBases() {
		b := valuationBasis{ID: p.name, Label: p.plan.Label, Held: map[string]string{}, Ticked: []string{}}
		held := s.heldOn(&st, p.name)
		for _, e := range out.Entities {
			if other, ok := held[e.Name]; ok {
				b.Held[e.Name] = "In " + other
				continue
			}
			b.Ticked = append(b.Ticked, e.Name)
		}
		b.NoneTicked = noneTickedWords(out, b, labels)
		out.Bases = append(out.Bases, b)
	}
	if len(out.Bases) == 0 {
		out.NoBasis = "This program has no valuation basis to offer"
	}
	return out, nil
}

// noneTickedWords says what Create covers on basis b with no entity
// ticked: every legal entity (the blank's meaning), less those another
// valuation on the basis holds.
func noneTickedWords(out valuationOffer, b valuationBasis, labels map[string]string) string {
	blank := out.Rows["entities"].Blank
	if out.Implied {
		return "None ticked: " + blank
	}
	var free []string
	for _, e := range out.Entities {
		if _, held := b.Held[e.Name]; !held {
			free = append(free, labels[e.Name])
		}
	}
	switch {
	case len(free) == len(out.Entities):
		return "None ticked: " + blank
	case len(free) == 0:
		return "None ticked: " + blank + " not in another valuation on " + b.Label + ", which here is none"
	}
	return "None ticked: " + blank + " not in another valuation on " + b.Label + ": " + joinWords(free)
}

type namedPlan struct {
	name string
	plan *plan.Plan
}

// builtinBases are the program's built-in bases (regimes.Names) whose plan
// loads, EBS first, then the rest in their order.
func (s *Server) builtinBases() []namedPlan {
	names := regimes.Names()
	slices.SortStableFunc(names, func(a, b string) int {
		switch {
		case a == "ebs" && b != "ebs":
			return -1
		case b == "ebs" && a != "ebs":
			return 1
		}
		return 0
	})
	out := []namedPlan{}
	for _, n := range names {
		ps, err := s.reportingPlans(reporting.Setup{Bases: []string{n}})
		if err != nil || len(ps) == 0 {
			continue
		}
		out = append(out, namedPlan{n, ps[0]})
	}
	return out
}

// heldOn is, for each entity an existing valuation of the model on basis
// lists, that valuation's label: the engine's rule (compile.WithHeld,
// through period.LoadValuation's reading), asked for a valuation listed
// after every existing one.
func (s *Server) heldOn(st *projection.Settings, basis string) map[string]string {
	out := map[string]string{}
	regime, _ := regimes.Regime(basis)
	for _, v := range st.Reporting {
		o, err := reporting.LoadSetup(v.File, v.Name)
		if err != nil || o.Basis() != basis {
			continue
		}
		listed := o.Scope[o.Regime].Entities
		if listed == nil && st.Structure != nil {
			for _, e := range st.Structure.Entities {
				listed = append(listed, e.Name)
			}
		}
		for _, e := range listed {
			if _, ok := out[e]; !ok {
				out[e] = period.ValuationLabel(v.Name, regime)
			}
		}
	}
	return out
}

// impliedEntity reports whether the model declares no legal entity, so
// its one entity is implied (projection.DefaultEntity).
func impliedEntity(st *projection.Settings) bool {
	return st.Structure == nil || len(st.Structure.Entities) == 1 && st.Structure.Entities[0].Name == projection.DefaultEntity
}

// valuationsReq is POST /api/valuations: create (name, basis, entities,
// date), rename (name, to) or remove (name).
type valuationsReq struct {
	Action   string   `json:"action"`
	Name     string   `json:"name"`
	To       string   `json:"to"`
	Basis    string   `json:"basis"`
	Entities []string `json:"entities"`
	Date     string   `json:"date"`
}

func (s *Server) changeValuations(r *http.Request) (any, error) {
	req, err := decode[valuationsReq](r)
	if err != nil {
		return nil, err
	}
	model := s.modelPath()
	if model == "" {
		return nil, errNoModel
	}
	release, err := s.holdJob("A change to the valuations")
	if err != nil {
		return nil, err
	}
	defer release()
	switch req.Action {
	case "create":
		return s.createValuation(model, req)
	case "rename":
		return s.renameValuation(model, req)
	case "remove":
		return s.removeValuation(model, req)
	}
	return nil, fmt.Errorf("unknown action %q", req.Action)
}

// modelValuation is one entry of the model's valuations: list as written.
type modelValuation struct {
	Name string `yaml:"name"`
	File string `yaml:"file"`
}

// modelValuations are the model file's valuations: list as written (paths
// as the file writes them).
func (s *Server) modelValuations(model string) ([]byte, []modelValuation, error) {
	raw, err := s.files().Read(model)
	if err != nil {
		return nil, nil, err
	}
	var doc struct {
		Valuations []modelValuation `yaml:"valuations"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, nil, err
	}
	return raw, doc.Valuations, nil
}

// valuationsText is the model file's text with its valuations: list
// replaced by list (taken out when empty). Only the list's own lines are
// touched: every other byte of the file is kept, so a model taken back to
// no valuation is byte for byte what it was. A file with no list gets one
// at its end.
func valuationsText(raw []byte, list []modelValuation) ([]byte, error) {
	before, _, after, found := valuationsBlock(raw)
	block := ""
	if len(list) > 0 {
		block = "valuations:\n"
		for _, v := range list {
			block += "  - {name: " + flowScalar(v.Name) + ", file: " + flowScalar(v.File) + "}\n"
		}
	}
	if !found {
		if block == "" {
			return raw, nil
		}
		out := slices.Clone(raw)
		if len(out) > 0 && out[len(out)-1] != '\n' {
			out = append(out, '\n')
		}
		return append(out, block...), nil
	}
	return []byte(string(before) + block + string(after)), nil
}

// valuationsBlock splits a model file's text around its top-level
// valuations: key: the key's line and the indented or blank lines under it.
func valuationsBlock(raw []byte) (before, block, after []byte, found bool) {
	lines := strings.SplitAfter(string(raw), "\n")
	start := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "valuations:") {
			start = i
			break
		}
	}
	if start < 0 {
		return raw, nil, nil, false
	}
	end := start + 1
	for end < len(lines) {
		l := lines[end]
		if t := strings.TrimSpace(l); t != "" && l[0] != ' ' && l[0] != '\t' && !(l[0] == '-' && strings.HasPrefix(t, "- ")) {
			break
		}
		end++
	}
	// Blank lines at the block's end belong to what follows.
	for end > start+1 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return []byte(strings.Join(lines[:start], "")), []byte(strings.Join(lines[start:end], "")), []byte(strings.Join(lines[end:], "")), true
}

// plainScalar is a scalar a YAML flow mapping writes unquoted.
var plainScalar = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./-]*$`)

// flowScalar is s as a flow mapping's value: bare when plain, else quoted.
func flowScalar(s string) string {
	if plainScalar.MatchString(s) {
		return s
	}
	return strconv.Quote(s)
}

// withoutValuations is a model file's text with its valuations: list taken
// out: what every projection reads of it (the list moves no projection's
// numbers, TestValuationsOffEqualsAbsent).
func withoutValuations(raw []byte) []byte {
	before, _, after, found := valuationsBlock(raw)
	if !found {
		return raw
	}
	return []byte(string(before) + string(after))
}

// valuationEntry is the model file's entry for the valuation named name,
// as written ("" for none).
func valuationEntry(raw []byte, name string) string {
	var doc struct {
		Valuations []modelValuation `yaml:"valuations"`
	}
	if yaml.Unmarshal(raw, &doc) != nil {
		return "?"
	}
	for _, v := range doc.Valuations {
		if v.Name == name {
			return v.Name + "\x00" + v.File
		}
	}
	return ""
}

// typedText is what a user typed, quoted back in a message: its slashes
// drawn as the look-alike division slash, so the message's words are not
// read as a file's path and cut to its last part (uiText).
func typedText(s string) string {
	return strings.NewReplacer("/", "∕", `\`, "∖").Replace(s)
}

// shaHex is data's SHA-256 in hex, as freshness compares files.
func shaHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// maxModelEdits bounds the remembered valuations-only edits of model files.
const maxModelEdits = 256

// recordModelEdit remembers that the model file's text after (its hash)
// differs from before only in its valuations: list, so a projection run on
// before is still up to date (sameModel). Kept in the preferences, so it
// holds across restarts; the map is replaced, never changed in place.
func (s *Server) recordModelEdit(before, after []byte) {
	if bytes.Equal(withoutValuations(before), withoutValuations(after)) {
		s.editsMu.Lock()
		next := map[string]string{}
		for k, v := range s.prefs.ModelEdits {
			if len(next) < maxModelEdits-1 {
				next[k] = v
			}
		}
		next[shaHex(after)] = shaHex(before)
		s.prefs.ModelEdits = next
		s.savePrefs()
		s.editsMu.Unlock()
	}
}

// sameModel reports whether the model file now at path (its hash sha)
// reads, for a projection, as the file a run hashed was: the same text but
// for its valuations: list, through the edits this app made (recordModelEdit)
// or with the list taken out.
func (s *Server) sameModel(files Files, path, sha, was string) bool {
	model := s.modelPath()
	if model == "" || filepath.Clean(path) != filepath.Clean(model) {
		return false
	}
	s.editsMu.Lock()
	edits := s.prefs.ModelEdits
	s.editsMu.Unlock()
	for at, n := sha, 0; n < maxModelEdits; n++ {
		prev, ok := edits[at]
		if !ok {
			break
		}
		if prev == was {
			return true
		}
		at = prev
	}
	raw, err := files.Read(path)
	return err == nil && shaHex(withoutValuations(raw)) == was
}

// changesWords says a close's input changes in the user's words (VP3a):
// the valuation's own inputs that changed (in its file, its per-close
// values and its SBA asset rules) by their labels on its pages; a file the
// user gave named, relative to the model ("inforce/term.csv changed", as
// a projection's freshness says it); a file the program writes for the
// valuation whose change names no input of its (the files of the
// valuations before it) "its inputs changed", never named.
func (s *Server) changesWords(vc *valuationCtx, date string, changes []period.Change) string {
	var changed, removed []string
	add := func(list *[]string, xs ...string) {
		for _, x := range xs {
			if !slices.Contains(changed, x) && !slices.Contains(removed, x) {
				*list = append(*list, x)
			}
		}
	}
	model := s.modelPath()
	rules := valuationRulesFile(vc)
	market, _ := vc.setup.Market(date)
	curveFiles := false // the close's curves file, the user's or the pages'
	for _, c := range changes {
		own := filepath.Clean(c.File) == filepath.Clean(vc.setup.File)
		isRules := rules != "" && filepath.Clean(c.File) == filepath.Clean(rules)
		if isRules && c.Now == "" {
			add(&removed, rulesFileWords)
			continue
		}
		if c.Role == period.RoleSetup || isRules {
			var named []string
			if own || isRules {
				old, _ := storedText(model, c.Was)
				now, _ := s.files().Read(c.File)
				named = changedInputs(vc, isRules, old, now, date)
			}
			if len(named) == 0 {
				named = []string{"Its inputs"}
			}
			add(&changed, named...)
			continue
		}
		// The curves the pages wrote (VP2d): a curve's table by its
		// curve's label, the close's curves file "Curves".
		if item, ok := statusCurveItem(vc, c.File); ok {
			curveFiles = curveFiles || item == curvesItem
			if c.Now == "" {
				add(&removed, item)
			} else {
				add(&changed, item)
			}
			continue
		}
		// A file outside the model's folder (a shared table) by its name.
		file := filepath.Base(c.File)
		if rel, err := filepath.Rel(filepath.Dir(model), c.File); err == nil && !strings.HasPrefix(rel, "..") {
			file = filepath.ToSlash(rel)
		}
		isMarket := c.Role == period.RoleInput+reporting.MarketKey || market != "" && filepath.Clean(c.File) == filepath.Clean(market)
		if isMarket {
			curveFiles = true
			file = "\x00" + file // marked: the close's curves file
		}
		if c.Now == "" {
			add(&removed, file)
			continue
		}
		add(&changed, file)
	}
	// A curve named by its label: the curves file it is in is the same
	// change, said once (QA 3, 8g).
	curveLabels := map[string]bool{curvesItem: true}
	for _, h := range valuationHomesFor(vc.regime) {
		if h.Table == tableCurve {
			curveLabels[h.Label] = true
		}
	}
	named := slices.ContainsFunc(changed, func(x string) bool { return curveLabels[x] && x != curvesItem })
	clean := func(list []string) []string {
		var out []string
		for _, x := range list {
			if strings.HasPrefix(x, "\x00") || x == curvesItem && named {
				if named || !curveFiles {
					continue
				}
				x = strings.TrimPrefix(x, "\x00")
			}
			out = append(out, x)
		}
		return out
	}
	changed, removed = clean(changed), clean(removed)
	// "Its inputs" says only that something of the valuation's own changed:
	// beside another change it says nothing more (QA 3, 8b).
	if len(changed)+len(removed) > 1 {
		changed = slices.DeleteFunc(changed, func(x string) bool { return x == "Its inputs" })
	}
	var parts []string
	if w := changedWords(changed); w != "" {
		parts = append(parts, w)
	}
	if w := removedWords(removed); w != "" {
		parts = append(parts, labelInSentence(w, false))
	}
	return labelInSentence(strings.Join(parts, "; "), false)
}

// storedText is a close's snapshot of a file (hash h) from the model's store.
func storedText(model string, h store.Hash) ([]byte, bool) {
	st, err := store.Open(reporting.DefaultStore(model))
	if err != nil {
		return nil, false
	}
	r, err := st.Open(h)
	if err != nil {
		return nil, false
	}
	defer r.Close()
	old, err := io.ReadAll(r)
	return old, err == nil
}

// closeModelSame reports whether a close's snapshot of the model file
// (hash was) and the file now differ only in the valuations: list, with
// the close's own valuation listed in both (as was, the name the close
// records, and now, its name today: a Rename is no change): not a change
// for the close.
func (s *Server) closeModelSame(model, was, now string, h store.Hash) bool {
	old, ok := storedText(model, h)
	if !ok {
		return false
	}
	cur, err := s.files().Read(model)
	if err != nil {
		return false
	}
	return bytes.Equal(withoutValuations(old), withoutValuations(cur)) && valuationEntry(old, was) != "" && valuationEntry(cur, now) != ""
}

// setupMoved reports whether a change to a valuation file a close read
// (its own or an earlier valuation's) is that file moved by a Rename: the
// file now at one of the model's valuations' paths reads as the snapshot
// did but for the closes folder a Rename writes (closes:), which names the
// folder the close is in either way.
func (s *Server) setupMoved(model string, c period.Change) bool {
	old, ok := storedText(model, c.Was)
	if !ok {
		return false
	}
	st, err := projection.LoadSettings(model)
	if err != nil {
		return false
	}
	for _, v := range st.Reporting {
		if cur, err := s.files().Read(v.File); err == nil && bytes.Equal(withoutCloses(old), withoutCloses(cur)) {
			return true
		}
	}
	return false
}

// withoutCloses is a valuation file's text with its top-level closes: line
// taken out.
func withoutCloses(raw []byte) []byte {
	var out []string
	for _, l := range strings.SplitAfter(string(raw), "\n") {
		if !strings.HasPrefix(l, "closes:") {
			out = append(out, l)
		}
	}
	return []byte(strings.Join(out, ""))
}

// takenName reports whether name is one of list's names, in any case.
func takenName(list []modelValuation, name string) bool {
	return slices.ContainsFunc(list, func(v modelValuation) bool { return strings.EqualFold(v.Name, name) })
}

// checkValuationName is a new valuation name's problem in words (the
// model.js NAME rule and nameProblem's), nil when it may be used.
func checkValuationName(list []modelValuation, name string) error {
	switch {
	case !projectionName.MatchString(name):
		return fmt.Errorf("a valuation's name uses letters, digits, _ and - only")
	case takenName(list, name):
		return fmt.Errorf("%q is already used", name)
	}
	return nil
}

// freeValuationStem is the first of name, name_2, … whose file
// (valuations/<stem>.yaml) and folder (valuations/<stem>/) do not exist.
func (s *Server) freeValuationStem(st *projection.Settings, dir, name string) string {
	// The closes folders the model's valuations name: a new one never
	// shares one, even before its first close is made.
	used := map[string]bool{}
	for _, v := range st.Reporting {
		if o, err := reporting.LoadSetup(v.File, v.Name); err == nil {
			used[filepath.Clean(o.Periods)] = true
		}
	}
	for n := 1; ; n++ {
		stem := name
		if n > 1 {
			stem = name + "_" + strconv.Itoa(n)
		}
		file := filepath.Join(dir, stem+".yaml")
		if !s.files().Exists(file) && !s.files().Exists(filepath.Join(dir, stem)) && !used[filepath.Clean(reporting.DefaultCloses(file, stem))] {
			return stem
		}
	}
}

// createValuation writes the valuation's file, adds it to the model's
// valuations: list and makes its first close for date. Nothing is
// required: a blank name takes the basis's label, a blank basis the first
// offered, no entity every entity (the engine's blank), a blank date the
// model's own valuation date.
func (s *Server) createValuation(model string, req valuationsReq) (any, error) {
	raw, list, err := s.modelValuations(model)
	if err != nil {
		return nil, err
	}
	st, err := projection.LoadSettings(model)
	if err != nil {
		return nil, err
	}
	bases := s.builtinBases()
	basis := strings.TrimSpace(req.Basis)
	var chosen *namedPlan
	for i := range bases {
		if bases[i].name == basis || basis == "" && i == 0 {
			chosen = &bases[i]
			break
		}
	}
	if chosen == nil {
		return nil, fmt.Errorf("%s is not a basis this program has", basis)
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		base := strings.Trim(nonName.ReplaceAllString(chosen.plan.Label, "_"), "_")
		if base == "" {
			base = chosen.name
		}
		name = base
		for n := 2; takenName(list, name); n++ {
			name = base + "_" + strconv.Itoa(n)
		}
	}
	if err := checkValuationName(list, name); err != nil {
		return nil, err
	}
	date := strings.TrimSpace(req.Date)
	if date == "" {
		date = st.ValuationDate.Format(time.DateOnly)
	}
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return nil, fmt.Errorf("the first valuation date, typed as “%s”, is not a date written year-month-day, such as 2026-09-30", typedText(date))
	}
	if err := yamlx.MonthEnd("first valuation date", d); err != nil {
		return nil, fmt.Errorf("the first valuation date %s is not a month end", date)
	}
	entities := []string{}
	if !impliedEntity(&st) {
		known := entityLabels(&st)
		for _, e := range req.Entities {
			if _, ok := known[e]; !ok {
				return nil, fmt.Errorf("this model has no legal entity %s", e)
			}
			if !slices.Contains(entities, e) {
				entities = append(entities, e)
			}
		}
	}
	dir := filepath.Join(filepath.Dir(model), valuationsFolder)
	stem := s.freeValuationStem(&st, dir, name)
	file := filepath.Join(dir, stem+".yaml")
	text := "format_version: 1\nbasis: " + chosen.name + "\n"
	if len(entities) > 0 {
		text += "entities: [" + strings.Join(entities, ", ") + "]\n"
	}
	if stem != name {
		text += "closes: " + stem + "/closes\n"
	}
	text += s.runChoicesText(dir)
	next, err := valuationsText(raw, append(slices.Clone(list), modelValuation{Name: name, File: valuationsFolder + "/" + stem + ".yaml"}))
	if err != nil {
		return nil, err
	}
	if err := s.writeValuationFiles(model, raw, []yamlx.FileChange{{Path: file, Data: []byte(text)}, {Path: model, Data: next}}); err != nil {
		return nil, err
	}
	out := map[string]any{"name": name, "href": "#/valuation/" + name + "/covered"}
	if err := s.firstClose(model, name, date); err != nil {
		out["note"] = "The first close could not be made: " + uiErr(err)
	}
	return out, nil
}

// runChoicesText are a new valuation file's run choices (its reserves,
// nonforfeiture and financial statements, the close's runner defaults):
// those the model's open projection runs with, each relative to the
// valuation's folder dir, so its closes run as the projection does (open
// question 12, its first option). A choice the run file leaves blank or
// none is left out (none).
func (s *Server) runChoicesText(dir string) string {
	run := s.prefs.RunFile
	if run == "" {
		return ""
	}
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		return ""
	}
	out := ""
	for _, c := range [][2]string{{"reserves", rf.Reserves}, {"nonforfeiture", rf.Nonforfeiture}, {"financials", rf.Financials}} {
		v := strings.TrimSpace(c[1])
		if v == "" || v == "none" {
			continue
		}
		abs, err := filepath.Abs(resolve(filepath.Dir(run), v))
		if err != nil {
			continue
		}
		out += c[0] + ": " + filepath.ToSlash(relTo(dir, abs)) + "\n"
	}
	return out
}

// writeValuationFiles writes changes together and checks the model still
// loads; a model that no longer loads is put back as it was (raw) and the
// files the change added removed.
func (s *Server) writeValuationFiles(model string, raw []byte, changes []yamlx.FileChange) error {
	var added []string
	for _, c := range changes {
		if !s.files().Exists(c.Path) {
			added = append(added, c.Path)
		}
	}
	if err := yamlx.WriteFileSet(s.files(), changes); err != nil {
		return err
	}
	if _, err := projection.LoadSettings(model); err != nil {
		_ = s.files().Write(model, raw)
		for _, p := range added {
			_ = s.files().Remove(p)
		}
		return err
	}
	for _, c := range changes {
		if c.Path == model {
			s.recordModelEdit(raw, c.Data)
		}
	}
	return nil
}

// firstClose makes the valuation's first close for date (period.New, no
// prior).
func (s *Server) firstClose(model, name, date string) error {
	st, err := projection.LoadSettings(model)
	if err != nil {
		return err
	}
	setup, err := period.LoadValuation(st, name)
	if err != nil {
		return err
	}
	f, err := period.Open(setup, model, session.Options(s.version, nil, nil))
	if err != nil {
		return err
	}
	_, err = f.New(period.Model{Projection: model}, date, "none")
	return err
}

// renameValuation renames a valuation in the model's list. Its file
// follows where its name is the valuation's (valuations/<name>.yaml
// becomes <to>.yaml when no file has that name); a closes folder its file
// left to the name's default (<name>/closes beside it) is then written
// into the file, so its closes stay where they are.
func (s *Server) renameValuation(model string, req valuationsReq) (any, error) {
	raw, list, err := s.modelValuations(model)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(v modelValuation) bool { return v.Name == req.Name })
	if i < 0 {
		return nil, notFound(fmt.Errorf("this model lists no valuation %s", req.Name))
	}
	to := strings.TrimSpace(req.To)
	if to == req.Name {
		return map[string]any{"name": to}, nil
	}
	others := slices.Delete(slices.Clone(list), i, i+1)
	if err := checkValuationName(others, to); err != nil {
		return nil, err
	}
	next := slices.Clone(list)
	next[i].Name = to
	modelDir := filepath.Dir(model)
	file := yamlx.Resolve(modelDir, list[i].File)
	var changes []yamlx.FileChange
	oldFile := ""
	body, err := s.files().Read(file)
	if err != nil {
		return nil, namingFile(file, err)
	}
	setup, err := reporting.LoadSetup(file, req.Name)
	if err != nil {
		return nil, namingFile(file, err)
	}
	// The file follows the name when it is named after the valuation and no
	// file has the new name; else it stays where it is.
	final, patched := file, false
	if strings.TrimSuffix(filepath.Base(file), filepath.Ext(file)) == req.Name {
		if moved := filepath.Join(filepath.Dir(file), to+filepath.Ext(file)); !s.files().Exists(moved) {
			final, oldFile = moved, file
			rel, err := filepath.Rel(modelDir, moved)
			if err != nil {
				rel = moved
			}
			next[i].File = filepath.ToSlash(rel)
		}
	}
	// A closes folder the file leaves to the name's default would follow
	// the new name, onto a folder that may be another valuation's: the file
	// names its own, so it keeps its closes and never takes another's.
	if setup.Periods == reporting.DefaultCloses(file, req.Name) && reporting.DefaultCloses(final, to) != setup.Periods {
		rel, err := filepath.Rel(filepath.Dir(final), setup.Periods)
		if err != nil {
			rel = setup.Periods
		}
		patched = true
		if body, err = patchSetupText(body, map[string]any{"closes": filepath.ToSlash(rel)}); err != nil {
			return nil, err
		}
	}
	if final != file || patched {
		changes = append(changes, yamlx.FileChange{Path: final, Data: body})
	}
	text, err := valuationsText(raw, next)
	if err != nil {
		return nil, err
	}
	changes = append(changes, yamlx.FileChange{Path: model, Data: text})
	if err := s.writeValuationFiles(model, raw, changes); err != nil {
		return nil, err
	}
	if oldFile != "" {
		if err := s.files().Remove(oldFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return map[string]any{"name": to}, nil
}

// removeValuation takes a valuation off the model's list; its files and
// results stay where they are.
func (s *Server) removeValuation(model string, req valuationsReq) (any, error) {
	raw, list, err := s.modelValuations(model)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(v modelValuation) bool { return v.Name == req.Name })
	if i < 0 {
		return nil, notFound(fmt.Errorf("this model lists no valuation %s", req.Name))
	}
	text, err := valuationsText(raw, slices.Delete(slices.Clone(list), i, i+1))
	if err != nil {
		return nil, err
	}
	if err := s.writeValuationFiles(model, raw, []yamlx.FileChange{{Path: model, Data: text}}); err != nil {
		return nil, err
	}
	return map[string]any{"name": req.Name}, nil
}
