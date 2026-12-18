package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// ebsCloseMade makes the EBS fixture's first close, its curves file given,
// as the command line's period new does; not run.
func ebsCloseMade(t *testing.T, dir, name string) {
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
	f, err := period.Open(setup, model, session.Options("test", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.New(period.Model{Projection: model, Files: map[string][]string{"market": {filepath.Join(dir, "reporting/market.yaml")}}}, "2026-01-31", "none"); err != nil {
		t.Fatal(err)
	}
}

// valuationStatus is the run status a valuation's run ends with.
type valuationRunEnd struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Running    bool   `json:"running"`
	Started    bool   `json:"started"`
	Log        string `json:"log"`
	Error      string `json:"error"`
	Stopped    string `json:"stopped"`
	Out        string `json:"out"`
	ResultHref string `json:"result_href"`
	DoneNote   string `json:"done_note"`
	FileError  bool   `json:"file_error"`
	QuietNote  string `json:"quiet_note"`
	QuietLink  string `json:"quiet_link"`
	QuietHref  string `json:"quiet_href"`
}

// runValuationOf runs the valuation name through POST /api/valuation/run
// and waits for its end.
func runValuationOf(t *testing.T, s *Server, name string) valuationRunEnd {
	t.Helper()
	reportingOK(t, s, "POST", "/api/valuation/run?name="+name, map[string]any{})
	deadline := time.Now().Add(3 * time.Minute)
	for {
		var st valuationRunEnd
		if err := json.Unmarshal(s.call("GET", "/api/run/status", nil).Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		if st.Started && !st.Running {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatal("the valuation's run did not end")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// The status of a valuation never run, run, and run then edited: Not run;
// Run from the API takes the inputs as saved and runs the close, the panel
// naming it by its label with the result page; then Up to date with the
// time it ran, on Home and on the valuation's page; a saved edit of the
// cost of capital rate puts it out of date naming that input; a run again
// is up to date.
func TestValuationRunStatus(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if st := page["status"].(map[string]any); st["state"] != "not_run" || st["status"] != "Not run" {
		t.Fatalf("never run: %v", st)
	}
	end := runValuationOf(t, s, "ebs")
	if end.Error != "" || end.Stopped != "" || end.Kind != "valuation" || end.Name != "Bermuda EBS" || end.ResultHref != "#/valuation/ebs/results" || end.Out == "" || end.DoneNote != "" {
		t.Fatalf("the run's end: %+v", end)
	}
	for _, want := range []string{"Taking the inputs of the 2026-01-31 close as saved", "Calculating the 2026-01-31 close", "still in force at the horizon", "\n" + yamlx.UnvettedNote} {
		if !strings.Contains(end.Log, want) {
			t.Errorf("the log has no %q:\n%s", want, end.Log)
		}
	}
	if strings.Contains(end.Log, "ebs/") || strings.Contains(end.Log, "bel_sba") {
		t.Errorf("the log names engine nodes:\n%s", end.Log)
	}
	r := homeRows(homeOf(t, s))[0]
	if r["state"] != "up_to_date" || !strings.HasPrefix(r["status"].(string), "Up to date · ran 20") || r["headline"] == nil {
		t.Fatalf("Home after the run: %v", r)
	}
	page = reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if st := page["status"].(map[string]any); st["state"] != "up_to_date" {
		t.Fatalf("the page after the run: %v", st)
	}
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:coc_rate": 0.05}})
	r = homeRows(homeOf(t, s))[0]
	if r["state"] != "out_of_date" || r["status"] != "Out of date · cost of capital rate changed" {
		t.Fatalf("after a saved edit: %v", r)
	}
	page = reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if st := page["status"].(map[string]any); st["status"] != "Out of date · cost of capital rate changed" {
		t.Fatalf("the page after a saved edit: %v", st)
	}
	if end = runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the second run: %+v", end)
	}
	if r = homeRows(homeOf(t, s))[0]; r["state"] != "up_to_date" {
		t.Fatalf("after the second run: %v", r)
	}
}

// A run stopped after the close took its inputs (not at the hold): the
// close keeps its last results but not its last run's requirements, so
// Home and Results say it is out of date because its last run was
// stopped, with no headline, until a run completes.
func TestValuationRunStoppedAfterTaking(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the first run: %+v", end)
	}
	reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"setting:coc_rate": 0.07}})
	prev := valuationRunTaken
	// Stopped while it calculates.
	valuationRunTaken = func(context.Context) { go func() { time.Sleep(300 * time.Millisecond); s.run.stop() }() }
	end := runValuationOf(t, s, "ebs")
	valuationRunTaken = prev
	if end.Stopped == "" || end.Error != "" || strings.Contains(end.Log, "context canceled") || !strings.Contains(end.Log, "Calculating the 2026-01-31 close") {
		t.Fatalf("the stopped run: %+v", end)
	}
	if _, err := os.Stat(filepath.Join(dir, "reporting/periods/2026-01-31.tmp/inputs.csv")); err != nil {
		t.Fatal(err)
	}
	r := homeRows(homeOf(t, s))[0]
	if r["state"] != "out_of_date" || r["status"] != "Out of date · its last run was stopped" || r["headline"] != nil {
		t.Fatalf("Home after a stop after taking the inputs: %v", r)
	}
	page := reportingOK(t, s, "GET", "/api/valuation?name=ebs", nil)
	if st := page["status"].(map[string]any); st["status"] != "Out of date · its last run was stopped" {
		t.Fatalf("Results after the stop: %v", st)
	}
	if end = runValuationOf(t, s, "ebs"); end.Error != "" || end.Stopped != "" {
		t.Fatalf("the run after: %+v", end)
	}
	if r = homeRows(homeOf(t, s))[0]; r["state"] != "up_to_date" || r["headline"] == nil {
		t.Fatalf("Home after a complete run: %v", r)
	}
}

// signEBSClose signs the EBS fixture's 2026-01-31 close off, as the
// command line's period sign does (sign-off is not on the pages, P1).
func signEBSClose(t *testing.T, dir, name string) {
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
	f, err := period.Open(setup, model, session.Options("test", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Sign("tester"); err != nil {
		t.Fatal(err)
	}
}

// Run on a signed close: not run and no failure: the end is the quiet
// sentence with the way forward to Methodology, not an error.
func TestValuationRunSignedClose(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the first run: %+v", end)
	}
	signEBSClose(t, dir, "ebs")
	end := runValuationOf(t, s, "ebs")
	if end.Error != "" || end.Stopped != "" || end.FileError || end.QuietNote != "The 2026-01-31 close is signed off, so its results stay as they are." ||
		end.QuietLink != "Make a new close on Methodology to run again" || end.QuietHref != "#/valuation/ebs/methodology" {
		t.Fatalf("Run on a signed close: %+v", end)
	}
	if strings.Contains(end.Log, "Calculating") {
		t.Fatalf("a signed close ran:\n%s", end.Log)
	}
}

// The model's own scenario file missing: the model does not load, yet
// Home keeps its valuation's row with the file as its one red, and Run is
// the one stop naming the file relative to the model (no engine key, no
// absolute path).
func TestValuationRunModelFileMissing(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	if err := os.Remove(filepath.Join(dir, "assets/interest_scenarios.csv")); err != nil {
		t.Fatal(err)
	}
	const want = "The file assets/interest_scenarios.csv cannot be found"
	home := homeOf(t, s)
	rows := homeRows(home)
	// The row as its own file and closes say it, the file its one red;
	// the status, which needs the model, not said; the basis's note kept.
	if len(rows) != 1 || rows[0]["error"] != want || rows[0]["file_error"] != true || rows[0]["label"] != "Bermuda EBS" ||
		rows[0]["date"] != "2026-01-31" || rows[0]["date_sub"] != "first close" || rows[0]["sub"] != "Bermuda EBS · reinsurer_a · 2 blocks" || rows[0]["status"] != "" {
		t.Fatalf("Home with the model's scenario file missing: %v", rows)
	}
	if note, _ := home["valuation_note"].(string); !strings.HasPrefix(note, "Bermuda EBS: "+yamlx.UnvettedNote) {
		t.Fatalf("the bases' note: %q", note)
	}
	// The valuation's page (its Results, where Run is) says only the file.
	if rec := s.call("GET", "/api/valuation?name=ebs", nil); rec.Code == http.StatusOK || !strings.Contains(rec.Body.String(), `"error":"`+want+`"`) {
		t.Fatalf("the valuation's page: %d %s", rec.Code, rec.Body)
	}
	// Not counted as up to date (QA 3).
	if sum, _ := home["summary"].(string); !strings.Contains(sum, "1 valuation could not be read") || strings.Contains(sum, "up to date") {
		t.Fatalf("the count line: %q", sum)
	}
	end := runValuationOf(t, s, "ebs")
	if end.Error != want || !end.FileError || end.Name != "Bermuda EBS" || strings.Contains(end.Log, dir) {
		t.Fatalf("Run with the model's scenario file missing: %+v", end)
	}
}

// changedWords names one, two or more inputs.
func TestValuationChangedWords(t *testing.T) {
	for _, c := range []struct {
		items []string
		want  string
	}{
		{nil, ""},
		{[]string{"Cost of capital rate"}, "Cost of capital rate changed"},
		{[]string{"Cost of capital rate", "Modified ECR"}, "Cost of capital rate and modified ECR changed"},
		{[]string{"Cost of capital rate", "Sigma", "inforce/term.csv"}, "Cost of capital rate and 2 other inputs changed"},
	} {
		if got := changedWords(c.items); got != c.want {
			t.Errorf("%v: %q, want %q", c.items, got, c.want)
		}
	}
}

// A method row is named once by its path: the best estimate liability's
// by its group, the default and downgrade costs' by its subpage.
func TestValuationChangeLabel(t *testing.T) {
	got := map[string]string{}
	for _, h := range valuationHomes {
		if h.Key == "bel_method" || h.Key == "replace.defaults.method" {
			got[h.Key] = changeLabel(h)
		}
	}
	if got["bel_method"] != "Best estimate liability method" || got["replace.defaults.method"] != "Default and downgrade costs method" {
		t.Fatalf("the methods' labels: %v", got)
	}
}

// A blank curve (no risk-free curve named): the run finishes, done with
// what it could not calculate, each listed in the log in words; Home's
// status is up to date (it ran on its inputs).
func TestValuationRunBlankCurve(t *testing.T) {
	s, dir := valuationServer(t, false)
	setupFile := filepath.Join(dir, "reporting/setup.yaml")
	raw, _ := os.ReadFile(setupFile)
	next := strings.Replace(string(raw), "  sba_curve: rf\n", "", 1)
	if next == string(raw) {
		t.Fatal("the fixture's curve line moved")
	}
	os.WriteFile(setupFile, []byte(next), 0o644)
	ebsCloseMade(t, dir, "ebs")
	end := runValuationOf(t, s, "ebs")
	if end.Error != "" || end.FileError || !strings.HasPrefix(end.DoneNote, "with ") || !strings.HasSuffix(end.DoneNote, " not calculated") {
		t.Fatalf("a blank curve: %+v", end)
	}
	if !strings.Contains(end.Log, "Risk-free curve is blank, so") || strings.Contains(end.Log, "sba_curve") {
		t.Fatalf("the log of a blank curve:\n%s", end.Log)
	}
	if r := homeRows(homeOf(t, s))[0]; r["state"] != "up_to_date" {
		t.Fatalf("Home after a run with a blank curve: %v", r)
	}
}

// A scenario file the close's curves file names that cannot be found: the
// one stop, said as the file relative to the model, marked a file error.
func TestValuationRunMissingScenarioFile(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	market := filepath.Join(dir, "reporting/market.yaml")
	raw, _ := os.ReadFile(market)
	os.WriteFile(market, append(raw, []byte("shock_sets:\n  bma_sba: {file: scenarios/gone.yaml}\n")...), 0o644)
	end := runValuationOf(t, s, "ebs")
	if end.Error != "The file reporting/scenarios/gone.yaml cannot be found" || !end.FileError || end.DoneNote != "" {
		t.Fatalf("a missing scenario file: %+v", end)
	}
}

// A holdings file a portfolio names that cannot be found stops the run
// before it takes its inputs, naming it.
func TestValuationRunMissingHoldings(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	if err := os.Remove(filepath.Join(dir, "assets/holdings.csv")); err != nil {
		t.Fatal(err)
	}
	end := runValuationOf(t, s, "ebs")
	if end.Error != "The holdings file assets/holdings.csv (portfolio fw_7) cannot be found" || !end.FileError {
		t.Fatalf("a missing holdings file: %+v", end)
	}
}

// bannedRunWords are the words no page or message shows (D28, fail rule 8).
var bannedRunWords = regexp.MustCompile(`(?i)\b(reporting|periods?|setups?|plans?|settings?|overlays?|segments?|chapters?|sign it)\b`)

// runLogKeys are engine keys in a run's log: a snake_case key (the
// fixture's own member names aside), a node id or member, a market path,
// the basis's key as a lead, the engine's "not computed".
var runLogKeys = regexp.MustCompile(`\b[a-z]+_[a-z_]+\b|\b[a-z0-9_]+/[a-z0-9_=./]+|\b[a-z]+=[a-z0-9_]+|\bmarket\.[a-z]|\bebs[:·] |\bebs · |\brun: |not computed|\b(bel|lapc|tp|rm)\b|\bBEL\b|\bTP\b|\b\d{1,2} (Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec) \d{4}\b`)

// checkRunLog fails on a log line with a D28 word or an engine key.
func checkRunLog(t *testing.T, what, log string) {
	t.Helper()
	for _, l := range strings.Split(log, "\n") {
		// The unvetted sentence is prescribed wording (PB D6), said as
		// written: its "valuation reporting" is not D28's "reporting".
		l = strings.ReplaceAll(l, yamlx.UnvettedNote, "")
		if m := bannedRunWords.FindString(l); m != "" {
			t.Errorf("%s: the log says %q: %s", what, m, l)
		}
		if m := runLogKeys.FindString(strings.ReplaceAll(l, "reinsurer_a", "bermuda")); m != "" {
			t.Errorf("%s: the log names %q: %s", what, m, l)
		}
	}
}

// The run's log carries none of D28's words and no engine key, on the
// EBS fixture's first close and a later close, and in every case that
// leaves something not calculated: each line says the input by its label
// and what it leaves not calculated by the results' labels. The holdings
// left out are said by their block; the later close's opening waiting for
// the earlier close's sign-off says what it leaves not calculated, never
// "period" or "sign it", and is counted.
func TestValuationRunLogWords(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	end := runValuationOf(t, s, "ebs")
	if end.Error != "" {
		t.Fatalf("the first close: %+v", end)
	}
	checkRunLog(t, "the first close", end.Log)
	if !strings.Contains(end.Log, "1 holding of block deal_7 has SBA category not eligible: left out (market value 25,000,000)") {
		t.Errorf("the holdings left out:\n%s", end.Log)
	}
	reportingOK(t, s, "POST", "/api/valuation/close?name=ebs", map[string]any{"date": "2026-02-28"})
	end = runValuationOf(t, s, "ebs")
	if end.Error != "" {
		t.Fatalf("the later close: %+v", end)
	}
	checkRunLog(t, "the later close", end.Log)
	if !strings.Contains(end.Log, "The 2026-01-31 close before it has not been signed off, so the opening technical provisions are not calculated") || end.DoneNote != "with 1 thing not calculated" {
		t.Errorf("the later close's opening: %q\n%s", end.DoneNote, end.Log)
	}

	for _, c := range []struct {
		name, line string
		close      bool
		want       []string
	}{
		{"a blank risk-free curve", "  sba_curve: rf\n", true, []string{"Risk-free curve is blank, so the best estimate liability, lapse cost, risk margin and technical provisions are not calculated"}},
		{"a blank cost of capital rate", "  coc_rate: 0.06\n", true, []string{"Cost of capital rate is blank, so the risk margin and technical provisions are not calculated"}},
		{"a blank modified ECR", "    ecr: {entities: {reinsurer_a: 5000}}\n", true, []string{"Modified ECR is blank for reinsurer_a, so the risk margin and technical provisions are not calculated"}},
		{"a blank lapse sigma", "  lapse_sigma: {blocks: {deal_7: 0.10}}\n", true, []string{"Lapse sigma is blank for deal_7, so the lapse cost and technical provisions are not calculated"}},
		{"a blank best estimate liability method", "  bel_method: {default: standard, blocks: {deal_7: sba}}\n", true, []string{
			"Best estimate liability method is blank for deal_7, so the best estimate liability, lapse cost, risk margin and technical provisions are not calculated",
			"Best estimate liability method is blank for general, so the best estimate liability, lapse cost and technical provisions are not calculated"}},
		{"a first run with no close", "", false, []string{"No curves are given for this close, so the best estimate liability, lapse cost, risk margin and technical provisions are not calculated"}},
	} {
		s, dir := valuationServer(t, false)
		if c.line != "" {
			f := filepath.Join(dir, "reporting/setup.yaml")
			raw, _ := os.ReadFile(f)
			next := strings.Replace(string(raw), c.line, "", 1)
			if next == string(raw) {
				t.Fatalf("%s: the fixture's line moved", c.name)
			}
			os.WriteFile(f, []byte(next), 0o644)
		}
		if c.close {
			ebsCloseMade(t, dir, "ebs")
		}
		end := runValuationOf(t, s, "ebs")
		if end.Error != "" || !strings.HasSuffix(end.DoneNote, " not calculated") {
			t.Fatalf("%s: %+v", c.name, end)
		}
		checkRunLog(t, c.name, end.Log)
		for _, w := range c.want {
			if !strings.Contains(end.Log, w) {
				t.Errorf("%s: the log has no %q:\n%s", c.name, w, end.Log)
			}
		}
		if n := len(c.want); end.DoneNote != notCalculatedNote(n) {
			t.Errorf("%s: %q, want %d things (one line for each input)", c.name, end.DoneNote, n)
		}
	}

	// No asset rules: the solves' line on what they kept and the cost
	// tables' line, in words, no basis key heading them.
	s, dir = valuationServer(t, false)
	f := filepath.Join(dir, "reporting/setup.yaml")
	raw, _ := os.ReadFile(f)
	os.WriteFile(f, []byte(strings.Replace(string(raw), "  sba_asset_rules: sba_asset_rules.yaml\n", "", 1)), 0o644)
	ebsCloseMade(t, dir, "ebs")
	end = runValuationOf(t, s, "ebs")
	if end.Error != "" {
		t.Fatalf("no asset rules: %+v", end)
	}
	checkRunLog(t, "no asset rules", end.Log)
	for _, w := range []string{"Assets and Reinvestment: the solves used each portfolio's own ", "\nDefault and downgrade costs: "} {
		if !strings.Contains(end.Log, w) {
			t.Errorf("no asset rules: the log has no %q:\n%s", w, end.Log)
		}
	}

	// A brand-new valuation's first Run (New valuation on the fixture,
	// with the open projection's statements): every line in words.
	s, _ = valuationServer(t, false)
	os.WriteFile(s.prefs.RunFile, []byte("projection: testdata/reporting/ebs/projection.yaml\nnonforfeiture: none\nfinancials: testdata/reporting/ebs/financials.yaml\nout: out\n"), 0o644)
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "remove", "name": "ebs"})
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "name": "fresh", "date": "2026-01-31"})
	end = runValuationOf(t, s, "fresh")
	if end.Error != "" || end.DoneNote != "with 5 things not calculated" {
		t.Fatalf("a new valuation's first run: %+v", end)
	}
	checkRunLog(t, "a new valuation's first run", end.Log)
	for _, w := range []string{"No curves are given for this close, so the values that read them are not calculated",
		"Best estimate liability method is blank for general, so the best estimate liability, lapse cost and technical provisions are not calculated",
		"Risk-free curve is blank, so the values that read it are not calculated",
		"Modified ECR is blank for reinsurer_a, so the risk margin is not calculated"} {
		if !strings.Contains(end.Log, w) {
			t.Errorf("a new valuation's first run: the log has no %q:\n%s", w, end.Log)
		}
	}
}

// The opening's line with no step named leaves nothing uncalculated.
func TestPriorUnsignedWords(t *testing.T) {
	var w *reportingWords
	if got := w.plain("opening: the prior period 2026-01-31 is not signed: its closing balances are not final (sign it, then run this period)"); got != "The 2026-01-31 close before it has not been signed off, so its closing balances are not final" {
		t.Fatalf("no step named: %q", got)
	}
	// A message of several lines is no requirement line, and is kept.
	if got := (&reportingWords{}).plain("line one\nline two"); got == "" {
		t.Fatal("a message of two lines was dropped")
	}
	// The solves' line on asset rules left blank, by the pages that hold
	// them; an engine date year-month-day.
	if got := w.plain("ebs · SBA asset rules: the solves used the segment's own reinvestment strategy, spreads, investment expense and borrowing limit: the SBA asset rules file ebs_sba_asset_rules.yaml leaves them blank"); got != "Assets and Reinvestment: the solves used each portfolio's own reinvestment strategy, spreads, investment expense and borrowing limit, as left blank" {
		t.Fatalf("the asset rules left blank: %q", got)
	}
	if got := (&reportingWords{}).plain("deal_7 · SBA asset rules: the solves used the segment's own spreads: no SBA asset rules file is given"); got != "Assets and Reinvestment: the solves used each portfolio's own spreads, as left blank" {
		t.Fatalf("the asset rules not given: %q", got)
	}
	if got := w.plain("Curves carried from 31 Jan 2026."); got != "Curves carried from 2026-01-31." {
		t.Fatalf("an engine date: %q", got)
	}
	if got := w.plain("2 holdings in segment fw_7 have no SBA category: not held by this filter (market value 10); block deal_7"); got != "2 holdings of block deal_7 have no SBA category: not held by this filter (market value 10)" {
		t.Fatalf("holdings: %q", got)
	}
}

// Two runs at once: a second valuation's Run while one runs is the same
// "a run is in progress" a projection gives (409), and so is a
// projection's; Stop ends the held run stopped, not failed.
func TestValuationRunTwoAtOnce(t *testing.T) {
	s, dir := valuationServer(t, true)
	ebsCloseMade(t, dir, "life")
	release, restore := HoldRunsForTest()
	defer restore()
	defer release()
	reportingOK(t, s, "POST", "/api/valuation/run?name=life", map[string]any{})
	rec := s.call("POST", "/api/valuation/run?name=re", map[string]any{})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "a run is in progress: life") {
		t.Fatalf("a second valuation's run: %d %s", rec.Code, rec.Body)
	}
	if rec = s.call("POST", "/api/run", map[string]any{"path": s.prefs.RunFile, "no_save": true}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "a run is in progress") {
		t.Fatalf("a projection's run: %d %s", rec.Code, rec.Body)
	}
	if r := homeRows(homeOf(t, s)); r[0]["state"] != "running" || r[1]["state"] == "running" {
		t.Fatalf("Home while life runs: %v", r)
	}
	s.call("POST", "/api/run/stop", nil)
	var st valuationRunEnd
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		json.Unmarshal(s.call("GET", "/api/run/status", nil).Body.Bytes(), &st)
		if !st.Running {
			break
		}
	}
	if st.Running || st.Stopped == "" || st.Error != "" || strings.Contains(st.Log, "context canceled") {
		t.Fatalf("the stopped run: %+v", st)
	}
}
