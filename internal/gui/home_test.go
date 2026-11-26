package gui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// homeModel writes a model with linked new sales in each mode and a
// new-sales-only line, a portfolio and a strategy, and four projections:
// run.yaml (every line, nier at 4.5%, two sensitivities, a finished run),
// projections/p2.yaml (a subset, asset_portfolio on every portfolio, one
// sensitivity named, a run that did not finish), projections/p3.yaml
// (asset_portfolio on the one portfolio by name, the same strategy, a
// sensitivities file that does not read, never run) and
// projections/p4.yaml (no financials). The model reads three interest
// rate scenarios; p3 runs 1-2 of them.
func homeModel(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	model := filepath.Join(root, "model")
	line := func(name, extra string) string {
		return "  - {name: " + name + ", product: fda, inforce_layout: l.yaml, assumptions: f.yaml" + extra + "}\n"
	}
	files := map[string]string{
		"projection.yaml": "valuation_date: 2026-01-31\nhorizon_years: 40\ntime_step: monthly\n" +
			"scenarios:\n  interest: scenarios/base_interest.yaml\n" +
			"asset_portfolios:\n  - {name: main, classes: [{name: main, file: bonds.csv, layout: b.yaml}]}\n  - {name: empty}\n" +
			"asset_strategies:\n  - {name: buy_70_30, file: strategies/buy.yaml}\n" +
			"lines_of_business:\n" +
			line("fda", ", inforce: a.csv") + line("fda_nb", ", new_sales_of: fda, new_business: plan.yaml") +
			line("myga", ", inforce: a.csv") + line("myga_nb", ", new_sales_of: myga, new_business: plan.yaml") +
			line("spda", ", new_business: plan.yaml") +
			"  - {name: term, product: term, inforce: a.csv, inforce_layout: l.yaml, assumptions: t.yaml}\n",
		"run.yaml":                           "projection: projection.yaml\nfinancials: fin_nier.yaml\nout: ../output\nsensitivities: sens.yaml\n",
		"projections/p2.yaml":                "projection: ../projection.yaml\nlines: [fda_nb, myga, spda]\nfinancials: ../fin_ap.yaml\nstrategy: buy_70_30\nout: ../../output/p2\nsensitivities: ../sens.yaml\nsensitivities_run: [b]\n",
		"projections/p3.yaml":                "projection: ../projection.yaml\nlines: [term]\nfinancials: ../fin_ap.yaml\nportfolios: [main]\nstrategy: buy_70_30\nout: ../../output/p3\nscenarios: 1-2\nsensitivities: ../bad_sens.yaml\n",
		"projections/p4.yaml":                "projection: ../projection.yaml\nfinancials: none\nout: ../../output/p4\n",
		"fin_nier.yaml":                      "investment_income: nier\nnier: 0.045\n",
		"fin_ap.yaml":                        "investment_income: asset_portfolio\n",
		"fa.yaml":                            "investment_income: nier\nnier: 0.03\n",
		"sens.yaml":                          "sensitivities:\n  - {name: a, financials: fa.yaml}\n  - {name: b, financials: fa.yaml}\n",
		"bad_sens.yaml":                      "sensitivities: [\n",
		"bonds.csv":                          "id\n",
		"../output/aggregate_summary.csv":    "x\n",
		"../output/p2/RUN_INCOMPLETE.txt":    "stopped\n",
		"../output/p2/aggregate_summary.csv": "x\n",
	}
	for rel, text := range files {
		p := filepath.Join(model, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	in := filepath.Join("..", "..", "testdata", "golden", "inputs")
	for src, dst := range map[string]string{"interest_scenarios_3.yaml": "base_interest.yaml", "interest_scenarios_3.csv": "interest_scenarios_3.csv"} {
		raw, err := os.ReadFile(filepath.Join(in, src))
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Join(model, "scenarios"), 0o755)
		os.WriteFile(filepath.Join(model, "scenarios", dst), raw, 0o644)
	}
	return &Server{prefs: prefs{RunFile: filepath.Join(model, "run.yaml")}}, model
}

func getHomeOf(t *testing.T, s *Server) homeResp {
	t.Helper()
	rec := httptest.NewRecorder()
	handle(s.getHome)(rec, httptest.NewRequest("GET", "/api/home", nil))
	var resp homeResp
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	return resp
}

func homeRow(t *testing.T, resp homeResp, name string) homeProjection {
	t.Helper()
	for _, p := range resp.Projections {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("no projection %s", name)
	return homeProjection{}
}

// products: "line mode [sales lines] also_in", one per product.
func productsText(ps []homeProduct) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, p.Line+" "+p.Mode+" ["+strings.Join(p.SalesLines, ",")+"] "+strings.Join(p.AlsoIn, ","))
	}
	return out
}

// Home's rows: the projections in /api/projections' order, each with the
// products it runs by mode (a parent with linked new sales in each mode, a
// new-sales-only line its own product), who else runs each, what backs
// it, its scenarios, the sensitivities it runs and its last run; a
// sensitivities file that does not read is that row's error.
func TestHome(t *testing.T) {
	s, _ := homeModel(t)
	resp := getHomeOf(t, s)
	if resp.Error != "" || resp.Model != "model" {
		t.Fatalf("model %q, error %q", resp.Model, resp.Error)
	}
	var names []string
	for _, p := range resp.Projections {
		names = append(names, p.Name)
	}
	if want := []string{"run", "p2", "p3", "p4"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("projections %v, want %v", names, want)
	}
	run, p2, p3, p4 := homeRow(t, resp, "run"), homeRow(t, resp, "p2"), homeRow(t, resp, "p3"), homeRow(t, resp, "p4")

	// Products and modes.
	if !run.Current || !run.EveryLine || p2.EveryLine || run.HorizonYears != 40 || run.ValuationDate != "2026-01-31" {
		t.Errorf("run: current %v, every line %v (p2 %v), %d years, valued %s", run.Current, run.EveryLine, p2.EveryLine, run.HorizonYears, run.ValuationDate)
	}
	if got, want := productsText(run.Products), []string{"fda both [fda_nb] p2,p4", "myga both [myga_nb] p2,p4", "spda sales [] p2,p4", "term inforce [] p3,p4"}; !reflect.DeepEqual(got, want) {
		t.Errorf("run's products %q, want %q", got, want)
	}
	if got, want := productsText(p2.Products), []string{"fda sales [fda_nb] run,p4", "myga inforce [] run,p4", "spda sales [] run,p4"}; !reflect.DeepEqual(got, want) {
		t.Errorf("p2's products %q, want %q", got, want)
	}
	if run.Products[3].Label == "" || run.Products[3].Label == "term" || run.Products[3].Product != "term" {
		t.Errorf("term's label %q", run.Products[3].Label)
	}

	// Assets.
	if a := run.Assets; a.Income != "nier" || a.NIERRate == nil || *a.NIERRate != 0.045 || len(a.Portfolios) != 0 || len(a.AlsoIn) != 0 {
		t.Errorf("run's assets %+v", a)
	}
	if a := p2.Assets; a.Income != "asset_portfolio" || !a.EveryPortfolio || !reflect.DeepEqual(a.Portfolios, []string{"main"}) || a.Strategy != "buy_70_30" || !reflect.DeepEqual(a.AlsoIn, []string{"p3"}) {
		t.Errorf("p2's assets %+v", a)
	}
	if a := p3.Assets; a.EveryPortfolio || !reflect.DeepEqual(a.Portfolios, []string{"main"}) || !reflect.DeepEqual(a.AlsoIn, []string{"p2"}) {
		t.Errorf("p3's assets %+v", a)
	}
	if a := p4.Assets; a.Income != "none" || a.NIERRate != nil || len(a.AlsoIn) != 0 || a.Error != "" {
		t.Errorf("p4's assets %+v", a)
	}

	// Scenarios: the model's set, shared by all four.
	if sc := run.Scenarios; sc.InterestSet != "base" || sc.Total != 3 || sc.Count != 1 || sc.Run != "1" || !reflect.DeepEqual(sc.AlsoIn, []string{"p2", "p3", "p4"}) {
		t.Errorf("run's scenarios %+v", sc)
	}
	if sc := p3.Scenarios; sc.Count != 2 || sc.Total != 3 || sc.Run != "1-2" {
		t.Errorf("p3's scenarios %+v", sc)
	}

	// Sensitivities.
	if !reflect.DeepEqual(run.Sensitivities, []string{"a", "b"}) || !reflect.DeepEqual(p2.Sensitivities, []string{"b"}) || len(p4.Sensitivities) != 0 || run.SensitivitiesError != "" {
		t.Errorf("sensitivities: run %v (%s), p2 %v, p4 %v", run.Sensitivities, run.SensitivitiesError, p2.Sensitivities, p4.Sensitivities)
	}
	if p3.SensitivitiesError == "" || len(p3.Sensitivities) != 0 {
		t.Errorf("p3's unreadable sensitivities: %v, error %q", p3.Sensitivities, p3.SensitivitiesError)
	}

	// Last runs: finished, did not finish, none.
	if run.LastRun == nil || run.LastRun.Incomplete != "" {
		t.Errorf("run's last run %+v", run.LastRun)
	}
	if p2.LastRun == nil || p2.LastRun.Incomplete == "" {
		t.Errorf("p2's last run %+v", p2.LastRun)
	}
	if p3.LastRun != nil {
		t.Errorf("p3's last run %+v", p3.LastRun)
	}
}

// No model: Home is the start screen (MF1b): no rows, no error text; a
// run file whose model is not on the disk is no model too.
func TestHomeNoModel(t *testing.T) {
	s := &Server{}
	resp := getHomeOf(t, s)
	if !resp.NoModel || resp.Error != "" || len(resp.Projections) != 0 {
		t.Errorf("no model: %+v", resp)
	}
	s, err := New(filepath.Join(t.TempDir(), "config", "run.yaml"), Options{ConfigDir: t.TempDir(), HomeDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if resp := getHomeOf(t, s); !resp.NoModel || resp.Error != "" {
		t.Errorf("a model not on the disk: %+v", resp)
	}
}
