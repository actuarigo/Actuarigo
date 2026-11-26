//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// UL's and IUL's Premium paid block (PP_1): with each policy's premium
// read from the in-force modal_premium column and the share of policies
// paying left blank, the formula's lines name the column, no change
// (× 1) and every policy paying (× 1). The share set to 0.9 and saved: the
// file holds [0.9] and the line reads × 0.9. Cleared and saved: the key is
// left out of the file and the line reads blank again.
func TestPremiumPaidFormula(t *testing.T) {
	for _, c := range []struct{ line, block, file string }{
		{"ul", "universal_life", "liability_assumptions_ul.yaml"},
		{"iul", "indexed_universal_life", "liability_assumptions_iul.yaml"},
	} {
		t.Run(c.line, func(t *testing.T) {
			e := newEnv(t)
			key := c.block + ".premium_persistency_by_policy_year"
			// The fixture's share left out (a list on one line, or rules
			// by plan under it).
			raw := e.readFile(c.file)
			cut := regexp.MustCompile(`(?m)^  premium_persistency_by_policy_year:.*\n(    .*\n)*`).ReplaceAllString(raw, "")
			if cut == raw {
				t.Fatalf("%s has no share of the planned premium paid", c.file)
			}
			if err := os.WriteFile(filepath.Join(e.td, c.file), []byte(cut), 0o644); err != nil {
				t.Fatal(err)
			}

			lines := func() string {
				t.Helper()
				e.wait(`!!document.querySelector("[data-readback-for='premium_paid']:not(.pending)")`)
				var text string
				e.js(`document.querySelector("[data-readback-for='premium_paid']").textContent`, &text)
				return text
			}
			waitLine := func(want string) {
				t.Helper()
				e.wait(`(document.querySelector("[data-readback-for='premium_paid']:not(.pending)")?.textContent || "").includes(` + jsString(want) + `)`)
			}
			e.open("/product/" + c.line + "/premiums")
			e.wait(`!!document.querySelector("[data-scheduled-premium] .num")`)
			var page struct {
				Groups, Formula, Labels string
			}
			e.js(`(() => {
				const heads = [...document.querySelectorAll("#main .kgroup > .gh")].map(x => x.textContent);
				const paid = [...document.querySelectorAll("#main .kgroup")].find(g => g.querySelector(":scope > .gh")?.textContent === "Premium paid");
				return { Groups: heads.join("|"), Formula: paid?.querySelector("[data-formula='premium_paid']")?.textContent || "",
					Labels: paid ? [...paid.querySelectorAll(".lbl > span:first-child, .label .fname")].map(x => x.textContent).join("|") : "" }; })()`, &page)
			if !strings.Contains(page.Groups, "Scheduled premium|Premium paid|") {
				t.Errorf("groups %q: no Premium paid after Scheduled premium", page.Groups)
			}
			if page.Formula != "Premium paid on each due date = scheduled premium × change for the policy year × share of policies paying." {
				t.Errorf("the formula says %q", page.Formula)
			}
			if !strings.Contains(page.Labels, "Change to the scheduled premium, by policy year") || !strings.Contains(page.Labels, "Share of policies paying, by policy year") ||
				strings.Index(page.Labels, "Change to the scheduled premium") > strings.Index(page.Labels, "Share of policies paying") {
				t.Errorf("the Premium paid rows %q", page.Labels)
			}
			if got := lines(); !strings.HasPrefix(got, "Scheduled premium: in-force column modal_premium") ||
				!strings.Contains(got, "Change: none (× 1)") || !strings.Contains(got, "Share paying: blank, every policy (× 1)") {
				t.Errorf("blank: the lines say %q", got)
			}
			e.fullShot("PP_1_" + c.line + "_premiums_blank")

			cell := `[id='field-` + key + `'] .num input` // blank: the Default box; typing makes it a Value
			e.wait(`!!document.querySelector("` + cell + `")`)
			var blank struct{ Placeholder, Title string }
			e.js(`(() => { const i = document.querySelector("`+cell+`"); return { Placeholder:i.placeholder, Title:i.title }; })()`, &blank)
			if blank.Placeholder != "blank — runs as 1 (all scheduled premiums paid)" || blank.Title != blank.Placeholder {
				t.Errorf("blank default read-back: %+v", blank)
			}
			e.noRequiredTags("blank premium paid share")
			e.ruleCheck("BD1 blank premium paid share")
			e.typeIn(cell, "0.9")
			waitLine("Share paying: × 0.9")
			var saved bool
			e.js(saveClick, &saved)
			if !saved {
				t.Fatal("not saved")
			}
			if got := e.readFile(c.file); !strings.Contains(got, "premium_persistency_by_policy_year: [0.9]") {
				t.Errorf("0.9 saved, the file holds:\n%s", got)
			}
			e.open("/product/" + c.line + "/premiums")
			waitLine("Share paying: × 0.9")
			e.fullShot("PP_1_" + c.line + "_premiums_0_9")

			e.typeIn(cell, "")
			waitLine("Share paying: blank, every policy (× 1)")
			e.js(saveClick, &saved)
			if !saved {
				t.Fatal("not saved")
			}
			if got := e.readFile(c.file); strings.Contains(got, "premium_persistency_by_policy_year") {
				t.Errorf("cleared and saved, the file still holds the share:\n%s", got)
			}
			e.open("/product/" + c.line + "/premiums")
			waitLine("Share paying: blank, every policy (× 1)")
			e.noErrors("premium paid " + c.line)
		})
	}
}
