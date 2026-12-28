//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

const (
	act458Term   = "liability_assumptions_term.yaml"
	act458Scalar = `[id="field-lapse.scalar"]`
	act458Mapped = "This value reads a table through a column mapping; it cannot be varied here. Edit the file, or give the mapping's column the field's own name."
)

// act458Write writes the term line's file with its lapse scalar as text, or
// over a base file whose scalar is base.
func act458Write(t *testing.T, e *env, base, text string) {
	t.Helper()
	with := func(s string) string {
		out := strings.Replace(e.readFile(act458Term), "\nlapse:\n", "\nlapse:\n  scalar: "+s+"\n", 1)
		if !strings.Contains(out, "scalar: "+s) {
			t.Fatal("the term file is not as the test expects")
		}
		return out
	}
	for name, table := range map[string]string{"bysex.csv": "gender,value\nM,0.7\nF,0.6\n", "byplan.csv": "plan,value\nM,0.7\nF,0.6\n",
		"plain.csv": "sex,value\nM,0.7\nF,0.6\n", "ages.csv": "sex,issue_age,value\nM,0,0.7\nM,99,0.9\nF,0,0.6\nF,99,0.8\n"} {
		writeTo(t, filepath.Join(e.td, name), table)
	}
	if base == "" {
		writeTo(t, filepath.Join(e.td, act458Term), with(text))
		return
	}
	writeTo(t, filepath.Join(e.td, "act458_common.yaml"), with(base))
	writeTo(t, filepath.Join(e.td, act458Term), "extends: act458_common.yaml\nformat_version: 2\n\nlapse:\n  scalar: "+text+"\n")
}

// act458Vary opens Varies by… Sex on the lapse scalar and types the male
// row, and Any other's when given.
func act458Vary(e *env, male, other string) {
	e.t.Helper()
	e.wait(`!!document.querySelector('` + act458Scalar + ` .src')`)
	e.srcPick(act458Scalar, "more:Varies by…")
	row := act458Scalar + ` [data-branch="male"]`
	e.wait(`!!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
	e.clickSel(`.kmenu button[data-value="dim:sex"]`)
	e.wait(`!!document.querySelector('` + row + `')`)
	for sel, text := range map[string]string{row: male, act458Scalar + " [data-branch-rest]": other} {
		if text == "" {
			continue
		}
		e.sensPick(sel, "value")
		e.wait(`!!document.querySelector('` + sel + ` input')`)
		e.typeIn(sel+" input", text)
	}
}

// act458Run is the term line's aggregate cash flows run on the file at path.
func act458Run(t *testing.T, td, path string) string {
	t.Helper()
	proj := filepath.Join(td, "act458_projection.yaml")
	writeTo(t, proj, "valuation_date: 2026-01-31\nhorizon_years: 30\ntime_step: monthly\nscenarios: {interest: interest_scenarios.yaml, run: 1}\nlines_of_business:\n"+
		"  - {name: term, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: "+path+"}\n")
	out := t.TempDir()
	if err := runner.Run(context.Background(), runner.Options{Projection: proj, Out: out, Nonforfeiture: "none", Financials: "none", Workers: 2, Log: io.Discard}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "term", "aggregate_cashflows.csv"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A sensitivity over a product whose lapse scalar is a table scaled by 3:
// Varies by Sex, the male row typed. The females stay on the product's
// scaled table, in the file and in the run (ACT-458: they ran on the table
// unscaled, total premiums 9,732,032.79 for 8,894,069.11, and nothing said
// so).
func TestVariesByKeepsBaseScale(t *testing.T) {
	for name, other := range map[string]string{"one row typed": "", "any other typed": "1.2"} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			act458Write(t, e, "{from_table: plain.csv}", "{times: 3}")
			file := e.sensFile("act458", act458Term)
			e.openSens("act458", "term", file, "lapse")
			act458Vary(e, "1.5", other)
			var saved bool
			e.js(saveClick, &saved)
			got := act458Run(t, e.td, "sens/act458.yaml")
			byHand := func(rules string) string {
				writeTo(t, filepath.Join(e.td, "act458_by_hand.yaml"), "extends: "+act458Term+"\nformat_version: 2\n\nlapse:\n  scalar: "+rules+"\n")
				return act458Run(t, e.td, "act458_by_hand.yaml")
			}
			if byHand("[{sex: male, value: 1.5}, {value: 0.6}]") == byHand("[{sex: male, value: 1.5}, {value: 1.8}]") {
				t.Fatal("the scale moves no result: the test shows nothing")
			}
			if want := byHand("[{sex: male, value: 1.5}, {value: 1.8}]"); !saved || got != want {
				t.Errorf("saved %v (%s): the run is not the one with the females at 0.6 × 3:\n%s", saved, e.banners(), e.readFile("sens/act458.yaml"))
			}
			e.noErrors("lapse")
		})
	}
}

// Every key the loader takes on a table's or a column's read is the
// product's still, on the row left on Base, after another row is typed; or
// (columns, which a rule's own table does not take) the page refuses to
// vary the value. The keys are the loader's own list, from its message.
func TestVariesByKeepsEveryReadKey(t *testing.T) {
	keysOf := func(read string) []string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "keys.yaml")
		writeTo(t, p, "format_version: 2\nlapse:\n  scalar: "+strings.TrimSuffix(read, "}")+", act458_no_key: 1}\n")
		_, err := assumptions.LoadBasis(p)
		m := regexp.MustCompile(`\(the keys are ([a-z_, ]+)`).FindStringSubmatch(fmt.Sprint(err))
		if m == nil {
			t.Fatalf("the loader does not list the keys of a read: %v", err)
		}
		return append(regexp.MustCompile(`[a-z]+_[a-z_]+|between|columns|codes|default`).FindAllString(m[1], -1), yamlx.ApplyKey)
	}
	for _, r := range []struct {
		name, read string
		with       map[string]string // each key the loader lists, as given
	}{
		{"table", "{from_table: ages.csv}", map[string]string{"from_table": "", "columns": "{gender: sex}", "between": "interpolate", "past_last_row": "hold", "past_last_column": "hold", "apply": "{times: 3}"}},
		{"column", "{from_inforce: face}", map[string]string{"from_inforce": "", "codes": "-", "default": "0.5", "apply": "{times: 0.00001}"}},
	} {
		for _, key := range keysOf(r.read) {
			value, ok := r.with[key]
			if !ok {
				t.Errorf("%s: the loader takes %s, which this test has no case for", r.name, key)
			}
			if value == "" || value == "-" { // the file or column itself; codes are rules of their own
				continue
			}
			t.Run(r.name+" "+key, func(t *testing.T) {
				e := newEnv(t)
				switch key {
				case yamlx.ApplyKey:
					act458Write(t, e, r.read, value)
				case "columns":
					act458Write(t, e, "", "{from_table: bysex.csv, columns: "+value+"}")
				default:
					act458Write(t, e, "", strings.TrimSuffix(r.read, "}")+", "+key+": "+value+"}")
				}
				file := e.sensFile("act458", act458Term)
				e.openSens("act458", "term", file, "lapse")
				if key == "columns" {
					e.act458Refused(func() { e.srcPick(act458Scalar, "more:Varies by…") }, "sens/act458.yaml")
					return
				}
				act458Vary(e, "1.5", "")
				var saved bool
				e.js(saveClick, &saved)
				opts := assumptions.Options(nil)
				base, _, _, err := yamlx.LoadMergedWith(filepath.Join(e.td, act458Term), opts)
				if err != nil {
					t.Fatal(err)
				}
				got, _, _, err := yamlx.LoadMergedWith(file, opts)
				if err != nil || !saved {
					t.Fatalf("saved %v, %v (%s)", saved, err, e.banners())
				}
				want := base.At("lapse.scalar").Get(key)
				rules := got.At("lapse.scalar").Items
				if want == nil || len(rules) < 2 {
					t.Fatalf("the product gives no %s, or %d rules saved", key, len(rules))
				}
				for _, rule := range rules {
					if rule.Get("value") != nil {
						continue // the row typed
					}
					if x := rule.Get(key); x == nil || x.Flow() != want.Flow() {
						t.Errorf("a row on Base runs as %s: its %s is not the product's %s:\n%s", rule.Flow(), key, want.Flow(), e.readFile("sens/act458.yaml"))
					}
				}
			})
		}
	}
}

// act458Refused is a pick the page refuses for a read with columns: it says
// why, offers no field to vary by, and the file stays as it was.
func (e *env) act458Refused(pick func(), file string) {
	e.t.Helper()
	before := e.readFile(file)
	pick()
	e.wait(`[...document.querySelectorAll(".toast")].some((x) => x.textContent === ` + jsString(act458Mapped) + `)`)
	var left bool
	e.js(`document.getElementById("unsaved").classList.contains("hidden") && !document.querySelector('.kmenu[data-menu="varies-by"]')`, &left)
	if !left || e.readFile(file) != before {
		e.t.Errorf("refused, but the page or the file changed: %s", e.readFile(file))
	}
}

// A read with its columns named is not varied on the page: on the product,
// and on a sensitivity over it, whether the heading is a field's name
// (which ran on the wrong rows, silently) or not (which stopped the run,
// the page saying nothing once Any other was typed). Nor does a row of a
// sensitivity already varied go back to Base over one.
func TestVariesByRefusesNamedColumns(t *testing.T) {
	for _, read := range []string{"{from_table: bysex.csv, columns: {gender: sex}}", "{from_table: byplan.csv, columns: {plan: sex}}"} {
		t.Run(read, func(t *testing.T) {
			e := newEnv(t)
			act458Write(t, e, "", read)
			vary := func() { e.srcPick(act458Scalar, "more:Varies by…") }
			e.open("/product/term/lapse")
			e.act458Refused(vary, act458Term)
			file := e.sensFile("act458", act458Term)
			e.openSens("act458", "term", file, "lapse")
			e.act458Refused(vary, "sens/act458.yaml")

			writeTo(t, file, "extends: ../"+act458Term+"\nformat_version: 2\n\nlapse:\n  scalar:\n    - {sex: male, value: 1.5}\n    - {sex: female, value: 1.4}\n    - {value: 1.2}\n")
			e.reload()
			e.wait(`!!document.querySelector('` + act458Scalar + ` [data-varied-toggle]')`)
			if !e.has(act458Scalar + ` [data-branch="male"]`) {
				e.clickSel(act458Scalar + " [data-varied-toggle]")
			}
			e.wait(`!!document.querySelector('` + act458Scalar + ` [data-branch="male"] input')`)
			e.act458Refused(func() {
				e.sensPick(act458Scalar+` [data-branch="male"]`, "base")
				e.wait(`!!document.querySelector("dialog[open]")`)
				e.js(`([...document.querySelectorAll("dialog[open] button")].find((b) => b.textContent === "Use the base").click(), true)`, nil)
			}, "sens/act458.yaml")
			e.wait(`document.querySelector('` + act458Scalar + ` [data-branch="male"] input')?.value === "1.5"`)
			e.noErrors("lapse")
		})
	}
}

// The table a field already names, picked again with Choose a file…, is no
// change: its columns stay. Another table is a new read of its own.
func TestSameTablePickedKeepsColumns(t *testing.T) {
	const read = "{from_table: bysex.csv, columns: {gender: sex}}"
	for _, c := range []struct{ name, file, was, now, route, sel string }{
		{"a field", act458Term, "\nlapse:\n", "\nlapse:\n  scalar: " + read + "\n", "/product/term/lapse", act458Scalar},
		{"a block's number", "liability_assumptions_fda.yaml", "    floor: 0.01  ", "    floor: " + read + "  ", "/product/fda/crediting", `[data-crediting="account_value.crediting"] [data-part="floor"]`},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			writeTo(t, filepath.Join(e.td, "bysex.csv"), "gender,value\nM,0.02\nF,0.09\n")
			writeTo(t, filepath.Join(e.td, "other.csv"), "sex,value\nM,0.03\nF,0.08\n")
			writeTo(t, filepath.Join(e.td, c.file), strings.Replace(e.readFile(c.file), c.was, c.now, 1))
			before := e.readFile(c.file)
			if !strings.Contains(before, read) {
				t.Fatal("the file is not as the test expects")
			}
			e.open(c.route)
			pick := func(table string) {
				t.Helper()
				e.act355Pick(c.sel, filepath.Join(e.td, table))
				e.js(`import("./picker.js").then(async (m) => { while (m.tablePicking()) await m.tablePicking(); return true; })`, nil)
				e.settleKeys()
			}
			pick("bysex.csv")
			var clean bool
			e.js(`document.getElementById("unsaved").classList.contains("hidden")`, &clean)
			if !clean {
				t.Error("the same table picked again marks the page changed")
			}
			pick("other.csv")
			e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
			var saved bool
			e.js(saveClick, &saved)
			if got := e.readFile(c.file); !saved || !strings.Contains(got, "{from_table: other.csv}") || strings.Contains(got, "bysex.csv") {
				t.Errorf("saved %v: another table picked is not read on its own headings", saved)
			}
			e.noErrors(c.name)
		})
	}
}

// On a sensitivity the product's own table, chosen with Choose a file… on a
// field on Base, is read as the product reads it, its columns named: the
// save finds the product's value and leaves the field on Base.
func TestBaseTablePickedKeepsColumns(t *testing.T) {
	e := newEnv(t)
	act458Write(t, e, "", "{from_table: bysex.csv, columns: {gender: sex}}")
	file := e.sensFile("act458", act458Term)
	e.openSens("act458", "term", file, "lapse")
	e.wait(`document.querySelector('` + act458Scalar + ` .num')?.dataset.sens === "base"`)
	e.act355Pick(act458Scalar, filepath.Join(e.td, "bysex.csv"))
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
	var saved bool
	e.js(saveClick, &saved)
	if got := e.readFile("sens/act458.yaml"); !saved || strings.Contains(got, "bysex.csv") {
		t.Errorf("saved %v (%s): not the product's read:\n%s", saved, e.banners(), got)
	}
	e.noErrors("lapse")
}

// The same on the inputs inside a block, or a rider, on Base:
// the base's own table chosen again is never saved without its columns.
func TestBaseTablePickedInABlockKeepsColumns(t *testing.T) {
	for _, c := range []struct{ name, line, file, was, now, section, sel, csv string }{
		{"a number", "fda", "liability_assumptions_fda.yaml", "    floor: 0.01  ", "    floor: {from_table: act458.csv, columns: {gender: sex}}  ",
			"crediting", `[data-crediting="account_value.crediting"] [data-part="floor"] .num`, "gender,value\nM,0.02\nF,0.09\n"},
		{"a list by policy year", "term", "liability_assumptions_term.yaml", "\nlapse:\n", "\ndeath_benefit:\n  face_by_policy_year: {from_table: act458.csv, columns: {gender: sex}}\n\nlapse:\n",
			"features/death_benefit", `[id="field-death_benefit"] [data-part="face_by_policy_year"] .num`, "gender,policy_year,rate\nM,1,1\nM,2,0.9\nF,1,1\nF,2,0.8\n"},
		{"the current credited rate", "fda", "liability_assumptions_fda.yaml", "    stub:    {rate: 0.0425}  ", "    stub:    {rate: {from_table: act458.csv, columns: {gender: sex}}}  ",
			"crediting", `.num[data-field="Current credited rate"]`, "gender,value\nM,0.02\nF,0.09\n"},
		{"an income rider's steps", "fia", "liability_assumptions_fia.yaml", "\n  contract:\n", "\n  contract:\n    glwb: {roll_up: {rate: 0.05, type: compound, years: 5}, ratchet: annual, withdrawal_pct_by_age: {from_table: act458.csv, columns: {gender: sex}}, utilization_by_age: [{age: 50, value: 0.5}], efficiency: 0.9, excess_treatment: dollar_for_dollar, fee_pct: 0.01}\n",
			"riders/0", `[data-row="withdrawal_pct_by_age"] .num`, "gender,attained_age,value\nM,50,0.03\nM,70,0.05\nF,50,0.02\nF,70,0.04\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			writeTo(t, filepath.Join(e.td, "act458.csv"), c.csv)
			text := strings.Replace(e.readFile(c.file), c.was, c.now, 1)
			if !strings.Contains(text, "act458.csv") {
				t.Fatalf("%s is not as the test expects", c.file)
			}
			writeTo(t, filepath.Join(e.td, c.file), text)
			e.openSens("act458", c.line, e.sensFile("act458", c.file), c.section)
			e.wait(`document.querySelector(` + jsString(c.sel) + `)?.dataset.source === "table"`)
			// (Its row: the pick opens the field's own menu.)
			e.js(`(document.querySelector(`+jsString(c.sel)+`).parentElement.id = "act458-row", true)`, nil)
			e.act355Pick("#act458-row", filepath.Join(e.td, "act458.csv"))
			e.js(`import("./picker.js").then(async (m) => { while (m.tablePicking()) await m.tablePicking(); return true; })`, nil)
			e.settleKeys()
			var saved bool
			e.js(saveClick, &saved)
			got := e.readFile("sens/act458.yaml")
			if !saved || strings.Contains(got, "act458.csv") && !strings.Contains(got, "act458.csv, columns: {gender: sex}}") {
				t.Errorf("saved %v (%s): the table without its columns:\n%s", saved, e.banners(), got)
			}
			e.noErrors(c.name)
		})
	}
}
