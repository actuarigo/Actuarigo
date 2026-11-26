//go:build e2e && sweep

package e2e

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

type tg2Shape struct {
	Groups, Rows, RowOptions, ColumnOptions, BetweenOptions string
	Row, Column, Between, PastRow                           string
}

func (e *env) tg2Shape(route string) tg2Shape {
	e.t.Helper()
	route = strings.TrimPrefix(route, "#")
	if e.loaded {
		e.walkRoute(route)
	} else {
		e.open(route)
	}
	e.wait(`location.hash === ` + jsString("#"+route) + ` && !!document.querySelector("[data-shape-rows]")`)
	var shape tg2Shape
	e.js(`(() => {
		const p = document.querySelector("[data-table-page-of]"), q = (s) => p.querySelector(s);
		const options = (s) => [...q(s).options].map(o => o.textContent).join("|");
		return {
			Groups: [...p.querySelectorAll("[data-group]")].map(x => x.dataset.group).join("|"),
			Rows: [...p.querySelectorAll("[data-shape-row]")].map(x => x.dataset.shapeRow).join("|"),
			RowOptions: options("[data-shape-rows]"), ColumnOptions: options("[data-shape-cols]"),
			BetweenOptions: options("[data-shape-between]"), Row: q("[data-shape-rows]").value,
			Column: q("[data-shape-cols]").value, Between: q("[data-shape-between]").value,
			PastRow: q("[data-shape-past]").textContent
		};
	})()`, &shape)
	return shape
}

func TestTG2SweepNewTables(t *testing.T) {
	const groups = "Table|Shape|Values|Read-back"
	const rows = "Rows|Columns|Varies by|Between rows|Past the last row"
	var compare sync.Mutex
	verify := func(t *testing.T, makeEnv func() *env, links map[string]bool, side *tg2Shape) {
		t.Helper()
		if len(links) == 0 {
			t.Fatal("the walk found no New table actions")
		}
		var e *env
		for i, link := range slices.Sorted(maps.Keys(links)) {
			if i%30 == 0 {
				e = makeEnv()
			}
			s := e.tg2Shape(link)
			if s.Groups != groups || s.Rows != rows || s.Row != "" || s.Column != "" || s.Between != "step" || s.PastRow != "Holds the last row" {
				t.Errorf("%s starts as %+v", link, s)
			}
			compare.Lock()
			if *side == (tg2Shape{}) {
				*side = s
			} else if s != *side {
				t.Errorf("%s has a different table page: %+v, want %+v", link, s, *side)
			}
			compare.Unlock()
		}
		t.Logf("compared %d New table pages", len(links))
	}

	var policy, holdings tg2Shape
	for _, typ := range ui02Types {
		t.Run(typ, func(t *testing.T) {
			name := "new_" + typ
			var model string
			fresh := func() *env {
				if model != "" {
					return newEnvOn(t, model)
				}
				e := newEnvWith(t, emptyProjection)
				e.newProduct(typ, name)
				model = filepath.Dir(e.td)
				return e
			}
			links := map[string]bool{}
			walkProduct(fresh, name, false, func(_ string, in walkInput) {
				if in.NewTable != "" {
					links[in.NewTable] = true
				}
			})
			verify(t, fresh, links, &policy)
		})
	}
	seen := map[string]bool{}
	for _, c := range walkCases {
		if seen[c.typ] {
			continue
		}
		seen[c.typ] = true
		t.Run(c.typ, func(t *testing.T) {
			e, model := newStarterEnv(t, c.starter)
			if c.setup != nil {
				c.setup(t, e, model)
			}
			fresh := func() *env { return startStarter(t, model) }
			links := map[string]bool{}
			walkClass(e, fresh, c.typ, c.class, "", func(_ string, p classPage) {
				for _, in := range p.inputs {
					if in.NewTable != "" {
						links[in.NewTable] = true
					}
				}
			})
			verify(t, fresh, links, &holdings)
			compare.Lock()
			defer compare.Unlock()
			if !strings.Contains(holdings.RowOptions, "Tenor") || !strings.Contains(holdings.ColumnOptions, "Tenor") {
				t.Errorf("the holdings axes lack tenor: %+v", holdings)
			}
		})
	}
}
