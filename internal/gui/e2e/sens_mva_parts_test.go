//go:build e2e

package e2e

import (
	"strings"
	"testing"
)

// mvaPart is one number of a market value adjustment on the page.
type mvaPart struct {
	Source, Text   string
	Tinted, Grayed bool
}

// mvaPartRow is a part's row on an ISWL's or an FIA's page.
func mvaPartRow(part string) string {
	return "[id$='.market_value_adjustment'] [data-part='" + part + "']"
}

func (e *env) mvaPart(part string) mvaPart {
	e.t.Helper()
	row := mvaPartRow(part)
	e.wait(`!!document.querySelector("` + row + ` .num")`)
	var p mvaPart
	e.js(`(() => { const n = document.querySelector("`+row+` .num"), b = n.querySelector(".sbase"), i = n.querySelector("input");
		return { Source: n.dataset.source, Tinted: n.classList.contains("linked"), Grayed: !!b, Text: b ? b.textContent : i ? i.value || i.placeholder : "" }; })()`, &p)
	return p
}

// wantMVAParts checks the parts: "base: words", "default: words" or a value.
func (e *env) wantMVAParts(stage string, want map[string]string) {
	e.t.Helper()
	for part, w := range want {
		p := e.mvaPart(part)
		src, words, state := strings.Cut(w, ": ")
		if !state {
			src, words = "value", w
		}
		// On Base grayed and untinted; changed, tinted.
		onBase := src == "base"
		if p.Source != src || p.Text != words || p.Grayed != onBase || p.Tinted == onBase {
			e.t.Errorf("%s: %s is %+v, want %s", stage, part, p, w)
		}
	}
}

// ACT-361: a sensitivity on one ISWL or FIA draws its MVA's floor, cap and period
// on Base until it changes them, tinted once it does, and a save writes only
// what it changes.
func TestSensMVAParts(t *testing.T) {
	const terms = "interest_sensitive_whole_life:\n  market_value_adjustment: "
	t.Run("switched on over a base without one", func(t *testing.T) {
		e := newEnvWith(t, e2eProjection)
		file := e.sensFile("mva_on", "liability_assumptions_iswl.yaml")
		e.openSens("mva_on", "iswl", file, "features/surrender")
		e.pickSwitch("mva", "on")
		e.wantMVAParts("switched on", map[string]string{"floor": "base: no limit", "cap": "base: no limit", "period_months": "base: the guarantee period"})
		e.sensPick(mvaPartRow("cap"), "default")
		e.sensPick(mvaPartRow("floor"), "value")
		e.typeIn(mvaPartRow("floor")+" input", "-0.05")
		e.saveSens("floor typed")
		e.coldOpen(sensRoute("mva_on", "iswl", "features/surrender"))
		e.wantMVAParts("reopened", map[string]string{"floor": "-0.05", "cap": "base: no limit", "period_months": "base: the guarantee period"})
		if got := sensKeys(t, file); !strings.Contains(got, "floor: -0.05") || strings.Contains(got, "cap") || strings.Contains(got, "period_months") {
			t.Errorf("the file: %s", got)
		}
		e.noErrors("ISWL MVA switched on")
	})
	t.Run("over a base with one", func(t *testing.T) {
		e := newEnvWith(t, strings.NewReplacer("modelpoints_iswl.csv", "modelpoints_iswl_mva.csv",
			"assumptions: liability_assumptions_iswl.yaml", "assumptions: act361_iswl.yaml").Replace(e2eProjection))
		e.over("act361_iswl.yaml", "iswl_mva.yaml", terms+"{market_rate: {rate: 0.05}, floor: -0.10, cap: 0.10}\n")
		file := e.sensFile("mva_over", "act361_iswl.yaml")
		untouched, empty := readText(t, file), sensKeys(t, file)
		route := sensRoute("mva_over", "iswl", "features/surrender")
		base := map[string]string{"floor": "base: -0.1", "cap": "base: 0.1", "period_months": "base: the guarantee period"}
		e.openSens("mva_over", "iswl", file, "features/surrender")
		e.wantMVAParts("untouched", base)
		e.saveSens("untouched")
		if got := readText(t, file); got != untouched {
			t.Errorf("an untouched save wrote:\n%s", got)
		}

		e.sensPick(mvaPartRow("floor"), "value")
		e.typeIn(mvaPartRow("floor")+" input", "-0.05")
		e.saveSens("floor typed")
		e.coldOpen(route)
		e.wantMVAParts("floor reopened", map[string]string{"floor": "-0.05", "cap": "base: 0.1", "period_months": "base: the guarantee period"})
		if got := sensKeys(t, file); !strings.Contains(got, "market_value_adjustment: {floor: -0.05}") {
			t.Errorf("the file has more than the floor: %s", got)
		}

		e.sensPick(mvaPartRow("cap"), "default")
		e.wantMVAParts("cap on Default", map[string]string{"cap": "default: no limit"})
		e.saveSens("cap on Default")
		e.coldOpen(route)
		e.wantMVAParts("cap reopened", map[string]string{"floor": "-0.05", "cap": "default: no limit", "period_months": "base: the guarantee period"})
		direct := e.sensFile("direct", "act361_iswl.yaml")
		writeTo(t, direct, readText(t, direct)+"interest_sensitive_whole_life:\n  market_value_adjustment:\n    - {value: {market_rate: {rate: 0.05}, floor: -0.05}}\n")
		if diff := differing(e.resetRun("iswl", direct, false), e.resetRun("iswl", file, false)); len(diff) > 0 {
			t.Errorf("the saved changes do not run as the same MVA set directly: %v", diff)
		}

		for _, part := range []string{"floor", "cap"} {
			e.sensPick(mvaPartRow(part), "base")
			e.wait(`!!document.querySelector(".kdialog, dialog[open]")`)
			e.js(`([...document.querySelectorAll("dialog[open] button")].find((b) => b.textContent.trim() === "Use the base").click(), true)`, nil)
			e.wait(`!!document.querySelector("` + mvaPartRow(part) + ` .sbase")`)
		}
		e.wantMVAParts("back on Base", base)
		e.saveSens("back on Base")
		if got := sensKeys(t, file); got != empty {
			t.Errorf("Base left %s", got)
		}
		e.noErrors("ISWL MVA over a base")
	})
	// The FIA draws its adjustment with the same widget.
	t.Run("FIA", func(t *testing.T) {
		e := newEnvWith(t, strings.Replace(e2eProjection, "assumptions: liability_assumptions_fia.yaml", "assumptions: act361_fia.yaml", 1))
		e.over("act361_fia.yaml", "liability_assumptions_fia.yaml", "fixed_indexed_annuity:\n  contract:\n    market_value_adjustment: {period_months: 84, reference_rate: 0.03, market_rate: {rate: 0.05}, floor: -0.10, cap: 0.10}\n")
		file := e.sensFile("mva_fia", "act361_fia.yaml")
		untouched := readText(t, file)
		e.openSens("mva_fia", "fia", file, "features/mva")
		e.wantMVAParts("untouched", map[string]string{"floor": "base: -0.1", "cap": "base: 0.1", "period_months": "base: 84", "reference_rate": "base: 0.03"})
		e.saveSens("untouched")
		if got := readText(t, file); got != untouched {
			t.Errorf("an untouched save wrote:\n%s", got)
		}
		e.sensPick(mvaPartRow("reference_rate"), "value")
		e.typeIn(mvaPartRow("reference_rate")+" input", "0.02")
		e.saveSens("reference rate typed")
		if got := sensKeys(t, file); !strings.Contains(got, "market_value_adjustment: {reference_rate: 0.02}") {
			t.Errorf("the file has more than the reference rate: %s", got)
		}
		e.noErrors("FIA MVA")
	})
}
