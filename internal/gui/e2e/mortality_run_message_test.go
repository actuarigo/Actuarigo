//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

func TestMortalityTableRunMessage(t *testing.T) {
	parallel(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "examples", "starter", "model")
	copyExcept(t, "../../../examples/starter/model", model, "")
	copyExcept(t, "../../../tables", filepath.Join(dir, "tables"), "")
	e := startServer(t, needChrome(t), model, userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) {
		s.OpenAtStart("", model, nil)
	})
	openProjection := func() {
		e.open("/home")
		e.wait(`!!document.querySelector('[data-projection="all_blocks"] .hname')`)
		e.clickSel(`[data-projection="all_blocks"] .hname`)
		e.wait(`!!document.querySelector("#proj-run") && ` + quiet)
	}
	openProjection()
	e.pickRuns("block:bm_fia")
	e.save()
	e.projGo("summary")
	e.clickSel("#proj-run")
	e.waitRun(`!!document.querySelector('#runpanel [data-state="done"]')`)
	e.clickSel("#runpanel-close")

	e.open("/liabilities/tables")
	e.browserShow("model", "/2012_iam_period_anb.csv")
	e.clickSel("[data-browser-open]")
	const cell = `input[data-col][aria-label="Attained age 73"]`
	expand := func() {
		e.wait(`!!document.querySelector("[data-more-rows]")`)
		e.clickSel("[data-more-rows]")
		e.wait(`!!document.querySelector('` + cell + `')`)
	}
	expand()
	var shown string
	e.js(`document.querySelector('`+cell+`').value`, &shown)
	if shown != "0.015150" {
		t.Fatalf("starter Male rate at attained age 73 is %q", shown)
	}
	e.typeIn(cell, "5")
	e.save()
	e.wait(`[...document.querySelectorAll(".toast")].some(t => t.textContent === "Saved")`)
	e.reload()
	expand()
	e.js(`document.querySelector('`+cell+`').value`, &shown)
	if shown != "5" {
		t.Fatalf("saved Male rate at attained age 73 reopened as %q", shown)
	}

	e.open("/product/bm_fia/mortality")
	e.wait(`!!document.querySelector('[id="field-mortality.table"]')`)
	var setup string
	e.js(`document.querySelector("#main").textContent`, &setup)
	if strings.Contains(setup, "the rate 5 at Male, attained age 73 cannot be used") {
		t.Errorf("the projection's cell diagnostic appeared on Mortality setup: %q", setup)
	}

	openProjection()
	e.projGo("liabilities")
	e.wait(`document.querySelector("#scope-menu")?.dataset.value === "block:bm_fia" && ` + runsLine("bm_fia"))
	e.projGo("summary")
	e.clickSel("#proj-run")
	e.wait(`!!document.querySelector("#runpanel-notice")`)
	var message string
	e.js(`document.querySelector("#runpanel-notice").textContent`, &message)
	if strings.Contains(message, "No product to run") {
		e.screenshot("b04_before")
	}
	if !strings.Contains(message, "2012 IAM period") || !strings.Contains(message, "Male") || !strings.Contains(message, "attained age 73") || strings.Contains(message, "No product to run") {
		t.Fatalf("run message = %q, want the mortality table and its Male attained-age 73 cell", message)
	}
	e.screenshot("b04_after")
	e.noErrors("mortality table run message")
}
