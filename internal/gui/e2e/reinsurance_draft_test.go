//go:build e2e

package e2e

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

func TestStarterPresetTreatyWaitsForSave(t *testing.T) {
	e := starterReinsurance(t, "us_wl")
	before := e.readFile("projection.yaml")
	add := func() {
		e.pickPreset("coins_qs")
		e.typeIn(`dialog input[aria-label="Share ceded"]`, "0.25")
		if msg := e.presetAdd(); msg != "" {
			t.Fatal(msg)
		}
		e.wait(`!!document.querySelector("#reinsurance [data-list=treaties] a.row") && document.querySelector("#reinsurance [data-list=treaties] a.row").textContent.includes("coinsurance_1")`)
	}
	add()
	// Reload discards the browser draft. Accept Chromium's navigation
	// confirmation if it asks about the page's unsaved changes.
	chromedp.ListenTarget(e.ctx, func(event any) {
		if d, ok := event.(*page.EventJavascriptDialogOpening); ok && d.Type == page.DialogTypeBeforeunload {
			go func() { _ = chromedp.Run(e.ctx, page.HandleJavaScriptDialog(true)) }()
		}
	})
	e.reload()
	e.wait(`!!document.querySelector("[data-master=reinsurance]")`)
	e.fullShot("n02")
	if e.has("[data-master=reinsurance].on") {
		t.Error("the preset treaty reopened without Save and check")
	}
	treaty := filepath.Join(e.td, "reinsurance_us_wl.yaml")
	if _, err := os.Stat(treaty); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("treaty file should not exist before Save and check, stat returned %v", err)
	}
	if !bytes.Equal([]byte(before), []byte(e.readFile("projection.yaml"))) {
		t.Error("adding the preset changed the projection before Save and check")
	}
	if t.Failed() {
		return
	}

	e.reinsOn()
	add()
	// Looking for an in-force file must not commit a preset either. Save
	// and check is still available after moving to another product section.
	e.open("/product/us_wl/policies/inforce")
	e.clickSel("#inforce-file")
	e.wait(`!!document.querySelector('dialog input[aria-label="Go to a folder or file"]')`)
	e.click("dialog", "Cancel")
	if _, err := os.Stat(treaty); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("opening the file picker committed the preset, stat returned %v", err)
	}
	e.wait(`document.getElementById("btnSave").textContent.includes("Save and check")`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	e.open("/product/us_wl/reinsurance")
	e.reload()
	e.wait(`!!document.querySelector("#reinsurance [data-list=treaties] a.row") && document.querySelector("#reinsurance [data-list=treaties] a.row").textContent.includes("25%")`)
	if got := e.readFile("reinsurance_us_wl.yaml"); !strings.Contains(got, "quota_share: 0.25") {
		t.Errorf("the explicitly saved preset:\n%s", got)
	}
	e.noErrors("preset treaty draft and save")
}
