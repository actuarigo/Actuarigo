//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// UP1b (UP1b_sensitivity_mortality_grading): a
// sensitivity's product page sets prudent-estimate mortality's grading;
// the product's own page does not show it. On a new sensitivity of one
// product (term, the life fixture): its group on Mortality after the
// improvement, the numbers set by value (no Scale or Add), the industry
// table picked by its name (never a path) and the credibility set and
// saved as exactly those two keys, the
// group's read-back in words, reloaded as set, Reset to Base taking them
// out. With VP_SHOTS set, the page is captured at 1400×1100
// (us_pe_mortality).
func TestUP1bSensitivityMortalityGrading(t *testing.T) {
	e := newEnv(t)
	e.open("/sensitivities/new")
	e.wait(`!!document.getElementById("sensName")`)
	e.typeIn("#sensName", "pe")
	e.pick("#main", "Choose products")
	e.js(`(document.querySelector("#main input[type=checkbox][aria-label=term]").click(), true)`, nil)
	e.click("#main", "Create")
	e.wait(`location.hash.startsWith("#/sensitivity/pe/product/term/")`)
	files, _ := filepath.Glob(filepath.Join(e.td, "sens", "*pe*.yaml"))
	if len(files) != 1 {
		t.Fatalf("the sensitivity's files: %v", files)
	}
	file := files[0]
	before, _ := os.ReadFile(file)

	const table, cred = "[id='field-mortality.toward.table']", "[id='field-mortality.toward.credibility']"
	e.open(sensRoute("pe", "term", "mortality"))
	e.wait(`!!document.querySelector("` + cred + ` .num")`)
	var g struct {
		Groups, Rows []string
		Weights      bool
	}
	readGroup := func() {
		e.js(`(() => { const box = document.querySelector("`+cred+`").closest(".kgroup");
			return { Groups: [...document.querySelectorAll(".kpage .kgroup")].map((x) => (x.querySelector(".gh") || {}).textContent || ""),
				Rows: [...box.querySelectorAll("[id^='field-'] .fname")].map((x) => x.textContent),
				Weights: !!document.querySelector("[id='field-mortality.toward.weights']") }; })()`, &g)
	}
	readGroup()
	want := []string{"Industry table", "Date of the industry table", "Central date of the company experience", "Credibility", "Credibility method",
		"Last duration with 50 or more claims", "Company rates alone through", "Grading ends at", "Margins"}
	if strings.Join(g.Rows, "|") != strings.Join(want, "|") || g.Weights {
		t.Errorf("the group's rows %v (weights drawn %v), want %v", g.Rows, g.Weights, want)
	}
	at := -1
	for i, h := range g.Groups {
		if strings.HasPrefix(h, "Graded toward an industry table") {
			at = i
		}
	}
	if at < 1 || !strings.HasPrefix(g.Groups[at-1], "Improvement") {
		t.Errorf("the group is not after the improvement: %v", g.Groups)
	}
	// Set by value: Base and Value, no Scale or Add.
	if m := strings.Join(e.sensMenu(cred), " · "); strings.Contains(m, "Scale") || strings.Contains(m, "Add +") || !strings.HasPrefix(m, "Base✓") {
		t.Errorf("the credibility's menu: %s", m)
	}
	e.wait(`/No grading/.test((document.querySelector("[data-readback-for='mortality.toward']") || {}).textContent || "")`)

	// The industry table chosen in the table browser (CL4b, which replaced
	// CL4a's pick by name): Table… opens it, its Library's mortality tables
	// listed first; using one copies it into the model's tables folder;
	// then the credibility, by value.
	const vbtName = "2015 VBT, age nearest birthday"
	vbt := filepath.Join(e.td, "tables", "USA_Mortality", "2015_vbt_anb.csv")
	os.Remove(vbt)
	if m := strings.Join(e.sensMenu(table), " · "); !strings.HasPrefix(m, "Base✓") || !strings.Contains(m, "Table…") {
		t.Errorf("the industry table's menu: %s", m)
	}
	e.sensPick(table, "drawer")
	e.wait(`!!document.querySelector(".kbrowser [data-place=library]")`)
	e.clickSel(".kbrowser [data-place=library]")
	var first string
	e.js(`(document.querySelector(".kbrowser [data-col=group] [data-group]") || {}).dataset?.group || ""`, &first)
	if !strings.HasPrefix(first, "kind:mortality") {
		t.Errorf("the library's first group for the industry table: %q", first)
	}
	e.browserShow("library", "USA_Mortality/2015_vbt_anb.csv")
	e.wait(`document.querySelector(".kbrowser [data-browser-name]").textContent === "` + vbtName + `" && !document.querySelector(".kbrowser [data-browser-use]").disabled`)
	e.clickSel(".kbrowser [data-browser-use]")
	e.wait(`!document.querySelector(".kbrowser[data-browser=sheet]")`)
	for i := 0; ; i++ { // the copy is made by the pick's call, after the drop-down shows it
		if _, err := os.Stat(vbt); err == nil {
			break
		} else if i == 200 {
			t.Fatalf("the pick did not copy the table into the model: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.sensPick(cred, "value")
	e.wait(`document.querySelector("` + cred + ` .num").dataset.source === "value"`)
	e.typeIn(cred+" .num input", "0.96")
	e.wait(`(document.querySelector("[data-readback-for='mortality.toward']") || {}).textContent.includes("Mortality graded toward 2015 VBT, age nearest birthday, credibility 0.96.")`)
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	rel, _ := filepath.Rel(filepath.Dir(file), vbt)
	after, _ := os.ReadFile(file)
	if got, want := string(after), strings.TrimRight(string(before), "\n")+"\nmortality:\n  toward:\n    table: "+rel+"\n    credibility: 0.96\n"; got != want {
		t.Errorf("the sensitivity's file:\n%s\nwant:\n%s", got, want)
	}
	// Reloaded: the two the sensitivity's own, the rest on Base.
	e.open("/sensitivities/all")
	e.open(sensRoute("pe", "term", "mortality"))
	e.wait(`!!document.querySelector("` + cred + ` .num")`)
	var shown string
	e.js(`(() => { const r = document.querySelector("`+table+`"); const i = r.querySelector("input"); return (i && (i.title || i.value)) || r.textContent; })()`, &shown)
	if !strings.Contains(shown, "2015_vbt_anb") {
		t.Errorf("reloaded: the industry table %q", shown)
	}
	var st struct{ Cred, Value, Date string }
	e.js(`({ Cred: document.querySelector("`+cred+` .num").dataset.source,
		Value: (document.querySelector("`+cred+` .num input") || {}).value || "",
		Date: document.querySelector("[id='field-mortality.toward.table_date'] .num").dataset.source })`, &st)
	if st.Cred == "base" || st.Value != "0.96" || st.Date != "base" {
		t.Errorf("reloaded: %+v", st)
	}
	// The screenshot as reloaded: the industry table by its name.
	e.wait(`(document.querySelector("[data-readback-for='mortality.toward']") || {}).textContent.includes("Mortality graded toward 2015 VBT, age nearest birthday, credibility 0.96.")`)
	e.vpShot("us_pe_mortality")
	// Behind Advanced: the weights, on Base.
	e.advanced(true)
	e.wait(`!!document.querySelector("[id='field-mortality.toward.weights'] .num[data-source=base]")`)
	e.advanced(false)
	e.wait(`!document.querySelector("[id='field-mortality.toward.weights']")`)
	// The sensitivity's page names the change on Mortality.
	e.open("/sensitivity/pe")
	p := e.readSensPage()
	if len(p.Changes) != 2 || !strings.Contains(p.Changes[0][1], "Mortality") || !strings.Contains(p.Changes[0][3], "/mortality?field=mortality.toward.") {
		t.Errorf("the sensitivity's changes: %v", p.Changes)
	}
	// Reset to Base takes both out.
	e.open(sensRoute("pe", "term", "mortality"))
	e.wait(`!!document.querySelector("` + cred + ` .num") && !!document.getElementById("reset-base")`)
	e.clickSel("#reset-base")
	e.wait(`document.querySelector("` + cred + ` .num").dataset.source === "base"`)
	var src string
	e.js(`(document.querySelector("`+table+` .num") || {}).dataset?.source || ""`, &src)
	if src != "base" {
		t.Errorf("after Reset to Base: the industry table's source %q", src)
	}
	e.js(saveClick, &saved)
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Errorf("after Reset to Base:\n%s", after)
	}

	// The product's own Mortality shows none of the rows.
	e.open("/product/term/mortality")
	e.wait(`!!document.querySelector("[id='field-mortality.table']")`)
	var own struct {
		Rows int
		Text string
	}
	e.js(`({ Rows: document.querySelectorAll("[id^='field-mortality.toward']").length, Text: document.getElementById("main").textContent })`, &own)
	if own.Rows != 0 || strings.Contains(own.Text, "Graded toward") || strings.Contains(own.Text, "Industry table") {
		t.Errorf("the product's own Mortality draws the grading: %d rows", own.Rows)
	}
	e.noErrors("UP1b sensitivity mortality grading")
}
