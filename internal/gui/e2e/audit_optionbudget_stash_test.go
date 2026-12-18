//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// Changing an index strategy's method must not give it a different, removed
// strategy's crediting basis. A specified credit of zero (blank) stays zero
// even if the removed strategy used a scenario-derived option budget.
func TestAuditOptionBudgetCrossesStrategyAfterRemove(t *testing.T) {
	e := newEnvWith(t, strategyScenarios)
	const a, b = "AUDIT_A", "AUDIT_B"
	for _, name := range []string{a, b} {
		e.open("/product/fia/strategies")
		e.wait(`!!document.querySelector("[data-add-strategy]")`)
		e.clickSel("[data-add-strategy]")
		e.wait(`!!document.querySelector(".kstrat[data-strategy='']")`)
		e.typeIn("[data-field=Name] input", name)
		e.wait(`document.getElementById("page-title").textContent === ` + jsString(name))
		e.save()
	}
	setMethod := func(m string) {
		e.js(`(() => { const s = document.querySelector("select[aria-label=Method]"); s.value = `+jsString(m)+`; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	}
	e.openStrategy("fia", a)
	setMethod("specified")
	e.wait(`!!document.querySelector('[data-row="renewal"] label[data-value=budget]')`)
	e.clickSel(`[data-row="renewal"] label[data-value=budget]`)
	e.wait(`!!document.querySelector('[data-row="renewal.budget"] label[data-value=rate]')`)
	e.clickSel(`[data-row="renewal.budget"] label[data-value=rate]`)
	e.wait(`!!document.querySelector('select[aria-label="Scenario tenor"]')`)
	var tenor string
	e.js(`(() => { const s = document.querySelector('select[aria-label="Scenario tenor"]'); s.value = [...s.options].find(o => !o.disabled && o.value).value; s.dispatchEvent(new Event("change")); return s.value; })()`, &tenor)
	setMethod("cap")
	e.wait(`!!document.querySelector('[data-row="renewal.solve"]')`)
	e.save()
	e.pageMenu("Remove strategy")
	e.wait(`!!document.querySelector("dialog")`)
	e.js(`[...document.querySelectorAll("dialog button")].find(b => b.textContent === "Remove").click()`, nil)
	e.wait(`!document.querySelector("dialog") && /\/strategies$/.test(location.hash)`)
	e.clickSel(`[data-index-strategies] .klist a.row[data-item=` + jsString(b) + `]`)
	e.wait(`!!document.querySelector(` + jsString(`[data-strategy=`+jsString(b)+`]`) + `)`)
	setMethod("specified")
	e.wait(`!!document.querySelector('[data-row="renewal"] input:checked')`)
	var mode string
	e.js(`document.querySelector('[data-row="renewal"] input:checked').value`, &mode)
	e.save()
	got := strategyText(t, filepath.Join(e.td, kitStrategyLines[0].basis), b)
	if mode != "specified" || strings.Contains(got, "renewal:") {
		t.Errorf("%s inherited deleted %s's %s scenario option budget, mode = %q; want Specified with no renewal\n%s", b, a, tenor, mode, got)
	}
}
