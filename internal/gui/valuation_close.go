package gui

// New close… (VP2b, D10, D11): the dialog on a valuation's Methodology
// asks one thing, the new close's valuation date, pre-filled with the next
// month end when the last two closes are a month apart, else the next
// quarter end. POST /api/valuation/close?name=… checks a date (dry) or
// makes the close through the engine's own path (period.Folder.New, which
// carries the last close's entries forward: a close reads the latest
// earlier entry, EB2a P3). A date that already has a close, is not after
// the last or is not a month end is answered in words (problem), never an
// error: the dialog says it and its button does nothing.

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// The dialog's words.
const (
	actionNewClose = "new_close"
	newCloseLink   = "New close…"
	newCloseTitle  = "New close · %s"
	newCloseLabel  = "Valuation date"
	newCloseSmall  = "The last close was %s"
	newCloseCreate = "Create close"

	closeNotADate = "Type the date as year-month-day, such as %s."
	closeExample  = "2026-09-30" // the example where no close gives one
	closeNotMonth = "%s is not a month end. A close is on the last day of a month."
	closeTaken    = "There is already a close on %s."
	closeNotAfter = "%s is not after the last close, %s."
)

// valuationNewClose is the New close… dialog's words and its date.
type valuationNewClose struct {
	Title    string `json:"title"`
	Label    string `json:"label"`
	Small    string `json:"small"`
	Date     string `json:"date"`
	Sentence string `json:"sentence"`
	Create   string `json:"create"`
}

// closeDates are the valuation's closes by date, in order.
func closeDates(vc *valuationCtx) []string {
	idx, err := period.Scan(vc.setup.Periods)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range idx.Periods {
		out = append(out, e.Date)
	}
	slices.Sort(out)
	return out
}

// closeHistory are the closes the page has shown, in order: the
// valuation's closes, after its own first valuation date where that is
// earlier than the first of them (before a first close the page's close
// is that date, period.PageCloseDate, and the next close follows on from
// it). No model's date is read (PJ1a).
func closeHistory(vc *valuationCtx) []string {
	closes := closeDates(vc)
	first := vc.setup.FirstDate
	if first == "" || len(closes) > 0 && first >= closes[0] {
		return closes
	}
	return append([]string{first}, closes...)
}

// newCloseOf is the dialog for the valuation's current close (vc.date).
// With no close and no valuation date of the model's own, no date is said
// and the box starts blank.
func newCloseOf(vc *valuationCtx, rows []placedRow) *valuationNewClose {
	out := &valuationNewClose{Title: fmt.Sprintf(newCloseTitle, valuationLabel(vc.name, vc.regime)), Label: newCloseLabel, Create: newCloseCreate}
	if d := shownDate(vc.date); d != "" {
		out.Small, out.Date, out.Sentence = fmt.Sprintf(newCloseSmall, d), nextCloseDate(closeHistory(vc), d), newCloseSentence(vc.regime, d, rows)
	}
	return out
}

// newCloseSentence reads the basis's carried rows. Published scenario
// files have their own dates and start blank (uncarryDatedSets).
func newCloseSentence(basis, date string, rows []placedRow) string {
	var carries []string
	datedFiles := false
	for _, h := range valuationHomesFor(basis) {
		if h.Expand != nil && !slices.ContainsFunc(rows, func(row placedRow) bool { return homeID(row.home) == homeID(h) }) {
			continue
		}
		if w := h.ShowWhen; w != nil {
			value := ""
			for _, row := range rows {
				if row.row.Input == w.Input && row.row.Value != nil {
					value = fmt.Sprint(row.row.Value)
					break
				}
			}
			if !slices.Contains(w.Values, value) {
				continue
			}
		}
		if h.CloseCarry != "" && !slices.Contains(carries, h.CloseCarry) {
			carries = append(carries, h.CloseCarry)
		}
		datedFiles = datedFiles || h.Kind == vkDatedScenarios
	}
	var parts []string
	if n := len(carries); n > 0 {
		what := carries[0]
		replace := "Replace it for the new date."
		if n > 1 {
			what = strings.Join(carries[:n-1], ", ") + " and " + carries[n-1]
			replace = "Replace them for the new date."
		}
		parts = append(parts, fmt.Sprintf("The new close starts with the %s close's %s. %s", date, what, replace))
	}
	if datedFiles {
		parts = append(parts, "The scenario files start blank.")
	}
	return strings.Join(append(parts, fmt.Sprintf("The %s close and its results are kept.", date)), " ")
}

// monthEnd is the last day of the month n months after t's.
func monthEnd(t time.Time, n int) time.Time {
	return time.Date(t.Year(), t.Month()+time.Month(n)+1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
}

// nextCloseDate is the new close's pre-filled date (D11): the month end
// after last when the last two closes are a month apart, else the next
// quarter end (March, June, September, December) after it.
func nextCloseDate(closes []string, last string) string {
	l, err := time.Parse(time.DateOnly, last)
	if err != nil {
		return ""
	}
	if n := len(closes); n >= 2 {
		a, errA := time.Parse(time.DateOnly, closes[n-2])
		b, errB := time.Parse(time.DateOnly, closes[n-1])
		if errA == nil && errB == nil && monthEnd(a, 1).Equal(b) {
			return monthEnd(l, 1).Format(time.DateOnly)
		}
	}
	for n := 1; ; n++ {
		if d := monthEnd(l, n); d.Month()%3 == 0 {
			return d.Format(time.DateOnly)
		}
	}
}

// closeProblem is why a new close cannot be made on date, in words; ""
// when it can.
func closeProblem(vc *valuationCtx, date string) string {
	d, err := time.Parse(time.DateOnly, strings.TrimSpace(date))
	if err != nil {
		example := nextCloseDate(closeHistory(vc), shownDate(vc.date))
		if example == "" {
			example = closeExample
		}
		return fmt.Sprintf(closeNotADate, example)
	}
	date = d.Format(time.DateOnly)
	if !monthEnd(d, 0).Equal(d) {
		return fmt.Sprintf(closeNotMonth, date)
	}
	if slices.Contains(closeDates(vc), date) {
		return fmt.Sprintf(closeTaken, date)
	}
	if date <= vc.date {
		return fmt.Sprintf(closeNotAfter, date, vc.date)
	}
	return ""
}

// newValuationClose is POST /api/valuation/close: {date, dry}. Its answer
// is {problem} when the date is refused or the request is dry, else the
// new close's {date}.
func (s *Server) newValuationClose(r *http.Request, vc *valuationCtx) (any, error) {
	req, err := decode[struct {
		Date string `json:"date"`
		Dry  bool   `json:"dry"`
	}](r)
	if err != nil {
		return nil, err
	}
	if problem := closeProblem(vc, req.Date); problem != "" || req.Dry {
		return map[string]any{"problem": problem}, nil
	}
	release, err := s.holdJob("A new close")
	if err != nil {
		return nil, err
	}
	defer release()
	date := strings.TrimSpace(req.Date)
	st, err := valuationModelSettings(s.modelPath())
	if err != nil {
		return nil, err
	}
	setup, err := period.LoadValuation(st, vc.name)
	if err != nil {
		return nil, namingFile(setup.File, err)
	}
	f, err := period.Open(setup, s.modelPath(), session.Options(s.version, nil, nil))
	if err != nil {
		return nil, err
	}
	// The last close is the new one's prior where it is a close of the
	// valuation's (not the model's own date before a first close).
	prior := "none"
	if slices.Contains(closeDates(vc), vc.date) {
		prior = vc.date
	}
	if _, err := f.New(period.Model{Projection: s.modelPath()}, date, prior); err != nil {
		// A file that cannot be found or read is the banner's (in red);
		// any other refusal is said in the dialog, in the page's words
		// (12-09 #4).
		var fe *yamlx.FileError
		if errors.As(err, &fe) {
			return nil, err
		}
		return map[string]any{"problem": uiErr(err)}, nil
	}
	if err := s.uncarryDatedSets(vc.name, date); err != nil { // UP2e: valuation_place_market.go
		return nil, err
	}
	return map[string]any{"date": date}, nil
}
