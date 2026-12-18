package period

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// ACT-53: a line in no entity (a two-entity model whose blocks leave it out)
// is valued by no basis, and no valuation covers it: it never stops sign-off.
// Each basis says it once as information, never as an open requirement.
// With the line mapped, nothing is said.
func TestLineInNoEntityDoesNotStopSignOff(t *testing.T) {
	// named: the setup names the basis's entities (entities: [re_bm]); blank,
	// every entity. Neither covers a line in no entity.
	for _, c := range []struct{ mapped, named bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		mapped := c.mapped
		m, setup := fixture(t, testPlan)
		dir := filepath.Dir(m.Projection)
		if c.named {
			file := write(t, filepath.Join(dir, "reporting.yaml"), "format_version: 1\nbasis: regimes/t\nhorizon_years: 10\ncloses: periods\nentities: [re_bm]\n")
			var err error
			if setup, err = reporting.LoadSetup(file, "v"); err != nil {
				t.Fatal(err)
			}
		}
		write(t, filepath.Join(dir, "entities.yaml"), "format_version: 1\nentities:\n  - {name: re_bm, year_end: 12-31}\n  - {name: other}\n")
		blocks := "format_version: 1\nblocks:\n  - {name: a, entity: re_bm, fungibility: pooled, lines: [term]}\n"
		if mapped {
			blocks += "  - {name: b, entity: other, fungibility: pooled, lines: [term_b]}\n"
		}
		write(t, filepath.Join(dir, "blocks.yaml"), blocks)
		line := func(name string) string {
			return "  - name: " + name + "\n    product: term\n    inforce: inforce/term.csv\n    inforce_layout: inforce/layout.yaml\n    assumptions: term.yaml\n"
		}
		write(t, m.Projection, "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\n"+
			"valuations: [{name: v, file: reporting.yaml}]\nstructure: {entities: entities.yaml, blocks: blocks.yaml}\nlines_of_business:\n"+line("term")+line("term_b"))
		f := open(t, setup, m)
		p, err := f.New(m, "2026-01-31", "")
		if err != nil {
			t.Fatal(err)
		}
		res, err := p.Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Failed) != 0 {
			t.Fatalf("mapped %v: failed %v", mapped, res.Failed)
		}
		if len(res.Open) != 0 {
			t.Errorf("mapped %v named %v: open %q, want none", mapped, c.named, res.Open)
		}
		req, err := p.ReadRequirements(ReadbackOptions{})
		if err != nil {
			t.Fatal(err)
		}
		said := slices.Contains(req.Information, "term_b: in no entity, so t does not value it")
		if said == mapped {
			t.Errorf("mapped %v named %v: information %q", mapped, c.named, req.Information)
		}
		if err := p.Sign("A. Actuary"); err != nil {
			t.Errorf("mapped %v named %v: sign-off refused: %v", mapped, c.named, err)
		}
	}
}
