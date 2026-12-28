//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A switch or a choice undone before Save leaves the file as it was, and
// one saved still removes what it replaces (ACT-97). The premium load of
// UL, UL with secondary guarantees and IUL first: the single load, or the
// load split at target, each part with its guaranteed maximum.

const (
	undoSingle = "    premium_load_by_policy_year: [0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.04]\n"
	undoMax    = "    guaranteed: {premium_load_by_policy_year: [0.10, 0.09]}\n"
	undoSplit  = "    premium_load_up_to_target_by_policy_year: [0.05, 0.04]\n    premium_load_excess_by_policy_year: [0.03]\n" +
		"    guaranteed: {premium_load_up_to_target_by_policy_year: [0.07], premium_load_excess_by_policy_year: [0.09]}\n"
)

const splitSwitch = "#feature-premium_load_at_target"

// flip clicks a switch and waits for it to have moved, saying yes to a
// question it asks.
func (e *env) flip(sw string) {
	e.t.Helper()
	var was bool
	e.js(`document.querySelector(`+jsString(sw+" input")+`).checked`, &was)
	e.clickSel(sw)
	e.wait(fmt.Sprintf(`(() => { const b = [...document.querySelectorAll("dialog .dfoot button")].find((x) => x.textContent === "Turn off"); if (b) { b.click(); return false; }
		return document.querySelector(%s).checked !== %v; })()`, jsString(sw+" input"), was))
}

// flipSplit turns the load split on or off on a product's page, saying yes
// to a question it asks.
func (e *env) flipSplit(on bool) {
	e.t.Helper()
	e.flip(splitSwitch + " .switch")
	e.wait(fmt.Sprintf(`document.querySelector("%s .switch input").checked === %v`, splitSwitch, on))
}

// undoCase is one product, its charges its file's own or inherited.
type undoCase struct {
	*env
	block, route, file string // file: the product's own
	inherited          bool
	text               string // the shipped file's
	line               string
}

// start puts the product's file at the shipped one with its single load
// replaced by charges, and opens the page afresh; the file's bytes.
func (u *undoCase) start(charges string) []byte {
	u.t.Helper()
	text := strings.Replace(u.text, undoSingle, charges, 1)
	if u.inherited {
		writeTo(u.t, filepath.Join(u.td, "undo_base.yaml"), text)
		text = "format_version: 2\n\nextends: undo_base.yaml\n"
	}
	writeTo(u.t, u.file, text)
	u.coldOpen(u.route)
	u.wait(`!!document.querySelector("` + splitSwitch + `")`)
	return []byte(text)
}

func (u *undoCase) row(pair int, max bool) string {
	return pairRow(u.block, guaranteedPairs[pair], max)
}

// typed sets a load's row to one value.
func (u *undoCase) typed(pair int, max bool, v string) {
	u.t.Helper()
	sel := u.row(pair, max)
	if !u.act(`!!document.querySelector(` + jsString(sel+" .num input") + `)`) {
		u.pickSource(sel, "value")
	}
	u.typeIn(sel+" .num input", v)
}

// charge is a charge the file sets itself.
func (u *undoCase) charge(key string) (string, bool) {
	u.t.Helper()
	v, ok := ownAt(u.t, u.file, u.block+".charges."+key)
	return fmt.Sprint(v), ok
}

func (u *undoCase) wantBytes(where string, want []byte) {
	u.t.Helper()
	if got := readBytes(u.t, u.file); string(got) != string(want) {
		u.t.Errorf("%s: the file changed:\n%s", where, firstDiff(want, got))
	}
}

// wantRun checks that the saved file runs as the shipped one does with
// charges in place of its single load, written by hand.
func (u *undoCase) wantRun(where, charges string) {
	u.t.Helper()
	got := unsigned(u.t, filepath.Join(u.switchRun(u.line, ""), u.line))
	saved := readBytes(u.t, u.file)
	writeTo(u.t, u.file, strings.Replace(u.text, undoSingle, charges, 1))
	want := unsigned(u.t, filepath.Join(u.switchRun(u.line, ""), u.line))
	writeTo(u.t, u.file, string(saved))
	if d := differing(want, got); len(d) > 0 {
		u.t.Errorf("%s: the results differ from the control's in %v", where, d)
	}
}

func undoLoads(t *testing.T, run func(t *testing.T, u *undoCase)) {
	for _, p := range []struct{ line, block string }{{"ul", "universal_life"}, {"ulsg", "universal_life"}, {"iul", "indexed_universal_life"}} {
		for _, inherited := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/inherited=%v", p.line, inherited), func(t *testing.T) {
				e := newEnv(t)
				text := e.readFile(lines[p.line])
				if strings.Count(text, undoSingle) != 1 {
					t.Fatalf("%s: not the fixture this test knows", lines[p.line])
				}
				u := &undoCase{env: e, block: p.block, route: "/product/" + p.line + "/charges", file: filepath.Join(e.td, lines[p.line]), inherited: inherited, text: text, line: p.line}
				run(t, u)
				e.noErrors("undone switches")
			})
		}
	}
}

// The single load: split on and off again, once or many times, with parts
// typed or not, leaves it; saved while on, it is gone.
func TestSwitchUndoSingleLoad(t *testing.T) {
	undoLoads(t, func(t *testing.T, u *undoCase) {
		const single = undoSingle + undoMax
		before := u.start(single)
		u.flipSplit(true)
		u.flipSplit(false)
		u.switchSave()
		u.wantBytes("on, off", before)
		u.coldOpen(u.route)
		u.wantRun("on, off", single)

		// Parts and maximums typed while on come back with the switch, and
		// never reach the file once it is off.
		u.start(single)
		for i := 0; i < 3; i++ {
			u.flipSplit(true)
			if i == 0 {
				u.typed(1, false, "0.046")
				u.typed(2, false, "0.079")
				u.typed(1, true, "0.061")
			}
			for sel, want := range map[string]string{u.row(1, false): "0.046", u.row(2, false): "0.079", u.row(1, true): "0.061"} {
				if _, got := u.rowState(sel); got != want {
					t.Errorf("cycle %d: the page shows %q, want %q", i, got, want)
				}
			}
			u.flipSplit(false)
		}
		u.switchSave()
		u.wantBytes("on, typed, off, three times", before)

		// A maximum typed for a part and cleared again: the single one stays.
		u.start(single)
		u.flipSplit(true)
		u.typed(1, true, "0.061")
		u.typeIn(u.row(1, true)+" .num input", "")
		u.typed(1, false, "0.046")
		u.typed(2, false, "0.079")
		u.switchSave()
		if v, _ := ownAt(t, u.file, u.block+".charges.guaranteed.premium_load_by_policy_year"); !u.inherited && fmt.Sprint(v) != "[0.1 0.09]" {
			t.Errorf("a part's maximum cleared again: the single maximum is %v", v)
		}

		// Saved while on: the single load is gone, the parts are the file's.
		u.start(single)
		u.flipSplit(true)
		for i, v := range []string{"0.046", "0.079"} {
			u.typed(i+1, false, v)
		}
		u.typed(1, true, "0.061")
		u.typed(2, true, "0.09")
		u.switchSave()
		for _, k := range []string{"premium_load_by_policy_year", "guaranteed.premium_load_by_policy_year"} {
			if v, ok := u.charge(k); ok != u.inherited || ok && v != "<nil>" {
				t.Errorf("on, saved: %s is %v (set %v)", k, v, ok)
			}
		}
		control := "    premium_load_up_to_target_by_policy_year: [0.046]\n    premium_load_excess_by_policy_year: [0.079]\n" +
			"    guaranteed: {premium_load_up_to_target_by_policy_year: [0.061], premium_load_excess_by_policy_year: [0.09]}\n"
		u.coldOpen(u.route)
		if u.act(`!document.querySelector("` + splitSwitch + ` .switch input").checked`) {
			t.Error("on, saved: reopened off")
		}
		u.wantRun("on, saved", control)

		// Off on a page opened since: nothing of an earlier page's comes back.
		u.flipSplit(false)
		if _, got := u.rowState(u.row(0, false)); got != "" {
			t.Errorf("off on a later page: the single load shows %q", got)
		}
	})
}

// The load split at target, with its maximums: off and on again leaves it;
// saved while off, its parts and their maximums are gone.
func TestSwitchUndoSplitLoad(t *testing.T) {
	undoLoads(t, func(t *testing.T, u *undoCase) {
		before := u.start(undoSplit)
		for i := 0; i < 2; i++ {
			u.flipSplit(false)
			u.flipSplit(true)
		}
		u.switchSave()
		u.wantBytes("off, on", before)
		u.coldOpen(u.route)
		u.wantRun("off, on", undoSplit)

		// A single load typed while off, then the split again: the split's.
		u.start(undoSplit)
		u.flipSplit(false)
		u.typed(0, false, "0.07")
		u.typed(0, true, "0.12")
		u.flipSplit(true)
		u.switchSave()
		u.wantBytes("off, a single load typed, on", before)

		u.start(undoSplit)
		u.flipSplit(false)
		u.typed(0, false, "0.07")
		u.switchSave()
		for _, k := range []string{"premium_load_up_to_target_by_policy_year", "premium_load_excess_by_policy_year",
			"guaranteed.premium_load_up_to_target_by_policy_year", "guaranteed.premium_load_excess_by_policy_year"} {
			if v, ok := u.charge(k); ok != u.inherited || ok && v != "<nil>" {
				t.Errorf("off, saved: %s is %v (set %v)", k, v, ok)
			}
		}
		if v, _ := u.charge("premium_load_by_policy_year"); v != "[0.07]" {
			t.Errorf("off, saved: the single load is %v", v)
		}
		u.coldOpen(u.route)
		if u.act(`document.querySelector("` + splitSwitch + ` .switch input").checked`) {
			t.Error("off, saved: reopened on")
		}
		u.wantRun("off, saved", "    premium_load_by_policy_year: [0.07]\n")
	})
}

// Edits made before the switch, a refused save, a saved one, and leaving.
func TestSwitchUndoEdits(t *testing.T) {
	undoLoads(t, func(t *testing.T, u *undoCase) {
		const edited = "    premium_load_by_policy_year: [0.07]\n    guaranteed: {premium_load_by_policy_year: [0.12]}\n"
		// Another section and back: the same page.
		u.start(undoSingle)
		u.typed(0, false, "0.07")
		u.typed(0, true, "0.12")
		u.flipSplit(true)
		u.typed(1, false, "0.046")
		u.toSection("premiums")
		u.toSection("charges")
		u.flipSplit(false)
		u.switchSave()
		u.coldOpen(u.route)
		if v, _ := u.charge("premium_load_by_policy_year"); v != "[0.07]" {
			t.Errorf("edited, on, off: the single load is %v", v)
		}
		u.wantRun("edited, on, off", edited)

		// A refused save writes nothing and forgets nothing.
		before := u.start(undoSingle)
		u.flipSplit(true)
		u.typed(1, false, "1.5")
		u.typed(2, false, "0.079")
		if msg := u.isSave(); msg == "" {
			t.Error("a load of 150% was saved")
		}
		u.wantBytes("refused", before)
		u.flipSplit(false)
		u.switchSave()
		u.wantBytes("refused, off", before)

		// Saved, then off on the same page: the load it had, in the file too.
		u.start(undoSingle)
		u.flipSplit(true)
		u.typed(1, false, "0.046")
		u.typed(2, false, "0.079")
		u.switchSave()
		u.flipSplit(false)
		u.switchSave()
		u.coldOpen(u.route)
		u.wantRun("saved, off, saved", undoSingle)

		// Left without saving: a later page starts blank.
		u.start(undoSingle)
		u.flipSplit(true)
		u.typed(1, false, "0.046")
		u.typed(2, false, "0.079")
		u.flipSplit(false)
		u.switchSave()
		u.open("/product/term/lapse")
		u.open(u.route)
		u.wait(`!!document.querySelector("` + splitSwitch + `")`)
		u.flipSplit(true)
		if _, got := u.rowState(u.row(1, false)); got != "" {
			t.Errorf("a later page shows %q, typed on an earlier one", got)
		}
	})
}

// A sensitivity's own split, scaled and with a maximum, off and on again;
// its own single load under a split tried and dropped.
func TestSwitchUndoSensitivity(t *testing.T) {
	const ft = "premium_load_at_target"
	t.Run("split", func(t *testing.T) {
		e, _ := guaranteedEnv(t, true)
		file := e.sensFile("undo", "liability_assumptions_ul.yaml")
		writeTo(t, file, e.readFile("sens/undo.yaml")+`universal_life:
  charges:
    premium_load_up_to_target_by_policy_year: {times: 1.1}
    guaranteed:
      premium_load_excess_by_policy_year: [0.12]
`)
		before := readBytes(t, file)
		e.openSens("undo", "ul", file, "charges")
		for i := 0; i < 2; i++ {
			e.pickSwitch(ft, "off")
			e.pickSwitch(ft, "on")
		}
		e.switchSave()
		if got := readBytes(t, file); string(got) != string(before) {
			t.Errorf("off, on: the file changed:\n%s", firstDiff(before, got))
		}
		e.coldOpen(sensRoute("undo", "ul", "charges"))
		e.switchRun("ul", "undo")
		// Base since: what Off took out is not put back.
		e.pickSwitch(ft, "off")
		e.pickSwitch(ft, "base")
		e.switchSave()
		if v, ok := ownAt(t, file, "universal_life"); ok {
			t.Errorf("Base: the file still sets %v", v)
		}
	})
	t.Run("single", func(t *testing.T) {
		e, _ := guaranteedEnv(t, false)
		file := e.sensFile("undo", "liability_assumptions_ul.yaml")
		writeTo(t, file, e.readFile("sens/undo.yaml")+"universal_life:\n  charges:\n    premium_load_by_policy_year: [0.065]\n")
		e.openSens("undo", "ul", file, "charges")
		want := unsigned(t, filepath.Join(e.switchRun("ul", "undo"), "sensitivities", "undo", "ul"))
		up := pairRow("universal_life", guaranteedPairs[1], false)
		e.pickSwitch(ft, "on")
		e.sensPick(up, "value")
		e.typeIn(up+" .num input", "0.046")
		e.pickSwitch(ft, "off")
		e.switchSave()
		e.coldOpen(sensRoute("undo", "ul", "charges"))
		if v, _ := ownAt(t, file, "universal_life.charges.premium_load_by_policy_year"); fmt.Sprint(v) != "[0.065]" {
			t.Errorf("on, off: the sensitivity's single load is %v", v)
		}
		if d := differing(want, unsigned(t, filepath.Join(e.switchRun("ul", "undo"), "sensitivities", "undo", "ul"))); len(d) > 0 {
			t.Errorf("on, off: the results differ in %v", d)
		}
	})
}

// A sensitivity's own dividends off and on again: its own as it was, no
// key of the other method written as none.
func TestSwitchUndoSensitivityDividends(t *testing.T) {
	e := switchOffEnv(t)
	file := e.sensFile("undo", "endowment_par_ia.yaml")
	writeTo(t, file, e.readFile("sens/undo.yaml")+"dividends:\n  first_dividend_year: 4\n")
	before := readBytes(t, file)
	e.openSens("undo", "endowment", file, "dividends")
	e.pickSwitch("dividends", "off")
	e.pickSwitch("dividends", "on")
	e.switchSave()
	if got := readBytes(t, file); string(got) != string(before) {
		t.Errorf("off, on: the file changed:\n%s", firstDiff(before, got))
	}
}

// A dividend method and a bonus kind chosen and chosen back.
func TestSwitchUndoDividendChoice(t *testing.T) {
	pick := func(e *env, key, v string) {
		e.t.Helper()
		e.clickSel("[id='field-dividends." + key + "'] label[data-value=" + v + "]")
		e.wait(`document.querySelector("[id='field-dividends.` + key + `'] input[value=` + v + `]").checked`)
	}
	t.Run("method", func(t *testing.T) {
		e := newEnvWith(t, strings.Replace(e2eProjection, "assumptions: liability_assumptions_endowment.yaml", "assumptions: endowment_par.yaml", 1))
		file := filepath.Join(e.td, "endowment_par.yaml")
		before := readBytes(t, file)
		e.open("/product/endowment/dividends")
		for i := 0; i < 2; i++ {
			pick(e, "method", "reversionary_bonus")
			pick(e, "method", "scale")
		}
		e.switchSave()
		if got := readBytes(t, file); string(got) != string(before) {
			t.Errorf("bonus, scale: the file changed:\n%s", firstDiff(before, got))
		}
		pick(e, "method", "reversionary_bonus")
		e.switchSave()
		if v, ok := ownAt(t, file, "dividends.scale"); ok {
			t.Errorf("bonus, saved: the scale is still %v", v)
		}
	})
	t.Run("sensitivity", func(t *testing.T) {
		e := newEnvWith(t, strings.Replace(e2eProjection, "assumptions: liability_assumptions_endowment.yaml", "assumptions: endowment_par.yaml", 1))
		file := e.sensFile("method", "endowment_par.yaml")
		writeTo(t, file, e.readFile("sens/method.yaml")+"dividends: {method: scale, dividend_scale_scalar: 1.2}\n")
		before := readBytes(t, file)
		e.openSens("method", "endowment", file, "dividends")
		pick(e, "method", "reversionary_bonus")
		pick(e, "method", "scale")
		e.switchSave()
		if got := readBytes(t, file); string(got) != string(before) {
			t.Errorf("bonus, scale: the file changed:\n%s", firstDiff(before, got))
		}
		e.switchRun("endowment", "method")
	})
	t.Run("bonus kind", func(t *testing.T) {
		e := newEnvWith(t, strings.NewReplacer("liability_assumptions_wl_par.yaml", "bonus_wl.yaml", "modelpoints_wl_par.csv", "modelpoints_bonus_wl.csv").Replace(parProjection))
		file := filepath.Join(e.td, "bonus_wl.yaml")
		writeTo(t, file, strings.Replace(e.readFile("bonus_wl.yaml"), "kind: super_compound", "kind: super_compound\n    rate_by_declaration: [{from: 2027-04-01, rate: 0.04, rate_on_bonuses: 0.045}]", 1))
		before := readBytes(t, file)
		e.open("/product/wl/dividends")
		pick(e, "bonus.kind", "simple")
		pick(e, "bonus.kind", "compound")
		pick(e, "bonus.kind", "super_compound")
		e.switchSave()
		if got := readBytes(t, file); string(got) != string(before) {
			t.Errorf("simple, super compound: the file changed:\n%s", firstDiff(before, got))
		}
		e.switchRun("wl", "")
	})
}

// Each other switch of an inherited product, switched and back, leaves the
// file inheriting: no value copied from the base, none written as off.
func TestSwitchUndoInherited(t *testing.T) {
	for _, c := range []struct{ line, section, feature string }{
		{"ul", "withdrawals", "partial_withdrawals"},                      // on in the base
		{"ulsg", "features/secondary_guarantees", "secondary_guarantees"}, // on, a list
		{"fia", "features/minimum_cash_value", "minimum_cash_value"},      // on, its own rule (ACT-97)
		{"term", "lapse", "skew"},                                         // off
	} {
		t.Run(c.line+"/"+c.feature, func(t *testing.T) {
			e := newEnv(t)
			file := filepath.Join(e.td, lines[c.line])
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			writeTo(t, filepath.Join(e.td, "undo_base.yaml"), string(raw))
			const stub = "format_version: 2\n\nextends: undo_base.yaml\n"
			writeTo(t, file, stub)
			e.open("/product/" + c.line + "/" + c.section)
			sw := ":is(#feature-" + c.feature + ", [data-master=" + c.feature + "]) .switch"
			e.wait(`!!document.querySelector("` + sw + ` input")`)
			for i := 0; i < 2; i++ {
				e.flip(sw)
			}
			e.switchSave()
			if got := e.readFile(lines[c.line]); got != stub {
				t.Errorf("switched and back, the file is:\n%s", got)
			}
		})
	}
}
