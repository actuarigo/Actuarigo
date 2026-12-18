//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/actuarigo/actuarigo/internal/gui"
)

func TestStarterPrudentEstimateCanBeRestored(t *testing.T) {
	parallel(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "examples", "starter", "model")
	copyExcept(t, filepath.Join("../../..", "examples", "starter", "model"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	e := startServerWithTimeout(t, needChrome(t), model, userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) {
		s.OpenAtStart("", "", []string{model})
	}, 12*time.Minute)
	e.open("/home")
	e.wait(`!!document.querySelector('[data-start="starter"]')`)
	e.clickSel(`[data-start="starter"]`)
	e.wait(`!!document.querySelector('#home-valuation-us_stat .hname')`)
	e.clickSel("#home-valuation-us_stat .hname")
	// Valuation pages read the entire starter's scope, including its several
	// blocks and scenario sets, before drawing the rail.
	waitValuation := func(expr string) {
		t.Helper()
		if err := chromedp.Run(e.ctx, chromedp.Poll(expr, nil, chromedp.WithPollingTimeout(3*time.Minute), chromedp.WithPollingInterval(250*time.Millisecond))); err != nil {
			t.Fatalf("waiting for %s: %v", expr, err)
		}
	}
	waitValuation(`!!document.querySelector('#rail a[href$="/liabilities"]')`)
	e.clickSel(`#rail a[href$="/liabilities"]`)

	const pick = `select[aria-label="Prudent-estimate assumptions"]`
	const blank = "No margins: each product's own assumptions"
	waitChoice := func(label string) {
		waitValuation(`document.querySelector(` + jsString(pick) + `)?.selectedOptions[0]?.textContent === ` + jsString(label))
	}
	valuation := filepath.Join(model, "config", "us", "valuation.yaml")
	savedValuation := func() string {
		t.Helper()
		raw, err := os.ReadFile(valuation)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	save := func() {
		t.Helper()
		const clean = `document.getElementById("unsaved").classList.contains("hidden")`
		waitValuation("!" + clean)
		e.clickSel("#btnSave")
		// The page clears its dirty mark after it receives the save
		// response. It stays clear even after the confirmation fades.
		waitValuation(clean)
	}
	waitChoice("prudent_estimate")
	e.typeIn(pick, "")
	save()
	if err := chromedp.Run(e.ctx, chromedp.Reload()); err != nil {
		t.Fatal(err)
	}
	waitChoice(blank)
	if strings.Contains(savedValuation(), "    prudent_estimate:") {
		t.Fatal("No margins should remove the valuation's selected sensitivity")
	}
	var options map[string]string
	e.js(`Object.fromEntries([...document.querySelector(`+jsString(pick)+`).options].map(o => [o.textContent, o.value]))`, &options)
	value, found := options["prudent_estimate"]
	if !found {
		e.upShot("b03-before")
		t.Fatalf("after saving No margins and reloading, the prudent-estimate choices are %q", options)
	}
	e.typeIn(pick, value)
	if strings.Contains(savedValuation(), "    prudent_estimate:") {
		t.Fatal("reselecting the basis must not save it before Save is clicked")
	}
	save()
	if err := chromedp.Run(e.ctx, chromedp.Reload()); err != nil {
		t.Fatal(err)
	}
	waitChoice("prudent_estimate")
	if !strings.Contains(savedValuation(), "    prudent_estimate: pe.yaml") {
		t.Fatal("restoring the basis should use the starter's original pe.yaml file")
	}
	e.upShot("b03-after")
	valuationRuleCheck(e, "US statutory Liabilities")
	e.noErrors("restoring the starter's prudent estimate")
}
