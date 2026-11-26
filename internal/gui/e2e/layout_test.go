//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// shotSections writes a screenshot of each section of the open page to
// E2E_SHOTS/<dir>/<nn>_<section>.png, when E2E_SHOTS names a folder.
func (e *env) shotSections(dir string) {
	e.t.Helper()
	root := os.Getenv("E2E_SHOTS")
	if root == "" {
		return
	}
	var ids []string
	e.js(`(() => { document.querySelectorAll(".toast").forEach(t => t.remove()); return [...document.querySelectorAll("section.card")].map(s => s.id); })()`, &ids)
	os.MkdirAll(filepath.Join(root, dir), 0o755)
	for i, id := range ids {
		var buf []byte
		if err := chromedp.Run(e.ctx, chromedp.Screenshot("#"+id, &buf, chromedp.ByID)); err != nil {
			e.t.Errorf("%s %s: %v", dir, id, err)
			continue
		}
		os.WriteFile(filepath.Join(root, dir, fmt.Sprintf("%02d_%s.png", i, strings.TrimPrefix(id, "section-"))), buf, 0o644)
	}
}

// Every product type, from New product → blank: the page opens without page
// errors, and (with E2E_SHOTS) each section is captured.
func TestEveryProductBlank(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	var types []string
	e.open("/liabilities/products")
	e.js(`fetch("/api/schema", {headers: {"X-Token": new URLSearchParams(location.search).get("t")}}).then(r => r.json()).then(s => s.product_types.map(p => p.id))`, &types)
	if len(types) < 10 {
		t.Fatalf("product types: %v", types)
	}
	for _, typ := range types {
		e.newProduct(typ, "p_"+typ)
		e.shotSections(typ)
		// Everything on: every switch, every tick box.
		e.js(`(async () => {
			const wait = () => new Promise(r => setTimeout(r, 40));
			for (let i = 0; i < 40; i++) {
				const off = [...document.querySelectorAll(".feature:not(.on) .switch input, .picks input[type=checkbox]:not(:checked), .shape .switch input:not(:checked)")][0];
				if (!off) break;
				off.click(); await wait();
				const ok = [...document.querySelectorAll("dialog .dfoot button")].find(b => b.textContent === "Turn off"); if (ok) { ok.click(); await wait(); }
			}
			return true; })()`, nil)
		e.shotSections(typ + "_all")
		if typ == "fda" && os.Getenv("E2E_SHOTS") != "" {
			// A narrow window: nothing drifts under the wrong label.
			chromedp.Run(e.ctx, chromedp.EmulateViewport(1024, 900))
			e.shotSections("fda_all_1024")
			chromedp.Run(e.ctx, chromedp.EmulateViewport(1280, 900))
		}
		// Leave without keeping it: the leave question's Discard.
		e.js(`(async () => {
			document.querySelector(".menubar .menu.full [data-item='liabilities/products']").click();
			for (let i = 0; i < 20; i++) {
				await new Promise(r => setTimeout(r, 50));
				const d = [...document.querySelectorAll("dialog .dfoot button")].find(b => b.textContent === "Discard");
				if (d) { d.click(); break; }
				if (location.hash === "#/liabilities/products") break;
			}
			return true; })()`, nil)
		e.noErrors(typ)
	}
}

// fieldOrder is the keys of a group's (or section's) fields and features
// whose key starts with one of prefixes, in the page's order.
func (e *env) fieldOrder(section string, prefixes ...string) []string {
	e.t.Helper()
	var keys []string
	e.js(fmt.Sprintf(`[...document.querySelectorAll("#section-%s [data-key], #section-%s .feature")].map(x => x.dataset.key || x.id)`, section, section), &keys)
	var out []string
	for _, k := range keys {
		for _, p := range prefixes {
			if strings.HasPrefix(k, p) {
				out = append(out, k)
				break
			}
		}
	}
	return out
}

// Every input is on the page, nothing folded away: a SPIA and an FDA
// (each its own layout, the shared Mortality section) show the mortality
// table, scale, addition, improvement and deaths within the year (moved
// from Modeling); the FDA then its surrender rates, scale,
// addition, shock and dynamic lapse. No page has More options.
func TestDecrementOrderNoMoreOptions(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("spia", "t1")
	want := []string{"mortality.table", "mortality.scalar", "mortality.additive", "mortality.improvement", "mortality.monthly_conversion", "mortality.rated_age_grade_off.start_age", "mortality.rated_age_grade_off.end_age"}
	e.toSection("mortality")
	if got := e.fieldOrder("Mortality", "mortality."); !slices.Equal(got, want) {
		t.Errorf("SPIA Mortality shows %v, want %v", got, want)
	}
	want = []string{"basis_name", "discount_rate", "lapse_at_horizon"}
	e.toSection("modeling")
	if got := e.fieldOrder("Modeling", ""); !slices.Equal(got, want) {
		t.Errorf("SPIA Modeling choices shows %v, want %v", got, want)
	}
	var more int
	e.js(`[...document.querySelectorAll("#main button, #main a")].filter(b => /More options|Fewer options/.test(b.textContent)).length`, &more)
	if more != 0 {
		t.Errorf("a SPIA page has %d More options links", more)
	}
	e.newProduct("fda", "f1")
	want = []string{"mortality.table", "mortality.scalar", "mortality.additive", "mortality.improvement", "mortality.monthly_conversion"}
	e.toSection("mortality")
	if got := e.fieldOrder("Mortality", "mortality."); !slices.Equal(got, want) {
		t.Errorf("FDA Mortality shows %v, want %v", got, want)
	}
	// UI01_4a: dynamic lapse is a sub-page; the monthly conversion moved
	// here from Modeling.
	want = []string{"lapse.rates_by_policy_year", "lapse.scalar", "lapse.additive", "feature-skew", "lapse.monthly_conversion"}
	e.toSection("lapse")
	if got := e.fieldOrder("Surrenders", "lapse.", "feature-skew", "feature-dynamic"); !slices.Equal(got, want) {
		t.Errorf("FDA Surrenders shows %v, want %v", got, want)
	}
	want = []string{"basis_name", "discount_rate", "lapse_at_horizon"}
	e.toSection("modeling")
	if got := e.fieldOrder("Modeling", ""); !slices.Equal(got, want) {
		t.Errorf("FDA Modeling choices shows %v, want %v", got, want)
	}
	e.js(`[...document.querySelectorAll("#main button, #main a")].filter(b => /More options|Fewer options/.test(b.textContent)).length`, &more)
	if more != 0 {
		t.Errorf("an FDA page has %d More options links", more)
	}
	e.noErrors("decrement order")
}

// lineDiff lists the lines one text has that the other has not (+) and the
// other way round (-).
func lineDiff(a, b []byte) []string {
	as, bs := strings.Split(string(a), "\n"), strings.Split(string(b), "\n")
	var out []string
	for _, l := range bs {
		if !slices.Contains(as, l) {
			out = append(out, "+"+l)
		}
	}
	for _, l := range as {
		if !slices.Contains(bs, l) {
			out = append(out, "-"+l)
		}
	}
	return out
}
