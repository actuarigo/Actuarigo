//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/goccy/go-yaml"
)

// act443Leaf is a number of the rules editor's first rule, by its name.
func act443Leaf(name string) string {
	return `.kcrediting [data-crediting] .num[data-field="` + name + `"]`
}

// act443RulesEnv is the FDA with its crediting by sex, the men's rules m, in
// the rules editor; the in-force file has a column ck_new no attribute reads.
func act443RulesEnv(t *testing.T, m string) *env {
	t.Helper()
	l := act443Lines[0]
	e := act443Env(t, l, act443Rules["scenario"])
	rows := strings.Split(strings.TrimSpace(e.readFile(l.inforce)), "\n")
	for i := range rows {
		rows[i] = strings.TrimRight(rows[i], "\r") + map[bool]string{true: ",ck_new", false: ",0.015"}[i == 0]
	}
	e.policyWrite(l.inforce, strings.Join(rows, "\n")+"\n")
	var doc, men map[string]any
	if err := yaml.Unmarshal([]byte(e.readFile(l.file)), &doc); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(m), &men); err != nil {
		t.Fatal(err)
	}
	block := doc[l.block].(map[string]any)
	block[l.key] = []any{map[string]any{"sex": "M", "value": men}, map[string]any{"value": block[l.key]}}
	raw, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	e.policyWrite(l.file, string(raw))
	e.open("/product/fda/crediting")
	e.wait(`document.querySelector(".kcrediting")?.dataset.view === "rules" && !!document.querySelector(".kcrediting [data-crediting]")`)
	return e
}

// act443Men saves the page and gives the men's crediting in the file.
func (e *env) act443Men() map[string]any {
	e.t.Helper()
	l := act443Lines[0]
	if msg := e.saveDocument(filepath.Join(e.td, l.file)); msg != "" {
		e.t.Fatalf("save: %s", msg)
	}
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(e.readFile(l.file)), &doc); err != nil {
		e.t.Fatal(err)
	}
	return doc[l.block].(map[string]any)[l.key].([]any)[0].(map[string]any)["value"].(map[string]any)
}

// In the rules editor, a column on its way to a rate's spread while the
// rate's choice is changed: the choice stays and the page says the pick was
// not used; while another rate's is changed, the pick is in.
func TestCreditingRulesLatePick(t *testing.T) {
	const rules = `{guarantee_months: 12, stub: {tenor: 5y, spread: {from_table: ck_rate.csv}}, issue: {tenor: 10y, spread: {from_table: ck_rate.csv}}, renewal: {tenor: 5y, spread: {from_table: ck_rate.csv}}, floor: 0.001}`
	const renewal, issue = "Renewal rate", "At issue rate for new business"
	for _, c := range []struct {
		name, leaf, part string
		choose           func(e *env)
		lost             bool
		want             string // the part's own source after
	}{
		{"renewal to Declared", renewal + ": spread", "renewal", func(e *env) { e.segIn(".kcrediting [data-crediting]", renewal, "Declared") }, true, ""},
		{"renewal to Maintain current", renewal + ": spread", "renewal", func(e *env) { e.segIn(".kcrediting [data-crediting]", renewal, "Maintain current") }, true, ""},
		{"renewal, at issue to Declared", renewal + ": spread", "renewal", func(e *env) { e.segIn(".kcrediting [data-crediting]", issue, "Declared") }, false, "5y"},
		{"at issue to Earned rate", issue + ": spread", "issue", func(e *env) { e.segIn(".kcrediting [data-crediting]", issue, "Earned rate") }, true, ""},
		{"at issue to Same as renewal", issue + ": spread", "issue", func(e *env) { e.clickSel(".kcrediting [data-issue-clear]") }, true, ""},
		{"current to one rate", "Current (stub) rate: spread", "stub", func(e *env) { e.clickSel(".kcrediting [data-stub-one]") }, true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := act443RulesEnv(t, rules)
			e.wait(`!!document.querySelector(` + jsString(act443Leaf(c.leaf)) + `)`)
			e.act421Hold()
			e.srcPick(act443Leaf(c.leaf), "inforce:ck_new")
			e.wait(`import("./picker.js").then((m) => !!m.pickPending())`)
			c.choose(e)
			e.act378Release()
			e.act421Landed()
			var said bool
			e.js(`/was not used|was changed while your pick/.test(document.body.textContent)`, &said)
			if said != c.lost {
				t.Errorf("the page says the pick was not used: %v, want %v", said, c.lost)
			}
			page := strings.Join(e.act421Page(), "\n")
			got, _ := e.act443Men()[c.part].(map[string]any)
			if tenor, _ := got["tenor"].(string); tenor != c.want {
				t.Errorf("the file holds %s: %v; the page showed\n%s", c.part, got, page)
			}
			if in := strings.Contains(e.readFile(act443Lines[0].file), "from_inforce: ck_new"); in == c.lost {
				t.Errorf("the pick is in the file: %v, want %v", in, !c.lost)
			}
		})
	}
}

// In the rules editor a spread cleared is left out of the file; 0 typed is 0.
func TestCreditingRulesBlankSpread(t *testing.T) {
	for typed, want := range map[string]any{"": nil, "0": uint64(0)} {
		t.Run("typed "+typed, func(t *testing.T) {
			e := act443RulesEnv(t, `{guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.04}, renewal: {tenor: 5y, spread: -0.01}, floor: 0.001}`)
			e.typeIn(`.kcrediting [data-crediting] [data-part=renewal] input[data-spread]`, typed)
			got := e.act443Men()["renewal"].(map[string]any)
			spread, held := got["spread"]
			if held != (want != nil) || held && spread != want {
				t.Errorf("the file holds %v, want the spread %v", got, want)
			}
		})
	}
}

// A ceiling read from a table with every rate declared is named, where the
// page lists it as set in the file.
func TestCreditingCeilingFromTableNamed(t *testing.T) {
	const said = `document.querySelector(".kcrediting [data-also-ceiling]")?.textContent || ""`
	const rules = `{guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.04}, renewal: {rate: 0.03}, floor: 0.001, ceiling: {from_table: ck_rate.csv}}`
	for _, view := range []string{"one", "rules"} {
		t.Run(view, func(t *testing.T) {
			var e *env
			if view == "rules" {
				e = act443RulesEnv(t, rules)
			} else {
				e = act443Env(t, act443Lines[0], rules)
				e.open("/product/fda/crediting")
			}
			e.wait(`!!document.querySelector(".kcrediting [data-also-ceiling]")`)
			var got string
			if e.js(said, &got); !strings.Contains(got, "ck_rate.csv") {
				t.Errorf("the page says %q, want the table named", got)
			}
		})
	}
}

// What one product's page remembers of a rate's other choices is not offered
// on another product's.
func TestCreditingChoicesAreTheProductsOwn(t *testing.T) {
	l := act443Lines[0]
	e := act443Env(t, l, act443Rules["scenario"])
	other := act443Rules["declared"]
	var doc, r map[string]any
	if err := yaml.Unmarshal([]byte(e.readFile(l.file)), &doc); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(other), &r); err != nil {
		t.Fatal(err)
	}
	doc[l.block].(map[string]any)[l.key] = r
	raw, err := yaml.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	e.policyWrite("fda_two.yaml", string(raw))
	proj := e.readFile("e2e_projection.yaml")
	for _, line := range strings.Split(proj, "\n") {
		if strings.Contains(line, "{name: fda,") {
			two := strings.Replace(strings.Replace(line, "{name: fda,", "{name: fda_two,", 1), l.file, "fda_two.yaml", 1)
			e.policyWrite("e2e_projection.yaml", strings.Replace(proj, line, line+"\n"+two, 1))
		}
	}
	const spread = `.kcrediting [data-spread-of="renewal"]`
	e.open("/product/fda/crediting")
	e.wait(`!!document.querySelector(` + jsString(spread+" .src") + `)`)
	e.act443Pick(act443Field{spread, "renewal.spread"}, "table")
	if msg := e.saveDocument(filepath.Join(e.td, l.file)); msg != "" {
		t.Fatalf("save: %s", msg)
	}
	e.js(`(location.hash = "#/product/fda_two/crediting", true)`, nil)
	e.wait(`!!document.querySelector('.kcrediting [data-rate-of="renewal"]')`)
	e.quietPage()
	e.segIn(".kcrediting", "Renewal rate is", "Scenario")
	e.wait(`!!document.querySelector(` + jsString(spread+" .num") + `)`)
	if got := e.act443Shown(spread); got != "default " {
		t.Errorf("the other product's spread is %q, want blank", got)
	}
	if msg := e.saveDocument(filepath.Join(e.td, "fda_two.yaml")); msg != "" {
		t.Fatalf("save: %s", msg)
	}
	if strings.Contains(e.readFile("fda_two.yaml"), "from_table: ck_rate.csv") {
		t.Error("the other product's file reads the first one's table")
	}
}

// On a sensitivity's page over a base with no spread: Value, then Base, is
// the base's again: no spread is written, and the sensitivity follows the
// base's when it is changed. The base's scale of 1 stays its own.
func TestCreditingBaseSpreadFollows(t *testing.T) {
	const spread = `[data-spread-of="renewal"]`
	for _, c := range []struct{ name, base string }{{"no spread", "{tenor: 5y}"}, {"scale of 1", "{tenor: 5y, scalar: 1.0}"}, {"table", "{tenor: 5y, spread: {from_table: spread.csv}}"}} {
		for _, saved := range []bool{false, true} {
			t.Run(c.name+map[bool]string{true: ", saved between"}[saved], func(t *testing.T) {
				e, model := sn2aEnv(t)
				file, base := filepath.Join(model, "sens", "fda_lapse_fda.yaml"), filepath.Join(model, "liability_assumptions.yaml")
				writeTo(t, filepath.Join(model, "spread.csv"), "sex,value\nM,0.004\nF,0.004\n")
				raw, err := os.ReadFile(base)
				if err != nil {
					t.Fatal(err)
				}
				const was = "renewal: {tenor: 5y, scalar: 1.0, spread: -0.0100}"
				if !strings.Contains(string(raw), was) {
					t.Fatalf("%s has no %s", base, was)
				}
				writeTo(t, base, strings.Replace(string(raw), was, "renewal: "+c.base, 1))
				open := func() {
					e.open("/sensitivities/all")
					e.open(sensRoute("lapse_fda", "fda", "crediting"))
					e.wait(`!!document.querySelector(` + jsString(spread+" .num") + `)`)
				}
				open()
				if c.name == "table" {
					e.sensPick(spread, "default")
				} else {
					e.sensPick(spread, "value")
					e.typeIn(spread+" input", "0.02")
				}
				if saved {
					if msg := e.saveDocument(file); msg != "" {
						t.Fatalf("save: %s", msg)
					}
					open()
				}
				e.sensPick(spread, "base")
				if saved || c.name == "table" { // (not asked for a number just typed)
					e.dialogNext("Back to the base?")
				}
				e.quietPage()
				var label string
				e.js(`document.querySelector(`+jsString(spread+" .num")+`).textContent`, &label)
				if want := map[string]string{"table": "spread.csv"}[c.name]; !strings.Contains(label, want) || strings.TrimSpace(strings.Replace(label, "Base", "", 1)) == "" {
					t.Errorf("on Base the field says %q, want the base's %q", label, want)
				}
				var dirty bool
				if e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &dirty); dirty {
					if msg := e.saveDocument(file); msg != "" {
						t.Fatalf("save: %s", msg)
					}
				}
				if s := sensKeys(t, file); strings.Contains(s, "crediting") {
					t.Errorf("on Base the sensitivity's file holds %s", s)
				}
				writeTo(t, base, strings.Replace(string(raw), was, "renewal: {tenor: 5y, spread: 0.007}", 1))
				rates, err := scenarios.LoadInterestRates(filepath.Join(model, "assets", "interest_scenarios.yaml"))
				if err != nil {
					t.Fatal(err)
				}
				b, err := assumptions.LoadBasisWith(file, assumptions.LoadOptions{InterestRates: &rates})
				if err != nil {
					t.Fatal(err)
				}
				got, err := b.AccountValue.Crediting.For(assumptions.Policy{Sex: assumptions.Male})
				if err != nil {
					t.Fatal(err)
				}
				if got.Renewal.Spread != 0.007 {
					t.Errorf("the base's spread is 0.007 now; the sensitivity runs %v", got.Renewal.Spread)
				}
			})
		}
	}
}

// In the rules editor a pick for a number that is no rate's own (the period,
// the minimum, the ceiling, the declared current rate), landing after the
// rates' choices were changed: the pick is in, and the new choices stay.
func TestCreditingRulesLatePickBesideChoices(t *testing.T) {
	const rules = `{guarantee_months: {from_table: ck_months.csv}, stub: {rate: {from_table: ck_rate.csv}}, issue: {tenor: 10y}, renewal: {tenor: 5y}, floor: {from_table: ck_rate.csv}, ceiling: {from_table: ck_rate.csv}}`
	for leaf, c := range map[string]struct{ path, kind string }{
		"Rate declared every": {"guarantee_months", "months"}, "Guaranteed minimum": {"floor", "rate"},
		"Ceiling": {"ceiling", "rate"}, "Current (stub) rate": {"stub.rate", "rate"},
	} {
		t.Run(leaf, func(t *testing.T) {
			e := act443RulesEnv(t, rules)
			outside := filepath.Join(filepath.Dir(e.td), "late_"+c.kind+".csv")
			writeTo(t, outside, e.readFile("ck_"+c.kind+".csv"))
			e.wait(`!!document.querySelector(` + jsString(act443Leaf(leaf)) + `)`)
			e.act421Hold()
			e.act355Pick(act443Leaf(leaf), outside)
			e.wait(`import("./picker.js").then((m) => !!m.pickPending())`)
			e.segIn(".kcrediting [data-crediting]", "Renewal rate", "Earned rate")
			e.segIn(".kcrediting [data-crediting]", "At issue rate for new business", "Declared")
			e.act378Release()
			e.act421Landed()
			men := e.act443Men()
			if got, _ := act443At(men, c.path).(map[string]any); !strings.Contains(fmt.Sprint(got["from_table"]), "late_"+c.kind) {
				t.Errorf("the file holds %s: %v, want the table picked", c.path, act443At(men, c.path))
			}
			if act443At(men, "renewal.earned_rate") == nil || act443At(men, "renewal.tenor") != nil || act443At(men, "issue.tenor") != nil {
				t.Errorf("the choices made are not in the file: %v", men)
			}
		})
	}
}

// A table on its way to the current credited rate while a scenario rate is
// chosen for it: the scenario stays, and the page says so.
func TestCreditingCurrentRateLatePick(t *testing.T) {
	l := act443Lines[0]
	e := act443Env(t, l, act443Rules["declared"])
	outside := filepath.Join(filepath.Dir(e.td), "late_rate.csv")
	writeTo(t, outside, e.readFile("ck_rate.csv"))
	const stub = `.kcrediting [data-part="stub"]`
	e.open("/product/fda/crediting")
	e.wait(`!!document.querySelector(` + jsString(stub+" .src") + `)`)
	e.act421Hold()
	e.act355Pick(stub, outside)
	e.wait(`import("./picker.js").then((m) => !!m.pickPending())`)
	e.srcPick(stub, "tenor:10y")
	e.act378Release()
	e.act421Landed()
	var said bool
	if e.js(`/was not used|was changed while your pick/.test(document.body.textContent)`, &said); !said {
		t.Error("the page does not say the pick was not used")
	}
	if msg := e.saveDocument(filepath.Join(e.td, l.file)); msg != "" {
		t.Fatalf("save: %s", msg)
	}
	if got := e.act443Read(l)["stub"]; act443At(e.act443Read(l), "stub.tenor") != "10y" || act443At(e.act443Read(l), "stub.rate") != nil {
		t.Errorf("the file holds stub: %v, want the 10y scenario rate", got)
	}
}

// What was picked and discarded is not offered again once the page is opened
// again; a change of section keeps it.
func TestCreditingDiscardedPickForgotten(t *testing.T) {
	for _, discard := range []bool{true, false} {
		t.Run(map[bool]string{true: "discarded", false: "another section"}[discard], func(t *testing.T) {
			l := act443Lines[0]
			e := act443Env(t, l, act443Rules["declared"])
			const spread = `.kcrediting [data-spread-of="renewal"]`
			e.open("/product/fda/crediting")
			e.wait(`!!document.querySelector('.kcrediting [data-rate-of="renewal"]')`)
			e.segIn(".kcrediting", "Renewal rate is", "Scenario")
			e.act443Pick(act443Field{spread, "renewal.spread"}, "table")
			e.segIn(".kcrediting", "Renewal rate is", "Declared")
			if discard {
				e.js(`(location.hash = "#/runs", true)`, nil)
				e.leaveBy("Discard")
				e.wait(`!document.querySelector(".kcrediting")`)
				e.js(`(location.hash = "#/product/fda/crediting", true)`, nil)
			} else {
				e.act421Section("lapse")
				e.act421Section("crediting")
			}
			e.wait(`!!document.querySelector('.kcrediting [data-rate-of="renewal"]')`)
			e.quietPage()
			e.segIn(".kcrediting", "Renewal rate is", "Scenario")
			e.wait(`!!document.querySelector(` + jsString(spread+" .num") + `)`)
			if got, want := e.act443Shown(spread), map[bool]string{true: "default ", false: "table ck_rate.csv"}[discard]; got != want {
				t.Errorf("the spread is %q, want %q", got, want)
			}
		})
	}
}
