//go:build e2e && sweep

package e2e

import (
	"cmp"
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

// tg2Actions are the New table actions each new product and each asset
// class offers, at least: an input the walk stops reaching (a page not
// drawn, a field gone) fails by count, however many others it finds. A new
// input raises its line's count here. (Each part of a block, a crediting's
// spread, counts by its own key, never the block's: ACT-427.) Every field reached is also held to
// its own New table… (tg2Found.add), so a shortfall there has its name.
var tg2Actions = map[string]int{
	"preneed": 27, "whole_life": 27, "term": 24, "endowment": 27, "spia": 7, "fda": 37, "fia": 38, "ul": 46, "iul": 46, "iswl": 28,
	"Bonds": 4, "Commercial mortgage loans": 8, "CMBS": 7, "CLO": 3, "ABS": 3, "Structured": 7, "Schedule BA debt": 4, "External cash flows": 3,
}

// tg2Found is what a walk found of one product or class: the New table
// routes, and each field whose table could not be created, by name.
type tg2Found struct {
	links           map[string]bool
	fields, offered int // the source fields walked; those that offer Table…
	noPage          int // offer Table…, with no table page of their own (an in-force record's field)
	short           []string
}

// add accounts for one input: a source field that offers Table… and has a
// table page (its key) must have shown New table… in its drawer.
func (f *tg2Found) add(page string, in walkInput) {
	if in.Kind != "field" {
		return
	}
	f.fields++
	at := page + " · " + in.Label + ": "
	if in.Menu == "did not open" {
		f.short = append(f.short, at+"its source menu did not open")
		return
	}
	if !slices.Contains(in.Offers, "Table") {
		return
	}
	f.offered++
	switch {
	case in.Drawer != "drawer":
		f.short = append(f.short, at+"Table… opens "+cmp.Or(in.Drawer, "nothing"))
	case in.NewTable != "":
		f.links[in.NewTable] = true
	case in.TableKey != "":
		f.short = append(f.short, at+"no New table… in its drawer (its table page: "+in.TableKey+")")
	default:
		f.noPage++
	}
}

func TestTG2SweepNewTables(t *testing.T) {
	const groups = "Table|Shape|Values|Read-back"
	const rows = "Rows|Columns|Varies by|Between rows|Past the last row"
	var compare sync.Mutex
	verify := func(t *testing.T, makeEnv func() *env, typ string, found *tg2Found, side *tg2Shape) {
		t.Helper()
		links := found.links
		t.Logf("%d source fields, %d offer Table… (%d with no table page), %d New table actions", found.fields, found.offered, found.noPage, len(links))
		if len(links) == 0 {
			t.Errorf("the walk found no New table actions")
		}
		for _, s := range found.short {
			t.Errorf("a New table action not found: %s", s)
		}
		if want := tg2Actions[typ]; want < 1 || len(links) < want {
			t.Errorf("the walk found %d New table actions, want at least %d (tg2Actions)", len(links), want)
		}
		var e *env
		gone := 0
		for i, link := range slices.Sorted(maps.Keys(links)) {
			if i%30 == 0 {
				e = makeEnv()
			}
			if unsaved := strings.Contains(link, "strategies[0]") && strings.Contains(link, "/fixed/"); unsaved {
				// The walk turned the fixed account on and saved nothing: opened
				// again in a new browser, its strategy is not there, and the page
				// says so (keyPlace, web/tablepage.js).
				e.open(strings.TrimPrefix(link, "#"))
				e.wait(`!!document.querySelector(".ktablepage [data-table-err]")`)
				if said := e.textOfSel(".ktablepage [data-table-err]"); !strings.Contains(said, "no longer there") {
					t.Errorf("%s of a strategy never saved says %q", link, said)
				}
				gone++
				continue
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
		t.Logf("compared %d New table pages, %d of items never saved", len(links)-gone, gone)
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
			found := &tg2Found{links: map[string]bool{}}
			walkProduct(fresh, name, false, found.add)
			verify(t, fresh, typ, found, &policy)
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
			found := &tg2Found{links: map[string]bool{}}
			walkClass(e, fresh, c.typ, c.class, "", func(page string, p classPage) {
				for _, in := range p.inputs {
					found.add(page, in)
				}
			})
			verify(t, fresh, c.typ, found, &holdings)
			compare.Lock()
			defer compare.Unlock()
			if !strings.Contains(holdings.RowOptions, "Tenor") || !strings.Contains(holdings.ColumnOptions, "Tenor") {
				t.Errorf("the holdings axes lack tenor: %+v", holdings)
			}
		})
	}
}

// The walk reads a drawer that is slow to list its tables, and says so when
// one never does: it once gave the list half a second, then took the input
// to have no New table action (ACT-257).
func TestTG2WalkSlowDrawer(t *testing.T) {
	// walk is the walk's answer on the page with GET /api/tables held (ms)
	// or refused.
	walk := func(t *testing.T, hold string) *tg2Found {
		e := newEnvWith(t, emptyProjection)
		e.newProduct("spia", "new_spia")
		e.walkRoute("/product/new_spia/mortality")
		e.js(`(() => { const f = window.fetch; window.fetch = async (...a) => {
			if (!String(a[0]).includes("/api/tables")) return f(...a);
			`+hold+`
		}; return true; })()`, nil)
		var res walkPage
		e.js(strings.ReplaceAll(standardWalk, "LINE", "new_spia"), &res)
		found := &tg2Found{links: map[string]bool{}}
		for _, in := range res.Inputs {
			found.add("mortality", in)
		}
		if found.offered == 0 {
			t.Fatalf("the page offers no Table…: %+v", res.Inputs)
		}
		return found
	}
	t.Run("slow", func(t *testing.T) {
		found := walk(t, `await new Promise((r) => setTimeout(r, 1500)); return f(...a);`)
		if len(found.short) > 0 || len(found.links) == 0 {
			t.Errorf("a drawer listing its tables after 1.5 s: %d New table actions of %d fields, short %q", len(found.links), found.offered, found.short)
		}
	})
	t.Run("never", func(t *testing.T) {
		found := walk(t, `return new Response('{"error": "no tables"}', { status: 500, headers: { "Content-Type": "application/json" } });`)
		if len(found.links) > 0 || len(found.short) != found.offered {
			t.Errorf("a drawer that lists no tables: %d New table actions, %d of %d fields reported: %q", len(found.links), len(found.short), found.offered, found.short)
		}
	})
}
