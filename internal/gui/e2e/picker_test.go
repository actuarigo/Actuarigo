//go:build e2e

package e2e

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"github.com/goccy/go-yaml"
)

// deniedFiles is the disk with every folder named Denied refusing to list,
// as macOS answers for Downloads before the app is allowed in.
type deniedFiles struct{ gui.Files }

func (d deniedFiles) ReadDir(dir string) ([]fs.DirEntry, error) {
	if filepath.Base(dir) == "Denied" {
		return nil, &fs.PathError{Op: "open", Path: dir, Err: fs.ErrPermission}
	}
	return d.Files.ReadDir(dir)
}

// The file picker from In-force files: Home lists the test's home; a
// folder that cannot be listed says so inside the dialog and the list stays
// where it was; the path box opens a typed folder; the keyboard alone climbs
// with Up and chooses a file with Enter. The file, outside the model
// folder, is stored absolute and Projections › Run's Check reads it.
func TestPicker(t *testing.T) {
	e := newEnvFiles(t, e2eProjection, deniedFiles{gui.Disk()})
	home := filepath.Dir(e.td)
	os.MkdirAll(filepath.Join(home, "Denied"), 0o755)
	os.MkdirAll(filepath.Join(home, "pack", "deeper"), 0o755)
	raw, _ := os.ReadFile(filepath.Join(e.td, "modelpoints_term.csv"))
	outside := filepath.Join(home, "pack", "term_outside.csv")
	os.WriteFile(outside, raw, 0o644)
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, _ := os.ReadFile(run)
	rf = []byte(strings.Replace(string(rf), "sensitivities: sensitivities.yaml\n", "", 1))
	os.WriteFile(run, append(rf, []byte("lines: [term]\n")...), 0o644)

	e.open("/liabilities/inforce")
	e.wait(`!!document.querySelector('.card.ifile[data-file="modelpoints_term.csv"]')`)
	e.js(`[...document.querySelectorAll('.card.ifile[data-file="modelpoints_term.csv"] button')].find((b) => b.textContent === "Use another file…").click()`, nil)
	where := `document.querySelector("dialog .dbody code").textContent`
	e.wait(`!!document.querySelector('dialog [data-place="Home"]') && ` + where + ` === ` + jsq(e.td))
	e.js(`document.querySelector('dialog [data-place="Home"]').click()`, nil)
	e.wait(where + ` === ` + jsq(home) + ` && [...document.querySelectorAll("dialog .browser .entry")].some((x) => x.textContent === "testdata")`)
	e.screenshot("picker")

	// A folder that cannot be listed.
	e.js(`[...document.querySelectorAll("dialog .browser .entry")].find((x) => x.textContent === "Denied").click()`, nil)
	e.wait(`!document.querySelector("dialog .pick-error").classList.contains("hidden")`)
	var msg, at string
	e.js(`document.querySelector("dialog .pick-error").textContent`, &msg)
	e.js(where, &at)
	if !strings.Contains(msg, "Actuarigo is not allowed to open Denied") || !strings.Contains(msg, "Privacy & Security") || at != home {
		t.Errorf("a folder that cannot be listed: %q, the list at %s", msg, at)
	}

	// The path box: a typed folder opens; one that does not exist says so.
	e.js(`(() => { const b = document.querySelector('dialog input[aria-label="Go to a folder or file"]'); b.value = "~/nowhere"; [...document.querySelectorAll("dialog button")].find((x) => x.textContent === "Go").click(); })()`, nil)
	e.wait(`/does not exist/.test(document.querySelector("dialog .pick-error").textContent)`)
	e.js(`(() => { const b = document.querySelector('dialog input[aria-label="Go to a folder or file"]'); b.value = "~/pack/deeper"; [...document.querySelectorAll("dialog button")].find((x) => x.textContent === "Go").click(); })()`, nil)
	e.wait(where + ` === ` + jsq(filepath.Join(home, "pack", "deeper")) + ` && document.querySelector("dialog .pick-error").classList.contains("hidden")`)

	// The keyboard: Up is focused; Enter climbs; down to the file; Enter.
	e.wait(`document.activeElement && document.activeElement.classList.contains("up")`)
	key := func(k string) {
		if err := chromedp.Run(e.ctx, chromedp.KeyEvent(k)); err != nil {
			t.Fatal(err)
		}
	}
	key(kb.Enter)
	e.wait(where + ` === ` + jsq(filepath.Join(home, "pack")) + ` && document.activeElement.classList.contains("up")`)
	key(kb.ArrowDown) // deeper
	key(kb.ArrowDown) // term_outside.csv
	e.wait(`document.activeElement.textContent === "term_outside.csv"`)
	key(kb.Enter)
	e.wait(`!document.querySelector("dialog") && !!document.querySelector('.card.ifile[data-file="term_outside.csv"]')`)

	raw, _ = os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	var proj struct {
		Lines []struct{ Name, Inforce string } `yaml:"lines_of_business"`
	}
	if err := yaml.Unmarshal(raw, &proj); err != nil {
		t.Fatal(err)
	}
	for _, l := range proj.Lines {
		if l.Name == "term" && l.Inforce != outside {
			t.Errorf("term reads %q, want the absolute %s", l.Inforce, outside)
		}
	}

	e.open("/projection")
	var ok bool
	e.js(`(async () => {
		await new Promise(r => setTimeout(r, 300));
		document.getElementById("proj-check").click();
		for (let i = 0; i < 120; i++) {
			await new Promise(r => setTimeout(r, 250));
			if (document.getElementById("check-ok")) return /The run checks/.test(document.getElementById("check-ok").textContent);
			if (document.querySelector("#runpanel-notice.bad")) return false;
		}
		return false;
	})()`, &ok)
	if !ok {
		var text string
		e.js(`document.getElementById("runpanel").textContent`, &text)
		t.Errorf("Check on a file outside the model folder: %.600s", text)
	}
	e.noErrors("picker")
}

// Launched from a model's folder (config/run.yaml there) with the saved
// preferences on a model that has since been removed (MF1b: a last model
// that still exists would open instead, TestStartLastModel): the app opens
// the launch folder's model, the preferences now name it, and "Model
// folder" in the picker lists it.
func TestPickerLaunchFolder(t *testing.T) {
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "config")
	copyInputs(t, model, filepath.Join(dir, "tables"))
	os.WriteFile(filepath.Join(model, "e2e_projection.yaml"), []byte(e2eProjection), 0o644)
	run := filepath.Join(model, "run.yaml")
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nreserves: reserves/reserves.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+filepath.Join(dir, "out")+"\n"), 0o644)
	other := filepath.Join(dir, "Downloads", "beta", "config", "run.yaml")
	os.MkdirAll(filepath.Dir(other), 0o755)
	os.WriteFile(other, []byte("projection: projection.yaml\n"), 0o644)

	dirs := userDirs{config: filepath.Join(dir, "prefs"), home: dir}
	prefs := filepath.Join(dirs.config, "Actuarigo", "gui.json")
	os.MkdirAll(filepath.Dir(prefs), 0o755)
	raw, _ := json.Marshal(map[string]string{"run_file": other})
	os.WriteFile(prefs, raw, 0o644)
	os.RemoveAll(filepath.Dir(filepath.Dir(other)))

	e := startServer(t, bin, model, dirs, nil, func(s *gui.Server) { s.OpenAtStart("", []string{dir}) })
	var saved struct {
		RunFile string `json:"run_file"`
	}
	raw, _ = os.ReadFile(prefs)
	json.Unmarshal(raw, &saved)
	if saved.RunFile != run {
		t.Errorf("the preferences name %q, want the launch folder's %s", saved.RunFile, run)
	}

	e.open("/liabilities/inforce")
	e.wait(`!!document.querySelector('.card.ifile[data-file="modelpoints_term.csv"]')`)
	e.js(`[...document.querySelectorAll('.card.ifile[data-file="modelpoints_term.csv"] button')].find((b) => b.textContent === "Use another file…").click()`, nil)
	where := `document.querySelector("dialog .dbody code").textContent`
	e.wait(`!!document.querySelector('dialog [data-place="Home"]')`)
	e.js(`document.querySelector('dialog [data-place="Home"]').click()`, nil)
	e.wait(where + ` === ` + jsq(dir))
	e.js(`document.querySelector('dialog [data-place="Model folder"]').click()`, nil)
	e.wait(where + ` === ` + jsq(model) + ` && [...document.querySelectorAll("dialog .browser .entry")].some((x) => x.textContent === "run.yaml")`)
	e.noErrors("picker launch folder")
}

// jsq is a string as a JavaScript literal.
func jsq(s string) string { return "`" + strings.ReplaceAll(s, "`", "\\`") + "`" }

// Edit format: on File formats a primary button on each card, and on
// In-force files beside Use another file…, both opening the format's first
// product's Policies › In-force file page (UI01_6a), which names the other
// products reading the format.
func TestEditFormat(t *testing.T) {
	proj := e2eProjection +
		"  - {name: sunset, product: preneed, inforce: inforce/sunset_preneed.txt, inforce_layout: inforce/sunset_preneed.yaml, assumptions: liability_assumptions.yaml}\n" +
		"  - {name: sunset_re, product: preneed, inforce: inforce/sunset_preneed.txt, inforce_layout: inforce/sunset_preneed.yaml, assumptions: liability_assumptions.yaml}\n"
	e := newEnvWith(t, proj)
	layout := filepath.Join(e.td, "inforce", "sunset_preneed.yaml")

	e.open("/liabilities/formats")
	var primary bool
	e.js(`(() => { const b = [...document.querySelectorAll("[data-edit]")].find((x) => x.dataset.edit === `+jsq(layout)+`); return !!b && b.classList.contains("primary") && b.textContent === "Edit format"; })()`, &primary)
	if !primary {
		t.Error("File formats: no primary Edit format on the Sunset card")
	}
	e.js(`[...document.querySelectorAll("[data-edit]")].find((x) => x.dataset.edit === `+jsq(layout)+`).click()`, nil)
	e.wait(`location.hash === "#/product/sunset/policies/inforce" && !!document.getElementById("identity-grid")`)

	e.open("/liabilities/inforce")
	e.wait(`!!document.querySelector('.card.ifile[data-file="sunset_preneed.txt"] [data-edit-format]')`)
	e.js(`document.querySelector('.card.ifile[data-file="sunset_preneed.txt"] [data-edit-format]').click()`, nil)
	e.wait(`location.hash === "#/product/sunset/policies/inforce" && /also read by/.test((document.getElementById("inforce-file") || {}).textContent || "")`)
	var file string
	e.js(`document.getElementById("inforce-file").textContent`, &file)
	if !strings.Contains(file, "its format also read by sunset_re") {
		t.Errorf("the File row: %q", file)
	}
	// The wizard's old routes lead there too.
	e.open("/liabilities/formats/edit?layout=" + enc(layout))
	e.wait(`location.hash === "#/product/sunset/policies/inforce"`)
	e.noErrors("edit format")
}

// Mortality improvement's Improves by on Table shows the scale and keeps
// the rate aside; Value brings it back; a chosen scale saves and reopens
// as a scale, and cleared stays a scale, the save saying to choose a file.
func TestImprovementScale(t *testing.T) {
	e := newEnv(t)
	e.open("/product/preneed/mortality")
	const imp = `[data-improvement]`
	e.wait(`!!document.querySelector('` + imp + `')`)
	if e.segChosen(imp, "Improvement") == "None" {
		e.segIn(imp, "Improvement", "Generational")
	}
	e.wait(`!!document.querySelector('` + imp + ` [data-part=rate] input')`)
	e.typeIn(imp+` [data-part=rate] input`, "0.02")
	scale := filepath.Join(filepath.Dir(e.td), "tables", "USA_Improvements", "scale_g2_anb.csv")
	e.chooseTable(imp+` [data-part=rate]`, scale)
	e.wait(`!!document.querySelector('` + imp + ` [data-part=scale] .num.table') && !document.querySelector('` + imp + ` [data-part=rate]')`)
	e.clickSel(imp + ` [data-part=scale] .num .src`)
	e.wait(`!!document.querySelector(".kmenu button[data-value=value]")`)
	e.clickSel(".kmenu button[data-value=value]")
	e.wait(`!!document.querySelector('` + imp + ` [data-part=rate] input')`)
	var rate string
	e.js(`document.querySelector('`+imp+` [data-part=rate] input').value`, &rate)
	if rate != "0.02" {
		t.Errorf("Value brings back %q, want 0.02", rate)
	}

	e.chooseTable(imp+` [data-part=rate]`, scale)
	e.wait(`!!document.querySelector('` + imp + ` [data-part=scale] .num.table')`)
	var saved bool
	e.js(saveClick, &saved)
	file, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions.yaml"))
	if !saved || !strings.Contains(string(file), "scale_g2_anb.csv") || strings.Contains(improvementOf(string(file)), "rate: 0.02") {
		t.Fatalf("the scale is not saved (%v):\n%s", saved, file)
	}
	e.open("/home")
	e.open("/product/preneed/mortality")
	e.wait(`!!document.querySelector('` + imp + ` [data-part=scale] .num.table')`)
	var title string
	e.js(`document.querySelector('`+imp+` [data-part=scale] .num input').title`, &title)
	if !strings.HasSuffix(title, "scale_g2_anb.csv") {
		t.Errorf("reopened: the scale is %q", title)
	}
	e.js(`(() => { const i = document.querySelector('`+imp+` [data-part=scale] .num input'); i.focus(); i.value = ""; i.dispatchEvent(new Event("input", {bubbles: true})); i.blur(); return true; })()`, nil)
	if !e.has(imp + ` [data-part=scale] .num.table`) {
		t.Error("the path cleared: no longer a scale")
	}
	e.js(saveClick, &saved)
	var banner string
	e.js(`document.getElementById("banners").textContent`, &banner)
	if saved || !strings.Contains(banner, "choose a scale table file") {
		t.Errorf("saving a blank scale: saved %v, %q", saved, banner)
	}
	e.noErrors("improvement")
}
