//go:build e2e

package e2e

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// As designed (walk findings 137 and 139): Base on a switch in
// a sensitivity removes the sensitivity's own setting. For each product
// line's sensitivity and the every-product one, every switch that offers
// Base is taken through both ways round:
//   - (i) on in the base, Off in the sensitivity, saved, reopened (Off),
//     then Base, saved, reopened: the page shows the base's state on Base
//     and the file sets none of the switch's keys;
//   - (ii) off in the base, On in the sensitivity, saved (a value typed
//     where On alone writes nothing), reopened, then Base the same way;
//   - (iii) on the every-product file, off in every product, Off in the
//     sensitivity, saved, reopened (Off), then Base the same way.
// A one-product sensitivity takes the case its base gives, then the other
// on its base flipped on the product page (the base file put back after).
// The every-product sensitivity takes the case the products give. The
// sweep logs the switches it swept and fails on any that fail.

// sweepSwitch is a switch on a sensitivity's page: its route, its
// container's id (feature-<name> or field-<key>), its label and its keys.
type sweepSwitch struct {
	Route, ID, Label string
	Keys             []string
}

// sweepTally is what the sweep found, for its summary.
type sweepTally struct {
	mu       sync.Mutex
	swept    map[string]int // by case: switches swept
	cases    map[string]int // by case: cases (i) and (ii) run
	failures []string
	notes    []string
}

func (s *sweepTally) add(where string, n, cases int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.swept[where] += n
	s.cases[where] += cases
}

func (s *sweepTally) fail(t *testing.T, where, what string) {
	t.Helper()
	s.mu.Lock()
	s.failures = append(s.failures, where+": "+what)
	s.mu.Unlock()
	t.Errorf("%s: %s", where, what)
}

func (s *sweepTally) note(where, what string) {
	s.mu.Lock()
	s.notes = append(s.notes, where+": "+what)
	s.mu.Unlock()
}

// sweepSwitchesJS lists the page's sensitivity switches (a feature's or a
// yes/no field's) and its sub-pages under PREFIX (not a list item's or a
// table's).
const sweepSwitchesJS = `(async () => {
	const { api } = await import("./api.js");
	const s = await api.schema();
	const fts = Object.fromEntries((s.features || []).map((f) => [f.name, f.keys || []]));
	const sw = [];
	for (const b of document.querySelectorAll("#main [data-sens-switch]")) {
		const c = b.closest("[id^=feature-], [id^=field-]");
		if (!c) continue;
		const id = c.id;
		const label = (c.querySelector(".lbl .name, .lbl span, .label .fname") || {}).textContent || id;
		const keys = id.startsWith("feature-") ? fts[id.slice(8)] || [] : [id.slice(6)];
		sw.push({ Route: location.hash.slice(1).split("?")[0], ID: id, Label: label.trim(), Keys: keys });
	}
	const subs = [...new Set([...document.querySelectorAll("#main a[href^='#PREFIX/']")].map((a) => a.getAttribute("href").slice(1).split("?")[0])
		.filter((r) => !/\/\d+(\/|$)|table/.test(r.slice("PREFIX".length))))];
	return { Switches: sw, Subs: subs };
})()`

// waitSoft is wait that answers whether expr came true within d, failing
// nothing.
func (e *env) waitSoft(expr string, d time.Duration) bool {
	var ok bool
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if err := chromedp.Run(e.ctx, chromedp.Evaluate(`(() => { try { return !!(`+expr+`); } catch (e) { return false; } })()`, &ok)); err == nil && ok {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

// sweepState is a switch's state and Base words on the page drawn ("" when
// the page does not draw it).
func (e *env) sweepState(id string) (state, base string, noOff bool) {
	sel := "[id='" + id + "'] [data-sens-switch]"
	if !e.waitSoft(`document.querySelector("`+sel+`")`, 5*time.Second) {
		return "", "", false
	}
	var s struct {
		State, Base string
		NoOff       bool
	}
	e.js(`(() => { const b = document.querySelector("`+sel+`"); const off = b.querySelector("label[data-switch=off]"); return { State: b.dataset.sensSwitch, Base: b.querySelector("label[data-switch=base]").textContent,
		NoOff: !!(off && (off.classList.contains("disabled") || (off.querySelector("input") || {}).disabled)) }; })()`, &s)
	return s.State, s.Base, s.NoOff
}

// sweepPick picks a switch's state, saying yes to a question it asks;
// whether the switch then reads it.
func (e *env) sweepPick(id, to string) bool {
	sel := "[id='" + id + "'] [data-sens-switch]"
	e.js(`(() => { const l = document.querySelector("`+sel+` label[data-switch=`+to+`]"); if (l) l.click(); return true; })()`, nil)
	e.js(`new Promise((r) => setTimeout(() => { const b = [...document.querySelectorAll("dialog button")].find((x) => /^Turn off$/.test(x.textContent.trim())); if (b) b.click(); r(true); }, 150))`, nil)
	return e.waitSoft(`(document.querySelector("`+sel+`") || {dataset: {}}).dataset.sensSwitch === "`+to+`"`, 5*time.Second)
}

// sweepSave saves the page: "" when saved, else the page's words.
func (e *env) sweepSave() string {
	// The save's answer, read as the page gets it.
	e.js(`(() => { if (window.__sweepFetch) return true; const f = window.fetch; window.__sweepFetch = true; window.fetch = function (u, o) { const p = f.apply(this, arguments);
		if (o && o.method === "POST" && /\/api\/doc/.test(String(u))) p.then((r) => r.clone().json()).then((j) => { window.__sweepSaved = j; }).catch(() => {}); return p; }; return true; })()`, nil)
	e.js(`(window.__sweepSaved = null, true)`, nil)
	var saved bool
	e.js(saveClick, &saved)
	if saved {
		return ""
	}
	var bad string
	e.js(`(window.__sweepSaved && (window.__sweepSaved.errors || []).join(" | ")) || [...document.querySelectorAll("#banners .banner, .field-error")].map((b) => b.textContent).join(" | ") || "not saved"`, &bad)
	// Leave the page as it is: the next open discards it.
	e.js(`(() => { const b = [...document.querySelectorAll("dialog button")].find((x) => /Discard|Leave/.test(x.textContent)); if (b) b.click(); return true; })()`, nil)
	return bad
}

// sweepReopen leaves the page and opens route again: the file as saved.
func (e *env) sweepReopen(route string) {
	e.open("/sensitivities/all")
	e.js(`(() => { const b = [...document.querySelectorAll("dialog button")].find((x) => /Discard|Leave|Don/.test(x.textContent)); if (b) b.click(); return true; })()`, nil)
	e.open(route)
}

// setsAny is the first of keys a sensitivity file sets, "" for none.
func setsAny(t *testing.T, path string, keys []string) string {
	t.Helper()
	for _, k := range keys {
		if _, ok := ownAt(t, path, k); ok {
			return k
		}
	}
	return ""
}

// sweepTypeOne types a small number into the switch's first number field
// on Value: what writes a feature On on every product, where On alone
// writes nothing.
func (e *env) sweepTypeOne(id string) bool {
	var key string
	e.js(`(() => { const f = [...document.querySelectorAll("[id='`+id+`'] [id^=field-]")].find((x) => x.querySelector(".src") && x.querySelector(".num")); return f ? f.id : ""; })()`, &key)
	if key == "" {
		return false
	}
	sel := "[id='" + key + "']"
	e.js(`(() => { document.querySelector("`+sel+` .src").click(); return true; })()`, nil)
	if !e.waitSoft(`document.querySelector(".kmenu button[data-value='value']")`, 3*time.Second) {
		e.js(`(document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" })), true)`, nil)
		return false
	}
	e.js(`(() => { document.querySelector(".kmenu button[data-value='value']").click(); return true; })()`, nil)
	if !e.waitSoft(`document.querySelector("`+sel+` .num input")`, 3*time.Second) {
		return false
	}
	e.js(`(() => { const i = document.querySelector("`+sel+` .num input"); i.value = "0.01"; i.dispatchEvent(new Event("input")); i.dispatchEvent(new Event("change")); return true; })()`, nil)
	return true
}

// Start each independent case from the original file. Read the base and
// exercise the switch on the same freshly opened form.
func (e *env) sweepStart(sw sweepSwitch, file string, fresh []byte) string {
	if err := os.WriteFile(file, fresh, 0o644); err != nil {
		e.t.Fatal(err)
	}
	e.sweepReopen(sw.Route)
	_, base, _ := e.sweepState(sw.ID)
	return base
}

func (e *env) sweepCase(tally *sweepTally, where string, sw sweepSwitch, file string, baseOn bool) {
	to := "on"
	if baseOn {
		to = "off"
	}
	e.sweepCaseTo(tally, where, sw, file, baseOn, to)
}

// sweepCaseTo is sweepCase picking to (on or off) in the sensitivity: Off
// over a base that has the switch off too is case (iii), the every-product
// file's Off where no product has it on.
func (e *env) sweepCaseTo(tally *sweepTally, where string, sw sweepSwitch, file string, baseOn bool, to string) {
	t := e.t
	t.Helper()
	kase := map[bool]string{true: "(i)", false: "(ii)"}[baseOn]
	if !baseOn && to == "off" {
		kase = "(iii)"
	}
	at := fmt.Sprintf("%s %s %s %s", where, strings.TrimPrefix(sw.Route, "/sensitivity/"), sw.Label, kase)
	st, base, noOff := e.sweepState(sw.ID)
	switch {
	case st == "":
		tally.fail(t, at, "the switch is not drawn")
		return
	case st != "base":
		tally.fail(t, at, "opens "+st+", not on Base")
		return
	case (base != "Base · off") != baseOn:
		tally.fail(t, at, "the base reads "+base)
		return
	case to == "off" && noOff:
		tally.note(at, "Off not offered (the feature cannot be switched off where the base has it on)")
		return
	}
	if !e.sweepPick(sw.ID, to) {
		tally.fail(t, at, to+" not picked")
		return
	}
	written, refused := "", false
	if bad := e.sweepSave(); bad != "" {
		// The program refused the save (a range check outside the switch's
		// keys): nothing written, said on the page; logged, not this
		// sweep's finding.
		refused = true
		tally.note(at, to+" not saved: "+bad)
	} else {
		written = setsAny(t, file, sw.Keys)
	}
	if written == "" && to == "on" {
		// On alone writes nothing (every product, nothing typed): a value
		// typed makes it the sensitivity's.
		e.sweepReopen(sw.Route)
		if e.sweepPick(sw.ID, "on") && e.sweepTypeOne(sw.ID) {
			if bad := e.sweepSave(); bad == "" {
				written = setsAny(t, file, sw.Keys)
			}
		}
		if written == "" {
			tally.note(at, "On not written (On with nothing typed writes nothing; no value typed was saved)")
		}
	}
	if written == "" && kase == "(iii)" && !refused {
		// Off over a base with it off, its key none in every product: the
		// same as Base, nothing to write; it reopens on Base, off.
		tally.note(at, "Off where every product has it off writes nothing (the same as Base)")
	} else if written == "" && to == "off" && !refused {
		tally.fail(t, at, "Off saved, the file sets none of "+strings.Join(sw.Keys, ", "))
	}
	// Reopen once to check the saved choice and reset that same form.
	e.sweepReopen(sw.Route)
	if written != "" {
		if now, _, _ := e.sweepState(sw.ID); now != to {
			raw, _ := os.ReadFile(file)
			tally.fail(t, at, fmt.Sprintf("%s saved, reopened %s; the file:\n%s", to, now, raw))
		}
	}
	// Base, saved, reopened.
	if now, _, _ := e.sweepState(sw.ID); now != "base" && !e.sweepPick(sw.ID, "base") {
		tally.fail(t, at, "Base not picked")
		return
	}
	if bad := e.sweepSave(); bad != "" && written != "" {
		tally.fail(t, at, "Base not saved: "+bad)
		return
	}
	if k := setsAny(t, file, sw.Keys); k != "" {
		raw, _ := os.ReadFile(file)
		tally.fail(t, at, "Base saved, the file still sets "+k+":\n"+string(raw))
	}
	e.sweepReopen(sw.Route)
	if now, b, _ := e.sweepState(sw.ID); now != "base" || b != base {
		tally.fail(t, at, fmt.Sprintf("Base saved, reopened %s (%s), want base (%s)", now, b, base))
	}
}

// sweepSwitches walks a sensitivity's sections and their sub-pages: every
// switch, once (the page it is first found on).
func (e *env) sweepSwitches(prefix string) []sweepSwitch {
	var secs []string
	e.js(`[...document.querySelectorAll("#rail nav.list a")].map((a) => a.getAttribute("href").slice(1).split("?")[0])`, &secs)
	seen := map[string]bool{}
	var out []sweepSwitch
	queue := slices.Clone(secs)
	visited := map[string]bool{}
	for len(queue) > 0 {
		r := queue[0]
		queue = queue[1:]
		if visited[r] {
			continue
		}
		visited[r] = true
		// This pass only reads the form. Follow its links without reloading the model.
		e.open(r)
		var got struct {
			Switches []sweepSwitch
			Subs     []string
		}
		e.js(strings.ReplaceAll(sweepSwitchesJS, "PREFIX", prefix), &got)
		for _, s := range got.Switches {
			if !seen[s.ID] {
				seen[s.ID] = true
				out = append(out, s)
			}
		}
		for _, sub := range got.Subs {
			if strings.Count(strings.TrimPrefix(sub, prefix), "/") <= 2 {
				queue = append(queue, sub)
			}
		}
	}
	return out
}

// flipBase flips a switch on the product page of the line's own file
// (route: its sensitivity route's section and sub-page) and saves it:
// whether it saved.
func (e *env) flipBase(line, rel, id string) bool {
	route := "/product/" + line + rel
	e.open(route)
	sel := "[id='" + id + "'] input[type=checkbox]"
	if !e.waitSoft(`document.querySelector("`+sel+`")`, 5*time.Second) {
		return false
	}
	e.js(`(() => { document.querySelector("`+sel+`").click(); return true; })()`, nil)
	e.js(`new Promise((r) => setTimeout(() => { const b = [...document.querySelectorAll("dialog button")].find((x) => /^Turn off$/.test(x.textContent.trim())); if (b) b.click(); r(true); }, 200))`, nil)
	return e.sweepSave() == ""
}

func TestSensSwitchBaseSweep(t *testing.T) {
	tally := &sweepTally{swept: map[string]int{}, cases: map[string]int{}}
	// The lines of switchOffProjection, one product type each (ulsg: a
	// universal life with secondary guarantees), and every product ("").
	lines := []string{"preneed", "term", "spia", "fda", "ul", "ulsg", "fia", "iul", "iswl", "endowment", ""}
	bases := map[string]string{"preneed": "liability_assumptions.yaml", "term": "liability_assumptions_term_plt.yaml", "spia": "liability_assumptions_spia.yaml",
		"fda": "liability_assumptions_fda.yaml", "ul": "liability_assumptions_ul.yaml", "ulsg": "liability_assumptions_ulsg.yaml", "fia": "liability_assumptions_fia.yaml",
		"iul": "liability_assumptions_iul.yaml", "iswl": "liability_assumptions_iswl.yaml", "endowment": "endowment_par_ia.yaml"}
	t.Cleanup(func() {
		total, cases := 0, 0
		for _, k := range slices.Sorted(maps.Keys(tally.swept)) {
			t.Logf("sweep: %s: %d switches swept, %d cases", k, tally.swept[k], tally.cases[k])
			total += tally.swept[k]
			cases += tally.cases[k]
		}
		for _, n := range tally.notes {
			t.Logf("sweep (note): %s", n)
		}
		t.Logf("sweep: %d switches swept, %d cases, %d failing", total, cases, len(tally.failures))
	})
	for _, line := range lines {
		name := line
		if name == "" {
			name = "every_product"
		}
		t.Run(name, func(t *testing.T) {
			e := switchOffEnv(t)
			sens := "sw_" + name
			file := e.sensFile(sens, bases[line])
			fresh, _ := os.ReadFile(file)
			e.openSens(sens, line, file, "")
			prefix := sensRoute(sens, line, "")
			switches := e.sweepSwitches(prefix)
			if line == "" {
				// Each every-product section has its own independent override file.
				// Discover once, then exercise each section on an isolated copy so
				// a refused or pending edit cannot carry into the next section.
				byRoute := map[string][]sweepSwitch{}
				for _, sw := range switches {
					byRoute[sw.Route] = append(byRoute[sw.Route], sw)
				}
				if len(byRoute) == 0 {
					t.Fatal("no every-product switches found")
				}
				for _, route := range slices.Sorted(maps.Keys(byRoute)) {
					t.Run(strings.TrimPrefix(route, prefix), func(t *testing.T) {
						e := switchOffEnv(t)
						file := e.sensFile(sens, "")
						e.addSens(sens, "", file)
						cases := 0
						for _, sw := range byRoute[route] {
							base := e.sweepStart(sw, file, fresh)
							if base == "" {
								tally.fail(t, name+" "+route+" "+sw.Label, "the switch is not drawn")
								continue
							}
							e.sweepCase(tally, name, sw, file, base != "Base · off")
							cases++
							if base == "Base · off" {
								e.sweepStart(sw, file, fresh)
								e.sweepCaseTo(tally, name, sw, file, false, "off")
								cases++
							}
						}
						tally.add(name, len(byRoute[route]), cases)
					})
				}
				return
			}
			where := "one:" + line
			cases := 0
			for _, sw := range switches {
				base := e.sweepStart(sw, file, fresh)
				if base == "" {
					tally.fail(t, where+" "+sw.Route+" "+sw.Label, "the switch is not drawn")
					continue
				}
				baseOn := base != "Base · off"
				e.sweepCase(tally, where, sw, file, baseOn)
				cases++
				// The other case on the base flipped on the product page,
				// the base file put back after.
				basePath := filepath.Join(e.td, bases[line])
				was, _ := os.ReadFile(basePath)
				rel := strings.TrimPrefix(sw.Route, prefix)
				if !e.flipBase(line, rel, sw.ID) {
					tally.note(where+" "+rel+" "+sw.Label, "the base could not be flipped on the product page")
				} else {
					if b := e.sweepStart(sw, file, fresh); b != "" && (b != "Base · off") != baseOn {
						e.sweepCase(tally, where+" (base flipped)", sw, file, !baseOn)
						cases++
					} else {
						tally.note(where+" "+rel+" "+sw.Label, "the base flipped reads "+b)
					}
				}
				os.WriteFile(basePath, was, 0o644)
			}
			var labels []string
			for _, sw := range switches {
				labels = append(labels, strings.TrimPrefix(sw.Route, prefix)+" "+sw.Label)
			}
			t.Logf("%s: swept %s", where, strings.Join(labels, " · "))
			tally.add(where, len(switches), cases)
		})
	}
}
