//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The shipped No mortality table shows q(0)=0. The model already has a
// customized copy at the same destination with q(0)=0.01. Keeping that file
// is intentional, but the picker must tell the actuary the nonzero table
// will be used before accepting "Use this table".
func TestAuditLibraryPickerDisclosesDifferentLocalRates(t *testing.T) {
	e, _, cfg := mf1aModel(t, emptyModel(t))
	e.newProduct("term", "t1")
	local := filepath.Join(filepath.Dir(cfg), "tables", "no_mortality.csv")
	if err := os.MkdirAll(filepath.Dir(local), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, []byte("attained_age,rate\n0,0.01\n120,0.01\n"), 0644); err != nil {
		t.Fatal(err)
	}
	e.open("/product/t1/mortality")
	e.openMenu(`[id="field-mortality.table"]`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.browserShow("library", "no_mortality.csv")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-use]:not(:disabled)")`)
	var shown struct{ Name, Rate, Note string }
	e.js(`({ Name: document.querySelector("[data-browser-name]").textContent,
  Rate: document.querySelector("[data-browser-grid] tr:nth-child(2) td:nth-child(2)").textContent,
  Note: document.querySelector("[data-browser-note]").textContent })`, &shown)
	e.clickSel(".kbrowser [data-browser-use]")
	e.wait(`!document.querySelector(".kbrowser[data-browser=sheet]")`)
	e.save()
	b, err := assumptions.LoadBasis(assumptionsOf(t, cfg, "t1"))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(assumptions.Policy{Sex: assumptions.Male, IssueAge: 35})
	if err != nil {
		t.Fatal(err)
	}
	q := pb.Mortality.Table.Qx(35, 1)
	if q != 0 && shown.Rate != "0.01" && !strings.Contains(strings.ToLower(shown.Note), "own version") {
		t.Fatalf("picker presents %q with first annual qx %s and note %q, but Use this table links a different local table with qx %g; the picker should disclose the substitution", shown.Name, shown.Rate, shown.Note, q)
	}
}
