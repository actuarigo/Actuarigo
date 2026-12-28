//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/goccy/go-yaml"
)

// act443Line is a line whose Crediting page is walked: its files, and its
// crediting rules in them (the block and the key).
type act443Line struct {
	line, inforce, layout, file, block, key string
}

var act443Lines = []act443Line{
	{"fda", "modelpoints_fda.csv", "inforce/actuarigo_fda.yaml", "liability_assumptions_fda.yaml", "account_value", "crediting"},
	{"ul", "modelpoints_ul.csv", "inforce/actuarigo_ul.yaml", "liability_assumptions_ul.yaml", "universal_life", "crediting"},
	{"iswl", "modelpoints_iswl.csv", "inforce/actuarigo_iswl.yaml", "liability_assumptions_iswl.yaml", "interest_sensitive_whole_life", "accumulation_rate"},
}

// act443Rules are the rules the page is opened on, one per choice of a
// rate, so that every number the page draws is drawn in one of them.
var act443Rules = map[string]string{
	"scenario": `{guarantee_months: 12, stub: {tenor: 5y, scalar: 1.1, spread: -0.002}, issue: {tenor: 10y, scalar: 0.9, spread: -0.005}, renewal: {tenor: 5y, scalar: 1.2, spread: -0.01}, floor: 0.001, ceiling: 0.2}`,
	"earned":   `{guarantee_months: 12, stub: {rate: 0.0425}, issue: {earned_rate: portfolio, scalar: 0.9, spread: -0.005}, renewal: {earned_rate: {portfolio: ALL, income: gross}, scalar: 1.2, spread: -0.01}, floor: 0.001, ceiling: 0.2}`,
	"declared": `{guarantee_months: 12, stub: {rate: 0.0425}, issue: {rate: 0.045}, renewal: {rate: 0.03}, floor: 0.001}`,
}

// act443Numbers are the number each source gives every policy, by the kind
// of number: the same for all, so a run on the source is the run on it typed.
var act443Numbers = map[string]float64{"rate": 0.015, "months": 24, "scale": 0.5}

// act443Field is a number of the page: its row, and its place in the rules.
type act443Field struct{ Sel, Path string }

func (f act443Field) kind() string {
	switch {
	case f.Path == "guarantee_months":
		return "months"
	case strings.HasSuffix(f.Path, ".scalar"):
		return "scale"
	}
	return "rate"
}

// act443Env is the model with the line's in-force file given a column of
// each kind of number, a table of each beside the assumptions, and the
// line's crediting rules set to rules.
func act443Env(t *testing.T, l act443Line, rules string) *env {
	t.Helper()
	e := newEnvWith(t, strings.Replace(e2eProjection, "horizon_years: 50", "horizon_years: 4", 1))
	kinds := slices.Sorted(maps.Keys(act443Numbers))
	rows, err := csv.NewReader(strings.NewReader(e.readFile(l.inforce))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	decl := "\nattributes:\n"
	for _, k := range kinds {
		n := fmt.Sprint(act443Numbers[k])
		for i := range rows {
			rows[i] = append(rows[i], map[bool]string{true: "ck_" + k, false: n}[i == 0])
		}
		decl += "  ck_" + k + ": {column: ck_" + k + "}\n"
		e.policyWrite("ck_"+k+".csv", "sex,value\nM,"+n+"\nF,"+n+"\n")
	}
	var b strings.Builder
	if err := csv.NewWriter(&b).WriteAll(rows); err != nil {
		t.Fatal(err)
	}
	e.policyWrite(l.inforce, b.String())
	layout := e.readFile(l.layout)
	if strings.Contains(layout, "\nattributes:\n") {
		layout = strings.Replace(layout, "\nattributes:\n", decl, 1)
	} else {
		layout = strings.Replace(layout, "\nfields:\n", decl+"\nfields:\n", 1)
	}
	e.policyWrite(l.layout, layout)
	var r map[string]any
	if err := yaml.Unmarshal([]byte(rules), &r); err != nil {
		t.Fatal(err)
	}
	e.act443Write(l, r)
	return e
}

// act443Read is the line's crediting rules as its file has them.
func (e *env) act443Read(l act443Line) map[string]any {
	e.t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(e.readFile(l.file)), &doc); err != nil {
		e.t.Fatal(err)
	}
	rules, ok := doc[l.block].(map[string]any)[l.key].(map[string]any)
	if !ok {
		e.t.Fatalf("%s: %s.%s is not one block", l.file, l.block, l.key)
	}
	return rules
}

// act443Write sets the line's crediting rules in its file.
func (e *env) act443Write(l act443Line, rules map[string]any) {
	e.t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(e.readFile(l.file)), &doc); err != nil {
		e.t.Fatal(err)
	}
	block := doc[l.block].(map[string]any)
	block[l.key] = rules
	if block["increase"] == "paid_up_additions" { // (its floor would be the guaranteed rate only)
		block["increase"] = "credited_to_fund"
	}
	raw, err := yaml.Marshal(doc)
	if err != nil {
		e.t.Fatal(err)
	}
	e.policyWrite(l.file, string(raw))
}

// act443At is the rules' value at path (renewal.spread); nil for none.
func act443At(rules map[string]any, path string) any {
	head, rest, deeper := strings.Cut(path, ".")
	if !deeper {
		return rules[head]
	}
	m, _ := rules[head].(map[string]any)
	return act443At(m, rest)
}

// act443Typed is the rules with each number read per policy typed.
func act443Typed(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	for _, k := range []string{"from_table", "from_inforce"} {
		if s, ok := m[k].(string); ok {
			return act443Numbers[strings.TrimSuffix(strings.TrimPrefix(s, "ck_"), ".csv")]
		}
	}
	out := map[string]any{}
	for k, x := range m {
		out[k] = act443Typed(x)
	}
	return out
}

// act443Run projects the line and gives its result files, by name, without
// the assumption file's own hash.
func (e *env) act443Run(l act443Line) (map[string]string, error) {
	e.t.Helper()
	out := e.t.TempDir()
	err := runner.Run(context.Background(), runner.Options{Projection: filepath.Join(e.td, "e2e_projection.yaml"), Lines: l.line, Nonforfeiture: "none", Financials: "none", Out: out, Workers: 2, Batch: 100})
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	err = filepath.WalkDir(filepath.Join(out, l.line), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".csv" {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rows, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
		if err != nil {
			return err
		}
		if j := slices.Index(rows[0], "basis_sha256"); j >= 0 {
			for i := range rows {
				rows[i] = slices.Delete(rows[i], j, j+1)
			}
		}
		var b strings.Builder
		err = csv.NewWriter(&b).WriteAll(rows)
		files[d.Name()] = b.String()
		return err
	})
	if err == nil && len(files) == 0 {
		err = fmt.Errorf("no result files in %s", out)
	}
	return files, err
}

// act443Fields are the numbers the page draws, each with its source menu.
func (e *env) act443Fields() []act443Field {
	e.t.Helper()
	var out []act443Field
	e.js(`[...document.querySelectorAll(".kcrediting .row")].filter((r) => r.querySelector(":scope > .num button.src")).map((r) => {
		for (const [a, part] of [["data-rate-of", "rate"], ["data-scalar-of", "scalar"], ["data-spread-of", "spread"]]) if (r.hasAttribute(a)) return {Sel: ".kcrediting [" + a + '="' + r.getAttribute(a) + '"]', Path: r.getAttribute(a) + "." + part};
		const p = r.getAttribute("data-part") || r.closest("[data-part]")?.dataset.part;
		return {Sel: '.kcrediting [data-part="' + p + '"]', Path: p === "stub" ? "stub.rate" : p || "?"};
	})`, &out)
	return out
}

// act443Shown is a field as the page shows it: its source and its text.
func (e *env) act443Shown(sel string) string {
	e.t.Helper()
	var s string
	e.js(`(() => { const n = document.querySelector(`+jsString(sel+" .num")+`); return n ? n.dataset.source + " " + ((n.querySelector("input") || {}).value ?? n.querySelector(".txt")?.textContent ?? "") : "not drawn"; })()`, &s)
	return s
}

// act443Pick picks the source for the field, and gives how the page must
// show it and what the file must hold.
func (e *env) act443Pick(f act443Field, source string) (shown string, held any) {
	e.t.Helper()
	name := "ck_" + f.kind()
	switch source {
	case "table":
		e.srcTable(f.Sel, filepath.Join(e.td, name+".csv"))
		shown, held = "table "+name+".csv", map[string]any{"from_table": name + ".csv"}
	case "column":
		e.srcColumn(f.Sel, name)
		shown, held = "inforce "+name, map[string]any{"from_inforce": name}
	case "default":
		e.srcPick(f.Sel, "default")
		shown = "default "
	}
	e.act421Landed()
	return shown, held
}

// Every number of the Crediting page from every source its menu offers, for
// each choice of a rate: the page shows what was picked at once, after Save
// and opened again; the file holds it; and a run is the run on the same
// numbers typed (ACT-443: a picked Spread was saved as 0, and a picked table
// was not shown until saved).
func TestCreditingSourcesAreKept(t *testing.T) {
	for _, l := range act443Lines {
		for _, choice := range slices.Sorted(maps.Keys(act443Rules)) {
			for _, source := range []string{"table", "column", "default"} {
				t.Run(l.line+"/"+choice+"/"+source, func(t *testing.T) { act443Case(t, l, choice, source) })
			}
		}
	}
}

func act443Case(t *testing.T, l act443Line, choice, source string) {
	e := act443Env(t, l, act443Rules[choice])
	before, err := e.act443Run(l)
	if err != nil && choice != "earned" {
		t.Fatal(err)
	}
	route := "/product/" + l.line + "/crediting"
	e.open(route)
	e.wait(`!!document.querySelector(".kcrediting [data-part=floor] .src")`)
	fields := e.act443Fields()
	fields = slices.DeleteFunc(fields, func(f act443Field) bool {
		// Another source for the current rate takes its tenor's place, its
		// spread with it; its column is mapped in the in-force format
		// (TestCreditingCurrentFromInforce).
		// The at-issue rate's Default is the renewal rate's: no rate of its
		// own, the row gone once saved.
		return f.Path == "stub.rate" && (choice == "scenario" || source == "column") || f.Path == "issue.rate" && source == "default"
	})
	want := map[string]int{"scenario": 7, "earned": 7, "declared": 4}[choice]
	if source == "default" {
		want--
	}
	if len(fields) < want {
		t.Fatalf("%d numbers drawn, want %d at least: %v", len(fields), want, fields)
	}
	shown, held := map[string]string{}, map[string]any{}
	for _, f := range fields {
		var offered bool
		e.clickSel(f.Sel + " .src")
		entry := map[string]string{"table": "drawer", "column": "", "default": "default"}[source]
		e.wait(`!!document.querySelector(".kmenu button")`)
		e.js(`[...document.querySelectorAll(".kmenu button:not(:disabled)")].some((b) => b.dataset.value === `+jsString(entry)+` || !`+jsString(entry)+` && b.textContent.startsWith("In-force"))`, &offered)
		e.js(`(document.querySelector(".kmenu").dispatchEvent(new KeyboardEvent("keydown", {key: "Escape", bubbles: true})), true)`, nil)
		if !offered {
			t.Logf("%s: %s is not offered", f.Path, source)
			continue
		}
		shown[f.Path], held[f.Path] = e.act443Pick(f, source)
		if got := e.act443Shown(f.Sel); got != shown[f.Path] {
			t.Errorf("%s, %s picked: the page shows %q, want %q", f.Path, source, got, shown[f.Path])
		}
	}
	page := e.act421Page()
	if msg := e.saveDocument(filepath.Join(e.td, l.file)); msg != "" {
		t.Fatalf("save: %s", msg)
	}
	check := func(when string) {
		for _, f := range fields {
			if w, ok := shown[f.Path]; ok {
				if got := e.act443Shown(f.Sel); got != w {
					t.Errorf("%s, %s: the page shows %q, want %q", f.Path, when, got, w)
				}
			}
		}
		if got := e.act421Page(); !slices.Equal(got, page) {
			t.Errorf("%s: the page shows\n%q, before Save\n%q", when, got, page)
		}
	}
	check("after Save")
	rules := e.act443Read(l)
	for path, w := range held {
		if path == "guaranteed_rate" {
			var doc map[string]any
			if err := yaml.Unmarshal([]byte(e.readFile(l.file)), &doc); err != nil {
				t.Fatal(err)
			}
			rules = maps.Clone(rules)
			rules[path] = doc[l.block].(map[string]any)[path]
		}
		if got := act443At(rules, path); fmt.Sprint(got) != fmt.Sprint(w) {
			t.Errorf("%s: the file holds %v, want %v", path, got, w)
		}
	}
	e.reload()
	e.wait(`!!document.querySelector(".kcrediting [data-part=floor] .src")`)
	e.act421Landed()
	check("opened again")
	if choice == "earned" { // (a portfolio's earned rate: the line alone has none to run on)
		return
	}
	got, err := e.act443Run(l)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if maps.Equal(got, before) {
		t.Error("the run is the one before the picks")
	}
	if source == "default" {
		return
	}
	e.act443Write(l, act443Typed(e.act443Read(l)).(map[string]any))
	typed, err := e.act443Run(l)
	if err != nil {
		t.Fatalf("run on the numbers typed: %v", err)
	}
	for name, w := range typed {
		if got[name] != w {
			a, b := strings.Split(got[name], "\n"), strings.Split(w, "\n")
			i := 0
			for i < min(len(a), len(b))-1 && a[i] == b[i] {
				i++
			}
			t.Errorf("%s differs from the run on the same numbers typed, first at\n%s\ntyped\n%s", name, a[i], b[i])
		}
	}
}

// Varies by… after numbers were picked from tables: each rule's rows name
// the table, and the file has it in every rule (a block's spread was 0).
func TestCreditingRulesKeepSources(t *testing.T) {
	l := act443Lines[0]
	e := act443Env(t, l, act443Rules["scenario"])
	e.open("/product/fda/crediting")
	e.wait(`!!document.querySelector(".kcrediting [data-part=floor] .src")`)
	for _, f := range e.act443Fields() {
		if f.Path != "stub.rate" {
			e.act443Pick(f, "table")
		}
	}
	e.srcPick(`.kcrediting [data-spread-of="renewal"]`, "more:Varies by…")
	e.wait(`!!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
	e.clickSel(`.kmenu button[data-value="dim:sex"]`)
	e.wait(`document.querySelector(".kcrediting").dataset.view === "rules"`)
	e.quietPage()
	var bad []string
	e.js(`[...document.querySelectorAll(".kcrediting input")].filter((i) => /object/.test(i.value)).map((i) => i.getAttribute("aria-label"))`, &bad)
	if len(bad) > 0 {
		t.Errorf("not a value: %q", bad)
	}
	page := e.act421Page()
	for name, want := range map[string]int{"Renewal rate: spread": 2, "At issue rate for new business: spread": 2, "Current (stub) rate: spread": 2, "Ceiling": 2, "Guaranteed minimum": 2} {
		if n := len(slices.DeleteFunc(slices.Clone(page), func(s string) bool { return s != name+" [table] ck_rate.csv" })); n != want {
			t.Errorf("%s: %d rules show the table, want %d: %q", name, n, want, page)
		}
	}
	if msg := e.saveDocument(filepath.Join(e.td, l.file)); msg != "" {
		t.Fatalf("save: %s", msg)
	}
	if n := strings.Count(e.readFile(l.file), "spread: {from_table: ck_rate.csv}"); n != 6 {
		t.Errorf("%d spreads on the table in the file, want 6 (three in each of two rules)", n)
	}
}

// Another tenor for the current rate keeps its spread's table.
func TestCreditingTenorKeepsSpread(t *testing.T) {
	l := act443Lines[0]
	e := act443Env(t, l, act443Rules["scenario"])
	e.open("/product/fda/crediting")
	e.wait(`!!document.querySelector(".kcrediting [data-spread-of=stub] .src")`)
	f := act443Field{`.kcrediting [data-spread-of="stub"]`, "stub.spread"}
	shown, held := e.act443Pick(f, "table")
	e.srcPick(`.kcrediting [data-part="stub"]`, "tenor:10y")
	e.quietPage()
	if got := e.act443Shown(f.Sel); got != shown {
		t.Errorf("the page shows %q, want %q", got, shown)
	}
	if msg := e.saveDocument(filepath.Join(e.td, l.file)); msg != "" {
		t.Fatalf("save: %s", msg)
	}
	rules := e.act443Read(l)
	if got := act443At(rules, "stub.spread"); fmt.Sprint(got) != fmt.Sprint(held) || act443At(rules, "stub.tenor") != "10y" {
		t.Errorf("the file holds %v", rules["stub"])
	}
}

// On a sensitivity's page: a Spread picked from a table is the
// sensitivity's, and Default (0) is not the base's -0.01 again.
func TestCreditingSpreadOnSensitivity(t *testing.T) {
	const spread = `[data-spread-of="renewal"]`
	for source, want := range map[string]string{"table": "table ../spread.csv", "default": "default "} {
		t.Run(source, func(t *testing.T) {
			e, model := sn2aEnv(t)
			file := filepath.Join(model, "sens", "fda_lapse_fda.yaml")
			if err := os.WriteFile(filepath.Join(model, "spread.csv"), []byte("sex,value\nM,0.004\nF,0.004\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			open := func() {
				e.open("/sensitivities/all")
				e.open(sensRoute("lapse_fda", "fda", "crediting"))
				e.wait(`!!document.querySelector(` + jsString(spread+" .num") + `)`)
			}
			open()
			if source == "table" {
				e.srcTable(spread, filepath.Join(model, "spread.csv"))
				e.act421Landed()
			} else {
				e.sensPick(spread, "default")
			}
			if got := e.act443Shown(spread); got != want {
				t.Errorf("before Save: the page shows %q, want %q", got, want)
			}
			if msg := e.saveDocument(file); msg != "" {
				t.Fatalf("save: %s", msg)
			}
			open()
			if got := e.act443Shown(spread); got != want {
				t.Errorf("opened again: the page shows %q, want %q; the file:\n%s", got, want, sensKeys(t, file))
			}
			rates, err := scenarios.LoadInterestRates(filepath.Join(model, "assets", "interest_scenarios.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			b, err := assumptions.LoadBasisWith(file, assumptions.LoadOptions{InterestRates: &rates})
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			c, err := b.AccountValue.Crediting.For(assumptions.Policy{Sex: assumptions.Male})
			if err != nil {
				t.Fatal(err)
			}
			if w := map[string]float64{"table": 0.004, "default": 0}[source]; c.Renewal.Spread != w || c.Renewal.Tenor != "5y" {
				t.Errorf("the run reads %+v, want the spread %v; the file:\n%s", c.Renewal, w, sensKeys(t, file))
			}
		})
	}
}

// The earned rate by product takes a number per product and nothing else:
// its menu offers no table, column or rules.
func TestEarnedRateByProductTakesNumbers(t *testing.T) {
	e, model := sn3aEnv(t, "alm", `{name: "nier_down", financials: true}`)
	fin := filepath.Join(model, "financials.yaml")
	raw, err := os.ReadFile(fin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fin, []byte(strings.Replace(string(raw), "investment_income: asset_portfolio", "investment_income: nier\nnier: 0.045\nnier_by_line: {fda: 0.03}", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	const fda = `[data-by-line] [data-part="fda"]`
	e.open("/sensitivity/nier_down/financials")
	e.wait(`!!document.querySelector(` + jsString(fda+" .num") + `)`)
	if got, want := e.sensMenu(fda), []string{"Base✓", "—", "Default", "Value"}; !slices.Equal(got, want) {
		t.Errorf("the menu offers %q, want %q", got, want)
	}
}

// A strategy's shares by bond, on a sensitivity's page, the same.
func TestStrategySharesTakeNumbers(t *testing.T) {
	e, _ := sn3aEnv(t, "assets_coverage", `{name: "up", strategy_variant: true}`)
	e.open("/sensitivity/up/strategy/buys")
	const bond = `[data-by-line] [data-part="corp_a_10y"]`
	e.wait(`!!document.querySelector(` + jsString(bond+" .num") + `)`)
	if got, want := e.sensMenu(bond), []string{"Base✓", "—", "Default", "Value"}; !slices.Equal(got, want) {
		t.Errorf("the menu offers %q, want %q", got, want)
	}
}

// A pick on its way while the choice beside it is changed: the choice stays,
// and the pick is in its input, or, its own rate on another choice now, is
// said not to be used; what the page shows is what is saved.
func TestCreditingChoiceWithPickPending(t *testing.T) {
	l := act443Lines[0]
	const renewal, issue = "Renewal rate is", "At-issue rate for new sales"
	for _, f := range []act443Field{
		{`.kcrediting [data-part="guarantee_months"]`, "guarantee_months"},
		{`.kcrediting [data-spread-of="stub"]`, "stub.spread"},
		{`.kcrediting [data-scalar-of="renewal"]`, "renewal.scalar"},
		{`.kcrediting [data-spread-of="renewal"]`, "renewal.spread"},
		{`.kcrediting [data-part="floor"]`, "floor"},
		{`.kcrediting [data-part="ceiling"]`, "ceiling"},
		{`.kcrediting [data-spread-of="issue"]`, "issue.spread"},
	} {
		for _, c := range []struct{ group, option, own string }{
			{renewal, "Maintain current", "renewal."},
			{renewal, "Earned rate", "renewal."},
			{issue, "Earned rate", "issue."},
			{"", "Varies by…", ""},
		} {
			t.Run(f.Path+"/"+c.group+" "+c.option, func(t *testing.T) {
				e := act443Env(t, l, act443Rules["scenario"])
				name := "ck_" + f.kind() + ".csv"
				outside := filepath.Join(filepath.Dir(e.td), "late_"+name)
				writeTo(t, outside, e.readFile(name))
				e.open("/product/fda/crediting")
				e.wait(`!!document.querySelector(` + jsString(f.Sel+" .src") + `)`)
				e.act421Hold()
				e.act355Pick(f.Sel, outside)
				e.wait(`!document.querySelector("dialog[open]")`)
				lost := c.own == "" || strings.HasPrefix(f.Path, c.own)
				if c.own == "" {
					e.srcPick(`.kcrediting [data-spread-of="stub"]`, "more:Varies by…")
					e.wait(`!!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
					e.clickSel(`.kmenu button[data-value="dim:sex"]`)
					e.wait(`document.querySelector(".kcrediting").dataset.view === "rules"`)
				} else {
					e.segIn(".kcrediting", c.group, c.option)
				}
				e.act378Release()
				e.act421Landed()
				var said bool
				e.js(`/was not used|was changed while your pick/.test(document.body.textContent)`, &said)
				if said != lost {
					t.Errorf("the page says the pick was not used: %v, want %v", said, lost)
				}
				if c.own != "" {
					var on string
					e.js(`document.querySelector(".kcrediting [role=radiogroup][aria-label="+JSON.stringify(`+jsString(c.group)+`)+"] input:checked")?.closest("label")?.textContent || document.querySelector(".kcrediting [role=radiogroup][aria-label="+JSON.stringify(`+jsString(c.group)+`)+"] label.on")?.textContent || ""`, &on)
					if on != "" && on != c.option {
						t.Errorf("%s: %q, want %q", c.group, on, c.option)
					}
				}
				if got := e.act443Shown(f.Sel); !lost && !strings.Contains(got, "late_"+name) {
					t.Errorf("the page shows %q, want the table picked", got)
				}
				if c.own == "" { // (nothing changed until a rule does: nothing to save)
					if got := e.readFile(l.file); strings.Contains(got, "late_") {
						t.Error("the pick is in the file")
					}
					return
				}
				page := e.act421Page()
				if msg := e.saveDocument(filepath.Join(e.td, l.file)); msg != "" {
					t.Fatalf("save: %s", msg)
				}
				if got := strings.Contains(e.readFile(l.file), "late_"+name); got == lost {
					t.Errorf("the file has the table picked: %v, want %v", got, !lost)
				}
				e.reload()
				e.wait(`!!document.querySelector(".kcrediting [data-part=floor] .src")`)
				e.act421Landed()
				if got := e.act421Page(); !slices.Equal(got, page) {
					t.Errorf("opened again: the page shows\n%q, before Save\n%q", got, page)
				}
			})
		}
	}
}
