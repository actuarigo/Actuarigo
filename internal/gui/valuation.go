package gui

// A valuation's page (VP1): GET /api/valuation?name=… reads its sections,
// groups and rows from the placement table (valuationhomes.go) with their
// current values and blank meanings, the current close's date and the
// basis's note; POST /api/valuation?name=… saves the changed inputs into
// the files P2 names (the valuation's file, its SBA asset rules file, the
// current close's entry) through the existing document patcher, holding
// the job slot as every reporting write does (holdJob). Everything acts on
// the valuation named, never the model's first (valuationSetup).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func (s *Server) valuationRoutes() {
	s.mux.HandleFunc("GET /api/valuation", s.valuationHandle(s.getValuation))
	s.mux.HandleFunc("POST /api/valuation", s.valuationHandle(s.saveValuation))
	s.mux.HandleFunc("POST /api/valuation/close", s.valuationHandle(s.newValuationClose))
	s.mux.HandleFunc("POST /api/valuation/copy", s.valuationHandle(s.copyValuation))
	s.mux.HandleFunc("POST /api/valuation/scenario-file", s.valuationHandle(s.valuationScenarioFile))
	s.mux.HandleFunc("POST /api/valuation/curve-check", s.valuationHandle(s.valuationCurveCheck))
	s.mux.HandleFunc("POST /api/valuation/file", s.valuationHandle(s.valuationFile))
	s.mux.HandleFunc("POST /api/valuation/save-file", s.valuationHandle(s.valuationSaveFile))
	s.mux.HandleFunc("POST /api/valuation/run", handle(s.runValuationRoute))
}

// valuationCtx is the valuation a request names, loaded.
// zeroDate is the date of a model with no valuation date of its own as
// it is formatted (period.PageCloseDate before any close): never shown.
var zeroDate = time.Time{}.Format(time.DateOnly)

// shownDate is a date as a page says it: "" for the zero date.
func shownDate(d string) string {
	if d == zeroDate {
		return ""
	}
	return d
}

type valuationCtx struct {
	name    string
	set     projection.Settings
	setup   reporting.Setup // with the entities held elsewhere (compile.WithHeld)
	plan    *plan.Plan      // nil for a valuation with no basis
	regime  string
	date    string // the current close's date (period.PageCloseDate)
	words   *reportingWords
	members compile.ScopeMembers
	// membersKnown: members was read (the valuation compiles its scope).
	membersKnown bool
	// lineEntities are the legal entities whose products the page lists
	// per product: the scope's entities with no product switched out of
	// it, so a product switched out stays listed to be switched back in.
	lineEntities []string
	// chosen is the close the request chose on Results (?close=, CL1a),
	// "" for the current close.
	chosen string
	// view is what the request chose for Results to show within the
	// close (IP2a: a roll-forward's entity, block, cohort or treaty).
	view url.Values
	// reads are the closes' results this request has read: each part of
	// the page that reads a close (its status, its headline, Results)
	// reads it once.
	reads *period.ReadCache
	// repairs are what this page puts right in the file, read as it shows
	// it (reporting.ReadSetup); the run refuses the file.
	repairs []reporting.Repair
	// sharedIn are the earlier valuations whose entities this one reads and
	// whose files are to be put right: this one does not run until they
	// are, on their own pages.
	sharedIn []string
}

// valuationHandle answers a route on the valuation ?name= names: a model
// with no valuation, or no valuation of that name, is not found; engine
// messages are said in the basis's labels (reporting_words.go).
func (s *Server) valuationHandle(fn func(*http.Request, *valuationCtx) (any, error)) http.HandlerFunc {
	return handle(func(r *http.Request) (any, error) {
		if !s.reportingOn() {
			return nil, notFound(period.ErrNoReporting)
		}
		name := r.URL.Query().Get("name")
		if name == "" {
			return nil, notFound(fmt.Errorf("name the valuation"))
		}
		vc, err := s.valuationContext(name)
		if err != nil {
			// A file that cannot be found or read (the model's own, the
			// valuation's): only the file, by what it is or its path
			// relative to the model, as Home and the run say it (VP3a).
			var nf httpError
			if !(errors.As(err, &nf) && nf.code == http.StatusNotFound) {
				if text, file := valuationRunError(s.modelPath(), nil, s.programFiles(name, nil), err); file {
					return nil, errors.New(text)
				}
			}
			return nil, err
		}
		v, err := fn(r, vc)
		if err != nil {
			return nil, vc.words.plainError(err)
		}
		return v, nil
	})
}

func (s *Server) valuationContext(name string) (*valuationCtx, error) {
	st, err := valuationModelSettings(s.modelPath())
	if err != nil {
		return nil, err
	}
	if !st.ReportingOn() {
		return nil, notFound(period.ErrNoReporting)
	}
	v, err := period.ValuationOf(st, name)
	if err != nil {
		return nil, notFound(err)
	}
	setup, repairs, err := reporting.ReadSetupOrTemplate(v.File, v.Name)
	if err != nil {
		return nil, namingFile(v.File, err)
	}
	setup, sharedIn, err := compile.WithHeldForPage(st, setup)
	if err != nil {
		return nil, namingFile(v.File, err)
	}
	vc := &valuationCtx{name: name, set: st, setup: setup, regime: setup.Regime, date: period.PageCloseDate(setup), reads: period.NewReadCache(), repairs: repairs, sharedIn: sharedIn}
	if setup.Basis() != "" {
		ps, err := s.reportingPlans(setup)
		if err != nil {
			return nil, err // the engine names the basis's file
		}
		if len(ps) > 0 {
			vc.plan = ps[0]
			vc.regime = ps[0].Regime
			vc.words = newReportingWords(ps)
			vc.words.setModel(&st)
			if m, err := compile.EffectiveScope(setup, ps[0], st.Structure); err == nil {
				vc.members, vc.membersKnown = m, true
				vc.lineEntities = m.Entities
				if all, err := compile.EffectiveScope(withEveryLineInScope(setup), ps[0], st.Structure); err == nil {
					vc.lineEntities = all.Entities
				}
			}
		}
	}
	return vc, nil
}

// withEveryLineInScope is setup with no product switched out of the
// basis's scope (IFRS 17's in_scope: false), for the products the page
// lists; the run reads setup itself.
func withEveryLineInScope(setup reporting.Setup) reporting.Setup {
	if len(setup.IFRS17.OutOfScope()) == 0 {
		return setup
	}
	lines := make(map[string]reporting.IFRS17Line, len(setup.IFRS17.Lines))
	for n, l := range setup.IFRS17.Lines {
		l.OutOfScope = false
		lines[n] = l
	}
	setup.IFRS17.Lines = lines
	return setup
}

// valuationMember is one block or entity of a per-member row: its own
// value, and what its blank means (the row's default where one is given).
type valuationMember struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Value any    `json:"value"`
	Blank string `json:"blank"`
	// Covered, Small: the entities' row (a tick, and "In <valuation>" for
	// an entity another valuation on the basis values, P5); on a block's
	// row of a table drawn with Fungibility, "Standalone" or "Pooled".
	Covered bool   `json:"covered,omitempty"`
	Small   string `json:"small,omitempty"`
	// Blocks are an entity's blocks, read only (the entities' row); Count
	// the products of an entity whose blocks are not declared.
	Blocks []valuationBlock `json:"blocks,omitempty"`
	Count  string           `json:"count,omitempty"`
	// Default is the value a blank member runs as where the file gives
	// every member one (its {default:}): the choice shown as the
	// unselected default.
	Default any `json:"default,omitempty"`
	// (IP2d) Fixed: the words a member table's cell shows, read only, in
	// place of its control.
	Fixed string `json:"fixed,omitempty"`
	// Renamed: a named group shown under a name of its own, another having
	// its name in the file (valuationCtx.repairs): the page offers to name it.
	Renamed bool `json:"renamed,omitempty"`
}

// valuationBlock is a block under its entity on Covered business: its
// name, "Standalone" or "Pooled", its products and where it is set.
type valuationBlock struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Products string `json:"products"`
	Href     string `json:"href"`
}

// valuationRow is one row of a group: its input ("<in>:<key>"), words,
// kind and current value.
type valuationRow struct {
	Input    string            `json:"input"`
	Label    string            `json:"label"`
	Small    string            `json:"small,omitempty"`
	Unit     string            `json:"unit,omitempty"`
	Kind     string            `json:"kind"`
	Per      string            `json:"per,omitempty"`
	PerClose bool              `json:"per_close,omitempty"`
	Blank    string            `json:"blank,omitempty"`
	Options  []choiceItem      `json:"options,omitempty"`
	ReadOnly bool              `json:"read_only,omitempty"`
	Value    any               `json:"value"`
	Members  []valuationMember `json:"members,omitempty"`
	// Column is a member table's value column heading.
	Column string `json:"column,omitempty"`
	// BlankValue is the value a blank runs as where it is one (the cost
	// method's tables): what the control shows while blank.
	BlankValue any `json:"blank_value,omitempty"`
	// Joined: one table with the group's other joined rows, a column each.
	Joined bool `json:"joined,omitempty"`
	// Action is the dialog the row opens beside its value ("new_close"),
	// ActionLabel its link's words.
	Action      string `json:"action,omitempty"`
	ActionLabel string `json:"action_label,omitempty"`
	// Sub is the subpage a row of kind "sub" opens; Value its count.
	Sub string `json:"sub,omitempty"`
	// Foot is a quiet line beneath the row's table, FootLink the words of
	// its link and FootHref where it leads.
	Foot     string `json:"foot,omitempty"`
	FootLink string `json:"foot_link,omitempty"`
	FootHref string `json:"foot_href,omitempty"`
	// CarriedFrom is the date of the earlier close's entry a per-close
	// value is carried from, "" when it is the current close's own (or
	// blank). Served, not shown: VP2d words it.
	CarriedFrom string `json:"carried_from,omitempty"`
	// Note is a line of the basis's text beneath the row (a subpage's row
	// too: valuationSub.Note).
	Note string `json:"note,omitempty"`
	// Notes: the line beneath by the row's own value (valuationHome's).
	Notes map[string]string `json:"notes,omitempty"`
	// ShowWhen and Needs: valuationHome's.
	ShowWhen *valuationWhen  `json:"show_when,omitempty"`
	Needs    []valuationNeed `json:"needs,omitempty"`
	// TableShape is a table row's declared shape (the standard table
	// field's def.table_shape); Links a choice's pages by value (a
	// strategy's).
	TableShape string            `json:"table_shape,omitempty"`
	Links      map[string]string `json:"links,omitempty"`
	// Empty is what a member table with no line says.
	Empty string `json:"empty,omitempty"`
	// VP2d: ValueName the value as the row shows it (a table's #name, a
	// scenario file's name); Error a file the row reads that cannot be read,
	// in the server's words (the page's one red line); Href the section a
	// read-only pointer leads to.
	ValueName string `json:"value_name,omitempty"`
	Error     string `json:"error,omitempty"`
	Href      string `json:"href,omitempty"`
	// Inline: a curve the curves file gives by its rates (Value its place
	// there, read as a table: inlineCurveRef).
	Inline bool `json:"inline,omitempty"`
	// SourceWords: what a table page says of such a curve, or of a table
	// it saves as a new one (CopyOnSave: a table outside the current
	// close's own folder, so another close's table never changes).
	SourceWords string `json:"source_words,omitempty"`
	CopyOnSave  bool   `json:"copy_on_save,omitempty"`
	// UP1a. Plain: drawn as a plain read-only row saying Words, its saved
	// value in the server's words (its blank's meaning when blank), until
	// a page spec draws its kind (valuationHome.Plain). Member: the legal
	// entity a row of a group drawn per entity is for (GroupPer). Parts: a
	// line's cells, each a key under the row's and its heading.
	// (IP2c) Refresh: a row the page reads again after a run though it is
	// edited, its value partly the close's (a count), its edits held apart.
	Refresh bool         `json:"refresh,omitempty"`
	Plain   bool         `json:"plain,omitempty"`
	Words   string       `json:"words,omitempty"`
	Member  string       `json:"member,omitempty"`
	Parts   []choiceItem `json:"parts,omitempty"`
	// InPage: a table the page draws and edits within itself and saves
	// with its other inputs, as a curve's (a table of the close); NewTable
	// the file a new table of it is written to (beside the page's own
	// new_tables, by the row's key).
	InPage   bool   `json:"in_page,omitempty"`
	NewTable string `json:"new_table,omitempty"`
	// (IP2d) Cell, CellWhen: valuationHome's; MemberHead a member table's
	// members' heading ("Product").
	Cell       string         `json:"cell,omitempty"`
	CellWhen   *valuationWhen `json:"cell_when,omitempty"`
	MemberHead string         `json:"member_head,omitempty"`
}

// vkSub is a section's row opening one of its subpages.
const vkSub = "sub"

type valuationGroup struct {
	Heading string         `json:"heading"`
	Rows    []valuationRow `json:"rows"`
	// ReadOnly: the group's values are a signed close's own, shown not
	// edited (CL1a, P6).
	ReadOnly bool `json:"read_only,omitempty"`
}

type valuationPageSection struct {
	ID     string             `json:"id"`
	Title  string             `json:"title"`
	Groups []valuationGroup   `json:"groups"`
	Subs   []valuationPageSub `json:"subs,omitempty"`
	// (IP2d) Note is the section's quiet line, a line of the page's one
	// note while it is shown (valuationSectionNotes).
	Note string `json:"note,omitempty"`
	// Subtitle is the line under the section's title (valuationSubtitles).
	Subtitle string `json:"subtitle,omitempty"`
	// Rule: the rail's divider is drawn above this section (the first
	// section of inputs, under Results and the Analysis of change).
	Rule bool `json:"rule,omitempty"`
	// Under is the section this one is indented under in the rail and
	// follows in the crumb (IP2b: Cohorts and Disclosures under Results).
	Under string `json:"under,omitempty"`
}

// valuationPageSub is a subpage: its groups, the line beneath them, and
// the sentence it shows instead when it lists no member.
type valuationPageSub struct {
	Subtitle string           `json:"subtitle,omitempty"`
	ID       string           `json:"id"`
	Title    string           `json:"title"`
	Groups   []valuationGroup `json:"groups"`
	Foot     string           `json:"foot,omitempty"`
	Empty    string           `json:"empty,omitempty"`
}

// valuationPage is GET /api/valuation's answer.
type valuationPage struct {
	Name     string                 `json:"name"`
	Label    string                 `json:"label"`
	Subtitle string                 `json:"subtitle"`
	Date     string                 `json:"date"`
	Note     string                 `json:"note,omitempty"`
	HasRun   bool                   `json:"has_run"`
	First    string                 `json:"first"`
	Dir      string                 `json:"dir"`
	Sections []valuationPageSection `json:"sections"`
	// NewClose is the New close… dialog's words and its pre-filled date
	// (valuation_close.go).
	NewClose *valuationNewClose `json:"new_close,omitempty"`
	// RulesFile is the valuation's SBA asset rules file ("" while it has
	// none): never shown, the document a table page opens. File is the
	// valuation's own file, never shown: the document a table page of a
	// key of its own block opens (UP2b).
	RulesFile string `json:"rules_file,omitempty"`
	File      string `json:"file"`
	// CopyFrom are the model's other valuations on the same basis (D23).
	CopyFrom []choiceItem `json:"copy_from"`
	CopyNote string       `json:"copy_note,omitempty"`
	// BaseRulesFile is the basis's own rules (the shipped cost tables'
	// document, opened read only from a Default row); Words the page's
	// own words (valuationPageWords).
	BaseRulesFile string            `json:"base_rules_file,omitempty"`
	Words         map[string]string `json:"words"`
	// VP2d: the folder the current close's curve tables are picked in and
	// written to, and each curve's new table's file there.
	CurvesDir string            `json:"curves_dir,omitempty"`
	NewTables map[string]string `json:"new_tables,omitempty"`
	// Refused are the changes a save did not write, each in plain words;
	// Said what a saved change came to, by input: the row's one line (a
	// curve's blank not kept, VP2d).
	Refused []valuationRefusal `json:"refused,omitempty"`
	Said    map[string]string  `json:"said,omitempty"`
	// Status is the valuation's run status, as Home's row says it (VP3a:
	// the Results subtitle, valuationStatus): State not_run, running,
	// up_to_date or out_of_date, Status its words, Why the hover text.
	Status valuationRunStatus `json:"status"`
	// Results is the chosen close's Results (VP3b, valuation_results.go):
	// nil for a basis with none.
	Results *valuationResults `json:"results,omitempty"`
	// Closes are the strip of the valuation's closes on Results, the foot
	// for the close chosen and its dialogs (CL1a, valuation_closes.go);
	// nil with no close. SignedNote is the line at the head of each input
	// section while the current close is signed off.
	Closes     *valuationCloses `json:"closes,omitempty"`
	SignedNote string           `json:"signed_note,omitempty"`
	// SharedNote is the one line on a file the page puts right
	// (repairNote).
	SharedNote string `json:"shared_note,omitempty"`
	// SharedIn is that line on a valuation reading the entities of one with
	// such a file, and the way to that one's page (sharedInNote).
	SharedIn *noteLink `json:"shared_in,omitempty"`
	// Change is the chosen close's Analysis of change (CL1b,
	// valuation_change.go): nil for a basis with none.
	Change *valuationChange `json:"change,omitempty"`
	// Pages are the chosen close's pages under Results, by section
	// (IP2b, valuation_cohorts.go): nil for a basis with none.
	Pages map[string]any `json:"pages,omitempty"`
}

// valuationRunStatus is a valuation's run status in words.
type valuationRunStatus struct {
	State  string `json:"state"`
	Status string `json:"status"`
	Why    string `json:"why,omitempty"`
}

func (s *Server) getValuation(r *http.Request, vc *valuationCtx) (any, error) {
	vc.chosen = r.URL.Query().Get("close")
	vc.view = r.URL.Query()
	return s.valuationPageOf(vc)
}

func (s *Server) valuationPageOf(vc *valuationCtx) (*valuationPage, error) {
	basisLabel := "No basis"
	note := ""
	if vc.plan != nil {
		basisLabel = vc.plan.Label
		if on, text := reportingNotice(vc.plan); on {
			note = sentenceStart(text)
		}
	}
	out := &valuationPage{Name: vc.name, Label: valuationLabel(vc.name, vc.regime), Date: shownDate(vc.date), Note: note,
		Subtitle: basisLabel + " valuation", Dir: filepath.Dir(vc.setup.File), File: vc.setup.File, SharedNote: vc.repairNote(true), SharedIn: vc.sharedInNote()}
	if d := shownDate(vc.date); d != "" {
		out.Subtitle += " · close " + d
	}
	idx, scanErr := period.Scan(vc.setup.Periods)
	if scanErr == nil {
		for _, e := range idx.Periods {
			out.HasRun = out.HasRun || e.State != period.StateDraft
		}
	}
	out.First = vsecCovered
	if out.HasRun {
		out.First = vsecResults
	}
	rules, rulesDir, err := s.valuationRules(vc)
	if err != nil {
		return nil, err
	}
	if rulesDir != "" {
		out.Dir = rulesDir
	}
	if f := valuationRulesFile(vc); f != "" && rules != nil {
		out.RulesFile = f
	}
	out.Words = valuationPageWords
	if files := s.baseRulesFiles(vc); len(files) > 0 {
		out.BaseRulesFile = files[0]
	}
	// (UP2d) Copy is the SBA asset rules' (D23): not offered on a basis
	// whose Assets and Reinvestment are not those rules.
	if out.CopyFrom = s.valuationsOnBasis(vc); !basisReadsRules(vc.regime) {
		out.CopyFrom = []choiceItem{}
	} else if len(out.CopyFrom) > 0 {
		out.CopyNote = textCopyNote
	}
	rows := s.valuationRows(vc, rules, s.baseRules(vc), out.Dir)
	rows = s.withSubRows(vc, rows, rules, out.Dir)
	s.curveTables(vc, out)
	place := func(groups []valuationGroup, r placedRow) []valuationGroup {
		heading := r.home.Group
		if d := shownDate(vc.date); d != "" && (r.home.PerClose || r.home.AtDate) {
			heading += " at " + d
		}
		i := slices.IndexFunc(groups, func(g valuationGroup) bool { return g.Heading == heading })
		if i < 0 {
			groups = append(groups, valuationGroup{Heading: heading})
			i = len(groups) - 1
		}
		groups[i].Rows = append(groups[i].Rows, r.row)
		return groups
	}
	for _, info := range valuationSectionInfo {
		sec := valuationPageSection{ID: info.ID, Title: info.Title, Groups: []valuationGroup{}}
		for _, sub := range valuationSubsFor(vc.regime) {
			if sub.Section == info.ID {
				sec.Subs = append(sec.Subs, valuationPageSub{ID: sub.ID, Title: sub.Title, Subtitle: sub.Subtitle, Groups: []valuationGroup{}, Foot: sub.Foot, Empty: sub.Empty})
			}
		}
		if sub, ok := valuationSubtitles[vc.regime][info.ID]; ok {
			sec.Subtitle = sub
			if strings.Contains(sub, "%s") {
				if d := shownDate(vc.date); d != "" {
					sec.Subtitle = fmt.Sprintf(sub, d)
				} else {
					// No date to say: the clause naming it goes.
					sec.Subtitle = strings.ReplaceAll(sub, ", %s", "")
				}
			}
		}
		for _, r := range rows {
			if r.home.Section != info.ID {
				continue
			}
			if r.home.Sub == "" {
				sec.Groups = place(sec.Groups, r)
				continue
			}
			if i := slices.IndexFunc(sec.Subs, func(s valuationPageSub) bool { return s.ID == r.home.Sub }); i >= 0 {
				sec.Subs[i].Groups = place(sec.Subs[i].Groups, r)
			}
		}
		sec.Under = closePageUnder(vc.regime, info.ID)
		if f := valuationSectionNotes[vc.regime+"/"+info.ID]; f != nil {
			sec.Note = f(s, vc)
		}
		if info.ID == vsecChange {
			if head, ok := valuationHeadlines[vc.regime]; !ok || head.block == "" || vc.plan == nil {
				continue
			}
		} else if info.ID == vsecCohorts || info.ID == vsecDisclosures {
			if sec.Under == "" {
				continue
			}
		} else if info.ID != vsecResults && len(sec.Groups) == 0 {
			continue
		}
		out.Sections = append(out.Sections, sec)
	}
	for i := range out.Sections {
		if id := out.Sections[i].ID; id != vsecResults && id != vsecChange && out.Sections[i].Under == "" {
			out.Sections[i].Rule = true
			break
		}
	}
	out.NewClose = newCloseOf(vc, rows)
	if v, err := period.ValuationOf(vc.set, vc.name); err == nil {
		row := s.homeValuationOf(&vc.set, v, s.runningValuation(), vc.reads)
		out.Status = valuationRunStatus{State: row.State, Status: row.Status, Why: row.Why}
		// Results' line under its title and its summary (VP3b), of the
		// close chosen in its strip (CL1a: the current close unless the
		// request chose another).
		// (IP2b) Every basis with pages under Results has Results.
		if _, ok := valuationResultsDecls[vc.regime]; ok {
			if scanErr != nil {
				return nil, scanErr
			}
			chosen, date, at := len(idx.Periods)-1, vc.date, row
			if len(idx.Periods) > 0 {
				chosen = chosenClose(idx, vc.chosen)
				if chosen < len(idx.Periods)-1 {
					e := idx.Periods[chosen]
					date, at = e.Date, homeValuation{State: valNotRun, Status: "Not run"}
					s.valuationStatus(&at, vc, e)
				}
				if out.Closes, err = s.valuationClosesOf(vc, idx, chosen); err != nil {
					return nil, err
				}
			}
			// (CL1d) The inputs that differ from the close before the
			// chosen one: whole on Results, by step on the Analysis of
			// change.
			inputs := s.closeInputsOf(vc, idx, chosen)
			if out.Closes != nil {
				out.Closes.Changed = inputs
			}
			change, changeLine, err := s.valuationChangeOf(vc, at, idx, chosen, inputs)
			if err != nil {
				return nil, err
			}
			out.Change = change
			for i := range out.Sections {
				switch out.Sections[i].ID {
				case vsecResults:
					out.Sections[i].Subtitle = resultsSubtitle(date, at)
				case vsecChange:
					out.Sections[i].Subtitle = changeLine
				}
			}
			res, err := s.valuationResultsOf(vc, at, idx, chosen)
			if err != nil {
				return nil, err
			}
			out.Results = res
			if out.Pages, err = s.closePagesOf(vc, at, idx, chosen); err != nil {
				return nil, err
			}
		}
	}
	s.signedInputs(vc, idx, out)
	return out, nil
}

// valuationSubRows are each subpage's row on its section's page: its
// label, small print and the count of the members its table lists.
func valuationSubRows(vc *valuationCtx, rows []placedRow) []placedRow {
	var out []placedRow
	for _, sub := range valuationSubsFor(vc.regime) {
		n := 0
		for _, r := range rows {
			if r.row.Input == sub.Counts {
				n = len(r.row.Members)
			}
		}
		h := valuationHome{Section: sub.Section, Group: sub.Group, Order: sub.Order, Label: sub.Label, Small: sub.Small, Kind: vkSub}
		out = append(out, placedRow{h, valuationRow{Input: "sub:" + sub.ID, Label: sub.Label, Small: sub.Small, Kind: vkSub, Sub: sub.ID, Value: countWords(n, sub.Unit, sub.Unit+"s")}})
	}
	return out
}

// withSubRows are rows with each subpage's row (valuationSubRows) among
// them: a subpage with no count says what it holds in words (subWords,
// VP2c) with its line beneath (valuationSub.Note); a subpage's row heads
// its group's rows on the section's page, else its group follows them.
func (s *Server) withSubRows(vc *valuationCtx, rows []placedRow, rules map[string]any, dir string) []placedRow {
	subs := valuationSubRows(vc, rows)
	base := s.baseRules(vc)
	for i, sr := range subs {
		for _, sub := range valuationSubsFor(vc.regime) {
			if "sub:"+sub.ID == sr.row.Input && sub.Counts == "" {
				subs[i].row.Value, subs[i].row.Note = s.subWords(vc, sub.ID, rules, base, dir), sub.Note
			}
		}
	}
	out := slices.Clone(rows)
	lead := map[string]bool{}
	for _, sub := range valuationSubsFor(vc.regime) {
		lead["sub:"+sub.ID] = sub.Lead
	}
	for _, sr := range subs {
		at := slices.IndexFunc(out, func(r placedRow) bool {
			return r.home.Section == sr.home.Section && r.home.Sub == "" && r.home.Group == sr.home.Group && r.home.Kind != vkSub
		})
		if lead[sr.row.Input] {
			// (A subpage whose row heads its section: before its first row.)
			at = slices.IndexFunc(out, func(r placedRow) bool { return r.home.Section == sr.home.Section && r.home.Sub == "" })
		}
		if at < 0 {
			out = append(out, sr)
			continue
		}
		out = slices.Insert(out, at, sr)
	}
	return out
}

// sentenceStart is a basis's note as a page's line: its first letter a
// capital.
func sentenceStart(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	return strings.ToUpper(text[:1]) + text[1:]
}

type placedRow struct {
	home valuationHome
	row  valuationRow
}

// valuationPageHomes resolves the placement table's templates for this
// valuation. Saving uses the same rows the page draws.
func (s *Server) valuationPageHomes(vc *valuationCtx) []valuationHome {
	var rows []valuationHome
	for _, h := range valuationHomesFor(vc.regime) {
		if h.Expand != nil {
			rows = append(rows, h.Expand(s, vc, h)...)
		} else {
			rows = append(rows, h)
		}
	}
	return rows
}

// valuationRows are the basis's rows with their values, in each group's
// order; dir is the rules file's folder (its table paths are relative to
// it).
func (s *Server) valuationRows(vc *valuationCtx, rules, base map[string]any, dir string) []placedRow {
	homes := s.valuationPageHomes(vc)
	// Each group where its first row is listed, its rows by Order.
	first := map[string]int{}
	group := func(h valuationHome) string { return h.Section + "\x00" + h.Sub + "\x00" + h.Group }
	for i, h := range homes {
		if _, ok := first[group(h)]; !ok {
			first[group(h)] = i
		}
	}
	sort.SliceStable(homes, func(i, j int) bool {
		gi, gj := first[group(homes[i])], first[group(homes[j])]
		if gi != gj {
			return gi < gj
		}
		return homes[i].Order < homes[j].Order
	})
	defaults := blockOf(rules, ruleDefaults)
	var out []placedRow
	plain := s.plainReader(vc)
	perEntity := map[string]bool{} // the sections whose groups per entity are placed
	drawn := map[string]bool{}     // the server's conditions, each read once
	for _, h := range homes {
		if h.In == vinFile && h.Key == "entities" && vc.regime == "" {
			continue // a valuation with no basis has no entity scope
		}
		// A row on the page only while the server's condition holds.
		if h.DrawnIf != "" {
			if _, read := drawn[h.DrawnIf]; !read {
				cond := valuationConditions[h.DrawnIf]
				drawn[h.DrawnIf] = cond != nil && cond(s, vc)
			}
			if !drawn[h.DrawnIf] {
				continue
			}
		}
		// (UP1a) A section's groups drawn per entity: at the first, each
		// covered entity's groups in turn, every row that entity's.
		if h.GroupPer != "" {
			if !perEntity[h.Section] {
				perEntity[h.Section] = true
				out = append(out, s.perEntityRows(vc, homes, h.Section, plain)...)
			}
			continue
		}
		// (UP1a) A plain row, a line of text, or a row of a place beside
		// the frame's own (valuationPlaces): read through its place.
		if _, placed := valuationPlaceOf(h); h.Plain || h.Kind == vkLine || placed {
			out = append(out, placedRow{h, plain.row(h, "")})
			continue
		}
		r := valuationRow{Input: h.In + ":" + h.Key, Label: h.Label, Small: h.Small, Unit: h.Unit, Kind: h.Kind, Per: h.Per, PerClose: h.PerClose,
			Blank: h.Blank, Options: h.Options, ReadOnly: h.ReadOnly, Joined: h.Joined, Action: h.Action,
			BlankValue: h.BlankValue, Note: h.Note, ShowWhen: h.ShowWhen, Needs: h.Needs, TableShape: h.Table, Column: h.Column, Notes: h.Notes}
		if h.Action == actionNewClose {
			r.ActionLabel = newCloseLink
		}
		if h.BlankDefault {
			r.Blank = valuationValueWords(h, settingDefault(vc.plan, h.Key))
		}
		h.Blank = r.Blank
		var raw any
		carried := "" // a per-close value read from an earlier close's entry
		// The rows the close's curves file gives (VP2d): their values,
		// words and carried small print.
		if h.Table == tableCurve || h.In == vinSee || (h.In == vinClose && h.Key != "date") {
			s.scenariosRowValue(vc, h, &r)
			out = append(out, placedRow{h, r})
			continue
		}
		switch h.In {
		case vinFile:
			raw = s.valuationFileValue(vc, h.Key)
		case vinClose:
			if d := shownDate(vc.date); d != "" {
				raw = d
			}
		case vinSetting:
			var from string
			raw, from = settingValue(vc, h)
			if from != vc.date {
				r.CarriedFrom = from
				// (VP2d) Said until it is replaced: "carried from <date>".
				carried = carriedWords(from, vc.date)
			}
		case vinRules:
			raw = lookupPath(rules, h.Key)
			if ruleBlank(raw) {
				raw = nil
			}
			switch {
			case h.Kind == vkStrategy:
				raw = s.strategyChoice(vc, rules)
				r.Options, r.Small = s.strategyOptions(raw.(string))
				r.Links = map[string]string{}
				for _, o := range r.Options {
					if o.Value != "" && o.Value != strategyKept {
						r.Links[o.Value] = "#/strategy/" + url.PathEscape(o.Value)
					}
				}
			case ruleBlockOf(h.Key) == ruleDefaults:
				k := strings.TrimPrefix(h.Key, ruleDefaults+".")
				raw = defaults[k]
				if h.Kind == vkTable && s.isShippedCopy(dir, raw, base, k) {
					raw = nil // the shipped table, copied: Default
				}
				if h.Kind == vkTable && raw == nil && defaults != nil && defaults["method"] == methodTables && !s.isShippedCopy(dir, defaults[otherCostTable(k)], base, otherCostTable(k)) && ruleBlank(defaults[otherCostTable(k)]) == false {
					// A block of the user's naming no such table (written
					// by hand): the engine reads none.
					if ruleBlank(defaults[k]) {
						r.Blank = "none: no " + costTableWords(k)
					}
				}
			case h.Key == "replace.spreads.grade_months" && sameRule(raw, 1):
				// 1 month is what a blank is written as (nextSpreads): shown
				// blank, its words "1 month: …".
				raw = nil
			case h.ReadOnly:
				raw = h.Fixed
			}
		}
		switch {
		case h.Kind == vkEntities:
			r.Members, r.Foot = s.valuationEntities(vc)
			if r.Foot != "" {
				r.FootLink, r.FootHref = noEntityLink, noEntityHref
			}
		case h.Per != "":
			if r.Column == "" {
				r.Column = h.Label
			}
			r.Members = valuationMembersOf(vc, h, raw)
			if h.OnlySBA && len(r.Members) == 0 {
				r.Empty = "No block of this valuation is on the scenario-based approach."
			}
			// Each member with a carried value says so beneath its name.
			for i, m := range r.Members {
				if carried != "" && m.Value != nil {
					r.Members[i].Small = withCarried("", strings.TrimPrefix(carried, "carried from "), vc.date)
				}
			}
		default:
			r.Value = raw
		}
		out = append(out, placedRow{h, r})
	}
	return out
}

// settingValue is a basis setting as the current close reads it: a
// standing setting from the valuation's settings, a per-close one through
// the engine's own rule (Setup.CloseValues: the close's entry, else the
// latest earlier entry giving it, EB2a P3) with the date of the entry it
// comes from ("" for a standing setting or none). The one read of a
// per-close value on the valuation's page, for its rows and its save.
func settingValue(vc *valuationCtx, h valuationHome) (any, string) {
	if !h.PerClose {
		return numberRowValue(h, vc.setup.Settings[vc.regime][h.Key]), ""
	}
	v, ok := vc.setup.CloseValues(vc.date)[h.Key]
	if !ok {
		return nil, ""
	}
	return numberRowValue(h, v.Value), v.From
}

// numberRowValue is a number row's value with any text the YAML reader
// left for a number (3e+07 typed by hand: exponent form with no decimal
// point, yamlx.YAMLNumber) given as the number, a member map's values too,
// as the engine reads it; the next save writes it plainly. Any other value
// is returned as it is.
func numberRowValue(h valuationHome, v any) any {
	if h.Kind != vkNumber && h.Kind != vkRate {
		return v
	}
	switch x := v.(type) {
	case string:
		if f, ok := yamlx.YAMLNumber(x); ok {
			return f
		}
	case map[string]any:
		var out map[string]any
		for k, y := range x {
			if z := numberRowValue(h, y); !reflect.DeepEqual(z, y) {
				if out == nil {
					out = maps.Clone(x)
				}
				out[k] = z
			}
		}
		if out != nil {
			return out
		}
	}
	return v
}

// carriedBefore says whether a close on the current date, with no entry
// of its own giving key, would carry a value for it from an earlier
// at_close entry (the engine's rule, Setup.CloseValues).
func carriedBefore(vc *valuationCtx, key string) bool {
	latest, found := "", false
	var v any
	for d, entry := range vc.setup.AtClose {
		if x, ok := entry[key]; ok && d < vc.date && (!found || d > latest) {
			latest, found, v = d, true, x
		}
	}
	return found && v != nil
}

// otherCostTable is the other of the two cost tables.
func otherCostTable(k string) string {
	if k == "expected_loss_table" {
		return "downgrade_table"
	}
	return "expected_loss_table"
}

// valuationFileValue is a key of the valuation's own file as the page
// shows it.
func (s *Server) valuationFileValue(vc *valuationCtx, key string) any {
	switch key {
	case "horizon_years":
		if vc.setup.HorizonGiven {
			return vc.setup.HorizonYears
		}
	}
	return nil
}

// valuationEntities are the model's legal entities (P5), each ticked when
// the valuation covers it, "In <valuation>" when another valuation on the
// basis does, with its blocks (or, with none declared, its products
// counted); and the quiet line on the products in no legal entity, ""
// when there are none.
func (s *Server) valuationEntities(vc *valuationCtx) ([]valuationMember, string) {
	out := []valuationMember{}
	st := vc.set.Structure
	if st == nil {
		return out, ""
	}
	owners := entityOwners(vc)
	products := func(lines []string) int {
		n := 0
		for _, l := range lines {
			if i := slices.IndexFunc(vc.set.Lines, func(x projection.Line) bool { return x.Name == l }); i < 0 || vc.set.Lines[i].NewSalesOf == "" {
				n++
			}
		}
		return n
	}
	for _, e := range st.Entities {
		m := valuationMember{Name: e.Name, Label: e.Label, Covered: owners[e.Name] == vc.name}
		if m.Label == "" {
			m.Label = e.Name
		}
		if !st.Declared && e.Name == projection.DefaultEntity && m.Label == e.Name {
			m.Label = impliedEntityLabel
		}
		if other := owners[e.Name]; other != "" && other != vc.name {
			m.Small = fmt.Sprintf(heldWords, valuationLabel(other, vc.regime))
		}
		var lines []string
		for _, b := range st.Blocks {
			if b.Entity != e.Name {
				continue
			}
			lines = append(lines, b.Lines...)
			kind := pooledWords
			if b.Fungibility == projection.FungibilityStandalone {
				kind = standaloneWords
			}
			m.Blocks = append(m.Blocks, valuationBlock{Name: b.Name, Kind: kind, Products: countWords(products(b.Lines), "product", "products"), Href: blockHref})
		}
		if !st.Declared {
			// No blocks or entities declared: the implied entity with the
			// model's products, its one built block not listed.
			m.Blocks, m.Count = nil, countWords(products(lines), "product", "products")
		}
		out = append(out, m)
	}
	none := 0
	for _, b := range st.Blocks {
		if b.InNoEntity() {
			none += products(b.Lines)
		}
	}
	switch {
	case none == 1:
		return out, noEntityOne
	case none > 1:
		return out, fmt.Sprintf(noEntityMany, none)
	}
	return out, ""
}

// entityOwners is the valuation each legal entity belongs to on this
// valuation's basis, as the engine gives it (EB2a P4, compile.WithHeld):
// the first valuation of the model's list naming it, a blank list naming
// every entity. A valuation whose file cannot be read names none here
// (its own page says why).
func entityOwners(vc *valuationCtx) map[string]string {
	out := map[string]string{}
	if vc.set.Structure == nil {
		return out
	}
	for _, v := range vc.set.Reporting {
		o := vc.setup
		if v.Name != vc.name {
			var err error
			if o, _, err = reporting.ReadSetupOrTemplate(v.File, v.Name); err != nil {
				continue
			}
		}
		if o.Basis() != vc.setup.Basis() {
			continue
		}
		for _, e := range listedEntities(vc.set.Structure, o) {
			if _, taken := out[e]; !taken {
				out[e] = v.Name
			}
		}
	}
	return out
}

// listedEntities are the entities a valuation's file lists for its basis:
// every entity of the model when it lists none.
func listedEntities(st *projection.Structure, o reporting.Setup) []string {
	if sc, ok := o.Scope[o.Regime]; ok && sc.Entities != nil {
		return sc.Entities
	}
	var all []string
	if st != nil {
		for _, e := range st.Entities {
			all = append(all, e.Name)
		}
	}
	return all
}

// releasedEntities are the other valuations' files on this valuation's
// basis, each without the entities taken here (taken): an entity is in one
// valuation on each basis, so ticking one another valuation names moves
// it (P5), and both files are written so the page and the engine agree.
// A file listing none (every entity) is written listing the rest.
func (s *Server) releasedEntities(vc *valuationCtx, taken []string) ([]yamlx.FileChange, error) {
	var out []yamlx.FileChange
	for _, v := range vc.set.Reporting {
		if v.Name == vc.name {
			continue
		}
		o, _, err := reporting.ReadSetup(v.File, v.Name)
		if err != nil {
			return nil, namingFile(v.File, err)
		}
		if o.Basis() != vc.setup.Basis() {
			continue
		}
		listed := listedEntities(vc.set.Structure, o)
		kept := slices.DeleteFunc(slices.Clone(listed), func(e string) bool { return slices.Contains(taken, e) })
		if len(kept) == len(listed) {
			continue
		}
		other, err := s.valuationContext(v.Name)
		if err != nil {
			return nil, err
		}
		next, err := s.valuationFileText(other, map[string]any{"scope": map[string]any{other.regime: map[string]any{"entities": kept}}})
		if err != nil {
			return nil, err
		}
		out = append(out, yamlx.FileChange{Path: other.setup.File, Data: next})
	}
	return out, nil
}

// memberValues splits a per-member value as the file writes it: a bare
// value is every member's default; {default:, blocks:|entities:|lines:}
// gives a default and each member's own (per line, a product's own: its
// legal entity's, under entities:, is memberRunsAs's).
func memberValues(raw any, per string) (def any, own map[string]any) {
	own = map[string]any{}
	m, ok := raw.(map[string]any)
	if !ok || isPlainMap(m) {
		// (IP2d) One value for every member, a share or an amount
		// included.
		return raw, own
	}
	def = m["default"]
	if byMember, ok := m[memberGroupKey(per)].(map[string]any); ok {
		maps.Copy(own, byMember)
	}
	return def, own
}

// valuationMembersOf are a per-member row's members: the valuation's
// blocks or entities, each with its own value and its blank's meaning
// (the default's words where the file gives one).
func valuationMembersOf(vc *valuationCtx, h valuationHome, raw any) []valuationMember {
	def, own := memberValues(raw, h.Per)
	blank := h.Blank
	if def != nil {
		blank = valuationValueWords(h, def)
	}
	out := []valuationMember{}
	names := vc.members.Blocks
	if h.Per == "entity" {
		names = vc.members.Entities
	}
	var whereDef any
	whereOwn := map[string]any{}
	if h.Where[0] != "" {
		whereDef, whereOwn = memberValues(vc.setup.Settings[vc.regime][h.Where[0]], h.Per)
	}
	for _, n := range names {
		if h.Where[0] != "" {
			v, ok := whereOwn[n]
			if !ok || v == nil {
				v = whereDef
			}
			if v == nil || fmt.Sprint(v) != h.Where[1] {
				continue
			}
		}
		if h.OnlySBA && blockMethod(vc, n) != "sba" {
			continue // the phase-in: scenario-based blocks only
		}
		m := valuationMember{Name: n, Label: n, Value: own[n], Blank: blank, Default: def}
		if h.Fungibility && h.Per == "block" && vc.set.Structure != nil {
			for _, b := range vc.set.Structure.Blocks {
				if b.Name == n {
					m.Small = pooledWords
					if b.Fungibility == projection.FungibilityStandalone {
						m.Small = standaloneWords
					}
				}
			}
		}
		if h.Per == "entity" && vc.set.Structure != nil {
			for _, e := range vc.set.Structure.Entities {
				if e.Name == n && e.Label != "" {
					m.Label = e.Label
				}
			}
		}
		out = append(out, m)
	}
	return out
}

// blockMethod is a block's best estimate liability method as the
// valuation's file gives it (its own, else the setting's default, else the
// basis's).
func blockMethod(vc *valuationCtx, block string) string {
	def, own := memberValues(vc.setup.Settings[vc.regime]["bel_method"], "block")
	if v, ok := own[block]; ok && v != nil {
		return fmt.Sprint(v)
	}
	if def != nil {
		return fmt.Sprint(def)
	}
	if d := settingDefault(vc.plan, "bel_method"); d != nil {
		return fmt.Sprint(d)
	}
	return ""
}

// valueWords is a value as a blank's meaning says it: a choice's label,
// else the value as written.
func valuationValueWords(h valuationHome, v any) string {
	text := fmt.Sprint(v)
	if f, ok := v.(float64); ok && h.Kind == vkRate {
		// A rate as the basis writes it: at least two decimals (the
		// shipped shocks are 0.40, P6).
		text = strconv.FormatFloat(f, 'f', -1, 64)
		if i := strings.IndexByte(text, '.'); i < 0 {
			text += ".00"
		} else if len(text)-i < 3 {
			text += strings.Repeat("0", 3-(len(text)-i))
		}
	}
	for _, o := range h.Options {
		if o.Value == text {
			return o.Label
		}
	}
	return text
}

// lookupPath is the value at a dotted path in a decoded YAML document (nil
// for none).
func lookupPath(doc map[string]any, path string) any {
	var cur any = doc
	for _, part := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[part]
	}
	return cur
}

// valuationRulesFile is the valuation's SBA asset rules file: the one its
// setting names (resolved against the valuation's file), "" for none.
func valuationRulesFile(vc *valuationCtx) string {
	p, _ := vc.setup.Settings[vc.regime][sbaAssetRulesSetting].(string)
	if p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = yamlx.Rel(vc.setup.File, p)
	}
	return p
}

// valuationRules is the SBA asset rules file decoded (nil when the
// valuation names none or the basis reads none) and its folder.
func (s *Server) valuationRules(vc *valuationCtx) (map[string]any, string, error) {
	file := valuationRulesFile(vc)
	if file == "" || !basisReadsRules(vc.regime) {
		return nil, "", nil
	}
	raw, err := s.files().Read(file)
	if os.IsNotExist(err) {
		return nil, filepath.Dir(file), nil
	}
	if err != nil {
		return nil, "", namingFile(file, err)
	}
	var doc map[string]any
	if err := yamlx.Decode(raw, &doc); err != nil {
		return nil, "", namingFile(file, err)
	}
	return doc, filepath.Dir(file), nil
}

// valuationSave is POST /api/valuation's body: the changed inputs, by
// input ("<in>:<key>"): a value (nil blanks it), or for a per-member row
// each changed member's value; the entities' row the covered list.
type valuationSave struct {
	Values  map[string]any            `json:"values"`
	Members map[string]map[string]any `json:"members"`
	// Known are the members the page listed of each row it sends members
	// of: a named group sent that the file has and the page did not list
	// is refused (groupNameTaken).
	Known map[string][]string `json:"known"`
	// repeated is a key the body gives twice in one object ("" for none):
	// read as JSON, the second would take the first's place unsaid.
	repeated string
}

func (v *valuationSave) UnmarshalJSON(raw []byte) error {
	type plain valuationSave
	if err := json.Unmarshal(raw, (*plain)(v)); err != nil {
		return err
	}
	v.repeated = repeatedKey(json.NewDecoder(bytes.NewReader(raw)))
	return nil
}

// repeatedKey is the first key an object of the value d reads next gives
// twice, "" for none.
func repeatedKey(d *json.Decoder) string {
	t, _ := d.Token()
	open, _ := t.(json.Delim)
	if open == 0 {
		return ""
	}
	keys := map[string]bool{}
	for d.More() {
		if open == '{' {
			t, _ := d.Token()
			k, _ := t.(string)
			if keys[k] {
				return k
			}
			keys[k] = true
		}
		if k := repeatedKey(d); k != "" {
			return k
		}
	}
	d.Token() // its end
	return ""
}

func (s *Server) saveValuation(r *http.Request, vc *valuationCtx) (any, error) {
	release, err := s.holdJob("The valuation save")
	if err != nil {
		return nil, err
	}
	defer release()
	req, err := decode[valuationSave](r)
	if err != nil {
		return nil, err
	}
	if req.repeated != "" {
		return nil, nameTaken(req.repeated)
	}
	homes := map[string]valuationHome{}
	for _, h := range s.valuationPageHomes(vc) {
		homes[homeID(h)] = h
	}
	standing := map[string]any{}
	perClose := map[string]any{}
	file := map[string]any{}
	rules := map[string]any{}
	var scope map[string]any
	market := &marketSave{curves: map[string]any{}}
	var marketInputs []string // the inputs sent that the curves file holds
	var refused []valuationRefusal
	setting := func(h valuationHome, v any) {
		if h.PerClose {
			perClose[h.Key] = v
		} else {
			standing[h.Key] = v
		}
	}
	// Cost tables copied beside the rules file for this save, and any file
	// a place's Save made: removed again when the save is refused.
	var made []string
	defer func() {
		if made != nil {
			for _, p := range made {
				_ = s.files().Remove(p)
			}
		}
	}()
	// (UP1a) What a place beside the frame's own (valuationPlaces) saves
	// into.
	sv := &valuationSaving{s: s, vc: vc, homes: homes, known: req.Known, file: file, setting: setting, market: market,
		marketInputs: &marketInputs, refused: &refused, made: &made}
	sv.writeRepairs()
	for in, v := range req.Values {
		h, ok := homes[in]
		if !ok {
			return nil, errors.New(textNoInput)
		}
		if h.ReadOnly {
			return nil, fmt.Errorf(textNotEntered, h.Label)
		}
		// (UP1a) A row of a place beside the frame's own is saved by its
		// place's Save; with none (until the page spec that saves it) it is
		// read only, as a computed value or a line of text always is.
		place, placed := valuationPlaceOf(h)
		if placed && place.Save == nil && h.Per != "" {
			return nil, fmt.Errorf("%s is given for each member", h.Label)
		}
		if placed && place.Save == nil || h.In == vinComputed || h.In == vinText {
			return nil, fmt.Errorf(textNotEntered, h.Label)
		}
		// (VP2d) A value its row cannot take refuses that row's change
		// alone, in plain words; the rest is saved.
		if v, err = valuationValue(h, v); err != nil {
			refused = append(refused, valuationRefusal{Input: in, Text: uiMessage(err).Text})
			continue
		}
		// (VP2d) A blank saved as the row's value for it (the cost of
		// capital rate's 0, D31): the risk margin then comes out zero.
		if v == nil && h.BlankSaves != nil {
			v = h.BlankSaves
		}
		if why := decimalProblem(h, v); why != "" {
			refused = append(refused, valuationRefusal{Input: in, Text: uiMessage(errors.New(why)).Text})
			continue
		}
		if placed {
			if err := place.Save(sv, h, in, v); err != nil {
				return nil, err
			}
			continue
		}
		// The close's curves file's inputs (VP2d): a curve's table, the
		// nine scenarios' source and file.
		// A table or file that cannot be what its row reads refuses that
		// row's change alone, in plain words (refused); the rest is saved.
		switch {
		case h.Table == tableCurve:
			p, _ := v.(string)
			if p != "" && !filepath.IsAbs(p) {
				p = yamlx.Rel(vc.setup.File, p)
			}
			if _, _, inline := parseInlineCurveRef(p); inline {
				continue // the curve as the curves file gives it: unchanged
			}
			// (A blank is never refused: saveMarket clears what the page
			// wrote, never the user's rates.)
			if p != "" {
				if why := curveTableProblem(h.Label, p); why != "" {
					_, missing := disk.Stat(p)
					refused = append(refused, valuationRefusal{Input: in, Text: uiMessage(errors.New(why)).Text, File: missing != nil})
					continue
				}
			}
			market.curves[h.Key] = v
			marketInputs = append(marketInputs, in)
			continue
		case h.In == vinClose && h.Key == "scenarios":
			market.source, market.sourceSent = v, true
			marketInputs = append(marketInputs, in)
			continue
		case h.In == vinClose && h.Key == "scenario_file":
			if p, _ := v.(string); p != "" {
				if !filepath.IsAbs(p) {
					p = yamlx.Rel(vc.setup.File, p)
				}
				if said := scenarioFileSaid(p); said.Error != "" {
					refused = append(refused, valuationRefusal{Input: in, Text: said.Error, File: true,
						Keep: []string{vinClose + ":scenarios"}})
					continue
				}
			}
			market.file, market.fileSent = v, true
			marketInputs = append(marketInputs, in)
			continue
		}
		switch h.In {
		case vinFile:
			if h.Key == "entities" {
				scope = map[string]any{vc.regime: map[string]any{"entities": v}}
				continue
			}
			file[h.Key] = v
		case vinSetting:
			if h.Per != "" || h.Item != "" {
				return nil, fmt.Errorf("%s is given for each member", h.Label)
			}
			setting(h, v)
		case vinRules:
			if h.ReadOnly || h.Kind == "sub" {
				return nil, fmt.Errorf(textNotEntered, h.Label)
			}
			rules[h.Key] = v
		}
	}
	// The downgrade cost phase-in as the save leaves it, checked with the
	// rules as a close applies it (rulesOverBlocks).
	shares, sharesChanged, err := s.sharesAfter(vc, homes[vinSetting+":"+settingShare], req.Members[vinSetting+":"+settingShare])
	if err != nil {
		return nil, err
	}
	for in, byMember := range req.Members {
		h, ok := homes[in]
		if !ok {
			return nil, errors.New(textNoInput)
		}
		// (UP1a) A row of a place beside the frame's own: saved per member
		// by its place's SaveMembers; with none, read only.
		if place, placed := valuationPlaceOf(h); placed {
			if place.SaveMembers == nil || h.ReadOnly {
				return nil, fmt.Errorf(textNotEntered, h.Label)
			}
			if err := place.SaveMembers(sv, h, in, byMember); err != nil {
				return nil, err
			}
			continue
		}
		if h.In != vinSetting || h.Per == "" {
			return nil, errors.New(textNoInput)
		}
		if h.Item != "" {
			// One value of a list setting with no place: read only.
			return nil, fmt.Errorf(textNotEntered, h.Label)
		}
		sv.settingMembers(h, in, byMember)
	}
	// The SBA asset rules: the valuation's own file, written beside its
	// file the first time under a name no other file has (VP1 §6, P2: one
	// file per valuation; a file already at a name is never adopted).
	var rulesPath string
	var rulesNext []byte
	rulesNew := false
	if len(rules) > 0 {
		rulesPath = valuationRulesFile(vc)
		var raw []byte
		if rulesPath == "" {
			rulesPath, rulesNew = s.freeRulesFile(vc), true
			raw = s.newRulesText(vc)
		} else if raw, err = s.files().Read(rulesPath); os.IsNotExist(err) {
			// The file the valuation names, not written yet.
			raw, err = s.newRulesText(vc), nil
		}
		if err != nil {
			return nil, namingFile(rulesPath, err)
		}
		// A table picked in the drawer comes as a whole path: the file
		// writes it relative to itself, as its path keys are read.
		for k, v := range rules {
			if p, ok := v.(string); ok && homes[vinRules+":"+k].Kind == vkTable && filepath.IsAbs(p) {
				rules[k] = rulesRel(rulesPath, p)
			}
		}
		var have map[string]any
		if err := yamlx.Decode(raw, &have); err != nil {
			return nil, namingFile(rulesPath, err)
		}
		// The rows of a block the engine replaces whole are saved together
		// (valuation_rules.go); the rest leaf by leaf.
		blocks := ruleEdits{}
		for k, v := range rules {
			if ruleBlockOf(k) != "" {
				blocks[k] = v
				delete(rules, k)
			}
		}
		if len(blocks) > 0 {
			changes, err := s.rulesBlocks(vc, have, s.baseRules(vc), rulesPath, blocks, &made)
			if err != nil {
				return nil, err
			}
			maps.Copy(rules, changes)
		}
		for k, v := range rules {
			if ruleBlockOf(k) == "" && !strings.HasPrefix(k, ruleTemplates) {
				if sameRule(lookupPath(have, k), v) || v == nil && lookupPath(have, k) == nil {
					delete(rules, k) // sent unchanged
				}
			}
		}
		if len(rules) > 0 {
			if rulesNext, err = patchLeaves(raw, rules); err != nil {
				return nil, err
			}
			if err := yamlx.CheckFinite(rulesNext, rulesPath); err != nil {
				return nil, err
			}
		} else {
			rulesNew = false
		}
	}
	if err := sv.saveCloseTables(); err != nil {
		return nil, err
	}
	// The close's curves file (VP2d): its own, written beside the
	// valuation's file when the close has none; the curve settings name
	// the page's curves.
	marketOut, err := s.saveMarket(vc, market)
	var unreadable *curvesUnreadable
	if errors.As(err, &unreadable) {
		// The close's curves file cannot be read: the inputs it holds are
		// refused, its one red line; every other input is saved.
		for _, in := range marketInputs {
			refused = append(refused, valuationRefusal{Input: in, Text: unreadable.Text, File: true, Keep: marketInputs})
		}
		marketOut, err = &marketSaveOut{settings: map[string]any{}, said: map[string]string{}}, nil
	}
	if err != nil {
		return nil, err
	}
	for k, v := range marketOut.settings {
		if fmt.Sprint(vc.setup.Settings[vc.regime][k]) != fmt.Sprint(v) || (v == nil) != (vc.setup.Settings[vc.regime][k] == nil) {
			standing[k] = v
		}
	}
	// (VP2d, QA 2) A setting whose blank is saved as a value (the cost of
	// capital rate's 0) and that the file does not give is written on any
	// save of the page, so the run reads what the page shows.
	if len(req.Values)+len(req.Members) > 0 {
		for _, h := range valuationHomesFor(vc.regime) {
			if _, set := standing[h.Key]; h.BlankSaves != nil && h.In == vinSetting && !h.PerClose && !set && vc.setup.Settings[vc.regime][h.Key] == nil {
				standing[h.Key] = h.BlankSaves
			}
		}
	}
	setupReq := map[string]any{}
	maps.Copy(setupReq, file)
	if marketOut.atClose != nil {
		// Add the market leaf alongside any asset rules written by this
		// save. The two share one entry for the close.
		key := vc.date + "." + reporting.MarketKey
		putPath(setupReq, "at_close."+key, lookupPath(marketOut.atClose, key))
	}
	if len(standing) > 0 || len(perClose) > 0 || rulesNew {
		mine := map[string]any{}
		maps.Copy(mine, standing)
		maps.Copy(mine, perClose)
		if rulesNew {
			mine[sbaAssetRulesSetting] = filepath.Base(rulesPath)
		}
		setupReq["settings"] = map[string]any{vc.regime: mine}
	}
	if scope != nil {
		setupReq["scope"] = scope
	}
	// Both files checked before either is written: the rules by the asset
	// side's own loader, the valuation's file by the engine's check (with
	// the new rules standing in for the file it names), then written
	// together through the atomic file set.
	var changes []yamlx.FileChange
	if rulesNext == nil && sharesChanged {
		// Only a share's own refusal: the rules as they stand are the
		// close's to judge.
		if f := s.rulesFileRead(vc); f != "" {
			var sr shareRefused
			if err := s.rulesOverBlocks(vc, f, shares); errors.As(err, &sr) {
				return nil, sr
			}
		}
	}
	if rulesNext != nil {
		standIn, done, err := s.rulesStandIn(vc, rulesPath, rulesNext, shares)
		if err != nil {
			return nil, err
		}
		defer done()
		if len(setupReq) > 0 || rulesNew {
			check := maps.Clone(setupReq)
			mine := map[string]any{}
			if all, ok := check["settings"].(map[string]any); ok {
				maps.Copy(mine, all[vc.regime].(map[string]any))
			}
			// The stand-in beside the rules file's own path, named as the
			// valuation's file reads it (a rules file in a folder of its
			// own included).
			named := standIn
			if rel, err := filepath.Rel(filepath.Dir(vc.setup.File), standIn); err == nil {
				named = filepath.ToSlash(rel)
			}
			mine[sbaAssetRulesSetting] = named
			check["settings"] = map[string]any{vc.regime: mine}
			if _, err := s.valuationFileText(vc, check); err != nil {
				return s.refusedAtField(vc, req, homes, refused, err)
			}
		}
		changes = append(changes, yamlx.FileChange{Path: rulesPath, Data: rulesNext})
	}
	if marketOut.change != nil {
		changes = append(changes, *marketOut.change)
	}
	changes = append(changes, sv.changes...)
	if len(setupReq) > 0 {
		next, err := s.valuationFileText(vc, setupReq)
		if err != nil {
			return s.refusedAtField(vc, req, homes, refused, err)
		}
		changes = append(changes, yamlx.FileChange{Path: vc.setup.File, Data: next})
	}
	if scope != nil {
		taken, _ := scope[vc.regime].(map[string]any)["entities"].([]string)
		released, err := s.releasedEntities(vc, taken)
		if err != nil {
			return nil, err
		}
		changes = append(changes, released...)
	}
	if len(changes) > 0 {
		if err := yamlx.WriteFileSet(s.files(), changes); err != nil {
			return nil, err
		}
	}
	for _, do := range sv.after {
		if err := do(); err != nil {
			return nil, err
		}
	}
	made = nil // saved: the copies stay
	next, err := s.valuationContext(vc.name)
	if err != nil {
		return nil, err
	}
	page, err := s.valuationPageOf(next)
	if err != nil {
		return nil, err
	}
	page.Refused = refused
	for k, v := range marketOut.said {
		if page.Said == nil {
			page.Said = map[string]string{}
		}
		page.Said[vinSetting+":"+k] = v
	}
	return page, nil
}

// refusedAtField answers a save whose valuation file the engine's check
// refused (err) with nothing written (IV1f): when every input the save
// sent is a row err's range errors (yamlx.ValueError) name, by the row's
// key or one of its parts', the page as it stands with each said at its
// row, in its label's words ("10 years or less = -1 is outside [0, 0.2]");
// otherwise err, said in the page's banner, as before.
func (s *Server) refusedAtField(vc *valuationCtx, req valuationSave, homes map[string]valuationHome, refused []valuationRefusal, err error) (any, error) {
	ves := yamlx.ValueErrors(err)
	if len(ves) == 0 {
		return nil, err
	}
	at := map[string]bool{}
	for _, ve := range ves {
		id, text := "", ""
		for in, h := range homes {
			label := h.Label
			if ve.Key != h.Key {
				part, ok := strings.CutPrefix(ve.Key, h.Key+".")
				i := slices.IndexFunc(h.Parts, func(c choiceItem) bool { return c.Value == part })
				if !ok || i < 0 {
					continue
				}
				label = h.Parts[i].Label
			}
			id, text = in, fmt.Sprintf("%s = %v %s", label, ve.Value, ve.Rule)
			break
		}
		if id == "" {
			return nil, err
		}
		if !at[id] {
			refused = append(refused, valuationRefusal{Input: id, Text: text})
		}
		at[id] = true
	}
	for in := range req.Values {
		if !at[in] && !slices.ContainsFunc(refused, func(r valuationRefusal) bool { return r.Input == in }) {
			return nil, err
		}
	}
	for in := range req.Members {
		if !at[in] && !slices.ContainsFunc(refused, func(r valuationRefusal) bool { return r.Input == in }) {
			return nil, err
		}
	}
	page, perr := s.valuationPageOf(vc)
	if perr != nil {
		return nil, errors.Join(err, perr)
	}
	page.Refused = refused
	return page, nil
}

// valuationRefusal is a row's change a save refused, in plain words: the
// rest of the save is written, this edit stays on the page.
type valuationRefusal struct {
	Input string `json:"input"`
	Text  string `json:"text"`
	// File: the refusal is a file that cannot be found or read, the page's
	// one red; any other is said in the page's quiet note.
	File bool `json:"file,omitempty"`
	// Keep are other inputs whose edits stay on the page with this one
	// (a scenario file refused keeps "From a scenario file" chosen).
	Keep []string `json:"keep,omitempty"`
}

// rulesStandIn writes the SBA asset rules about to be saved (data, for
// the file at path) to a scratch file beside it and loads it through the
// asset side's own loader (assets.LoadOverlay), so a rule it refuses
// stops the save before anything is written; done removes it. The scratch
// file stands in for path in the valuation file's check.
func (s *Server) rulesStandIn(vc *valuationCtx, path string, data []byte, shares map[string]any) (standIn string, done func(), err error) {
	dir := filepath.Dir(path)
	for n := time.Now().UnixNano(); ; n++ {
		standIn = filepath.Join(dir, ".sba-asset-rules-"+strconv.FormatInt(n, 36)+".yaml")
		if !s.files().Exists(standIn) {
			break
		}
	}
	if err := s.files().Write(standIn, data); err != nil {
		return "", nil, err
	}
	done = func() { _ = s.files().Remove(standIn) }
	if _, err := assets.LoadOverlay(standIn); err != nil {
		done()
		return "", nil, rulesRefused(path, standIn, err, rulesTables(data))
	}
	// As a close applies them: over the basis's own rules, to each
	// scenario-based block's starting assets (rulesOverBlocks).
	if err := s.rulesOverBlocks(vc, standIn, shares); err != nil {
		done()
		var sr shareRefused
		if errors.As(err, &sr) {
			return "", nil, sr
		}
		return "", nil, rulesRefused(path, standIn, err, rulesTables(data))
	}
	return standIn, done, nil
}

// rulesRefused is the loader's refusal of the rules about to be saved,
// in the page's words (VP2c): each rule by its row's label, never an
// engine key, the rules file's name or the scratch file's path (D14: the
// user never sees the file).
func rulesRefused(path, scratch string, err error, tables map[string]string) error {
	text := err.Error()
	for _, p := range []string{scratch, filepath.Base(scratch), path, filepath.Base(path)} {
		text = strings.ReplaceAll(text, "asset overlay "+p+": ", "")
		text = strings.ReplaceAll(text, p+": ", "")
		text = strings.ReplaceAll(text, p, "the asset rules")
	}
	// A table that cannot be found is named by its file's name.
	text = regexp.MustCompile(`(?:[A-Za-z]:)?[\\/][^\s:]*[\\/]([^\s\\/:]+)`).ReplaceAllString(text, "$1")
	return errors.New(textRefused + rulesWords(text, tables))
}

// The refusals' patterns (rulesWords): a value the engine says looks
// wrong (a percent for a decimal), a value out of its range, a rating
// row's key, a table that is not of its row's shape.
var (
	refusedLooksWrong = regexp.MustCompile(`^(.+?) = (-?[0-9.]+(?:[eE][-+]?[0-9]+)?) looks wrong \(use a decimal[^)]*\)$`)
	refusedOutside    = regexp.MustCompile(`^(.+?) = (-?[0-9.]+(?:[eE][-+]?[0-9]+)?) looks wrong \(([^)]*)\)$`)
	refusedTableRate  = regexp.MustCompile(`^(.+?) ([^\s:;]+\.(?:csv|txt)): rate (-?[0-9.]+(?:[eE][-+]?[0-9]+)?) looks wrong \(use a decimal`)
	refusedMissing    = regexp.MustCompile(`^(.+?): the file ([^\s:;]+) cannot be (found|read)`)
	refusedEquals     = regexp.MustCompile(`^(.+?) = (-?[0-9.]+(?:[eE][-+]?[0-9]+)?) (must|is) `)
	refusedRating     = regexp.MustCompile(`by_rating\.([A-Za-z0-9+-]+)`)
	refusedTable      = regexp.MustCompile(`^(.+?) ([^\s:;]+\.(?:csv|ya?ml|txt)): `)
)

// rulesWords is an asset rules refusal in the page's words: each part
// with each rule's key (as the rules file writes it, replace.spreads.table,
// or as the asset side's loader names it, spreads.table) said by its
// row's label; a percent typed for a decimal said so, with the decimal
// to enter; a table not of its row's shape said once, by its row, what
// it must hold (and the parts that follow from it left out).
func rulesWords(text string, files map[string]string) string {
	type kv struct{ key, label string }
	var keys []kv
	tables := map[string]string{} // a table row's label: what it must hold
	for _, h := range valuationHomes {
		if h.In != vinRules {
			continue
		}
		keys = append(keys, kv{h.Key, h.Label}, kv{strings.TrimPrefix(h.Key, "replace."), h.Label})
		if h.Table != "" {
			tables[h.Label] = tableHolds[h.Table]
		}
	}
	keys = append(keys, kv{"replace.templates", textStrategy}, kv{"replace.defaults", textCosts}, kv{"replace.spreads", textSpreads})
	sort.SliceStable(keys, func(i, j int) bool { return len(keys[i].key) > len(keys[j].key) })
	var parts, tableParts []string
	for _, part := range strings.Split(text, "; ") {
		part = refusedRating.ReplaceAllString(part, "by_rating, $1")
		for _, k := range keys {
			part = regexp.MustCompile(`(^|[^A-Za-z0-9_.])`+regexp.QuoteMeta(k.key)+`($|[^A-Za-z0-9_.])`).ReplaceAllString(part, "${1}"+k.label+"${2}")
		}
		// The loader's own names of the blocks, at the head of a part.
		for _, b := range [][2]string{{"spreads", textSpreads}, {"defaults", textCosts}, {"templates", textStrategy}} {
			if strings.HasPrefix(part, b[0]+":") || strings.HasPrefix(part, b[0]+".") {
				part = b[1] + strings.TrimPrefix(part, b[0])
			}
		}
		part = strings.ReplaceAll(part, textCostsRating+", ", textCostsRating+" ")
		// A table that cannot be found: said by its row, not its group.
		if m := refusedMissing.FindStringSubmatch(part); m != nil && files[m[2]] != "" {
			part = files[m[2]] + part[len(m[1]):]
		}
		if m := refusedTableRate.FindStringSubmatch(part); m != nil && tables[m[1]] != "" {
			x, _ := yamlx.ParseFinite(m[3])
			w := fmt.Sprintf(textTablePercent, m[1], m[2], m[3], m[3], strconv.FormatFloat(x/100, 'f', -1, 64))
			if !slices.Contains(tableParts, w) {
				tableParts = append(tableParts, w)
			}
			continue
		}
		if m := refusedTable.FindStringSubmatch(part); m != nil && tables[m[1]] != "" {
			w := fmt.Sprintf(textTableShape, m[1], m[2], tables[m[1]])
			if !slices.Contains(tableParts, w) {
				tableParts = append(tableParts, w)
			}
			continue
		}
		if m := refusedLooksWrong.FindStringSubmatch(part); m != nil {
			if x, err := yamlx.ParseFinite(m[2]); err == nil && x > 1 {
				part = fmt.Sprintf(textPercent, m[1], m[2], strconv.FormatFloat(x/100, 'f', -1, 64))
			} else {
				part = fmt.Sprintf(textNotRate, m[1], m[2])
			}
		} else if m := refusedOutside.FindStringSubmatch(part); m != nil {
			part = fmt.Sprintf(textOutside, m[1], m[2], m[3])
		} else if m := refusedEquals.FindStringSubmatch(part); m != nil {
			part = m[1] + ": " + m[2] + " " + m[3] + " " + part[len(m[0]):]
		}
		parts = append(parts, part)
	}
	if len(tableParts) > 0 {
		parts = tableParts // the rest follows from the table
	}
	return uiText(strings.Join(parts, "; ")).Text
}

// rulesTables are the table files the rules about to be saved name, by
// file name: each its row's label (a refusal naming a file says its row).
func rulesTables(data []byte) map[string]string {
	out := map[string]string{}
	var doc map[string]any
	if yamlx.Decode(data, &doc) != nil {
		return out
	}
	for _, h := range valuationHomes {
		if h.In != vinRules || h.Kind != vkTable {
			continue
		}
		if p, ok := lookupPath(doc, h.Key).(string); ok && strings.TrimSpace(p) != "" {
			out[filepath.Base(filepath.FromSlash(strings.TrimSpace(p)))] = h.Label
		}
	}
	return out
}

// newRulesText is a valuation's first SBA asset rules file: the basis's
// blank rules (its plan's default for the setting, every rule written and
// left blank, so the close still says which rules the solves keep each
// portfolio's own for), under the valuation's own name.
func (s *Server) newRulesText(vc *valuationCtx) []byte {
	name := regexp.MustCompile(`[^A-Za-z0-9_]+`).ReplaceAllString(vc.name, "_") + "_sba"
	head := "# " + vc.name + "'s SBA asset rules, written by the valuation's pages.\n"
	if def, _ := settingDefault(vc.plan, sbaAssetRulesSetting).(string); def != "" && vc.plan != nil {
		if !filepath.IsAbs(def) {
			def = yamlx.Resolve(vc.plan.Dir, def)
		}
		if raw, err := s.files().Read(def); err == nil {
			lines := strings.Split(string(raw), "\n")
			i := 0
			for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "#") {
				i++
			}
			body := strings.Join(lines[i:], "\n")
			body = regexp.MustCompile(`(?m)^asset_overlay:.*$`).ReplaceAllString(body, "asset_overlay: "+name)
			return []byte(head + body)
		}
	}
	return []byte(head + "format_version: 1\nasset_overlay: " + name + "\n")
}

// freeRulesFile is a new SBA asset rules file's path beside the
// valuation's file: <name>_sba_asset_rules.yaml, or with _2, _3, … when a
// file already has the name (another valuation's, or any other).
func (s *Server) freeRulesFile(vc *valuationCtx) string {
	dir := filepath.Dir(vc.setup.File)
	base := regexp.MustCompile(`[^A-Za-z0-9_-]+`).ReplaceAllString(vc.name, "_") + "_sba_asset_rules"
	for n := 1; ; n++ {
		name := base + ".yaml"
		if n > 1 {
			name = base + "_" + strconv.Itoa(n) + ".yaml"
		}
		if p := filepath.Join(dir, name); !s.files().Exists(p) {
			return p
		}
	}
}

// valuationFileText is a setup page shaped request written into the
// valuation file's text: valuationRequest (each per-close setting under
// the current close's entry), the comment-keeping patch and the engine's
// own settings check, as the setup save does. Nothing is written.
func (s *Server) valuationFileText(vc *valuationCtx, req map[string]any) ([]byte, error) {
	out, err := s.valuationRequest(vc.setup, req)
	if err != nil {
		return nil, err
	}
	raw, err := s.files().Read(vc.setup.File)
	if os.IsNotExist(err) && len(vc.setup.Sources) == 0 {
		raw, err = reporting.SetupTemplateBytes(), nil
	}
	if err != nil {
		return nil, namingFile(vc.setup.File, err)
	}
	next, err := patchSetupText(raw, out)
	if err != nil {
		return nil, err
	}
	if _, err := compile.ValidateSetupContent(vc.setup.File, vc.setup.Name, s.modelPath(), vc.date, next, map[string][]string{}); err != nil {
		return nil, err
	}
	return next, nil
}

// valuationValue is a value sent for a row in the file's type: a number
// typed as text read through the one parser, "" blank (nil).
func valuationValue(h valuationHome, v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	if text, ok := v.(string); ok && strings.TrimSpace(text) == "" {
		return nil, nil
	}
	// (IP2d) A value of parts (a share or an amount): each part given a
	// number read through the one parser, none given blank.
	if m, ok := v.(map[string]any); ok && len(h.Parts) > 0 {
		out := map[string]any{}
		for _, part := range h.Parts {
			x, err := valuationValue(valuationHome{Label: h.Label + ": " + part.Label, Kind: vkNumber}, m[part.Value])
			if err != nil {
				return nil, err
			}
			if x != nil {
				out[part.Value] = x
			}
		}
		if len(out) == 0 {
			return nil, nil
		}
		return out, nil
	}
	switch h.Kind {
	case vkNumber, vkRate:
		switch x := v.(type) {
		case float64:
			return x, nil
		case string:
			f, err := yamlx.ParseFinite(strings.TrimSpace(x))
			if err != nil {
				return nil, fmt.Errorf("%s: %s is not a finite number", h.Label, x)
			}
			return f, nil
		}
	case vkInteger:
		switch x := v.(type) {
		case float64:
			if x == float64(int(x)) {
				return int(x), nil
			}
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil {
				return n, nil
			}
		}
		return nil, fmt.Errorf("%s must be a whole number", h.Label)
	case vkBool:
		if b, ok := v.(bool); ok {
			return b, nil
		}
	case vkChoice:
		// (UP1a) A two-way choice the file holds as a yes or no (its
		// options "true" and "false"): written as one.
		if b, ok := v.(bool); ok {
			return b, nil
		}
		if text := fmt.Sprint(v); (text == "true" || text == "false") && slices.ContainsFunc(h.Options, func(o choiceItem) bool { return o.Value == text }) {
			return text == "true", nil
		}
		return fmt.Sprint(v), nil
	case vkRatings:
		// A rating and its annual rate a line: each rate read through the
		// one parser, a line with no rating or no rate left out.
		m, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: a rate for each rating", h.Label)
		}
		out := map[string]any{}
		for k, x := range m {
			k = strings.TrimSpace(k)
			if k == "" || x == nil {
				continue
			}
			f, err := valuationValue(valuationHome{Label: h.Label + " for " + k, Kind: vkRate}, x)
			if err != nil {
				return nil, err
			}
			if f != nil {
				out[k] = f
			}
		}
		if len(out) == 0 {
			return nil, nil
		}
		return out, nil
	case vkEntities:
		list, ok := v.([]any)
		if !ok {
			return nil, fmt.Errorf("%s: a list of legal entities", h.Label)
		}
		out := []string{}
		for _, x := range list {
			out = append(out, fmt.Sprint(x))
		}
		return out, nil
	default:
		return fmt.Sprint(v), nil
	}
	return nil, fmt.Errorf("%s: %v is not a value it takes", h.Label, v)
}

// namingFile is a read failure of a valuation's file (or its rules file)
// said with the file's name, the one thing a page names (the project rules:
// a file that cannot be found or read): the engine's own message where it
// names the file already.
func namingFile(path string, err error) error {
	if err == nil || strings.Contains(err.Error(), filepath.Base(path)) {
		return err
	}
	return fmt.Errorf("%s cannot be read: %w", filepath.Base(path), err)
}

// settingDefault is the default a basis declares for a setting (its
// plan's default:), nil for none.
func settingDefault(p *plan.Plan, name string) any {
	if p == nil {
		return nil
	}
	for _, d := range p.Settings {
		if d.Name == name {
			return d.Default
		}
	}
	return nil
}

// baseRulesFiles are the basis's own rules files, applied before the
// valuation's SBA asset rules file (the plan's asset_overlay entries ahead
// of the setting naming the file), in order; none for no basis.
func (s *Server) baseRulesFiles(vc *valuationCtx) []string {
	var files []string
	if vc.plan == nil {
		return nil
	}
	for _, st := range vc.plan.Steps {
		if st.Run == nil {
			continue
		}
		at := slices.Index(st.Run.AssetOverlay, "setting."+sbaAssetRulesSetting)
		if at < 0 {
			continue
		}
		for _, f := range st.Run.AssetOverlay[:at] {
			if !strings.HasPrefix(f, "setting.") {
				files = append(files, f)
			}
		}
		break
	}
	return files
}

// baseRules are the asset rules the basis applies before the valuation's
// SBA asset rules file (the plan's asset_overlay entries ahead of the
// setting naming the file: EBS's overlays/sba.base.yaml), merged as the
// engine merges them (assets.MergeOverlays): a whole-replaced block
// (wholeRuleBlocks) the later file's whole, at its block's key; any other
// key leaf by leaf. Paths are made whole against the file naming them
// (assets.OverlayPathKeys). Nil when the basis applies none, or one cannot
// be read (its solve says why).
func (s *Server) baseRules(vc *valuationCtx) map[string]any {
	if vc.plan == nil {
		return nil
	}
	files := s.baseRulesFiles(vc)
	out := map[string]any{}
	for _, f := range files {
		raw, err := s.files().Read(f)
		if err != nil {
			return nil
		}
		var doc map[string]any
		if yamlx.Decode(raw, &doc) != nil {
			return nil
		}
		whole := func(path string, v any) any { return rulesPathsWhole(f, path, v) }
		var walk func(string, any)
		walk = func(key string, v any) {
			if key == ruleDefaults || key == ruleSpreads || key == ruleStrategy || key == ruleTemplates {
				out[key] = whole(key, v)
				return
			}
			if m, ok := v.(map[string]any); ok {
				for k, x := range m {
					walk(key+"."+k, x)
				}
				return
			}
			out[key] = whole(key, v)
		}
		for _, top := range []string{"replace", "cash"} {
			if v, ok := doc[top]; ok {
				walk(top, v)
			}
		}
	}
	return out
}

// rulesPathsWhole is a rules value with each path key (assets.
// OverlayPathKeys) under key made whole against file, the file naming it.
func rulesPathsWhole(file, key string, v any) any {
	if m, ok := v.(map[string]any); ok {
		out := map[string]any{}
		for k, x := range m {
			out[k] = rulesPathsWhole(file, key+"."+k, x)
		}
		return out
	}
	if p, ok := v.(string); ok && slices.Contains(assets.OverlayPathKeys, key) && p != "" && !filepath.IsAbs(p) {
		return yamlx.Rel(file, p)
	}
	return v
}

// settingMembers writes a per-member setting's values sent for each
// member (a block's or entity's own, nil to give none): each member's
// value checked as every value is (a value its row cannot take refuses the
// row's change alone, in plain words); nothing written when no member
// changes; a carried value written whole as the close's own entry.
func (sv *valuationSaving) settingMembers(h valuationHome, in string, byMember map[string]any) {
	var err error
	raw, from := settingValue(sv.vc, h)
	def, own := memberValues(raw, h.Per)
	changedAny, bad := false, false
	for m, v := range byMember {
		if v, err = valuationValue(h, v); err != nil {
			// (VP2d) The row's change refused alone, in plain words.
			*sv.refused = append(*sv.refused, valuationRefusal{Input: in, Text: uiMessage(err).Text})
			bad = true
			break
		}
		was, had := own[m]
		changedAny = changedAny || had != (v != nil) || (had && !sameMemberValue(was, v))
		if v == nil {
			delete(own, m)
		} else {
			own[m] = v
		}
	}
	// (VP2d) Each member as it was (its own value, or one carried from
	// an earlier close): nothing written, the file left as it is.
	if !changedAny || bad {
		return
	}
	key := memberGroupKey(h.Per)
	next := map[string]any{}
	if def != nil {
		next["default"] = def
	}
	if len(own) > 0 {
		next[key] = own
	}
	if len(next) == 0 {
		if h.PerClose && carriedBefore(sv.vc, h.Key) {
			// Every member blank on a close that would otherwise carry
			// an earlier entry's value: the close's own entry gives the
			// key with no member (key: {entities: {}}), which the
			// engine reads as this close's value, each member blank,
			// so the earlier value is not carried (D12).
			sv.setting(h, wholeValue{map[string]any{key: map[string]any{}}})
			return
		}
		sv.setting(h, nil)
		return
	}
	if from != "" && from != sv.vc.date {
		// A value the close carries from an earlier entry: the close's
		// own entry starts from it, written whole (the engine takes a
		// key of an entry whole, so the members not changed keep their
		// carried values).
		sv.setting(h, wholeValue{next})
		return
	}
	// A member left out of the map is removed from the file too.
	if m, wasMap := raw.(map[string]any); wasMap && !isPlainMap(m) {
		_, before := memberValues(raw, h.Per)
		for m := range before {
			if _, kept := own[m]; !kept {
				mm, _ := next[key].(map[string]any)
				if mm == nil {
					mm = map[string]any{}
					next[key] = mm
				}
				mm[m] = nil
			}
		}
	} else if raw != nil {
		// The file gives one plain value for every member: it becomes
		// the block form, the plain value kept as the default, written
		// whole in its place (patchLeaves' wholeValue).
		sv.setting(h, wholeValue{next})
		return
	}
	// (IP2d) A member's value of parts (a share or an amount) is written
	// whole: the part not given goes.
	if len(h.Parts) > 0 {
		if mm, ok := next[key].(map[string]any); ok {
			for m, v := range mm {
				if parts, ok := v.(map[string]any); ok {
					mm[m] = wholeValue{parts}
				}
			}
		}
	}
	sv.setting(h, next)
}
