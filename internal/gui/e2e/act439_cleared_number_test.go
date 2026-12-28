//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// act439Run runs a starter model's sensitivity and gives the text of each file
// it writes, by name.
func act439Run(t *testing.T, model, sens string) map[string]string {
	t.Helper()
	run := filepath.Join(model, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	var log bytes.Buffer
	o.Out, o.SensitivitiesRun, o.Log = t.TempDir(), []string{sens}, &log
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("the run: %v\n%s", err, log.String())
	}
	out := map[string]string{}
	root := filepath.Join(o.Out, "sensitivities", sens)
	filepath.Walk(root, func(p string, i os.FileInfo, err error) error {
		if err == nil && !i.IsDir() && filepath.Ext(p) == ".csv" {
			name, _ := filepath.Rel(root, p)
			out[name] = kb8Read(t, p)
		}
		return nil
	})
	if len(out) == 0 {
		t.Fatalf("the sensitivity wrote nothing:\n%s", log.String())
	}
	return out
}

func act439Differ(a, b map[string]string) (names []string) {
	for k, v := range a {
		if b[k] != v {
			names = append(names, k)
		}
	}
	return names
}

// ACT-439: a number a sensitivity gives over its base, saved, and then cleared,
// is blank: on the page before and after it is opened again, in the file, as
// the menu's Default writes it, and in the run. The save left the key out, so
// the run used the base's number under a page that said none.
func TestClearedNumberOverABase(t *testing.T) {
	const fixed = "format_version: 3\ninvestment_income: nier\nnier: 0.045\ninitial_surplus: 250000\n"
	for _, c := range []struct {
		name, req, file, route, key, typed string
		financials                         string // the model's, in place of its own
		want                               string // the key as the cleared file holds it
	}{
		{"a portfolio stress", `{name: "up", portfolios: ["starter"]}`, "starter_up.yaml", stressRoute("up", "starter", "class/bonds/expenses"), "investment_expense", "0.002", "", "~"},
		{"an every-portfolio stress", `{name: "up", all_portfolios: true}`, "all_portfolios_up.yaml", stressRoute("up", "", "class/bonds/expenses"), "investment_expense", "0.002", "", "~"},
		{"a strategy variant", `{name: "up", strategy_variant: true}`, "strategy_up.yaml", "/sensitivity/up/strategy?s=field-cash.minimum_pct", "cash.minimum_pct", "0.2", "", "~"},
		{"the statements' surplus", `{name: "up", financials: true}`, "financials_up.yaml", "/sensitivity/up/financials?s=field-initial_surplus", "initial_surplus", "100000", fixed, "~"},
		{"the statements' earned rate", `{name: "up", financials: true}`, "financials_up.yaml", "/sensitivity/up/financials?s=field-nier", "nier", "0.03", fixed, "0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, model := sn3aEnv(t, "alm")
			if c.financials != "" {
				writeTo(t, filepath.Join(model, "financials.yaml"), c.financials)
			}
			e.sn4Create(c.req)
			file := filepath.Join(model, "sens", c.file)
			untouched := kb8Read(t, file)
			atBase := act439Run(t, model, "up")
			line := "\n" + c.key + ": " + c.want + "\n"
			if block, k, ok := strings.Cut(c.key, "."); ok {
				line = "\n" + block + ": {" + k + ": " + c.want + "}\n"
			}
			writeTo(t, file, strings.TrimRight(untouched, "\n")+line)
			none := act439Run(t, model, "up")
			writeTo(t, file, untouched)
			if len(act439Differ(atBase, none)) == 0 {
				t.Fatal("blank runs as the base's: the fixture shows nothing")
			}

			sel := `[id="field-` + c.key + `"]`
			box := tbEl(sel + " .num input")
			e.coldOpen(c.route)
			e.wait(`!!document.querySelector(` + jsString(sel+" .num[data-source=base]") + `)`)
			e.sensPick(sel, "default")
			e.saveSens("Default picked")
			byDefault := kb8Read(t, file)
			e.sensPick(sel, "value")
			e.quietPage()
			e.tbKeys(box, c.typed)
			e.saveSens("a number typed")
			if !strings.Contains(kb8Read(t, file), ": "+c.typed) {
				t.Fatalf("%s typed:\n%s", c.typed, kb8Read(t, file))
			}
			e.reload()
			e.tbKeys(box, "")
			e.saveSens("the number cleared") // a blank stops no save
			held := kb8Read(t, file)
			if held != byDefault || !strings.Contains(held, ": "+c.want) {
				t.Errorf("cleared, the file holds\n%s\nand with Default picked\n%s", held, byDefault)
			}
			before := e.act439Look(sel)
			e.reload()
			after := e.act439Look(sel)
			if !before.blank() || !after.blank() && after.Box != c.want || before.Read != after.Read {
				t.Errorf("the page says %+v, and opened again %+v", before, after)
			}
			ran := act439Run(t, model, "up")
			if d := act439Differ(none, ran); len(d) > 0 {
				t.Errorf("the run is not the blank's (the base's: %v): %v differ", len(act439Differ(atBase, ran)) == 0, d)
			}
			// Value picked on the blank, and none typed: the box is empty until
			// something is typed, so the field stays blank (a base's one number
			// fills the box instead, and is then what is saved).
			e.sensPick(sel, "value")
			e.quietPage()
			picked := e.act439Look(sel)
			e.saveSens("Value picked on a blank")
			if ran := act439Run(t, model, "up"); picked.Box == "" || c.want != "~" { // (the statements' rate already holds its 0)
				if d := act439Differ(none, ran); kb8Read(t, file) != held || len(d) > 0 {
					t.Errorf("Value picked and none typed: the page %+v, the run is not the blank's in %v, the file\n%s", picked, d, kb8Read(t, file))
				}
			} else if d := act439Differ(atBase, ran); len(d) > 0 {
				t.Errorf("Value picked: the page %+v, the base's number, and the run is not the base's in %v, the file\n%s", picked, d, kb8Read(t, file))
			}
			if s := e.act439Look(sel); s.Source != "value" || s.Box != picked.Box {
				t.Errorf("Value picked and saved: the page %+v, before the save %+v", s, picked)
			}
			// Base again: the base's number, in the file, on the page and in the run.
			e.sensPick(sel, "base")
			e.js(`document.querySelector("dialog[open] .dfoot .primary")?.click()`, nil) // asked where a value is lost
			e.quietPage()
			e.saveSens("Base picked")
			e.reload()
			if s := e.act439Look(sel); s.Source != "base" || strings.Contains(kb8Read(t, file), c.key[strings.LastIndex(c.key, ".")+1:]+":") {
				t.Errorf("on Base again: the page %+v, the file\n%s", s, kb8Read(t, file))
			}
			if d := act439Differ(atBase, act439Run(t, model, "up")); len(d) > 0 {
				t.Errorf("on Base again, the run is not the base's: %v differ", d)
			}
			e.noErrors("a number cleared")
		})
	}
}

// act439Shown is a field on its page: its source, its box and the section's
// read-backs. A field not drawn (its feature off) has no source.
type act439Shown struct{ Source, Box, Read string }

// blank is a field on Default, or on Value with nothing in the box.
func (s act439Shown) blank() bool {
	return s.Source == "default" || s.Source == "value" && s.Box == ""
}

func (e *env) act439Look(sel string) (s act439Shown) {
	e.t.Helper()
	e.quietPage()
	e.js(`(() => { const n = document.querySelector(`+jsString(sel+" .num")+`), i = n && n.querySelector("input");
		return { Source: n ? n.dataset.source : "", Box: i ? i.value : "", Read: [...document.querySelectorAll("[data-readback-for], .readback")].map((r) => r.innerText).join(" / ") }; })()`, &s)
	return s
}

// One product's own earned rate cleared, of two the base gives: it earns the
// statements' rate, and the other keeps its own.
func TestClearedRateOfOneProduct(t *testing.T) {
	e, model := sn3aEnv(t, "alm")
	p := filepath.Join(model, "projection.yaml")
	head, tail, ok := strings.Cut(kb8Read(t, p), "lines_of_business:\n")
	line, rest, ok2 := strings.Cut(tail, "\nasset_portfolios:")
	if !ok || !ok2 {
		t.Fatal("fixture moved")
	}
	line = strings.TrimRight(line, "\n") + "\n"
	writeTo(t, p, head+"lines_of_business:\n"+line+strings.Replace(line, "name: fda", "name: fdb", 1)+"\nasset_portfolios:"+rest)
	writeTo(t, filepath.Join(model, "financials.yaml"), "format_version: 3\ninvestment_income: nier\nnier: 0.045\nnier_by_line: {fda: 0.04, fdb: 0.03}\n")
	e.sn4Create(`{name: "up", financials: true}`)
	file := filepath.Join(model, "sens", "financials_up.yaml")
	untouched := kb8Read(t, file)
	atBase := act439Run(t, model, "up")
	writeTo(t, file, untouched+"nier_by_line: {fda: 0.045}\n")
	want := act439Run(t, model, "up")
	writeTo(t, file, untouched)
	const sel = "[data-by-line] [data-part='fda']"
	e.coldOpen("/sensitivity/up/financials")
	e.wait(`!!document.querySelector("` + sel + ` .num[data-source=base]")`)
	e.sensPick(sel, "value")
	e.quietPage()
	e.tbKeys(tbEl(sel+" .num input"), "0.02")
	e.saveSens("a rate typed")
	e.reload()
	e.tbKeys(tbEl(sel+" .num input"), "")
	e.saveSens("the rate cleared")
	before := e.act439Look(sel)
	e.reload()
	after := e.act439Look(sel)
	ran := act439Run(t, model, "up")
	if !before.blank() || !after.blank() || len(act439Differ(want, ran)) > 0 || len(act439Differ(atBase, ran)) == 0 {
		t.Errorf("the page %+v, opened again %+v; the run differs from the statements' rate: %v, from the base's: %v; the file\n%s", before, after, act439Differ(want, ran), act439Differ(atBase, ran), kb8Read(t, file))
	}
	e.noErrors("one product's rate")
}

// The fields with a blank meaning that hold no number (a table, the sale
// priority's rules), cleared over a base that gives them: ~ in the file, blank
// opened again, and the run is the one without them.
func TestClearedTableAndRulesOverABase(t *testing.T) {
	for _, c := range []struct{ name, kind, req, file, key string }{
		{"a stress's sale priority", "portfolio_stress", `{name: "up", portfolios: ["coverage"]}`, "coverage_up.yaml", "sale_priority"},
		{"an every-portfolio stress's", "portfolio_stress", `{name: "up", all_portfolios: true}`, "all_portfolios_up.yaml", "sale_priority"},
		{"a strategy's sale priority", "strategy", `{name: "up", strategy_variant: true, all_portfolios: true}`, "strategy_up.yaml", "bought_assets.sale_priority"},
		{"a strategy's later spreads", "strategy", `{name: "up", strategy_variant: true}`, "strategy_up.yaml", "spreads.long_term_table"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, model := sn3aEnv(t, "assets_coverage", c.req)
			// A run takes a priority from both the portfolio and the strategy, or
			// from neither: a stress runs with no strategy, and the strategy's
			// variant beside a stress that gives none.
			if run := filepath.Join(model, "e2e_run.yaml"); c.kind == "portfolio_stress" {
				writeTo(t, run, regexp.MustCompile(`(?m)^strategy:.*$`).ReplaceAllString(kb8Read(t, run), "strategy: none"))
			} else if c.key == "bought_assets.sale_priority" {
				other := filepath.Join(model, "sens", "all_portfolios_up.yaml")
				writeTo(t, other, kb8Read(t, other)+"\nsale_priority: ~\n")
			}
			file := filepath.Join(model, "sens", c.file)
			save := func(values string) (r struct {
				Saved  bool
				Errors []string
			}) {
				every := c.file == "all_portfolios_up.yaml"
				get := `api.doc("` + c.kind + `", path, "", true)`
				if every {
					get = `api.allLinesDoc(path, true, "portfolio_stress")`
				}
				e.js(`(async () => { const { api } = await import("./api.js"); const path = `+jsString(file)+`; const d = await `+get+`;
					const r = await api.saveDoc({ kind: "`+c.kind+`", path, ...(d.extends_path ? { extends: d.extends_path } : { all_lines: true }), operators: {}, values: { ...d.values, "`+c.key+`": null }, overrides: `+values+` });
					return { Saved: !!r.saved, Errors: r.errors || [] }; })()`, &r)
				return r
			}
			if c.key == "spreads.long_term_table" { // the fixture's strategy gives none
				p := filepath.Join(model, "strategies", "coverage_fixed.yaml")
				text := strings.Replace(kb8Read(t, p), "spreads: {table: ../assets/spreads.csv}", "spreads: {table: ../assets/spreads.csv, long_term_table: ../assets/spreads.csv, grade_months: 12}", 1)
				if !strings.Contains(text, "long_term_table") {
					t.Fatal("fixture moved")
				}
				writeTo(t, p, text)
			}
			before := kb8Read(t, file)
			if r := save(`["` + c.key + `"]`); !r.Saved {
				t.Fatalf("a blank stopped the save: %q", r.Errors)
			}
			if got := kb8Read(t, file); !strings.Contains(got, c.key[strings.LastIndex(c.key, ".")+1:]+": ~") {
				t.Errorf("cleared, the file holds\n%s", got)
			}
			act439Run(t, model, "up")
			if r := save(`[]`); !r.Saved || kb8Read(t, file) != before {
				t.Errorf("on Base again: %q, the file\n%s", r.Errors, kb8Read(t, file))
			}
		})
	}
}
