package period

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// ST1a: a line in no entity (a two-entity model whose blocks leave it out)
// is valued by no basis: one requirement per basis naming it, and sign-off
// waits on it. With the line mapped, none.
func TestLineInNoEntityIsARequirement(t *testing.T) {
	// named: the setup names the basis's entities (scope: {t: {entities:
	// [re_bm]}}); the line in no entity is a requirement there too.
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
		want := []string{"t: term_b is in no entity, so t does not value it"}
		if mapped {
			want = nil
		}
		if !slices.Equal(res.Open, want) {
			t.Errorf("mapped %v: open %q, want %q", mapped, res.Open, want)
		}
		err = p.Sign("A. Actuary")
		if mapped && err != nil {
			t.Errorf("mapped: sign-off refused: %v", err)
		}
		if !mapped && err == nil {
			t.Error("sign-off does not wait on the line in no entity")
		}
		// The period's one note names the item (ST1a follow-up).
		var un signUnavailable
		if !mapped && errors.As(err, &un) && un.reason != "term_b is in no entity, so this period does not value it. Give it an entity on Structure › Mapping, then run this period before signing." {
			t.Errorf("note %q", un.reason)
		}
	}
}
