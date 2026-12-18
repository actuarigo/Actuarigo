//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func TestWalkN01NewIncomeRider(t *testing.T) {
	e := newPageWalkStarter(t)
	for _, c := range []struct{ product, assumptions, basis string }{
		{"us_fda", "deferred_annuity.yaml", "account_value"},
		{"bm_fia", "indexed_annuity.yaml", "fixed_indexed_annuity"},
	} {
		path := filepath.Join(e.td, "config", "assumptions", c.assumptions)
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		product := c.product
		e.open("/product/" + product + "/riders")
		e.wait(`!!document.querySelector("[data-master='glwb'] input")`)
		e.js(`(() => { const i = document.querySelector("[data-master='glwb'] input"); if (!i.checked) i.click(); return true; })()`, nil)
		e.wait(`[...document.querySelectorAll("#main button")].some(b => b.textContent === "Add income rider")`)
		e.js(`[...document.querySelectorAll("#main button")].find(b => b.textContent === "Add income rider").click(), true`, nil)
		e.wait(`!!document.querySelector(".kincome [data-row='utilization_by_age']")`)
		e.quietPage()
		var rows string
		e.js(`[...document.querySelectorAll(".kincome [data-group='Income'], .kincome [data-group='Policyholder behavior'], .kincome [data-group='Read-back']")].map(g => g.textContent).join(" ")`, &rows)
		ok := !strings.Contains(rows, "step from 65") && !strings.Contains(rows, "100% from 65")
		e.walkScreenshot("n01-"+product, ok, ".kincome")
		if !ok {
			t.Errorf("%s new rider has prefilled assumptions: %s", product, rows)
		}
		if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
			t.Fatalf("%s assumptions changed before Save: %v", product, err)
		}
		e.save()
		var av map[string]any
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := yamlx.Decode(raw, &av); err != nil {
			t.Fatal(err)
		}
		basis, _ := av[c.basis].(map[string]any)
		contract, _ := basis["contract"].(map[string]any)
		riders, _ := contract["glwb"].([]any)
		if len(riders) == 0 {
			t.Fatalf("%s has no saved income rider", product)
		}
		newRider, _ := riders[len(riders)-1].(map[string]any)
		if len(newRider) != 1 || newRider["name"] == nil {
			t.Fatalf("%s new rider should only have its name: %v", product, riders)
		}
		e.noErrors(product + " blank income rider")
	}
}
