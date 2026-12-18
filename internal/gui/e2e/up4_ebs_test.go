//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// up4EBSPages is where TestUSStatSweepEBSUnchanged's expectation is kept:
// the EBS fixture's Home and valuation pages as main at aeda6ba (before
// the UP series) drew them, recorded with UP4_RECORD=1 on that commit;
// recorded again for PF3, whose Solve tolerance row is Assets' one change,
// and for CL1b, whose rail gains the Analysis of change (no other change).
const up4EBSPages = "testdata/up4_ebs_pages.json"

// up4Page is one page as drawn: its title, the rail, and its words (the
// page's visible text, whitespace collapsed).
type up4Page struct {
	Title string   `json:"title"`
	Rail  []string `json:"rail"`
	Text  string   `json:"text"`
}

// TestUSStatSweepEBSUnchanged is UP4 §3.3 in a browser: a model with no
// US statutory valuation (the EBS fixture) draws Home's valuations, every
// section of its valuation and every subpage those sections lead to, word
// for word, as main drew them before the UP series (the pixel comparison
// of the VP screenshots is recorded in pending note UP4).
func TestUSStatSweepEBSUnchanged(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	got := map[string]up4Page{}
	read := func(key string) {
		var p up4Page
		e.js(`(() => ({Title: document.getElementById("page-title")?.textContent || "",
			Rail: [...document.querySelectorAll("#rail nav.list a")].map((a) => a.textContent.trim()),
			Text: (document.getElementById("valuation-page") || document.getElementById("home-valuations") || {innerText: ""}).innerText.replace(/\s+/g, " ").trim()}))()`, &p)
		got[key] = p
	}
	e.open("/home")
	e.wait(`!!document.querySelector('[data-valuation="ebs"]')`)
	read("home")
	e.groupsShot("ebs_home")
	sections := []string{"results", "covered", "methodology", "liabilities", "assets", "reinvestment", "scenarios", "capital"}
	for _, s := range sections {
		e.open("/valuation/ebs/" + s)
		e.wait(`location.hash === "#/valuation/ebs/` + s + `" && !!document.querySelector("#valuation-page > .note")`)
		read(s)
		e.groupsShot("ebs_" + s)
		var subs []string
		e.js(`[...document.querySelectorAll("#valuation-page [data-sub]")].map((a) => a.dataset.sub).filter((x) => !x.includes(":"))`, &subs)
		for _, sub := range subs {
			e.open("/valuation/ebs/" + s + "/" + sub)
			e.wait(`location.hash === "#/valuation/ebs/` + s + `/` + sub + `" && !!document.querySelector("#valuation-page > .note")`)
			read(s + "/" + sub)
			e.groupsShot("ebs_" + s + "_" + sub)
		}
	}
	e.open("/valuation/ebs/methodology")
	e.clickSel("#new-close")
	e.wait(`!!document.querySelector("dialog[open] [data-close-sentence]")`)
	e.groupsShot("ebs_new_close")
	e.click("dialog", "Cancel")
	if os.Getenv("UP4_RECORD") != "" {
		raw, _ := json.MarshalIndent(got, "", "  ")
		os.MkdirAll(filepath.Dir(up4EBSPages), 0o755)
		if err := os.WriteFile(up4EBSPages, append(raw, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("recorded %d pages", len(got))
		return
	}
	raw, err := os.ReadFile(up4EBSPages)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]up4Page{}
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	for k, w := range want {
		g, ok := got[k]
		if !ok {
			t.Errorf("%s: no longer drawn", k)
			continue
		}
		if g.Title != w.Title || strings.Join(g.Rail, "|") != strings.Join(w.Rail, "|") || g.Text != w.Text {
			t.Errorf("%s: changed:\n  now  %+v\n  was  %+v", k, g, w)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("%s: a page not drawn before", k)
		}
	}
	e.noErrors("the EBS fixture's pages")
}
