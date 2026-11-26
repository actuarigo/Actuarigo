//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// VP3c: the Reporting menu, its Setup and Periods pages and Home's
// Reporting section are gone (D1); a model's valuations are on Home and on
// their own pages. With VP_SHOTS set, the top bar with and without a
// valuation and Home are captured at 1400×1100.

// barIDs are the bar's menus, as drawn.
func (e *env) barIDs() []string {
	var ids []string
	for _, m := range e.barMenus() {
		ids = append(ids, m[0])
	}
	return ids
}

// barShot is vpShot cropped to the top bar (at 1400×1100).
func (e *env) barShot(name string) {
	dir := os.Getenv("VP_SHOTS")
	if dir == "" {
		return
	}
	e.js(`(() => { document.activeElement && document.activeElement.blur(); document.querySelectorAll(".toasts, .toast").forEach((t) => t.remove()); return true; })()`, nil)
	var buf []byte
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1400, 1100), chromedp.Sleep(150_000_000), chromedp.Screenshot("header.topbar", &buf, chromedp.ByQuery)); err == nil {
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, name+".png"), buf, 0o644)
	}
}

// The top bar is the same with and without a valuation: no Reporting
// menu, no link to an old route, no "Reporting" on it.
func TestTopBarWithoutReporting(t *testing.T) {
	want := []string{"liabilities", "assets", "structure", "economics", "sensitivities", "outputs"}
	starter, _ := newStarterEnv(t, "preneed")
	ebs := newReportingFixtureEnv(t, "ebs")
	for _, c := range []struct {
		e     *env
		where string
		shot  string
	}{{starter, "the starter (no valuation)", "topbar_no_valuation"}, {ebs, "the EBS fixture (a valuation)", "topbar_valuation"}} {
		e := c.e
		e.open("/home")
		e.wait(`location.hash === "#/home" && !!document.querySelector(".menubar [data-menu='liabilities']")`)
		if got := e.barIDs(); !slices.Equal(got, want) {
			t.Errorf("%s: the bar %v, want %v", c.where, got, want)
		}
		var bar struct {
			Text  string
			Links int
		}
		e.js(`(() => { const b = document.querySelector(".menubar"); return {Text: b.textContent, Links: document.querySelectorAll('[data-menu="reporting"], a[href^="#/reporting"], a[href^="#/period/"]').length}; })()`, &bar)
		if strings.Contains(strings.ToLower(bar.Text), "reporting") || bar.Links != 0 {
			t.Errorf("%s: the bar says Reporting or links to an old route: %+v", c.where, bar)
		}
		e.barShot(c.shot)
		e.noErrors(c.where)
	}
	// Home with a valuation: its Valuations section, no Reporting section.
	ebs.wait(`!!document.querySelector('[data-valuation="ebs"]')`)
	ebs.vpShot("home_valuation")
	starter.vpShot("home_no_valuation")
}

// Every old route of the Reporting menu and the period page goes to Home,
// with or without a valuation, with no "not in this release" banner; the
// Structure redirect (Reporting › Structure) still goes to Mapping.
func TestOldReportingRoutesGoHome(t *testing.T) {
	ebs := newReportingFixtureEnv(t, "ebs")
	plain := newEnv(t)
	for _, e := range []*env{ebs, plain} {
		for _, route := range []string{"/reporting", "/reporting/setup", "/reporting/setup?setting=sigma", "/reporting/periods", "/period/2026-01-31", "/period/2026-01-31/results", "/period/2026-01-31/close"} {
			e.open(route)
			e.wait(`location.hash.startsWith("#/home") && !!document.getElementById("home-summary")`)
			var banner string
			e.js(`[...document.querySelectorAll("#banners .banner")].map((b) => b.textContent).join("|")`, &banner)
			if strings.Contains(banner, "not in this release") {
				t.Errorf("%s: %s", route, banner)
			}
		}
		e.open("/reporting/structure")
		e.wait(`location.hash === "#/structure/mapping"`)
		e.noErrors("the old routes")
	}
}

// reportingWord is the word no page may show (D28, VP3c).
var reportingWord = regexp.MustCompile(`(?i)\breporting\b`)

// filePath is a path written on a page (a folder or file the user named).
var filePath = regexp.MustCompile(`\S*/\S*`)

// reportingWordSweep opens Home, every item on the bar, the projection
// page, each valuation's sections and subpages and each product's
// sections, and returns each page's text that says "reporting".
func (e *env) reportingWordSweep(where string) (found []string, pages int) {
	e.t.Helper()
	seen := map[string]bool{}
	var queue []string
	add := func(routes ...string) {
		for _, r := range routes {
			r = strings.TrimPrefix(r, "#")
			if i := strings.IndexAny(r, "?"); i >= 0 {
				r = r[:i]
			}
			if r != "" && !seen[r] {
				seen[r] = true
				queue = append(queue, r)
			}
		}
	}
	add("/home", "/projection")
	e.open("/home")
	e.wait(`!!document.querySelector(".menubar [data-menu='liabilities'] [role=menuitem]")`)
	for _, m := range e.barMenus() {
		for _, it := range m[1:] {
			add("/" + it)
		}
	}
	links := func(prefix string) []string {
		var out []string
		e.js(`[...document.querySelectorAll('#main a[href^="`+prefix+`"]')].map((a) => a.getAttribute("href"))`, &out)
		return out
	}
	for len(queue) > 0 {
		route := queue[0]
		queue = queue[1:]
		e.open(route)
		e.quietPage()
		pages++
		var text string
		e.js(`document.body.innerText`, &text)
		for _, line := range strings.Split(text, "\n") {
			// A file's path is the user's folder, never the GUI's word
			// (the fixtures live under testdata/reporting/).
			// The unvetted sentence is prescribed wording (PB D6): its
			// "valuation reporting" is not D28's "reporting".
			if reportingWord.MatchString(filePath.ReplaceAllString(strings.ReplaceAll(line, yamlx.UnvettedNote, ""), "")) {
				found = append(found, where+" "+route+": "+strings.TrimSpace(line))
			}
		}
		switch {
		case route == "/home":
			add(links("#/valuation/")...)
		case route == "/liabilities/products":
			add(links("#/product/")...)
		case strings.HasPrefix(route, "/valuation/"):
			name := strings.Split(route, "/")[2]
			add(links("#/valuation/" + name + "/")...)
		case strings.HasPrefix(route, "/product/"):
			name := strings.Split(route, "/")[2]
			add(links("#/product/" + name + "/")...)
		}
	}
	return found, pages
}

// Nothing in the GUI is called Reporting: on the starter, the EBS fixture
// and the two-valuation fixture (testdata/reporting/ebs_two), no page the
// sweep opens says the word.
func TestNoPageSaysReporting(t *testing.T) {
	starter, _ := newStarterEnv(t, "preneed")
	for _, c := range []struct {
		e     *env
		where string
	}{{starter, "starter"}, {newReportingFixtureEnv(t, "ebs"), "EBS fixture"}, {newTwoValuationsEnv(t), "ebs_two"}} {
		found, pages := c.e.reportingWordSweep(c.where)
		t.Logf("%s: %d pages", c.where, pages)
		if pages < 10 {
			t.Errorf("%s: only %d pages swept", c.where, pages)
		}
		for _, f := range found {
			t.Error(f)
		}
	}
}
