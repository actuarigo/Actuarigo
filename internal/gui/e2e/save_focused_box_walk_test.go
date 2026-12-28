//go:build e2e && sweep

package e2e

import (
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// ACT-449, every page: a value typed in a box and saved by the keyboard with
// the caret still in it saves what the same value saves once the box is left.
// (The file format wizard, whose boxes save nothing until the format is whole,
// has tests of its own: save_focused_box_test.go.)

// sfWalk is a model and the pages walked: from the first ones, every link on
// a page or its index that follow matches. pages is the fewest it must see,
// boxes the fewest it must save.
type sfWalk struct {
	name, follow string
	env          func(t *testing.T) *env
	first        []string
	pages, boxes int
}

func TestSaveKeyWalk(t *testing.T) {
	const lifetime = 40 * time.Minute
	fixture := func(f string) func(t *testing.T) *env {
		return func(t *testing.T) *env {
			return newModelEnvWithTimeout(t, lifetime, "e2e_run.yaml", "projection: reporting/"+f+"/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", nil)
		}
	}
	starter := func(folder string) func(t *testing.T) *env {
		return func(t *testing.T) *env {
			_, model := newStarterEnv(t, folder)
			dir := filepath.Dir(filepath.Dir(filepath.Dir(model)))
			return startServerWithTimeout(t, chrome(), model, userDirs{config: filepath.Join(dir, "config"), home: dir}, nil, func(s *gui.Server) { s.OpenRunFile(filepath.Join(model, "e2e_run.yaml")) }, lifetime)
		}
	}
	products := func(t *testing.T) *env { return newEnvSetUpFor(t, e2eProjection, nil, nil, lifetime) }
	line := func(name string, pages, boxes int) sfWalk {
		return sfWalk{name: name, pages: pages, boxes: boxes, follow: `^/product/` + name + `(/|$)`, env: products, first: []string{"/product/" + name + "/policies"}}
	}
	walks := []sfWalk{
		{name: "ebs", follow: `^/valuation/ebs(/|$)`, env: fixture("ebs"), first: []string{"/valuation/ebs"}, pages: 15, boxes: 15},
		{name: "ifrs17", follow: `^/valuation/ifrs17(/|$)`, env: fixture("ifrs17"), first: []string{"/valuation/ifrs17"}, pages: 11, boxes: 6},
		{name: "us_stat", follow: `^/valuation/a_stat(/|$)`, env: fixture("us_stat_two_entities"), first: []string{"/valuation/a_stat"}, pages: 17, boxes: 15},
		{name: "structure", follow: `^/structure/`, env: func(t *testing.T) *env { return groupModelEnv(t, true) }, first: []string{"/structure/entities", "/structure/mapping"}, pages: 5, boxes: 5},
		{name: "classes", follow: `^/(assets|portfolio|asset)(/|$)`, env: starter("assets_coverage"), first: []string{"/assets/classes", "/asset/Bonds/credit", "/assets/portfolios"}, pages: 61, boxes: 30},
		{name: "strategies", follow: `^/strategy/`, env: starter("alm"), first: []string{"/assets/strategies"}, pages: 3, boxes: 14},
		{name: "projection", follow: `^/projection/`, env: products, first: []string{"/projection/e2e_run/dates"}, pages: 8, boxes: 6},
		{name: "sensitivities", follow: `^/(sensitivity|sensitivities)/`, env: products, first: []string{"/sensitivities/all"}, pages: 22, boxes: 6},
		{name: "new sales", follow: `^/product/fda/policies/new_sales`, env: func(t *testing.T) *env { e, _ := act383Sales(t, act383Years); return e }, first: []string{"/product/fda/policies/new_sales"}, pages: 2, boxes: 3},
	}
	walks = append(walks, line("preneed", 22, 15), line("term", 28, 22), line("spia", 14, 9), line("fda", 35, 30), line("ul", 44, 50), line("ulsg", 45, 50), line("fia", 57, 70),
		line("iul", 58, 70), line("iswl", 40, 50), line("endowment", 33, 28), line("preneed_re", 26, 22))
	for _, w := range walks {
		t.Run(w.name, func(t *testing.T) {
			e := w.env(t)
			follow := regexp.MustCompile(w.follow)
			seen, queue, saved, not := map[string]bool{}, slices.Clone(w.first), map[string]int{}, map[string]string{}
			for len(queue) > 0 {
				route := queue[0]
				queue = queue[1:]
				if seen[route] {
					continue
				}
				seen[route] = true
				e.open(route)
				e.sfRest()
				// (A route may go on to another: a product's, to one of its sections.)
				var at string
				if e.js(`location.hash.slice(1)`, &at); at != route && !strings.Contains(route, "?") {
					if route = at; seen[route] {
						continue
					}
					seen[route] = true
				}
				var links []string
				e.js(`[...document.querySelectorAll("#main a[href^='#/'], #rail a[href^='#/']")].map((a) => a.getAttribute("href").slice(1).split("?")[0])`, &links)
				for _, l := range links {
					// (The fixture's sensitivities name a product its projection has not.)
					if follow.MatchString(l) && !seen[l] && !strings.Contains(l, "/product/whole_life") {
						queue = append(queue, l)
					}
				}
				e.sfPage(route, saved, not)
			}
			n := 0
			for _, x := range saved {
				n += x
			}
			t.Logf("%d pages; %d boxes saved, by kind %v", len(seen), n, saved)
			for _, k := range slices.Sorted(maps.Keys(not)) {
				t.Logf("saves nothing: %s: %s", k, not[k])
			}
			if len(seen) < w.pages || n < w.boxes {
				t.Errorf("%d pages walked and %d boxes saved, want at least %d and %d", len(seen), n, w.pages, w.boxes)
			}
		})
	}
}
