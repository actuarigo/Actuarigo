//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The projection page's Sensitivities, Output and Advanced in kit rows
// (PJ3c): a sensitivity's sub-row shows only while Run sensitivities is
// on, its name a link to its page; turning the last one off turns Run
// sensitivities off. What the run writes and the rail's Advanced show only
// with Advanced on, each row with its file key; the worker count is on
// Advanced and not on Output; Open another run file… is Advanced's footer
// button, before Reset.
func TestProjectionSensitivitiesOutputAdvanced(t *testing.T) {
	e := newEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	os.WriteFile(filepath.Join(e.td, "sens_e2e.yaml"), []byte("format_version: 2\nsensitivities:\n  - name: mort_a\n    lines:\n      preneed: sens/preneed_mort_up_10.yaml\n  - name: mort_b\n    lines:\n      preneed: sens/preneed_mort_up_10.yaml\n"), 0o644)
	raw, _ := os.ReadFile(run)
	os.WriteFile(run, bytes.Replace(raw, []byte("sensitivities: sensitivities.yaml"), []byte("sensitivities: sens_e2e.yaml"), 1), 0o644)

	// ---- Sensitivities --------------------------------------------------
	e.projectionSection("", "sensitivities")
	runSw := `document.querySelector('#field-sensitivities_run input[aria-label="Run sensitivities"]')`
	subs := `[...document.querySelectorAll('#field-sensitivities_run .row.sub input[type=checkbox]')].map((x) => x.getAttribute("aria-label") + ":" + x.checked).join(",")`
	e.wait(runSw + `?.checked === true`)
	e.screenshot("pj3c_sensitivities")
	var s string
	e.js(subs, &s)
	if s != "mort_a:true,mort_b:true" {
		t.Errorf("the sub-rows with Run sensitivities on: %q", s)
	}
	var links struct{ Name, All string }
	e.js(`({ Name: document.querySelector('#field-sensitivities_run .row.sub a')?.getAttribute("href"), All: document.querySelector("#sens-all a")?.textContent })`, &links)
	if links.Name != "#/sensitivity/mort_a" || links.All != "All sensitivities" {
		t.Errorf("the links: %+v", links)
	}
	// Off: no sub-rows; on again: back.
	e.js(runSw+`.click()`, nil)
	e.wait(runSw + `?.checked === false && !document.querySelector("#field-sensitivities_run .row.sub")`)
	e.js(runSw+`.click()`, nil)
	e.wait(runSw + `?.checked === true && document.querySelectorAll("#field-sensitivities_run .row.sub").length === 2`)
	// Turning the last one off turns Run sensitivities off.
	e.js(`document.querySelector('input[aria-label="mort_a"]').click()`, nil)
	e.js(subs, &s)
	if s != "mort_a:false,mort_b:true" {
		t.Errorf("after turning mort_a off: %q", s)
	}
	e.js(`document.querySelector('input[aria-label="mort_b"]').click()`, nil)
	e.wait(runSw + `?.checked === false && !document.querySelector("#field-sensitivities_run .row.sub") && !!document.querySelector('[data-sens-run="no"]')`)

	// ---- Output, Advanced off ------------------------------------------
	e.projGo("output")
	e.wait(`!!document.querySelector("#output-card #field-out [data-browse]")`)
	var off struct {
		Writes, Workers, Rail, Key bool
	}
	probe := `({ Writes: !!document.querySelector('#output-card [data-group="What the run writes"]'), Workers: !!document.querySelector("#output-card #field-workers"),
	  Rail: [...document.querySelectorAll("#rail nav a")].some((a) => a.textContent === "Advanced"), Key: !!document.querySelector("#output-card #field-out .key") })`
	e.js(probe, &off)
	if off.Writes || off.Workers || off.Rail || off.Key {
		t.Errorf("Output with Advanced off: %+v", off)
	}

	// ---- Output, Advanced on -------------------------------------------
	e.js(`document.querySelector("#advSwitch input").click()`, nil)
	e.wait(`!!document.querySelector('#output-card [data-group="What the run writes"]')`)
	var on struct {
		Writes, Workers, Rail, Key bool
	}
	e.js(probe, &on)
	e.screenshot("pj3c_output_advanced_on")
	if !on.Writes || on.Workers || !on.Rail || !on.Key {
		t.Errorf("Output with Advanced on: %+v", on)
	}
	var badOut []string
	e.js(`((sel) => [...document.querySelectorAll(sel + " [aria-label], " + sel + " [data-field]")].map((x) => x.getAttribute("aria-label") || x.getAttribute("data-field"))
	  .filter((l) => l && (/\[object|,/.test(l) || /^[a-z_]+$/.test(l))))("#output-card")`, &badOut)
	if len(badOut) > 0 {
		t.Errorf("Output's control names: %q", badOut)
	}
	var keys []string
	e.js(`[...document.querySelectorAll('#output-card [data-group="What the run writes"] .row .key')].map((k) => k.textContent)`, &keys)
	if len(keys) != 4 || keys[0] != "policy_summary" || keys[3] != "seriatim" {
		t.Errorf("What the run writes' keys: %v", keys)
	}

	// ---- Advanced -------------------------------------------------------
	e.projGo("advanced")
	e.wait(`!!document.querySelector("#advanced-card #field-workers .key")`)
	e.screenshot("pj3c_advanced")
	// Every control's name is plain words (a row's file key is not in it).
	labels := `((sel) => [...document.querySelectorAll(sel + " [aria-label], " + sel + " [data-field]")].map((x) => x.getAttribute("aria-label") || x.getAttribute("data-field"))
	  .filter((l) => l && (/\[object|,/.test(l) || /^[a-z_]+$/.test(l))))`
	var bad []string
	e.js(labels+`("#advanced-card")`, &bad)
	var workers string
	e.js(`document.querySelector("#advanced-card #field-workers [data-field]").getAttribute("data-field") + "|" + (document.querySelector("#advanced-card #field-workers input")?.getAttribute("aria-label") || "")`, &workers)
	if len(bad) > 0 || workers != "Workers|Workers" {
		t.Errorf("Advanced's control names: bad %q, Workers %q", bad, workers)
	}
	var foot string
	e.js(`[...document.querySelectorAll("#page-foot button")].filter((b) => b.offsetParent).map((b) => b.textContent).join(",")`, &foot)
	if foot != "Open another run file…,Reset,Save" {
		t.Errorf("Advanced's footer: %q", foot)
	}
	e.projGo("output")
	e.js(`[...document.querySelectorAll("#page-foot button")].some((b) => b.offsetParent && b.textContent === "Open another run file…")`, &on.Rail)
	if on.Rail {
		t.Error("Open another run file… shows on Output")
	}
	// Advanced off: What the run writes and the rail's Advanced go.
	e.js(`document.querySelector("#advSwitch input").click()`, nil)
	e.wait(`!document.querySelector('#output-card [data-group="What the run writes"]') && ![...document.querySelectorAll("#rail nav a")].some((a) => a.textContent === "Advanced")`)
	e.noErrors("sensitivities, output and advanced")
}
