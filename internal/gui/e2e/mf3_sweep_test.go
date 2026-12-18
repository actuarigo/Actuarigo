//go:build e2e

package e2e

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// MF3, the sweep: D2 and D6 end to end, on the chains the MF1a and MF2a
// tests leave open. The CLI half of D2 is cmd/actuarigo's
// TestMF3EmptyModelCLI.

// runFilesAnywhere are the run files anywhere under the model folder.
func runFilesAnywhere(folder string) []string {
	var out []string
	filepath.WalkDir(folder, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".yaml") {
			return nil
		}
		if raw, err := os.ReadFile(p); err == nil && runFileMark.Match(raw) {
			out = append(out, p)
		}
		return nil
	})
	return out
}

// menuRoutes are the routes of every top-bar menu's pages.
func (e *env) menuRoutes() []string {
	e.t.Helper()
	var routes []string
	e.js(apiGet("/api/state")+`.then((st) => st.menus.filter((m) => !m.unlisted).flatMap((m) => m.items.map((i) => i.id)))`, &routes)
	if len(routes) < 5 {
		e.t.Fatalf("the menus' pages: %v", routes)
	}
	return routes
}

// saveKeyOnEveryPage opens each top-bar menu's page and presses the Save
// key there (nothing changed), calling after(route) once the page is quiet.
func (e *env) saveKeyOnEveryPage(after func(route string)) {
	e.t.Helper()
	for _, r := range e.menuRoutes() {
		e.open("/" + r)
		e.modKey("s")
		e.quietPage()
		e.noErrors("#/" + r)
		after(r)
	}
}

// D2: New model… makes the blank model; the Save key on every page with
// nothing changed writes nothing; started again, the start screen's Recent
// row opens the same model with no projection, its one file byte for byte emptyModelFile.
func TestMF3BlankModelSavesAndReopens(t *testing.T) {
	parallel(t)
	dir := t.TempDir()
	cfg := filepath.Join(dir, "Start", "config")
	os.MkdirAll(cfg, 0o755)
	os.WriteFile(filepath.Join(cfg, "projection.yaml"), []byte(emptyModel(t)), 0o644)
	native := &nativePicker{}
	e, _ := mf2aStart(t, dir, filepath.Join(cfg, "projection.yaml"), native, true)
	where := filepath.Join(dir, "models")
	os.MkdirAll(where, 0o755)

	e.open("/home")
	e.wait(modelBtn("Start"))
	e.modelMenuPick("New model…")
	e.fillModelDialog(native, "Blank", where)
	e.wait(`location.hash === "#/home" && ` + modelBtn("Blank") + ` && !!document.getElementById("home-first-product") && !document.querySelector("[data-projection]")`)
	blank := filepath.Join(where, "Blank")
	model := filepath.Join(blank, "config", "projection.yaml")
	want := strings.Replace(emptyModel(t), `"fixture"`, `"e2e"`, 1)
	if raw, _ := os.ReadFile(model); string(raw) != want {
		t.Fatalf("the new model's file:\n%s\nwant\n%s", raw, want)
	}

	e.saveKeyOnEveryPage(func(r string) {
		if now, _ := os.ReadFile(model); string(now) != want {
			t.Fatalf("the Save key on #/%s changed the model:\n%s", r, now)
		}
		if got := mf2aFiles(blank); strings.Join(got, "|") != "config/projection.yaml" {
			t.Fatalf("the Save key on #/%s left the model folder holding %v", r, got)
		}
	})

	// Quit and start again (no model named: the start screen, CL3); the
	// model is first in Recent and its row opens it.
	r, _ := mf2aStart(t, dir, filepath.Join(cfg, "projection.yaml"), nil, false)
	r.open("/home")
	r.wait(`!!document.getElementById("home-start") && document.querySelector('[data-col="recent"] [data-recent]').dataset.recent === "Blank"`)
	r.clickSel(`[data-col="recent"] [data-recent="Blank"]`)
	r.wait(modelBtn("Blank") + ` && !!document.getElementById("home-first-product") && !document.querySelector("[data-projection]")`)
	var st struct {
		Projection string `json:"projection"`
	}
	r.js(apiGet("/api/state"), &st)
	if st.Projection != model {
		t.Errorf("started again, the open model is %s, want %s", st.Projection, model)
	}
	if raw, _ := os.ReadFile(model); string(raw) != want {
		t.Errorf("started again, the model's file:\n%s", raw)
	}
	if got := mf2aFiles(blank); strings.Join(got, "|") != "config/projection.yaml" {
		t.Errorf("started again, the model folder holds %v", got)
	}
	r.noErrors("the blank model, started again")
}

// D6: on a model with one projection, removed, the Save key on every top-bar
// menu's page brings no projection back; started again, Home has no
// projection row and there is no run file anywhere in the model folder.
func TestMF3RemovedProjectionStaysRemoved(t *testing.T) {
	e, dir, cfg := mf1aModel(t, emptyModel(t))
	folder := filepath.Dir(cfg)

	// A product (blank) and one projection, made on the pages.
	e.newProduct("term", "t1")
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-projection")`)
	e.js(`document.getElementById("home-new-projection").click()`, nil)
	e.wait(`!!document.querySelector("dialog #new-lines")`)
	e.typeIn(`dialog input[aria-label='Name']`, "p1")
	e.click("dialog .dfoot", "Create")
	e.wait(`location.hash === "#/projection/p1"`)
	if got := runFilesAnywhere(folder); len(got) != 1 {
		t.Fatalf("the model with one projection has run files %v", got)
	}

	// Removed on Home.
	e.open("/home")
	e.wait(`!!document.querySelector("article[data-projection='p1']")`)
	e.rowAct("p1", "remove")
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog .dfoot", "Remove")
	e.wait(`document.querySelectorAll("article.hrow").length === 0`)
	if got := runFilesAnywhere(folder); len(got) > 0 {
		t.Fatalf("removing the projection left %v", got)
	}

	e.saveKeyOnEveryPage(func(r string) {
		if got := runFilesAnywhere(folder); len(got) > 0 {
			t.Fatalf("the Save key on #/%s wrote a run file: %v", r, got)
		}
	})

	// Quit and start again: the preferences reopen the model.
	s := mf1aStart(t, needChrome(t), dir, cfg, false)
	s.open("/home")
	s.wait(`!!document.getElementById("home-new-projection")`)
	var rows int
	s.js(`document.querySelectorAll("article.hrow, [data-projection]").length`, &rows)
	if rows != 0 {
		t.Errorf("started again, Home has %d projection rows", rows)
	}
	var bad string
	s.js(badText, &bad)
	if bad != "" {
		t.Errorf("started again, Home shows %s", bad)
	}
	if got := runFilesAnywhere(folder); len(got) > 0 {
		t.Errorf("started again, the model folder has run files %v", got)
	}
	s.noErrors("started again")
}
