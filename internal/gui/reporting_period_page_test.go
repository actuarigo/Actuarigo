package gui

import (
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPeriodDraftRequirementLinks(t *testing.T) {
	s, model := reportingServer(t)
	dir := filepath.Dir(model)
	pkg := filepath.Join(dir, "draft_basis")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	// SYNTHETIC TEST FIXTURE: the declaration supplies no assumed value.
	plan := "regime: draft\nlabel: Draft fixture\nsettings:\n - {name: sigma, kind: rate, per: block}\nsteps:\n - {id: charge, kind: derived, per: block, fn: scale, args: {by: setting.sigma}}\n"
	if err := os.WriteFile(filepath.Join(pkg, "plan.yaml"), []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "reporting/setup.yaml"), []byte("basis: ../draft_basis\nhorizon_years: 15\ncloses: periods\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	newTestPeriod(t, s, "2026-01-31", "none", nil)
	req := reportingOK(t, s, "GET", "/api/reporting/periods/2026-01-31/requirements", nil)
	found := false
	for _, value := range req["items"].([]any) {
		item := value.(map[string]any)
		if item["kind"] == "setting" && item["ref"] == "sigma" {
			found = true
			if item["member"] != "block=general" || !strings.Contains(item["target"].(string), "setting=sigma") || !strings.Contains(item["target"].(string), "member=block%3Dgeneral") {
				t.Fatal(item)
			}
		}
	}
	if !found {
		t.Fatalf("draft requirement/link missing: %v", req)
	}
	facts := reportingOK(t, s, "GET", "/api/reporting/periods/2026-01-31", nil)
	if facts["signable"] != false || facts["state"] != "draft" || facts["readback"] == nil {
		t.Fatal(facts)
	}
	if _, err := os.Stat(filepath.Join(dir, "reporting/periods/2026-01-31.tmp/requirements.yaml")); !os.IsNotExist(err) {
		t.Fatalf("preview persisted a run: %v", err)
	}
}

func TestPeriodRefreshPreservesAndClearsBindings(t *testing.T) {
	s, model := reportingServer(t)
	market := filepath.Join(filepath.Dir(model), "reporting/market.yaml")
	newTestPeriod(t, s, "2026-01-31", "none", map[string][]string{"market": {market}})
	reportingOK(t, s, "POST", "/api/reporting/periods/2026-01-31/refresh", map[string]any{})
	facts := reportingOK(t, s, "GET", "/api/reporting/periods/2026-01-31", nil)
	bound := facts["bound_inputs"].(map[string]any)
	if len(bound["market"].([]any)) != 1 || bound["market"].([]any)[0] != market {
		t.Fatalf("empty refresh lost explicit binding: %v", bound)
	}
	reportingOK(t, s, "POST", "/api/reporting/periods/2026-01-31/refresh", map[string]any{"files": map[string][]string{"market": {}}})
	facts = reportingOK(t, s, "GET", "/api/reporting/periods/2026-01-31", nil)
	if _, present := facts["bound_inputs"].(map[string]any)["market"]; present {
		t.Fatalf("explicit clear invented a market: %v", facts)
	}
}

func TestPeriodScenarioDisplayUsesWrittenBinding(t *testing.T) {
	// Binding is an engine result, deliberately different from this column's
	// largest value. Presentation must never redo the engine's selection.
	node := map[string]any{"scenarios": map[string]any{"columns": []string{"value", "binding"}, "note": "synthetic", "rows": []any{
		map[string]any{"scenario": 1, "name": "First", "values": []float64{10, 0}},
		map[string]any{"scenario": 2, "name": "Second", "values": []float64{5, 1}},
	}}}
	v := reportingScenarioDisplay(node)
	rows := v["rows"].([]any)
	if v["summary"] != "synthetic" || rows[0].(map[string]any)["binding"] != false || rows[1].(map[string]any)["binding"] != true || rows[1].(map[string]any)["name"] != "Second" {
		t.Fatal(v)
	}
}

func TestPeriodFullyFilledDraftCannotSign(t *testing.T) {
	s, model := reportingServer(t)
	market := filepath.Join(filepath.Dir(model), "reporting/market.yaml")
	newTestPeriod(t, s, "2026-01-31", "none", map[string][]string{"market": {market}})
	requirements := reportingOK(t, s, "GET", "/api/reporting/periods/2026-01-31/requirements", nil)
	if len(requirements["items"].([]any)) != 0 {
		t.Fatalf("fixture is not fully filled: %v", requirements)
	}
	facts := reportingOK(t, s, "GET", "/api/reporting/periods/2026-01-31", nil)
	if facts["state"] != "draft" || facts["signable"] != false || !strings.Contains(facts["sign_reason"].(string), "has not been run") {
		t.Fatalf("fully filled draft falsely signable: %v", facts)
	}
	if response := s.call("POST", "/api/reporting/periods/2026-01-31/sign", map[string]string{"by": "too early"}); response.Code != http.StatusBadRequest {
		t.Fatalf("engine allowed a draft sign: %d %s", response.Code, response.Body)
	}
}

func TestPeriodDeclarationPrefersExactThenLongest(t *testing.T) {
	p := &plan.Plan{Regime: "fixture", Steps: []plan.Step{{ID: "bel", Label: "short", Nested: &plan.NestedStep{Loaded: &plan.Plan{Steps: []plan.Step{{ID: "entity", Label: "exact"}}}}}}}
	if got := reportingDeclaration([]*plan.Plan{p}, "fixture/bel.entity/block=one"); got == nil || got.Label != "exact" {
		t.Fatalf("exact declaration lost: %v", got)
	}
	if got := reportingDeclaration([]*plan.Plan{p}, "fixture/bel.entity.expanded/block=one"); got == nil || got.Label != "exact" {
		t.Fatalf("longest expansion lost: %v", got)
	}
}

func TestPeriodInactiveComponentIsNotAZero(t *testing.T) {
	p := &plan.Plan{Regime: "fixture", Steps: []plan.Step{{ID: "bel", Label: "BEL"}, {ID: "cost"}, {ID: "cost_entity", Label: "Lapse cost", Compose: &plan.ComposeStep{Fn: "sum", Level: "entity"}, Of: []string{"cost"}}, {ID: "tp", Compose: &plan.ComposeStep{Fn: "sum", Level: "block"}, Of: []string{"bel", "cost"}}}}
	group := map[string]any{"member": "general", "level": "block", "components": []any{map[string]any{"step": "bel", "label": "BEL", "value": 10.0}}}
	closed := compile.InactiveStep{Basis: "fixture", Step: "cost", Member: "block=general", Node: "fixture/cost/block=general", Reason: "proven false gate"}
	groups := reportingInactiveWaterfall(p, []any{group}, []compile.InactiveStep{closed})
	rows := groups[0].(map[string]any)["components"].([]any)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	row := rows[1].(map[string]any)
	if row["value"] != nil || row["computed"] != false || row["note"] != closed.Reason || row["label"] != "Lapse cost" {
		t.Fatal(row)
	}
	group["components"] = rows[:1]
	if got := reportingInactiveWaterfall(p, []any{group}, nil)[0].(map[string]any)["components"].([]any); len(got) != 1 {
		t.Fatalf("unresolved component invented a value: %v", got)
	}
}

func TestPeriodInactiveLeafPreservesComputedEmptyAggregate(t *testing.T) {
	p := &plan.Plan{Regime: "fixture", Steps: []plan.Step{{ID: "bel"}, {ID: "cost"}, {ID: "tp", Compose: &plan.ComposeStep{Fn: "sum", Level: "block"}, Of: []string{"bel", "cost"}}}}
	// The generic engine's all-gated sum is explicitly zero with a note
	// (TestWhenPerMember). Preserve that actual aggregate, while its absent
	// false-gated block leaf is a nil, uncomputed presentation row.
	entity := map[string]any{"level": "entity", "member": "company", "components": []any{map[string]any{"step": "cost_entity", "computed": true, "value": 0.0}}}
	block := map[string]any{"level": "block", "member": "general", "components": []any{}}
	closed := compile.InactiveStep{Basis: "fixture", Step: "cost", Member: "block=general", Node: "fixture/cost/block=general", Reason: "proven false"}
	groups := reportingInactiveWaterfall(p, []any{entity, block}, []compile.InactiveStep{closed})
	aggregate := groups[0].(map[string]any)["components"].([]any)[0].(map[string]any)
	leaf := groups[1].(map[string]any)["components"].([]any)[0].(map[string]any)
	if aggregate["value"] != 0.0 || aggregate["computed"] != true || leaf["value"] != nil || leaf["computed"] != false {
		t.Fatalf("aggregate %v leaf %v", aggregate, leaf)
	}
}
