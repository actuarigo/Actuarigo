//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// ACT-381: a guaranteed minimum typed with no rate given is saved alone
// ({floor: 0.02}) and drawn again as typed. On a product, and on a
// sensitivity over it, the rate is on Default: 0, never below 2%. On an
// every-product sensitivity (ACT-464) the rate is each product's own: the
// page says so, nothing on it reads Default, and the run is the product's own
// rate with that minimum. A rate of 0 is typed, and written.
func TestFloorTypedWithNoRate(t *testing.T) {
	e := newParEnv(t)
	const base, own2 = "liability_assumptions_wl_par.yaml", "  accumulation_rate: 0.035\n"
	e.addSens("act381", "wl", e.sensFile("act381", base))
	e.addSens("act381all", "", e.sensFile("act381all", ""))
	acc := `[data-rate="dividends.accumulation_rate"]`
	const alone = "accumulation_rate: {floor: 0.02}"
	// rate is the rate's row as shown: its tab, the box's words, its tooltip,
	// and the source marked.
	rate := func() (shown string) {
		t.Helper()
		e.wait(`!!document.querySelector('` + acc + ` [data-rate-part=rate] .num input')`)
		e.js(`(() => { const r = document.querySelector('`+acc+`'), n = r.querySelector("[data-rate-part=rate] .num"), i = n.querySelector("input"), on = r.querySelector("[data-rate-part=source] input:checked");
			return [n.querySelector(".src").textContent.replace("▾", "").trim(), i.value || i.placeholder, i.title, on ? on.labels[0].textContent : "none marked"].join(" | "); })()`, &shown)
		return shown
	}
	every := sensRoute("act381all", "", "dividends/option")
	for _, c := range []struct{ name, route, file, shown string }{
		{"sensitivity", sensRoute("act381", "wl", "dividends/option"), "sens/act381.yaml", "Default | 0 | Default: 0. Type to give a value. | A fixed rate"},
		{"every product", every, "sens/act381all.yaml", "Base | each product's own | Each product's own. Type a value to set it on every product; for none, type 0. | none marked"},
		{"product", "/product/wl/dividends/option", base, "Default | 0 | Default: 0. Type to give a value. | A fixed rate"},
	} {
		start := e.readFile(c.file)
		e.coldOpen(c.route)
		if c.route == every { // one row on Base until it gives a value of its own
			e.sensPick(`[id="field-dividends.accumulation_rate"]`, "value")
		} else {
			e.sensPick(acc+` [data-rate-part=rate] .num`, "default")
		}
		e.wait(`!!document.querySelector('` + acc + ` [data-rate-part=rate] .num[data-source=default]')`)
		if got := rate(); got != c.shown {
			t.Errorf("%s: the rate shows %q, want %q", c.name, got, c.shown)
		}
		// The minimum, not typed either, takes a value typed.
		e.sensPick(acc+` [data-rate-part=floor] .num`, "value")
		e.wait(`!!document.querySelector('` + acc + ` [data-rate-part=floor] .num input')`)
		e.typeIn(acc+` [data-rate-part=floor] .num input`, "0.02")
		e.saveSens(c.name)
		if raw := e.readFile(c.file); !strings.Contains(raw, alone) {
			t.Errorf("%s: the file:\n%s", c.name, raw)
			continue
		}
		if c.route != every { // a file that loads by itself
			b, err := loadBasis(filepath.Join(e.td, c.file))
			if err != nil {
				t.Fatal(err)
			}
			if r := b.Dividends.AccumulationRate.Values()[0]; r.Source.Rate != 0 || r.Floor == nil || *r.Floor != 0.02 {
				t.Errorf("%s loaded %+v", c.name, r)
			}
		}
		e.coldOpen(c.route)
		e.wait(`document.querySelector('` + acc + ` [data-rate-part=floor] .num input')?.value === "0.02"`)
		if got := rate(); got != c.shown {
			t.Errorf("%s reopened: the rate shows %q, want %q", c.name, got, c.shown)
		}
		if c.route == every {
			var menu string
			e.clickSel(acc + ` [data-rate-part=rate] .num .src`)
			e.wait(`!!document.querySelector(".kmenu")`)
			e.js(`document.querySelector(".kmenu").textContent`, &menu)
			if strings.Contains(menu, "Default") || !strings.Contains(menu, "Each product's own") {
				t.Errorf("the rate's menu reads %q", menu)
			}
			e.clickSel(".kmenu button[data-value=default]")
			e.saveSens("each product's own picked")
			if raw := e.readFile(c.file); !strings.Contains(raw, alone) {
				t.Errorf("each product's own picked wrote\n%s", raw)
			}
			// The run: a product's own 5% with the minimum, as with the
			// minimum in its own file; not a rate of 0 with it.
			path, all := filepath.Join(e.td, base), filepath.Join(e.td, c.file)
			text := e.readFile(base)
			run := func(rate string) (own, over map[string][]byte) {
				t.Helper()
				if !strings.Contains(text, own2) {
					t.Fatal("the product's accumulation rate moved")
				}
				writeTo(t, path, strings.Replace(text, own2, "  accumulation_rate: "+rate+"\n", 1))
				own, over, err := act171Run(e, "wl", all)
				if err != nil {
					t.Fatal(err)
				}
				return own, over
			}
			_, over := run("0.05")
			floored, _ := run("{rate: 0.05, floor: 0.02}")
			zero, _ := run("{rate: 0, floor: 0.02}")
			if moved := act171Moved(t, floored, over); len(moved) > 0 {
				t.Errorf("the run is not the product's own rate with the minimum: %v", moved)
			}
			if len(act171Moved(t, zero, over)) == 0 {
				t.Error("the run is that of a rate of 0")
			}
			// A rate of 0 typed is written, and runs.
			e.typeIn(acc+` [data-rate-part=rate] .num input`, "0")
			e.saveSens("a rate of 0")
			if raw := e.readFile(c.file); !strings.Contains(raw, "rate: 0,") {
				t.Errorf("a rate of 0 saved as\n%s", raw)
			}
			if _, over := run("0.05"); len(act171Moved(t, zero, over)) > 0 {
				t.Error("a rate of 0 typed does not run")
			}
			writeTo(t, path, text)
		}
		writeTo(t, filepath.Join(e.td, c.file), start)
	}
	e.noErrors("a floor alone")
}

// A dynamic lapse whose file gives no market rate offers no scale or spread
// (the loader takes neither without a tenor) until a tenor is chosen.
func TestDynamicLapseScaleNeedsTenor(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_fda.yaml")
	raw := e.readFile("liability_assumptions_fda.yaml")
	with := strings.Replace(raw, "\nlapse:\n", "\nlapse:\n  dynamic: {sensitivity: 10, floor: 0.5, cap: 3}\n", 1)
	if with == raw {
		t.Fatal("the fixture's lapse block moved")
	}
	writeTo(t, p, with)
	e.coldOpen("/product/fda/lapse/dynamic")
	e.wait(`!!document.querySelector("[data-dynamic-lapse] [data-dyn=sensitivity]")`)
	if e.has("[data-dynamic-lapse] [data-dyn=scalar]") || e.has("[data-dynamic-lapse] [data-dyn=spread]") {
		t.Error("a scale or a spread is offered with no tenor")
	}
	e.clickSel("[data-dynamic-lapse] [data-dyn=tenor]")
	e.wait(`!!document.querySelector(".kmenu button[data-value='5y']")`)
	e.clickSel(".kmenu button[data-value='5y']")
	e.wait(`!!document.querySelector("[data-dynamic-lapse] [data-dyn=spread] input")`)
	e.typeIn("[data-dynamic-lapse] [data-dyn=spread] input", "0.01")
	var saved bool
	e.js(saveClick, &saved)
	if got := e.readFile("liability_assumptions_fda.yaml"); !saved || !strings.Contains(got, "market_rate: {tenor: 5y, spread: 0.01}") {
		t.Errorf("saved %v, the file:\n%s", saved, got)
	}
	// A spread the file gives with no tenor stays drawn, so it can be cleared.
	writeTo(t, p, strings.Replace(with, "dynamic: {", "dynamic: {market_rate: {spread: 0.01}, ", 1))
	e.coldOpen("/product/fda/lapse/dynamic")
	e.wait(`document.querySelector("[data-dynamic-lapse] [data-dyn=spread] input")?.value === "0.01"`)
	if e.has("[data-dynamic-lapse] [data-dyn=scalar]") {
		t.Error("a scale the file does not give is offered with no tenor")
	}
	e.typeIn("[data-dynamic-lapse] [data-dyn=spread] input", "")
	e.js(saveClick, &saved)
	if got := e.readFile("liability_assumptions_fda.yaml"); !saved || strings.Contains(got, "market_rate") {
		t.Errorf("the spread cleared: saved %v, the file:\n%s", saved, got)
	}
	e.noErrors("dynamic lapse with no tenor")
}
