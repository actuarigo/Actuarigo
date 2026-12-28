//go:build e2e

package e2e

// Varies by… › Issue age band picked first on an expense's Rate (K07). The
// rules editor opens on one row to type the band in whenever the line's
// in-force file does not list its issue ages (more than the page counts,
// or no file at all), changing nothing until a band is typed.

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

const (
	bandRate = `.kcostitem [data-row="rate"]`
	bandAge  = bandRate + ` table.rules input[placeholder="40-59"]`
	bandProd = "liability_assumptions_endowment.yaml"
	bandSens = "sens/is_endowment.yaml"
)

// manyIssueAges gives the endowment line a policy at every issue age from
// 18 to 77: more ages than the in-force summary lists.
func (e *env) manyIssueAges() {
	e.t.Helper()
	p := filepath.Join(e.td, "is_endowment.csv")
	rows, err := csv.NewReader(strings.NewReader(e.readFile("is_endowment.csv"))).ReadAll()
	if err != nil {
		e.t.Fatal(err)
	}
	at := map[string]int{}
	for i, c := range rows[0] {
		at[c] = i
	}
	out := rows[:1:1]
	for age := 18; age <= 77; age++ {
		r := append([]string(nil), rows[1]...)
		r[at["id"]], r[at["issue_age"]] = fmt.Sprintf("AGE%d", age), fmt.Sprint(age)
		out = append(out, r)
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	if err := w.WriteAll(out); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

// pickBand chooses Varies by… › Issue age band on the Rate and says what
// is wrong with what came of it ("": the editor, one band to type).
func (e *env) pickBand() string {
	e.t.Helper()
	if o := e.more(bandRate, "dim:issue_age"); o.Err != "" || o.Editors != 1 || o.Menus != 0 {
		return fmt.Sprintf("%+v; the Rate shows %s", o, e.moreShown(bandRate))
	}
	var n int
	e.js(`document.querySelectorAll(`+jsString(bandAge)+`).length`, &n)
	if n != 1 {
		return fmt.Sprintf("%d issue age bands to type, want 1", n)
	}
	return ""
}

func (e *env) unsaved() bool {
	e.t.Helper()
	var on bool
	e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &on)
	return on
}

func TestExpenseIssueAgeBandFirst(t *testing.T) {
	for _, c := range []struct {
		name, file string
		sens       bool
	}{{"product", bandProd, false}, {"sensitivity", bandSens, true}} {
		t.Run(c.name, func(t *testing.T) {
			e := newItemSrcEnv(t)
			e.manyIssueAges()
			p := isPage{"expense item", "endowment", "expenses/0", ".kcostitem", bandProd}
			product, before := e.readFile(bandProd), moreFiles(e.td)

			// Opened, nothing is changed, and Save writes nothing.
			e.isOpen(p, c.sens)
			if bad := e.pickBand(); bad != "" {
				t.Fatalf("Issue age band picked first: %s", bad)
			}
			if e.unsaved() {
				t.Error("opening the rules editor left a change to save")
			}
			var ok bool
			e.js(saveClick, &ok)
			if d := moreChanged(before, moreFiles(e.td)); d != "" {
				t.Errorf("Save with no band typed wrote %s", d)
			}

			// A band typed, cleared and typed again: the editor stays.
			e.isOpen(p, c.sens)
			if bad := e.pickBand(); bad != "" {
				t.Fatalf("Issue age band picked again: %s", bad)
			}
			e.typeIn(bandAge, "4")
			e.typeIn(bandAge, "")
			e.js(`new Promise((r) => setTimeout(() => r(true), 100))`, &ok)
			if !e.has(bandAge) {
				t.Fatal("clearing the band closed the rules editor")
			}
			e.typeIn(bandAge, "40-59")
			e.typeIn(bandRate+` table.rules tr:nth-child(2) td:nth-child(2) input`, "250")
			if msg := e.isSave(); msg != "" {
				t.Fatal(msg)
			}

			// Reopened from disk, by issue age.
			e.reload()
			e.wait(`!!document.querySelector(` + jsString(bandRate+" .src") + `)`)
			if src, text := e.srcShown(bandRate); src != "Varies by" || !strings.Contains(text, "Issue age") {
				t.Errorf("reopened as %s %q", src, text)
			}

			// The loaded model: the band's rate inside it, the rate as it
			// was outside, every other expense as before.
			b, err := assumptions.LoadBasis(filepath.Join(e.td, c.file))
			if err != nil {
				t.Fatal(err)
			}
			for age, want := range map[int]float64{39: 150, 40: 250, 59: 250, 60: 150} {
				pb, err := b.For(assumptions.Policy{Sex: assumptions.Male, IssueAge: age, PlanCode: "E20"})
				if err != nil {
					t.Fatal(err)
				}
				if got := pb.ExpenseItems[0].Rate; got != want {
					t.Errorf("issue age %d: rate %g, want %g", age, got, want)
				}
				if len(pb.ExpenseItems) != 5 || pb.ExpenseItems[3].Rate != 60 || pb.ExpenseItems[4].Rate != 0.025 {
					t.Errorf("issue age %d: other expenses changed: %+v", age, pb.ExpenseItems)
				}
			}
			if c.sens {
				if e.readFile(bandProd) != product {
					t.Error("the sensitivity's save changed the product")
				}
				if strings.Contains(e.readFile(bandSens), "Maintenance") {
					t.Errorf("untouched expenses copied into the sensitivity:\n%s", e.readFile(bandSens))
				}
			}
			e.noErrors(c.name)
		})
	}
}

// The other sources the Rate can be on when Issue age band is picked: an
// in-force column and Default.
func TestExpenseIssueAgeBandFromOtherSources(t *testing.T) {
	e := newItemSrcEnv(t)
	e.manyIssueAges()
	p := isPage{"expense item", "endowment", "expenses/0", ".kcostitem", bandProd}
	for _, source := range []string{"default", "inforce:" + srcRate} {
		e.isOpen(p, false)
		e.srcPick(bandRate, source)
		e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
		if msg := e.isSave(); msg != "" {
			t.Fatal(msg)
		}
		if bad := e.pickBand(); bad != "" {
			t.Errorf("from %s: %s", source, bad)
		}
		if e.unsaved() {
			t.Errorf("from %s: opening the rules editor left a change to save", source)
			if msg := e.isSave(); msg != "" {
				t.Fatal(msg)
			}
		}
	}
	e.noErrors("issue age band from other sources")
}

// All expenses › Scale on a sensitivity, scaled over the base: Issue age
// band picked there opens the same editor, and the band typed replaces the
// operator with rules.
func TestExpenseScaleIssueAgeBandOverOperator(t *testing.T) {
	e := newItemSrcEnv(t)
	e.manyIssueAges()
	const sel = `[data-varied="expenses.scale"]`
	e.open(sensRoute(itemSrcSens, "endowment", "expenses"))
	e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
	e.sensPick(sel, "scale")
	e.wait(`!!document.querySelector(` + jsString(sel+` .num[data-source="scale"]`) + `)`)
	if o := e.more(sel, "dim:issue_age"); o.Err != "" || o.Editors != 1 {
		t.Fatalf("Issue age band over Scale: %+v; the field shows %s", o, e.moreShown(sel))
	}
	e.typeIn(sel+` table.rules input[placeholder="40-59"]`, "40-59")
	e.typeIn(sel+` table.rules tr:nth-child(2) td:nth-child(2) input`, "1.5")
	e.typeIn(sel+` table.rules tr:nth-child(3) td:nth-child(2) input`, "1.1")
	if msg := e.isSave(); msg != "" {
		t.Fatal(msg)
	}
	b, err := assumptions.LoadBasis(filepath.Join(e.td, bandSens))
	if err != nil {
		t.Fatalf("%v\n%s", err, e.readFile(bandSens))
	}
	for age, want := range map[int]float64{39: 1.1, 40: 1.5, 59: 1.5, 60: 1.1} {
		pb, err := b.For(assumptions.Policy{Sex: assumptions.Male, IssueAge: age, PlanCode: "E20"})
		if err != nil {
			t.Fatal(err)
		}
		if pb.ExpenseScale != want {
			t.Errorf("issue age %d: scale %g, want %g\n%s", age, pb.ExpenseScale, want, e.readFile(bandSens))
		}
	}
	e.noErrors("issue age band over Scale")
}
