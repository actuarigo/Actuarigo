//go:build e2e

package e2e

import "testing"

func TestRequiredReportingStresses(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	e.open("/sensitivities/all")
	e.wait(`!!document.querySelector('[data-required-basis="ebs"]')`)
	var collapsed bool
	e.js(`!document.querySelector('[data-required-basis="ebs"]').open`, &collapsed)
	if !collapsed {
		t.Fatal("required group starts expanded")
	}
	e.clickSel("[data-required-basis=ebs] > summary")
	e.wait(`!!document.querySelector('[data-required-stress="lapse_up"]') && !!document.querySelector('[data-required-stress="lapse_down"]')`)
	reportingRuleCheckIn(e, "Required stresses group", "[data-required-basis]")
	e.kitShot("VB02_2c_required_stresses")
	// EB1a: the program writes the lapse stresses from each block's shock;
	// there is no file to open or multiplier to compare, and the group says
	// the multiplier each block runs under. Each block's row names the
	// block once: its label, not again in its text (OT2c, EB1a question 3).
	var shown bool
	e.js(`(()=>{const g=document.querySelector('[data-required-basis="ebs"]');const rows=[...g.querySelectorAll('[data-muted="deal_7"]')].map((r)=>r.textContent);return !g.querySelector('[data-required-stress="lapse_up"] a,[data-required-stress="lapse_up"][href]') && rows.length===2 && rows.every((t)=>t.split('deal_7').length===2) && rows.some((t)=>t.includes('lapse rates × 1.25')) && rows.some((t)=>t.includes('lapse rates × 0.80')) && !document.querySelector('.tag.warn,.kr-requirements');})()`, &shown)
	if !shown {
		var detail string
		e.js(`document.querySelector('[data-required-basis="ebs"]').textContent`, &detail)
		t.Fatalf("the per-block multipliers are not read back: %s", detail)
	}
	e.noErrors("required stresses")
}

func TestRequiredReportingStressesOff(t *testing.T) {
	e := newEnv(t)
	e.open("/sensitivities/all")
	var count int
	e.js(`document.querySelectorAll('[data-required-basis]').length`, &count)
	if count != 0 {
		t.Fatalf("required group while reporting off: %d", count)
	}
	e.noErrors("required stresses off")
}
