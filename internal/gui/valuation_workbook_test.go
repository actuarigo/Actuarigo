package gui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/xlsx"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// closeBook is the results workbook of the close of date (open or signed)
// under closes, read back, and its path.
func closeBook(t *testing.T, closes, valuation, date string) (*xlsx.Contents, string) {
	t.Helper()
	for _, d := range []string{date, date + ".tmp"} {
		path := filepath.Join(closes, d, period.WorkbookName(valuation, date))
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		sum, err := os.ReadFile(path + period.WorkbookSumSuffix)
		h := sha256.Sum256(raw)
		if err != nil || string(sum) != hex.EncodeToString(h[:])+"  "+filepath.Base(path)+"\n" {
			t.Errorf("%s: its sum file %q: %v", path, sum, err)
		}
		c, err := xlsx.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return c, path
	}
	t.Fatalf("no workbook for the %s close of %s in %s", date, valuation, closes)
	return nil, ""
}

// sheetOf is the workbook's sheet name.
func sheetOf(t *testing.T, c *xlsx.Contents, name string) *xlsx.SheetContents {
	t.Helper()
	sh := c.Sheet(name)
	if sh == nil {
		var names []string
		for _, s := range c.Sheets {
			names = append(names, s.Name)
		}
		t.Fatalf("no sheet %q: %v", name, names)
	}
	return sh
}

func sheetNames(c *xlsx.Contents) []string {
	var out []string
	for _, s := range c.Sheets {
		out = append(out, s.Name)
	}
	return out
}

// coverValue is the cover's value for key.
func coverValue(c *xlsx.Contents, key string) string {
	cover := c.Sheet(tabCover)
	for _, cell := range cover.Cells {
		if cell.Text == key && strings.HasPrefix(cell.Ref, "A") {
			if v, ok := cover.Cell("B" + cell.Ref[1:]); ok {
				return v.Text
			}
		}
	}
	return ""
}

// hasAmount says whether the sheet holds the amount v.
func hasAmount(sh *xlsx.SheetContents, v float64) bool {
	return slices.ContainsFunc(sh.Cells, func(c xlsx.CellContents) bool {
		return c.IsNum && math.Abs(c.Number-v) <= 1e-9*math.Max(1, math.Abs(v))
	})
}

// hasText says whether the sheet holds a cell of the text.
func hasText(sh *xlsx.SheetContents, text string) bool {
	return slices.ContainsFunc(sh.Cells, func(c xlsx.CellContents) bool { return c.Text == text })
}

// linesOnSheet checks that every amount and every word of the page's lines
// is on the sheet.
func linesOnSheet(t *testing.T, sh *xlsx.SheetContents, lines []resultsLine) {
	t.Helper()
	for _, l := range lines {
		if !hasText(sh, l.Label) {
			t.Errorf("%s: no line %q", sh.Name, l.Label)
		}
		for _, c := range l.Cells {
			switch {
			case c.Value != nil:
				if !hasAmount(sh, *c.Value) {
					t.Errorf("%s: %s's %s (%v) is not on the sheet", sh.Name, l.Label, c.Text, *c.Value)
				}
			case c.Text != "":
				if !hasText(sh, c.Text) {
					t.Errorf("%s: %s's %q is not on the sheet", sh.Name, l.Label, c.Text)
				}
			}
		}
	}
}

// headsCarryNote checks the unvetted note on the cover and at the head of
// every tab.
func headsCarryNote(t *testing.T, c *xlsx.Contents) {
	t.Helper()
	if note := coverValue(c, "Note"); !strings.HasPrefix(note, yamlx.UnvettedNote) {
		t.Errorf("the cover's note: %q", note)
	}
	for _, sh := range c.Sheets[1:] {
		if a3, _ := sh.Cell("A3"); !strings.HasPrefix(a3.Text, yamlx.UnvettedNote) {
			t.Errorf("%s: A3 is %q, not the unvetted note", sh.Name, a3.Text)
		}
	}
}

// formulasHold checks that every formula on the sheet has a figure as its
// cached value, and returns how many there are.
func formulasHold(t *testing.T, sh *xlsx.SheetContents) int {
	t.Helper()
	n := 0
	for _, c := range sh.Cells {
		if c.Formula != "" {
			n++
			if !c.IsNum {
				t.Errorf("%s!%s: a formula with no figure", sh.Name, c.Ref)
			}
		}
	}
	return n
}

// VX on EBS: the run writes the close's workbook (its sum beside it); the
// cover and every tab carry the unvetted note; the technical provisions,
// the scenarios and the analysis of change hold every figure and word the
// page shows, the totals and the amounts after each step as formulas; the
// binding scenario shaded; the sign-off's workbook says who signed; the
// builder gives the same bytes twice.
func TestValuationWorkbookEBS(t *testing.T) {
	s, dir := valuationServer(t, false)
	closes := filepath.Join(dir, "reporting", "periods")
	ebsCloseMade(t, dir, "ebs")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	c, path := closeBook(t, closes, "ebs", "2026-01-31")
	if want := []string{tabCover, tabTP, tabSBA, tabChange, tabNotes}; !slices.Equal(sheetNames(c), want) {
		t.Errorf("the tabs: %v, want %v", sheetNames(c), want)
	}
	headsCarryNote(t, c)
	if st := coverValue(c, "Status"); st != workbookOpen || coverValue(c, "Close") != "2026-01-31" || coverValue(c, "Basis") != "Bermuda EBS" || coverValue(c, "Prior close") != "First close" {
		t.Errorf("the cover: status %q, close %q, basis %q, prior %q", st, coverValue(c, "Close"), coverValue(c, "Basis"), coverValue(c, "Prior close"))
	}
	r := resultsOf(t, s, "ebs")
	tp := sheetOf(t, c, tabTP)
	linesOnSheet(t, tp, r.Lines)
	if n := formulasHold(t, tp); n == 0 {
		t.Error("no formula on the technical provisions")
	}
	total := resultsLineOf(t, r, "total", "reinsurer_a")
	for _, cell := range tp.Cells {
		if cell.IsNum && cell.Style == xlsx.TotalAmount && cell.Formula == "" {
			t.Errorf("%s: a total that is not a formula (the page's total is %+v)", cell.Ref, total.Cells)
		}
	}
	sba := sheetOf(t, c, tabSBA)
	for _, sc := range r.Scenarios {
		for _, row := range sc.Rows {
			if !hasText(sba, row.Name) || (row.Value != nil && !hasAmount(sba, *row.Value)) {
				t.Errorf("scenario %s is not on the sheet", row.Name)
			}
			if row.Binding {
				shaded := slices.ContainsFunc(sba.Cells, func(x xlsx.CellContents) bool {
					return x.Style == xlsx.ShadedAmount && row.Value != nil && x.Number == *row.Value
				})
				if !shaded {
					t.Errorf("the binding scenario %s is not shaded", row.Name)
				}
			}
		}
		if !hasText(sba, sc.Line) {
			t.Errorf("no line %q", sc.Line)
		}
	}
	if ch := sheetOf(t, c, tabChange); !hasText(ch, changeFirst) {
		t.Errorf("the first close's analysis of change: %+v", ch.Cells)
	}
	if notes := sheetOf(t, c, tabNotes); len(r.ThisRun) == 0 || !hasText(notes, r.ThisRun[0]) {
		t.Errorf("the notes: %v", r.ThisRun)
	}
	// The same close, built again: the same bytes as the run wrote.
	model := s.modelPath()
	one, err := Workbooks{Version: s.version}.Workbook(period.ExhibitClose{Model: model, Valuation: "ebs", Date: "2026-01-31", Dir: filepath.Dir(path)})
	if err != nil {
		t.Fatal(err)
	}
	two, _ := Workbooks{Version: s.version}.Workbook(period.ExhibitClose{Model: model, Valuation: "ebs", Date: "2026-01-31", Dir: filepath.Dir(path)})
	written, _ := os.ReadFile(path)
	if !bytes.Equal(one, two) || !bytes.Equal(one, written) {
		t.Errorf("not the same bytes: %d, %d, written %d", len(one), len(two), len(written))
	}

	// The page's foot names the workbook, and /api/open takes it (a close of
	// the open model's valuation), but no other workbook beside the model.
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs&section=results", nil)
	foot, _ := page["closes"].(map[string]any)["foot"].(map[string]any)
	if foot["workbook"] != path {
		t.Errorf("the foot's workbook %v, want %s", foot["workbook"], path)
	}
	var opened []string
	s.opener = func(p string) error { opened = append(opened, p); return nil }
	if rec := s.call("POST", "/api/open", map[string]string{"path": path}); rec.Code != 200 || len(opened) != 1 {
		t.Errorf("open the close's workbook: %d %s", rec.Code, rec.Body)
	}
	beside := filepath.Join(filepath.Dir(model), "beside.xlsx")
	os.WriteFile(beside, []byte("x"), 0o644)
	if rec := s.call("POST", "/api/open", map[string]string{"path": beside}); rec.Code != 400 {
		t.Errorf("a workbook beside the model: %d %s", rec.Code, rec.Body)
	}
	signVia(t, s, "ebs", "2026-01-31", "A")
	signed, _ := closeBook(t, closes, "ebs", "2026-01-31")
	if st := coverValue(signed, "Status"); !strings.HasPrefix(st, "Signed off by A at ") {
		t.Errorf("the signed close's status: %q", st)
	}
	reportingOK(t, s, "POST", "/api/valuation/close?name=ebs", map[string]any{"date": "2026-04-30"})
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the second run: %+v", end)
	}
	c, _ = closeBook(t, closes, "ebs", "2026-04-30")
	if coverValue(c, "Prior close") != "2026-01-31" {
		t.Errorf("the prior close: %q", coverValue(c, "Prior close"))
	}
	change, _ := changeOf(t, s, "ebs", "")
	if change == nil || change.Empty != "" || len(change.Views) == 0 {
		t.Fatalf("the change: %+v", change)
	}
	ch := sheetOf(t, c, tabChange)
	for _, v := range change.Views {
		linesOnSheet(t, ch, v.Lines)
		if !hasText(ch, v.Foot) {
			t.Errorf("no foot %q", v.Foot)
		}
	}
	if n := formulasHold(t, ch); n < len(change.Views[0].Lines)-1 {
		t.Errorf("%d formulas on the analysis of change", n)
	}
	for _, cell := range ch.Cells {
		if strings.HasPrefix(cell.Text, "Out by") || strings.Contains(cell.Text, "(out by") {
			t.Errorf("a figure out: %s", cell.Text)
		}
	}
}

// VX on US statutory: the statement's tables, each kind on its tab with
// every figure and word the page shows, the cells that set a group's
// reserve shaded; the alternative strategy's line; VM-20 by block, whose
// total is the entity's VM-20 reserve.
func TestValuationWorkbookUSStat(t *testing.T) {
	s, dir := usStatShort(t)
	usStatSave(t, s, map[string]any{"members": map[string]any{inSetCertfied: map[string]any{"a_wl/all_other": "marked"}}})
	if end := runValuationOf(t, s, "a_stat"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	c, _ := closeBook(t, filepath.Join(dir, "a", "closes"), "a_stat", "2026-01-31")
	for _, name := range []string{tabReserve, tabGroups, tabTests, tabAlternative, tabVM20Block} {
		sheetOf(t, c, name)
	}
	headsCarryNote(t, c)
	r := resultsOf(t, s, "a_stat")
	tabs := map[string]string{"reserve": tabReserve, "groups": tabGroups, "tests": tabTests}
	sets := 0
	for _, tb := range r.Tables {
		sh := sheetOf(t, c, tabs[tb.ID])
		linesOnSheet(t, sh, tb.Lines)
		for _, l := range tb.Lines {
			for _, x := range l.Cells {
				if x.Sets {
					sets++
				}
			}
		}
	}
	shaded := 0
	for _, sh := range c.Sheets {
		for _, x := range sh.Cells {
			if x.Style == xlsx.ShadedAmount || x.Style == xlsx.ShadedText {
				shaded++
			}
		}
	}
	if sets == 0 || shaded != sets {
		t.Errorf("%d cells set a result on the page, %d shaded", sets, shaded)
	}
	if res := sheetOf(t, c, tabReserve); formulasHold(t, res) == 0 {
		t.Error("no formula on the statutory reserve")
	}
	if alt := sheetOf(t, c, tabAlternative); !hasText(alt, r.Alternative) {
		t.Errorf("the alternative's line: %q", r.Alternative)
	}
	// The VM-20 reserve by block and group adds up to the entity's.
	vm20 := tableLine(t, tableOf(t, r, "reserve"), "a")
	block := sheetOf(t, c, tabVM20Block)
	if v := vm20.Cells[1].Value; v == nil || !slices.ContainsFunc(block.Cells, func(x xlsx.CellContents) bool {
		return x.IsNum && x.Formula != "" && math.Abs(x.Number-*v) < 0.01
	}) {
		t.Errorf("VM-20 by block has no total of %v", vm20.Cells[1].Text)
	}
}

// VX on IFRS 17: the result of the period and the roll-forward for every
// entry of the For chooser, the cohorts, each disclosure on its tab, every
// figure the pages show, each tab of amounts its rounded line; over the
// size limit the Cohorts tab says so and
// the cover names it.
func TestValuationWorkbookIFRS17(t *testing.T) {
	s, dir := ifrsTwoServer(t)
	closeRun(t, s, "dec_ifrs17", "2026-03-31")
	signClose(t, s, "dec_ifrs17", "2026-03-31")
	closeRun(t, s, "dec_ifrs17", "2026-06-30")
	closes := filepath.Join(dir, "valuations", "dec_closes")
	c, path := closeBook(t, closes, "dec_ifrs17", "2026-06-30")
	want := []string{tabCover, tabPeriod, tabRollForward, tabCohorts, tabReconcile, "Disc - Revenue", "Disc - New contracts", "Disc - CSM recognition", "Disc - Risk adjustment", tabNotes}
	if !slices.Equal(sheetNames(c), want) {
		t.Errorf("the tabs: %v, want %v", sheetNames(c), want)
	}
	headsCarryNote(t, c)
	first, _ := resultsAt(t, s, "dec_ifrs17", url.Values{})
	res, roll := sheetOf(t, c, tabPeriod), sheetOf(t, c, tabRollForward)
	views := 0
	for _, ch := range first.RollForward.Choices {
		if ch.Value == "" {
			continue
		}
		q, _ := url.ParseQuery(ch.Value)
		r, _ := resultsAt(t, s, "dec_ifrs17", q)
		linesOnSheet(t, res, r.RollForward.Period)
		linesOnSheet(t, roll, r.RollForward.Lines)
		views++
	}
	if views < 3 {
		t.Errorf("%d entries of the chooser", views)
	}
	if formulasHold(t, roll) == 0 || formulasHold(t, res) == 0 {
		t.Error("no formula on the roll-forward or the result of the period")
	}
	page := reportingOK(t, s, "GET", "/api/valuation?name=dec_ifrs17", nil)
	pages, _ := page["pages"].(map[string]any)
	var cohorts cohortsPage
	var disc disclosuresPage
	remarshal(t, pages[vsecCohorts], &cohorts)
	remarshal(t, pages[vsecDisclosures], &disc)
	co := sheetOf(t, c, tabCohorts)
	for _, l := range cohorts.Table.Lines {
		linesOnSheet(t, co, []resultsLine{l.resultsLine})
	}
	if !hasText(co, "fcf_current") {
		t.Error("the cohorts file's amounts are not on the Cohorts tab")
	}
	for _, v := range disc.Views {
		for _, tb := range v.Tables {
			linesOnSheet(t, sheetOf(t, c, discTabs[tb.ID]), tb.Lines)
		}
	}
	// Each tab of amounts says its rows and totals are rounded separately
	// (walk 3, audit 17); a tab of words only (the risk adjustment's) or
	// with no table at this close does not.
	amounts := map[string]bool{tabPeriod: true, tabRollForward: true, tabCohorts: true}
	for _, v := range disc.Views {
		for _, tb := range v.Tables {
			amounts[discTabs[tb.ID]] = amounts[discTabs[tb.ID]] || slices.Contains(tb.Numeric, true)
		}
	}
	if !amounts[tabReconcile] || amounts["Disc - Risk adjustment"] {
		t.Errorf("the tabs of amounts: %v", amounts)
	}
	for _, name := range want[1:] {
		if on := hasText(sheetOf(t, c, name), roundedLine); on != amounts[name] {
			t.Errorf("%s: the rounded line on the tab is %v", name, on)
		}
	}
	for _, sh := range c.Sheets {
		for _, x := range sh.Cells {
			if strings.Contains(x.Text, "(out by") {
				t.Errorf("%s: a figure out: %s", sh.Name, x.Text)
			}
		}
	}
	// Over the limit: the Cohorts tab's line, the cover's.
	defer func(n int) { exhibitCellLimit = n }(exhibitCellLimit)
	exhibitCellLimit = 50
	raw, err := Workbooks{Version: s.version}.Workbook(period.ExhibitClose{Model: s.modelPath(), Valuation: "dec_ifrs17", Date: "2026-06-30", Dir: filepath.Dir(path)})
	if err != nil {
		t.Fatal(err)
	}
	small, err := xlsx.ReadContents(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	over := sheetOf(t, small, tabCohorts)
	if !slices.ContainsFunc(over.Cells, func(x xlsx.CellContents) bool { return strings.Contains(x.Text, "is over the limit of 50") }) ||
		!strings.HasPrefix(coverValue(small, "Over the limit"), tabCohorts+": ") || hasText(over, "fcf_current") {
		t.Errorf("over the limit: %+v; cover %q", over.Cells, coverValue(small, "Over the limit"))
	}
}

// remarshal decodes a page's part (as JSON decoded it) into out.
func remarshal(t *testing.T, v any, out any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatal(err)
	}
}

// A total whose figures do not come to it is written as the figure, with
// the line saying by how much it is out; one that does is a formula.
func TestWorkbookTotalOut(t *testing.T) {
	d := &workbookData{vc: &valuationCtx{name: "v"}, basis: "B", date: "2026-01-31"}
	s := d.newSheet("T", "T")
	one, two, four := 1.0, 2.0, 4.0
	three := 3.0
	lines := []resultsLine{
		{Kind: "block", Label: "a", Cells: []resultsCell{resultsAmount(&one), resultsAmount(&one)}},
		{Kind: "block", Label: "b", Cells: []resultsCell{resultsAmount(&two), resultsAmount(&two)}},
		{Kind: "total", Label: "Total", Cells: []resultsCell{resultsAmount(&four), resultsAmount(&three)}},
	}
	g := s.table("T", []string{"Line", "X", "Y"}, nil, lines)
	g.totalsOfBlocks(g.amountCols(1))
	g.done()
	x, y := g.cell(2, 1), g.cell(2, 2)
	if x.Formula != "" || y.Formula != "SUM(C7:C8)" {
		t.Errorf("formulas: X %q, Y %q", x.Formula, y.Formula)
	}
	if len(g.outBy) != 1 || !strings.Contains(g.outBy[0], "Total, X: the figures it is made of come to 3.00, not 4.00 (out by 1.00)") {
		t.Errorf("the line: %v", g.outBy)
	}
}

// An "of which" line on a roll-forward's tab (the loss on onerous
// contracts recognized): its label indented under the line it is part of,
// label and amount alike plain (an item's), its amount in no formula, and the closing's sums over the
// lines that add only.
func TestWorkbookOfWhichLine(t *testing.T) {
	d := &workbookData{vc: &valuationCtx{name: "v"}, basis: "B", date: "2026-01-31"}
	s := d.newSheet("T", "T")
	amt := func(x float64) resultsCell { return resultsAmount(&x) }
	dash := resultsCell{Text: resultsDash}
	lines := []resultsLine{
		{Kind: "block", Name: "Opening", Label: "Opening", Cells: []resultsCell{amt(10), amt(1), amt(2), amt(13)}},
		{Kind: "block", Label: "Contracts initially recognized in the period", Cells: []resultsCell{amt(3), amt(2), amt(1), amt(6)}},
		{Kind: "quiet", Sub: true, Label: ifrs17RollForward.lossWords, Cells: []resultsCell{dash, dash, dash, amt(6)}},
		{Kind: "total", Name: "Closing", Label: "Closing", Cells: []resultsCell{amt(13), amt(3), amt(3), amt(19)}},
	}
	g := s.table("T", []string{"Step", "PV", "RA", "CSM", resultsTotal}, nil, lines)
	rollFormulas(g)
	if len(g.outBy) != 0 {
		t.Errorf("figures out: %v", g.outBy)
	}
	if c := g.cell(2, 0); c.Style != xlsx.ItemLabelIndent || c.Text != "Of which: loss component of the onerous contracts recognized" {
		t.Errorf("the of-which label: %+v", c)
	}
	if c := g.cell(2, 4); !c.IsNum || c.Formula != "" || c.Style != xlsx.Amount || c.Number != 6 {
		t.Errorf("the of-which amount: %+v", c)
	}
	sub := g.ref(2, 4)
	for ci := 1; ci <= 4; ci++ {
		c := g.cell(3, ci)
		if c.Formula == "" || strings.Contains(c.Formula, g.ref(2, ci)) {
			t.Errorf("the closing's column %d: formula %q (the of-which line %s)", ci, c.Formula, sub)
		}
	}
}
