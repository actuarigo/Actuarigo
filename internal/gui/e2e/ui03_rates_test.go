//go:build e2e

package e2e

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// sourcesAt opens the source menu of the standard field at sel (a .num
// inside it) and lists the sources it offers, as the UI03 walk reads them.
func (e *env) sourcesAt(sel string) []string {
	e.t.Helper()
	var out []string
	e.js(`(async () => {
		document.querySelectorAll(".kmenu").forEach(m => m.remove());
		const n = document.querySelector(`+jsString(sel+" .num[data-source]")+`);
		if (!n) return ["(none)"];
		n.scrollIntoView({block: "center"});
		n.querySelector(".src").click();
		for (let i = 0; i < 40 && !document.querySelector(".kmenu"); i++) await new Promise(r => setTimeout(r, 25));
		const vals = [...document.querySelectorAll(".kmenu button")].map(b => b.dataset.value || "");
		const heads = [...document.querySelectorAll(".kmenu .kmh, .kmenu button.kmsub .kml")].map(h => h.textContent);
		const out = [];
		if (vals.includes("default")) out.push("Default");
		if (vals.includes("value")) out.push("Value");
		if (vals.some(v => v.startsWith("inforce:")) || heads.includes("In-force column")) out.push("In-force");
		if (vals.some(v => v.startsWith("table:") || v === "browse" || v === "drawer")) out.push("Table");
		if (vals.includes("more:Varies by…")) out.push("Varies by");
		document.querySelectorAll(".kmenu").forEach(m => m.remove());
		return out;
	})()`, &out)
	return out
}

var allSources = []string{"Default", "Value", "In-force", "Table", "Varies by"}

// varyFirst picks Varies by… from the source menu at sel and the first
// characteristic the picker offers (not issue age); the field it varied by.
func (e *env) varyFirst(sel, item string) string {
	e.t.Helper()
	e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)
	e.clickSel(sel + " .num .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='` + item + `']")`)
	e.clickSel(".kmenu button[data-value='" + item + "']")
	e.wait(`!!document.querySelector(".kmenu[data-menu=varies-by]")`)
	var dim string
	e.js(`(() => { const b = [...document.querySelectorAll(".kmenu[data-menu=varies-by] button[data-value^='dim:']")].find(x => !x.disabled && x.dataset.value !== "dim:issue_age"); if (!b) return ""; b.click(); return b.dataset.value.slice(4); })()`, &dim)
	if dim == "" {
		e.t.Fatal("no characteristic to vary by")
	}
	return dim
}

// UI03: the dividend accumulation rate, its guaranteed minimum and the
// interest adjustment's dividend rate and floor are each the standard
// field; a floor typed saves and reloads, and Varies by… varies the whole
// rate, saved as rules the loader reads and drawn again as the rules.
func TestUI03DividendRates(t *testing.T) {
	e := newParEnv(t)
	acc := `[data-rate="dividends.accumulation_rate"]`
	e.open("/product/wl/dividends/option")
	e.wait(`!!document.querySelector('` + acc + ` [data-rate-part=rate] .num')`)
	for _, part := range []string{"rate", "floor"} {
		if got := e.sourcesAt(acc + ` [data-rate-part=` + part + `]`); !slices.Equal(got, allSources) {
			t.Errorf("accumulation_rate %s offers %v", part, got)
		}
	}
	e.typeIn(acc+` [data-rate-part=floor] .num input`, "0.02")
	var saved bool
	e.js(saveClick, &saved)
	path := filepath.Join(e.td, "liability_assumptions_wl_par.yaml")
	if raw := e.readFile("liability_assumptions_wl_par.yaml"); !saved || !strings.Contains(raw, "accumulation_rate: {rate: 0.035, floor: 0.02}") {
		t.Errorf("saved %v without the floor:\n%s", saved, raw)
	}
	b, err := assumptions.LoadBasis(path)
	if err != nil {
		t.Fatal(err)
	}
	if r := b.Dividends.AccumulationRate.Values()[0]; r.Floor == nil || *r.Floor != 0.02 || r.Source.Rate != 0.035 {
		t.Errorf("loaded %+v", r)
	}
	e.open("/product/wl/modeling")
	e.open("/product/wl/dividends/option")
	e.wait(`document.querySelector('` + acc + ` [data-rate-part=floor] .num input')?.value === "0.02"`)

	// Varies by… the whole rate: rules.
	dim := e.varyFirst(acc+` [data-rate-part=rate]`, "more:Varies by…")
	e.wait(`!!document.querySelector('` + acc + ` [data-rate-varied]')`)
	e.js(saveClick, &saved)
	raw := e.readFile("liability_assumptions_wl_par.yaml")
	if !regexp.MustCompile(`(?m)^  accumulation_rate:\n    - \{`).MatchString(raw) {
		t.Errorf("varied by %s: the rate is not saved as rules:\n%s", dim, raw)
	}
	if b, err := assumptions.LoadBasis(path); err != nil || b.Dividends.AccumulationRate.IsFlat() {
		t.Errorf("varied by %s: %v", dim, err)
	}
	e.open("/product/wl/modeling")
	e.open("/product/wl/dividends/option")
	e.wait(`!!document.querySelector('` + acc + ` [data-rate-varied]')`)

	// The interest adjustment's dividend rate and floor.
	e.open("/product/wl/dividends/interest_adjustment")
	e.wait(`!!document.querySelector("[data-master=dividend_interest_adjustment]")`)
	if !e.has("[data-master=dividend_interest_adjustment].on") {
		e.clickSel("[data-master=dividend_interest_adjustment] .switch")
	}
	ia := `[data-rate="dividends.interest_adjustment.dividend_rate"]`
	e.wait(`!!document.querySelector('` + ia + ` [data-rate-part=rate] .num')`)
	for _, part := range []string{"rate", "floor"} {
		if got := e.sourcesAt(ia + ` [data-rate-part=` + part + `]`); !slices.Equal(got, allSources) {
			t.Errorf("dividend_rate %s offers %v", part, got)
		}
	}
	e.noErrors("dividend rates")
}

// UI03: the loan rate charged is the standard field whether it reads the
// format's loan_rate column or is one rate; Varies by… saves rules the
// loader reads, drawn again as the rules.
func TestUI03LoanRate(t *testing.T) {
	e := newEnvWith(t, loansProjection)
	e.open("/product/wl_loans/loans")
	e.wait(`!!document.querySelector("[data-loan-file]")`)
	if got := e.sourcesAt(`[data-loan-rate]`); !slices.Equal(got, allSources) {
		t.Errorf("the loan rate (in-force) offers %v", got)
	}
	if got := e.sourcesAt(`[data-loan-one]`); !slices.Equal(got, allSources) {
		t.Errorf("the rate where a policy has none offers %v", got)
	}
	e.clickSel("[data-loan-rate] .num .src")
	e.clickSel(".kmenu button[data-value=value]")
	e.wait(`!document.querySelector("[data-loan-file]") && !!document.querySelector("[data-loan-rate] .num[data-source=value] input")`)
	if got := e.sourcesAt(`[data-loan-rate]`); !slices.Equal(got, allSources) {
		t.Errorf("the loan rate (one value) offers %v", got)
	}
	dim := e.varyFirst(`[data-loan-rate]`, "more:Varies by…")
	e.wait(`!!document.querySelector('[data-loan-rate] [data-rate-varied]')`)
	var saved bool
	e.js(saveClick, &saved)
	path := filepath.Join(e.td, "wl_loans.yaml")
	raw := e.readFile("wl_loans.yaml")
	if !regexp.MustCompile(`(?m)^  charged_rate:\n    - \{`).MatchString(raw) {
		t.Errorf("varied by %s: the loan rate is not saved as rules:\n%s", dim, raw)
	}
	if b, err := assumptions.LoadBasis(path); err != nil || b.PolicyLoans.ChargedRate.IsFlat() {
		t.Errorf("varied by %s: %v", dim, err)
	}
	e.open("/product/wl_loans/modeling")
	e.open("/product/wl_loans/loans")
	e.wait(`!!document.querySelector('[data-loan-rate] [data-rate-varied]')`)
	e.noErrors("loan rate")
}

// UI03: the SPIA's grade-off ages are the standard field.
func TestUI03GradeOffAges(t *testing.T) {
	e := newEnvWith(t, featuresProjection)
	e.open("/product/spia/mortality")
	for _, k := range []string{"start_age", "end_age"} {
		sel := `[id="field-mortality.rated_age_grade_off.` + k + `"]`
		e.wait(`!!document.querySelector('` + sel + ` .num')`)
		if got := e.sourcesAt(sel); !slices.Equal(got, allSources) {
			t.Errorf("%s offers %v", k, got)
		}
	}
	e.noErrors("grade-off ages")
}
