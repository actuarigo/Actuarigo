//go:build e2e

package e2e

import (
	"strings"
	"testing"
)

func TestWalkN10NewCustomGenerator(t *testing.T) {
	e := newPageWalkStarter(t)
	e.createWalkGenerator("deterministic", "audit_custom")
	var definition string
	e.js(`document.querySelector('[data-key="deterministic.definition"] input')?.value ?? ''`, &definition)
	// The old page offers Generate, whose attempt exposes the invented file.
	e.js(`(() => { const b = document.getElementById("btn-generate"); if (b.offsetParent) b.click(); return true; })()`, nil)
	e.quietPage()
	var note, banners string
	e.js(`document.getElementById("generate-nothing")?.textContent || ""`, &note)
	e.js(`document.getElementById("banners").textContent`, &banners)
	ok := definition == "" && strings.Contains(note, "no scenarios are generated") && banners == ""
	e.walkScreenshot("n10", ok, `[data-key="deterministic.definition"]`)
	if !ok {
		t.Fatalf("new custom generator: definition %q, note %q, banners %q", definition, note, banners)
	}
	e.save()
	e.reload()
	e.wait(`document.getElementById("generate-nothing")?.textContent.includes("no scenarios are generated") && !document.querySelector("#banners .bad")`)
	e.noErrors("blank custom generator")
}
