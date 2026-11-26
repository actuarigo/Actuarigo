package gui

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// scenarioSetsModel writes a model folder whose projection reads
// scenarios/base.yaml (three scenarios), with another set in
// scenarios/out/sba.yaml, the model's own projection run.yaml and two more,
// projections/plan.yaml and projections/sba.yaml, on the model.
func scenarioSetsModel(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	model := filepath.Join(root, "model")
	layout, err := os.ReadFile("../../testdata/interest_scenarios_3.yaml")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../testdata/interest_scenarios_3.csv")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"projection.yaml":         "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nscenarios:\n  interest: scenarios/base.yaml\n  run: 1-3\nlines_of_business:\n  - {name: fda, product: fda, inforce: a.csv, inforce_layout: l.yaml, assumptions: f.yaml}\n",
		"run.yaml":                "projection: projection.yaml\nout: ../output\n",
		"projections/plan.yaml":   "projection: ../projection.yaml\nout: ../../output/plan\n",
		"projections/sba.yaml":    "projection: ../projection.yaml\nout: ../../output/sba\n",
		"scenarios/base.yaml":     string(layout),
		"scenarios/out/sba.yaml":  string(layout),
		"scenarios/out/note.yaml": "a: 1\n",
	}
	for rel, text := range files {
		p := filepath.Join(model, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"scenarios", "scenarios/out"} {
		os.WriteFile(filepath.Join(model, d, "interest_scenarios_3.csv"), data, 0o644)
	}
	return &Server{prefs: prefs{RunFile: filepath.Join(model, "run.yaml")}}, model
}

// Economics › Scenario sets: the layouts in the model's folder (a YAML
// that is not one left out), each with its count, tenors and the
// projections reading it, following a projection that picks its own.
func TestScenarioSetsList(t *testing.T) {
	s, model := scenarioSetsModel(t)
	sets := s.scenarioSets().Sets
	if len(sets) != 2 || sets[0].Name != "base" || sets[0].Count != 3 || !reflect.DeepEqual(sets[0].ReadBy, []string{"run", "plan", "sba"}) ||
		sets[1].Name != "sba" || sets[1].Kind != "interest" || !reflect.DeepEqual(sets[1].Labels, []string{"3m", "5y", "10y"}) || len(sets[1].ReadBy) != 0 {
		t.Errorf("sets before: %+v", sets)
	}
	sbaRun := filepath.Join(model, "projections", "sba.yaml")
	sbaSet := filepath.Join(model, "scenarios", "out", "sba.yaml")
	if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "override", RunFile: sbaRun, Set: map[string]any{"scenarios.interest": sbaSet}}); code != 200 {
		t.Fatalf("override: %d %s", code, body)
	}
	sets = s.scenarioSets().Sets
	if len(sets) != 2 || !reflect.DeepEqual(sets[0].ReadBy, []string{"run", "plan"}) || !reflect.DeepEqual(sets[1].ReadBy, []string{"sba"}) {
		t.Errorf("sets after sba picks its own: %+v", sets)
	}
}

// The search index names the current projection's set (to its Settings
// card) and every set in the model's folder (to Scenario sets).
func TestScenarioSetSearch(t *testing.T) {
	s, _ := scenarioSetsModel(t)
	var settings, list []string
	for _, e := range s.buildSearchIndex() {
		if e.Title == "base" && e.Route == fieldRoute("#/projection", "field-scenarios.interest") {
			settings = append(settings, e.Detail)
		}
		if e.Route == "#/economics/sets" && e.Kind == "file" {
			list = append(list, e.Title)
		}
	}
	if !reflect.DeepEqual(settings, []string{"Interest rate scenarios in run"}) || !reflect.DeepEqual(list, []string{"base", "sba"}) {
		t.Errorf("settings %v, list %v", settings, list)
	}
}
