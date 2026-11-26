//go:build e2e && docshots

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

// The quick start's pictures (docs/actuarial/quick_start.md), remade from
// the shipped starter model (examples/starter/model/) as the package opens
// it, at one window size, into docs/actuarial/img/:
//
//	go test -tags 'e2e docshots' ./internal/gui/e2e -run TestQuickStartShots -timeout 20m
//
// The model is copied into a folder named as the package's is
// (actuarigo-0.1.0), so its name on the bar is not a path of the machine;
// the one page that prints a folder (the run's files) has that line
// blanked before its picture. The test runs the projection and both
// valuations from Home as the quick start describes, a few minutes in all.
const (
	shotWidth  = 1280
	shotHeight = 800
	shotFolder = "actuarigo-0.1.0"
)

func TestQuickStartShots(t *testing.T) {
	bin := needChrome(t)
	dir := t.TempDir()
	// The model at the depth it ships at in the repository, its tables
	// beside it as its paths expect.
	model := filepath.Join(dir, "a", "b", shotFolder)
	copyExcept(t, filepath.Join("../../..", "examples", "starter", "model"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	out := filepath.Join("../../..", "docs", "actuarial", "img")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	dirs := userDirs{config: filepath.Join(dir, "prefs"), home: dir}
	e := startServerWithTimeout(t, bin, filepath.Join(dir, "nothing"), dirs, nil, func(s *gui.Server) { s.OpenAtStart("", []string{model}) }, 20*time.Minute)
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(shotWidth, shotHeight)); err != nil {
		t.Fatal(err)
	}
	// blank is the script that cuts the folder off the line naming the
	// run's output folder ("Written <time> · <folder>").
	blank := `(() => { for (const el of document.querySelectorAll("#main p")) if (el.textContent.includes(` + "`" + dir + "`" + `)) el.textContent = el.textContent.slice(0, el.textContent.indexOf(" · ")); return true; })()`
	shot := func(name string) {
		t.Helper()
		if err := chromedp.Run(e.ctx, e.settle()); err != nil {
			t.Fatal(err)
		}
		e.js(`window.scrollTo(0, 0) || true`, nil)
		e.js(blank, nil)
		var buf []byte
		if err := chromedp.Run(e.ctx, chromedp.CaptureScreenshot(&buf)); err != nil {
			t.Fatal(err)
		}
		// The text drawn inside the window (a preview further down the
		// page, below the picture, may name files by their paths).
		var page string
		e.js(`(() => { const w = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT); const out = []; const r = document.createRange();
			for (let n; (n = w.nextNode());) { r.selectNodeContents(n); const b = r.getBoundingClientRect(); if (b.width && b.height && b.bottom > 0 && b.top < innerHeight) out.push(n.textContent); }
			return out.join(" "); })()`, &page)
		for _, bad := range []string{dir, os.Getenv("HOME"), "/tmp/", `:\`} {
			if bad != "" && strings.Contains(page, bad) {
				t.Errorf("%s shows a path of this machine (%q)", name, bad)
			}
		}
		if err := os.WriteFile(filepath.Join(out, name+".png"), buf, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// waitLong polls a condition every second for up to d (a run).
	waitLong := func(expr string, d time.Duration) {
		t.Helper()
		for end := time.Now().Add(d); ; {
			var ok bool
			e.js(`!!(`+expr+`)`, &ok)
			if ok {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("waiting %s for %s", d, expr)
			}
			time.Sleep(time.Second)
		}
	}
	closePanel := func() {
		e.js(`(() => { const x = document.getElementById("runpanel-close"); if (x) x.click(); return true; })()`, nil)
	}

	// 1. Home at the first open: the two valuations and the projection, none run.
	e.open("/home")
	e.wait(`!!document.querySelector("[data-projection='all_blocks']") && document.querySelectorAll("#home-valuations [data-valuation]").length === 2`)
	shot("home")

	// 2. The projection, run from its row on Home; its files under Open results.
	e.clickSel(`[data-run='all_blocks']`)
	waitLong(`document.querySelector("[data-results='all_blocks']")`, 5*time.Minute)
	e.open("/outputs/latest")
	e.wait(`document.getElementById("main").textContent.includes("aggregate_summary.csv")`)
	closePanel()
	shot("projection_results")

	// 3 and 4. Each valuation, run from its row on Home; its Results.
	for _, v := range []struct{ name, shot string }{{"bermuda_ebs", "ebs_results"}, {"us_stat", "us_statutory_results"}} {
		e.open("/home")
		e.wait(`!!document.querySelector("#home-valuations [data-valuation='` + v.name + `']")`)
		e.act(`(() => { const b = [...document.querySelectorAll("#home-valuations [data-valuation='` + v.name + `'] button")].find((b) => b.textContent === "Run"); if (!b) return false; b.click(); return true; })()`)
		waitLong(`document.querySelector("#home-valuations [data-valuation='`+v.name+`']") && document.querySelector("#home-valuations [data-valuation='`+v.name+`']").textContent.includes("Up to date")`, 10*time.Minute)
		// A valuation's page reads its close, which takes longer than
		// e.open waits for on the US statutory one.
		e.js(`(location.hash = "#/valuation/`+v.name+`") && true`, nil)
		waitLong(`document.getElementById("main").textContent.includes("up to date")`, 3*time.Minute)
		closePanel()
		shot(v.shot)
	}

	// 5. A product's page: the payout annuity's Mortality section.
	e.open("/product/bm_spia/mortality")
	e.wait(`document.getElementById("main").textContent.includes("Read-back")`)
	shot("product_mortality")
	e.noErrors("the quick start's pages")
}
