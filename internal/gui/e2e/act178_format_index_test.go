//go:build e2e

package e2e

import (
	"path/filepath"
	"testing"
)

// ACT-178 (K08): the format editor opened a second time in the same page
// session steps from the index, as the first time; so does another format's.
func TestFormatRailSecondOpen(t *testing.T) {
	e, model := hmEnv(t)
	e.open("/assets/formats")
	for i, f := range []string{"bonds", "bonds", "mortgages"} {
		e.js(`(location.hash = "#/assets/formats", true)`, nil)
		e.wait(`!!document.getElementById("new-asset-format")`)
		format := filepath.Join(model, "formats", f+".yaml")
		before := readText(t, format)
		// Within the page session: the hash moves, nothing reloads.
		e.js(`(location.hash = `+jsString("#/assets/formats/edit?layout="+enc(format)+"&sample="+enc(filepath.Join(model, f+".csv")))+`, true)`, nil)
		e.wait(`!!document.querySelector("#step-1.cur #w-delim") && document.querySelector("#step-4 .wbody").childElementCount > 0 && !document.querySelector("#step-4.closed")`)
		for _, n := range []string{"4", "3", "4"} {
			e.clickSel(`#rail [data-section="wstep-` + n + `"]`)
			e.quietPage()
			var got struct {
				Cur, Active, Title, Step string
			}
			e.js(`(() => ({ Cur: [...document.querySelectorAll(".wstep.cur")].map((x) => x.dataset.step).join(), Active: (document.querySelector("#rail [data-section][aria-current]") || { dataset: {} }).dataset.section || "",
				Title: document.getElementById("page-title").textContent, Step: new URLSearchParams(location.hash.split("?")[1]).get("step") || "" }))()`, &got)
			title := map[string]string{"3": "Match the fields", "4": "How each value is written"}[n]
			if got.Cur != n || got.Active != "wstep-"+n || got.Title != title || got.Step != n {
				t.Errorf("open %d (%s), step %s clicked: %+v", i+1, f, n, got)
			}
		}
		if readText(t, format) != before {
			t.Errorf("open %d changed %s", i+1, f)
		}
	}
	e.noErrors("the format's index")
}
