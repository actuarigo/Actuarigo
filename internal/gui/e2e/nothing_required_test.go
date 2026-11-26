//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"testing"
)

// Nothing is required (UI02_2a): a new FDA and a new UL, their in-force
// files attached and nothing entered on their pages, save, show no
// checklist ("Before this product can run" lists nothing), and run: every
// blank input runs at its blank meaning.
func TestBlankProductsSaveAndRun(t *testing.T) {
	for _, c := range []struct{ typ, file, rows string }{
		// The extract as shipped: its account value left unmapped (blank: 0).
		{"fda", "fda_e2e.csv", ""},
		{"ul", "ul_blank.csv", "id,sex,issue_age,issue_date,face\nU1,M,45,2020-03-15,100000\nU2,F,50,2019-07-01,250000\n"},
	} {
		t.Run(c.typ, func(t *testing.T) {
			e := newEnvWith(t, emptyProjection)
			dir := filepath.Dir(e.td)
			run, proj := filepath.Join(e.td, "e2e_run.yaml"), filepath.Join(e.td, "e2e_projection.yaml")
			out := filepath.Join(dir, "out")
			os.WriteFile(run, []byte("projection: e2e_projection.yaml\nreserves: none\nnonforfeiture: none\nfinancials: none\nout: "+out+"\n"), 0o644)
			os.Remove(filepath.Join(e.td, "sensitivities.yaml"))
			os.Remove(filepath.Join(e.td, "liability_assumptions_"+c.typ+".yaml")) // a fixture of that name would be opened as the new one's
			if c.rows != "" {
				if err := os.WriteFile(filepath.Join(e.td, "inforce", c.file), []byte(c.rows), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			e.newProductWith(c.typ, c.typ, "", []string{"inforce"}, c.file)
			e.screenshot("nothing_required_" + c.typ + "_1_inforce")

			// Every section page: nothing listed, no red.
			e.open("/product/" + c.typ + "/mortality")
			e.wait(`!!document.getElementById("readiness")`)
			e.save()
			var items []string
			e.js(`(async () => { await new Promise(r => setTimeout(r, 300));
				return [...document.querySelectorAll("#readiness [data-item]")].map(li => li.dataset.item + ": " + li.textContent); })()`, &items)
			if len(items) != 0 {
				t.Errorf("a blank %s's checklist: %q", c.typ, items)
			}
			if n, names := e.stillNeeded(); n != 0 {
				t.Errorf("a blank %s: %d still needed: %s", c.typ, n, names)
			}
			e.screenshot("nothing_required_" + c.typ + "_2_page")

			// Settings, Check and Run: the run finishes and writes the line.
			e.goldenSettings(run, proj, c.typ)
			e.open("/projection")
			e.checkRun()
			e.pressRun()
			if _, err := os.Stat(filepath.Join(out, c.typ)); err != nil {
				t.Errorf("the run wrote no %s folder: %v", c.typ, err)
			}
			e.screenshot("nothing_required_" + c.typ + "_3_run")
		})
	}
}
