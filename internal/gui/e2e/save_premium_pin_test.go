//go:build e2e

package e2e

// Decision 3 on the premium's type (app walk 30's follow-up): a product
// over a base whose file holds its own premium type keeps it when the
// premium goes to a share and back to each record's premium (In-force),
// and no key the user never touched is written ~. And finding 30 on a
// copy that extends the endowment: More than one field… on the
// accumulation rate, then Save, writes nothing (main wrote the inherited
// 0.037 as the copy's own).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fixture already maps modal_premium. Returning to that source asks
// whether to rewrite a shared format. Keep the existing mapping and let
// the queued format operation finish before saving the premium itself.
// sharedFormatAsked waits for the page to ask whether a premium column
// mapped in an in-force format other lines share is mapped for them too, or
// to map it with no question (a format of the line's own): whether it asked.
func (e *env) sharedFormatAsked() bool {
	e.t.Helper()
	// Either comes after the page's own requests: waited for as long as one
	// is in flight, not for a fixed time a loaded machine outlasts (Save was
	// then clicked under the question, and wrote nothing).
	const question = `!!document.querySelector("dialog #shared-format")`
	e.waitAnswered(question + ` || (!document.querySelector("dialog") && !!document.querySelector("[data-scheduled-premium='fixed_amount'] [data-mapped='modal_premium']"))`)
	var asked bool
	e.js(question, &asked)
	return asked
}

func (e *env) keepSharedPremiumFormat() {
	e.t.Helper()
	e.wait(`!!document.querySelector("dialog #shared-format")`)
	e.click("dialog .dfoot", "Cancel")
	e.wait(`!document.querySelector("dialog") && !!document.querySelector("[data-scheduled-premium='fixed_amount'] [data-mapped='modal_premium']")`)
}

func TestPremiumTypePinKept(t *testing.T) {
	e := moreEnv(t)
	format := e.stateOf("inforce/actuarigo_standard.yaml")
	text := moreEndow + "premium:\n  type: fixed_amount\n"
	os.WriteFile(filepath.Join(e.td, "more_endow.yaml"), []byte(text), 0o644)
	sel := "[data-scheduled-premium]"
	field := `document.querySelector("[data-scheduled-premium] .num[data-source]")`
	e.moreOpen("/product/endowment/premiums", sel)
	if !e.morePick(field, "value") {
		t.Fatal("no Value on the scheduled premium")
	}
	e.wait(`!!document.querySelector("[data-scheduled-premium='fixed_pct'] .num[data-source] .src")`)
	if !e.morePick(field, "inforce:modal_premium") {
		t.Fatal("no In-force column modal_premium")
	}
	e.keepSharedPremiumFormat()
	if msg := e.saveDocument(filepath.Join(e.td, "more_endow.yaml")); msg != "" {
		t.Fatal(msg)
	}
	if e.stateOf("inforce/actuarigo_standard.yaml") != format {
		t.Fatal("the shared mapping changed")
	}
	e.reload()
	e.wait(`!!document.querySelector("[data-scheduled-premium='fixed_amount'] [data-mapped='modal_premium']")`)
	got := e.readFile("more_endow.yaml")
	if !strings.Contains(got, "type: fixed_amount") {
		t.Errorf("the file's own premium type dropped:\n%s", got)
	}
	if strings.Contains(got, "scale_by_policy_year") {
		t.Errorf("a key the user never touched written:\n%s", got)
	}

	// A sensitivity over the endowment (its base setting no type) holding
	// its own type: The premium comes from a share, then each record's
	// again.
	os.WriteFile(filepath.Join(e.td, "more_endow.yaml"), []byte(moreEndow), 0o644)
	os.WriteFile(filepath.Join(e.td, "sens/pin_own.yaml"), []byte("format_version: 2\nextends: ../more_endow.yaml\nbasis_name: pin own\npremium:\n  type: fixed_amount\n"), 0o644)
	sens := e.readFile("sensitivities.yaml")
	os.WriteFile(filepath.Join(e.td, "sensitivities.yaml"), []byte(strings.Replace(sens, "sensitivities:\n", "sensitivities:\n  - name: pin_own\n    lines:\n      endowment: sens/pin_own.yaml\n", 1)), 0o644)
	seg := `#main [data-seg="The premium comes from"]`
	e.open("/sensitivity/pin_own/product/endowment/premiums")
	e.reload()
	e.wait(`!!document.querySelector('` + seg + `')`)
	for _, v := range []string{"fixed_pct", "fixed_amount"} {
		e.js(`(async () => { document.querySelector('`+seg+` label[data-value="`+v+`"]').click(); await new Promise((r) => setTimeout(r, 400)); return true; })()`, nil)
	}
	if msg := e.saveDocument(filepath.Join(e.td, "sens/pin_own.yaml")); msg != "" {
		t.Fatal(msg)
	}
	got = e.readFile("sens/pin_own.yaml")
	if !strings.Contains(got, "type: fixed_amount") || strings.Contains(got, "scale_by_policy_year") {
		t.Errorf("the sensitivity's own premium type, a share and back:\n%s", got)
	}
}

func TestMoreThanOneFieldOnACopy(t *testing.T) {
	e := moreEnv(t)
	os.WriteFile(filepath.Join(e.td, "more_endow_copy.yaml"), []byte("format_version: 2\nextends: more_endow.yaml\nbasis_name: more_endowment_copy\n"), 0o644)
	proj := e.readFile("e2e_projection.yaml")
	os.WriteFile(filepath.Join(e.td, "e2e_projection.yaml"), []byte(strings.Replace(proj, "assumptions: more_endow.yaml,", "assumptions: more_endow_copy.yaml,", 1)), 0o644)
	acc := `[data-rate="dividends.accumulation_rate"] [data-rate-part=rate]`
	before := e.readFile("more_endow_copy.yaml")
	e.moreOpen("/product/endowment/dividends/option", acc)
	e.more(acc, "more")
	var saved bool
	e.js(saveClick, &saved)
	if got := e.readFile("more_endow_copy.yaml"); got != before {
		t.Errorf("More than one field… on the copy's accumulation rate, then Save, wrote:\n%s", got)
	}
	// A rule added and removed again before the first save: the rate is
	// the base's still (inherited, not pinned at 0.037).
	e.moreOpen("/product/endowment/dividends/option", acc)
	e.more(acc, "more")
	if r := e.rules([]string{}, 1, []map[string]string{}, nil); r.Err != "" || r.Rules != 2 {
		t.Fatalf("+ rule: %+v", r)
	}
	e.js(`(async () => { [...document.querySelectorAll("#main [data-more-editor] button[aria-label='remove rule']")].pop().click(); await new Promise((r) => setTimeout(r, 200)); return true; })()`, nil)
	e.js(saveClick, &saved)
	if got := e.readFile("more_endow_copy.yaml"); got != before {
		t.Errorf("a rule added and removed on the copy's accumulation rate, then Save, wrote:\n%s", got)
	}
}

// The premium follows the file on disk: a type added outside the app after
// the page first drew the premium with none (a plain file, R1), or a pin
// over a base whose type changed outside (R2), is kept through a share and
// back, as main keeps it.
func TestPremiumTypeFollowsTheFile(t *testing.T) {
	toggle := func(e *env, route string) {
		t.Helper()
		seg := `#main [data-seg="The premium comes from"]`
		e.open(route)
		e.reload()
		e.wait(`!!document.querySelector('` + seg + `')`)
		for _, v := range []string{"fixed_pct", "fixed_amount"} {
			e.js(`(async () => { document.querySelector('`+seg+` label[data-value="`+v+`"]').click(); await new Promise((r) => setTimeout(r, 400)); return true; })()`, nil)
		}
		var saved bool
		e.js(saveClick, &saved)
	}
	drawn := func(e *env, route string) {
		e.open(route)
		e.reload()
		e.wait(`!!document.querySelector('#main [data-seg="The premium comes from"]')`)
	}
	// R1: a plain file.
	p := newEnvWith(t, walkProjection)
	drawn(p, "/product/iswl/premiums")
	f := filepath.Join(p.td, "liability_assumptions_iswl.yaml")
	raw, _ := os.ReadFile(f)
	os.WriteFile(f, append(raw, []byte("\npremium:\n  type: fixed_amount\n")...), 0o644)
	toggle(p, "/product/iswl/premiums")
	if got := p.readFile("liability_assumptions_iswl.yaml"); !strings.Contains(got, "type: fixed_amount") {
		t.Errorf("R1: a type added outside the app dropped:\n%s", got)
	}

	// R2: a product over a base, the base set to a share outside the app,
	// the product pinned to each record's premium.
	e := moreEnv(t)
	drawn(e, "/product/endowment/premiums")
	b := filepath.Join(e.td, "endowment_par.yaml")
	braw, _ := os.ReadFile(b)
	os.WriteFile(b, append(braw, []byte("\npremium:\n  type: fixed_pct\n  pct_of: face\n  pct_by_policy_year: [0.05]\n")...), 0o644)
	os.WriteFile(filepath.Join(e.td, "more_endow.yaml"), []byte(moreEndow+"premium:\n  type: fixed_amount\n"), 0o644)
	toggle(e, "/product/endowment/premiums")
	if got := e.readFile("more_endow.yaml"); !strings.Contains(got, "type: fixed_amount") {
		t.Errorf("R2: the pin over a base changed outside the app:\n%s", got)
	}

	// R3: only the base changed outside the app (the product as it was,
	// setting no type): each record's premium chosen is written, the base's
	// share not taken.
	os.WriteFile(filepath.Join(e.td, "more_endow.yaml"), []byte(moreEndow), 0o644)
	drawn(e, "/product/endowment/premiums")
	toggle(e, "/product/endowment/premiums")
	if got := e.readFile("more_endow.yaml"); !strings.Contains(got, "type: fixed_amount") {
		t.Errorf("R3: each record's premium chosen over a base of a share:\n%s", got)
	}
}

// A copy that inherits its premium's change by policy year keeps
// inheriting it through a share and back: the schedule is never written
// as the copy's own, and a later change to the base's reaches the copy.
func TestPremiumInheritedScaleStaysInherited(t *testing.T) {
	e := moreEnv(t)
	os.WriteFile(filepath.Join(e.td, "more_endow.yaml"), []byte(moreEndow+"premium:\n  scale_by_policy_year: [1.0, 1.1]\n"), 0o644)
	copyText := "format_version: 2\nextends: more_endow.yaml\nbasis_name: more_endowment_copy\n"
	os.WriteFile(filepath.Join(e.td, "more_endow_copy.yaml"), []byte(copyText), 0o644)
	proj := e.readFile("e2e_projection.yaml")
	os.WriteFile(filepath.Join(e.td, "e2e_projection.yaml"), []byte(strings.Replace(proj, "assumptions: more_endow.yaml,", "assumptions: more_endow_copy.yaml,", 1)), 0o644)
	seg := `#main [data-seg="The premium comes from"]`
	e.open("/product/endowment/premiums")
	e.reload()
	e.wait(`!!document.querySelector('` + seg + `')`)
	for _, v := range []string{"fixed_pct", "fixed_amount"} {
		e.js(`(async () => { document.querySelector('`+seg+` label[data-value="`+v+`"]').click(); await new Promise((r) => setTimeout(r, 400)); return true; })()`, nil)
	}
	var saved bool
	e.js(saveClick, &saved)
	if got := e.readFile("more_endow_copy.yaml"); got != copyText {
		t.Errorf("a share and back on the copy, then Save, wrote:\n%s", got)
	}
	// The base's schedule changed: the copy reads the new one.
	os.WriteFile(filepath.Join(e.td, "more_endow.yaml"), []byte(moreEndow+"premium:\n  scale_by_policy_year: [1.0, 1.2]\n"), 0o644)
	var scale string
	e.js(`(async () => { const { api } = await import("./api.js"); const d = await api.doc("liability", `+jsString(filepath.Join(e.td, "more_endow_copy.yaml"))+`, "endowment"); return JSON.stringify(d.values["premium.scale_by_policy_year"]); })()`, &scale)
	if !strings.Contains(scale, "1.2") {
		t.Errorf("the base's new schedule does not reach the copy: %s", scale)
	}
}
