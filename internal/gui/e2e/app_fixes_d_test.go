//go:build e2e

package e2e

import (
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

func newPageWalkStarter(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	model := filepath.Join(dir, "examples", "starter", "model")
	copyExcept(t, "../../../examples/starter/model", model, "")
	copyExcept(t, "../../../tables", filepath.Join(dir, "tables"), "")
	e := startServer(t, needChrome(t), model, userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) {
		s.OpenModel(filepath.Join(model, "config", "projection.yaml"))
	})
	return e
}

func (e *env) chooseGenerator(sel, generator string) {
	e.t.Helper()
	e.wait(`!!document.querySelector('` + sel + ` option[value="` + generator + `"]')`)
	e.js(`(() => { const s = document.querySelector('`+sel+`'); s.value = "`+generator+`"; s.dispatchEvent(new Event("change", {bubbles: true})); return true; })()`, nil)
}

func (e *env) createWalkGenerator(generator, name string) {
	e.t.Helper()
	e.open("/economics/generators")
	e.js(`[...document.querySelectorAll("#main button")].find(b => b.textContent.startsWith("New generator")).click(), true`, nil)
	e.chooseGenerator("dialog select", generator)
	e.typeIn("dialog input[aria-label=Name]", name)
	e.js(`[...document.querySelectorAll("dialog button")].find(b => b.textContent === "Create").click(), true`, nil)
	e.wait(`location.hash.includes("` + name + `.yaml") && !!document.getElementById("btn-generate")`)
	e.quietPage()
}

func (e *env) walkScreenshot(name string, ok bool, selector string) {
	e.t.Helper()
	e.js(`document.querySelector('`+selector+`')?.scrollIntoView({block: "center"}), true`, nil)
	if ok {
		e.screenshot(name + "-after")
	} else {
		e.screenshot(name + "-before")
	}
}
