//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// ACT-212 (K66): on a universal life sensitivity, a table or an in-force
// column on a shadow account's Bonus rate or From policy year, changed
// alone over a base that gives both, saves, loads with the other one kept,
// reopens on that source and runs as the same values written by hand.
func TestShadowBonusSourcesReopen(t *testing.T) {
	for _, c := range []struct {
		name, part, pick, source, hand string
		rate                           float64 // the bonus rate and first year of plan UL1
		year                           int
	}{
		{"rate table", "interest_bonus", "bonus_rate.csv", "table", "interest_bonus: [{plan: UL1, value: 0.006}, {value: 0.004}]", 0.006, 11},
		{"rate column", "interest_bonus", "inforce:sg_bonus_rate", "inforce", "interest_bonus: 0.007", 0.007, 11},
		{"year table", "interest_bonus_from_year", "bonus_year.csv", "table", "interest_bonus_from_year: [{plan: UL1, value: 12}, {value: 10}]", 0.005, 12},
		{"year column", "interest_bonus_from_year", "inforce:sg_bonus_year", "inforce", "interest_bonus_from_year: 13", 0.005, 13},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			base := filepath.Join(e.td, "liability_assumptions_ulsg.yaml")
			baseText := string(mustRead(t, base))
			i := strings.Index(baseText, "      interest_bonus_from_year: 11\n")
			if i < 0 {
				t.Fatal("test setup: the ulsg fixture's bonus moved")
			}
			var guarantee string
			for _, l := range strings.Split(baseText[:i], "\n") {
				if s, ok := strings.CutPrefix(strings.TrimSpace(l), "- name: "); ok {
					guarantee = s
				}
			}
			mp := filepath.Join(e.td, "modelpoints_ulsg.csv")
			rows := strings.Split(strings.TrimRight(string(mustRead(t, mp)), "\n"), "\n")
			for i := range rows {
				rows[i] += map[bool]string{true: ",sg_bonus_rate,sg_bonus_year", false: ",0.007,13"}[i == 0]
			}
			writeTo(t, mp, strings.Join(rows, "\n")+"\n")
			format := filepath.Join(e.td, "inforce", "actuarigo_ulsg.yaml")
			writeTo(t, format, string(mustRead(t, format))+"\nattributes:\n  sg_bonus_rate: {column: sg_bonus_rate, kind: number}\n  sg_bonus_year: {column: sg_bonus_year, kind: number}\n")
			path := e.sensFile("shadow", "liability_assumptions_ulsg.yaml")
			writeTo(t, filepath.Join(e.td, "sens", "bonus_rate.csv"), "plan,value\nUL1,0.006\nSGRS,0.004\nSGWD,0.004\n")
			writeTo(t, filepath.Join(e.td, "sens", "bonus_year.csv"), "plan,value\nUL1,12\nSGRS,10\nSGWD,10\n")
			e.openSens("shadow", "ulsg", path, "features/secondary_guarantees")
			num := sgItem(guarantee) + ` [data-part="` + c.part + `"]`
			choose := func(pick string) {
				t.Helper()
				if !strings.HasSuffix(pick, ".csv") {
					e.sensPick(num, pick)
					return
				}
				e.sensPick(num, "drawer")
				e.wait(`[...document.querySelectorAll(".kbrowser button")].some((b) => b.textContent.includes("` + pick + `"))`)
				e.js(`([...document.querySelectorAll(".kbrowser button")].find((b) => b.textContent.includes("`+pick+`")).click(), true)`, nil)
				e.wait(`!!document.querySelector(".kbrowser [data-browser-use]:not(:disabled)")`)
				e.clickSel(".kbrowser [data-browser-use]")
				e.wait(`!document.querySelector(".kbrowser")`)
			}
			save := func() {
				t.Helper()
				var saved bool
				e.js(saveClick, &saved)
				if b := e.banners(); !saved || strings.Contains(b, "does not load") {
					t.Fatalf("saved %v: %s\n%s", saved, b, string(mustRead(t, path)))
				}
			}
			loaded := func(rate float64, year int) {
				t.Helper()
				b, err := loadBasisScenarios(e, path)
				if err != nil {
					t.Fatal(err)
				}
				ul, err := b.UniversalLife.For(assumptions.Policy{PlanCode: "UL1", IssueAge: 45, Attrs: map[string]string{"sg_bonus_rate": "0.007", "sg_bonus_year": "13"}})
				if err != nil {
					t.Fatal(err)
				}
				for _, g := range ul.SecondaryGuarantees {
					if g.Name == guarantee {
						if g.InterestBonus != rate || g.InterestBonusFromYear != year {
							t.Errorf("loaded: a bonus of %v from year %d, want %v from %d", g.InterestBonus, g.InterestBonusFromYear, rate, year)
						}
						return
					}
				}
				t.Fatalf("no guarantee %s", guarantee)
			}
			source := func(want string) {
				t.Helper()
				e.reload()
				e.openGuarantee(guarantee)
				e.wait(`!!document.querySelector(` + jsString(num+" .num") + `)`)
				var got string
				e.js(`document.querySelector(`+jsString(num+" .num")+`).dataset.source`, &got)
				if got != want {
					t.Errorf("reopened on %q, want %q", got, want)
				}
			}
			e.openGuarantee(guarantee)
			choose(c.pick)
			save()
			loaded(c.rate, c.year)
			source(c.source)
			e.screenshot("act212_" + strings.ReplaceAll(c.name, " ", "_"))

			ran := string(mustRead(t, path))
			// Editable: a Value, then Base.
			e.sensPick(num, "value")
			v, rate, year := "0.009", 0.009, 11
			if c.part == "interest_bonus_from_year" {
				v, rate, year = "14", 0.005, 14
			}
			e.typeIn(num+" input[type=text]", v)
			save()
			loaded(rate, year)
			e.openGuarantee(guarantee)
			e.sensPick(num, "base")
			e.clickSel("dialog .dfoot .primary")
			e.wait(`!document.querySelector("dialog")`)
			e.openGuarantee(guarantee)
			e.wait(`document.querySelector(` + jsString(num+" .num") + `).dataset.sens === "base"`)
			save()
			loaded(0.005, 11)
			source("base")
			if string(mustRead(t, base)) != baseText {
				t.Error("the sensitivity changed the base")
			}
			e.noErrors("the shadow account's bonus")

			// The run is the run of the same values written by hand: the
			// base's list with the one part changed.
			old := map[string]string{"interest_bonus": "      interest_bonus: 0.005\n", "interest_bonus_from_year": "      interest_bonus_from_year: 11\n"}[c.part]
			writeTo(t, filepath.Join(e.td, "ulsg_hand.yaml"), strings.Replace(baseText, old, "      "+c.hand+"\n", 1))
			writeTo(t, filepath.Join(e.td, "sens", "ran.yaml"), ran)
			gui, hand, plain := filepath.Join(e.td, "gui"), filepath.Join(e.td, "hand"), filepath.Join(e.td, "plain")
			proj := strings.Replace(e2eProjection, "horizon_years: 50", "horizon_years: 15", 1)
			for out, file := range map[string]string{gui: "sens/ran.yaml", hand: "ulsg_hand.yaml", plain: "liability_assumptions_ulsg.yaml"} {
				p := filepath.Join(e.td, "p_"+filepath.Base(out)+".yaml")
				writeTo(t, p, act112LineProjection(t, proj, "ulsg", "modelpoints_ulsg.csv", "", file))
				if err := e.act112Run(p, "ulsg", "", out); err != nil {
					t.Fatal(err)
				}
			}
			if d := act112SameOutputs(t, gui, hand); d != "" {
				t.Errorf("the run is not that of the values by hand:\n%s", d)
			}
			if act112SameOutputs(t, gui, plain) == "" {
				t.Error("the bonus moved nothing: the comparison shows nothing")
			}
		})
	}
}
