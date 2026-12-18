//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/chromedp/chromedp"
)

// SM4 and CL3: the shipped starter (examples/starter/model/) as the
// package starts: the app started from the model folder (the package's
// folder is the model, config/ beside the program) opens no model (CL3
// item 0) and offers it on the start screen as "Open the starter", the
// recent models beside it (one whose folder is gone grayed, "Folder not
// found"). Its row opens it: Home names the model and lists its one
// projection, current, with its eight products, and the three valuations by
// their bases' plain names ("US statutory", "Bermuda EBS", "IFRS 17"), none saying a
// file is missing; no banner, no start screen, no error on the page. With
// E2E_SHOTS set, the start screen at 1400×1100 (CL3's screenshots).
func TestStarterModelOpens(t *testing.T) {
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	// The model at the depth it ships at, its tables beside it as its
	// paths expect.
	model := filepath.Join(dir, "examples", "starter", "model")
	copyExcept(t, filepath.Join("../../..", "examples", "starter", "model"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	dirs := userDirs{config: filepath.Join(dir, "prefs"), home: dir}
	models := filepath.Join(dir, "Models")
	bermuda := betaModel(t, models, "Bermuda Re 2026 Q4", "run")
	fda := betaModel(t, models, "FDA deal pricing", "run")
	term := betaModel(t, models, "Term pricing copy", "run")
	proj := func(m string) string { return filepath.Join(m, "config", "projection.yaml") }
	raw, _ := json.Marshal(map[string]any{"recent": []string{proj(bermuda), proj(fda), proj(term)}})
	os.MkdirAll(filepath.Join(dirs.config, "Actuarigo"), 0o755)
	os.WriteFile(filepath.Join(dirs.config, "Actuarigo", "gui.json"), raw, 0o644)
	e := startServer(t, bin, filepath.Join(dir, "nothing"), dirs, nil, func(s *gui.Server) { s.OpenAtStart("", "", []string{model}) })
	if os.Getenv("E2E_SHOTS") != "" {
		if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1400, 1100)); err != nil {
			t.Fatal(err)
		}
	}
	e.open("/home")
	e.wait(`!!document.getElementById("home-start") && ` + modelBtn("") + ` && document.querySelectorAll('[data-col="recent"] [data-recent]').length === 3`)
	st := e.startScreenNow()
	if len(st.Start) != 3 || st.Start[2] != "Open the starter / The example model that came with this download" || len(st.Recent) != 3 || st.Recent[0] != "Bermuda Re 2026 Q4 / "+bermuda || st.Menus {
		t.Errorf("the packaged start screen: %+v", st)
	}
	e.screenshot("CL3_start_screen")
	os.RemoveAll(term)
	e.reload()
	e.wait(`!!document.querySelector('[data-recent="Term pricing copy"][data-gone]')`)
	if st := e.startScreenNow(); st.Recent[2] != "Term pricing copy / "+term+" / Folder not found" || st.Banners != "" {
		t.Errorf("a recent model whose folder is gone: %+v", st)
	}
	e.screenshot("CL3_start_screen_folder_not_found")
	e.clickSel(`[data-start="starter"]`)
	e.open("/home")
	e.wait(modelBtn("model") + ` && !!document.querySelector("[data-projection='all_blocks']") && document.querySelectorAll("#home-valuations [data-valuation]").length === 3`)
	var page struct {
		Projections, Valuations []string
		Labels                  map[string]string
		Start                   bool
		Banners, Errors, Row    string
	}
	e.js(`({Projections: [...document.querySelectorAll("#main [data-projection]")].map((r) => r.dataset.projection),
		Valuations: [...document.querySelectorAll("#home-valuations [data-valuation]")].map((r) => r.dataset.valuation).sort(),
		Labels: Object.fromEntries([...document.querySelectorAll("#home-valuations [data-valuation]")].map((r) => [r.dataset.valuation, r.querySelector(".hname").textContent])),
		Start: !!document.getElementById("home-start"),
		Banners: document.getElementById("banners").textContent,
		Errors: [...document.querySelectorAll("#main [data-file-error], #main [data-valuation-error]")].map((x) => x.textContent).join(" | "),
		Row: document.querySelector("[data-projection='all_blocks']").textContent})`, &page)
	if strings.Join(page.Projections, ",") != "all_blocks" || strings.Join(page.Valuations, ",") != "bermuda_ebs,ifrs17,us_stat" || page.Start || page.Banners != "" || page.Errors != "" {
		t.Errorf("Home on the starter: %+v", page)
	}
	// Each valuation by its basis's plain name, never its id title-cased
	// ("Us Stat").
	if page.Labels["us_stat"] != "US statutory" || page.Labels["bermuda_ebs"] != "Bermuda EBS" || page.Labels["ifrs17"] != "IFRS 17" {
		t.Errorf("Home's valuation labels on the starter: %v", page.Labels)
	}
	for _, block := range []string{"us_preneed", "us_wl", "us_fda", "us_ulsg", "us_term", "bm_myga", "bm_fia", "bm_spia"} {
		if !strings.Contains(page.Row, block) {
			t.Errorf("the projection's row does not name %s: %q", block, page.Row)
		}
	}
	e.noErrors("the starter model's Home")
}
