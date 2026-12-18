//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// More than one field… on an income rider's steps by age that already
// vary (by sex) opens the rules the page shows, every rule, not a fresh
// editor on no steps: a second field added there saves, and reopened the
// page shows both rules' own age steps as the file had them.
func TestMoreThanOneFieldOnVariedSteps(t *testing.T) {
	e := newEnvWith(t, walkProjection)
	p := filepath.Join(e.td, "fia_glwb.yaml")
	s := e.readFile("fia_glwb.yaml")
	old := "      utilization_by_age: [{age: 60, value: 0.10}, {age: 65, value: 0.50}, {age: 70, value: 0.80}, {age: 75, value: 0.95}]\n"
	if !strings.Contains(s, old) {
		t.Fatal("test setup: fia_glwb.yaml's utilization moved")
	}
	s = strings.Replace(s, old, "      utilization_by_age:\n        - {sex: female, value: [{age: 60, value: 0.15}, {age: 70, value: 0.85}]}\n        - {value: [{age: 60, value: 0.10}, {age: 75, value: 0.95}]}\n", 1)
	os.WriteFile(p, []byte(s), 0o644)
	rules := `[data-steps-rules="utilization_by_age"]`
	src := `[data-table-key$="utilization_by_age"] .num .src`
	e.open("/product/fiag/riders/0")
	e.wait(`!!document.querySelector('` + rules + ` .rules [data-age-steps]')`)
	e.js(`(document.querySelector('`+src+`').scrollIntoView({ block: "center" }), true)`, nil)
	e.clickSel(src)
	e.wait(`!!document.querySelector('.kmenu button[data-value="more:Varies by…"]')`)
	e.clickSel(`.kmenu button[data-value="more:Varies by…"]`)
	e.wait(`!!document.querySelector('.kmenu[data-menu=varies-by] button[data-value="more"]')`)
	e.clickSel(`.kmenu[data-menu=varies-by] button[data-value="more"]`)
	var st struct {
		Fresh, Steps int
		Full         bool
		Unsaved      bool
	}
	e.js(`(async () => { await new Promise((r) => setTimeout(r, 300)); return { fresh: document.querySelectorAll('#main [data-vary-rules]').length,
		full: !!document.querySelector('`+rules+` .varies table.rules'),
		steps: document.querySelectorAll('`+rules+` .rules [data-age-steps]').length,
		unsaved: !document.getElementById("unsaved").classList.contains("hidden") }; })()`, &st)
	if st.Fresh != 0 || !st.Full || st.Steps != 2 || st.Unsaved {
		t.Fatalf("More than one field… on the varied steps: %+v, want the one rules editor (its two rules' steps), nothing changed", st)
	}
	e.js(`(document.querySelector('#main `+rules+` .varies').setAttribute("data-more-editor", ""), true)`, nil)
	if o := e.rules([]string{"issue_age"}, 0, []map[string]string{{"issue_age": "40"}}, nil); o.Err != "" {
		t.Fatalf("adding issue age: %+v", o)
	}
	var saved bool
	e.js(saveClick, &saved)
	got := e.readFile("fia_glwb.yaml")
	for _, w := range []string{"issue_age", "0.15", "0.85", "0.95"} {
		if !strings.Contains(got[strings.Index(got, "utilization_by_age"):], w) {
			t.Errorf("the saved utilization lacks %s:\n%s", w, got[strings.Index(got, "utilization_by_age"):])
		}
	}
	e.reload()
	e.wait(`!!document.querySelector('` + rules + ` .rules [data-age-steps]')`)
	var tabs []string
	e.js(`[...document.querySelectorAll('`+rules+` .rules [data-age-steps]')].map((x) => [...x.querySelectorAll("input")].map((i) => i.value).join(","))`, &tabs)
	if len(tabs) != 2 || !strings.Contains(tabs[0], "0.15") || !strings.Contains(tabs[0], "0.85") || !strings.Contains(tabs[1], "0.1") || !strings.Contains(tabs[1], "0.95") {
		t.Errorf("reopened, the rules' age steps read %q, want the female table (60 0.15, 70 0.85) and the other (60 0.10, 75 0.95)", tabs)
	}
	e.noErrors("a second field on varied steps")
}
