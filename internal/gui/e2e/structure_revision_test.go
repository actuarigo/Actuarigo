//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const structUnsaid = `document.getElementById("unsaved").classList.contains("hidden")`

// structureEnv is a model of two entities, a block in each.
func structureEnv(t *testing.T) *env {
	t.Helper()
	e := newEnvWith(t, salesProjection+"structure: {entities: entities.yaml, blocks: blocks.yaml}\n")
	entitiesFailureDetails(t, e, e.td)
	writeTo(t, filepath.Join(e.td, "entities.yaml"), "entities:\n  - {name: us, label: US Sub}\n  - {name: bm, label: Bermuda}\n")
	writeTo(t, filepath.Join(e.td, "blocks.yaml"), "blocks:\n  - {name: life, entity: us, fungibility: pooled, lines: [fda]}\n  - {name: re, entity: bm, fungibility: pooled, lines: []}\n")
	return e
}

// Entities and Mapping say, before saving, that a valuation has a signed
// close the change would part from its next one; Cancel keeps the change on
// the page, Save writes it.
func TestStructureSignedCloseWarning(t *testing.T) {
	const says = "Valuation v has a signed close."
	for _, c := range []struct{ name, route, held string }{
		{"entities", "/structure/entities", `!!document.querySelector('[data-entity-name="usa"]')`},
		{"mapping", "/structure/mapping", `document.querySelector('[data-entity-of="fda"]')?.value === "bm"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := structureEnv(t)
			model := filepath.Join(e.td, "e2e_projection.yaml")
			writeTo(t, model, e.readFile("e2e_projection.yaml")+"valuations: [{name: v, file: v.yaml}]\n")
			writeTo(t, filepath.Join(e.td, "v.yaml"), "format_version: 1\nbasis: ifrs17\ncloses: v_closes\n")
			if err := os.MkdirAll(filepath.Join(e.td, "v_closes", "2026-01-31"), 0o755); err != nil {
				t.Fatal(err)
			}
			writeTo(t, filepath.Join(e.td, "v_closes", "2026-01-31", "period.yaml"), "format_version: 1\nvaluation: v\nvaluation_date: 2026-01-31\nprior: none\n")
			writeTo(t, filepath.Join(e.td, "v_closes", "2026-01-31", "SIGNED"), strings.Repeat("a", 64)+"\n")
			before := e.readFile("entities.yaml") + e.readFile("blocks.yaml")
			e.open(c.route)
			if c.name == "entities" {
				e.setText(`[data-entity-name="us"]`, "usa")
			} else {
				e.pickMapping("entity", "fda", "bm")
			}
			e.wait(c.held + ` && !` + structUnsaid)
			save := func(answer string) {
				e.js(`(document.getElementById("btnSave").click(), true)`, nil)
				e.wait(`(document.getElementById("structure-save-also")?.textContent || "").includes(` + jsString(says) + `)`)
				e.click("dialog .dfoot", answer)
				e.wait(`!document.querySelector("dialog[open]") && ` + quiet)
			}
			save("Cancel")
			var kept bool
			if e.js(c.held+` && !`+structUnsaid, &kept); !kept || e.readFile("entities.yaml")+e.readFile("blocks.yaml") != before {
				t.Error("Cancel saved, or lost the change")
			}
			save("Save")
			e.wait(structUnsaid)
			if e.readFile("entities.yaml")+e.readFile("blocks.yaml") == before {
				t.Error("Save wrote nothing")
			}
			e.noErrors("a signed close's warning")
		})
	}
}
