package drift

import (
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// For each golden run's traditional lines on the run's nonforfeiture basis
// with no cash_values block (preneed, whole life, term): writing
// cash_values: nonforfeiture_minimum projects as leaving the block out
// (SPEC_F1d part 3; term.md 5.6.1).
func TestNoCashValuesEqualsNonforfeitureMinimum(t *testing.T) {
	t.Parallel()
	for _, r := range goldenRuns {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			absent, explicit := newVariant(t), newVariant(t)
			changed := false
			for _, l := range goldenLines(t, explicit.dir, r) {
				switch l.Product {
				case projection.ProductPreneed, projection.ProductWholeLife, projection.ProductTerm:
				default:
					continue
				}
				doc, _, _, err := yamlx.LoadMergedWith(l.Assumptions, assumptions.Options(nil))
				if err != nil {
					t.Fatal(err)
				}
				if at(doc, "cash_values") != nil {
					continue
				}
				base, _ := filepath.Rel(explicit.dir, l.Assumptions)
				child := l.Name + "_nf_minimum.yaml"
				explicit.write(t, child, "format_version: 2\nextends: "+base+"\ncash_values:\n  - {value: {nonforfeiture_minimum: {}}}\n")
				explicit.setLineKey(t, r.projection, l.Name, "assumptions", child)
				changed = true
			}
			if !changed {
				t.Skip("no traditional line without a cash_values block")
			}
			opts := func(o *runner.Options) { o.Sensitivities = "" }
			want, got := absent.run(t, r, opts), explicit.run(t, r, opts)
			diff, err := treeDiff(want, got, comparison{tol: tolerance(), ignore: provenance, paths: true})
			if err != nil {
				t.Fatal(err)
			}
			check(t, "no cash_values == nonforfeiture_minimum/"+r.name, diff)
		})
	}
}
