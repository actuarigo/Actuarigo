package gui

import (
	"encoding/json"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// The tests below read the close's files on their own (fileRows, their
// own filtering and sums), never through the code under test.

// fileRows are a close file's rows by column (its # lines left out).
type fileRows []map[string]string

func readFileRows(t *testing.T, path string) fileRows {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := yamlx.NewCSVReader(f)
	r.Comment = '#'
	r.FieldsPerRecord = -1
	all, err := r.ReadAll()
	if err != nil || len(all) == 0 {
		t.Fatalf("%s: %v", path, err)
	}
	var out fileRows
	for _, rec := range all[1:] {
		m := map[string]string{}
		for i, c := range all[0] {
			if i < len(rec) {
				m[c] = rec[i]
			}
		}
		out = append(out, m)
	}
	return out
}

// with are the rows holding every value given.
func (rows fileRows) with(match map[string]string) fileRows {
	var out fileRows
next:
	for _, r := range rows {
		for k, v := range match {
			if r[k] != v {
				continue next
			}
		}
		out = append(out, r)
	}
	return out
}

// amount is a cell's number, 0 when blank.
func amount(t *testing.T, text string) float64 {
	t.Helper()
	if strings.TrimSpace(text) == "" {
		return 0
	}
	x, err := yamlx.ParseFinite(strings.TrimSpace(text))
	if err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	return x
}

// total is the columns added up over the rows.
func (rows fileRows) total(t *testing.T, cols ...string) float64 {
	t.Helper()
	sum := 0.0
	for _, r := range rows {
		for _, c := range cols {
			sum += amount(t, r[c])
		}
	}
	return sum
}

// closeFiles are a close's statement, reconciliation and cohorts files.
type closeFiles struct{ st, rec, co fileRows }

func readClose(t *testing.T, dir string) closeFiles {
	t.Helper()
	return closeFiles{readFileRows(t, filepath.Join(dir, "ifrs17_statement.csv")),
		readFileRows(t, filepath.Join(dir, "ifrs17_reconciliation.csv")),
		readFileRows(t, filepath.Join(dir, "ifrs17_cohorts.csv"))}
}

// copyInto copies the files of the repository's folder from into to.
func copyInto(t *testing.T, from, to string) {
	t.Helper()
	repo, _ := filepath.Abs("../..")
	if err := os.CopyFS(to, os.DirFS(filepath.Join(repo, from))); err != nil {
		t.Fatal(err)
	}
}

// replaceInFile replaces was by next in a file, failing when it is not there.
func replaceInFile(t *testing.T, file, was, next string) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), was) {
		t.Fatalf("%s no longer holds %q", file, was)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(raw), was, next, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// serverOver is a server whose run file names projection under root.
func serverOver(t *testing.T, root, projection string) *Server {
	t.Helper()
	run := filepath.Join(root, "run.yaml")
	if err := os.WriteFile(run, []byte("projection: "+projection+"\nnonforfeiture: none\nfinancials: none\nout: out\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s, err := New(run, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.OpenRunFile(run)
	return s
}

// ifrs17Server is a server over a copy of the mixed IFRS 17 fixture
// (testdata/reporting/ifrs17), its block deal_t's cohorts by whole block
// so both kinds of cohort label are seen; edit, given, changes the copy
// first: the server and the fixture's folder.
func ifrs17Server(t *testing.T, edit func(dir string)) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{"regimes", "testdata", "tables"} {
		copyInto(t, dir, filepath.Join(root, dir))
	}
	dir := filepath.Join(root, "testdata/reporting/ifrs17")
	replaceInFile(t, filepath.Join(dir, "valuations/ifrs17.yaml"), "ifrs17:\n  lines:", "ifrs17:\n  blocks:\n    deal_t: {cohorts_by: whole_block}\n  lines:")
	if edit != nil {
		edit(dir)
	}
	return serverOver(t, root, "testdata/reporting/ifrs17/projection.yaml"), dir
}

// ifrsTwoProjection is the two-entity model's file
// (testdata/reporting/ifrs17_two_entities holds none: its README).
const ifrsTwoProjection = `# TEST FIXTURE (IF5): the two-entity IFRS 17 model, written by the test. Made up.
valuation_date: 2026-03-31
horizon_years: 15
time_step: monthly
scenarios: {interest: ../../interest_scenarios.yaml, run: 1}
cash_flow_timing: 0.5
valuations:
  - {name: dec_ifrs17, file: valuations/dec.yaml}
  - {name: mar_ifrs17, file: valuations/mar.yaml}
structure: {entities: entities.yaml, blocks: blocks.yaml}
lines_of_business:
  - {name: term, product: term, inforce: inforce/term.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/term.yaml}
  - {name: wl, product: whole_life, inforce: inforce/wl.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/wl.yaml}
  - {name: term_coins, product: term, inforce: inforce/term_coins.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/term.yaml,
     reinsurance: reinsurance/coins_50.yaml, reserve_method: pv_cash_flows}
  - {name: term_m, product: term, inforce: inforce/term_m.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/term.yaml}
  - {name: spia_m, product: spia, inforce: inforce/spia_m.csv, inforce_layout: inforce/spia_layout.yaml, assumptions: assumptions/spia.yaml}
  - {name: wl_out, product: whole_life, inforce: inforce/wl_out.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/wl.yaml}
`

// ifrsTwoServer is a server over the two-entity fixture laid over the
// mixed fixture's assumptions, in-force layouts and treaty, as its README
// says: the server and the model's folder.
func ifrsTwoServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{"regimes", "testdata", "tables"} {
		copyInto(t, dir, filepath.Join(root, dir))
	}
	dir := filepath.Join(root, "testdata/reporting/ifrs17_two_entities")
	base := filepath.Join(root, "testdata/reporting/ifrs17")
	for _, rel := range []string{"assumptions/term.yaml", "assumptions/wl.yaml", "assumptions/spia.yaml", "inforce/life_layout.yaml", "inforce/spia_layout.yaml",
		"reinsurance/coins_50.yaml"} {
		raw, err := os.ReadFile(filepath.Join(base, rel))
		if err != nil {
			t.Fatal(err)
		}
		_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, rel), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(ifrsTwoProjection), 0o644); err != nil {
		t.Fatal(err)
	}
	return serverOver(t, root, "testdata/reporting/ifrs17_two_entities/projection.yaml"), dir
}

// closeRun makes the close of date on the valuation and runs it.
func closeRun(t *testing.T, s *Server, name, date string) {
	t.Helper()
	reportingOK(t, s, "POST", "/api/valuation/close?name="+name, map[string]any{"date": date})
	if end := runValuationOf(t, s, name); end.Error != "" {
		t.Fatalf("the %s close of %s: %+v", date, name, end)
	}
}

// signClose signs the close of date off.
func signClose(t *testing.T, s *Server, name, date string) {
	t.Helper()
	reportingOK(t, s, "POST", "/api/reporting/periods/"+date+"/sign?valuation="+name, map[string]string{"by": "Z. Tester"})
}

// closeDirOf is the close's folder: <date>.tmp while open, <date> once
// signed off.
func closeDirOf(t *testing.T, closes, date string) string {
	t.Helper()
	for _, d := range []string{date, date + ".tmp"} {
		p := filepath.Join(closes, d)
		if _, err := os.Stat(filepath.Join(p, "ifrs17_reconciliation.csv")); err == nil {
			return p
		}
	}
	t.Fatalf("no close folder for %s in %s", date, closes)
	return ""
}

// resultsAt is GET /api/valuation's results and closes strip for the
// query (close and the chooser's entity, block, cohort, treaty).
func resultsAt(t *testing.T, s *Server, name string, q url.Values) (valuationResults, *valuationCloses) {
	t.Helper()
	q.Set("name", name)
	page := reportingOK(t, s, "GET", "/api/valuation?"+q.Encode(), nil)
	raw, _ := json.Marshal(page["results"])
	var r valuationResults
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	var c *valuationCloses
	if page["closes"] != nil {
		raw, _ = json.Marshal(page["closes"])
		c = &valuationCloses{}
		if err := json.Unmarshal(raw, c); err != nil {
			t.Fatal(err)
		}
	}
	return r, c
}

// rollAt is the roll-forward Results shows on the valuation for the query.
func rollAt(t *testing.T, s *Server, name string, q url.Values) *resultsRollForward {
	t.Helper()
	r, _ := resultsAt(t, s, name, q)
	if r.Shape != "roll_forward" || r.RollForward == nil {
		t.Fatalf("Results of %s for %v: not a roll-forward: %+v", name, q, r)
	}
	return r.RollForward
}

func rollOf(t *testing.T, s *Server, q url.Values) *resultsRollForward {
	t.Helper()
	return rollAt(t, s, "ifrs17", q)
}

func choice(entity, block, cohort, treaty string) url.Values {
	q := url.Values{}
	for k, v := range map[string]string{"entity": entity, "block": block, "cohort": cohort, "treaty": treaty} {
		if v != "" {
			q.Set(k, v)
		}
	}
	return q
}

// labelsOf are the choices' labels.
func labelsOf(cs []resultsChoice) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Label)
	}
	return out
}

var rollColumns = []string{"Step", "Present value of future cash flows", "Risk adjustment", "Contractual service margin", "Total"}

// checkSteps checks the roll-forward's lines are the reconciliation's
// measurement components rows for the match, in the file's order, a step
// with no amount left out (walk 23; Opening and Closing always drawn),
// each label the file's in full words (walk 19), each column the file's
// amount (a dash for 0) and the Total their sum; contracts initially
// recognized, then (contracts issued) the "of which" line of the loss on
// onerous contracts, the row's Total in the file, beneath it, then the
// cash flows paid before the close on a row of their own, taken off the
// row's present value (walks 4 and 13); and the lines but the of-which
// one add to the closing.
func checkSteps(t *testing.T, rec fileRows, rf *resultsRollForward, match map[string]string) {
	t.Helper()
	match["table"] = "measurement components"
	rows := rec.with(match)
	if len(rows) == 0 {
		t.Fatalf("%v: no rows in the file", match)
	}
	if !slices.Equal(rf.Columns, rollColumns) {
		t.Fatalf("the columns: %v", rf.Columns)
	}
	cols := []string{"pv_future_cash_flows", "risk_adjustment", "csm"}
	i := 0
	next := func() resultsLine {
		t.Helper()
		if i >= len(rf.Lines) {
			t.Fatalf("%v: %d lines, more rows in the file: %+v", match, len(rf.Lines), rf.Lines)
		}
		i++
		return rf.Lines[i-1]
	}
	checkTotal := func(l resultsLine, vals []float64) {
		t.Helper()
		sum, moved := 0.0, false
		for _, v := range vals {
			sum, moved = sum+v, moved || v != 0
		}
		if last := l.Cells[3]; !moved && last.Text != "—" || moved && (last.Value == nil || math.Abs(*last.Value-sum) > 0.005) {
			t.Errorf("%v %q Total: %+v, the sum %v", match, l.Label, last, sum)
		}
	}
	checkCells := func(l resultsLine, vals []float64) {
		t.Helper()
		for j, want := range vals {
			got := l.Cells[j]
			if want == 0 {
				if got.Text != "—" {
					t.Errorf("%v %q %s: %q, want a dash", match, l.Label, cols[j], got.Text)
				}
			} else if got.Value == nil || math.Abs(*got.Value-want) > 1e-6 {
				t.Errorf("%v %q %s: %+v, want %v", match, l.Label, cols[j], got, want)
			}
		}
		checkTotal(l, vals)
	}
	for _, r := range rows {
		vals := make([]float64, len(cols))
		moved := false
		for j, col := range cols {
			vals[j] = amount(t, r[col])
			moved = moved || vals[j] != 0
		}
		if !moved && r["row"] != "Opening" && r["row"] != "Closing" {
			continue
		}
		l := next()
		if want := fullWords(r["row"]); l.Label != want || l.Name != r["row"] {
			t.Errorf("%v line %d: %q (%q), the file's %q in full %q", match, i, l.Label, l.Name, r["row"], want)
		}
		if strings.Contains(l.Label, "CSM") {
			t.Errorf("%v line %q: CSM not in full", match, l.Label)
		}
		if (r["row"] == "Closing") != (l.Kind == "total") {
			t.Errorf("%v line %q's kind %q", match, l.Label, l.Kind)
		}
		if r["row"] != "Contracts initially recognized in the period" {
			checkCells(l, vals)
			continue
		}
		loss := vals[0] + vals[1] + vals[2]
		shown := slices.Clone(vals)
		// The loss on onerous contracts: an "of which" line directly
		// beneath the row, before its cash flows paid before the close.
		if math.Abs(loss) >= 0.005 && match["coverage"] != "held" {
			q := next()
			if q.Kind != "quiet" || !q.Sub || q.Label != "Of which: loss component of the onerous contracts recognized" || q.Cells[3].Value == nil || math.Abs(*q.Cells[3].Value-loss) > 1e-6 {
				t.Errorf("%v: the loss on onerous contracts %+v, want %v", match, q, loss)
			}
		}
		if i < len(rf.Lines) && rf.Lines[i].Label == "Paid before the close" {
			b := next()
			before := -*b.Cells[0].Value
			if before == 0 || b.Small == "" || b.Cells[1].Text != "—" || b.Cells[2].Text != "—" {
				t.Errorf("%v: the cash flows before the close %+v", match, b)
			}
			shown[0] += before
			checkTotal(b, []float64{-before, 0, 0})
		}
		checkCells(l, shown)
	}
	if i != len(rf.Lines) {
		t.Errorf("%v: %d lines, %d from the file's rows: %+v", match, len(rf.Lines), i, rf.Lines)
	}
	// The lines but the quiet one add to the closing (each column).
	last := rf.Lines[len(rf.Lines)-1]
	for j := range 4 {
		sum := 0.0
		for _, l := range rf.Lines[:len(rf.Lines)-1] {
			if l.Kind != "quiet" && l.Cells[j].Value != nil {
				sum += *l.Cells[j].Value
			}
		}
		if c := last.Cells[j]; c.Value != nil && math.Abs(*c.Value-sum) > 0.01 || c.Value == nil && math.Abs(sum) > 0.01 {
			t.Errorf("%v column %d: the lines add to %v, the closing %+v", match, j, sum, c)
		}
	}
}

// checkPeriod checks the result of the period's lines, in order, are
// want's amounts (nil: a dash).
func checkPeriod(t *testing.T, where string, rf *resultsRollForward, labels []string, want []*float64) {
	t.Helper()
	if got := periodLabels(rf); !slices.Equal(got, labels) {
		t.Fatalf("%s: the result of the period's lines %v, want %v", where, got, labels)
	}
	for i, w := range want {
		c := rf.Period[i].Cells[0]
		if w == nil {
			if c.Text != "—" || c.Value != nil {
				t.Errorf("%s %q: %+v, want a dash", where, labels[i], c)
			}
		} else if c.Value == nil || math.Abs(*c.Value-*w) > 1e-6 {
			t.Errorf("%s %q: %+v, the files' %v", where, labels[i], c, *w)
		}
	}
}

func periodLabels(rf *resultsRollForward) []string {
	var out []string
	for _, l := range rf.Period {
		out = append(out, l.Label)
	}
	return out
}

func f64(x float64) *float64 { return &x }

const (
	revenue  = "Insurance revenue"
	expenses = "Insurance service expenses"
	service  = "Insurance service result"
	finance  = "Insurance finance income or expenses"
	ociWords = "Of which in other comprehensive income"
)

// issuedPeriod are the four lines of contracts issued over the rows (the
// statement's or the cohorts file's), the OCI line too where it is not 0;
// result is the rows' service result, or revenue less expenses where the
// rows have no such column (a cohort).
func issuedPeriod(t *testing.T, rows fileRows) ([]string, []*float64) {
	t.Helper()
	rev, exp := rows.total(t, "insurance_revenue"), rows.total(t, "insurance_service_expenses")
	res := rev - exp
	if _, ok := rows[0]["insurance_service_result"]; ok {
		res = rows.total(t, "insurance_service_result")
	}
	labels := []string{revenue, expenses, service, finance}
	want := []*float64{f64(rev), f64(exp), f64(res), f64(rows.total(t, "insurance_finance_expenses_profit_or_loss", "insurance_finance_expenses_oci"))}
	if oci := rows.total(t, "insurance_finance_expenses_oci"); oci != 0 {
		labels, want = append(labels, ociWords), append(want, f64(oci))
	}
	return labels, want
}

// userNames are the names the fixtures' users gave (entities, blocks,
// treaties, lines): the chooser shows them as given.
var userNames = regexp.MustCompile(`\b(?:ifrs_co|deal_t|coins_term_50|empty_b|dec_co|mar_co|dec_life|dec_deal|mar_life)\b`)

// checkRollWords checks every word of the roll-forward a user reads, the
// close's step names and cohort labels among them, names no engine key
// (a word with "_" or "." inside it, engineKey) and none of the words the
// overview's Terms leave out; the chooser's entries are the user's names.
func checkRollWords(t *testing.T, where string, rf *resultsRollForward) {
	t.Helper()
	words := append([]string{rf.For, rf.CohortWord, rf.Search, rf.PeriodHead, rf.PeriodLine, rf.Heading, rf.Empty, rf.Line}, rf.Columns...)
	words = append(words, periodLabels(rf)...)
	for _, l := range rf.Lines {
		words = append(words, l.Label, l.Small)
	}
	words = append(words, labelsOf(rf.Cohorts)...)
	for _, c := range rf.Choices {
		words = append(words, userNames.ReplaceAllString(c.Label, ""))
	}
	for _, w := range words {
		if k := engineKey.FindString(w); k != "" {
			t.Errorf("%s: %q names the engine key %s", where, w, k)
		}
		for _, bad := range []string{"group", "portfolio", "unit", "_"} {
			if strings.Contains(strings.ToLower(w), bad) {
				t.Errorf("%s: %q says %q", where, w, bad)
			}
		}
	}
}

// cohortsOf are a block's cohorts of contracts issued in the cohorts
// file, by label, in the file's order.
func cohortsOf(co fileRows, entity, block string) []string {
	var out []string
	for _, r := range co.with(map[string]string{"entity": entity, "block": block, "held": "no"}) {
		out = append(out, r["cohort"])
	}
	return out
}

// IP2a §4 and §7 on the API, the mixed fixture: before the first close
// is run Results says so; run, the chooser lists the entity, its two
// blocks and the treaty under Reinsurance held; the entity's, a block's,
// a cohort's and the treaty's result of the period and steps are the
// files' (read here on their own); a cohort's label in a block by product
// and in a block by whole block; the first close's cohorts started fresh,
// their result of the period dashes; no note at a first close; the
// headline on Home and in the strip. Then a second close with no actuals:
// the note says so, linking to Actuals; a cohort's four amounts; the
// choice holds when an earlier close is chosen, and a choice the close
// lacks falls back to the entity.
func TestIFRS17ResultsRollForward(t *testing.T) {
	s, dir := ifrs17Server(t, nil)
	closes := filepath.Join(dir, "valuations/closes")
	reportingOK(t, s, "POST", "/api/valuation/close?name=ifrs17", map[string]any{"date": "2026-01-31"})
	if r, _ := resultsAt(t, s, "ifrs17", url.Values{}); r.Empty == "" {
		t.Fatalf("Results before a run: %+v", r)
	}
	if end := runValuationOf(t, s, "ifrs17"); end.Error != "" {
		t.Fatalf("the first close's run: %+v", end)
	}
	f := readClose(t, closeDirOf(t, closes, "2026-01-31"))

	r, strip := resultsAt(t, s, "ifrs17", url.Values{})
	if r.Shape != "roll_forward" || r.RollForward == nil {
		t.Fatalf("Results: %+v", r)
	}
	if len(r.Missing) != 0 {
		t.Errorf("a first close's note: %+v", r.Missing)
	}
	rf := r.RollForward
	if got := labelsOf(rf.Choices); !slices.Equal(got, []string{"ifrs_co", "general", "deal_t", "Reinsurance held", "coins_term_50"}) {
		t.Fatalf("the chooser: %v", got)
	}
	if !rf.Choices[1].Indent || !rf.Choices[3].Heading || rf.Choices[3].Value != "" || rf.Chosen != "entity=ifrs_co" {
		t.Errorf("the chooser's shape: %+v, chosen %q", rf.Choices, rf.Chosen)
	}
	if rf.Cohorts != nil || rf.For != "For" || rf.PeriodHead != "Result of the period" || rf.Heading != "Liability for remaining coverage, from the prior close to this one" {
		t.Errorf("the entity's view: %+v", rf)
	}
	// The entity: its blocks' statement rows added up (the statement's
	// entity row holds no result of the period).
	issuedBlocks := f.st.with(map[string]string{"row": "block", "coverage": "issued", "entity": "ifrs_co"})
	if len(issuedBlocks) != 2 {
		t.Fatalf("the statement's issued block rows: %v", issuedBlocks)
	}
	labels, want := issuedPeriod(t, issuedBlocks)
	checkPeriod(t, "the entity", rf, labels, want)
	checkSteps(t, f.rec, rf, map[string]string{"level": "entity", "entity": "ifrs_co", "coverage": "issued"})
	checkRollWords(t, "the entity", rf)

	// The headline: the issued blocks' liabilities for remaining coverage
	// and incurred claims, on Home and in the strip (the fixture's value).
	head := issuedBlocks.total(t, "liability_for_remaining_coverage", "liability_for_incurred_claims")
	if amountText(head) != "1,996,596.77" {
		t.Errorf("the fixture's headline moved: %v", head)
	}
	if row := valuationHomeRow(t, s, "ifrs17"); row["headline"] != "Insurance contract liabilities 1,996,596.77" {
		t.Errorf("Home's headline: %v", row["headline"])
	}
	if strip == nil || len(strip.Cells) != 1 || strip.Cells[0].Total != "1,996,596.77" {
		t.Errorf("the strip: %+v", strip)
	}

	// A block by product: its four lines the statement's block row; its
	// cohorts, each the cohorts file's label.
	rf = rollOf(t, s, choice("ifrs_co", "general", "", ""))
	labels, want = issuedPeriod(t, f.st.with(map[string]string{"row": "block", "coverage": "issued", "block": "general"}))
	checkPeriod(t, "general", rf, labels, want)
	checkSteps(t, f.rec, rf, map[string]string{"level": "block", "entity": "ifrs_co", "block": "general", "coverage": "issued"})
	general, deal := cohortsOf(f.co, "ifrs_co", "general"), cohortsOf(f.co, "ifrs_co", "deal_t")
	if len(general) == 0 || len(deal) == 0 {
		t.Fatalf("the cohorts file: general %v, deal_t %v", general, deal)
	}
	if !slices.Contains(general, "Term life 2026 · Onerous") || !slices.Contains(deal, "2026 · Onerous") {
		t.Errorf("the cohorts' labels: general %v, deal_t %v", general, deal)
	}
	for _, r := range f.co.with(map[string]string{"block": "deal_t", "held": "no"}) {
		if r["product"] != "" {
			t.Errorf("deal_t by whole block: a cohort of a product %q", r["product"])
		}
	}
	if got := labelsOf(rf.Cohorts); !slices.Equal(got, append([]string{"All cohorts"}, general...)) || rf.CohortWord != "Cohort" || rf.Search != "Search" {
		t.Errorf("general's cohorts: %v", got)
	}
	checkRollWords(t, "general", rf)
	rf = rollOf(t, s, choice("ifrs_co", "deal_t", "", ""))
	if got := labelsOf(rf.Cohorts); !slices.Equal(got, append([]string{"All cohorts"}, deal...)) {
		t.Errorf("deal_t's cohorts: %v", got)
	}
	checkRollWords(t, "deal_t", rf)

	// A cohort at the first close: started fresh, its result of the
	// period dashes; its steps the reconciliation's cohort rows.
	label := general[0]
	cohort := f.co.with(map[string]string{"block": "general", "cohort": label})[0]
	rf = rollOf(t, s, choice("ifrs_co", "general", label, ""))
	if !strings.Contains(rf.Cohort, "cohort=") || rf.PeriodLine != "Started fresh at this close" {
		t.Errorf("the cohort %q: chosen %q, line %q", label, rf.Cohort, rf.PeriodLine)
	}
	checkPeriod(t, "a fresh cohort", rf, []string{revenue, expenses, service, finance}, []*float64{nil, nil, nil, nil})
	cohortMatch := func(r map[string]string) map[string]string {
		return map[string]string{"level": "cohort", "entity": "ifrs_co", "block": r["block"], "coverage": "issued",
			"product": r["product"], "issue_year": r["issue_year"], "profitability": r["profitability"]}
	}
	checkSteps(t, f.rec, rf, cohortMatch(cohort))
	if !slices.ContainsFunc(rf.Lines, func(l resultsLine) bool { return l.Label == "Cohorts started fresh at the first close" }) {
		t.Errorf("a first close's cohort has no fresh step: %+v", rf.Lines)
	}
	checkRollWords(t, "a fresh cohort", rf)

	// The treaty: its own headings and both lines, its steps the held rows.
	rf = rollOf(t, s, choice("ifrs_co", "", "", "coins_term_50"))
	if rf.Heading != "Reinsurance held for remaining coverage, from the prior close to this one" || rf.Chosen != "entity=ifrs_co&treaty=coins_term_50" || rf.Cohorts != nil {
		t.Errorf("the treaty's view: %+v", rf)
	}
	treaty := f.st.with(map[string]string{"row": "treaty", "block": "coins_term_50"})
	if len(treaty) != 1 {
		t.Fatalf("the statement's treaty rows: %v", treaty)
	}
	labels = []string{"Reinsurance result", "Finance income or expenses from reinsurance held"}
	want = []*float64{f64(treaty.total(t, "insurance_service_result")), f64(treaty.total(t, "insurance_finance_expenses_profit_or_loss", "insurance_finance_expenses_oci"))}
	if oci := treaty.total(t, "insurance_finance_expenses_oci"); oci != 0 {
		labels, want = append(labels, ociWords), append(want, f64(oci))
	}
	checkPeriod(t, "the treaty", rf, labels, want)
	checkSteps(t, f.rec, rf, map[string]string{"level": "treaty", "entity": "ifrs_co", "block": "coins_term_50", "coverage": "held"})
	checkRollWords(t, "the treaty", rf)

	// The second close: no actuals file, so the note says the cash flows
	// are taken as expected, linking to Actuals.
	signClose(t, s, "ifrs17", "2026-01-31")
	closeRun(t, s, "ifrs17", "2026-04-30")
	second := closeDirOf(t, closes, "2026-04-30")
	if _, err := os.Stat(filepath.Join(second, period.ActualsFile)); err == nil {
		t.Fatal("the second close has an actuals file")
	}
	g := readClose(t, second)
	r, _ = resultsAt(t, s, "ifrs17", choice("ifrs_co", "general", "", ""))
	note := resultsMissing{Text: "This close has no actuals file, so the cash flows of the period are taken as expected.", Href: "#/valuation/ifrs17/actuals", Link: "Actuals ›"}
	if !slices.Equal(r.Missing, []resultsMissing{note}) {
		t.Errorf("the second close's note: %+v", r.Missing)
	}
	// A close run before the one note (its requirements file says each
	// product's item taken as expected on its own line) has the note too.
	reqPath := filepath.Join(second, period.RequirementsFile)
	reqRaw, err := os.ReadFile(reqPath)
	if err != nil {
		t.Fatal(err)
	}
	oldLine := strconv.Quote(compile.IFRS17ExpectedAmountsText("term", "claims"))
	oldReq := strings.ReplaceAll(string(reqRaw), strconv.Quote(compile.IFRS17NoActualsText), oldLine)
	oldReq = strings.ReplaceAll(oldReq, compile.IFRS17NoActualsText, oldLine)
	if oldReq == string(reqRaw) {
		t.Fatalf("the second close's requirements do not say %q:\n%s", compile.IFRS17NoActualsText, reqRaw)
	}
	if err := os.WriteFile(reqPath, []byte(oldReq), 0o644); err != nil {
		t.Fatal(err)
	}
	if r, _ := resultsAt(t, s, "ifrs17", choice("ifrs_co", "general", "", "")); !slices.Equal(r.Missing, []resultsMissing{note}) {
		t.Errorf("a close with the per-product lines: the note %+v", r.Missing)
	}
	if err := os.WriteFile(reqPath, reqRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	checkSteps(t, g.rec, r.RollForward, map[string]string{"level": "block", "entity": "ifrs_co", "block": "general", "coverage": "issued"})
	if r.RollForward.Lines[0].Label != "Opening" {
		t.Errorf("the second close's first step: %q", r.RollForward.Lines[0].Label)
	}
	// A cohort with amounts of the period: its four lines the cohorts
	// file's (its service result its revenue less its expenses).
	cohort = g.co.with(map[string]string{"block": "general", "cohort": label})[0]
	rf = rollOf(t, s, choice("ifrs_co", "general", label, ""))
	labels, want = issuedPeriod(t, fileRows{cohort})
	if *want[0] == 0 || *want[1] == 0 {
		t.Fatalf("the cohort %q has no amounts of the period: %v", label, cohort)
	}
	checkPeriod(t, "a cohort", rf, labels, want)
	if rf.PeriodLine != "" {
		t.Errorf("a cohort with amounts: the line %q", rf.PeriodLine)
	}
	checkSteps(t, g.rec, rf, cohortMatch(cohort))
	checkRollWords(t, "a cohort at the second close", rf)

	// The earlier close chosen: the choice holds, its rows the first
	// close's, and no note.
	f = readClose(t, closeDirOf(t, closes, "2026-01-31"))
	q := choice("ifrs_co", "general", "", "")
	q.Set("close", "2026-01-31")
	r, _ = resultsAt(t, s, "ifrs17", q)
	if r.RollForward == nil || r.RollForward.Chosen != "block=general&entity=ifrs_co" {
		t.Fatalf("the earlier close's choice: %+v", r.RollForward)
	}
	if len(r.Missing) != 0 {
		t.Errorf("the earlier (first) close's note: %+v", r.Missing)
	}
	checkSteps(t, f.rec, r.RollForward, map[string]string{"level": "block", "entity": "ifrs_co", "block": "general", "coverage": "issued"})

	// A choice the close does not have falls back to the entity.
	for _, q := range []url.Values{choice("ifrs_co", "nowhere", "", ""), choice("ifrs_co", "general", "no such cohort", ""), choice("ifrs_co", "", "", "no_treaty"), choice("nobody", "general", "", "")} {
		if rf := rollOf(t, s, q); rf.Chosen != "entity=ifrs_co" || rf.Cohorts != nil {
			t.Errorf("%v: chosen %q", q, rf.Chosen)
		}
	}
}

// IP2a §3 and §2 on the mixed fixture, two cases built here: a block
// with no cohorts (a block empty_b whose one line is out of scope) is on
// no chooser, as Cohorts' Show leaves it out (owner, 2026-12-10), and
// asking Results for it falls back to its entity; and a cohort first
// recognized at a later close (the general block's 2026 term contracts
// left out of the first close's in-force, then given with the records
// issued February to April 2026 at the second), recognized onerous: its
// amounts (not dashes), "First recognized at this close" beneath them, its
// steps the file's with its loss named.
func TestIFRS17ResultsRecognizedAndEmptyBlock(t *testing.T) {
	s, dir := ifrs17Server(t, func(dir string) {
		replaceInFile(t, filepath.Join(dir, "blocks.yaml"), "lines: [term_coins]}\n", "lines: [term_coins]}\n  - {name: empty_b, entity: ifrs_co, fungibility: pooled, lines: [wl_x]}\n")
		replaceInFile(t, filepath.Join(dir, "projection.yaml"), "  - name: term_coins\n", "  - name: wl_x\n    product: whole_life\n    inforce: inforce/wl.csv\n    inforce_layout: inforce/life_layout.yaml\n    assumptions: assumptions/wl.yaml\n  - name: term_coins\n")
		replaceInFile(t, filepath.Join(dir, "valuations/ifrs17.yaml"), "  lines:\n", "  lines:\n    wl_x: {in_scope: false}\n")
		// The first close's in-force without the 2026 term contracts.
		file := filepath.Join(dir, "inforce/term.csv")
		raw, _ := os.ReadFile(file)
		var kept []string
		for _, ln := range strings.Split(string(raw), "\n") {
			if !strings.Contains(ln, ",2026-") {
				kept = append(kept, ln)
			}
		}
		if len(kept) == len(strings.Split(string(raw), "\n")) {
			t.Fatal("the term in-force has no 2026 contracts")
		}
		if err := os.WriteFile(file, []byte(strings.Join(kept, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	closes := filepath.Join(dir, "valuations/closes")
	closeRun(t, s, "ifrs17", "2026-01-31")
	f := readClose(t, closeDirOf(t, closes, "2026-01-31"))
	if got := cohortsOf(f.co, "ifrs_co", "general"); slices.Contains(got, "Term life 2026 · Onerous") || slices.Contains(got, "Term life 2026 · Other") {
		t.Fatalf("a 2026 term cohort at the first close: %v", got)
	}
	rf := rollOf(t, s, url.Values{})
	if got := labelsOf(rf.Choices); !slices.Equal(got, []string{"ifrs_co", "general", "deal_t", "Reinsurance held", "coins_term_50"}) {
		t.Fatalf("the chooser: %v", got)
	}
	rf = rollOf(t, s, choice("ifrs_co", "empty_b", "", ""))
	if rf.Chosen != "entity=ifrs_co" || rf.Cohorts != nil {
		t.Errorf("the empty block: chosen %q, cohorts %v", rf.Chosen, labelsOf(rf.Cohorts))
	}
	if _, co, disc, _ := closePagesPage(t, s, "ifrs17", ""); slices.Contains(labelsOf(disc.Choices), "empty_b") || slices.Contains(labelsOf(co.Choices), "empty_b") {
		t.Errorf("the empty block on Disclosures' For %v or Cohorts' Show %v", labelsOf(disc.Choices), labelsOf(co.Choices))
	}

	signClose(t, s, "ifrs17", "2026-01-31")
	raw, err := os.ReadFile(filepath.Join(dir, "inforce/2026-04-30/term.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "inforce/term.csv"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	closeRun(t, s, "ifrs17", "2026-04-30")
	g := readClose(t, closeDirOf(t, closes, "2026-04-30"))
	var cohort map[string]string
	for _, r := range g.co.with(map[string]string{"block": "general", "product": "Term life", "issue_year": "2026", "held": "no"}) {
		cohort = r
	}
	if cohort == nil {
		t.Fatalf("no 2026 term cohort at the second close: %v", cohortsOf(g.co, "ifrs_co", "general"))
	}
	match := map[string]string{"level": "cohort", "entity": "ifrs_co", "block": "general", "coverage": "issued",
		"product": "Term life", "issue_year": "2026", "profitability": cohort["profitability"], "table": "measurement components"}
	recognized := g.rec.with(match).with(map[string]string{"row": "Contracts initially recognized in the period"})
	opening := g.rec.with(match).with(map[string]string{"row": "Opening"})
	cols := []string{"pv_future_cash_flows", "risk_adjustment", "csm"}
	moves := func(rows fileRows) bool {
		return slices.ContainsFunc(cols, func(c string) bool { return rows.total(t, c) != 0 })
	}
	if len(recognized) != 1 || !moves(recognized) || moves(opening) {
		t.Fatalf("the file's cohort %q is not first recognized here: %v %v", cohort["cohort"], opening, recognized)
	}
	rf = rollOf(t, s, choice("ifrs_co", "general", cohort["cohort"], ""))
	if rf.PeriodLine != "First recognized at this close" {
		t.Errorf("the cohort %q's line: %q", cohort["cohort"], rf.PeriodLine)
	}
	// Recognized onerous, the cohort shows its amounts (its loss in its
	// service expenses), not dashes.
	if cohort["profitability"] != "Onerous" || amount(t, cohort["insurance_service_expenses"]) == 0 {
		t.Fatalf("the cohort %q is not recognized onerous: %v", cohort["cohort"], cohort)
	}
	labels, want := issuedPeriod(t, fileRows{cohort})
	checkPeriod(t, "a recognized onerous cohort", rf, labels, want)
	delete(match, "table")
	checkSteps(t, g.rec, rf, match)
	checkRollWords(t, "a recognized cohort", rf)
}

// IP2a §7 on the two-entity fixture: the December entity's first close,
// signed off, then its second, with an actuals file and contracts issued
// in April and May recognized in the period: no note; the chooser lists
// only dec_co's blocks and treaty; the entity's and a block's result of
// the period and steps the files'; a cohort's label. The March entity's
// first close: its block's cohorts by whole block, labeled as the file
// labels them (no product), a cohort's steps the file's.
func TestIFRS17ResultsTwoEntities(t *testing.T) {
	s, dir := ifrsTwoServer(t)
	closes := filepath.Join(dir, "valuations/dec_closes")
	closeRun(t, s, "dec_ifrs17", "2026-03-31")
	signClose(t, s, "dec_ifrs17", "2026-03-31")
	for _, name := range []string{"term", "wl"} {
		raw, err := os.ReadFile(filepath.Join(dir, "inforce/2026-06-30", name+".csv"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "inforce", name+".csv"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	closeRun(t, s, "dec_ifrs17", "2026-06-30")
	second := closeDirOf(t, closes, "2026-06-30")
	if _, err := os.Stat(filepath.Join(second, period.ActualsFile)); err != nil {
		t.Fatalf("the second close has no actuals file: %v", err)
	}
	f := readClose(t, second)
	r, _ := resultsAt(t, s, "dec_ifrs17", url.Values{})
	if len(r.Missing) != 0 {
		t.Errorf("a close with an actuals file: the note %+v", r.Missing)
	}
	rf := r.RollForward
	if got := labelsOf(rf.Choices); !slices.Equal(got, []string{"dec_co", "dec_life", "dec_deal", "Reinsurance held", "coins_term_50"}) {
		t.Fatalf("the December entity's chooser: %v", got)
	}
	labels, want := issuedPeriod(t, f.st.with(map[string]string{"row": "block", "coverage": "issued", "entity": "dec_co"}))
	checkPeriod(t, "dec_co", rf, labels, want)
	entity := map[string]string{"level": "entity", "entity": "dec_co", "coverage": "issued"}
	checkSteps(t, f.rec, rf, entity)
	newRows := f.rec.with(entity).with(map[string]string{"table": "measurement components", "row": "Contracts initially recognized in the period"})
	if len(newRows) != 1 || newRows.total(t, "pv_future_cash_flows", "csm") == 0 {
		t.Errorf("no contracts recognized in the period at the second close: %v", newRows)
	}
	checkRollWords(t, "dec_co", rf)
	checkRecognizedAsDisclosed(t, second, rf, "entity", "dec_co", "")
	if rf.Line != "The total in the closes strip and on Home also counts incurred claims, for contracts issued only (not reinsurance held). Amounts on this page are rounded separately, so rows may not add to their totals to the cent." {
		t.Errorf("the line under the roll-forward: %q", rf.Line)
	}
	rf = rollAt(t, s, "dec_ifrs17", choice("dec_co", "dec_life", "", ""))
	checkRecognizedAsDisclosed(t, second, rf, "block", "dec_co", "dec_life")
	labels, want = issuedPeriod(t, f.st.with(map[string]string{"row": "block", "coverage": "issued", "block": "dec_life"}))
	checkPeriod(t, "dec_life", rf, labels, want)
	checkSteps(t, f.rec, rf, map[string]string{"level": "block", "entity": "dec_co", "block": "dec_life", "coverage": "issued"})
	if got, want := labelsOf(rf.Cohorts), append([]string{"All cohorts"}, cohortsOf(f.co, "dec_co", "dec_life")...); !slices.Equal(got, want) || !slices.Contains(got, "Whole life 2026 · Other") {
		t.Errorf("dec_life's cohorts: %v, the file's %v", got, want)
	}
	checkRollWords(t, "dec_life", rf)

	// The March entity: cohorts by whole block.
	closeRun(t, s, "mar_ifrs17", "2026-09-30")
	m := readClose(t, closeDirOf(t, filepath.Join(dir, "valuations/mar_closes"), "2026-09-30"))
	rf = rollAt(t, s, "mar_ifrs17", choice("mar_co", "mar_life", "", ""))
	mar := cohortsOf(m.co, "mar_co", "mar_life")
	if got := labelsOf(rf.Cohorts); len(mar) == 0 || !slices.Equal(got, append([]string{"All cohorts"}, mar...)) {
		t.Errorf("mar_life's cohorts: %v, the file's %v", got, mar)
	}
	if got := labelsOf(rf.Choices); !slices.Equal(got, []string{"mar_co", "mar_life"}) {
		t.Errorf("the March entity's chooser: %v", got)
	}
	for _, r := range m.co.with(map[string]string{"block": "mar_life", "held": "no"}) {
		if r["product"] != "" || strings.Contains(r["cohort"], "Term") || !strings.HasPrefix(r["cohort"], r["issue_year"]+" · ") {
			t.Errorf("a cohort by whole block: %v", r)
		}
	}
	cohort := m.co.with(map[string]string{"block": "mar_life", "held": "no"})[0]
	rf = rollAt(t, s, "mar_ifrs17", choice("mar_co", "mar_life", cohort["cohort"], ""))
	checkSteps(t, m.rec, rf, map[string]string{"level": "cohort", "entity": "mar_co", "block": "mar_life", "coverage": "issued",
		"product": "", "issue_year": cohort["issue_year"], "profitability": cohort["profitability"]})
	checkRollWords(t, "a cohort by whole block", rf)
}

// checkRecognizedAsDisclosed checks the roll-forward's present value of
// contracts initially recognized is Disclosures' (the close's disclosures
// file: outflows and acquisition cash flows less inflows, onerous or not)
// and its cash flows before the close the file's, on a row of their own
// (walk 4).
func checkRecognizedAsDisclosed(t *testing.T, dir string, rf *resultsRollForward, level, entity, block string) {
	t.Helper()
	dis := readFileRows(t, filepath.Join(dir, "ifrs17_disclosures.csv")).with(map[string]string{"level": level, "entity": entity, "block": block, "coverage": "issued"})
	pv, before := 0.0, 0.0
	for _, r := range dis {
		if !strings.HasPrefix(r["section"], "Contracts initially recognized in the period (107)") {
			continue
		}
		switch r["item"] {
		case "Present value of future cash outflows other than insurance acquisition cash flows", "Insurance acquisition cash flows (present value)":
			pv += amount(t, r["value"])
		case "Present value of future cash inflows":
			pv -= amount(t, r["value"])
		case "Cash flows before the close":
			before += amount(t, r["value"])
		}
	}
	if before == 0 {
		t.Fatalf("%s %s: no cash flows before the close in the disclosures", entity, block)
	}
	i := slices.IndexFunc(rf.Lines, func(l resultsLine) bool { return l.Name == "Contracts initially recognized in the period" })
	if i < 0 || i+1 >= len(rf.Lines) {
		t.Fatalf("%s %s: no contracts initially recognized: %+v", entity, block, rf.Lines)
	}
	if v := rf.Lines[i].Cells[0].Value; v == nil || math.Abs(*v-pv) > 1e-4 {
		t.Errorf("%s %s: the recognized present value %+v, Disclosures' %v", entity, block, rf.Lines[i].Cells[0], pv)
	}
	b := rf.Lines[i+1]
	if b.Sub && i+2 < len(rf.Lines) {
		b = rf.Lines[i+2] // the of-which line on the loss comes first
	}
	if b.Label != "Paid before the close" || b.Cells[0].Value == nil || math.Abs(*b.Cells[0].Value+before) > 1e-4 {
		t.Errorf("%s %s: the cash flows before the close %+v, the disclosures' %v", entity, block, b, before)
	}
}

// IP2a §4.6, the note's third case: a close with no market file names
// what is not calculated (the frame's sentence, linking to Scenarios and
// rates), and the no-actuals item is left out while anything else is
// missing.
func TestIFRS17ResultsMissingCurve(t *testing.T) {
	s, _ := ifrs17Server(t, func(dir string) {
		replaceInFile(t, filepath.Join(dir, "valuations/ifrs17.yaml"), "  2026-01-31: {market: ../market/2026-01-31.yaml}\n", "")
	})
	closeRun(t, s, "ifrs17", "2026-01-31")
	r, _ := resultsAt(t, s, "ifrs17", url.Values{})
	if len(r.Missing) == 0 {
		t.Fatalf("no note with the market cleared: %+v %+v", r.Missing, r.Empty)
	}
	for _, m := range r.Missing {
		if m.Href != "#/valuation/ifrs17/scenarios" || m.Link != "Scenarios and rates ›" || strings.Contains(m.Text, "actuals file") {
			t.Errorf("a note item: %+v", m)
		}
		// The words in full (walk 19): the plan's "CSM of reinsurance held".
		if strings.Contains(m.Text, "CSM") {
			t.Errorf("a note item says CSM: %q", m.Text)
		}
	}
	for _, l := range r.ThisRun {
		if strings.Contains(l, "CSM") {
			t.Errorf("a line of this run says CSM: %q", l)
		}
	}
}

// fullWords writes the close's "CSM" in full (walk 19).
func TestIFRS17FullWords(t *testing.T) {
	for in, want := range map[string]string{
		compile.RowAdjustCSM:    "Changes in estimates that adjust the contractual service margin",
		compile.RowNotAdjustCSM: "Changes in estimates that do not adjust the contractual service margin (losses on onerous cohorts and reversals)",
		compile.RowCSMRelease:   "Contractual service margin recognized for the services provided",
		"Current discount curve is blank, so the CSM of reinsurance held is not calculated.": "Current discount curve is blank, so the contractual service margin of reinsurance held is not calculated.",
		"the measurement and the contractual service margin (CSM) roll-forward":              "the measurement and the contractual service margin roll-forward",
		"Opening": "Opening",
	} {
		if got := fullWords(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// IP2a: every word of IFRS 17's Results declared once a user reads is in
// the overview's Terms, never an engine key or a word the Terms leave
// out; and so are the close's step names the roll-forward shows as
// written (the reconciliation's rows, compile's constants). The labels of
// a fixture's cohorts and steps are checked live, by checkRollWords, in the
// tests above.
func TestIFRS17RollForwardWords(t *testing.T) {
	d := ifrs17RollForward
	words := []string{d.forWord, d.cohortWord, d.noBlock, d.heldWord, d.allCohorts, d.search, d.periodHeading,
		d.ociLine.label, d.recognized, d.started, d.heading, d.heldHeading, d.stepWord, d.totalWord, d.noRows, d.noActuals, d.actualsWord,
		d.beforeWords, d.beforeSmall, d.lossWords, d.headline, d.rounded, compile.RowOpening, compile.RowClosing, compile.RowFresh, compile.RowNewContracts}
	for _, l := range append(slices.Clone(d.issuedLines), d.heldLines...) {
		words = append(words, l.label)
	}
	for _, c := range d.columns {
		words = append(words, c.label)
	}
	for _, w := range words {
		if engineKey.MatchString(w) || strings.Contains(w, "_") {
			t.Errorf("an engine key in %q", w)
		}
		for _, banned := range []string{"group", "portfolio", "unit"} {
			if strings.Contains(strings.ToLower(w), banned) {
				t.Errorf("%q says %q", w, banned)
			}
		}
	}
}

// A block named held (the mixed fixture's general renamed): its issued
// cohorts are told from the treaty's by their labels' shape. The cohorts
// file's block column holds the block, the statement's block row is the
// block's, its roll-forward finds its rows, and the treaty's view still
// works.
func TestIFRS17BlockNamedHeld(t *testing.T) {
	s, dir := ifrs17Server(t, func(dir string) {
		replaceInFile(t, filepath.Join(dir, "blocks.yaml"), "name: general", "name: held")
	})
	closeRun(t, s, "ifrs17", "2026-01-31")
	f := readClose(t, closeDirOf(t, filepath.Join(dir, "valuations/closes"), "2026-01-31"))
	issued := cohortsOf(f.co, "ifrs_co", "held")
	if len(issued) == 0 {
		t.Fatalf("the cohorts file has no cohort of the block held: %v", f.co)
	}
	for _, r := range f.co {
		if strings.Contains(r["block"], "/") || r["block"] == "" {
			t.Errorf("cohort %q: block %q", r["cohort"], r["block"])
		}
	}
	if !slices.Contains(issued, "Term life 2026 · Onerous") {
		t.Errorf("the block held's cohorts: %v", issued)
	}
	rf := rollOf(t, s, choice("ifrs_co", "held", "", ""))
	if rf.Chosen != "block=held&entity=ifrs_co" || len(rf.Lines) == 0 {
		t.Fatalf("the block held's view: chosen %q, lines %+v", rf.Chosen, rf.Lines)
	}
	labels, want := issuedPeriod(t, f.st.with(map[string]string{"row": "block", "coverage": "issued", "block": "held"}))
	checkPeriod(t, "held", rf, labels, want)
	checkSteps(t, f.rec, rf, map[string]string{"level": "block", "entity": "ifrs_co", "block": "held", "coverage": "issued"})
	if got := labelsOf(rf.Cohorts); !slices.Equal(got, append([]string{"All cohorts"}, issued...)) {
		t.Errorf("the block held's cohorts in the chooser: %v", got)
	}
	cohort := f.co.with(map[string]string{"block": "held", "cohort": issued[0]})[0]
	rf = rollOf(t, s, choice("ifrs_co", "held", issued[0], ""))
	checkSteps(t, f.rec, rf, map[string]string{"level": "cohort", "entity": "ifrs_co", "block": "held", "coverage": "issued",
		"product": cohort["product"], "issue_year": cohort["issue_year"], "profitability": cohort["profitability"]})
	rf = rollOf(t, s, choice("ifrs_co", "", "", "coins_term_50"))
	if rf.Chosen != "entity=ifrs_co&treaty=coins_term_50" || len(rf.Lines) == 0 {
		t.Errorf("the treaty's view: %+v", rf)
	}
	checkSteps(t, f.rec, rf, map[string]string{"level": "treaty", "entity": "ifrs_co", "block": "coins_term_50", "coverage": "held"})
}
