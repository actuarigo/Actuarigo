//go:build e2e

package e2e

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// AC3a: a commercial mortgage loan class's Principal, Coupon, Prepayments,
// Credit and Investment expenses. Every row is present with its source
// menu offering the five sources (Default, Value, In-force column, Table,
// Varies by…) or its grid word; the formula lines and read-backs are
// drawn; Balloon extension's switch off and saved removes its keys from
// the class file, on and saved with values writes them; Net default rate
// varied by rating writes rules by rating and the example runs; the CPR
// by loan year writes a list. The UI02 rule holds on the five pages. With
// E2E_SHOTS set, each page is a screenshot beside its mockup's name.

// sourceWords are the five sources a source field's menu offers.
var sourceWords = []string{"Default", "Value", "In-force column", "Table…", "Varies by…"}

// menuText opens the source menu of the row sel and returns its text,
// closing it again.
func (e *env) menuText(sel string) string {
	e.t.Helper()
	e.openMenu(sel)
	var text string
	e.js(`[...document.querySelectorAll(".kmenu .kml, .kmenu .kmh")].map((x) => x.textContent).join("|")`, &text)
	e.js(`(document.querySelectorAll(".kmenu").forEach((m) => m.remove()), true)`, nil)
	return text
}

// classPageReady opens a class section afresh (its files read again: a
// move within the class's page keeps the document) and waits for its
// read-backs and formula lines to have their words.
func (e *env) classPageReady(class, section string) {
	e.t.Helper()
	e.open("/assets/classes")
	e.wait(`!!document.querySelector(".pcard[data-class]")`)
	e.open("/asset/" + url.PathEscape(class) + "/" + section)
	e.wait(`!!document.querySelector('.kpage[data-section="` + section + `"]') && !!document.querySelector("[data-readback-for]") && !document.querySelector("[data-readback-for].pending, [data-formula-for].pending:not([hidden])")`)
}

func TestCMLClassPages(t *testing.T) {
	e, model := newClassesEnv(t)
	// Two ratings in the file, so the net default rate can vary by rating.
	csv := filepath.Join(model, "assets", "mortgages.csv")
	raw, _ := os.ReadFile(csv)
	os.WriteFile(csv, []byte(strings.Replace(string(raw), ",CM2,retail,", ",CM3,retail,", 1)), 0o644)
	classFile := filepath.Join(model, "assets", "mortgage_assumptions.yaml")

	type row struct {
		sel   string
		words []string // the menu's words ("" for a row with no menu)
	}
	five := sourceWords
	pages := []struct {
		section, shot string
		rows          []row
		others        []string // the other rows: switch, formula lines, crumb, read-only
		readback      []string
	}{
		{"principal", "ac3a_cml_principal", []row{{"#inforce-maturity_date", five}, {"#inforce-payment_frequency", five}, {"#inforce-amortization_months", five}, {"#inforce-io_months", five},
			{`[id="field-extension.trigger"]`, five}, {`[id="field-extension.share"]`, five}, {`[id="field-extension.months"]`, five}, {`[id="field-extension.refinance_term_years"]`, five}},
			[]string{"#feature-balloon_extension", `[data-formula-for="class:schedule_formula"]`, `[data-formula-for="class:extension_formula"]`},
			[]string{"pays monthly", "at maturity, on the schedule before prepayments and defaults", "of a balloon extends"}},
		{"coupon", "ac3a_cml_coupon", []row{{"#inforce-coupon_type", five}, {"#inforce-coupon_rate", five}, {"#inforce-index", five}, {"#inforce-spread", five}, {"#inforce-cap", five}, {"#inforce-floor", five}},
			[]string{`[data-formula-for="class:coupon_formula"]`}, []string{"is fixed", "is floating"}},
		{"prepayments", "ac3a_cml_prepayments", []row{{`[id="field-prepayment.cpr"]`, five}, {"#inforce-lockout_end_date", five}, {"#inforce-penalty_type", five}},
			[]string{`[data-crumb="holdings/penalties"]`, `[data-formula-for="class:prepayment_formula"]`}, []string{"0 in loan year 1, 2% in year 2, 5% from year 3", "lockout", "step-down"}},
		{"credit", "ac3a_cml_credit", []row{{`[id="field-defaults.rate"]`, five}, {`[id="field-defaults.scalar_by_projection_year"]`, five}},
			[]string{`[data-elsewhere="defaults.method"]`, "#inforce-default_survival", `[data-formula-for="class:credit_formula"]`}, []string{"lose principal", "bps", "year 1's expected loss"}},
		{"expenses", "ac3a_cml_investment_expenses", []row{{`[id="field-investment_expense"]`, five}},
			nil, []string{"Investment expenses are", "10 bps", "in year 1"}},
	}
	for _, p := range pages {
		e.classPageReady("Commercial mortgage loans", p.section)
		for _, r := range p.rows {
			got := e.menuText(r.sel)
			for _, w := range r.words {
				if !strings.Contains("|"+got+"|", "|"+w+"|") {
					t.Errorf("%s %s: the source menu %q has no %q", p.section, r.sel, got, w)
				}
			}
		}
		for _, sel := range p.others {
			var there bool
			e.js(`!!document.querySelector(`+jsString(sel)+`)`, &there)
			if !there {
				t.Errorf("%s: no %s", p.section, sel)
			}
		}
		var rb string
		e.js(`[...document.querySelectorAll("[data-readback-for]")].map((x) => x.textContent).join(" ")`, &rb)
		for _, w := range p.readback {
			if !strings.Contains(rb, w) {
				t.Errorf("%s: read-back %q has no %q", p.section, rb, w)
			}
		}
		e.ruleCheck("Commercial mortgage loans " + p.section)
		e.kitShot(p.shot)
	}
	// Credit: the portfolio's default method, read only, to its page; the
	// formula line par write-off's.
	e.classPageReady("Commercial mortgage loans", "credit")
	var credit struct {
		Method, Href, Formula string
	}
	e.js(`(() => { const r = document.querySelector('[data-elsewhere="defaults.method"]'); return { Method: r.querySelector("[data-elsewhere-value]").textContent, Href: r.getAttribute("href"),
		Formula: document.querySelector('[data-formula-for="class:credit_formula"]').textContent }; })()`, &credit)
	if credit.Method != "Comes off the balance ›" || credit.Href != "#/portfolio/coverage/ratings" || !strings.Contains(credit.Formula, "comes off the outstanding balance") {
		t.Errorf("Credit's default method and formula: %+v", credit)
	}

	// Balloon extension: off and saved removes the keys; on shows the rows
	// blank with the examples as hints; values typed and saved are written.
	e.classPageReady("Commercial mortgage loans", "principal")
	e.clickSel("#feature-balloon_extension .fhead input")
	// It holds values: turning it off asks first.
	e.wait(`!!document.querySelector("dialog[open] #turn-off")`)
	e.clickSel("dialog[open] button.primary")
	e.wait(`!document.querySelector('[id="field-extension.trigger"]')`)
	var saved bool
	e.js(saveClick, &saved)
	raw, _ = os.ReadFile(classFile)
	if !saved || strings.Contains(string(raw), "extension:") || strings.Contains(string(raw), "trigger") {
		t.Fatalf("switched off and saved (%v):\n%s", saved, raw)
	}
	// A fresh page (what a switch turned off kept is the session's).
	if err := chromedp.Run(e.ctx, chromedp.Reload(), chromedp.WaitReady("#main")); err != nil {
		t.Fatal(err)
	}
	e.wait(`!!document.querySelector("#feature-balloon_extension .fhead input") && !document.querySelector("#feature-balloon_extension .fhead input").checked`)
	e.clickSel("#feature-balloon_extension .fhead input")
	e.wait(`!!document.querySelector('[id="field-extension.trigger"] input')`)
	var hints []string
	e.js(`["trigger", "share", "months"].map((k) => { const i = document.querySelector('[id="field-extension.' + k + '"] input'); return i.value + "|" + i.placeholder; })`, &hints)
	if strings.Join(hints, " ") != "|e.g. 0.01 |e.g. 0.5 |e.g. 24" {
		t.Errorf("switched on, the rows read %q: blank, the examples as hints", hints)
	}
	for k, v := range map[string]string{"trigger": "0.015", "share": "0.4", "months": "12"} {
		e.typeIn(`[id="field-extension.`+k+`"] input`, v)
	}
	e.js(saveClick, &saved)
	raw, _ = os.ReadFile(classFile)
	for _, want := range []string{"trigger: 0.015", "share: 0.4", "months: 12"} {
		if !saved || !strings.Contains(string(raw), want) {
			t.Errorf("switched on and saved (%v): no %q in\n%s", saved, want, raw)
		}
	}
	e.wait(`/0\.4/.test(document.querySelector('[data-formula-for="class:extension_formula"]').textContent)`)

	// Net default rate varied by rating: from one value, Varies by… ›
	// Rating gives a value per rating in the file; written as rules by
	// rating, and the example runs.
	os.WriteFile(classFile, []byte("format_version: 3\n\ninvestment_expense: 0.0010\n\ndefaults:\n  rate: 0.002\n\nprepayment:\n  cpr: [0, 0.02, 0.05]\n"), 0o644)
	e.classPageReady("Commercial mortgage loans", "credit")
	e.openMenu(`[id="field-defaults.rate"]`)
	e.clickSel(`.kmenu button[data-value="more:Varies by…"]`)
	e.wait(`!!document.querySelector('.kmenu button[data-value="dim:rating"]')`)
	e.clickSel(`.kmenu button[data-value="dim:rating"]`)
	e.wait(`!!document.querySelector('[data-branch="CM3"] input')`)
	var counts string
	e.js(`[...document.querySelectorAll('[data-branch] small')].map((x) => x.textContent).join(",")`, &counts)
	if counts != "1 loan,1 loan" {
		t.Errorf("the branches' counts %q", counts)
	}
	e.typeIn(`[data-branch="CM3"] input`, "0.004")
	e.js(saveClick, &saved)
	raw, _ = os.ReadFile(classFile)
	if !saved || !regexp.MustCompile(`rating: CM2, value: 0\.002\}`).Match(raw) || !regexp.MustCompile(`rating: CM3, value: 0\.004\}`).Match(raw) {
		t.Errorf("varied by rating and saved (%v):\n%s", saved, raw)
	}
	run := filepath.Join(model, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out = filepath.Join(t.TempDir(), "out")
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("the example after the rate by rating: %v", err)
	}

	// The CPR by loan year: blank, then a new table by loan year (TB3:
	// Table… · New table, its page), a value per year, written as a list.
	raw, _ = os.ReadFile(classFile)
	os.WriteFile(classFile, []byte(regexp.MustCompile(`(?m)^prepayment:\n  cpr: .*\n`).ReplaceAllString(string(raw), "")), 0o644)
	e.classPageReady("Commercial mortgage loans", "prepayments")
	e.pasteList(`[id="field-prepayment.cpr"]`, "0.01, 0.03")
	raw, _ = os.ReadFile(classFile)
	if !strings.Contains(string(raw), "cpr: [0.01, 0.03]") {
		t.Errorf("the CPR by loan year saved:\n%s", raw)
	}
	var shape string
	e.js(`document.querySelector('[id="field-prepayment.cpr"] .num').dataset.source + " " + document.querySelector('[id="field-prepayment.cpr"] .num .txt').textContent`, &shape)
	if shape != "table By loan year · 2 years" {
		t.Errorf("the CPR by loan year reads %q", shape)
	}
	e.noErrors("CML class pages")
}
