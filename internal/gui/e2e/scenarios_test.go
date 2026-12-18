//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// scenarioProjection is e2eProjection reading interest_scenarios_3.yaml
// (three scenarios), running 1-3.
var scenarioProjection = e2eProjectionNoScenarios + "scenarios:\n  interest: interest_scenarios_3.yaml\n  run: 1-3\n"

// scenarioSetsEnv starts on scenarioProjection with two more projections
// on the model, plan and sba, and two more sets: scenarios/out/sba_2026q3
// and scenarios/plan_2026 (copies of interest_scenarios_3). It returns the
// new sets' paths.
func scenarioSetsEnv(t *testing.T) (e *env, sba, plan string) {
	t.Helper()
	e = newEnvWith(t, scenarioProjection)
	out := filepath.Join(filepath.Dir(e.td), "out")
	for name, text := range map[string]string{
		"plan.yaml": "projection: ../e2e_projection.yaml\nnonforfeiture: none\nout: " + filepath.Join(out, "plan") + "\n",
		"sba.yaml":  "projection: ../e2e_projection.yaml\nnonforfeiture: none\nout: " + filepath.Join(out, "sba") + "\n",
	} {
		p := filepath.Join(e.td, "projections", name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	layout, _ := os.ReadFile(filepath.Join(e.td, "interest_scenarios_3.yaml"))
	data, _ := os.ReadFile(filepath.Join(e.td, "interest_scenarios_3.csv"))
	sba = filepath.Join(e.td, "scenarios", "out", "sba_2026q3.yaml")
	plan = filepath.Join(e.td, "scenarios", "plan_2026.yaml")
	for _, p := range []string{sba, plan} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, layout, 0o644)
		os.WriteFile(filepath.Join(filepath.Dir(p), "interest_scenarios_3.csv"), data, 0o644)
	}
	return e, sba, plan
}

// onSettings opens a projection's page (which makes it current) and waits
// for its scenario rows.
func (e *env) onSettings(name string) {
	e.t.Helper()
	e.open("/home")
	e.open("/projection/" + name + "/scenarios")
	e.wait(`location.hash === "#/projection/` + name + `/scenarios" && document.getElementById("crumbs").textContent.includes("` + name + `") && !!document.getElementById("field-scenarios.interest") && !/^Opening/.test(document.getElementById("main").textContent)`)
}

// setRow is the text of a scenario set's row on the projection page.
func (e *env) setRow(key string) string {
	var text string
	e.js(`document.getElementById("field-`+key+`").textContent`, &text)
	return text
}

// Each projection picks its interest rate scenario set on its own page:
// sba's own file sets it, the model and plan unchanged, plan's row says
// "the model's" (no set row names another projection); on the model's own
// projection a change says which projections follow it (plan, not sba) and
// writes the model once confirmed; sba's scenarios to run are its run
// file's, which Run's summary names; Use the model's removes sba's own set.
func TestProjectionScenarioSets(t *testing.T) {
	e, sbaSet, planSet := scenarioSetsEnv(t)
	model := filepath.Join(e.td, "e2e_projection.yaml")
	planRun := filepath.Join(e.td, "projections", "plan.yaml")
	modelBefore, _ := os.ReadFile(model)
	planBefore, _ := os.ReadFile(planRun)

	// 1. sba browses to another set and saves: its own.
	e.onSettings("sba")
	if text := e.setRow("scenarios.interest"); !strings.Contains(text, "interest_scenarios_3") || !strings.Contains(text, "3 scenarios on tenors 3m, 5y, 10y") || !strings.Contains(text, "· the model's") || strings.Contains(text, "e2e_run") {
		t.Errorf("sba's interest row before: %q", text)
	}
	e.screenshot("settings_scenarios_inherited")
	e.js(`document.querySelector("[data-browse='scenarios.interest']").click()`, nil)
	e.pickPath(sbaSet)
	e.wait(`/sba_2026q3/.test(document.getElementById("field-scenarios.interest").textContent)`)
	var saved bool
	e.js(saveClick, &saved)
	own := filepath.Join(e.td, "projections", "sba.projection.yaml")
	e.wait(`!!document.querySelector("[id='field-scenarios.interest'].own [data-revert]")`)
	if raw, err := os.ReadFile(own); err != nil || !regexp.MustCompile(`(?m)^  interest: "?\.\./scenarios/out/sba_2026q3\.yaml"?$`).Match(raw) {
		t.Fatalf("sba's own projection file: %s %v", raw, err)
	}
	if after, _ := os.ReadFile(model); string(after) != string(modelBefore) {
		t.Error("sba's scenario set changed the model")
	}
	if after, _ := os.ReadFile(planRun); string(after) != string(planBefore) {
		t.Error("sba's scenario set changed plan")
	}
	if text := e.setRow("scenarios.interest"); !strings.Contains(text, "only this projection") || !strings.Contains(text, "Use the model's (interest_scenarios_3)") || strings.Contains(text, "e2e_run") {
		t.Errorf("sba's interest row after: %q", text)
	}
	e.screenshot("settings_scenarios_own")
	e.onSettings("plan")
	if text := e.setRow("scenarios.interest"); !strings.Contains(text, "· the model's") || strings.Contains(text, "e2e_run") || !strings.Contains(text, "interest_scenarios_3") {
		t.Errorf("plan's interest row: %q", text)
	}
	var also string
	e.js(`document.getElementById("scenarios-also").textContent`, &also)
	if !strings.HasPrefix(also, "Also used by: e2e_run. ") {
		t.Errorf("plan's also used by: %q", also)
	}

	// 3. The model's own projection: the change names plan, not sba.
	e.onSettings("e2e_run")
	e.js(`document.querySelector("[data-browse='scenarios.interest']").click()`, nil)
	e.pickPath(planSet)
	e.wait(`/plan_2026/.test(document.getElementById("field-scenarios.interest").textContent)`)
	var warn string
	e.js(`document.getElementById("scenarios-shared").textContent`, &warn)
	if !strings.Contains(warn, "plan") || strings.Contains(warn, "sba") {
		t.Errorf("the card's warning: %q", warn)
	}
	e.js(`document.getElementById("btnSave").click(), true`, nil)
	e.wait(`!!document.getElementById("sharing-warning")`)
	e.js(`document.getElementById("sharing-warning").textContent`, &warn)
	if warn != "Changing this changes 1 other projection that uses the model's scenarios: plan." {
		t.Errorf("the save's warning: %q", warn)
	}
	e.click("dialog .dfoot", "Change them")
	e.wait(`!document.querySelector("dialog") && document.getElementById("unsaved").classList.contains("hidden")`)
	if raw, _ := os.ReadFile(model); !regexp.MustCompile(`(?m)^  interest: "?scenarios/plan_2026\.yaml"?$`).Match(raw) {
		t.Errorf("the model:\n%s", raw)
	}

	// 4. sba's scenarios to run: its run file's; Run names the set.
	e.onSettings("sba")
	e.typeIn("#field-scenarios input", "1-2")
	e.js(saveClick, &saved)
	sbaRun := filepath.Join(e.td, "projections", "sba.yaml")
	if raw, _ := os.ReadFile(sbaRun); !regexp.MustCompile(`(?m)^scenarios: "?1-2"?$`).Match(raw) {
		t.Errorf("sba's run file:\n%s", raw)
	}
	if after, _ := os.ReadFile(planRun); string(after) != string(planBefore) {
		t.Error("sba's scenarios to run changed plan")
	}
	if raw, _ := os.ReadFile(model); !strings.Contains(string(raw), "run: 1-3") {
		t.Errorf("sba's scenarios to run changed the model's list:\n%s", raw)
	}
	e.open("/projection")
	e.wait(`!!document.getElementById("proj-readback") && / on sba_2026q3 /.test(document.getElementById("proj-readback").textContent)`)
	var sum string
	e.js(`document.getElementById("proj-readback").textContent`, &sum)
	if !strings.Contains(sum, " on sba_2026q3 (2 scenarios)") {
		t.Errorf("the projection page's read-back: %q", sum)
	}

	// Home: each one's set.
	e.open("/home")
	e.wait(`!!document.querySelector("[data-scenarios='sba']") && !!document.querySelector("[data-scenarios='plan']")`)
	var sbaCell, planCell string
	e.js(`document.querySelector("[data-scenarios='sba']").textContent`, &sbaCell)
	e.js(`document.querySelector("[data-scenarios='plan']").textContent`, &planCell)
	if !strings.HasPrefix(sbaCell, "sba_2026q3") || !strings.HasPrefix(planCell, "plan_2026") {
		t.Errorf("Home's scenarios: sba %q, plan %q", sbaCell, planCell)
	}

	// 2. Use the base's: the scenario keys leave the own file; the model's set shows.
	e.onSettings("sba")
	e.clickSel("[id='field-scenarios.interest'] [data-revert]")
	e.js(saveClick, &saved)
	e.wait(`!!document.getElementById("field-scenarios.interest") && !document.querySelector("[id='field-scenarios.interest'].own") && /plan_2026/.test(document.getElementById("field-scenarios.interest").textContent)`)
	// The own file stays (it holds sba's dates, PJ1a) and holds no scenario
	// set; what the page shows is unchanged.
	if raw, err := os.ReadFile(own); err != nil || strings.Contains(string(raw), "scenarios") {
		t.Errorf("sba's own projection file after Use the base's: %v\n%s", err, raw)
	}
	e.noErrors("projection scenario sets")
}

// Economics › Scenario sets lists the sets in the model's folder with who
// reads each; Use in plan names one on plan (its own file), and Read by
// opens that projection's Settings card. Search finds the current
// projection's set and opens the card on its field.
func TestScenarioSetsPage(t *testing.T) {
	e, _, _ := scenarioSetsEnv(t)
	baseRow := `tr[data-path='` + filepath.Join(e.td, "interest_scenarios_3.yaml") + `']`
	e.onSettings("plan")
	e.open("/economics/sets")
	e.wait(`!!document.querySelector("tr[data-set='sba_2026q3']")`)
	var base, sba string
	e.js(`document.querySelector("`+baseRow+`").textContent`, &base)
	e.js(`document.querySelector("tr[data-set='sba_2026q3']").textContent`, &sba)
	if !strings.Contains(base, "Interest3") || !strings.Contains(base, "3m, 5y, 10y") || !strings.Contains(base, "e2e_run, plan, sba") && !strings.Contains(base, "plan, e2e_run, sba") {
		t.Errorf("interest_scenarios_3's row: %q", base)
	}
	if !strings.Contains(sba, "none") {
		t.Errorf("sba_2026q3's row: %q", sba)
	}
	e.screenshot("scenario_sets")
	e.click("tr[data-set='sba_2026q3']", "Use in plan")
	e.wait(`/plan/.test(document.querySelector("tr[data-set='sba_2026q3'] .readby").textContent)`)
	if raw, err := os.ReadFile(filepath.Join(e.td, "projections", "plan.projection.yaml")); err != nil || !strings.Contains(string(raw), "sba_2026q3.yaml") {
		t.Errorf("plan's own projection file: %s %v", raw, err)
	}
	if raw, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml")); strings.Contains(string(raw), "sba_2026q3") {
		t.Error("Use in plan changed the model")
	}
	// Read by: sba's page, sba current.
	e.js(`document.querySelector("`+baseRow+` .readby a[data-projection='sba']").click(), true`, nil)
	e.wait(`location.hash.startsWith("#/projection/sba") && !!document.getElementById("field-scenarios.interest")`)
	if c := e.currentProjection(); c != "sba" {
		t.Errorf("Read by sba opened %q", c)
	}

	// 8. Search: the set's name opens the projection page on the field.
	e.searchFor("interest_scenarios_3")
	e.wait(`!!(` + rowSel("pages", "interest_scenarios_3") + `)`)
	var detail string
	e.js(`(`+rowSel("pages", "interest_scenarios_3")+`).textContent`, &detail)
	if !strings.Contains(detail, "Interest rate scenarios in sba") {
		t.Errorf("the search row: %q", detail)
	}
	e.js(`(`+rowSel("pages", "interest_scenarios_3")+`).click(), true`, nil)
	e.wait(`location.hash.startsWith("#/projection") && location.hash.endsWith("?s=field-scenarios.interest")`)
	e.wait(`!!document.getElementById("field-scenarios.interest")`)
	e.noErrors("scenario sets page")
}
