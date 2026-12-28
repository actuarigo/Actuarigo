//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// ACT-209 (K53): on an endowment sensitivity, Value on a renewal
// commission's Rate that the base gives by policy year is an empty box to
// type one rate in. It showed the base's table again, with no box. Over a
// rate by plan and policy year, Value opens the plans' rows, each on Base
// until its own Value is typed; the others stay the base's.
func TestValueOverAScheduledRate(t *testing.T) {
	for _, c := range []struct{ name, rate, branch, hand string }{
		{"by policy year", "[0.05, 0.047, 0.041]", "", "[%s]"},
		{"by plan and policy year", "[{plan: E20, value: [0.05, 0.047]}, {value: [0.03, 0.02]}]", ` [data-branch="E20"]`, "[{plan: E20, value: [%s]}, {value: [0.03, 0.02]}]"},
	} {
		name, rate := c.name, c.rate
		t.Run(name, func(t *testing.T) {
			e := newEnvWith(t, strings.Replace(e2eProjection, "assumptions: liability_assumptions_endowment.yaml", "assumptions: endow_comm.yaml", 1))
			base := filepath.Join(e.td, "endow_comm.yaml")
			writeTo(t, base, "format_version: 2\n\nextends: liability_assumptions_endowment.yaml\ncommissions:\n  items:\n    - {name: First-year commission, charged_on: premium, rate: 0.40, to_policy_year: 1}\n"+
				"    - {name: Renewal commission, charged_on: premium, rate_by_policy_year: "+rate+", from_policy_year: 5, to_policy_year: 22}\n")
			baseText := string(mustRead(t, base))
			path := e.sensFile("comm", "endow_comm.yaml")
			before := string(mustRead(t, path))
			e.openSens("comm", "endowment", path, "commissions/1")
			const field = `[data-row="rate_by_policy_year"]`
			row := field + c.branch
			// rows opens the plans' rows (a field by plan rests closed).
			rows := func() {
				t.Helper()
				if c.branch == "" {
					return
				}
				e.wait(`!!document.querySelector('` + field + ` [data-varied-toggle]')`)
				if !e.has(row) {
					e.clickSel(field + " [data-varied-toggle]")
				}
				e.wait(`!!document.querySelector('` + row + ` .src')`)
			}
			state := func() (s struct {
				State string
				Boxes []string
			}) {
				t.Helper()
				e.js(`(() => { const r = document.querySelector('`+row+`'); return { State: r.querySelector(".num").dataset.sens, Boxes: [...r.querySelectorAll("input[type=text]")].filter((i) => i.offsetParent).map((i) => i.value) }; })()`, &s)
				return s
			}
			e.wait(`!!document.querySelector('` + field + ` .src')`)
			var first string
			e.js(`document.querySelector('`+field+` .num').dataset.sens`, &first)
			if first != "base" {
				t.Fatalf("at first: %q, want Base", first)
			}
			if c.branch != "" {
				e.sensPick(field, "value")
				rows()
				if s := state(); s.State != "base" {
					t.Fatalf("the plan's row: %+v, want Base", s)
				}
			}
			// Value with nothing typed changes nothing; Base goes back.
			e.sensPick(row, "value")
			e.wait(`document.querySelector('` + row + ` .num').dataset.sens === "value"`)
			e.screenshot("act209_" + strings.ReplaceAll(name, " ", "_"))
			if s := state(); !slices.Equal(s.Boxes, []string{""}) {
				t.Fatalf("Value over the schedule: %+v, want one empty box", s)
			}
			e.sensPick(row, "base")
			if c.branch != "" {
				e.dialogNext("Back to the base?")
			}
			e.wait(`document.querySelector('` + field + ` .num').dataset.sens === "base"`)
			if got := string(mustRead(t, path)); got != before {
				t.Fatalf("nothing typed, the file is\n%s", got)
			}
			// Typed: saved, loaded, reopened, changed again.
			if c.branch != "" {
				e.sensPick(field, "value")
				rows()
			}
			e.sensPick(row, "value")
			for _, v := range []string{"0.06", "0.065"} {
				e.wait(`!!document.querySelector('` + row + ` input[type=text]')`)
				e.typeIn(row+" input[type=text]", v)
				var saved bool
				e.js(saveClick, &saved)
				if !saved {
					t.Fatalf("%s did not save", v)
				}
				b, err := assumptions.LoadBasis(path)
				if err != nil {
					t.Fatal(err)
				}
				// The same rate written by hand loads the same items.
				hand := filepath.Join(e.td, "hand.yaml")
				writeTo(t, hand, strings.Replace(baseText, rate, fmt.Sprintf(c.hand, v), 1))
				want, err := assumptions.LoadBasis(hand)
				if err != nil {
					t.Fatal(err)
				}
				os.Remove(hand)
				for _, plan := range []string{"E20", "OTHER"} {
					p := assumptions.Policy{PlanCode: plan, IssueAge: 35}
					g, err := b.For(p)
					if err != nil {
						t.Fatal(err)
					}
					w, err := want.For(p)
					if err != nil {
						t.Fatal(err)
					}
					if len(g.CommissionItems) != 2 || !reflect.DeepEqual(g.CommissionItems, w.CommissionItems) {
						t.Errorf("%s, %s: commissions\n%+v\nwant\n%+v", v, plan, g.CommissionItems, w.CommissionItems)
					}
				}
				e.reload()
				e.wait(`!!document.querySelector('` + field + ` .src')`)
				rows()
				if s := state(); !slices.Equal(s.Boxes, []string{v}) {
					t.Fatalf("reopened: %+v, want %s in the box", s, v)
				}
			}
			if string(mustRead(t, base)) != baseText {
				t.Error("the sensitivity changed the base")
			}
			// Base again: the schedule is the base's.
			e.sensPick(field, "base")
			e.clickSel("dialog .dfoot .primary")
			e.wait(`document.querySelector('` + field + ` .num').dataset.sens === "base"`)
			var saved bool
			e.js(saveClick, &saved)
			if got := string(mustRead(t, path)); !saved || strings.Contains(got, "0.065") {
				t.Errorf("Base left (saved %v)\n%s", saved, got)
			}
			e.noErrors("one value over a schedule")
		})
	}
}
