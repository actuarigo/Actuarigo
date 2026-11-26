//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// SM4: the shipped starter (examples/starter/model/) as a first launch
// opens it: the app started from the model folder with no model opened
// before (the package's folder is the model, config/ beside the program).
// Home names the model and lists its one projection, current, with its
// eight products, and the two valuations by their bases' plain names
// ("US statutory", "Bermuda EBS"), none saying a file is missing;
// no banner, no start screen, no error on the page.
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
	e := startServer(t, bin, filepath.Join(dir, "nothing"), dirs, nil, func(s *gui.Server) { s.OpenAtStart("", []string{model}) })
	e.open("/home")
	e.wait(modelBtn("model") + ` && !!document.querySelector("[data-projection='all_blocks']") && document.querySelectorAll("#home-valuations [data-valuation]").length === 2`)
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
	if strings.Join(page.Projections, ",") != "all_blocks" || strings.Join(page.Valuations, ",") != "bermuda_ebs,us_stat" || page.Start || page.Banners != "" || page.Errors != "" {
		t.Errorf("Home on the starter: %+v", page)
	}
	// Each valuation by its basis's plain name, never its id title-cased
	// ("Us Stat").
	if page.Labels["us_stat"] != "US statutory" || page.Labels["bermuda_ebs"] != "Bermuda EBS" {
		t.Errorf("Home's valuation labels on the starter: %v", page.Labels)
	}
	for _, block := range []string{"us_preneed", "us_wl", "us_fda", "us_ulsg", "us_term", "bm_myga", "bm_fia", "bm_spia"} {
		if !strings.Contains(page.Row, block) {
			t.Errorf("the projection's row does not name %s: %q", block, page.Row)
		}
	}
	e.noErrors("the starter model's Home")
}
