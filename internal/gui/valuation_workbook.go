package gui

// A close's results workbook (VX): the valuation page's exhibits (Results,
// Cohorts, Disclosures, Analysis of change) as an Excel workbook, a tab
// each, written by the period at the end of every run and at sign-off
// (period.ExhibitWriter, reporting/period/exhibits.go). The figures and
// words are the page's own: the workbook reads the same compositions the
// page's answer does (valuationResultsOf, closePagesOf, valuationChangeOf)
// and lays them out (valuation_workbook_sheets.go); nothing is calculated
// here but the formulas a total is written as, each checked against the
// figure the page shows.

import (
	"bytes"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/internal/buildstamp"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// Workbooks builds closes' results workbooks: the builder both front ends
// hand the periods (period.Options.Exhibits). Version is the build's.
type Workbooks struct {
	Version string
	// Files is the disk the pages' compositions read (nil: the local disk).
	Files Files
}

// Workbook implements period.ExhibitWriter.
func (w Workbooks) Workbook(c period.ExhibitClose) ([]byte, error) {
	s := &Server{version: w.Version, fs: w.Files, model: c.Model}
	if s.version == "" {
		s.version = "dev"
	}
	d, err := s.workbookData(c)
	if err != nil || d == nil {
		return nil, err
	}
	wb := d.workbook()
	var b bytes.Buffer
	if err := wb.Write(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// exhibits hands the periods this server's workbook builder.
func (s *Server) exhibits() period.ExhibitWriter {
	return Workbooks{Version: s.version, Files: s.fs}
}

// workbookData is what a close's workbook shows: the valuation, the close,
// its status, and each exhibit as the page composes it.
type workbookData struct {
	vc        *valuationCtx
	date      string
	basis     string // the basis's label
	entities  []string
	prior     string // the prior close's words
	status    string
	engine    string // the build that ran it, in words
	started   string // when its run started (the run log's first line)
	notice    string // the unvetted note ("" for a vetted basis)
	results   *valuationResults
	views     []rollView // a roll-forward's Results, one per chooser entry
	cohorts   *cohortsPage
	disc      *disclosuresPage
	change    *valuationChange
	cohortCSV closeTable // the close's ifrs17_cohorts.csv (extra)
	vm20      closeTable // the close's vm20_reserves.csv (extra)
}

// rollView is a roll-forward's Results for one entry of its chooser: its
// words (the entity, then a block or treaty under it) and its tables.
type rollView struct {
	label string
	rf    *resultsRollForward
}

// workbookData reads the close c of the valuation: nil when the valuation
// has no basis with a Results summary.
func (s *Server) workbookData(c period.ExhibitClose) (*workbookData, error) {
	vc, err := s.valuationContext(c.Valuation)
	if err != nil {
		return nil, err
	}
	if _, ok := valuationResultsDecls[vc.regime]; !ok || vc.plan == nil {
		return nil, nil
	}
	idx, err := period.Scan(vc.setup.Periods)
	if err != nil {
		return nil, err
	}
	i := -1
	for k, e := range idx.Periods {
		if e.Date == c.Date {
			i = k
		}
	}
	if i < 0 {
		return nil, fmt.Errorf("the %s close is not among the valuation's closes", c.Date)
	}
	e := idx.Periods[i]
	vc.chosen = c.Date
	at := homeValuation{State: valNotRun, Status: "Not run"}
	s.valuationStatus(&at, vc, e)
	d := &workbookData{vc: vc, date: c.Date, basis: vc.plan.Label, entities: e.Entities}
	if d.basis == "" {
		d.basis = vc.regime
	}
	if on, text := reportingNotice(vc.plan); on {
		d.notice = text
	}
	d.prior = "First close"
	if e.Prior != "" && e.Prior != "none" {
		d.prior = e.Prior
		if e.PriorSigned == "" {
			d.prior += " (not signed off)"
		}
	}
	switch {
	case c.SignedBy != "":
		d.status = fmt.Sprintf(workbookSigned, c.SignedBy, c.SignedAt)
	case e.Failed > 0:
		d.status = fmt.Sprintf(workbookFailed, countWords(e.Failed, "calculation", "calculations"))
	default:
		d.status = workbookOpen
	}
	if f, err := period.Open(vc.setup, s.modelPath(), session.Options(s.version, nil, nil)); err == nil {
		if p, err := f.Get(c.Date); err == nil {
			d.engine = buildstamp.Words(p.Meta.Engine)
		}
	}
	if raw, err := s.files().Read(filepath.Join(e.Dir, period.RunLogFile)); err == nil {
		first, _, _ := strings.Cut(string(raw), "\n")
		if _, when, ok := strings.Cut(first, ", started "); ok {
			d.started = when
		}
	}
	inputs := s.closeInputsOf(vc, idx, i)
	if d.change, _, err = s.valuationChangeOf(vc, at, idx, i, inputs); err != nil {
		return nil, err
	}
	if d.results, err = s.valuationResultsOf(vc, at, idx, i); err != nil {
		return nil, err
	}
	if d.results != nil && d.results.RollForward != nil {
		if d.views, err = s.rollViews(vc, at, idx, i, d.results.RollForward.Choices); err != nil {
			return nil, err
		}
	}
	pages, err := s.closePagesOf(vc, at, idx, i)
	if err != nil {
		return nil, err
	}
	if pages != nil {
		d.cohorts, _ = pages[vsecCohorts].(*cohortsPage)
		d.disc, _ = pages[vsecDisclosures].(*disclosuresPage)
	}
	if decl, ok := closePagesDecls[vc.regime]; ok {
		if d.cohortCSV, err = s.readCloseTable(e.Dir, decl.cohorts); err != nil {
			return nil, err
		}
	}
	if decl := valuationResultsDecls[vc.regime]; decl.statement != nil {
		if d.vm20, err = s.readCloseTable(e.Dir, decl.statement.groups.file); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// rollViews are the roll-forward's Results for each entry of its chooser
// (choices: the entity, its blocks, then the treaties of reinsurance held
// under their quiet heading), each as the page shows it on that entry.
func (s *Server) rollViews(vc *valuationCtx, at homeValuation, idx *period.Index, i int, choices []resultsChoice) ([]rollView, error) {
	var out []rollView
	entity, held := "", ""
	for _, ch := range choices {
		switch {
		case ch.Heading:
			held = ch.Label
			continue
		case ch.Value == "":
			continue
		case !ch.Indent:
			entity, held = ch.Label, ""
		}
		q, err := url.ParseQuery(ch.Value)
		if err != nil {
			return nil, err
		}
		vc.view = q
		r, err := s.valuationResultsOf(vc, at, idx, i)
		vc.view = nil
		if err != nil {
			return nil, err
		}
		if r == nil || r.RollForward == nil {
			continue
		}
		label := ch.Label
		if ch.Indent {
			label = entity + " · " + ch.Label
			if held != "" {
				label = entity + " · " + held + " · " + ch.Label
			}
		}
		out = append(out, rollView{label: label, rf: r.RollForward})
	}
	return out, nil
}

// The workbook's words.
const (
	workbookTitle      = "Actuarigo valuation results"
	workbookOpen       = "Open, not signed off"
	workbookSigned     = "Signed off by %s at %s"
	workbookFailed     = "Open, not signed off; %s failed, so some figures are not calculated"
	workbookOverLimit  = "This tab is not written: %s."
	workbookNotDrawn   = "Not shown for this close."
	workbookOutBy      = "%s, %s: the figures it is made of come to %s, not %s (out by %s), so it is written as the figure itself."
	workbookCohortsCSV = "Every amount by cohort, as the close's %s holds it"
	workbookVM20Head   = "VM-20 reserves by block and group, summed from the close's %s"
)
