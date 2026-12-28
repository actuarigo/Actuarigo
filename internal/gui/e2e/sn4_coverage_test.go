//go:build e2e && sweep

package e2e

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/inspector"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

// The SN4 walk's coverage and its tabs. A count of findings says nothing of
// a page not read, so the report tells three things apart: a finding (an
// assertion failed), an infrastructure failure (a tab crashed or reached
// its lifetime, its Chrome stopped) and incomplete coverage (a case not
// started, stopped part way or cut at its cap). Any of them fails.

// sn4Walk is one case's coverage: the routes its walk read, those the page
// did not draw (the route drew another page), and where it is.
type sn4Walk struct {
	at     string // the route being read
	queued int    // the routes found so far
	read   int
	absent []string
	done   bool   // the walk reached its end
	left   string // at its end, routes it did not reach
}

// sn4Tab is a tab a walk opened.
type sn4Tab struct {
	e              *env
	where          string
	opened, closed time.Time
}

// expect names the cases the walk must finish, before any starts.
func (s *sn4Sweep) expect(cases ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range cases {
		if s.walks[c] == nil {
			s.walks[c] = nil // not started
		}
	}
}

// begin starts a case's coverage.
func (s *sn4Sweep) begin(where string) *sn4Walk {
	w := &sn4Walk{at: "(opening)"}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.walks[where] = w
	return w
}

// next is the walk's step to the route rel, of those queued so far.
func (w *sn4Walk) next(rel string, queued int) { w.at, w.queued = rel, queued }

// finish ends a case that reached its end: every route queued was read or
// not drawn, else the cap on routes cut it.
func (w *sn4Walk) finish(queue []string) {
	w.done, w.queued = true, len(queue)
	if n := w.read + len(w.absent); n < len(queue) {
		w.left = strings.Join(queue[n:], " ")
	}
}

func (w *sn4Walk) String() string {
	return fmt.Sprintf("%d routes, %d read, %d not drawn %v", w.queued, w.read, len(w.absent), w.absent)
}

// gaps are the cases expected and not walked to their end, each in words.
func (s *sn4Sweep) gaps() []string {
	var out []string
	for where, w := range s.walks {
		switch {
		case w == nil:
			out = append(out, where+": not started")
		case !w.done:
			out = append(out, fmt.Sprintf("%s: stopped at %s, %d routes read of at least %d", where, w.at, w.read, w.queued))
		case w.left != "":
			out = append(out, fmt.Sprintf("%s: cut at its cap on routes, %d not walked: %s", where, w.queued-w.read-len(w.absent), w.left))
		}
	}
	slices.Sort(out)
	return out
}

// tab takes a new tab into the walk's care. chromedp stops reading a tab
// when its lifetime ends but leaves it open: its messages (two for each
// navigation of any tab on its Chrome) then pile up unread, and at 1,024
// chromedp stops answering for every tab on that Chrome (ACT-257). So a
// walk's tab is closed when its work is done (closeTab), and here when its
// lifetime ends. A crashed tab never answers either: it is closed at once.
func (s *sn4Sweep) tab(e *env, where string) *env {
	x := &sn4Tab{e: e, where: where, opened: time.Now()}
	s.mu.Lock()
	s.tabs = append(s.tabs, x)
	s.mu.Unlock()
	chromedp.ListenTarget(e.ctx, func(ev any) {
		if _, ok := ev.(*inspector.EventTargetCrashed); ok {
			s.mu.Lock()
			s.crashed = append(s.crashed, where+": a tab's page crashed")
			s.mu.Unlock()
			go chromedp.Cancel(e.ctx) // not here: closing waits on this listener's loop
		}
	})
	context.AfterFunc(e.ctx, func() {
		s.mu.Lock()
		x.closed = time.Now()
		s.mu.Unlock()
		chromedp.Cancel(e.ctx)
	})
	return e
}

// closeTab closes a tab whose work is done (tab says why). Its server and
// files stay to the test's end.
func (s *sn4Sweep) closeTab(e *env) { chromedp.Cancel(e.ctx) }

// broken are the infrastructure failures, each in words.
func (s *sn4Sweep) broken() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.crashed)
	for _, x := range s.tabs {
		if errors.Is(x.e.ctx.Err(), context.DeadlineExceeded) {
			end, _ := x.e.ctx.Deadline()
			out = append(out, fmt.Sprintf("%s: a tab reached its lifetime (%.0f s)", x.where, end.Sub(x.opened).Seconds()))
		}
		if g := x.e.browser.gone(); g != "" {
			out = append(out, x.where+":"+g)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// longest is the longest a tab was open.
func (s *sn4Sweep) longest() (time.Duration, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var d time.Duration
	var where string
	for _, x := range s.tabs {
		if l := x.closed.Sub(x.opened); l > d {
			d, where = l, x.where
		}
	}
	return d, where
}

// sn4LineNames are a projection's lines by name, read from its text: what
// the walk must cover, whatever the app lists.
func sn4LineNames(projection string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`(?m)^\s*- \{name: (\w+),`).FindAllStringSubmatch(projection, -1) {
		out = append(out, m[1])
	}
	return out
}

// sn4AccountingBites checks the coverage's own teeth: a case not started,
// stopped or cut is a gap whatever the findings; a crashed tab and one past
// its lifetime are infrastructure failures, and both are closed.
func sn4AccountingBites(t *testing.T) {
	t.Run("gaps", func(t *testing.T) {
		s := newSN4Sweep()
		s.expect("one:a", "one:b", "one:c", "one:d")
		for _, c := range []string{"one:a", "one:b", "one:c"} {
			w := s.begin(c)
			w.next("lapse", 2)
			w.read++
			switch c {
			case "one:a":
				w.absent = append(w.absent, "riders")
				w.finish([]string{"lapse", "riders"})
			case "one:c":
				w.finish([]string{"lapse", "riders"})
			}
		}
		s.expect("one:a") // a case under way is not reset
		want := []string{"one:b: stopped at lapse, 1 routes read of at least 2", "one:c: cut at its cap on routes, 1 not walked: riders", "one:d: not started"}
		if got := s.gaps(); !slices.Equal(got, want) {
			t.Errorf("gaps %q, want %q", got, want)
		}
		if len(s.fail) != 0 || len(s.broken()) != 0 {
			t.Errorf("a gap is also a finding %v or an infrastructure failure %v", s.fail, s.broken())
		}
	})
	t.Run("tabs", func(t *testing.T) {
		first := newEnvWith(t, emptyProjection)
		dir := strings.TrimSuffix(first.td, "/testdata")
		s := newSN4Sweep()
		closed := func(e *env, what string) {
			t.Helper()
			id := chromedp.FromContext(e.ctx).Target.TargetID
			for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
				var open []*target.Info
				if err := chromedp.Run(e.browser.ctx, chromedp.ActionFunc(func(ctx context.Context) (err error) {
					open, err = target.GetTargets().Do(ctx)
					return err
				})); err != nil {
					t.Fatal(err)
				}
				if e.ctx.Err() != nil && !slices.ContainsFunc(open, func(x *target.Info) bool { return x.TargetID == id }) {
					return
				}
				if time.Now().After(end) {
					t.Fatalf("%s: the tab is still open", what)
				}
			}
		}
		done := s.tab(newEnvOn(t, dir), "done")
		done.open("/sensitivities/all")
		s.closeTab(done)
		closed(done, "its work done")
		if b := s.broken(); len(b) != 0 {
			t.Errorf("a tab closed when done is an infrastructure failure: %q", b)
		}
		old := s.tab(newEnvOnWithTimeout(t, dir, 2*time.Second), "old")
		closed(old, "past its lifetime")
		crash := s.tab(newEnvOn(t, dir), "crash")
		go chromedp.Run(crash.ctx, chromedp.ActionFunc(func(ctx context.Context) error { return page.Crash().Do(ctx) }))
		closed(crash, "crashed")
		b := strings.Join(s.broken(), "; ")
		if !strings.Contains(b, "crash: a tab's page crashed") || !strings.Contains(b, "old: a tab reached its lifetime") || strings.Contains(b, "done") {
			t.Errorf("infrastructure failures: %s", b)
		}
	})
}
