//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ACT-72 item 2: on the starter's bm_myga › Crediting rates (three Plan
// rows, MYGA3, MYGA5 and MYGA7, each drawing the same Renewal rate choice),
// choosing Earned rate in the second row changes that row only, on the
// page, in the saved file and after a reload.
func TestACT72ChoiceInItsOwnRow(t *testing.T) {
	e := appFixStarter(t)
	file := filepath.Join(e.td, "config", "assumptions", "myga.yaml")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const segs = `[...document.querySelectorAll('#main [role=radiogroup][aria-label="Renewal rate"]')]`
	const chosen = segs + `.map((s) => (s.querySelector("input:checked") || {}).value || "").join(",")`
	e.open("/product/bm_myga/crediting")
	e.wait(segs + `.length === 3 && ` + quiet)
	var got string
	e.js(chosen, &got)
	if got != "scenario,scenario,scenario" {
		t.Fatalf("Renewal rate as opened: %s, want scenario in each row", got)
	}
	// Each row's radios have ids of their own, and each radio its own
	// one label (the label's for= reaches it, and names it).
	var ids struct {
		Dups   []string
		Labels []int
	}
	e.js(`(() => {
		const n = {};
		for (const el of document.querySelectorAll("[id]")) n[el.id] = (n[el.id] || 0) + 1;
		return { Dups: Object.keys(n).filter((k) => n[k] > 1),
			Labels: `+segs+`.flatMap((s) => [...s.querySelectorAll("input[type=radio]")].map((r) => r.labels.length)) };
	})()`, &ids)
	if len(ids.Dups) > 0 {
		t.Errorf("ids on the page more than once: %v", ids.Dups)
	}
	for i, n := range ids.Labels {
		if n != 1 {
			t.Errorf("Renewal rate radios' labels %v: radio %d has %d, want 1 each", ids.Labels, i, n)
			break
		}
	}
	if !e.act(`(() => { const l = ` + segs + `[1].querySelector('label[data-value="earned"]'); if (!l) return false; l.click(); return true; })()`) {
		t.Fatal("no Earned rate in the second row")
	}
	e.wait(`(` + chosen + `) === "scenario,earned,scenario" || ` + quiet)
	e.js(chosen, &got)
	if got != "scenario,earned,scenario" {
		t.Fatalf("Renewal rate after Earned rate in the MYGA5 row: %s, want scenario,earned,scenario", got)
	}
	// A spread typed in MYGA5's preview of its Scenario choice stays
	// MYGA5's: an edit of MYGA7's own tenor saves MYGA7's own spread.
	const rowOf = segs + `[%d].closest(".crediting")`
	if !e.act(`(() => { const i = ` + fmt.Sprintf(rowOf, 1) + `?.querySelector('[data-others="renewal"] [data-shows="scenario"] input[data-spread]'); if (!i) return false; i.value = "-0.05"; i.dispatchEvent(new Event("input", { bubbles: true })); return true; })()`) {
		t.Fatal("no Scenario shows spread in the MYGA5 row")
	}
	if !e.act(`(() => { const s = [...` + fmt.Sprintf(rowOf, 2) + `.querySelectorAll("select[data-tenor]")].find((x) => !x.closest("[data-others]")); if (!s || ![...s.options].some((o) => o.value === "3m")) return false; s.value = "3m"; s.dispatchEvent(new Event("change", { bubbles: true })); return true; })()`) {
		t.Fatal("no tenor with 3m in the MYGA7 row")
	}
	e.appFixSave()
	after, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]string{}
	for _, l := range strings.Split(string(after), "\n") {
		for _, p := range []string{"MYGA3", "MYGA5", "MYGA7"} {
			if strings.Contains(l, "{plan: "+p+", value: {guarantee_months") {
				rows[p] = l
			}
		}
	}
	if !strings.Contains(string(before), rows["MYGA3"]+"\n") {
		t.Errorf("MYGA3's row changed: %q", rows["MYGA3"])
	}
	if want := "{plan: MYGA7, value: {guarantee_months: 84, stub: {rate: 0.04}, renewal: {tenor: 3m, spread: -0.01}, floor: 0.01}}"; !strings.Contains(rows["MYGA7"], want) {
		t.Errorf("MYGA7's row %q, want its own spread with the tenor it was given: %s", rows["MYGA7"], want)
	}
	if !strings.Contains(rows["MYGA5"], "earned_rate") || strings.Contains(rows["MYGA5"], "-0.05") {
		t.Errorf("MYGA5's row %q, want the earned rate (its Scenario preview not written)", rows["MYGA5"])
	}
	e.open("/product/bm_myga/crediting")
	e.wait(segs + `.length === 3 && ` + quiet)
	e.js(chosen, &got)
	if got != "scenario,earned,scenario" {
		t.Errorf("Renewal rate after the save and a reload: %s, want scenario,earned,scenario", got)
	}
	e.noErrors("bm_myga crediting")
}
