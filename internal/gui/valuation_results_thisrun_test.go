package gui

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// thisRunWords are words over no plan, with a model of four products,
// two blocks and two entities (one with a label).
func thisRunWords() *reportingWords {
	w := newReportingWords(nil)
	w.setModel(&projection.Settings{
		Lines: []projection.Line{{Name: "term_coins"}, {Name: "us_wl"}, {Name: "us_ulsg"}, {Name: "us_preneed"}},
		Structure: &projection.Structure{
			Entities: []projection.Entity{{Name: "dec_co"}, {Name: "us", Label: "US life company"}},
			Blocks:   []projection.Block{{Name: "deal_t", Entity: "dec_co"}, {Name: "us_wl", Entity: "us"}},
		},
	})
	return w
}

// A close's line led by the model's own product, block or legal entity
// keeps the lead, on every basis, each by the name its page shows (a
// product and a block as written, an entity by its label); a function's
// lead is still taken off; a line led by a member is never capitalized
// (ACT-5, ACT-7 E4 and E5).
func TestReportingWordsKeepMemberLead(t *testing.T) {
	w := thisRunWords()
	for in, want := range map[string]string{
		"term_coins: no actual premiums are given for the period.":         "term_coins: no actual premiums are given for the period.",
		"term_coins: 94.0% of policies are still in force at the horizon.": "term_coins: 94.0% of policies are still in force at the horizon.",
		"us_wl: 1 cohort was sorted as onerous by the test's load.":        "us_wl: 1 cohort was sorted as onerous by the test's load.",
		"dec_co: no mortality increase shock is given.":                    "dec_co: no mortality increase shock is given.",
		"us: no lapse increase shock is given.":                            "US life company: no lapse increase shock is given.",
		"deal_t: the block's line.":                                        "deal_t: the block's line.",
		"us_wl, us_ulsg: the entity states no fiscal year end.":            "us_wl, us_ulsg: the entity states no fiscal year end.",
		"us_wl (whole life): not covered by IFRS 17 in this version":       "us_wl (whole life): not covered by IFRS 17 in this version",
		"asset_split: the holdings are split.":                             "the holdings are split.",
		"unknown_name: the holdings are split.":                            "the holdings are split.",
	} {
		if got := w.plain(in); got != want {
			t.Errorf("%q reads %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"us_preneed is not valued under IFRS 17 (marked out of scope).": "us_preneed is not valued under IFRS 17 (marked out of scope).",
		"us_wl, us_ulsg: the entity states no fiscal year end.":         "us_wl, us_ulsg: the entity states no fiscal year end.",
		"contracts are recognized.":                                     "Contracts are recognized.",
		"other_name is a word.":                                         "Other_name is a word.",
	} {
		if got := w.lineStart(w.plain(in)); got != want {
			t.Errorf("%q starts %q, want %q", in, got, want)
		}
	}
	// Words with no model (a plan's alone) take every such lead off, as
	// before.
	if got := newReportingWords(nil).plain("term_coins: no actual premiums."); got != "no actual premiums." {
		t.Errorf("no model: %q", got)
	}
}

// thisRunCount is the count the run panel ended with.
var thisRunCount = regexp.MustCompile(`with (\d+) things? not calculated`)

// ACT-5, ACT-7 E1 and E3 on the mixed fixture: the second close run on
// the in-force files the first valued says so first, naming the products
// (and not a product whose file was replaced); the lines asking for an
// input come next, then the others; the lines the same at every close are
// said once, folded, never among the others; a line led by a product or
// an entity keeps it.
func TestIFRS17ThisRunOrderAndSameInforce(t *testing.T) {
	s, dir := ifrs17Server(t, nil)
	closeRun(t, s, "ifrs17", "2026-01-31")
	first, _ := resultsAt(t, s, "ifrs17", url.Values{})
	for _, l := range first.ThisRun {
		if strings.Contains(l, "same as at the") {
			t.Errorf("a first close says its in-force is an earlier close's: %q", l)
		}
	}
	signClose(t, s, "ifrs17", "2026-01-31")
	// term's in-force replaced by the next extract; the other three kept.
	raw, err := os.ReadFile(filepath.Join(dir, "inforce/2026-04-30/term.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "inforce/term.csv"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	closeRun(t, s, "ifrs17", "2026-04-30")
	r, _ := resultsAt(t, s, "ifrs17", url.Values{})
	want := "The in-force files of wl, spia and term_coins are the same as at the 2026-01-31 close, so this close values their contracts as they were at 2026-01-31."
	if len(r.ThisRun) == 0 || r.ThisRun[0] != want {
		t.Fatalf("This run's first line: %q", r.ThisRun)
	}
	action := ifrs17RollForward.action
	seenOther := false
	for _, l := range r.ThisRun[1:] {
		if action.MatchString(l) && seenOther {
			t.Errorf("a line asking for an input after the others: %q", l)
		}
		seenOther = seenOther || !action.MatchString(l)
		if ifrs17RollForward.standing.MatchString(l) {
			t.Errorf("a standing line among the others: %q", l)
		}
	}
	if r.ThisRunHeading != "This run" || r.ThisRunStandingHeading != "What is not covered (the same at every close)" {
		t.Errorf("the headings: %q %q", r.ThisRunHeading, r.ThisRunStandingHeading)
	}
	n := 0
	for _, l := range r.ThisRunStanding {
		if strings.HasPrefix(l, "Not covered by IFRS 17 in this version, for every product") {
			n++
		}
	}
	if n != 1 || !slices.Contains(r.ThisRunStanding, "wl (whole life): not covered by IFRS 17 in this version beyond the list for every product: The investment component is the cash value as projected, not a minimum repayable in every outcome. Continuation elections, new loans and loan repayments are not projected. Dividends are not separated from financial changes.") {
		t.Errorf("the standing lines: %q", r.ThisRunStanding)
	}
	for _, lead := range []string{"ifrs_co: no mortality increase shock is given"} {
		if !slices.ContainsFunc(r.ThisRun, func(l string) bool { return strings.HasPrefix(l, lead) }) {
			t.Errorf("no line led %q: %q", lead, r.ThisRun)
		}
	}
	// The amounts taken as expected are one note, among the lines asking
	// for an input: this close has no actuals file.
	const note = compile.IFRS17NoActualsText
	notes := 0
	for _, l := range r.ThisRun {
		if compile.IFRS17ExpectedNoteLine.MatchString(l) {
			notes++
			if l != note || !action.MatchString(l) {
				t.Errorf("the note on expected amounts: %q, want %q", l, note)
			}
		}
		if strings.Contains(l, ": no actual") && strings.Contains(l, "for the period") {
			t.Errorf("a product's own line on expected amounts: %q", l)
		}
	}
	if notes != 1 {
		t.Errorf("%d notes on expected amounts: %q", notes, r.ThisRun)
	}
	// The workbook's notes say the folded lines too, under their words.
	wb := (&workbookData{vc: &valuationCtx{name: "ifrs17"}, basis: "IFRS 17", date: "2026-04-30", results: &r}).notesTab()
	var text []string
	for _, row := range wb.x.Rows {
		for _, c := range row {
			text = append(text, c.Text)
		}
	}
	for _, l := range []string{want, r.ThisRunStandingHeading, r.ThisRunStanding[0]} {
		if !slices.Contains(text, l) {
			t.Errorf("the notes tab leaves out %q", l)
		}
	}
}

// ACT-5, ACT-7 E2 on the starter model: an IFRS 17 valuation of the US
// life company (us_ifrs17: the starter's own ifrs17 values the Bermuda
// entity) with nothing filled in but its three other products marked
// out of scope ends with the count of the notes Results shows; nothing
// about reinsurance held (the one treaty is on the out-of-scope term
// block) and no limitation of a product it does not value; the products
// it does not value said once, folded, by their names as written.
func TestIFRS17BlankRunNotesMatchCount(t *testing.T) {
	_, model := packagedStarter(t)
	s := serverOver(t, model, "config/projection.yaml")
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "name": "us_ifrs17", "basis": "ifrs17", "entities": []string{"us"}, "date": "2025-12-31"})
	file := filepath.Join(model, "config", "valuations", "us_ifrs17.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, "ifrs17:\n  lines:\n    us_preneed: {in_scope: false}\n    us_fda: {in_scope: false}\n    us_term: {in_scope: false}\n"...)
	if err := os.WriteFile(file, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	reportingOK(t, s, "POST", "/api/valuation/close?name=us_ifrs17", map[string]any{"date": "2025-12-31"})
	end := runValuationOf(t, s, "us_ifrs17")
	r, closes := resultsAt(t, s, "us_ifrs17", url.Values{})
	// The page's one note says what was not calculated: the foot adds no
	// second line on it.
	if closes == nil || closes.Foot.Sentence != "" || closes.Foot.Sign {
		t.Errorf("the foot: %+v", closes)
	}
	m := thisRunCount.FindStringSubmatch(end.DoneNote)
	if m == nil || m[1] != strconv.Itoa(len(r.Missing)) || len(r.Missing) == 0 {
		t.Fatalf("the run ends %q with %d notes: %+v", end.DoneNote, len(r.Missing), r.Missing)
	}
	all := append(append(slices.Clone(r.ThisRun), r.ThisRunStanding...), end.Log)
	for _, m := range r.Missing {
		all = append(all, m.Text)
	}
	for _, l := range all {
		for _, bad := range []string{"reinsurance held", "us_preneed (", "us_fda (", "us_term (", "Us_", "ifrs17_groups", "{result"} {
			if strings.Contains(l, bad) {
				t.Errorf("%q says %q", l, bad)
			}
		}
	}
	for _, p := range []string{"us_preneed", "us_fda", "us_term"} {
		if !slices.Contains(r.ThisRunStanding, p+" is not valued under IFRS 17 (marked out of scope).") {
			t.Errorf("%s not said once among the standing lines: %q", p, r.ThisRunStanding)
		}
	}
}
