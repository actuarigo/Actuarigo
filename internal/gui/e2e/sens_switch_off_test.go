//go:build e2e

package e2e

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/goccy/go-yaml"
)

// A feature switched off in a sensitivity is written as its block set to
// ~ (internal/gui/switchedoff.go). The page, the file and the run agree
// on it: reopened, the switch shows Off; Base (the switch's or Reset to
// Base) removes the sensitivity's own setting, so the base's is inherited;
// On with nothing typed inherits the base's values (walk findings 137 and
// 139).

// switchOffProjection is e2eProjection with its endowment line on a
// participating basis whose dividends follow interest rates
// (endowment_par_ia.yaml, written by switchOffEnv) and its term line on
// post-level term (liability_assumptions_term_plt.yaml).
var switchOffProjection = strings.NewReplacer(
	"inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml",
	"inforce: modelpoints_term_plt.csv, inforce_layout: inforce/actuarigo_term_plt.yaml, assumptions: liability_assumptions_term_plt.yaml",
	"inforce: modelpoints_endowment.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_endowment.yaml",
	"inforce: modelpoints_endowment_par.csv, inforce_layout: inforce/actuarigo_par.yaml, assumptions: endowment_par_ia.yaml",
).Replace(e2eProjection)

// endowmentParIA is the endowment line's basis: endowment_par.yaml with an
// interest adjustment on its dividends.
const endowmentParIA = "format_version: 2\n\nextends: endowment_par.yaml\ndividends:\n  interest_adjustment: {dividend_rate: 0.05, scale_rate: 0.04}\n"

func switchOffEnv(t *testing.T) *env {
	t.Helper()
	e := newEnvWith(t, switchOffProjection)
	if err := os.WriteFile(filepath.Join(e.td, "endowment_par_ia.yaml"), []byte(endowmentParIA), 0o644); err != nil {
		t.Fatal(err)
	}
	return e
}

// sensFile writes a sensitivity's file over base (a file of td; "" for
// every product's) and returns its path.
func (e *env) sensFile(name, base string) string {
	e.t.Helper()
	p := filepath.Join(e.td, "sens", name+".yaml")
	os.MkdirAll(filepath.Dir(p), 0o755)
	body := "format_version: 2\n"
	if base != "" {
		body += "\nextends: ../" + base + "\n"
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return p
}

// switchState is a feature's sensitivity switch: its state and its Base
// choice's words.
func (e *env) switchState(feature string) (state, base string) {
	e.t.Helper()
	sel := "#feature-" + feature
	e.wait(`!!document.querySelector("` + sel + ` [data-sens-switch]")`)
	var s struct{ State, Base string }
	e.js(`(() => { const b = document.querySelector("`+sel+` [data-sens-switch]"); return { State: b.dataset.sensSwitch, Base: b.querySelector("label[data-switch=base]").textContent }; })()`, &s)
	return s.State, s.Base
}

// pickSwitch picks a feature's switch (base, on or off), saying yes to a
// question it asks.
func (e *env) pickSwitch(feature, to string) {
	e.t.Helper()
	sel := "#feature-" + feature
	e.clickSel(sel + " label[data-switch=" + to + "]")
	e.js(`new Promise((r) => setTimeout(() => { const b = [...document.querySelectorAll(".modal button, dialog button")].find((x) => /^Turn off$/.test(x.textContent)); if (b) b.click(); r(true); }, 150))`, nil)
	e.wait(`document.querySelector("` + sel + ` [data-sens-switch]").dataset.sensSwitch === "` + to + `"`)
}

// saveSens saves the page; the test stops if it was not saved.
func (e *env) saveSens(where string) {
	e.t.Helper()
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		var bad string
		e.js(`[...document.querySelectorAll("#banners .banner, .field-error, .err")].map((b) => b.textContent).join(" | ")`, &bad)
		e.t.Fatalf("%s: not saved: %s", where, bad)
	}
}

// coldOpen opens route on a page loaded afresh: nothing the last page held.
func (e *env) coldOpen(route string) {
	e.t.Helper()
	e.open(route)
	e.reload()
}

// pltRun runs the term line under an every-product sensitivity file (the
// run's own projection, the same in-force file) and gives policy
// PLT10_M35_A's premiums by projection month: its level term ends in
// month 25, its first ART premium falls due in month 26.
func (e *env) pltRun(file string) map[int]float64 {
	e.t.Helper()
	dir := e.t.TempDir()
	sens := filepath.Join(dir, "sensitivities.yaml")
	os.WriteFile(sens, []byte("format_version: 2\n\nsensitivities:\n  - name: plt\n    all_lines: "+file+"\n"), 0o644)
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		e.t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out, o.Lines, o.Sensitivities, o.Detail = filepath.Join(dir, "out"), "term", sens, "PLT10_M35_A"
	if err := runner.Run(context.Background(), o); err != nil {
		e.t.Fatalf("the run: %v", err)
	}
	f, err := os.Open(filepath.Join(o.Out, "sensitivities", "plt", "term", "PLT10_M35_A_cashflows.csv"))
	if err != nil {
		e.t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		e.t.Fatal(err)
	}
	month, prem := slices.Index(rows[0], "month"), slices.Index(rows[0], "premiums")
	out := map[int]float64{}
	for _, r := range rows[1:] {
		m, _ := strconv.Atoi(r[month])
		out[m], _ = strconv.ParseFloat(r[prem], 64)
	}
	return out
}

// fieldText is a field's words and the values in its boxes.
func (e *env) fieldText(sel string) string {
	e.t.Helper()
	var s string
	e.js(`(() => { const f = document.querySelector("`+sel+`"); return f.textContent + " " + [...f.querySelectorAll("input")].map((i) => i.value).join(" "); })()`, &s)
	return s
}

// ownAt is a sensitivity file's own value at a dotted key, and whether the
// file sets it (a key set to ~ is set, to nil).
func ownAt(t *testing.T, path, key string) (any, bool) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cur any
	if err := yaml.Unmarshal(raw, &cur); err != nil {
		t.Fatalf("%s: %v\n%s", path, err, raw)
	}
	for _, part := range strings.Split(key, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[part]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// Finding 137: Endowment sensitivity › Dividends › Interest adjustment.
// The base has it on; saved Off, then Base (the switch's Base, or Reset to
// Base), the file no longer sets it: the base's is inherited.
func TestSensSwitchOffThenBase(t *testing.T) {
	e := switchOffEnv(t)
	const ft, key = "dividend_interest_adjustment", "dividends.interest_adjustment"
	file := e.sensFile("endow_ia", "endowment_par_ia.yaml")
	route := sensRoute("ia", "endowment", "dividends/interest_adjustment")
	e.openSens("ia", "endowment", file, "dividends/interest_adjustment")
	baseBytes, _ := os.ReadFile(filepath.Join(e.td, "endowment_par_ia.yaml"))

	offSaved := func(where string) {
		t.Helper()
		e.coldOpen(route)
		if st, base := e.switchState(ft); st != "base" || base != "Base · on" {
			t.Fatalf("%s: the switch opens %s (%s), want base (Base · on)", where, st, base)
		}
		e.pickSwitch(ft, "off")
		e.saveSens(where + ": Off")
		if v, ok := ownAt(t, file, key); !ok || v != nil {
			t.Fatalf("%s: Off saved as %v (set %v), want %s: ~", where, v, ok, key)
		}
		e.coldOpen(route)
		if st, _ := e.switchState(ft); st != "off" {
			t.Fatalf("%s: Off saved, reopened %s", where, st)
		}
	}
	inherits := func(where string) {
		t.Helper()
		if _, ok := ownAt(t, file, "dividends"); ok {
			raw, _ := os.ReadFile(file)
			t.Errorf("%s: the file still sets dividends:\n%s", where, raw)
		}
		e.coldOpen(route)
		if st, base := e.switchState(ft); st != "base" || base != "Base · on" {
			t.Errorf("%s: reopened %s (%s), want base (Base · on)", where, st, base)
		}
	}

	// The switch's Base.
	offSaved("switch")
	e.pickSwitch(ft, "base")
	e.saveSens("switch: Base")
	inherits("the switch's Base")

	// Reset to Base.
	offSaved("reset")
	e.clickSel("#reset-base")
	e.wait(`document.querySelector("#feature-` + ft + ` [data-sens-switch]").dataset.sensSwitch === "base"`)
	e.saveSens("reset: Base")
	inherits("Reset to Base")

	// Explicit On, then Base, as on main.
	e.coldOpen(route)
	e.pickSwitch(ft, "on")
	e.typeIn("[id='field-dividends.interest_adjustment.scale_rate'] .num input", "0.035")
	e.saveSens("On")
	if v, ok := ownAt(t, file, key+".scale_rate"); !ok || v == nil {
		t.Fatalf("On with a rate typed: scale_rate %v (set %v)", v, ok)
	}
	e.coldOpen(route)
	e.pickSwitch(ft, "base")
	e.saveSens("On: Base")
	inherits("On, then Base")

	if now, _ := os.ReadFile(filepath.Join(e.td, "endowment_par_ia.yaml")); string(now) != string(baseBytes) {
		t.Errorf("the base was written:\n%s", now)
	}
	e.noErrors("switch off then base")
}

// PR #532's cause B must not come back: inherited, switched off and saved,
// then On with nothing typed and saved, the file inherits the base's
// values (what the page shows); with one field typed, that field alone is
// the sensitivity's, the others the base's.
func TestSensSwitchOffThenOn(t *testing.T) {
	e := switchOffEnv(t)
	const ft, key = "dividend_interest_adjustment", "dividends.interest_adjustment"
	file := e.sensFile("endow_on", "endowment_par_ia.yaml")
	route := sensRoute("on", "endowment", "dividends/interest_adjustment")
	e.openSens("on", "endowment", file, "dividends/interest_adjustment")
	off := func() {
		t.Helper()
		e.coldOpen(route)
		e.pickSwitch(ft, "off")
		e.saveSens("Off")
		e.coldOpen(route)
		if st, _ := e.switchState(ft); st != "off" {
			t.Fatalf("Off saved, reopened %s", st)
		}
	}
	scale := "[id='field-dividends.interest_adjustment.scale_rate']"

	// On with nothing typed: the base's values, inherited.
	off()
	e.pickSwitch(ft, "on")
	shown := e.fieldText(scale)
	e.saveSens("On, nothing typed")
	if _, ok := ownAt(t, file, "dividends"); ok {
		raw, _ := os.ReadFile(file)
		t.Errorf("On with nothing typed: the file sets dividends (the page shows the base's):\n%s", raw)
	}
	e.coldOpen(route)
	if st, base := e.switchState(ft); st != "base" || base != "Base · on" {
		t.Errorf("On with nothing typed, reopened %s (%s)", st, base)
	}
	again := e.fieldText(scale)
	if !strings.Contains(shown, "0.04") || !strings.Contains(again, "0.04") {
		t.Errorf("the base's rate the scale was built on: shown %q, reopened %q", shown, again)
	}

	// On, one field typed: that one written, the rest inherited.
	off()
	e.pickSwitch(ft, "on")
	e.sensPick(scale, "value")
	e.typeIn(scale+" .num input", "0.03")
	e.saveSens("On, one typed")
	ia, ok := ownAt(t, file, key)
	m, _ := ia.(map[string]any)
	if !ok || len(m) != 1 || m["scale_rate"] == nil {
		raw, _ := os.ReadFile(file)
		t.Errorf("On with one field typed: want only scale_rate under %s:\n%s", key, raw)
	}
	e.coldOpen(route)
	if st, _ := e.switchState(ft); st != "on" {
		t.Errorf("On with one field typed, reopened %s", st)
	}
	if rate := e.fieldText("[id='field-dividends.interest_adjustment.dividend_rate']"); !strings.Contains(rate, "0.05") {
		t.Errorf("the dividend interest rate is not the base's 5%%: %q", rate)
	}
	e.noErrors("switch off then on")
}

// Finding 139: Every product sensitivity › Post-level term. Off saved
// opens Off; On with a value typed opens On; Base removes it.
func TestSensEveryProductSwitchOff(t *testing.T) {
	e := switchOffEnv(t)
	const ft = "post_level_term"
	file := e.sensFile("all_plt", "")
	route := sensRoute("plt", "", "features/post_level_term")
	e.openSens("plt", "", file, "features/post_level_term")
	if st, _ := e.switchState(ft); st != "base" {
		t.Fatalf("the switch opens %s", st)
	}
	e.pickSwitch(ft, "off")
	e.saveSens("Off")
	if v, ok := ownAt(t, file, ft); !ok || v != nil {
		raw, _ := os.ReadFile(file)
		t.Fatalf("Off saved as:\n%s", raw)
	}
	e.coldOpen(route)
	if st, _ := e.switchState(ft); st != "off" {
		t.Errorf("Off saved, reopened %s", st)
	}
	var fields int
	e.js(`document.querySelectorAll("#feature-post_level_term .fields [data-key]").length`, &fields)
	if fields != 0 {
		t.Errorf("Off saved, reopened with %d of its fields drawn", fields)
	}
	// The run on the same in-force file: it completes, and the policy's
	// cover ends with its level term, with no premiums after.
	if prem := e.pltRun(file); prem[26] != 0 || prem[25] != 0 {
		t.Errorf("post-level term off: premiums after the level term: month 25 %v, month 26 %v", prem[25], prem[26])
	}

	// On with the ART policy fee typed: opens On, the fee written.
	e.pickSwitch(ft, "on")
	fee := "[id='field-post_level_term.art_policy_fee_annual']"
	e.wait(`!!document.querySelector("` + fee + `")`)
	e.sensPick(fee, "value")
	e.typeIn(fee+" .num input", "70")
	e.saveSens("On")
	if v, ok := ownAt(t, file, ft+".art_policy_fee_annual"); !ok || v == nil {
		raw, _ := os.ReadFile(file)
		t.Errorf("On with the fee typed:\n%s", raw)
	}
	e.coldOpen(route)
	if st, _ := e.switchState(ft); st != "on" {
		t.Errorf("On saved, reopened %s", st)
	}
	if prem := e.pltRun(file); prem[26] <= 0 {
		t.Errorf("post-level term on: no ART premium in month 26: %v", prem[26])
	}

	// Off again, then Base: nothing of the sensitivity's own.
	e.pickSwitch(ft, "off")
	e.saveSens("Off again")
	e.coldOpen(route)
	e.pickSwitch(ft, "base")
	e.saveSens("Base")
	if _, ok := ownAt(t, file, ft); ok {
		raw, _ := os.ReadFile(file)
		t.Errorf("Base: the file still sets post_level_term:\n%s", raw)
	}
	e.coldOpen(route)
	if st, _ := e.switchState(ft); st != "base" {
		t.Errorf("Base saved, reopened %s", st)
	}
	e.noErrors("every product switch off")
}

// The every-product Loans switch saved Off (policy_loans: ~) reopens Off,
// though no product's own has loans on; Base removes it.
func TestSensEveryProductLoansOff(t *testing.T) {
	e := switchOffEnv(t)
	const ft = "policy_loans"
	file := e.sensFile("all_loans", "")
	route := sensRoute("loans", "", "loans")
	e.openSens("loans", "", file, "loans")
	if st, base := e.switchState(ft); st != "base" || base != "Base · off" {
		t.Fatalf("the switch opens %s (%s)", st, base)
	}
	e.pickSwitch(ft, "off")
	e.saveSens("Off")
	if v, ok := ownAt(t, file, ft); !ok || v != nil {
		raw, _ := os.ReadFile(file)
		t.Fatalf("Off saved as:\n%s", raw)
	}
	e.coldOpen(route)
	if st, _ := e.switchState(ft); st != "off" {
		t.Errorf("Off saved, reopened %s", st)
	}
	e.pickSwitch(ft, "base")
	e.saveSens("Base")
	if _, ok := ownAt(t, file, ft); ok {
		raw, _ := os.ReadFile(file)
		t.Errorf("Base: the file still sets policy_loans:\n%s", raw)
	}
	e.coldOpen(route)
	if st, base := e.switchState(ft); st != "base" || base != "Base · off" {
		t.Errorf("Base saved, reopened %s (%s)", st, base)
	}
	e.noErrors("every product loans off")
}
