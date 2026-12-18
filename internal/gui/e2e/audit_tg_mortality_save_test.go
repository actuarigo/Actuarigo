//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

func TestAuditTGMortalitySaveKeepsModelRunnable(t *testing.T) {
	e := newEnv(t)
	csv := filepath.Join(e.td, "audit_mortality.csv")
	basis := filepath.Join(e.td, "liability_assumptions_term.yaml")
	if err := os.WriteFile(csv, []byte("# actuarigo table: 1\n# units: rate\npolicy_year,rate\n1,0.001\n2,0.002\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(basis)
	if err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(string(original), "table: ../tables/USA_Mortality/2015_preneed_basic_alb.csv", "table: audit_mortality.csv", 1)
	if updated == string(original) {
		t.Fatal("fixture mortality reference not found")
	}
	if err := os.WriteFile(basis, []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := assumptions.LoadBasis(basis); err != nil {
		t.Fatalf("initial basis not runnable: %v", err)
	}
	e.open("/product/term/mortality/table:mortality.table")
	e.wait(`document.querySelector("[data-shape-rows]")?.value === "policy_year" && document.querySelector("[data-shape-between]")?.value === "step"`)
	interpolate := `document.querySelector("[data-shape-between] option[value='interpolate']")`
	var offered bool
	e.js("!!"+interpolate, &offered)
	if offered {
		t.Error("Interpolate is offered for a table indexed only by policy year")
	}
	e.typeIn("[data-shape-rows]", "attained_age")
	e.wait("!!" + interpolate)
	e.typeIn("[data-shape-between]", "interpolate")
	e.typeIn("[data-shape-rows]", "policy_year")
	e.wait("!" + interpolate + ` && document.querySelector("[data-shape-between]").value === "step"`)
	e.save()
	// A GUI save must not replace a readable basis with an unreadable one.
	// There is no age axis, so Interpolate cannot be applied by the loader.
	if _, err := assumptions.LoadBasis(basis); err != nil {
		t.Fatalf("mortality table editor completed save but invalidated the basis: %v", err)
	}
}
