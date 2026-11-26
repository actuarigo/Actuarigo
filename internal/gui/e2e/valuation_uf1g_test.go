//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

func TestUSStatValuationIndices(t *testing.T) {
	const fixture = "us_stat_all_products"
	e := newModelEnv(t, "e2e_run.yaml", usWalkRun(fixture), func(td string) {
		nameBrowserIULIndex(t, td, fixture)
	})
	const row = `[data-row="block:us_stat.vm20.index_funds.SP500"]`
	const blank = "None"
	const hint = "With no column selected, products crediting on this index are not valued under VM-20."
	e.open("/valuation/us_stat_all/scenarios")
	e.wait(`!!document.querySelector('` + row + ` select')`)
	_, groups := e.usScenarioRows()
	if !slices.Contains(groups, "Indices") {
		t.Fatalf("no Indices group in %v", groups)
	}
	var options []string
	e.js(`Array.from(document.querySelector('`+row+` select').options, o => o.textContent)`, &options)
	if !slices.Contains(options, blank) || !slices.Contains(options, "Large Cap") {
		t.Fatalf("options %v, want blank and the published Large Cap fund", options)
	}
	assertHint := func() {
		t.Helper()
		e.wait(`(() => {
			const row = document.querySelector('` + row + `');
			const small = row?.querySelector('.lbl small');
			if (!small || small.textContent !== '` + hint + `' || !small.checkVisibility()) return false;
			const range = document.createRange();
			range.selectNodeContents(small);
			const box = row.getBoundingClientRect();
			return [...range.getClientRects()].every(rect => rect.left >= box.left && rect.right <= box.right && rect.right <= innerWidth);
		})()`)
	}
	assertHint()
	uf1gShot(e, "indices_blank")
	e.js(`(() => {
		const field = document.querySelector('`+row+` select');
		field.value = 'Large Cap';
		field.dispatchEvent(new Event('change', {bubbles: true}));
	})()`, nil)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	e.open("/valuation/us_stat_all/scenarios")
	e.wait(`document.querySelector('` + row + ` select')?.value === "Large Cap"`)
	uf1gShot(e, "indices_mapped")
	e.js(`(() => {
		const field = document.querySelector('`+row+` select');
		field.value = '';
		field.dispatchEvent(new Event('change', {bubbles: true}));
	})()`, nil)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	e.open("/valuation/us_stat_all/scenarios")
	e.wait(`document.querySelector('` + row + ` select')?.selectedOptions[0]?.textContent === "` + blank + `"`)
	assertHint()
	e.noErrors("Scenarios and rates indices")
}

func uf1gShot(e *env, name string) {
	dir := os.Getenv("ACTUARIGO_UF1G_SHOTS")
	if dir == "" {
		return
	}
	e.js(`(() => { document.activeElement?.blur(); document.querySelectorAll(".toasts, .toast").forEach((t) => t.remove()); return true; })()`, nil)
	var buf []byte
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1400, 1100), chromedp.CaptureScreenshot(&buf)); err != nil {
		e.t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".png"), buf, 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func nameBrowserIULIndex(t *testing.T, td, fixture string) {
	t.Helper()
	dir := filepath.Join(td, "reporting", fixture)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) string {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	proj := read(filepath.Join(dir, "projection.yaml"))
	proj = strings.Replace(proj, "run: 1}", "index: index.yaml, run: 1}", 1)
	proj = strings.Replace(proj, "assumptions: ../../us_stat/fixture_iul_assumptions.yaml", "assumptions: named_iul.yaml", 1)
	write("projection.yaml", proj)
	write("index.yaml", "file: {path: index.csv}\nscenario: {column: scenario}\ntime: {column: time}\nindices: [{index: SP500, column: SP500}]\n")
	write("index.csv", "scenario,time,SP500\n1,0,1\n1,12,1.06\n1,24,1.1236\n1,36,1.191016\n")
	basis := read(filepath.Join(td, "us_stat/fixture_iul_assumptions.yaml"))
	basis = strings.ReplaceAll(basis, "table: ../../tables/", "table: ../../../tables/")
	basis = strings.ReplaceAll(basis, "table: ../ul_", "table: ../../ul_")
	write("named_iul.yaml", strings.ReplaceAll(basis, "index: {fixed_growth: 0.06}", "index: SP500"))
}
