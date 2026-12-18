package gui

// A valuation's closes on its Results (CL1a): the strip of its closes, the
// oldest on the left and the current on the right, each with its date, its
// state in words and its total; the close chosen in it (Results below shows
// that close, read from its own folder by valuationResultsAt); and the
// page's foot for the chosen close: New close… and Run for the current
// close, Run for a re-opened one, Sign off… for a close that has run and is not signed, Check and
// Re-open… for a signed one, or the one sentence saying why a close cannot
// be signed. Every state, date, total and sentence is the engine's, read
// back (period.Scan, SignAction, the close's period.yaml, Index.Later) and
// worded here; the page shows them. Nothing here signs, re-opens or checks:
// the routes in reporting.go do, when the user asks.

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// The strip's and the foot's words (VP D28: "close", never "period").
const (
	closeNotRun        = "Not run"
	closeRanUnsigned   = "Ran %s, not signed off"
	closeSignedBy      = "Signed off by %s on %s"
	closeSignedOn      = "Signed off on %s"
	closeReopened      = "Re-opened on %s: %s"
	closeNeedsRerun    = "Needs to run again"
	closeEarlier       = "Earlier"
	closeLater         = "Later"
	closeNotCalculated = "Some results were not calculated."
	// closeNotCalculatedFor names what was not calculated: each cause.
	closeNotCalculatedFor = "Some results were not calculated: %s."
	closeSeeResults       = "See Results"
	closePriorUnsigned    = "The %s close is not signed off yet. Sign it off first."
	closePriorChanged     = "The %s close changed after this one ran. Run this close again."
	closeNotSignable      = "This close cannot be signed off yet."
	closeReopenToRun      = "Re-open this close to run it again."
	closeRunReopened      = "Run the %s close again."      // Home's way on while an earlier close is re-opened (reopenedAdvice)
	closeSignReopened     = "Sign off the %s close again." // and once it has run again
	closeUnsignedNote     = "The %s close is not signed off, so the change since then is not shown."
	closeSignedNote       = "The %s close is signed off. Changes here apply from the next close."
	// closeWaitsNote is the note's line, and the status's why, for a close
	// whose run measured nothing while the earlier close is not signed off.
	closeWaitsNote = "The %s close must be signed off before this close can be measured."
	// The close dialogs.
	signTitle      = "Sign off · %s close"
	signLabel      = "Name to record"
	signSmall      = "May be left blank"
	signSentence   = "Signing off keeps this close's results and the inputs it read as they are. The next close measures its change from them."
	signAction     = "Sign off"
	reopenTitle    = "Re-open · %s close"
	reopenLabel    = "Reason"
	reopenSmall    = "May be left blank"
	reopenExample  = "For example: corrected in-force file"
	reopenSentence = "The %s close can be run again, and it will need signing off again."
	reopenLaterOne = "The %s close was measured from it, so it will need to run again."
	reopenLaterAll = "The %s closes were measured from it, so they will need to run again."
	reopenAction   = "Re-open"
	dialogCancel   = "Cancel"
	// What the handlers record for a blank: the engine needs a name to sign
	// and a reason to re-open (period.Sign, period.Reopen), the user is
	// asked for neither (nothing is required).
	signedNoName   = "No name given"
	reopenNoReason = "No reason given"
	// Check (Verify), in one line under the strip.
	checkSame    = "The %s close is as it was signed."
	checkDiffers = "The %s close is not as it was signed: %s %s."
	checkChanged = "The %s close's files have changed since it was signed off."
	checkVersion = "The %s close was signed off with %s, so this version cannot check it."
	checkFailed  = "The %s close could not be checked: %s"
	checkName    = "Check the %s close"
	// closesShown is how many closes the strip shows at once.
	closesShown = 4
)

// valuationCloses is GET /api/valuation's closes: the strip's cells (all
// of them, oldest first: the page shows Show of them from First, and steps
// by Earlier and Later), the close chosen and the current one, the foot for
// the chosen close, the line Check left under the strip, the note's line
// when the close before the current one is not signed off, and the two
// dialogs' words.
type valuationCloses struct {
	Cells    []closeCell  `json:"cells"`
	First    int          `json:"first"`
	Show     int          `json:"show"`
	Earlier  string       `json:"earlier"`
	Later    string       `json:"later"`
	Chosen   string       `json:"chosen"`
	Current  string       `json:"current"`
	Foot     closeFoot    `json:"foot"`
	Check    string       `json:"check,omitempty"`
	Unsigned *closeNote   `json:"unsigned,omitempty"`
	Sign     *closeDialog `json:"sign,omitempty"`
	Reopen   *closeDialog `json:"reopen,omitempty"`
	// Changed is, for a close with a close before it, the inputs that
	// differ between the two (CL1d): Results' What changed.
	Changed *closeInputs `json:"changed,omitempty"`
}

// closeCell is one close in the strip: its date, its state in words and
// its total as Results writes it (a dash with no complete run).
type closeCell struct {
	Date    string `json:"date"`
	State   string `json:"state"`
	Total   string `json:"total"`
	Current bool   `json:"current,omitempty"`
	Chosen  bool   `json:"chosen,omitempty"`
}

// closeFoot is what the page's foot offers for the chosen close, and the
// one sentence in place of what it cannot (with its link).
type closeFoot struct {
	NewClose bool   `json:"new_close,omitempty"`
	Run      bool   `json:"run,omitempty"`
	Sign     bool   `json:"sign,omitempty"`
	Check    bool   `json:"check,omitempty"`
	Reopen   bool   `json:"reopen,omitempty"`
	Sentence string `json:"sentence,omitempty"`
	Link     string `json:"link,omitempty"`
	Href     string `json:"href,omitempty"`
	// Workbook is the chosen close's results workbook (VX3), when its run
	// wrote one: Open in Excel and Show in folder.
	Workbook string `json:"workbook,omitempty"`
}

// closeNote is a line of Results' note that chooses a close; Plain, a
// sentence alone (closeWaitsNote), choosing nothing.
type closeNote struct {
	Text  string `json:"text"`
	Date  string `json:"date"`
	Plain bool   `json:"plain,omitempty"`
}

// closeDialog is the words of Sign off… or Re-open…: its one field (the
// name last used, or an example), the sentence beneath and its buttons.
type closeDialog struct {
	Title       string `json:"title"`
	Label       string `json:"label"`
	Small       string `json:"small"`
	Value       string `json:"value,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	Sentence    string `json:"sentence"`
	Action      string `json:"action"`
	Cancel      string `json:"cancel"`
}

// chosenClose is the index of the close date names in idx, the current
// (last) close for "" or a date it does not hold.
func chosenClose(idx *period.Index, date string) int {
	for i, e := range idx.Periods {
		if e.Date == date {
			return i
		}
	}
	return len(idx.Periods) - 1
}

// closesFirst is the first close the strip shows: the latest window of
// closesShown that holds the chosen close.
func closesFirst(n, chosen int) int {
	if n <= closesShown {
		return 0
	}
	return min(n-closesShown, chosen)
}

// closeRan says whether a close has a complete run: run, and its run wrote
// its requirements, the run's last file (VP3a's rule).
func (s *Server) closeRan(e period.Entry) (time.Time, bool) {
	if e.State == period.StateDraft || e.State == period.StateInterrupted && e.Signed != "" {
		return time.Time{}, false
	}
	fi, err := s.files().Stat(filepath.Join(e.Dir, period.RequirementsFile))
	if err != nil {
		return time.Time{}, false
	}
	return fi.ModTime(), true
}

// closeDay is a time the engine recorded (period.yaml's UTC) as the pages
// write a date, local.
func closeDay(at string) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return at
	}
	return t.Local().Format(time.DateOnly)
}

// signedWords is a signed close's state: by whom and when ("Signed off on
// <date>" for a blank name, or the name the handler records for one).
func signedWords(sig *period.Signature) string {
	if sig == nil {
		return fmt.Sprintf(closeSignedOn, "")
	}
	by := strings.TrimSpace(sig.By)
	if by == "" || by == signedNoName {
		return fmt.Sprintf(closeSignedOn, closeDay(sig.At))
	}
	return fmt.Sprintf(closeSignedBy, by, closeDay(sig.At))
}

// closeStateWords is a close's state in the strip.
func (s *Server) closeStateWords(e period.Entry, p *period.Period) string {
	switch {
	case e.State == period.StateNeedsRerun:
		return closeNeedsRerun
	case e.State == period.StateSigned && p != nil:
		return signedWords(p.Meta.Signed)
	}
	// Signed before and open again (its re-opening's date and reason).
	if p != nil && p.Open() && len(p.Meta.History) > 0 {
		r := p.Meta.History[len(p.Meta.History)-1]
		return fmt.Sprintf(closeReopened, closeDay(r.At), r.Reason)
	}
	if at, ok := s.closeRan(e); ok {
		return fmt.Sprintf(closeRanUnsigned, ranAt(at))
	}
	return closeNotRun
}

// The engine's reasons a close cannot be signed (period.signReady, read
// through SignAction), each worded for the page (P10).
var (
	signWaitsPrior   = regexp.MustCompile(`the prior period (\S+) is not signed`)
	signWaitsChanged = regexp.MustCompile(`the prior period (\S+) has been re-opened or restated since this run`)
)

// signRefusal is why a close cannot be signed off, in the page's one
// sentence, and whether it is that something was not calculated (the
// sentence then links to Results).
func signRefusal(reason string) (string, bool) {
	switch {
	case signWaitsPrior.MatchString(reason):
		return fmt.Sprintf(closePriorUnsigned, signWaitsPrior.FindStringSubmatch(reason)[1]), false
	case signWaitsChanged.MatchString(reason):
		return fmt.Sprintf(closePriorChanged, signWaitsChanged.FindStringSubmatch(reason)[1]), false
	case strings.HasPrefix(reason, "Some results are unavailable"):
		return closeNotCalculated, true
	}
	return closeNotSignable, false
}

// notCalculatedNames is the foot's sentence naming each cause a close's run
// left not calculated, in the basis's words: "Some results were not
// calculated: <cause>; <cause>." "" when its requirements cannot be read or
// name none.
func notCalculatedNames(vc *valuationCtx, dir string) string {
	entries, err := closeEntries(dir)
	if err != nil {
		return ""
	}
	_, causes := vc.words.closeCauses(entries)
	var texts []string
	for _, c := range causes {
		if t := strings.TrimSuffix(strings.TrimSpace(c.text), "."); t != "" && !slices.Contains(texts, t) {
			texts = append(texts, t)
		}
	}
	if len(texts) == 0 {
		return ""
	}
	return fmt.Sprintf(closeNotCalculatedFor, strings.Join(texts, "; "))
}

// notesSayIt reports whether Results' note says what the close in dir
// left not calculated: a basis whose Results says every cause of the whole
// close (a roll-forward, IFRS 17) and has a note for at least one, the
// notes the run's count is of (wholeCloseNotes). Other bases: false.
func (s *Server) notesSayIt(vc *valuationCtx, dir string) bool {
	decl, ok := valuationResultsDecls[vc.regime]
	if !ok || decl.rollForward == nil || vc.words == nil {
		return false
	}
	entries, err := closeEntries(dir)
	if err != nil {
		return false
	}
	_, causes := vc.words.closeCauses(entries)
	return len(s.wholeCloseNotes(vc, causes)) > 0
}

// priorOnly is the earlier close's date when every requirement a close's
// run left open is that close not signed off (its opening waits for it),
// "" otherwise.
func priorOnly(dir string) string {
	entries, err := closeEntries(dir)
	if err != nil {
		return ""
	}
	date := ""
	for _, e := range entries {
		if e.Category == "information" {
			continue
		}
		c, _, _, ok := parseRequirement(e.Text)
		if e.Category != "open" || !ok || c.kind != "prior" {
			return ""
		}
		date = c.date
	}
	return date
}

// closeWaits is the earlier close's date when a close's complete run (p,
// its close) measured nothing because that close is not signed off: every
// requirement the run left open is its opening waiting for it (priorOnly)
// and it computed no headline value at all. "" otherwise (a basis whose
// close measures without its opening, Bermuda EBS, has its values).
func (s *Server) closeWaits(vc *valuationCtx, e period.Entry, p *period.Period) string {
	if p == nil || e.State != period.StateOpen || e.Prior == "" || e.Prior == "none" || e.PriorSigned != "" {
		return ""
	}
	if d := priorOnly(e.Dir); d == e.Prior {
		if s.closeMeasuredNothing(vc, p) {
			return d
		}
	}
	return ""
}

// valuationClosesOf is the strip, the chosen close's foot and the dialogs
// for the valuation's closes (idx, never empty), the close chosen the one
// at index chosen.
func (s *Server) valuationClosesOf(vc *valuationCtx, idx *period.Index, chosen int) (*valuationCloses, error) {
	f, err := period.Open(vc.setup, s.modelPath(), session.Options(s.version, nil, nil))
	if err != nil {
		return nil, err
	}
	n := len(idx.Periods)
	out := &valuationCloses{Show: closesShown, First: closesFirst(n, chosen), Earlier: closeEarlier, Later: closeLater,
		Chosen: idx.Periods[chosen].Date, Current: idx.Periods[n-1].Date}
	periods := make([]*period.Period, n)
	for i, e := range idx.Periods {
		p, err := f.Get(e.Date)
		if err != nil {
			p = nil // its state says what the index read
		}
		periods[i] = p
		cell := closeCell{Date: e.Date, State: s.closeStateWords(e, p), Total: resultsDash, Current: i == n-1, Chosen: i == chosen}
		if _, ran := s.closeRan(e); ran && p != nil {
			if v, ok := s.closeTotal(vc, p); ok {
				cell.Total = resultsAmount(&v).Text
			}
		}
		out.Cells = append(out.Cells, cell)
	}
	e, p := idx.Periods[chosen], periods[chosen]
	current := chosen == n-1
	// waits: the current close measured nothing for want of the earlier
	// close's sign-off; the note's one plain sentence says so, alone.
	waits := ""
	if current {
		waits = s.closeWaits(vc, e, p)
	}
	foot := &out.Foot
	foot.NewClose = current
	if p != nil {
		if w := p.WorkbookPath(); w != "" && s.files().Exists(w) {
			foot.Workbook = w
		}
	}
	switch {
	case e.Signed != "" && (e.State == period.StateSigned || e.State == period.StateNeedsRerun):
		// Signed off: Check and Re-open…; never run in place (Step 0: a
		// signed close that needs to run again is re-opened first).
		foot.Check, foot.Reopen = true, true
		switch {
		case e.State == period.StateNeedsRerun:
			foot.Sentence = closeReopenToRun
		case current:
			foot.Sentence = fmt.Sprintf(valuationRunSigned, e.Date)
		}
	default:
		// Run for the current close, and for a re-opened one: it runs
		// again where it is (an earlier close too; the closes measured
		// from it then need to run again on it).
		foot.Run = current || e.Signed == "" && e.Restated > 0
		if _, ran := s.closeRan(e); ran && p != nil {
			action, err := p.SignAction()
			if err != nil {
				return nil, err
			}
			if action.Available {
				foot.Sign = true
			} else {
				text, link := signRefusal(action.Reason)
				// What is not calculated is only the opening, waiting for
				// the earlier close's sign-off: that is the reason (or,
				// signed since, that this close runs again on it).
				if d := priorOnly(e.Dir); link && d != "" {
					if x, ok := idx.Get(d); ok {
						text, link = fmt.Sprintf(closePriorUnsigned, d), false
						if x.Signed != "" {
							text = fmt.Sprintf(closePriorChanged, d)
						}
					}
				}
				foot.Sentence = text
				if waits != "" || link && s.notesSayIt(vc, e.Dir) {
					// The page's one note already says it: that the earlier
					// close must be signed off first, or what was not
					// calculated, as the run's count does (walk 10): the foot
					// says nothing more.
					foot.Sentence, link = "", false
				}
				if link {
					// What stops sign-off, each cause named in words (ACT-53);
					// the link to Results only when none can be named.
					if named := notCalculatedNames(vc, e.Dir); named != "" {
						foot.Sentence = named
					} else {
						foot.Link, foot.Href = closeSeeResults, "#/valuation/"+vc.name+"/"+vsecResults+"?close="+e.Date
					}
				}
			}
		}
	}
	if foot.Sign {
		out.Sign = &closeDialog{Title: fmt.Sprintf(signTitle, e.Date), Label: signLabel, Small: signSmall, Value: s.prefs.SignedBy,
			Sentence: signSentence, Action: signAction, Cancel: dialogCancel}
	}
	if foot.Reopen {
		sentence := fmt.Sprintf(reopenSentence, e.Date)
		var later []string
		for _, l := range idx.Later(e.Date) {
			later = append(later, l.Date)
		}
		switch len(later) {
		case 0:
		case 1:
			sentence += " " + fmt.Sprintf(reopenLaterOne, later[0])
		default:
			sentence += " " + fmt.Sprintf(reopenLaterAll, joinAnd(later))
		}
		out.Reopen = &closeDialog{Title: fmt.Sprintf(reopenTitle, e.Date), Label: reopenLabel, Small: reopenSmall, Placeholder: reopenExample,
			Sentence: sentence, Action: reopenAction, Cancel: dialogCancel}
	}
	// The close before the current one not signed off: one line of
	// Results' note on the current close, choosing it.
	if current && n > 1 {
		prior := idx.Periods[n-2]
		if d := idx.Periods[n-1].Prior; d != "" && d != "none" {
			if x, ok := idx.Get(d); ok {
				prior = x
			}
		}
		if prior.Signed == "" {
			out.Unsigned = &closeNote{Text: fmt.Sprintf(closeUnsignedNote, prior.Date), Date: prior.Date}
			// Its run measured nothing for want of that sign-off: the one
			// plain sentence saying so, in the line's place.
			if waits != "" {
				out.Unsigned = &closeNote{Text: fmt.Sprintf(closeWaitsNote, waits), Date: waits, Plain: true}
			}
		}
	}
	out.Check = s.checkLine(vc.name, e.Date, e.Signed)
	return out, nil
}

// checkLine is the line the last Check of the valuation's close date left
// (its outcome, in words), "" while none has ended since. A Check speaks
// for the signature it compared: once the close is re-opened (no
// signature) or signed again (another one), its line is gone until the
// new signature's own Check.
func (s *Server) checkLine(name, date, signed string) string {
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	rs := &s.run
	if rs.running || rs.kind != "period_verify" || rs.valuation != name || rs.closeDate != date ||
		signed == "" || rs.closeSigned != signed {
		return ""
	}
	switch {
	case rs.resultSummary != "":
		return rs.resultSummary
	case rs.quietNote != "":
		return rs.quietNote
	case rs.err != "":
		return rs.err
	}
	return ""
}

// The engine's refusals to verify (period.Folder.Verify) that are no
// failure of the check: its files changed since it was signed, or it was
// signed with another version.
var (
	verifyChanged = regexp.MustCompile(`has changed since sign-off`)
	verifyVersion = regexp.MustCompile(`^signed with (.+); this is `)
)

// checkWords is what Check found, in one line: the close as it was signed,
// what differs (the results by their labels, the close's own files by what
// they are), or why it could not be checked; quiet is false only for a
// failure of the check itself.
func checkWords(w *reportingWords, date string, v *period.Verified, err error) (text string, quiet bool) {
	switch {
	case err == nil:
		return fmt.Sprintf(checkSame, date), true
	case v != nil && len(v.Differ) > 0:
		var parts []string
		for _, d := range v.Differ {
			if x := differWords(w, d); x != "" && !slices.Contains(parts, x) {
				parts = append(parts, x)
			}
		}
		verb := "differs"
		if len(parts) > 1 {
			verb = "differ"
		}
		return fmt.Sprintf(checkDiffers, date, joinAnd(parts), verb), true
	}
	// The engine's refusal tested for its kind (the text is never shown)
	// and its build read; anything else said through uiErr.
	msg := err.Error()
	switch {
	case verifyChanged.MatchString(msg):
		return fmt.Sprintf(checkChanged, date), true
	case verifyVersion.MatchString(msg):
		return fmt.Sprintf(checkVersion, date, verifyVersion.FindStringSubmatch(msg)[1]), true
	}
	// A failure of the check itself: the engine's reason in the page's
	// words, its "period" said as "close" (P10).
	return fmt.Sprintf(checkFailed, date, closeForPeriod(w.plain(uiErr(err)))), false
}

// periodWord is the engine's word "period" (plural too, either case).
var periodWord = regexp.MustCompile(`\b([Pp])eriod(s?)\b`)

// closeForPeriod is msg with each "period" said as "close" (P10).
func closeForPeriod(msg string) string {
	return periodWord.ReplaceAllStringFunc(msg, func(m string) string {
		word := "close"
		if m[0] == 'P' {
			word = "Close"
		}
		if strings.HasSuffix(m, "s") {
			word += "s"
		}
		return word
	})
}

// differWords is one file Verify found different, in words: a result by
// its step's label, the close's own files by what they are.
func differWords(w *reportingWords, d string) string {
	if rest, ok := strings.CutPrefix(d, "node "); ok {
		id, _, _ := strings.Cut(rest, ": ")
		return w.nodeTitle(id)
	}
	name, _, _ := strings.Cut(d, " ")
	switch name {
	case period.RequirementsFile:
		return "what was not calculated"
	case period.BalancesFile:
		return "the closing balances"
	case period.MovementsFile:
		return "the analysis of change"
	case period.CloseResultsFile:
		return "the results"
	case period.GroupsFile:
		return "the groups"
	}
	return "the results"
}

// reopenedBefore is the earliest re-opened close (open again after a
// sign-off) that the close cur is measured from, directly or through
// others: the close that runs again first, where its Results offers Run.
// False when there is none.
func reopenedBefore(idx *period.Index, cur period.Entry) (period.Entry, bool) {
	var found period.Entry
	ok := false
	seen := map[string]bool{}
	for d := cur.Prior; d != "" && d != "none" && !seen[d]; {
		seen[d] = true
		x, has := idx.Get(d)
		if !has {
			break
		}
		if x.Signed == "" && x.Restated > 0 {
			found, ok = x, true
		}
		d = x.Prior
	}
	return found, ok
}

// reopenedAdvice is Home's way on for a signed close that needs to run
// again while an earlier close it is measured from is re-opened: that
// close's Results and what its foot offers next, Run until it has run
// since its re-opening, then Sign off…. False when no earlier close is
// re-opened (the close itself is then re-opened to run it again).
func (s *Server) reopenedAdvice(vc *valuationCtx, f *period.Folder, cur period.Entry) (date, label string, ok bool) {
	idx, err := period.Scan(vc.setup.Periods)
	if err != nil {
		return "", "", false
	}
	x, ok := reopenedBefore(idx, cur)
	if !ok {
		return "", "", false
	}
	label = fmt.Sprintf(closeRunReopened, x.Date)
	if p, err := f.Get(x.Date); err == nil && len(p.Meta.History) > 0 {
		at, errAt := time.Parse(time.RFC3339, p.Meta.History[len(p.Meta.History)-1].At)
		if ran, done := s.closeRan(x); done && errAt == nil && ran.After(at) {
			label = fmt.Sprintf(closeSignReopened, x.Date)
		}
	}
	return x.Date, label, true
}

// The engine's notes on a close that needs a re-run (period.Index's
// needsRerun), each the earlier close's date and what happened to it.
var rerunNotes = []struct {
	re    *regexp.Regexp
	words string
}{
	{regexp.MustCompile(`^run before (\S+) was signed`), "the %s close was signed off after this one ran"},
	{regexp.MustCompile(`^signed on the (\S+) close, which is re-opened`), "the %s close was re-opened after this one ran"},
	{regexp.MustCompile(`^its prior (\S+) needs a re-run`), "the %s close needs to run again"},
	{regexp.MustCompile(`^signed before (\S+) was signed`), "the %s close was signed off after this one ran"},
	{regexp.MustCompile(`^signed on the (\S+) close that was later restated`), "the %s close changed after this one ran"},
}

// rerunWords is why a close needs to run again, in words (P10: never the
// engine's "period" or "re-run").
func rerunWords(note string) string {
	for _, n := range rerunNotes {
		if m := n.re.FindStringSubmatch(note); m != nil {
			return fmt.Sprintf(n.words, m[1])
		}
	}
	return strings.ToLower(closeNeedsRerun[:1]) + closeNeedsRerun[1:]
}

// signedInputs is, while the current close is signed off (CL1a, P6), the
// line at the head of each input section and its dated values (the
// groups headed "at <date>": the close's at_close entry and its curves)
// shown read only; everything else stays editable and saves as today.
func (s *Server) signedInputs(vc *valuationCtx, idx *period.Index, out *valuationPage) {
	if idx == nil || len(idx.Periods) == 0 {
		return
	}
	cur := idx.Periods[len(idx.Periods)-1]
	if cur.Signed == "" || cur.Date != vc.date {
		return
	}
	out.SignedNote = fmt.Sprintf(closeSignedNote, cur.Date)
	dated := " at " + vc.date
	mark := func(groups []valuationGroup) {
		for i := range groups {
			if strings.HasSuffix(groups[i].Heading, dated) {
				groups[i].ReadOnly = true
			}
		}
	}
	for i := range out.Sections {
		mark(out.Sections[i].Groups)
		for j := range out.Sections[i].Subs {
			mark(out.Sections[i].Subs[j].Groups)
		}
	}
}
