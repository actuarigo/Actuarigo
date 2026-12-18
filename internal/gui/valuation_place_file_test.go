package gui

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// ifrs17FixtureServer is a server on a copy of an IFRS 17 fixture: the mixed
// model (fixture "") or its payout case ("payout"), with the regimes,
// tables and interest scenarios beside it. It gives the server and the
// fixture's folder.
func ifrs17FixtureServer(t *testing.T, fixture string) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	repo, _ := filepath.Abs("../..")
	for _, dir := range []string{"regimes", "tables", "testdata/reporting/ifrs17"} {
		if err := os.CopyFS(filepath.Join(root, dir), os.DirFS(filepath.Join(repo, dir))); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"interest_scenarios.yaml", "interest_scenarios.csv"} {
		raw, err := os.ReadFile(filepath.Join(repo, "testdata", f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "testdata", f), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "testdata/reporting/ifrs17", fixture)
	rel, _ := filepath.Rel(root, filepath.Join(dir, "projection.yaml"))
	run := filepath.Join(root, "run.yaml")
	if err := os.WriteFile(run, []byte("projection: "+filepath.ToSlash(rel)+"\nnonforfeiture: none\nfinancials: none\nout: out\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s, err := New(run, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.OpenRunFile(run)
	return s, dir
}

// ifrs17Page is GET /api/valuation for the fixture's valuation.
func ifrs17Page(t *testing.T, s *Server) map[string]any {
	t.Helper()
	return reportingOK(t, s, "GET", "/api/valuation?name=ifrs17", nil)
}

// groupOf is the heading of the group holding input on the page.
func groupOf(page map[string]any, input string) string {
	for _, sec := range page["sections"].([]any) {
		for _, g := range sec.(map[string]any)["groups"].([]any) {
			for _, r := range g.(map[string]any)["rows"].([]any) {
				if r.(map[string]any)["input"] == input {
					return g.(map[string]any)["heading"].(string)
				}
			}
		}
	}
	return ""
}

// IP2c §0.3, §2.2: a file row, here the close's actuals file: its name
// and count of rows after its small print, its choices; a file picked
// said in the row's words (a file the program does not understand, its
// refusal as the line beneath, one cohort's item given twice by its two
// names among them; one that cannot be found, the red line by its name);
// saved relative to the valuation's file in the close's own
// entry, taken out when blank; a file that cannot be found refused alone
// as a file.
func TestValuationFileRow(t *testing.T) {
	s, dir := ifrs17FixtureServer(t, "payout")
	in := vinClose + ":" + reporting.ActualsKey
	page := ifrs17Page(t, s)
	r := valuationRowOf(page, in)
	if r == nil {
		t.Fatal("no actuals file row")
	}
	if r["kind"] != vkFile || r["value_name"] != "2026-01-31.csv" || r["small"] != "The cash received and paid since the prior close, by product. · 2 rows" || r["error"] != nil || r["note"] != nil {
		t.Errorf("the row: %v", r)
	}
	if got := groupOf(page, in); got != "Actuals at 2026-01-31" {
		t.Errorf("its group: %q", got)
	}
	if opts := r["options"].([]any); len(opts) != 2 || opts[0].(map[string]any)["value"] != pickChoice || opts[1].(map[string]any)["value"] != "" {
		t.Errorf("its choices: %v", opts)
	}
	if r["words"] != "The cash received and paid since the prior close, by product. · Blank: Every amount is taken as expected" {
		t.Errorf("its words with no file: %v", r["words"])
	}
	// A file picked: understood, refused, not found.
	bad := filepath.Join(dir, "actuals", "bad.csv")
	if err := os.WriteFile(bad, []byte("line,item,amount\nspia,premiums,1\nnope,claims,2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	said := reportingOK(t, s, "POST", "/api/valuation/file?name=ifrs17", map[string]any{"path": bad, "input": in})
	if said["name"] != "bad.csv" || !strings.HasSuffix(said["small"].(string), " · 2 rows") || said["line"] != "bad.csv line 3: nope is not a product of the model" || said["error"] != nil {
		t.Errorf("a file refused: %v", said)
	}
	// One cohort's item given twice, by the program's name for the cohort
	// and by its label: refused in words, the cohort by its label.
	twice := filepath.Join(dir, "actuals", "twice.csv")
	if err := os.WriteFile(twice, []byte("line,cohort,item,amount\nspia,payout/spia/2026/other/payout_co,outstanding_claims,123\nspia,Payout annuity (SPIA / DIA) 2026 · Other,outstanding_claims,123\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	said = reportingOK(t, s, "POST", "/api/valuation/file?name=ifrs17", map[string]any{"path": twice, "input": in})
	if said["line"] != "twice.csv: the rows on lines 2 and 3 both give outstanding claims for product spia, cohort Payout annuity (SPIA / DIA) 2026 · Other: give each amount once" {
		t.Errorf("a cohort given twice: %v", said)
	}
	said = reportingOK(t, s, "POST", "/api/valuation/file?name=ifrs17", map[string]any{"path": filepath.Join(dir, "actuals", "none.csv"), "input": in})
	if said["error"] != "none.csv cannot be found." {
		t.Errorf("a file not found: %v", said)
	}
	// Saved, relative to the valuation's file; refused alone when not found.
	good := filepath.Join(dir, "actuals", "2026-04-30.csv")
	page = reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"values": map[string]any{in: good}})
	if r := valuationRowOf(page, in); r["value_name"] != "2026-04-30.csv" {
		t.Errorf("after the save: %v", r)
	}
	file := filepath.Join(dir, "valuations", "ifrs17.yaml")
	text, _ := os.ReadFile(file)
	if !strings.Contains(string(text), "actuals: ../actuals/2026-04-30.csv") {
		t.Errorf("the valuation file:\n%s", text)
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"values": map[string]any{in: filepath.Join(dir, "none.csv")}})
	refused, _ := page["refused"].([]any)
	if len(refused) != 1 || refused[0].(map[string]any)["file"] != true || refused[0].(map[string]any)["text"] != "none.csv cannot be found." {
		t.Errorf("a file not found saved: %v", page["refused"])
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"values": map[string]any{in: nil}})
	if r := valuationRowOf(page, in); r["value"] != nil || r["small"] != r["words"] {
		t.Errorf("taken off: %v", r)
	}
	text, _ = os.ReadFile(file)
	if strings.Contains(string(text), "2026-01-31: {market: ../../market/2026-01-31.yaml, actuals") {
		t.Errorf("the actuals file is still named:\n%s", text)
	}
	// Another close's entry is untouched.
	if !strings.Contains(string(text), "2026-04-30: {market: ../../market/2026-04-30.yaml, actuals: ../actuals/2026-04-30.csv}") {
		t.Errorf("the next close's entry changed:\n%s", text)
	}
	var none map[string]any
	if code := doJSON(t, s, http.MethodPost, "/api/valuation/file?name=ifrs17", map[string]any{"path": bad, "input": "close:nope"}, &none); code != http.StatusNotFound {
		t.Errorf("a file for no file row: %d", code)
	}
}
