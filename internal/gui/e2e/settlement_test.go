//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSettlementGradeOffSave(t *testing.T) {
	e := newEnvWith(t, featuresProjection)
	e.open("/product/spia/mortality")
	const start = `[id="field-mortality.rated_age_grade_off.start_age"] input`
	const end = `[id="field-mortality.rated_age_grade_off.end_age"] input`
	e.wait(`!!document.querySelector('` + start + `') && !!document.querySelector('` + end + `')`)
	e.typeIn(start, "80")
	e.typeIn(end, "90")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("Save was not available")
	}
	file := filepath.Join(e.td, "liability_assumptions_spia.yaml")
	e.wait(`!document.querySelector('[data-save-error]')`)
	body := readText(t, file)
	for _, key := range []string{"rated_age_grade_off:", "start_age: 80", "end_age: 90"} {
		if !strings.Contains(body, key) {
			t.Fatalf("saved basis lacks %s", key)
		}
	}
	e.open("/product/spia/modeling")
	e.open("/product/spia/mortality")
	e.wait(`document.querySelector('` + start + `')?.value === "80" && document.querySelector('` + end + `')?.value === "90"`)
	// Clearing both ages restores full ratings and removes the block.
	e.typeIn(start, "")
	e.typeIn(end, "")
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("Save was not available when clearing grade-off")
	}
	if strings.Contains(readText(t, file), "rated_age_grade_off:") {
		t.Fatal("clearing both ages retained the grade-off block")
	}
	e.noErrors("structured settlement grade-off")
}

func TestSettlementDuplicateIDSwitch(t *testing.T) {
	e := newEnvWith(t, featuresProjection)
	e.open("/product/spia/policies/inforce")
	const sw = "#allow-duplicate-ids input"
	e.wait(`!!document.querySelector('` + sw + `') && !document.querySelector('` + sw + `').checked`)
	var captured bool
	e.js(`!!(window.ssSwitch = document.querySelector('`+sw+`'))`, &captured)
	e.clickSel("#allow-duplicate-ids")
	e.wait(`!window.ssSwitch.isConnected && document.querySelector('` + sw + `')?.checked === true`)
	p := filepath.Join(e.td, "e2e_projection.yaml")
	if !strings.Contains(readText(t, p), "allow_duplicate_ids: true") {
		t.Fatal("repeated-ID setting was not saved")
	}
	e.open("/product/spia/policies")
	e.open("/product/spia/policies/inforce")
	e.wait(`document.querySelector('` + sw + `')?.checked === true`)
	e.js(`!!(window.ssSwitch = document.querySelector('`+sw+`'))`, &captured)
	e.clickSel("#allow-duplicate-ids")
	e.wait(`!window.ssSwitch.isConnected && document.querySelector('` + sw + `')?.checked === false`)
	if strings.Contains(readText(t, p), "allow_duplicate_ids:") {
		t.Fatal("disabled repeated-ID setting was retained")
	}
	e.open("/product/spia/policies")
	e.open("/product/spia/policies/inforce")
	e.wait(`document.querySelector('` + sw + `')?.checked === false`)
	e.noErrors("structured settlement repeated IDs")
}
