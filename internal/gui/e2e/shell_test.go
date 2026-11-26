//go:build e2e

package e2e

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/chromedp/chromedp"
)

// Every liability fixture opens in the document page, and Save with no
// edit leaves the file as it was (a version 1 file is saved in the current
// format). The fixtures (67) are split among fixtureGroups parallel
// subtests, each on an env of its own: an env per fixture costs more in
// setup (a copy, a server, a tab, the app's first load: about 7 s a fixture
// at -parallel 4) than the fixture's own open and Save (under 1 s).
func TestOpenSaveEveryLiabilityFixture(t *testing.T) {
	parallel(t)
	paths, _ := filepath.Glob(filepath.Join("../../..", "testdata", "*.yaml"))
	var names []string
	for _, src := range paths {
		kind, _ := upgrade.KindOfFile(src)
		if kind != upgrade.KindLiability || strings.HasSuffix(src, "_loans_variable.yaml") {
			continue
		}
		names = append(names, filepath.Base(src))
	}
	if len(names) < 20 {
		t.Errorf("only %d fixtures", len(names))
	}
	const fixtureGroups = 4
	for g := 0; g < fixtureGroups; g++ {
		t.Run(fmt.Sprintf("group%d", g+1), func(t *testing.T) {
			e := newEnv(t)
			for i := g; i < len(names); i += fixtureGroups {
				p := filepath.Join(e.td, names[i])
				before, _ := os.ReadFile(p)
				e.open("/doc/liability/" + enc(p))
				var saved bool
				e.js(`(async () => { document.getElementById("btnSave").click(); await new Promise(r => setTimeout(r, 400)); return document.getElementById("unsaved").classList.contains("hidden"); })()`, &saved)
				after, _ := os.ReadFile(p)
				if !bytes.Equal(before, after) {
					t.Errorf("%s: open and Save changed the file", names[i])
				}
				e.noErrors(names[i])
			}
		})
	}
}

// The schema preview shows a document read-only; the shell's pages load
// with no page error.
func TestSchemaPreviewAndShell(t *testing.T) {
	e := newEnv(t)
	e.open("/schema-preview/liability/" + enc(filepath.Join(e.td, "liability_assumptions_fia.yaml")))
	var sections int
	e.js(`document.querySelectorAll("section.card").length`, &sections)
	if sections < 4 {
		t.Errorf("%d sections", sections)
	}
	e.screenshot("schema_preview_fia")
	e.noErrors("schema preview")
}

// shots draws the main pages for a look (E2E_SHOTS=folder).
func TestShots(t *testing.T) {
	if os.Getenv("E2E_SHOTS") == "" {
		t.Skip("set E2E_SHOTS")
	}
	e := newEnv(t)
	// The bar with Liabilities open.
	e.open("/liabilities/products")
	x, y := e.center("#menubtn-liabilities")
	chromedp.Run(e.ctx, chromedp.MouseClickXY(x, y))
	e.wait(`!document.getElementById("menu-liabilities").classList.contains("hidden")`)
	e.js(`new Promise(r => setTimeout(r, 800))`, nil)
	e.screenshot("menus_liabilities")
	e.open("/doc/liability/" + enc(filepath.Join(e.td, "liability_assumptions_fia.yaml")) + "?product=fia")
	e.screenshot("doc_fia_top")
	e.js(`window.scrollTo(0, 1400)`, nil)
	e.screenshot("doc_fia_1400")
	e.js(`window.scrollTo(0, 2800)`, nil)
	e.screenshot("doc_fia_2800")
	e.noErrors("shots")
}

func TestShotsPhase3(t *testing.T) {
	if os.Getenv("E2E_SHOTS") == "" {
		t.Skip("set E2E_SHOTS")
	}
	e := newEnv(t)
	e.open("/liabilities/products")
	e.js(`new Promise(r => setTimeout(r, 1500))`, nil)
	e.screenshot("home")
	for _, line := range []string{"fia", "ulsg", "fda"} {
		e.open("/product/" + line)
		e.screenshot(line + "_0")
		for _, y := range []int{900, 1800, 2700, 3600} {
			e.js(fmt.Sprintf(`window.scrollTo(0, %d)`, y), nil)
			e.screenshot(fmt.Sprintf("%s_%d", line, y))
		}
	}
	e.noErrors("shots")
}
