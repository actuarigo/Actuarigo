package gui

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting/period"
)

func TestReportingDisplayDoesNotProjectAoC(t *testing.T) {
	was := runner.StoreAnyBuild(true)
	defer runner.StoreAnyBuild(was)
	s, model := reportingServer(t)
	setup := reportingOK(t, s, "GET", "/api/reporting/setup", nil)
	// SYNTHETIC TEST FIXTURE: an ordinary named-curve PV and sum ladder.
	// This tests the display boundary independently of regulatory methods;
	// the EBS two-period browser separately exercises the coupled fixture.
	pkg := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(model)))), "regimes", "inspection")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	planFile := filepath.Join(pkg, "plan.yaml")
	planText := `# SYNTHETIC inspection fixture, no prescribed assumptions.
regime: inspection
label: Inspection fixture
steps:
 - {id: market, kind: snapshot, source: market}
 - {id: base, kind: run, per: block, scenarios: market.ebs_sa}
 - {id: pv, label: Value, kind: derived, per: block, fn: pv_at_curve, of: [base], args: {curve: market.ebs_sa}}
 - {id: tp, label: Total, kind: compose, per: block, fn: sum, level: block, of: [pv]}
 - {id: tp_entity, label: Total, kind: compose, per: entity, fn: sum, level: entity, of: [tp]}
 - {id: close, kind: balances, write: [tp, pv]}
movements:
 - {name: Test economic change, row: economic}
output: waterfall
`
	if err := os.WriteFile(planFile, []byte(planText), 0o644); err != nil {
		t.Fatal(err)
	}
	setupFile := setup["file"].(string)
	rel, err := filepath.Rel(filepath.Dir(setupFile), pkg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(setupFile, []byte("basis: "+filepath.ToSlash(rel)+"\nhorizon_years: 15\ncloses: periods\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	market := filepath.Join(filepath.Dir(model), "reporting/market.yaml")
	newTestPeriod(t, s, "2026-01-31", "none", map[string][]string{"market": {market}})
	f, _, err := s.reportingFolder("", nil)
	if err != nil {
		t.Fatal(err)
	}
	jan, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if result, err := jan.Run(context.Background()); err != nil || len(result.Open) > 0 || len(result.Failed) > 0 {
		t.Fatalf("January: %+v %v", result, err)
	}
	if err := jan.Sign("synthetic inspector"); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{model, market} {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(strings.ReplaceAll(string(body), "2026-01-31", "2026-04-30")), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	newTestPeriod(t, s, "2026-04-30", "2026-01-31", map[string][]string{"market": {market}})
	checkReads := func(complete bool) {
		t.Helper()
		before := runner.EngineRuns()
		for i := 0; i < 2; i++ {
			for _, path := range []string{"/api/reporting/periods/2026-04-30", "/api/reporting/periods/2026-04-30/graph", "/api/reporting/periods/2026-04-30/results", "/api/reporting/periods/2026-04-30/requirements", "/api/reporting/periods/2026-04-30/movements", "/api/reporting/setup?period=2026-04-30"} {
				reportingOK(t, s, "GET", path, nil)
			}
		}
		if delta := runner.EngineRuns() - before; delta != 0 {
			t.Fatalf("GET display projected %d lines (complete=%v)", delta, complete)
		}
		graph := reportingOK(t, s, "GET", "/api/reporting/periods/2026-04-30/graph", nil)
		if !complete && !strings.Contains(graph["preview_note"].(string), "base declarations only") {
			t.Fatalf("draft invented AoC preview: %v", graph)
		}
		if complete {
			found := false
			for _, item := range graph["nodes"].([]any) {
				found = found || strings.HasPrefix(item.(map[string]any)["id"].(string), "aoc/")
			}
			if !found {
				t.Fatal("completed actual rung graph was not retained")
			}
		}
	}
	checkReads(false)
	apr, err := f.Get("2026-04-30")
	if err != nil {
		t.Fatal(err)
	}
	if result, err := apr.Run(context.Background()); err != nil || len(result.Open) > 0 || len(result.Failed) > 0 {
		t.Fatalf("April: %+v %v", result, err)
	}
	if _, err := os.Stat(filepath.Join(apr.Dir, period.MovementsFile)); err != nil {
		t.Fatalf("no actual completed AoC: %v", err)
	}
	checkReads(true)
	path := filepath.Join(apr.Dir, period.ResultsFolder, period.DisplayGraphFile)
	cold, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	graph, err := period.DecodeDisplayGraph(cold)
	if err != nil || len(graph.Ladders) != 1 || len(graph.Ladders[0].Rungs) != 9 {
		t.Fatalf("actual ladder metadata: %+v %v", graph, err)
	}
	written, err := s.reportingNodeFiles(apr)
	if err != nil {
		t.Fatal(err)
	}
	aliases := []string{}
	for alias := range graph.Aliases {
		aliases = append(aliases, alias)
	}
	slices.Sort(aliases)
	aliasFound := false
	for _, alias := range aliases {
		canonical := graph.Aliases[alias]
		exists := slices.ContainsFunc(written, func(node map[string]any) bool { return node["id"] == canonical })
		if !exists {
			continue
		}
		before := runner.EngineRuns()
		detail := reportingOK(t, s, "GET", "/api/reporting/node?period=2026-04-30&id="+url.QueryEscape(alias), nil)
		if detail["id"] != canonical || detail["canonical_id"] != canonical || detail["requested_id"] != alias || runner.EngineRuns() != before {
			t.Fatalf("actual alias provenance: %v", detail)
		}
		aliasFound = true
		break
	}
	if !aliasFound {
		t.Fatal("actual shared-rung fixture supplied no written alias")
	}
	before := runner.EngineRuns()
	if result, err := apr.Run(context.Background()); err != nil || len(result.Open) > 0 || len(result.Failed) > 0 {
		t.Fatalf("warm April: %+v %v", result, err)
	}
	if delta := runner.EngineRuns() - before; delta != 0 {
		t.Fatalf("warm April projected %d", delta)
	}
	warm, err := os.ReadFile(path)
	if err != nil || string(cold) != string(warm) {
		t.Fatalf("actual ladder readback changed on warm run: %v", err)
	}
	if err := apr.Sign("synthetic inspector"); err != nil {
		t.Fatal(err)
	}
	if verified, err := f.Verify(context.Background(), apr.Date); err != nil || len(verified.Differ) != 0 {
		t.Fatalf("actual ladder Verify: %+v %v", verified, err)
	}
}
