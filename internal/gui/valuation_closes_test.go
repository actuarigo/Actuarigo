package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/xlsx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// closesOf is GET /api/valuation's closes for name on close ("" the
// current close), decoded; nil with none.
func closesOf(t *testing.T, s *Server, name, close string) *valuationCloses {
	t.Helper()
	path := "/api/valuation?name=" + name
	if close != "" {
		path += "&close=" + close
	}
	page := reportingOK(t, s, "GET", path, nil)
	if page["closes"] == nil {
		return nil
	}
	raw, _ := json.Marshal(page["closes"])
	var c valuationCloses
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	return &c
}

// waitJob waits for the job going on to end (a Check's verify too).
func waitJob(t *testing.T, s *Server) valuationRunEnd {
	t.Helper()
	deadline := time.Now().Add(5 * time.Minute)
	for {
		var st valuationRunEnd
		if err := json.Unmarshal(s.call("GET", "/api/run/status", nil).Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		if st.Started && !st.Running {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatal("the job did not end")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// ebsFolder is the EBS fixture valuation name's closes folder.
func ebsFolder(t *testing.T, dir, name string) *period.Folder {
	t.Helper()
	return ebsFolderOf(t, dir, name, "test")
}

// ebsFolderOf is ebsFolder with the engine of version.
func ebsFolderOf(t *testing.T, dir, name, version string) *period.Folder {
	t.Helper()
	model := filepath.Join(dir, "projection.yaml")
	st, err := projection.LoadSettings(model)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(st, name)
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, model, session.Options(version, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// footOf is the closes' foot without its workbook's path, which every
// close that ran has (VX3; TestValuationWorkbookEBS checks it).
func footOf(c *valuationCloses) closeFoot {
	f := c.Foot
	f.Workbook = ""
	return f
}

// signVia signs a close through the route the page calls.
func signVia(t *testing.T, s *Server, name, date, by string) {
	t.Helper()
	reportingOK(t, s, "POST", "/api/reporting/periods/"+date+"/sign?valuation="+name, map[string]string{"by": by})
}

// today is a date as the strip writes one the engine recorded now.
func today() string { return time.Now().Format(time.DateOnly) }

// The strip on the EBS fixture through one close's life: none, no strip;
// a close made, one cell not run with a dash, the foot New close… and Run;
// run, ran and not signed off with its total as Results writes the
// technical provisions, Sign off… offered with its dialog (no name used
// yet); signed through the route with a name, signed off by that name
// today, the foot Check and Re-open… and the run's refusal in Run's place,
// Home "Signed off" with New close… instead of Run, the name kept for
// next time; Check says the close is as it was signed; a save to the
// valuation's file after signing leaves Verify passing.
func TestValuationClosesOneClose(t *testing.T) {
	s, dir := valuationServer(t, false)
	if c := closesOf(t, s, "ebs", ""); c != nil {
		t.Fatalf("no close, a strip: %+v", c)
	}
	ebsCloseMade(t, dir, "ebs")
	c := closesOf(t, s, "ebs", "")
	if c == nil || len(c.Cells) != 1 || c.Cells[0] != (closeCell{Date: "2026-01-31", State: closeNotRun, Total: resultsDash, Current: true, Chosen: true}) ||
		c.First != 0 || c.Show != 4 || c.Chosen != "2026-01-31" || c.Current != "2026-01-31" {
		t.Fatalf("one close made: %+v", c)
	}
	if c.Foot != (closeFoot{NewClose: true, Run: true}) || c.Sign != nil || c.Reopen != nil || c.Unsigned != nil {
		t.Fatalf("the foot of a close not run: %+v", c)
	}
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	r := resultsOf(t, s, "ebs")
	tp := resultsLineOf(t, r, "total", "reinsurer_a").Cells[3]
	c = closesOf(t, s, "ebs", "")
	if !strings.HasPrefix(c.Cells[0].State, "Ran 20") || !strings.HasSuffix(c.Cells[0].State, ", not signed off") || c.Cells[0].Total != tp.Text || tp.Text != reinsurance.FormatMoney(*tp.Value) {
		t.Fatalf("run, the cell: %+v, Results' total %+v", c.Cells[0], tp)
	}
	if footOf(c) != (closeFoot{NewClose: true, Run: true, Sign: true}) || c.Sign == nil || c.Sign.Value != "" || c.Sign.Title != "Sign off · 2026-01-31 close" || c.Sign.Sentence != signSentence {
		t.Fatalf("run, the foot: %+v %+v", c.Foot, c.Sign)
	}
	signVia(t, s, "ebs", "2026-01-31", "Z. Tester")
	c = closesOf(t, s, "ebs", "")
	if c.Cells[0].State != "Signed off by Z. Tester on "+today() || c.Cells[0].Total != tp.Text {
		t.Fatalf("signed, the cell: %+v", c.Cells[0])
	}
	if footOf(c) != (closeFoot{NewClose: true, Check: true, Reopen: true, Sentence: "The 2026-01-31 close is signed off, so its results stay as they are."}) || c.Reopen == nil ||
		c.Reopen.Sentence != "The 2026-01-31 close can be run again, and it will need signing off again." {
		t.Fatalf("signed, the foot: %+v %+v", c.Foot, c.Reopen)
	}
	row := valuationHomeRow(t, s, "ebs")
	if row["state"] != valSignedOff || row["status"] != "Signed off" || row["new_close"] != "#/valuation/ebs/results?new_close=1" || row["new_close_label"] != newCloseLink || row["headline"] == nil {
		t.Fatalf("Home, signed: %v", row)
	}
	if s.prefs.SignedBy != "Z. Tester" {
		t.Fatalf("the name kept: %q", s.prefs.SignedBy)
	}
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if page["signed_note"] != "The 2026-01-31 close is signed off. Changes here apply from the next close." {
		t.Fatalf("the inputs' line: %v", page["signed_note"])
	}
	// The dated values are read only, every other group is not.
	var dated, other int
	for _, sec := range page["sections"].([]any) {
		for _, g := range sec.(map[string]any)["groups"].([]any) {
			g := g.(map[string]any)
			ro, _ := g["read_only"].(bool)
			isDated := strings.HasSuffix(g["heading"].(string), " at 2026-01-31")
			if ro != isDated {
				t.Errorf("group %q read only %v", g["heading"], ro)
			}
			if isDated {
				dated++
			} else {
				other++
			}
		}
	}
	if dated == 0 || other == 0 {
		t.Fatalf("dated groups %d, others %d", dated, other)
	}
	// Check.
	reportingOK(t, s, "POST", "/api/reporting/periods/2026-01-31/verify?valuation=ebs", map[string]any{})
	if end := waitJob(t, s); end.Error != "" || end.Name != "Check the 2026-01-31 close" || end.ResultHref != "#/valuation/ebs/results?close=2026-01-31" {
		t.Fatalf("Check: %+v", end)
	}
	if c = closesOf(t, s, "ebs", ""); c.Check != "The 2026-01-31 close is as it was signed." {
		t.Fatalf("Check's line: %q", c.Check)
	}
	// A save to the valuation's file after signing: the signed close
	// stays as it was.
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:coc_rate": 0.05}})
	if _, err := ebsFolderOf(t, dir, "ebs", s.version).Verify(context.Background(), "2026-01-31"); err != nil {
		t.Fatalf("Verify after a save: %v", err)
	}
	// The name last used fills Sign off… next time.
	reportingOK(t, s, "POST", "/api/valuation/close?name=ebs", map[string]any{"date": "2026-04-30"})
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the second close's run: %+v", end)
	}
	if c = closesOf(t, s, "ebs", ""); c.Sign == nil || c.Sign.Value != "Z. Tester" || c.Unsigned != nil {
		t.Fatalf("the second close: %+v %+v", c.Sign, c.Unsigned)
	}
}

// Two closes, the earlier not signed off: two cells; the current close's
// foot says why it cannot be signed and Results' note says the change is
// not shown, choosing the earlier close; chosen, the earlier close's
// Results are what Results showed when it was the current one, its foot
// Sign off… and neither New close… nor Run, and the rail's line stays on
// the current close.
func TestValuationClosesEarlierUnsigned(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	was := resultsOf(t, s, "ebs")
	wasPage := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	reportingOK(t, s, "POST", "/api/valuation/close?name=ebs", map[string]any{"date": "2026-04-30"})
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the second run: %+v", end)
	}
	c := closesOf(t, s, "ebs", "")
	if len(c.Cells) != 2 || c.Cells[0].Date != "2026-01-31" || c.Cells[1].Date != "2026-04-30" || !c.Cells[1].Chosen || c.Cells[0].Chosen {
		t.Fatalf("two closes: %+v", c.Cells)
	}
	if footOf(c) != (closeFoot{NewClose: true, Run: true, Sentence: "The 2026-01-31 close is not signed off yet. Sign it off first."}) || c.Sign != nil {
		t.Fatalf("the current close's foot: %+v", c.Foot)
	}
	if c.Unsigned == nil || *c.Unsigned != (closeNote{Text: "The 2026-01-31 close is not signed off, so the change since then is not shown.", Date: "2026-01-31"}) {
		t.Fatalf("the note's line: %+v", c.Unsigned)
	}
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs&close=2026-01-31", nil)
	raw, _ := json.Marshal(page["results"])
	var earlier valuationResults
	if err := json.Unmarshal(raw, &earlier); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(earlier, was) {
		t.Fatalf("the earlier close's Results:\n%+v\nwhen it was current:\n%+v", earlier, was)
	}
	if subtitle(page) != subtitle(wasPage) {
		t.Errorf("the earlier close's subtitle %q, when current %q", subtitle(page), subtitle(wasPage))
	}
	if page["subtitle"] != "Bermuda EBS valuation · close 2026-04-30" {
		t.Errorf("the rail's line: %v", page["subtitle"])
	}
	c = closesOf(t, s, "ebs", "2026-01-31")
	if c.Chosen != "2026-01-31" || !c.Cells[0].Chosen || footOf(c) != (closeFoot{Sign: true}) || c.Unsigned != nil {
		t.Fatalf("the earlier close chosen: %+v", c)
	}
	// Signed: the current close's sentence and the note's line go.
	signVia(t, s, "ebs", "2026-01-31", "")
	c = closesOf(t, s, "ebs", "")
	if c.Cells[0].State != "Signed off on "+today() || c.Unsigned != nil {
		t.Fatalf("the earlier close signed with no name: %+v", c)
	}
	if footOf(c) != (closeFoot{NewClose: true, Run: true, Sentence: "The 2026-01-31 close changed after this one ran. Run this close again."}) {
		t.Fatalf("the current close after the earlier one signed: %+v", c.Foot)
	}
}

// subtitle is Results' line under its title on a page.
func subtitle(page map[string]any) string {
	for _, sec := range page["sections"].([]any) {
		if sec := sec.(map[string]any); sec["id"] == vsecResults {
			s, _ := sec["subtitle"].(string)
			return s
		}
	}
	return ""
}

// Six closes (made, not run): four shown, the current chosen at the right
// end (the first shown the third); the oldest chosen, the window starts
// at it.
func TestValuationClosesSix(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	dates := []string{"2026-01-31", "2026-02-28", "2026-03-31", "2026-04-30", "2026-05-31", "2026-06-30"}
	for _, d := range dates[1:] {
		reportingOK(t, s, "POST", "/api/valuation/close?name=ebs", map[string]any{"date": d})
	}
	c := closesOf(t, s, "ebs", "")
	var got []string
	for _, cell := range c.Cells {
		got = append(got, cell.Date)
		if cell.State != closeNotRun || cell.Total != resultsDash {
			t.Errorf("a close not run: %+v", cell)
		}
	}
	if !slices.Equal(got, dates) || c.First != 2 || c.Show != 4 || c.Earlier != "Earlier" || c.Later != "Later" || !c.Cells[5].Chosen {
		t.Fatalf("six closes: %v first %d show %d", got, c.First, c.Show)
	}
	if c = closesOf(t, s, "ebs", "2026-01-31"); c.First != 0 || !c.Cells[0].Chosen || c.Foot.NewClose || c.Foot.Run {
		t.Fatalf("the oldest chosen: first %d, foot %+v", c.First, c.Foot)
	}
	if c = closesOf(t, s, "ebs", "2026-04-30"); c.First != 2 {
		t.Fatalf("the fourth chosen: first %d", c.First)
	}
	if first := closesFirst(6, 1); first != 1 {
		t.Fatalf("the second of six: %d", first)
	}
}

// Signing through the route writes what the command line's period sign
// writes: the same files, byte for byte, but for the time and the name in
// period.yaml and the hash in SIGNED that covers it.
func TestValuationSignWritesWhatTheCommandLineWrites(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	closes := filepath.Join(dir, "reporting/periods")
	open := filepath.Join(closes, "2026-01-31.tmp")
	keep := filepath.Join(t.TempDir(), "open")
	if err := os.CopyFS(keep, os.DirFS(open)); err != nil {
		t.Fatal(err)
	}
	signVia(t, s, "ebs", "2026-01-31", "Through the page")
	byPage := readTree(t, filepath.Join(closes, "2026-01-31"))
	if err := os.RemoveAll(filepath.Join(closes, "2026-01-31")); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(open, os.DirFS(keep)); err != nil {
		t.Fatal(err)
	}
	// The command line's folder, with its workbook builder.
	model := filepath.Join(dir, "projection.yaml")
	st, err := projection.LoadSettings(model)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(st, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	options := session.Options(s.version, nil, nil)
	options.Exhibits = Workbooks{Version: s.version}
	f, err := period.Open(setup, model, options)
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Sign("On the command line"); err != nil {
		t.Fatal(err)
	}
	byCLI := readTree(t, filepath.Join(closes, "2026-01-31"))
	if !slices.Equal(slices.Sorted(maps.Keys(byPage)), slices.Sorted(maps.Keys(byCLI))) {
		t.Fatalf("the files: %v and %v", slices.Sorted(maps.Keys(byPage)), slices.Sorted(maps.Keys(byCLI)))
	}
	for name, a := range byPage {
		b := byCLI[name]
		switch name {
		case period.SignedFile, period.WorkbookName("ebs", "2026-01-31") + period.WorkbookSumSuffix:
			continue
		case period.WorkbookName("ebs", "2026-01-31"):
			// The same workbook but for the signer on its cover.
			a, b = signedCells(t, a, "Through the page"), signedCells(t, b, "On the command line")
		case period.PeriodFile:
			a, b = signedLines(a), signedLines(b)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("%s differs", name)
		}
	}
}

// signedCells is a signed workbook's cells as text, its cover's status
// (checked to name by) left out.
func signedCells(t *testing.T, raw []byte, by string) []byte {
	t.Helper()
	c, err := xlsx.ReadContents(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if st := coverValue(c, "Status"); !strings.HasPrefix(st, "Signed off by "+by+" at ") {
		t.Errorf("the signed workbook's status %q", st)
	}
	var out bytes.Buffer
	for _, sh := range c.Sheets {
		for _, x := range sh.Cells {
			if sh.Name == tabCover && strings.HasPrefix(x.Text, "Signed off by ") {
				continue
			}
			fmt.Fprintf(&out, "%s!%s %q %v %q\n", sh.Name, x.Ref, x.Text, x.Number, x.Formula)
		}
	}
	return out.Bytes()
}

// readTree is every file under dir by its path there.
func readTree(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		out[rel], err = os.ReadFile(path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// signedLines is period.yaml without its signed block's time and name.
func signedLines(raw []byte) []byte {
	var out []string
	for _, l := range strings.Split(string(raw), "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "at:") || strings.HasPrefix(t, "by:") {
			continue
		}
		out = append(out, l)
	}
	return []byte(strings.Join(out, "\n"))
}

// Re-open: the earlier of two signed closes, with a blank reason: the
// dialog named the later close beforehand; the reason recorded is "No
// reason given"; the later close keeps its sign-off on the disk and its
// cell, and Home, say it needs to run again; the re-opened close's cell
// says when and why.
func TestValuationReopen(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	signVia(t, s, "ebs", "2026-01-31", "A")
	reportingOK(t, s, "POST", "/api/valuation/close?name=ebs", map[string]any{"date": "2026-04-30"})
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the second run: %+v", end)
	}
	signVia(t, s, "ebs", "2026-04-30", "B")
	c := closesOf(t, s, "ebs", "2026-01-31")
	want := "The 2026-01-31 close can be run again, and it will need signing off again. The 2026-04-30 close was measured from it, so it will need to run again."
	if footOf(c) != (closeFoot{Check: true, Reopen: true}) || c.Reopen == nil || c.Reopen.Sentence != want || c.Reopen.Title != "Re-open · 2026-01-31 close" {
		t.Fatalf("the earlier signed close: %+v %+v", c.Foot, c.Reopen)
	}
	reportingOK(t, s, "POST", "/api/reporting/periods/2026-01-31/reopen?valuation=ebs", map[string]string{"reason": "  "})
	p, err := ebsFolder(t, dir, "ebs").Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(p.Meta.History); n != 1 || p.Meta.History[0].Reason != "No reason given" {
		t.Fatalf("the reason recorded: %+v", p.Meta.History)
	}
	if _, err := os.Stat(filepath.Join(dir, "reporting/periods/2026-04-30", period.SignedFile)); err != nil {
		t.Fatalf("the later close's sign-off: %v", err)
	}
	c = closesOf(t, s, "ebs", "")
	if c.Cells[0].State != "Re-opened on "+today()+": No reason given" || c.Cells[1].State != closeNeedsRerun {
		t.Fatalf("after the re-open: %+v", c.Cells)
	}
	if footOf(c) != (closeFoot{NewClose: true, Check: true, Reopen: true, Sentence: closeReopenToRun}) {
		t.Fatalf("the later close's foot: %+v", c.Foot)
	}
	row := valuationHomeRow(t, s, "ebs")
	if row["state"] != valOutOfDate || row["status"] != "Needs to run again · the 2026-01-31 close was re-opened after this one ran" {
		t.Fatalf("Home after the re-open: %v", row)
	}
	// The re-opened close, chosen: Run, and, run before, Sign off… again.
	if c = closesOf(t, s, "ebs", "2026-01-31"); footOf(c) != (closeFoot{Run: true, Sign: true}) {
		t.Fatalf("the re-opened close's foot: %+v", c.Foot)
	}
}

// Every sentence the strip, the foot, the dialogs and Check can show says
// "close", never VP D28's "period" or "reporting"; and the engine's own
// reasons a close cannot be signed and needs to run again come through
// worded.
func TestValuationClosesWords(t *testing.T) {
	sentences := []string{closeNotRun, closeRanUnsigned, closeSignedBy, closeSignedOn, closeReopened, closeNeedsRerun, closeEarlier, closeLater,
		closeNotCalculated, closeNotCalculatedFor, closeSeeResults, closePriorUnsigned, closePriorChanged, closeNotSignable, closeReopenToRun, closeUnsignedNote, closeSignedNote,
		signTitle, signLabel, signSmall, signSentence, signAction, reopenTitle, reopenLabel, reopenSmall, reopenExample, reopenSentence, reopenLaterOne,
		reopenLaterAll, reopenAction, dialogCancel, signedNoName, reopenNoReason, checkSame, checkDiffers, checkChanged, checkVersion, checkFailed, checkName,
		valuationRunSigned, statusSignedOff}
	for _, n := range rerunNotes {
		sentences = append(sentences, n.words)
	}
	reasons := []string{
		"Some results are unavailable. Update the inputs and run this period before signing.",
		"sign-off waits: the prior period 2026-01-31 is not signed: sign it off, then re-run this period on its close",
		"sign-off waits: the prior period 2026-01-31 has been re-opened or restated since this run: re-run this period",
		"/x/2026-01-31 exists: period 2026-01-31 was signed before; re-open it to restate",
	}
	for _, r := range reasons {
		text, _ := signRefusal(r)
		sentences = append(sentences, text)
	}
	for _, note := range []string{
		"run before 2026-01-31 was signed on this close: re-run it on the 2026-01-31 close",
		"signed on the 2026-01-31 close, which is re-opened: re-run it once 2026-01-31 is signed again",
		"its prior 2026-01-31 needs a re-run: re-run this period after it",
		"signed before 2026-01-31 was signed: re-run it on the 2026-01-31 close",
		"signed on the 2026-01-31 close that was later restated: re-run it on the restated close",
	} {
		w := rerunWords(note)
		if !strings.Contains(w, "2026-01-31 close") {
			t.Errorf("%q worded %q", note, w)
		}
		sentences = append(sentences, w)
	}
	for _, v := range valuationPageWords {
		sentences = append(sentences, v)
	}
	for _, x := range sentences {
		low := strings.ToLower(x)
		if strings.Contains(low, "period") || strings.Contains(low, "reporting") || strings.Contains(low, "re-run") {
			t.Errorf("%q", x)
		}
	}
	if got, link := signRefusal(reasons[0]); got != closeNotCalculated || !link {
		t.Errorf("results unavailable: %q %v", got, link)
	}
	w := newReportingWords(nil)
	for _, c := range []struct {
		v    *period.Verified
		err  error
		want string
	}{
		{&period.Verified{Differ: []string{"balances.csv", "requirements.yaml"}}, fmt.Errorf("period 2026-01-31 does not reproduce"), "The 2026-01-31 close is not as it was signed: the closing balances and what was not calculated differ."},
		{nil, fmt.Errorf("period 2026-01-31 has changed since sign-off: its files hash to x, its SIGNED says y"), "The 2026-01-31 close's files have changed since it was signed off."},
		{nil, fmt.Errorf("signed with actuarigo 0.1.0 (rev abc); this is actuarigo 0.2.0 (rev def): a re-run on a newer version is a new run, never the signed one"), "The 2026-01-31 close was signed off with actuarigo 0.1.0 (rev abc), so this version cannot check it."},
	} {
		if got, quiet := checkWords(w, "2026-01-31", c.v, c.err); got != c.want || !quiet {
			t.Errorf("Check's words: %q, want %q", got, c.want)
		}
	} // A failure of the check itself (CL5): the worded sentence, the
	// engine's reason with "period" said as "close".
	failed := fmt.Errorf("period 2026-01-31 was signed on the 2025-12-31 close as it was then (SIGNED x); that period has been re-opened or restated since: re-run and re-sign this period on the new close")
	if got, quiet := checkWords(w, "2026-01-31", nil, failed); quiet || !strings.HasPrefix(got, "The 2026-01-31 close could not be checked: ") || regexp.MustCompile(`(?i)\bperiods?\b`).MatchString(got) {
		t.Errorf("Check failing outright: %q (quiet %v)", got, quiet)
	}
}

// The US statutory fixture's strip: the close's total is the statutory
// reserve Home's headline adds up, written as Results writes amounts.
func TestValuationClosesUSStat(t *testing.T) {
	s, _ := usStatShort(t)
	usStatSave(t, s, map[string]any{"members": map[string]any{inSetCertfied: map[string]any{"a_wl/all_other": "marked"}}})
	if end := runValuationOf(t, s, "a_stat"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	vc, err := s.valuationContext("a_stat")
	if err != nil {
		t.Fatal(err)
	}
	idx, err := period.Scan(vc.setup.Periods)
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(vc.setup, s.modelPath(), session.Options(s.version, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.Get(idx.Periods[0].Date)
	if err != nil {
		t.Fatal(err)
	}
	total, ok := s.closeTotal(vc, p)
	if !ok {
		t.Fatal("no statutory reserve to total")
	}
	c := closesOf(t, s, "a_stat", "")
	if len(c.Cells) != 1 || c.Cells[0].Total != reinsurance.FormatMoney(total) || !strings.HasPrefix(c.Cells[0].State, "Ran ") || !c.Foot.Sign {
		t.Fatalf("the US statutory close: %+v, total %v", c, total)
	}
	if head := valuationHomeRow(t, s, "a_stat")["headline"]; head != "Statutory reserve "+amountText(total) {
		t.Fatalf("Home's headline %v, the total %v", head, total)
	}
}

// ACT-53: what stops sign-off is named in words. A requirement line the
// wording rule cannot read is said by its own words, without its basis or
// run lead and its node list, unless those words hold an engine id.
func TestUnreadRequirementNamed(t *testing.T) {
	w := newReportingWords(nil)
	w.regimes = map[string]string{"ebs": "Bermuda EBS", "us_stat": "US statutory"}
	for _, c := range []struct{ text, want string }{
		{"run: blocks deal_b and deal_7 are each valued on their own, but both count the same assets (segment fw_7): give each block its own assets: deficit not computed (ebs/standalone_deficits/entity=reinsurer_a)",
			"Blocks deal_b and deal_7 are each valued on their own, but both count the same assets (segment fw_7): give each block its own assets: deficit not computed"},
		{"ebs: a step reads ebs/x/block=a", unreadRequirementWords},
		{"ebs/bel_sba/block=a: internal error: index out of range\ngoroutine 7 [running]:\n\tsolve.go:1686", unreadRequirementWords},
		{"run: not computed: the first line\nand the second", unreadRequirementWords},
		{"\n", unreadRequirementWords},
		// A block a US statutory close does not value (ACT-353).
		{"us_stat: not computed: Block fda is not valued: its line fda credits the asset portfolio's earned rate, and a US statutory close does not value such a line",
			"Block fda is not valued: its line fda credits the asset portfolio's earned rate, and a US statutory close does not value such a line"},
	} {
		if got := w.unreadWords(c.text); got != c.want {
			t.Errorf("%q\n got %q\nwant %q", c.text, got, c.want)
		}
	}
	_, causes := w.closeCauses([]period.RequirementEntry{{Category: "open", Text: "run: not computed: the shared account is unknown (ebs/close)"}})
	if len(causes) != 1 || causes[0].text != "The shared account is unknown" {
		t.Errorf("causes %+v", causes)
	}
}
