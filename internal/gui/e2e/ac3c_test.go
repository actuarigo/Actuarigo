//go:build e2e

package e2e

import (
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// AC3c: CMBS, CLO and ABS on the class pages. Each type's index and rows
// follow the spec's table (Reinvestment end date only on the CLO, Collateral
// only on the ABS, Balloon extension only on the CMBS, Calls on the CLO and
// ABS), a class of type Structured (a file whose structure comes from a
// column) shows the union, and the yellow line's note is on the structured
// class's pages, not the portfolio's.

// classRows are the keys of a class page's rows on a section, in order
// (source fields by their in-force key, class file keys by their field).
func (e *env) classRows(class, section string) []string {
	e.t.Helper()
	e.open("/assets/classes")
	e.wait(`!!document.querySelector(".pcard[data-class]")`)
	e.open("/asset/" + url.PathEscape(class) + "/" + section)
	e.wait(`!!document.querySelector('.kpage[data-section="` + section + `"]') && !document.querySelector("[data-readback-for].pending, [data-formula-for].pending:not([hidden])") && [...document.querySelectorAll("[data-formula-for]")].every((f) => f.textContent)`)
	var keys []string
	e.js(`[...document.querySelectorAll("#main .kgroup [data-inforce], #main .kgroup [id^='field-']")].map((r) => r.dataset.inforce || r.id.replace(/^field-/, ""))`, &keys)
	return keys
}

func TestStructuredClassPages(t *testing.T) {
	e, model := newClassesEnv(t)

	// A mixed file: its structure read from a column, so a class of type
	// Structured (D13). Written beside the example, listed after the ABS.
	cmbs, _ := os.ReadFile(filepath.Join(model, "assets", "cmbs.csv"))
	clo, _ := os.ReadFile(filepath.Join(model, "assets", "clo.csv"))
	abs, _ := os.ReadFile(filepath.Join(model, "assets", "abs.csv"))
	var mixed []string
	for i, f := range [][]byte{cmbs, clo, abs} {
		for j, line := range strings.Split(strings.TrimSpace(string(f)), "\n") {
			if j == 0 {
				if i == 0 {
					mixed = append(mixed, "structure,"+line)
				}
				continue
			}
			mixed = append(mixed, []string{"cmbs", "clo", "abs"}[i]+","+strings.ReplaceAll(line, "_", "_M_"))
		}
	}
	os.WriteFile(filepath.Join(model, "assets", "mixed.csv"), []byte(strings.Join(mixed, "\n")+"\n"), 0o644)
	format, _ := os.ReadFile(filepath.Join(model, "formats", "assets", "coverage_clo.yaml"))
	f := strings.Replace(string(format), "structure: {value: clo}", "structure: {column: structure}", 1)
	os.WriteFile(filepath.Join(model, "formats", "assets", "mixed.yaml"), []byte(f), 0o644)
	proj, _ := os.ReadFile(filepath.Join(model, "projection.yaml"))
	// The CLO and the mixed class have assumptions files of their own, so the
	// "Changes here also apply to" line is not a second note beside the
	// yellow line's.
	shared, _ := os.ReadFile(filepath.Join(model, "assets", "structured_assumptions.yaml"))
	for _, n := range []string{"clo", "mixed"} {
		os.WriteFile(filepath.Join(model, "assets", n+"_assumptions.yaml"), shared, 0o644)
	}
	add := "      - name: coverage_mixed\n        file: assets/mixed.csv\n        layout: formats/assets/mixed.yaml\n        assumptions: assets/mixed_assumptions.yaml\n"
	after := "        file: assets/abs.csv\n        layout: formats/assets/coverage_abs.yaml\n        assumptions: assets/structured_assumptions.yaml\n"
	if !strings.Contains(string(proj), after) {
		t.Fatal("the example's ABS class is not where the test expects it")
	}
	own := strings.Replace(string(proj), "formats/assets/coverage_clo.yaml\n        assumptions: assets/structured_assumptions.yaml", "formats/assets/coverage_clo.yaml\n        assumptions: assets/clo_assumptions.yaml", 1)
	os.WriteFile(filepath.Join(model, "projection.yaml"), []byte(strings.Replace(own, after, after+add, 1)), 0o644)

	// 1. The indexes.
	common := []string{"Holdings", "Current balances", "Classification", "Principal", "Coupon"}
	want := map[string][]string{
		"CMBS tranches":  append(slices.Clone(common), "Credit", "Investment expenses"),
		"CLO tranches":   append(slices.Clone(common), "Calls", "Credit", "Investment expenses"),
		"ABS tranches":   append(slices.Clone(common), "Calls", "Credit", "Investment expenses"),
		"coverage_mixed": append(slices.Clone(common), "Calls", "Credit", "Investment expenses"),
	}
	for class, names := range want {
		e.open("/asset/" + url.PathEscape(class) + "/principal")
		e.wait(`document.querySelectorAll("#rail [data-section]").length > 0 && location.hash.indexOf("/principal") > 0`)
		if got := e.railNames(); !slices.Equal(got, names) {
			t.Errorf("%s: index %v, want %v", class, got, names)
		}
	}

	// 2. Principal: the rows each type has, and the formula line.
	has := func(rows []string, k string) bool { return slices.Contains(rows, k) }
	for _, c := range []struct {
		class                       string
		reinvest, extension, extend bool
	}{{"CMBS tranches", false, true, true}, {"CLO tranches", true, false, false}, {"ABS tranches", false, false, false}, {"coverage_mixed", true, true, true}} {
		rows := e.classRows(c.class, "principal")
		for _, k := range []string{"window_start_date", "window_end_date", "legal_final_date"} {
			if !has(rows, k) {
				t.Errorf("%s Principal: no %s (%v)", c.class, k, rows)
			}
		}
		if has(rows, "reinvestment_end_date") != c.reinvest {
			t.Errorf("%s Principal: Reinvestment end date shown %v, want %v (%v)", c.class, has(rows, "reinvestment_end_date"), c.reinvest, rows)
		}
		// The balloon extension's switch (its rows nested while on); Already
		// extended only where the format maps it, which no example does.
		var sw, already bool
		e.js(`!!document.getElementById("feature-balloon_extension")`, &sw)
		e.js(`!!document.getElementById("inforce-extended")`, &already)
		if sw != c.extension || already {
			t.Errorf("%s Principal: balloon extension switch %v (want %v), already extended %v", c.class, sw, c.extension, already)
		}

		var page struct {
			Formula string   `json:"formula"`
			Smalls  []string `json:"smalls"`
		}
		e.js(`(() => ({ formula: [...document.querySelectorAll("#main .formula")].map((f) => f.textContent).join(" | "),
			smalls: [...document.querySelectorAll("#main [data-inforce] small")].map((s) => s.textContent) }))()`, &page)
		if !strings.Contains(page.Formula, "Principal is paid in equal parts on the payment dates from the window start") {
			t.Errorf("%s Principal: formula %q", c.class, page.Formula)
		}
		if !slices.Contains(page.Smalls, "First date principal may be paid") || !slices.Contains(page.Smalls, "Expected final principal date") || !slices.Contains(page.Smalls, "Information only") {
			t.Errorf("%s Principal: small lines %v", c.class, page.Smalls)
		}
		if c.reinvest && !slices.Contains(page.Smalls, "No principal before it") {
			t.Errorf("%s Principal: no small line on the reinvestment end (%v)", c.class, page.Smalls)
		}
		var rb string
		e.js(`[...document.querySelectorAll("[data-readback-for]")].map((x) => x.textContent).join(" ")`, &rb)
		if !strings.Contains(rb, "window end") {
			t.Errorf("%s Principal read-back %q", c.class, rb)
		}
		if c.reinvest && c.class == "CLO tranches" && !strings.Contains(rb, "a reinvestment end") {
			t.Errorf("the CLO's read-back %q", rb)
		}
		e.ruleCheck(c.class + " principal")
		if c.class != "coverage_mixed" {
			e.kitShot("ac3c_" + strings.TrimPrefix(c.class, "coverage_") + "_principal")
		}
	}

	// 3. Coupon: Rate type picks Fixed, Floating, and WAC on a CMBS only.
	for _, c := range []struct {
		class string
		wac   bool
	}{{"CMBS tranches", true}, {"CLO tranches", false}, {"ABS tranches", false}, {"coverage_mixed", true}} {
		rows := e.classRows(c.class, "coupon")
		for _, k := range []string{"coupon_type", "coupon_rate", "frequency", "index", "spread", "cap", "floor"} {
			if !has(rows, k) {
				t.Errorf("%s Coupon: no %s (%v)", c.class, k, rows)
			}
		}
		var page struct {
			Label, Small string
			Formula      string
			Freq         string
		}
		e.js(`(() => ({ Label: document.querySelector("#inforce-coupon_type .fname").textContent, Small: (document.querySelector("#inforce-coupon_type small") || {}).textContent || "",
			Freq: document.querySelector("#inforce-frequency .fname").textContent, Formula: (document.querySelector("#main .formula") || {}).textContent || "" }))()`, &page)
		if page.Label != "Rate type" || page.Freq != "Payments a year" || !strings.Contains(page.Formula, "A floating tranche's coupon resets each period") {
			t.Errorf("%s Coupon: %+v", c.class, page)
		}
		if (page.Small == "A WAC coupon is held at its current rate") != c.wac {
			t.Errorf("%s Coupon: the WAC line %q, want %v", c.class, page.Small, c.wac)
		}
		if c.class != "coverage_mixed" {
			e.kitShot("ac3c_" + strings.TrimPrefix(c.class, "coverage_") + "_coupon")
		}
		var opts []string
		e.openMenu("#inforce-coupon_type")
		e.clickSel(`.kmenu button[data-value="value"]`)
		e.wait(`!!document.querySelector('#inforce-coupon_type [data-source="value"]')`)
		e.js(`[...document.querySelectorAll("#inforce-coupon_type option, #inforce-coupon_type [role=option], #inforce-coupon_type .seg button")].map((o) => o.textContent.trim()).filter(Boolean)`, &opts)
		if slices.Contains(opts, "WAC") != c.wac || !slices.Contains(opts, "Floating") {
			t.Errorf("%s Coupon: Rate type offers %v", c.class, opts)
		}
		e.ruleCheck(c.class + " coupon")
	}

	// 4. Calls: on the CLO and ABS, one date, its small line, its formula.
	for class, small := range map[string]string{"CLO tranches": "The tranche's call", "ABS tranches": "A clean-up call"} {
		rows := e.classRows(class, "calls")
		if !slices.Equal(rows, []string{"expected_call_date"}) {
			t.Errorf("%s Calls: rows %v", class, rows)
		}
		var page struct{ Small, Formula string }
		e.js(`(() => ({ Small: document.querySelector("#inforce-expected_call_date small").textContent, Formula: document.querySelector("#main .formula").textContent }))()`, &page)
		if page.Small != small || !strings.Contains(page.Formula, "repaid at par on the first payment date on or after the expected call date") {
			t.Errorf("%s Calls: %+v", class, page)
		}
		e.ruleCheck(class + " calls")
		e.kitShot("ac3c_" + strings.TrimPrefix(class, "coverage_") + "_calls")
	}

	// 5. Classification: Collateral on the ABS (and the union) only.
	for class, collateral := range map[string]bool{"CMBS tranches": false, "CLO tranches": false, "ABS tranches": true, "coverage_mixed": true} {
		if rows := e.classRows(class, "classification"); has(rows, "collateral") != collateral {
			t.Errorf("%s Classification: Collateral shown %v, want %v (%v)", class, has(rows, "collateral"), collateral, rows)
		}
	}

	// 6. The yellow line: the BBB CLO's class says so on every section, one
	// note with the way to external cash flows; the CMBS and ABS say nothing;
	// the portfolio's page has none and its card keeps the count.
	for _, sec := range []string{"holdings", "principal", "credit"} {
		e.open("/asset/CLO%20tranches/" + sec)
		e.wait(`!!document.querySelector('[data-yellow-line="CLO tranches"]')`)
		var note string
		e.js(`document.querySelector('[data-yellow-line="CLO tranches"]').textContent`, &note)
		if !strings.Contains(note, "1 tranche rated below A: this approximation can misstate cash flows under severe credit stress; externally projected cash flows are recommended") {
			t.Errorf("CLO %s: the note %q", sec, note)
		}
	}
	e.open("/asset/CLO%20tranches/principal")
	e.wait(`!!document.querySelector('[data-yellow-line="CLO tranches"] [data-yellow-external]')`)
	e.ruleCheck("CLO tranches principal with the note")
	e.kitShot("ac3c_clo_yellow_line")
	e.clickSel(`[data-yellow-line="CLO tranches"] [data-yellow-external]`)
	e.wait(`!!document.querySelector("dialog[open], .modal")`)
	var typeRows []string
	e.js(`[...document.querySelectorAll("dialog[open] [data-kind], .modal [data-kind]")].map((x) => x.dataset.kind)`, &typeRows)
	if len(typeRows) > 1 {
		t.Errorf("New asset class offers %v, not External cash flows alone", typeRows)
	}
	e.js(`(document.querySelectorAll("dialog[open] button, .modal button").forEach((b) => /Cancel/.test(b.textContent) && b.click()), true)`, nil)
	for _, class := range []string{"CMBS tranches", "ABS tranches"} {
		e.open("/asset/" + url.PathEscape(class) + "/principal")
		e.classPageReady(class, "principal")
		var n int
		e.js(`document.querySelectorAll("[data-yellow-line]").length`, &n)
		if n != 0 {
			t.Errorf("%s has a yellow-line note", class)
		}
	}
	e.open("/portfolio/coverage")
	e.wait(`!!document.getElementById("portfolio-classes")`)
	var onPortfolio int
	e.js(`document.querySelectorAll("[data-yellow-line]").length`, &onPortfolio)
	if onPortfolio != 0 {
		t.Errorf("the portfolio's page still carries the yellow-line note")
	}
	e.open("/assets/portfolios")
	e.wait(`!!document.querySelector('[data-yellow-count="coverage"]')`)
	// The CMBS's balloon extension, switched on: its rows, the 10-year
	// refinance blank and the formula in a tranche's words. Last: it leaves
	// the page with an unsaved change.
	e.classPageReady("CMBS tranches", "principal")
	e.clickSel("#feature-balloon_extension .fhead input")
	e.wait(`!!document.querySelector('[id="field-extension.trigger"] input') && !document.querySelector("[data-formula-for='class:extension_formula'].pending") && !!document.querySelector("[data-formula-for='class:extension_formula']").textContent`)
	var ext struct{ Refinance, Formula string }
	e.js(`(() => ({ Refinance: document.querySelector('[id="field-extension.refinance_term_years"] small').textContent, Formula: document.querySelector('[data-formula-for="class:extension_formula"]').textContent }))()`, &ext)
	if ext.Refinance != "Blank: 10 years" || !strings.HasPrefix(ext.Formula, "At the window end, ") || !strings.Contains(ext.Formula, "the tranche's market spread") {
		t.Errorf("CMBS balloon extension %+v", ext)
	}
	e.kitShot("ac3c_cmbs_principal_extension")
	e.noErrors("structured classes")
}
