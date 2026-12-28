//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRiderMortalityCoverageKey(t *testing.T) {
	e := newEnvWith(t, walkProjection)
	path := filepath.Join(e.td, "spouse_age.csv")
	if err := os.WriteFile(path, []byte("attained_age,rate\n0,0.0001\n40,0.01\n100,0.01\n"), 0644); err != nil {
		t.Fatal(err)
	}
	e.open("/product/rterm/riders/0")
	const field = "[data-table-std='mortality']"
	e.wait(`!!document.querySelector("[data-table-std='mortality']")`)
	e.js(`(() => {
  const send = window.fetch;
  window.coverageKeys = [];
  window.fetch = function(...args) {
   if (args[0] === "/api/rate-table/check") {
    const req = JSON.parse(args[1].body);
    if (req.file?.endsWith("spouse_age.csv")) window.coverageKeys.push(req.key);
   }
   return send.apply(this, args);
  };
 })()`, nil)
	e.srcTable(field, path)
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("save refused")
	}
	e.open("/product/rterm/riders")
	e.open("/product/rterm/riders/0")
	e.wait(`document.querySelector("[data-table-std=mortality] input")?.value.endsWith("spouse_age.csv") && window.coverageKeys.includes("riders[].mortality.table")`)
	if e.has(field + " [data-warn-words]") {
		t.Fatal("attained-age mortality reported as a single rate")
	}
	e.noErrors("spouse mortality coverage")
}
