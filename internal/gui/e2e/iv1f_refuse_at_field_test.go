//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// saveWatched clicks Save and answers when the page has its answer: the
// toasts shown meanwhile, the bad banner's text ("" for none), every
// banner's and finishing panel's, and the save's answer's errors.
const saveWatched = `(async () => {
	window.__toasts = [];
	let answer = null;
	const f = window.fetch;
	window.fetch = function (url, init) {
		const p = f.apply(this, arguments);
		if (String(url).includes("/api/doc") && init && init.method === "POST") p.then((r) => r.clone().json()).then((j) => { answer = j; }).catch(() => {});
		return p;
	};
	const seen = new MutationObserver(() => document.querySelectorAll(".toast").forEach((x) => window.__toasts.push(x.textContent)));
	seen.observe(document.body, { childList: true, subtree: true });
	document.querySelectorAll(".toast").forEach((t) => t.remove());
	document.getElementById("btnSave").click();
	for (let i = 0; i < 100; i++) {
		await new Promise((r) => setTimeout(r, 100));
		if (window.__toasts.length || document.querySelector(".banner.bad")) break;
	}
	await new Promise((r) => setTimeout(r, 300));
	seen.disconnect();
	window.fetch = f;
	const b = document.querySelector(".banner.bad");
	return { toasts: window.__toasts, banner: b ? b.textContent : "", any: [...document.querySelectorAll(".banner, .finish, [data-finish]")].map((x) => x.textContent).join(" | "), errors: answer ? answer.errors || [] : null };
})()`

// ulFee is the ULSG Policy fee's own input (the charge's, not its
// guaranteed maximum's).
const ulFee = `[data-paired='universal_life.charges.policy_fee_monthly'] .num:not([data-pair=max] .num) input`

// IV1f (D5): a value typed on a product page that breaks its range is not
// saved. Save says the range at the field in a quiet note (not red, no
// banner: doc.js refusedNotes), that the value is not saved, no "Saved"
// toast, the typed value stays to be corrected, and the file is left byte
// for byte as it was. A value inside the range then saves. (Preneed mortality Scale −1, ULSG Policy fee −10, term discount
// rate −1: IV_source_input_abuse.md B1, IV_source_minus_one.md row 18.)
func TestRangeRefusedAtField(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct {
		route, file, key, input, bad, want, inside string
	}{
		{"/product/preneed/mortality", "liability_assumptions.yaml", "mortality.scalar", `[id="field-mortality.scalar"] input[aria-label="Scale"]`, "-1", "Must not be negative. -1 is not saved", "1.1"},
		{"/product/ulsg/charges", "liability_assumptions_ulsg.yaml", "universal_life.charges.policy_fee_monthly", ulFee, "-10", "Must not be negative. -10 is not saved", "9.5"},
		{"/product/term/modeling", "liability_assumptions_term.yaml", "discount_rate", `#field-discount_rate input`, "-1", "Must be greater than -1. -1 is not saved", "0.04"},
	} {
		path := filepath.Join(e.td, c.file)
		before, _ := os.ReadFile(path)
		e.open(c.route)
		e.wait(`!!document.querySelector(` + jsString(c.input) + `)`)
		e.typeIn(c.input, c.bad)
		var got struct {
			Toasts      []string
			Banner, Any string
		}
		e.js(saveWatched, &got)
		if got.Banner != "" || strings.Contains(got.Any, "Not saved") {
			t.Errorf("%s: a banner after a refused value: %q", c.route, got.Any)
		}
		for _, x := range got.Toasts {
			if strings.Contains(x, "Saved") {
				t.Errorf("%s: toast %q after a refused save", c.route, x)
			}
		}
		if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
			t.Errorf("%s: the file changed:\n%s", c.route, after)
		}
		var at struct {
			Typed, Err string
			Dirty      bool
		}
		e.js(`(() => { const i = document.querySelector(`+jsString(c.input)+`);
			const f = document.querySelector('[id="field-`+c.key+`"]') || document.querySelector('[data-paired="`+c.key+`"]');
			const box = f && (f.closest(".krowset") || f);
			return { Typed: i ? i.value : "", Err: box ? [...box.querySelectorAll(".errtext[data-refused].quiet")].map((x) => x.textContent).join(" | ") : "", Dirty: !document.getElementById("unsaved").classList.contains("hidden") }; })()`, &at)
		if at.Typed != c.bad || !at.Dirty {
			t.Errorf("%s: after the refusal the field shows %q (unsaved %v), want %s kept", c.route, at.Typed, at.Dirty, c.bad)
		}
		if !strings.Contains(at.Err, c.want) || strings.Contains(at.Err, c.key) {
			t.Errorf("%s: the field's quiet note %q, want %q", c.route, at.Err, c.want)
		}

		// One step inside the range saves.
		e.typeIn(c.input, c.inside)
		var saved bool
		if e.js(saveClick, &saved); !saved {
			t.Errorf("%s: %s not saved", c.route, c.inside)
		}
		if after, _ := os.ReadFile(path); bytes.Equal(before, after) || !strings.Contains(string(after), c.inside) {
			t.Errorf("%s: %s not written:\n%s", c.route, c.inside, after)
		}
	}
	e.noErrors("range refused at the field")
}

// A product saved incomplete (a limited death benefit switched on with no
// schedule) is saved as today: written, "Saved", and today's message at
// the limited death benefit.
func TestIncompleteSavedAsToday(t *testing.T) {
	e := newEnv(t)
	path := filepath.Join(e.td, "liability_assumptions.yaml")
	raw, _ := os.ReadFile(path)
	// The limited death benefit's rules taken out, the switch left on: a
	// schedule with no period (the page's "Add a schedule" not yet done).
	s := string(raw)
	i := strings.Index(s, "\nlimited_death_benefit:\n")
	j := strings.Index(s[i+1:], "\n\n")
	if i < 0 || j < 0 {
		t.Fatal("not the fixture this test knows")
	}
	s = s[:i] + "\nlimited_death_benefit:\n  - value: {periods: []}\n" + s[i+1+j:]
	os.WriteFile(path, []byte(s), 0o644)
	e.open("/product/preneed/mortality")
	const in = `[id="field-mortality.scalar"] input[aria-label="Scale"]`
	e.wait(`!!document.querySelector(` + jsString(in) + `)`)
	e.typeIn(in, "1.05")
	var got struct {
		Toasts, Errors []string
		Banner, Any    string
	}
	e.js(saveWatched, &got)
	after, _ := os.ReadFile(path)
	if !strings.Contains(string(after), "scalar: 1.05") {
		t.Errorf("the incomplete file was not written:\n%s", after)
	}
	if strings.Contains(got.Any, "Not saved") || !slices.Contains(got.Toasts, "Saved") {
		t.Errorf("the page says %q, toasts %v; want Saved", got.Any, got.Toasts)
	}
	if want := "Limited death benefit: periods: give at least one period (to_month, face_share)"; !slices.Equal(got.Errors, []string{want}) {
		t.Errorf("the save's message %q, want %q", got.Errors, want)
	}
	// This deliberately incomplete save is a successful write, but the
	// normal helper must never report it as ready for a calculation.
	if msg := e.saveDocument(path); !strings.Contains(msg, `"saved":true`) || !strings.Contains(msg, `"ok":false`) {
		t.Errorf("expected a written but unloadable document, got %q", msg)
	}
	e.noErrors("incomplete saved")
}

// The VM-20 net premium reserve's starting rate, 10 years or less, at -1
// (IV_source_minus_one.md row 13; the range is IV1b's): not saved, said on
// the page as the row's refusal in its label's words, the typed value
// kept, no "Saved", the valuation file unchanged; 0.034 then saves.
func TestNPRSeedRefusedAtField(t *testing.T) {
	e, dir := up2bEnv(t)
	file := filepath.Join(dir, "a", "valuation.yaml")
	before, _ := os.ReadFile(file)
	e.liabilities()
	const le10 = `[data-row="block:us_stat.vm20.npr_rates.seed"] input[data-cell="le10"]`
	e.typeIn(le10, "-1")
	var got struct {
		Toasts      []string
		Said, Typed string
		Dirty       bool
	}
	e.js(`(async () => {
		const toasts = [];
		const seen = new MutationObserver(() => document.querySelectorAll(".toast").forEach((x) => toasts.push(x.textContent)));
		seen.observe(document.body, { childList: true, subtree: true });
		document.getElementById("btnSave").click();
		for (let i = 0; i < 100 && !document.getElementById("valuation-refused") && !toasts.length; i++) await new Promise((r) => setTimeout(r, 100));
		await new Promise((r) => setTimeout(r, 300));
		seen.disconnect();
		const s = document.getElementById("valuation-refused"), i = document.querySelector(`+jsString(le10)+`);
		return { Toasts: toasts, Said: s ? s.textContent : "", Typed: i ? i.value : "", Dirty: !document.getElementById("unsaved").classList.contains("hidden") };
	})()`, &got)
	if got.Said != "Not saved: 10 years or less = -1 is outside [0, 0.2]" || got.Typed != "-1" || !got.Dirty {
		t.Errorf("after -1: %+v", got)
	}
	for _, x := range got.Toasts {
		if strings.Contains(x, "Saved") {
			t.Errorf("toast %q after a refused save", x)
		}
	}
	if after, _ := os.ReadFile(file); !bytes.Equal(before, after) {
		t.Errorf("the valuation file changed:\n%s", after)
	}
	e.typeIn(le10, "0.034")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if after, _ := os.ReadFile(file); !strings.Contains(string(after), "le10: 0.034") {
		t.Errorf("0.034 not written:\n%s", after)
	}
	e.noErrors("NPR starting rate refused")
}
