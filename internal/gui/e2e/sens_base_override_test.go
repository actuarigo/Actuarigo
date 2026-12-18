//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// linesOnly is e2eProjection with only the named lines.
func linesOnly(names ...string) string {
	var out []string
	for _, l := range strings.Split(e2eProjection, "\n") {
		keep := !strings.HasPrefix(l, "  - {name: ")
		for _, n := range names {
			keep = keep || strings.HasPrefix(l, "  - {name: "+n+",")
		}
		if keep {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// The 2026-12-10 walk's finding 148: on an Every product sensitivity's COI
// and charges, Base on a saved Value (IUL COI scalar, Flat extra, Table
// rating; ISWL Charge on the fund), each reached through the page's search.
// Base asks "Back to the base?". A question left unanswered when the page
// is opened again goes with the page it was asked on: answered on the new
// page it would change nothing there (the source stayed Value, nothing to
// save, the override kept). Asked again and answered, Use the base leaves a
// change to save, and the save takes the sensitivity's setting out of its
// file: reopened, the field is on Base, showing the base's value. The base's
// files are never written. Once with bases that set each value (as the
// walk's did), once with bases that leave them to the program's default.
func TestSensEveryBaseDropsOverride(t *testing.T) {
	for _, explicit := range []bool{true, false} {
		name := "base sets them"
		if !explicit {
			name = "base leaves them blank"
		}
		t.Run(name, func(t *testing.T) { sensEveryBaseDrops(t, explicit) })
	}
}

func sensEveryBaseDrops(t *testing.T, explicit bool) {
	e := newEnvWith(t, linesOnly("iul", "iswl"))
	iul := filepath.Join(e.td, "liability_assumptions_iul.yaml")
	raw, _ := os.ReadFile(iul)
	from := "    scalar:\n      - {uw_class: preferred, value: 0.85}\n      - {sex: female, value: 0.90}\n      - {value: 1.00}\n"
	if !strings.Contains(string(raw), from) {
		t.Fatal("the IUL fixture's COI scalar moved")
	}
	iswl := filepath.Join(e.td, "liability_assumptions_iswl.yaml")
	raw2, _ := os.ReadFile(iswl)
	if !strings.Contains(string(raw2), "  pct_of_fund_annual: 0.001\n") {
		t.Fatal("the ISWL fixture's charge on the fund moved")
	}
	to, fund := "", ""
	bases := []string{"1", "blank — runs as 0", "blank — runs as 1", "blank — runs as 0"}
	if explicit {
		to, fund = "    scalar: 1.21\n    flat_extra: 0.22\n    rating: 1.15\n", "  pct_of_fund_annual: 0.0038\n"
		bases = []string{"1.21", "0.22", "1.15", "0.38%"}
	}
	os.WriteFile(iul, []byte(strings.Replace(string(raw), from, to, 1)), 0o644)
	os.WriteFile(iswl, []byte(strings.Replace(string(raw2), "  pct_of_fund_annual: 0.001\n", fund, 1)), 0o644)
	iulBefore, _ := os.ReadFile(iul)
	iswlBefore, _ := os.ReadFile(iswl)

	dir := filepath.Join(e.td, "sens")
	os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "all_s148.yaml")
	os.WriteFile(p, []byte("format_version: 2\n"), 0o644)
	e.addSens("s148", "", p)

	for i, c := range []struct{ key, search, typed, leaf string }{
		{"indexed_universal_life.coi.scalar", "COI scalar", "1.09", "scalar:"},
		{"indexed_universal_life.coi.flat_extra", "Flat extra", "0.53", "flat_extra:"},
		{"indexed_universal_life.coi.rating", "Table rating", "1.26", "rating:"},
		{"interest_sensitive_whole_life.pct_of_fund_annual", "Charge on the fund", "0.0061", "pct_of_fund_annual:"},
	} {
		f := "[id='field-" + c.key + "']"
		route := sensRoute("s148", "", "charges") + "?q=" + strings.ReplaceAll(c.search, " ", "%20")
		reopen := func() {
			e.open("/sensitivities/all")
			e.open(route)
		}
		// A positive Value, saved.
		reopen()
		e.wait(`!!document.querySelector("` + f + ` .num[data-source=base]")`)
		e.sensPick(f, "value")
		e.wait(`!!document.querySelector("` + f + ` .num input")`)
		e.typeIn(f+" .num input", c.typed)
		var saved bool
		if e.js(saveClick, &saved); !saved {
			t.Fatalf("%s: the Value not saved", c.search)
		}
		if got := sensKeys(t, p); !strings.Contains(got, c.leaf) || !strings.Contains(got, c.typed) {
			t.Fatalf("%s: the file after Value: %s", c.search, got)
		}
		// Reopened, Base asks; left unanswered, the page opened again: the
		// question went with the page that asked it.
		reopen()
		e.wait(`!!document.querySelector("` + f + ` .num[data-source=value] input")`)
		e.sensPick(f, "base")
		e.wait(`!!document.querySelector("dialog[open]")`)
		reopen()
		e.wait(`!!document.querySelector("` + f + ` .num[data-source=value] input")`)
		var left int
		if e.js(`document.querySelectorAll("dialog[open]").length`, &left); left != 0 {
			t.Errorf("%s: the page opened again still shows %d question(s) from the page left", c.search, left)
			e.click("dialog", "Use the base") // what a person answers: on main it changes nothing
			e.js(`new Promise((r) => setTimeout(() => r(true), 300))`, nil)
			var still bool
			if e.js(`!!document.querySelector("`+f+` .num[data-source=value]")`, &still); still {
				t.Errorf("%s: Use the base on it left the source on Value", c.search)
			}
		}
		// Base, asked and answered: a change to save.
		if e.act(`!!document.querySelector("` + f + ` .num[data-source=value]")`) {
			e.sensPick(f, "base")
			e.wait(`!!document.querySelector("dialog[open]")`)
			var ask string
			e.js(`[...document.querySelectorAll("dialog[open]")].pop().textContent`, &ask)
			if !strings.Contains(ask, "Back to the base?") {
				t.Errorf("%s: Base asked %q", c.search, ask)
			}
			e.js(`(() => { const b = [...[...document.querySelectorAll("dialog[open]")].pop().querySelectorAll("button")].find((x) => x.textContent === "Use the base"); b.click(); return true; })()`, nil)
		}
		e.wait(`!document.querySelector("dialog[open]") || !!document.querySelector("` + f + ` .num[data-source=base]")`)
		var st struct {
			Base, Dirty bool
		}
		e.js(`({ base: !!document.querySelector("`+f+` .num[data-source=base]"), dirty: !document.getElementById("unsaved").classList.contains("hidden") })`, &st)
		if !st.Base || !st.Dirty {
			t.Fatalf("%s: after Use the base the field on Base %v, a change to save %v; the file: %s", c.search, st.Base, st.Dirty, sensKeys(t, p))
		}
		e.js(`(() => { for (const d of document.querySelectorAll("dialog[open]")) d.querySelector(".x")?.click(); return true; })()`, nil)
		if e.js(saveClick, &saved); !saved {
			t.Fatalf("%s: Base not saved", c.search)
		}
		if got := sensKeys(t, p); strings.Contains(got, c.leaf) || strings.Contains(got, c.typed) {
			t.Errorf("%s: the override stayed in the file: %s", c.search, got)
		}
		// Reopened: on Base, the base's value.
		reopen()
		e.wait(`!!document.querySelector("` + f + ` .num[data-source=base]")`)
		var shown string
		e.js(`document.querySelector("`+f+` .sbase").textContent`, &shown)
		if shown != bases[i] {
			t.Errorf("%s: reopened on Base showing %q, want the base's %q", c.search, shown, bases[i])
		}
	}
	if after, _ := os.ReadFile(iul); string(after) != string(iulBefore) {
		t.Error("the IUL base's assumptions file changed")
	}
	if after, _ := os.ReadFile(iswl); string(after) != string(iswlBefore) {
		t.Error("the ISWL base's assumptions file changed")
	}
	e.noErrors("Base on an every-product sensitivity's charges")
}
