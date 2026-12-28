//go:build e2e

package e2e

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Both pages edit the same list. The whole life file also has an attached
// bonus rate and a separate terminal declaration. The sensitivity inherits
// its other inputs from an endowment with compound bonuses.
func TestDatedBonusDeclarations(t *testing.T) {
	for _, line := range []string{"wl", "endowment"} {
		t.Run(line, func(t *testing.T) {
			projection := strings.Replace(parProjection, "liability_assumptions_wl_par.yaml", "bonus_wl.yaml", 1)
			base := "bonus_wl.yaml"
			if line == "endowment" {
				base = "bonus_endowment_uk.yaml"
				projection = strings.Replace(e2eProjection, "liability_assumptions_endowment.yaml", base, 1)
			}
			e := newEnvWith(t, projection)
			file := base
			original := e.readFile(base)
			raw := strings.Replace(original, "  terminal_bonus:\n", "  terminal_bonus:\n    pct_by_declaration: [{from: 2030-01-01, pct: 0.12}]\n", 1)
			rows := "[{from: 2027-04-01, rate: 0.02, rate_on_bonuses: 0.045}, {from: 2028-04-01, rate: 0.03}]"
			if line == "endowment" {
				file = "dated.yaml"
				raw = "format_version: 2\nextends: " + base + "\ndividends:\n  bonus:\n"
				rows = strings.Replace(rows, ", rate_on_bonuses: 0.045", "", 1)
			}
			path := filepath.Join(e.td, file)
			raw = strings.Replace(raw, "  bonus:\n", "  bonus:\n    rate_by_declaration: "+rows+"\n", 1)
			writeTo(t, path, raw)
			if line == "endowment" {
				e.openSens("dated", line, path, "dividends")
			} else {
				e.open("/product/wl/dividends")
			}

			const field = `[id="field-dividends.bonus.rate_by_declaration"]`
			const first = field + " [data-index='0']"
			const third = field + " [data-index='2']"
			const date = " [data-part=from] input[type=date]"
			const rate = " [data-part=rate] input"

			checkPage := func(wantDate, wantRate string, n int) {
				t.Helper()
				e.wait(`!!document.querySelector('` + field + `')`)
				var page struct {
					Text  string
					Count int
				}
				e.js(`(() => {
                    const box = document.querySelector('`+field+`');
                    const inputs = Array.from(box.querySelectorAll("input"), i => i.value);
                    return {Text: [box.innerText, ...inputs].join(" "), Count: box.querySelectorAll(".ihead").length};
                })()`, &page)
				if strings.Contains(page.Text, "[object Object]") || page.Count != n {
					t.Fatalf("want %d declarations, got %+v", n, page)
				}
				for _, want := range []string{wantDate, wantRate, "2028-04-01", "0.03"} {
					if !strings.Contains(page.Text, want) {
						t.Fatalf("missing %q in %q", want, page.Text)
					}
				}
				e.wait(`document.querySelector("#readback-dividends_block")?.innerText || document.querySelector("[data-block-err]")`)
				var readback string
				e.js(`document.querySelector("#readback-dividends_block").innerText`, &readback)
				if !strings.Contains(readback, "Rates declared from a date") {
					t.Errorf("bonus read-back: %s", readback)
				}
				e.clickSel(first + " .ihead")
				var inputs []string
				e.js(`Array.from(document.querySelectorAll('`+field+` [data-index="0"] [data-part] input'), i => i.value)`, &inputs)
				want := []string{wantDate, wantRate}
				if line == "wl" {
					want = append(want, "0.045")
				}
				if !slices.Equal(inputs, want) {
					t.Fatalf("declaration inputs %q, want %q", inputs, want)
				}
			}

			save := func(n int) {
				t.Helper()
				var saved bool
				e.js(saveClick, &saved)
				if !saved {
					var why string
					e.js("window.__saveError", &why)
					t.Fatalf("save failed: %s", why)
				}
				b, err := assumptions.LoadBasis(path)
				if err != nil {
					t.Fatal(err)
				}
				d, err := b.Dividends.For(assumptions.Policy{IssueAge: 35})
				if err != nil {
					t.Fatal(err)
				}
				got := d.BonusDeclarations
				if len(got) != n {
					t.Fatalf("saved declarations: %+v, want %d", got, n)
				}
				dates := []string{"2027-05-01", "2028-04-01", "2029-04-01"}
				rates := []float64{0.025, 0.03, 0.04}
				for i, row := range got {
					if row.From.Format(time.DateOnly) != dates[i] || row.Rate != rates[i] {
						t.Fatalf("saved declaration %d: %+v", i, row)
					}
				}
				if line == "wl" && (len(d.TerminalDeclarations) != 1 || d.TerminalDeclarations[0].Value != 0.12) {
					t.Fatalf("terminal declaration changed: %+v", d.TerminalDeclarations)
				}
				if line == "wl" && got[0].RateOnBonuses != 0.045 {
					t.Fatalf("rate on bonuses changed: %+v", got)
				}
				if line == "endowment" && e.readFile(base) != original {
					t.Fatal("sensitivity changed the base")
				}
				e.reload()
				checkPage("2027-05-01", "0.025", n)
			}

			checkPage("2027-04-01", "0.02", 2)

			// A later entry must be strictly after the preceding date.
			e.typeIn(first+date, "2028-04-01")
			e.wait(`[...document.querySelectorAll("[data-block-err]")].some(el => el.innerText.includes("must be after"))`)
			e.typeIn(first+date, "2027-05-01")
			e.typeIn(first+rate, "0.025")
			e.wait(`!!document.querySelector("#readback-dividends_block:not(.pending)")`)
			e.clickSel(field + " [data-add]")
			e.typeIn(third+date, "2029-04-01")
			e.typeIn(third+rate, "0.04")
			save(3)

			e.clickSel(third + " .ihead button:last-child")
			e.dialogText()
			e.clickSel("dialog .dfoot .primary")
			e.wait(`!document.querySelector('` + field + ` [data-index="2"]')`)
			save(2)

			before := e.readFile(file)
			e.typeIn(first+rate, "1.1")
			var saved bool
			e.js(saveClick, &saved)
			e.wait(`!!document.querySelector("[data-block-err]")`)
			if saved || e.readFile(file) != before {
				t.Fatal("out-of-range rate reached disk")
			}
		})
	}
}
