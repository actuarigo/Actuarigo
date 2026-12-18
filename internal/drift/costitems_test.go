package drift

import (
	"path/filepath"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ---- The expense and commission item options at blank == absent --------

// For each golden run: every line's expense and commission items restated
// with each EC2a option at its blank value (heaped blank, charged_back yes,
// inflation 0 on an item without one, expenses.scale 1 where the basis sets
// none), in a file over the line's assumptions, project as the same lists
// restated with the keys left out, bit for bit.
func TestCostItemOptionsAtBlankEqualAbsent(t *testing.T) {
	t.Parallel()
	for _, r := range goldenRuns {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			absent, blank := newVariant(t), newVariant(t)
			found := false
			for _, l := range goldenLines(t, absent.dir, r) {
				doc, _, _, err := yamlx.LoadMergedWith(l.Assumptions, assumptions.Options(nil))
				if err != nil {
					t.Fatal(err)
				}
				items := func(key string) []any {
					var v []any
					if n := at(doc, key); n != nil {
						if err := n.Decode(&v); err != nil {
							t.Fatal(err)
						}
					}
					return v
				}
				exp, comm := items("expenses.items"), items("commissions.items")
				if len(exp)+len(comm) == 0 {
					continue
				}
				found = true
				base, _ := filepath.Rel(absent.dir, l.Assumptions)
				child := l.Name + "_items.yaml"
				for _, c := range []struct {
					v     variant
					blank bool
				}{{absent, false}, {blank, true}} {
					e, k := restate(exp, c.blank, false), restate(comm, c.blank, true)
					m := map[string]any{}
					if len(exp) > 0 {
						setDotted(m, "expenses.items", e)
					}
					if len(comm) > 0 {
						setDotted(m, "commissions.items", k)
					}
					if c.blank && at(doc, "expenses.scale") == nil {
						setDotted(m, "expenses.scale", 1)
					}
					body, err := yaml.Marshal(m)
					if err != nil {
						t.Fatal(err)
					}
					c.v.write(t, child, "format_version: 2\nextends: "+base+"\n"+string(body))
					c.v.setLineKey(t, r.projection, l.Name, "assumptions", child)
				}
			}
			if !found {
				t.Skip("no line with items")
			}
			opts := func(o *runner.Options) { o.Sensitivities = "" }
			want, got := absent.run(t, r, opts), blank.run(t, r, opts)
			diff, err := treeDiff(want, got, comparison{tol: tolerance(), ignore: provenance, paths: true})
			if err != nil {
				t.Fatal(err)
			}
			check(t, "item options at blank/"+r.name, diff)
		})
	}
}

// restate is a list of items as decoded, each a copy: with blank, an item
// without inflation gets inflation 0, and a commission item without them
// heaped blank (null) and charged_back yes.
func restate(items []any, blank, commission bool) []any {
	out := make([]any, len(items))
	for i, it := range items {
		m := map[string]any{}
		for k, v := range it.(map[string]any) {
			m[k] = v
		}
		if blank {
			if _, ok := m["inflation"]; !ok {
				m["inflation"] = 0
			}
			if _, ok := m["heaped"]; commission && !ok {
				m["heaped"] = nil
			}
			if _, ok := m["charged_back"]; commission && !ok {
				m["charged_back"] = "yes"
			}
		}
		out[i] = m
	}
	return out
}
