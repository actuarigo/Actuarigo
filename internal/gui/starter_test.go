package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// The embedded starter portfolio is the frozen old ALM example's
// (testdata/examples_legacy/alm/) assets/, formats/assets/ and strategies/,
// file for file.
func TestStarterAssetsMatchExample(t *testing.T) {
	const example = "../../testdata/examples_legacy/alm"
	var names []string
	for _, sub := range []string{"assets", "formats/assets", "strategies"} {
		des, err := os.ReadDir(filepath.Join(example, sub))
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range des {
			if !d.IsDir() {
				names = append(names, sub+"/"+d.Name())
			}
		}
	}
	emb, err := starterFiles()
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	slices.Sort(emb)
	if !slices.Equal(names, emb) {
		t.Fatalf("embedded %v, example %v", emb, names)
	}
	for _, n := range names {
		want, _ := os.ReadFile(filepath.Join(example, n))
		got, _ := starterFS.ReadFile(path.Join(starterDir, n))
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs from the example's: copy testdata/examples_legacy/alm/%s to internal/gui/starter/%s", n, n, n)
		}
	}
}

// starterModel writes a model valued at date with financials on a fixed
// rate; projection adds to the projection file (a scenarios block).
func starterModel(t *testing.T, date, projection string, extra map[string]string) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	model := filepath.Join(root, "model")
	files := map[string]string{
		"projection.yaml": "valuation_date: " + date + "\nhorizon_years: 10\ntime_step: monthly\n" + projection +
			"lines_of_business:\n  - {name: x, product: fda, inforce: a.csv, inforce_layout: l.yaml, assumptions: f.yaml}\n",
		"run.yaml":        "projection: projection.yaml\nreserves: none\nfinancials: financials.yaml\nout: ../output\n",
		"financials.yaml": "# Statements.\nformat_version: 2\n\nnier: 0.04   # the earned rate\ninitial_surplus: 1000\n",
	}
	for k, v := range extra {
		files[k] = v
	}
	for rel, text := range files {
		p := filepath.Join(model, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &Server{prefs: prefs{RunFile: filepath.Join(model, "run.yaml")}}, model
}

func postStarter(t *testing.T, s *Server) (ok bool, errs []string) {
	t.Helper()
	rec := httptest.NewRecorder()
	handle(s.starterAssets)(rec, httptest.NewRequest("POST", "/api/assets/starter", nil))
	var resp struct {
		OK     bool     `json:"ok"`
		Errors []string `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	return resp.OK, resp.Errors
}

// From a model on a fixed rate with no scenarios: the starter's files
// beside the model (the holdings' maturities moved as many months as the
// model's date is from the starter's, a month-end kept one), the model
// listing the portfolio and the strategy and naming the starter's curve,
// the run on the strategy, the financials on the portfolio (nier gone,
// their other lines as they were); and they load. A second start is
// refused.
func TestStartPortfolio(t *testing.T) {
	s, model := starterModel(t, "2027-03-31", "", nil)
	if ok, errs := postStarter(t, s); !ok {
		t.Fatalf("not started: %v", errs)
	}
	for _, f := range []string{"assets/portfolio_assumptions.yaml", "formats/assets/starter_bonds.yaml", "strategies/starter_fixed.yaml", "assets/spreads.csv", "assets/interest_scenarios.yaml"} {
		if _, err := os.Stat(filepath.Join(model, f)); err != nil {
			t.Errorf("%s not copied", f)
		}
	}
	h := read(t, filepath.Join(model, "assets", "holdings.csv"))
	if !strings.Contains(h, "T1,fixed,600000,600000,602000,0.0420,2,2028-09-30,") || !strings.Contains(h, "C2,fixed,500000,520000,515000,0.0600,2,2037-05-15,") {
		t.Errorf("maturities not moved 14 months:\n%s", h)
	}
	proj := read(t, filepath.Join(model, "projection.yaml"))
	for _, want := range []string{"name: starter", "layout: formats/assets/starter_bonds.yaml", "assumptions: assets/portfolio_assumptions.yaml", "name: starter_fixed", "interest: assets/interest_scenarios.yaml"} {
		if !strings.Contains(proj, want) {
			t.Errorf("projection.yaml lacks %q:\n%s", want, proj)
		}
	}
	if run := read(t, filepath.Join(model, "run.yaml")); !strings.Contains(run, "strategy: starter_fixed") {
		t.Errorf("run.yaml:\n%s", run)
	}
	fin := read(t, filepath.Join(model, "financials.yaml"))
	for _, want := range []string{"# Statements.", "investment_income: asset_portfolio", "initial_surplus: 1000", "scale_to: liabilities_plus_surplus"} {
		if !strings.Contains(fin, want) {
			t.Errorf("financials.yaml lacks %q:\n%s", want, fin)
		}
	}
	if strings.Contains(fin, "nier") || strings.Contains(fin, "\nassets:") {
		t.Errorf("nier or assets: in the financials:\n%s", fin)
	}
	set, err := projection.LoadSettings(filepath.Join(model, "projection.yaml"))
	if err != nil || len(set.Portfolios) != 1 || len(set.Strategies) != 1 {
		t.Fatalf("the model does not load with the starter: %v", err)
	}
	if ok, errs := postStarter(t, s); ok || !strings.Contains(strings.Join(errs, " "), "already") {
		t.Errorf("second start: %v %v", ok, errs)
	}
}

// A projection that names its interest rate scenarios keeps them: the
// model does not name the starter's curve.
func TestStartPortfolioKeepsCurve(t *testing.T) {
	s, model := starterModel(t, "2026-01-31", "scenarios:\n  interest: curve.yaml\n", map[string]string{
		"curve.yaml": "name: c\nfile: {path: curve.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 3m, column: 3m}\n  - {tenor: 10y, column: 10y}\n",
		"curve.csv":  "scenario,time,3m,10y\n1,0,0.03,0.04\n",
	})
	if ok, errs := postStarter(t, s); !ok {
		t.Fatalf("not started: %v", errs)
	}
	if proj := read(t, filepath.Join(model, "projection.yaml")); strings.Contains(proj, "assets/interest_scenarios.yaml") {
		t.Errorf("projection:\n%s", proj)
	}
	if h, _ := starterFS.ReadFile(path.Join(starterDir, "assets/holdings.csv")); read(t, filepath.Join(model, "assets", "holdings.csv")) != string(h) {
		t.Error("holdings changed at the starter's own date")
	}
}

// When the result does not load (the projection's curve has no 3-month
// rate for the cash account), every change is undone and the errors said.
func TestStartPortfolioUndone(t *testing.T) {
	s, model := starterModel(t, "2026-01-31", "scenarios:\n  interest: curve.yaml\n", map[string]string{
		"curve.yaml": "name: c\nfile: {path: curve.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 5y, column: 5y}\n",
		"curve.csv":  "scenario,time,5y\n1,0,0.04\n",
	})
	fin := read(t, filepath.Join(model, "financials.yaml"))
	proj := read(t, filepath.Join(model, "projection.yaml"))
	ok, errs := postStarter(t, s)
	if ok || !strings.Contains(strings.Join(errs, " "), "3m") {
		t.Fatalf("started: %v %v", ok, errs)
	}
	if read(t, filepath.Join(model, "financials.yaml")) != fin || read(t, filepath.Join(model, "projection.yaml")) != proj {
		t.Error("the financials or the model were not put back")
	}
	for _, d := range []string{"assets", "strategies", "formats/assets"} {
		if des, _ := os.ReadDir(filepath.Join(model, d)); len(des) != 0 {
			t.Errorf("%s/ holds %d files", d, len(des))
		}
	}
}

// Financials naming a legacy asset file that does not exist are not
// saved; the errors name the file and say how to fix it.
func TestFinancialsSaveNamesAssetFile(t *testing.T) {
	s, model := starterModel(t, "2026-01-31", "", nil)
	fin := filepath.Join(model, "financials.yaml")
	d, err := s.loadDoc(docFinancials, fin, "")
	if err != nil {
		t.Fatal(err)
	}
	d.Values["investment_income"], d.Values["assets"] = "asset_portfolio", "assets/assets.yaml"
	body, _ := json.Marshal(docReq{Kind: docFinancials, Path: fin, Values: d.Values})
	rec := httptest.NewRecorder()
	handle(s.saveDoc)(rec, httptest.NewRequest("POST", "/api/doc", bytes.NewReader(body)))
	var resp struct {
		Saved  bool     `json:"saved"`
		Errors []string `json:"errors"`
	}
	json.Unmarshal(rec.Body.Bytes(), &resp)
	all := strings.Join(resp.Errors, "\n")
	if resp.Saved || !strings.Contains(all, "assets.yaml does not load") || !strings.Contains(all, "actuarigo upgrade") {
		t.Errorf("saved %v, errors:\n%s", resp.Saved, all)
	}
}

// A projection naming no curve whose line names its own (the deprecated
// per-block key): the starter is refused, saying to move the scenario keys
// first, and every change undone.
func TestStartPortfolioLineOwnCurve(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	raw, _ := os.ReadFile(filepath.Join(td, "liability_assumptions_fda.yaml"))
	if !strings.Contains(string(raw), "interest_scenarios:") {
		t.Skip("the FDA fixture names no curve of its own")
	}
	s, model := starterModel(t, "2026-01-31", "", nil)
	proj := read(t, filepath.Join(model, "projection.yaml"))
	os.WriteFile(filepath.Join(model, "projection.yaml"), []byte(strings.Replace(proj, "assumptions: f.yaml", "assumptions: "+filepath.Join(td, "liability_assumptions_fda.yaml"), 1)), 0o644)
	proj = read(t, filepath.Join(model, "projection.yaml"))
	ok, errs := postStarter(t, s)
	if ok || !strings.Contains(strings.Join(errs, " "), "upgrade-scenarios") {
		t.Fatalf("started: %v %v", ok, errs)
	}
	if read(t, filepath.Join(model, "projection.yaml")) != proj {
		t.Error("the model was not put back")
	}
}
