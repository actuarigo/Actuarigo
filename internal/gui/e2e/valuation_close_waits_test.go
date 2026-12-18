//go:build e2e

package e2e

import (
	"strconv"
	"strings"
	"testing"
)

// A second IFRS 17 close run before the first is signed off (the mixed
// fixture): Results' note is the one plain sentence that the earlier close
// must be signed off before this one can be measured (no link, no second
// line saying it, no sentence beside Run), the status says not run, never up to date, and Run is
// still offered; Home's row says not run, and its count line not "all up
// to date".
func TestValuationCloseWaitsForSignOff(t *testing.T) {
	e := newModelEnvWithTimeout(t, valuationSweepBrowserLifetime, "e2e_run.yaml", usWalkRun("ifrs17"), nil)
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.ifrs17Close("2026-01-31")
	e.ifrs17Run()
	e.ifrs17Close("2026-03-31")
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.open("/valuation/ifrs17/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	var previous int
	e.js(`Number(document.getElementById("runpanel-bar")?.dataset.seq || "0")`, &previous)
	e.clickSel("#valuation-run")
	const sentence = "The 2026-01-31 close must be signed off before this close can be measured."
	e.waitRun(`Number(document.getElementById("runpanel-bar")?.dataset.seq) > ` + strconv.Itoa(previous) +
		` && !!document.querySelector('#runpanel [data-state="done"]') && document.querySelector("[data-close-waits]")?.textContent === ` + jsString(sentence))
	var got struct {
		Lines, Links int
		Status, Foot string
		Run          bool
		Said         int
	}
	e.js(`(() => ({Lines: document.querySelectorAll("[data-unsigned]").length, Links: document.querySelectorAll("[data-unsigned] a").length,
		Status: document.querySelector("#valuation-status")?.textContent || "", Run: !document.getElementById("valuation-run").disabled,
		Foot: document.getElementById("results-foot-sentence")?.textContent || "",
		Said: (document.body.innerText.match(/must be signed off|not signed off yet/g) || []).length}))()`, &got)
	if got.Lines != 1 || got.Links != 0 || !got.Run || got.Foot != "" || got.Said != 1 {
		t.Fatalf("Results' note and Run: %+v", got)
	}
	e.wait(`/· not run/.test(document.querySelector("#valuation-status")?.textContent || "") && !/up to date/.test(document.querySelector("#valuation-status")?.textContent || "")`)
	e.ruleCheck("Results on a close waiting for the earlier close's sign-off")

	e.open("/home")
	e.wait(`document.querySelector('[data-valuation="ifrs17"] .hfresh')?.textContent === "Not run"`)
	var summary string
	e.js(`document.getElementById("home-summary")?.textContent || ""`, &summary)
	if summary == "" || strings.Contains(summary, "up to date") || !strings.Contains(summary, "1 valuation not run") {
		t.Fatalf("Home's count line: %q", summary)
	}
	e.noErrors("close waiting for sign-off")
}
