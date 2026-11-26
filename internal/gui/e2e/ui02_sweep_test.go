//go:build e2e && sweep

package e2e

import (
	"os"
	"sync"
	"testing"
)

// ruleLine checks every section and sub-page of a line's product page,
// with its switches as saved and then each switched on; insets collects
// each inline grid's inset.
func (e *env) ruleLine(line string, insets map[string][]string, fresh bool) {
	e.t.Helper()
	e.checkRuleLine(line, insets, fresh, e.collectRuleLine(line, false))
}

func (e *env) checkRuleLine(line string, insets map[string][]string, fresh bool, pages []fixtureRulePage) {
	e.t.Helper()
	for _, page := range pages {
		route := page.route
		p := e.checkRulePage(line+" "+route, page.before)
		if fresh && p.Legacy {
			e.t.Errorf("%s %s: a new product shows the older-key banner", line, route)
		}
		dialog := page.dialog
		if dialog != "" {
			e.t.Fatalf("%s %s: a dialog is open, the page was not reached: %s", line, route, dialog)
		}
		if !page.switched {
			continue
		}
		p = e.checkRulePage(line+" "+route+" (switches on)", page.on)
		for _, in := range p.Insets {
			if in != "15/15" && in != "35/15" && !insetOpen[route] {
				e.t.Errorf("%s %s: an inline grid inset %s (left/right from its group), not 15/15", line, route, in)
			}
			insets[in] = append(insets[in], line+" "+route)
		}
	}
	e.noErrors("rule " + line)
}

// ui02Types are the product types a new empty product is made of.
var ui02Types = []string{"preneed", "whole_life", "term", "endowment", "spia", "fda", "fia", "ul", "iul", "iswl"}

// insetsSeen gathers each inline grid's inset across a test's subtests
// (each page fails on its own; this logs the whole picture).
type insetsSeen struct {
	mu sync.Mutex
	at map[string][]string
}

func newInsets(t *testing.T) *insetsSeen {
	s := &insetsSeen{at: map[string][]string{}}
	t.Cleanup(func() {
		for k, v := range s.at {
			t.Logf("grids inset %s: %d pages", k, len(v))
		}
	})
	return s
}

func (s *insetsSeen) add(got map[string][]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range got {
		s.at[k] = append(s.at[k], v...)
	}
}

// Every product type, new and empty: each in an env of its own (an env
// lasts four minutes).
func TestUI02SweepNewProducts(t *testing.T) {
	parallel(t)
	seen := newInsets(t)
	for _, typ := range ui02Types {
		t.Run(typ, func(t *testing.T) {
			e := newEnvWith(t, emptyProjection)
			name := "new_" + typ
			insets := map[string][]string{}
			e.newProduct(typ, name)
			e.ruleLine(name, insets, true)
			seen.add(insets)
		})
	}
}

// Every fixture line (the tests' demo model: one of each product type,
// preneed, FDA, FIA and UL among them), each in an env of its own.
func TestUI02SweepFixtures(t *testing.T) {
	useFixtureSnapshots(t)
	parallel(t)
	seen := newInsets(t)
	for _, line := range sweepLines {
		t.Run(line, func(t *testing.T) {
			parallel(t)
			insets := map[string][]string{}
			if os.Getenv("E2E_SHOTS") != "" {
				e := newEnvWith(t, featuresProjection)
				e.ruleLine(line, insets, false)
			} else {
				snapshot := fixtureSnapshot(t, line)
				e := &env{t: t, errors: append([]string(nil), snapshot.errors...)}
				e.checkRuleLine(line, insets, false, snapshot.pages)
			}
			seen.add(insets)
		})
	}
}
