//go:build e2e && sweep

package e2e

import (
	"strings"
	"sync"
	"testing"
)

// fixtureRulePage keeps the saved and switched-on states distinct. UI01 reads
// the switched-on snapshot; UI02 checks both, including its Policies and
// Reinsurance pages. Each checker retains its own assertions and diagnostics.
type fixtureRulePage struct {
	route      string
	before, on rulePage
	switched   bool
	dialog     string
}

type fixtureObservations struct {
	pages  []fixtureRulePage
	sweep  []sweepPage
	errors []string
}

type fixtureEntry struct {
	done        chan struct{}
	observation fixtureObservations
	complete    bool
}

// Only the two featuresProjection consumers share this cache. No observation
// from a different projection, product or editing walk is substituted. Entries
// are immutable after publication and live only while these test invocations
// are active, so -count reruns and standalone -run selections start fresh.
var fixtureSnapshots = struct {
	sync.Mutex
	users   int
	entries map[string]*fixtureEntry
}{}

func useFixtureSnapshots(t *testing.T) {
	fixtureSnapshots.Lock()
	fixtureSnapshots.users++
	fixtureSnapshots.Unlock()
	t.Cleanup(func() {
		fixtureSnapshots.Lock()
		defer fixtureSnapshots.Unlock()
		fixtureSnapshots.users--
		if fixtureSnapshots.users == 0 {
			fixtureSnapshots.entries = nil
		}
	})
}

func fixtureSnapshot(t *testing.T, line string) fixtureObservations {
	t.Helper()
	// Every consumer honors the harness's skip/required-browser policy before
	// using the cache, including when another consumer would have skipped.
	needChrome(t)
	// Callers mark themselves parallel before taking this lock or making an
	// env. A producer never depends on a sibling starting: either consumer
	// can collect a missing line, even when it is the only selected test.
	fixtureSnapshots.Lock()
	if fixtureSnapshots.entries == nil {
		fixtureSnapshots.entries = map[string]*fixtureEntry{}
	}
	entry, exists := fixtureSnapshots.entries[line]
	if !exists {
		entry = &fixtureEntry{done: make(chan struct{})}
		fixtureSnapshots.entries[line] = entry
	}
	fixtureSnapshots.Unlock()
	if !exists {
		// Fatal/Goexit must release consumers too; never publish a partial pass.
		defer close(entry.done)
		e := newEnvWith(t, featuresProjection)
		entry.observation = e.collectFixture(line)
		entry.observation.errors = append([]string(nil), e.errors...)
		entry.complete = true
	} else {
		<-entry.done
		if !entry.complete {
			t.Fatal("shared fixture walk did not complete: " + line)
		}
	}
	return entry.observation
}

// collectRuleLine follows the original UI02 discovery order. Reading sweepJS
// adds no clicks or writes. Thus UI01's compatible observation does not require
// drawing the same fixture pages for a second browser walk.
func (e *env) collectRuleLine(line string, withSweep bool) []fixtureRulePage {
	return e.collectPages(line, withSweep).pages
}

func (e *env) collectFixture(line string) fixtureObservations {
	return e.collectPages(line, true)
}

func (e *env) collectPages(line string, withSweep bool) fixtureObservations {
	e.t.Helper()
	e.open("/product/" + line)
	e.wait(`location.hash.startsWith("#/product/` + line + `/") && !!document.getElementById("page-title")`)
	var ids []string
	e.js(`[...document.querySelectorAll("#rail nav.list a")].map(a => a.dataset.section)`, &ids)
	var out fixtureObservations
	visit := func(route string) []string {
		e.toSection(route)
		p := fixtureRulePage{route: route}
		e.js(ruleJS, &p.before)
		e.ruleShot(line + "_" + route)
		e.js(`(() => { const d = document.querySelector("dialog[open]"); return d ? d.textContent.slice(0, 120) : ""; })()`, &p.dialog)
		if p.dialog == "" && !strings.HasPrefix(route, "policies") && !strings.HasPrefix(route, "reinsurance") {
			e.switchAllOn()
			p.switched = true
			e.js(ruleJS, &p.on)
			e.ruleShot(line + "_" + route + "_on")
			if withSweep {
				var s sweepPage
				e.js(sweepJS, &s)
				out.sweep = append(out.sweep, s)
			}
		}
		out.pages = append(out.pages, p)
		if p.dialog != "" {
			return nil
		}
		var subs []string
		e.js(`[...document.querySelectorAll("#main .kpage a.row[data-sub]")].map(a => a.dataset.sub)`, &subs)
		return subs
	}
	for _, id := range ids {
		for _, sub := range visit(id) {
			if out.pages[len(out.pages)-1].dialog != "" {
				return out
			}
			visit(id + "/" + sub)
		}
		if out.pages[len(out.pages)-1].dialog != "" {
			return out
		}
	}
	return out
}
