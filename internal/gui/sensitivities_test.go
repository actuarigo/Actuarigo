package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// newModel writes a run file and a projection with one preneed line, and
// returns a server whose current run file is it.
func newModel(t *testing.T) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	proj := `valuation_date: 2026-01-31
horizon_years: 10
time_step: monthly
lines_of_business:
  - {name: preneed, product: preneed, inforce: mp.csv, inforce_layout: layout.yaml, assumptions: liability_assumptions.yaml}
`
	os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644)
	run := filepath.Join(dir, "run.yaml")
	if err := runner.SaveRunFile(run, runner.RunFile{Projection: "projection.yaml", Out: "out", PolicySummary: true}); err != nil {
		t.Fatal(err)
	}
	return &Server{prefs: prefs{RunFile: run}}, dir
}

func call(t *testing.T, s *Server, method, url string, body any) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, url, bytes.NewReader(raw))
	handle(s.createSensitivity)(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
	return out
}

// A new sensitivity writes, for each line, an override that only extends
// the line's assumptions and names itself, adds it to the sensitivities
// file and points the run file at it; duplicate copies it, remove drops it.
func TestSensitivitiesPage(t *testing.T) {
	s, dir := newModel(t)
	td, _ := filepath.Abs("../../testdata")
	raw, _ := os.ReadFile(filepath.Join(td, "liability_assumptions.yaml"))
	os.WriteFile(filepath.Join(dir, "liability_assumptions.yaml"), bytes.ReplaceAll(raw, []byte("../tables/"), []byte(filepath.Join(td, "../tables")+"/")), 0o644)
	raw, _ = os.ReadFile(filepath.Join(td, "financials.yaml"))
	os.WriteFile(filepath.Join(dir, "fin.yaml"), raw, 0o644)
	rf, _ := runner.LoadRunFile(s.prefs.RunFile)
	rf.Financials = "fin.yaml"
	runner.SaveRunFile(s.prefs.RunFile, rf)

	out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Name: "mort_up", Lines: []string{"preneed"}, Financials: true})
	if out["ok"] != true {
		t.Fatalf("create: %v", out)
	}
	over := filepath.Join(dir, "sens", "preneed_mort_up.yaml")
	text, _ := os.ReadFile(over)
	if !strings.Contains(string(text), "extends: ../liability_assumptions.yaml\nbasis_name: preneed mort_up\n") {
		t.Fatalf("override:\n%s", text)
	}
	if b, err := assumptions.LoadBasis(over); err != nil || b.Name != "preneed mort_up" || len(b.SourceFiles) != 2 {
		t.Fatalf("override loads: %v %v", b, err)
	}
	if text, _ := os.ReadFile(filepath.Join(dir, "sens", "financials_mort_up.yaml")); !strings.Contains(string(text), "extends: ../fin.yaml\n") {
		t.Fatalf("financials override:\n%s", text)
	}
	rf, _ = runner.LoadRunFile(s.prefs.RunFile)
	if rf.Sensitivities != "sensitivities.yaml" {
		t.Fatalf("run file sensitivities = %q", rf.Sensitivities)
	}
	list, err := runner.LoadSensitivities(filepath.Join(dir, "sensitivities.yaml"))
	if err != nil || len(list) != 1 || list[0].Lines["preneed"] != over {
		t.Fatalf("sensitivities file: %+v %v", list, err)
	}
	// Taken names are refused (the page never sends one: SN3b §3.2).
	for _, req := range []createSensReq{{Name: "mort_up", Lines: []string{"preneed"}}, {Name: "base", Lines: []string{"preneed"}}, {Name: "a b", Lines: []string{"preneed"}}} {
		if out := call(t, s, "POST", "/api/sensitivities/create", req); out["ok"] != false {
			t.Errorf("%+v should be refused: %v", req, out)
		}
	}
	// Nothing ticked is made (SN3b §3.4): an every-product file holding
	// nothing, which loads; then removed again.
	if out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Name: "x"}); out["ok"] != true {
		t.Fatalf("nothing ticked: %v", out)
	}
	if got, err := runner.LoadSensitivities(filepath.Join(dir, "sensitivities.yaml")); err != nil || len(got) != 2 || got[1].AllLines == "" {
		t.Fatalf("nothing ticked: %+v %v", got, err)
	}
	{
		sp := filepath.Join(dir, "sensitivities.yaml")
		req := reqFrom(apiGetDoc(t, s, docSensitivities, sp, ""), "")
		req.Values["sensitivities"] = req.Values["sensitivities"].([]any)[:1]
		if out := apiSaveDoc(t, s, req); out["ok"] != true {
			t.Fatalf("remove x: %v", out)
		}
	}

	out = call(t, s, "POST", "/api/sensitivities/create", createSensReq{Path: filepath.Join(dir, "sensitivities.yaml"), Name: "mort_up_2", From: "mort_up"})
	if out["ok"] != true {
		t.Fatalf("duplicate: %v", out)
	}
	if text, _ := os.ReadFile(filepath.Join(dir, "sens", "preneed_mort_up_2.yaml")); !strings.Contains(string(text), "basis_name: preneed mort_up_2") || !strings.Contains(string(text), "extends: ../liability_assumptions.yaml") {
		t.Fatalf("duplicate:\n%s", text)
	}

	// Removing one is a save of the sensitivities document without it.
	sp := filepath.Join(dir, "sensitivities.yaml")
	d := apiGetDoc(t, s, docSensitivities, sp, "")
	req := reqFrom(d, "")
	req.Values["sensitivities"] = req.Values["sensitivities"].([]any)[1:]
	if out := apiSaveDoc(t, s, req); out["ok"] != true {
		t.Fatalf("remove: %v", out)
	}
	list, err = runner.LoadSensitivities(sp)
	if err != nil || len(list) != 1 || list[0].Name != "mort_up_2" || list[0].Financials == "" {
		t.Fatalf("after remove: %+v %v", list, err)
	}
}

// almModel is newModel with a preneed line on the testdata files,
// financials on a fixed rate and the starter portfolio and strategy added
// (startPortfolio): a model with one portfolio, starter, and one strategy,
// starter_fixed, which the run selects.
func almModel(t *testing.T) (*Server, string) {
	t.Helper()
	s, dir := newModel(t)
	td, _ := filepath.Abs("../../testdata")
	proj := `valuation_date: 2026-01-31
horizon_years: 10
time_step: monthly
lines_of_business:
  - {name: preneed, product: preneed, inforce: ` + filepath.Join(td, "modelpoints.csv") + `, inforce_layout: ` + filepath.Join(td, "inforce", "actuarigo_standard.yaml") + `, assumptions: ` + filepath.Join(td, "liability_assumptions.yaml") + `}
`
	os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644)
	os.WriteFile(filepath.Join(dir, "fin.yaml"), []byte("format_version: 2\n\nnier: 0.04\ninitial_surplus: 500000\n"), 0o644)
	rf, _ := runner.LoadRunFile(s.prefs.RunFile)
	rf.Financials = "fin.yaml"
	runner.SaveRunFile(s.prefs.RunFile, rf)
	if _, err := s.startPortfolio(); err != nil {
		t.Fatalf("the starter portfolio: %v", err)
	}
	return s, dir
}

// An asset stress writes, by what it changes: an all-portfolios file
// holding format_version only; an override per portfolio extending its
// assumptions; a model strategy's name; or a variant of the projection's
// strategy, a file extending it. Each is in the sensitivities file as the
// runner reads it, the run checks with them, and a later line sensitivity
// keeps them. Duplicate copies the files.
func TestAssetSensitivity(t *testing.T) {
	s, dir := almModel(t)
	sp := filepath.Join(dir, "sensitivities.yaml")
	for _, req := range []createSensReq{
		{Name: "every", AllPortfolios: true},
		{Name: "starter_up", Portfolios: []string{"starter"}},
		{Name: "hold", Strategy: "none"},
		{Name: "variant", StrategyVariant: true},
	} {
		if out := call(t, s, "POST", "/api/sensitivities/create", req); out["ok"] != true {
			t.Fatalf("%s: %v", req.Name, out)
		}
	}
	if text, _ := os.ReadFile(filepath.Join(dir, "sens", "all_portfolios_every.yaml")); !strings.HasSuffix(string(text), "\nformat_version: 3\n") {
		t.Errorf("all-portfolios file:\n%s", text)
	}
	if text, _ := os.ReadFile(filepath.Join(dir, "sens", "starter_starter_up.yaml")); !strings.Contains(string(text), "extends: ../assets/portfolio_assumptions.yaml\n") {
		t.Errorf("portfolio override:\n%s", text)
	}
	if text, _ := os.ReadFile(filepath.Join(dir, "sens", "strategy_variant.yaml")); !strings.Contains(string(text), "extends: ../strategies/starter_fixed.yaml\n") {
		t.Errorf("strategy variant:\n%s", text)
	}
	// A line sensitivity rewrites the file: the asset entries stay.
	if out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Name: "lapse", Lines: []string{"preneed"}}); out["ok"] != true {
		t.Fatalf("line sensitivity: %v", out)
	}
	list, err := runner.LoadSensitivities(sp)
	if err != nil || len(list) != 5 {
		t.Fatalf("sensitivities: %+v %v", list, err)
	}
	if list[0].AllPortfolios != filepath.Join(dir, "sens", "all_portfolios_every.yaml") || list[1].Portfolios["starter"] != filepath.Join(dir, "sens", "starter_starter_up.yaml") ||
		list[2].Strategy != "none" || list[3].StrategyFile != filepath.Join(dir, "sens", "strategy_variant.yaml") {
		t.Errorf("read back: %+v", list)
	}
	rf, _ := runner.LoadRunFile(s.prefs.RunFile)
	opt := rf.Options(s.prefs.RunFile)
	opt.Reserves, opt.Nonforfeiture = "none", "none"
	if err := runner.Check(opt); err != nil {
		t.Fatalf("the run with the sensitivities: %v", err)
	}
	for _, from := range []string{"starter_up", "variant"} {
		if out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Path: sp, Name: from + "_2", From: from}); out["ok"] != true {
			t.Fatalf("duplicate %s: %v", from, out)
		}
	}
	list, _ = runner.LoadSensitivities(sp)
	if len(list) != 7 || list[5].Portfolios["starter"] != filepath.Join(dir, "sens", "starter_starter_up_2.yaml") || list[6].StrategyFile != filepath.Join(dir, "sens", "strategy_variant_2.yaml") {
		t.Errorf("duplicates: %+v", list[5:])
	}
	// A second asset stress of the same name is refused.
	if out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Name: "every", AllPortfolios: true}); out["ok"] != false {
		t.Errorf("taken name: %v", out)
	}
}

// An asset stress on a model with no asset portfolio is refused with a
// link to Assets, and writes nothing.
func TestAssetSensitivityNoPortfolio(t *testing.T) {
	s, dir := newModel(t)
	out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Name: "a", AllPortfolios: true})
	if out["ok"] != false || out["link"] != "#/assets/portfolios" || !strings.Contains(fmt.Sprint(out["errors"]), "no asset portfolios to change") {
		t.Errorf("%v", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "sens")); err == nil {
		t.Error("files written")
	}
}

// A sensitivity on every line writes one all-lines file holding
// format_version only; it opens with nothing set, saves only the keys set,
// says where it does not apply, and Duplicate copies it.
func TestAllLinesSensitivity(t *testing.T) {
	s, dir := newModel(t)
	td, _ := filepath.Abs("../../testdata")
	raw, _ := os.ReadFile(filepath.Join(td, "liability_assumptions.yaml"))
	os.WriteFile(filepath.Join(dir, "liability_assumptions.yaml"), bytes.ReplaceAll(raw, []byte("../tables/"), []byte(filepath.Join(td, "../tables")+"/")), 0o644)
	out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Name: "lapse_up", AllLines: true})
	if out["ok"] != true {
		t.Fatalf("create: %v", out)
	}
	all := filepath.Join(dir, "sens", "all_lapse_up.yaml")
	text, _ := os.ReadFile(all)
	if !strings.HasSuffix(string(text), "\nformat_version: 2\n") {
		t.Fatalf("all-lines file:\n%s", text)
	}
	sp := filepath.Join(dir, "sensitivities.yaml")
	list, err := runner.LoadSensitivities(sp)
	if err != nil || len(list) != 1 || list[0].AllLines != all || len(list[0].LineOrder) != 0 {
		t.Fatalf("sensitivities file: %+v %v", list, err)
	}

	rec := httptest.NewRecorder()
	handle(s.getDoc)(rec, httptest.NewRequest("GET", "/api/doc?all_lines=1&path="+all, nil))
	var d docResp
	json.Unmarshal(rec.Body.Bytes(), &d)
	if !d.AllLines || len(d.Overrides) != 0 || d.Values["lapse.scalar"] != nil || d.Values["discount_rate"] != nil || len(d.Errors) != 0 {
		t.Fatalf("opened: %+v", d)
	}
	d.Values["lapse.scalar"] = []any{map[string]any{"when": map[string]any{}, "value": 1.1}}
	req := docReq{Kind: docLiability, Path: all, Values: d.Values, Overrides: []string{"lapse.scalar"}, AllLines: true}
	if out := apiSaveDoc(t, s, req); out["ok"] != true {
		t.Fatalf("save: %v", out)
	}
	text, _ = os.ReadFile(all)
	var body []string
	for _, l := range strings.Split(string(text), "\n") {
		if l != "" && !strings.HasPrefix(l, "#") {
			body = append(body, l)
		}
	}
	if b := strings.Join(body, "\n"); b != "format_version: 2\nlapse:\n  scalar:\n    - {value: 1.1}" && b != "format_version: 2\nlapse:\n  scalar: 1.1" {
		t.Fatalf("saved:\n%s", text)
	}

	rec = httptest.NewRecorder()
	handle(s.sensitivityEffects)(rec, httptest.NewRequest("GET", "/api/sensitivities/effects", nil))
	if !strings.Contains(rec.Body.String(), `"line":"preneed"`) || !strings.Contains(rec.Body.String(), `"not_applied":[]`) {
		t.Errorf("effects: %s", rec.Body.String())
	}

	out = call(t, s, "POST", "/api/sensitivities/create", createSensReq{Path: sp, Name: "lapse_up_2", From: "lapse_up"})
	if out["ok"] != true {
		t.Fatalf("duplicate: %v", out)
	}
	if dup, _ := os.ReadFile(filepath.Join(dir, "sens", "all_lapse_up_2.yaml")); string(dup) != string(text) {
		t.Errorf("duplicate:\n%s", dup)
	}
	if list, _ := runner.LoadSensitivities(sp); len(list) != 2 || list[1].AllLines != filepath.Join(dir, "sens", "all_lapse_up_2.yaml") {
		t.Errorf("after duplicate: %+v", list)
	}
}
