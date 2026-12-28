//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// ownPartsShown reads a block drawn at sel: want is how a setting not typed
// must read, and each one that reads otherwise, and each choice marked, is
// returned; n is the settings not typed.
func (e *env) ownPartsShown(sel string) (n int, wrong []string) {
	e.t.Helper()
	var got struct {
		N     int
		Wrong []string
	}
	e.js(`(() => { const f = document.querySelector(`+jsString(sel)+`), wrong = [], own = "each product's own";
		const boxes = [...f.querySelectorAll(".num[data-source=default]")];
		for (const b of boxes) {
			const i = b.querySelector("input"), tab = b.querySelector(".src").textContent.replace("▾", "").trim(), at = (i.getAttribute("aria-label") || "") + ": " + tab + " | " + i.placeholder + " | " + i.title;
			if (tab !== "Base" || i.value !== "" || i.placeholder !== own || !i.title.startsWith("Each product's own.")) wrong.push(at);
		}
		for (const i of f.querySelectorAll("input[type=radio]:checked")) if (i.closest("[data-sens-switch], [data-sens-head]") === null && i.labels[0].textContent !== "Each product's own") wrong.push("marked: " + i.labels[0].textContent);
		for (const i of f.querySelectorAll("input[type=checkbox]:not([data-dim])")) wrong.push("a switch: " + i.closest("div").outerHTML.slice(0, 300));
		if (/\bDefault\b/.test(f.innerText)) wrong.push("reads Default: " + f.innerText.replace(/\s+/g, " "));
		return { N: boxes.length, Wrong: wrong }; })()`, &got)
	return got.N, got.Wrong
}

// ACT-464: on Every product a setting of a block that is not typed is each
// product's own when it runs, so the page says that, not Default with the
// loader's blank, and marks no choice nobody made. Every kind of block and
// rate written by its settings (partKinds).
func TestEveryProductUntypedPartsSayOwn(t *testing.T) {
	for _, c := range []struct {
		name, projection, section, key, feature string
		n                                       int // the settings not typed drawn, at least
	}{
		{"an FDA's crediting", linesOnly("fda"), "crediting", "account_value.crediting", "", 3},
		{"an ISWL's crediting", linesOnly("iswl"), "crediting", "interest_sensitive_whole_life.accumulation_rate", "", 3},
		{"an FDA's market value adjustment", linesOnly("fda"), "features/mva", "account_value.contract.market_value_adjustment", "mva", 3},
		{"an ISWL's market value adjustment", linesOnly("iswl"), "features/surrender", "interest_sensitive_whole_life.market_value_adjustment", "mva", 3},
		{"an FIA's market value adjustment", linesOnly("fia"), "features/mva", "fixed_indexed_annuity.contract.market_value_adjustment", "mva", 3},
		{"dynamic lapse", linesOnly("fda"), "lapse/dynamic", "lapse.dynamic", "dynamic_lapse", 3},
		{"mortality improvement", linesOnly("term"), "mortality", "mortality.improvement", "", 2},
		{"the ART premium", linesOnly("term"), "features/post_level_term", "post_level_term.art_premium_per_1000", "post_level_term", 1},
		{"the ART mode factors", linesOnly("term"), "features/post_level_term", "post_level_term.art_modal_factors", "post_level_term", 4},
		{"the dividend accumulation rate", parProjection, "dividends/option", "dividends.accumulation_rate", "", 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnvWith(t, c.projection)
			file := e.sensFile("own", "")
			start := readText(t, file)
			e.openSens("own", "", file, c.section)
			if c.feature != "" {
				e.pickSwitch(c.feature, "on")
			}
			sel := "[id='field-" + c.key + "']"
			e.wait(`!!document.querySelector("` + sel + ` .src")`)
			e.sensPick(sel, "value")
			if e.has(sel+" [data-mva-edit]") && !e.has(sel+" [data-mva-terms]") {
				e.clickSel(sel + " [data-mva-edit]")
			}
			if c.n > 0 {
				e.wait(`!!document.querySelector("` + sel + ` .num[data-source=default]")`)
			}
			n, wrong := e.ownPartsShown(sel)
			if n < c.n || len(wrong) > 0 {
				t.Errorf("%d settings not typed (want %d or more), not said to be each product's own:\n%s", n, c.n, strings.Join(wrong, "\n"))
			}
			e.saveSens("nothing typed")
			if got := readText(t, file); c.feature == "" && got != start {
				t.Errorf("nothing typed, and the save wrote\n%s", got)
			}
			e.noErrors(c.name)
		})
	}
}

// A block an earlier version saved as rules replaces each product's whole, so
// a setting it leaves out runs at its default: that page still says Default,
// and a save with nothing changed keeps every byte.
func TestEveryProductWholeBlockStillSaysDefault(t *testing.T) {
	e := newEnvWith(t, linesOnly("fda"))
	file := e.sensFile("whole", "")
	text := readText(t, file) + "account_value:\n  crediting:\n    - {value: {floor: 0.015}}\n"
	writeTo(t, file, text)
	e.openSens("whole", "", file, "crediting")
	const part = "[id='field-account_value.crediting'] [data-part=guarantee_months] .num"
	e.wait(`!!document.querySelector("` + part + `")`)
	var got string
	e.js(`(() => { const n = document.querySelector("`+part+`"); return n.querySelector(".src").textContent.replace("▾", "").trim() + " | " + n.querySelector("input").placeholder; })()`, &got)
	if got != "Default | every month" {
		t.Errorf("a setting left out of a block that replaces the product's reads %q", got)
	}
	// The run is as shown: the product with that minimum and nothing else of
	// its crediting, not its own crediting with the minimum.
	base := filepath.Join(e.td, "liability_assumptions_fda.yaml")
	product := readText(t, base)
	i, j := strings.Index(product, "  crediting:\n"), strings.Index(product, "  contract:\n")
	if i < 0 || j < i {
		t.Fatal("the product's crediting moved")
	}
	_, whole, err := act171Run(e, "fda", file)
	if err != nil {
		t.Fatal(err)
	}
	writeTo(t, base, product[:i]+"  crediting: {floor: 0.015}\n"+product[j:])
	alone, _, err := act171Run(e, "fda", file)
	if err != nil {
		t.Fatal(err)
	}
	writeTo(t, base, product)
	if moved := act171Moved(t, alone, whole); len(moved) > 0 {
		t.Errorf("the settings left out do not run at their defaults: %v", moved)
	}
	writeTo(t, file, strings.Replace(text, "\n    - {value: {floor: 0.015}}", " {floor: 0.015}", 1))
	_, merged, err := act171Run(e, "fda", file)
	if err != nil {
		t.Fatal(err)
	}
	if len(act171Moved(t, merged, whole)) == 0 {
		t.Error("the block runs as its part merged into the product's: it proves nothing")
	}
	writeTo(t, file, text)
	if msg := e.saveDocument(filepath.Clean(file)); msg != "" || readText(t, file) != text {
		t.Errorf("a save with nothing changed (%q) wrote\n%s", msg, readText(t, file))
	}
	e.noErrors("a whole block")
}
