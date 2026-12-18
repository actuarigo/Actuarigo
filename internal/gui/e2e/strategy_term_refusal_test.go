//go:build e2e

package e2e

import (
	"os"
	"strings"
	"testing"
)

// termRefusalStrategy is the starter's A-rated reinvestment strategy
// (examples/starter/model/config/strategies/a_rated_bonds.yaml).
const termRefusalStrategy = `format_version: 3
kind: invest_new_money
weights: {short: 0.3, middle: 0.4, long: 0.3}
shortfall: sell_pro_rata
min_trade: 0.000001
templates:
  - {name: short, term_years: 3, frequency: 2, rating: A}
  - {name: middle, term_years: 7, frequency: 2, rating: A}
  - {name: long, term_years: 15, frequency: 2, rating: A}
spreads: {table: ../assets/spreads.csv}
cash: {rate: 0.02, minimum_pct: 0.01}
`

// ACT-56 (second page walk, finding 8): a bond's term that is not a whole
// number of coupon periods is refused, as it should be, but the refusal is
// said once, at the bond's Term, in the page's words: no red, no banner and
// no engine key names. The file is left as it was; a whole term saves.
func TestStrategyTermRefusalIsQuiet(t *testing.T) {
	e, path := strategyModel(t, "a_rated_bonds_walk", termRefusalStrategy)
	e.open("/strategy/a_rated_bonds_walk")
	e.wait(`!!document.querySelector('input[aria-label="Term of short"]')`)
	e.typeIn(`input[aria-label="Term of short"]`, "3.3")
	var saved bool
	e.js(saveClick, &saved)
	if saved {
		t.Fatal("a term of 3.3 years at two coupons a year was saved")
	}
	const words = "Term must be a whole number of coupon periods"
	var got struct {
		AtTerm, Times int
		Banners, Main string
	}
	e.js(`(() => {
  const main = document.getElementById("main").textContent;
  const row = document.querySelector('tr[data-row="short"]');
  const term = row && document.querySelector('input[aria-label="Term of short"]').closest("td");
  const banners = [...document.querySelectorAll(".banner, #banners *")].filter((b) => b.offsetParent !== null).map((b) => b.textContent).join(" | ");
  return { AtTerm: term && term.textContent.includes(`+jsString(words)+`) ? 1 : 0, Times: main.split(`+jsString(words)+`).length - 1, Banners: banners, Main: main };
})()`, &got)
	if got.AtTerm != 1 || got.Times != 1 {
		t.Errorf("the refusal at the Term of short: %d, said %d times on the page; want once, at the Term", got.AtTerm, got.Times)
	}
	if strings.TrimSpace(got.Banners) != "" {
		t.Errorf("a banner: %q", got.Banners)
	}
	var red bool
	e.js(`(() => { const el = [...document.querySelectorAll('tr[data-row="short"] *')].find((x) => x.children.length === 0 && x.textContent.includes(`+jsString(words)+`)); if (!el) return false;
  const c = getComputedStyle(el).color; const probe = document.createElement("span"); probe.style.color = "var(--err)"; document.body.append(probe); const err = getComputedStyle(probe).color; probe.remove(); return c === err; })()`, &red)
	if red {
		t.Error("the refusal is shown in red")
	}
	for _, key := range []string{"term_years", "weights.short", "template short", "a_rated_bonds_walk.yaml", "not a whole number of months"} {
		if strings.Contains(got.Main+got.Banners, key) {
			t.Errorf("the page says %q", key)
		}
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != termRefusalStrategy {
		t.Errorf("the file changed: %s (%v)", raw, err)
	}
	// A whole term saves, and the line goes.
	e.typeIn(`input[aria-label="Term of short"]`, "4")
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("a whole term did not save")
	}
	var left bool
	e.js(`document.getElementById("main").textContent.includes(`+jsString(words)+`)`, &left)
	if left {
		t.Error("the refusal stays after a whole term saved")
	}
	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "term_years: 4") {
		t.Errorf("term 4 not saved:\n%s", raw)
	}
	e.noErrors("strategy term refusal")
}
