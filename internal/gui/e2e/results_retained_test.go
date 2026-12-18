//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/gui"
)

func TestResultsPreferNewestRunSummary(t *testing.T) {
	bin := needChrome(t)
	dir := t.TempDir()
	starter := filepath.Join(dir, "examples", "starter", "model")
	copyExcept(t, filepath.Join("../../..", "examples", "starter", "model"), starter, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	e := startServer(t, bin, dir, userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) {
		s.OpenAtStart("", starter, nil)
	})
	e.onSettings("all_blocks")
	e.pickRuns("block:bm_spia")
	e.projGo("dates")
	e.typeIn(`input[aria-label="Projection horizon"]`, "2")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("did not save the initial run setup")
	}
	e.pressRun()
	e.open("/home")
	e.wait(`!!document.querySelector('[data-results="all_blocks"]')`)
	e.clickSel(`[data-results="all_blocks"]`)
	e.wait(`document.querySelector('[data-file="aggregate_summary.csv"]')?.textContent.includes("interest_scenarios.yaml")`)
	retainedPath := filepath.Join(starter, "output", "aggregate_summary.csv")
	before, err := os.ReadFile(retainedPath)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(retainedPath)
	if err != nil {
		t.Fatal(err)
	}
	const fingerprint = `(() => {
		const p = document.querySelector("[data-file]");
		const i = [...p.querySelectorAll("th")].findIndex(h => h.textContent === "projection_sha256");
		return p.querySelector("tbody tr")?.children[i]?.textContent || "";
	})()`
	var oldFingerprint string
	e.js(fingerprint, &oldFingerprint)

	e.open("/economics/generators")
	e.wait(`[...document.querySelectorAll("#main button")].some(b => b.textContent === "New generator…")`)
	e.click("#main", "New generator…")
	e.wait(`!!document.querySelector('dialog input[aria-label="Name"]')`)
	e.act(`(() => {
		const s = document.querySelector("dialog select");
		s.value = "forward";
		s.dispatchEvent(new Event("change", { bubbles: true }));
		return true;
	})()`)
	e.typeIn(`dialog input[aria-label="Name"]`, "outputs_audit_forward")
	e.click("dialog .dfoot", "Create")
	e.wait(`document.getElementById("generate-plan")?.textContent.includes("3 scenarios × 601 months")`)
	e.clickSel("#btn-generate")
	e.wait(`document.getElementById("btn-use-set")?.textContent === "Use in all_blocks"`)
	e.clickSel("#btn-use-set")
	e.wait(`document.getElementById("field-scenarios.interest")?.textContent.includes("outputs_audit_forward")`)
	e.typeIn(`input[aria-label="Scenarios to run"]`, "2")
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("did not save the scenario run setup")
	}
	e.pressRun()

	e.open("/home")
	e.wait(`document.querySelector('[data-scenarios="all_blocks"]')?.textContent.includes("scenario 2 of 3") && !!document.querySelector('[data-results="all_blocks"]')`)
	e.clickSel(`[data-results="all_blocks"]`)
	e.wait(`!!document.querySelector("[data-file] table")`)
	e.act(`document.querySelector("[data-file]").scrollIntoView({ behavior: "instant" }), true`)
	e.screenshot("G_run_summaries_preview")
	e.act(`document.getElementById("main").scrollIntoView({ behavior: "instant" }), true`)
	e.screenshot("G_run_summaries")
	var current struct{ Name, Text string }
	e.js(`(() => { const p = document.querySelector("[data-file]"); return { Name: p.dataset.file, Text: p.textContent }; })()`, &current)
	if current.Name != "scenario_2/aggregate_summary.csv" || !strings.Contains(current.Text, "outputs_audit_forward_interest.yaml") {
		t.Errorf("default preview is %q, generated interest set shown: %v", current.Name, strings.Contains(current.Text, "outputs_audit_forward_interest.yaml"))
	}
	e.wait(`[...document.querySelectorAll("#main section.card .outlist a")].some(a => a.firstChild.textContent === "aggregate_summary.csv")`)
	var newFingerprint string
	e.js(fingerprint, &newFingerprint)
	if len(oldFingerprint) != 64 || len(newFingerprint) != 64 || newFingerprint == oldFingerprint {
		t.Errorf("the current summary's projection fingerprint did not change: %q, earlier %q", newFingerprint, oldFingerprint)
	}
	var retained struct{ Text, Written string }
	e.js(`(() => {
		const a = [...document.querySelectorAll("#main section.card .outlist a")].find(a => a.firstChild.textContent === "aggregate_summary.csv");
		return { Text: a.textContent, Written: a.querySelector("time")?.dateTime || "" };
	})()`, &retained)
	if written, err := time.Parse(time.RFC3339Nano, retained.Written); err != nil || !written.Equal(info.ModTime()) || !strings.Contains(retained.Text, "Earlier run") {
		t.Errorf("retained summary lacks its earlier run time: %+v, want %s", retained, info.ModTime())
	}
	e.act(`[...document.querySelectorAll("#main section.card .outlist a")].find(a => a.firstChild.textContent === "aggregate_summary.csv").click(), true`)
	e.wait(`document.querySelector('[data-file="aggregate_summary.csv"]')?.textContent.includes("interest_scenarios.yaml")`)
	e.wait(`document.querySelector('[data-file="aggregate_summary.csv"] time')?.textContent.includes("Earlier run")`)
	after, err := os.ReadFile(retainedPath)
	if err != nil || !bytes.Equal(before, after) {
		t.Errorf("retained summary changed on disk: %v", err)
	}

	if !e.act(`(() => {
		const d = [...document.querySelectorAll("#main details")].find(d => d.querySelector("summary strong")?.textContent === "Scenario 2");
		if (!d) return false;
		d.querySelector("summary").click();
		const a = [...d.querySelectorAll(".outlist a")].find(a => a.firstChild.textContent === "scenario_2/aggregate_summary.csv");
		if (!a) return false;
		a.click();
		return true;
	})()`) {
		t.Fatal("Scenario 2 did not list its own aggregate summary")
	}
	e.wait(`document.querySelector('[data-file="scenario_2/aggregate_summary.csv"]')?.textContent.includes("outputs_audit_forward_interest.yaml")`)
	e.noErrors("retained run summaries")
}
