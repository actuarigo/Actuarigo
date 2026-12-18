//go:build e2e

package e2e

import (
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

func starterReinsurance(t *testing.T, line string) *env {
	t.Helper()
	dir := t.TempDir()
	model := filepath.Join(dir, "examples", "starter", "model")
	copyExcept(t, filepath.Join("../../..", "examples", "starter", "model"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	config := filepath.Join(model, "config")
	e := startServer(t, needChrome(t), config, userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) {
		s.OpenAtStart("", model, nil)
	})
	e.open("/product/" + line + "/reinsurance")
	e.reinsOn()
	e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
	return e
}

func TestStarterCustomTreatyKeepsChosenForm(t *testing.T) {
	e := starterReinsurance(t, "us_fda")
	e.clickSel("#add-treaty")
	e.takes("modco")
	e.wait(`document.querySelector("[data-preset=fw_block]").textContent.includes("In-force block")`)
	e.clickSel("dialog [data-preset=other]")
	e.wait(`!!document.querySelector("#treaty-page")`)
	// Live checks are debounced. The blank draft should remain quiet after
	// that check would have completed, not just during its first draw.
	e.js(`new Promise((resolve) => setTimeout(resolve, 500))`, nil)
	e.quietPage()
	e.fullShot("b01")
	if !e.has("#treaty-page [data-seg=Form] input[value=modco]:checked") || !e.has("#treaty-page [data-row=modco_rate] input") {
		t.Error("choosing modco before Something else must open a custom treaty with Modco selected and Interest credited visible")
	}
	if e.has("#treaty-check [data-engine-error], #treaty-page [required]") {
		t.Error("a blank custom treaty must not show a loader error or required field")
	}
	e.noErrors("custom treaty")
}
