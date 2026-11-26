//go:build e2e && sweep

package e2e

import (
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

// TB4 (TB4_sweep §1): the UI03/UI04/AC4 walk
// (standardWalk) over every section and sub-page of a new product of each
// type, the fixture lines and one asset class of each type also checks
// the series' field: every field not on Default is tinted and none on
// Default is (D11; a typed name or month stays untinted on Value, the
// decision of 2026-11-09); In-force column opens its flyout with a search box
// (D2); Table… opens the drawer (D3); a field on Table opens its table
// page (D4); Varies by… opens the field picker in place, a varied field
// opens its rows in place with a source field on each, and a field varied
// for real shows its rows in place (D13); the UI02 rule holds on every
// page walked. The five entries (D1) and the grids (D5) are the UI03 and
// AC4 checks.

// tb4Sweep gathers what the walk finds, across a test's subtests: each
// shortfall once, with the lines or classes it is on.
type tb4Sweep struct {
	mu     sync.Mutex
	short  map[string]map[string]bool // "page · label: what" -> where
	logged map[string]map[string]bool // walked but not a failure: logged for the report
	open   map[string]map[string]bool // to decide: Convert or Unique
	opens  map[string]string          // a table page a field leads to -> the field
	tables map[string]bool            // a page walked -> it draws a table page
	fields int
}

func newTB4Sweep() *tb4Sweep {
	return &tb4Sweep{short: map[string]map[string]bool{}, logged: map[string]map[string]bool{}, open: map[string]map[string]bool{}, opens: map[string]string{}, tables: map[string]bool{}}
}

func (s *tb4Sweep) add(to map[string]map[string]bool, k, where string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if to[k] == nil {
		to[k] = map[string]bool{}
	}
	to[k][where] = true
}

// tb4Unique are the TB4 sign-offs of the field checks, as uniqueInputs
// are of the five entries: a page (a regexp on the route after the line
// or class), an input's label (a regexp) and the check, with the reason.
var tb4Unique = []struct{ page, label, check, why string }{}

// tb4Reported are shortfalls the walk found that TB4 did not fix (each
// outside the series, or not a small fix), reported for review in
// TB4's report: the walk logs them, it does not fail on them. A page
// (regexp), a label (regexp), the check and what was found.
var tb4Reported = []struct{ page, label, check, what string }{}

// tb4RuleReported are breaks of the UI02 rule the walk found on pages
// the UI02 sweep does not open (a line based on another, an item page),
// outside the series: reported for review, logged, not failed (a
// regexp on the break's words).
var tb4RuleReported = []struct{ re, what string }{
	{`: 2 notes: \[.*"#based-on: `, "a line based on another shows its Based on note beside the page's own note (two notes)"},
	{`policies/inforce: an engine key: (graded_schedule|rop_flag): `, "the In-force file page's used-by line names an attribute by its key (as graded_schedule, as rop_flag)"},
}

// rules checks the page against the UI02 rule: each break fails, but
// those reported for review (tb4RuleReported), which are logged.
func (s *tb4Sweep) rules(e *env, where, at string) {
	e.t.Helper()
	_, breaks := e.ruleBreaks(where + " · " + at)
	for _, b := range breaks {
		reported := ""
		for _, r := range tb4RuleReported {
			if regexpMatch(r.re, b) {
				reported = r.what
			}
		}
		if reported == "" {
			e.t.Errorf("%s", b)
			continue
		}
		s.add(s.open, fmt.Sprintf("%s (UI02 rule; outside the series, not fixed in TB4): %s", reported, regexp.MustCompile(`^\S+ · `).ReplaceAllString(b, "")), where)
	}
}

func tb4ReportedAs(page, label, check string) string {
	for _, r := range tb4Reported {
		if r.check == check && regexpMatch(r.page, page) && regexpMatch(r.label, label) {
			return r.what
		}
	}
	return ""
}

func tb4SignedOff(page, label, check string) bool {
	for _, u := range tb4Unique {
		if u.check == check && regexpMatch(u.page, page) && regexpMatch(u.label, label) {
			return true
		}
	}
	return false
}

// field checks one input the walk found on a page (rel, the route after the
// line or class) of where.
// waive are the checks an input on the open questions skips:
// the one the question is about (D1, the menu, is the UI03 check's; D13
// where the question is about Varies by…); every other check runs.
func (s *tb4Sweep) field(where, rel string, in walkInput, waive ...string) {
	if in.Kind != "field" {
		return
	}
	s.mu.Lock()
	s.fields++
	s.mu.Unlock()
	fail := func(check, what string) {
		if slices.Contains(waive, check) {
			s.add(s.logged, fmt.Sprintf("%s · %s: %s (waived: an open question on it)", rel, in.Label, what), where)
			return
		}
		if tb4SignedOff(rel, in.Label, check) {
			return
		}
		if r := tb4ReportedAs(rel, in.Label, check); r != "" {
			s.add(s.open, fmt.Sprintf("%s · %s: %s (%s; not fixed in TB4)", rel, in.Label, r, check), where)
			return
		}
		s.add(s.short, fmt.Sprintf("%s · %s: %s", rel, in.Label, what), where)
	}
	// D11: purple means set. A Value box left empty is blank (white, as
	// Default); a grey field (inherited, disabled) is neither.
	// A typed name or month is untinted on Value (decided 2026-11-09:
	// purple for numbers and rates only, for now).
	if !in.Grey && in.Text && in.Source == "value" {
		if in.Tinted {
			fail("D11", "a typed name or month, tinted on Value (D11: numbers and rates only)")
		}
	} else if !in.Grey {
		if in.Source == "default" && in.Tinted {
			fail("D11", "tinted on Default (D11)")
		}
		if in.Source != "default" && in.Source != "" && !in.Tinted && !in.Empty && !in.Amber && !in.Unmapped {
			fail("D11", "not tinted on "+in.Source+" (D11)")
		}
	}
	// D2: In-force column is one entry, its flyout with a search box.
	if slices.Contains(in.Offers, "In-force") && in.Flyout != "search" && in.Flyout != "disabled" {
		fail("D2", "In-force column: "+in.Flyout+" (D2: the flyout with a search box)")
	}
	// D3: Table… opens the drawer.
	if slices.Contains(in.Offers, "Table") && in.Drawer != "drawer" {
		what := in.Drawer
		if what == "" {
			what = "no Table… entry"
		}
		fail("D3", "Table… opens "+what+" (D3: the drawer)")
	}
	// D4: a field on Table opens its table page when clicked.
	if in.Source == "table" {
		if in.Opens == "-" || in.Opens == "" {
			fail("D4", "on Table, but clicking it opens no table page (D4)")
		} else {
			s.mu.Lock()
			s.opens[strings.TrimPrefix(strings.SplitN(in.Opens, "?", 2)[0], "#")] = where + " · " + rel + " · " + in.Label
			s.mu.Unlock()
		}
	}
	// D13: Varies by… opens the field picker in place.
	if slices.Contains(in.Offers, "Varies by") {
		switch {
		case in.Varies == "picker" || in.Varies == "on" || in.Varies == "disabled":
		case in.Varies == "the rules editor in place" && in.Source == "varies":
			// A field already varied: Varies by… opens its whole rule list in
			// place, as Show as rules does.
		case in.Varies == "the rules editor in place":
			// A list by year, or a field already a list of rules: its whole
			// rule list in place. To decide: convert or unique.
			s.add(s.open, fmt.Sprintf("%s · %s: Varies by… opens the rules editor in place (D13's rows are a number's): convert or unique?", rel, in.Label), where)
		case strings.HasPrefix(in.Varies, "not reached"):
			s.add(s.logged, fmt.Sprintf("%s · %s: Varies by… %s", rel, in.Label, in.Varies), where)
		default:
			fail("D13", "Varies by… opens "+in.Varies+" (D13: in place)")
		}
	}
}

// page checks a page's varied fields and its probe (D13), and notes
// whether it draws a table page (D4).
func (s *tb4Sweep) page(where, route, rel string, p walkPage) {
	s.mu.Lock()
	s.tables[route] = s.tables[route] || p.TablePage
	s.mu.Unlock()
	for _, v := range p.Varied {
		switch v.View {
		case "expanded":
			if v.Rows == 0 || v.Fields != v.Rows || !v.Bar || !v.Readback || !v.Rules {
				if !tb4SignedOff(rel, v.Label, "D13") {
					s.add(s.short, fmt.Sprintf("%s · %s: opened in place, %d rows, %d with a source field, bar %v, read-back %v, Show as rules %v (D13)", rel, v.Label, v.Rows, v.Fields, v.Bar, v.Readback, v.Rules), where)
				}
			}
		case "rules":
			s.add(s.logged, fmt.Sprintf("%s · %s: varied by more than one field, shown as rules", rel, v.Label), where)
		}
	}
	for _, pr := range p.Probes {
		pr := pr
		switch r := pr.Result; {
		case r == "rows in place", r == "a table varying by the field":
			// TB2a's rows (a number); a list by year varied is a Table that
			// varies by the field (TB3, D9).
		case r == "no field to pick", r == "no values in the file to make rows of":
			s.add(s.logged, fmt.Sprintf("%s · %s: Varies by…: %s", rel, pr.Label, r), where)
		case r == "a dialog" && pr.Inforce:
			// An in-force record's field varied (its file format's mapping
			// by a field: inforcemap.js) asks the values in a dialog. For the
			// to decide: convert or unique.
			s.add(s.open, fmt.Sprintf("%s · %s: Varies by… %s on an in-force record's field asks its values in a dialog (D13's rows are in place): convert or unique?", rel, pr.Label, pr.Dim), where)
		case strings.HasPrefix(r, "the rules editor in place"):
			// TB2a's rows are a varied number's; an input whose value is a
			// table file or a list keeps the full rule list in place. For the
			// to decide: convert or unique.
			s.add(s.open, fmt.Sprintf("%s · %s: Varies by… %s opens %s (D13's rows are a number's): convert or unique?", rel, pr.Label, pr.Dim, r), where)
		default:
			if r := tb4ReportedAs(rel, pr.Label, "D13"); r != "" {
				s.add(s.open, fmt.Sprintf("%s · %s: %s (D13; not fixed in TB4)", rel, pr.Label, r), where)
			} else if !tb4SignedOff(rel, pr.Label, "D13") {
				s.add(s.short, fmt.Sprintf("%s · %s: varied by %s, shows %s (D13: its rows in place)", rel, pr.Label, pr.Dim, pr.Result), where)
			}
		}
	}
}

// report fails on every shortfall and logs the rest; the table pages
// the fields lead to are each walked, and draw a table page.
func (s *tb4Sweep) report(t *testing.T) {
	for to, from := range s.opens {
		drawn, walked := s.tables[to]
		switch {
		case !walked:
			s.add(s.logged, "a table page not walked (the walk's page cap): "+to, from)
		case !drawn:
			s.add(s.short, "clicking the field opens "+to+", which draws no table page (D4)", from)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(s.short)) {
		t.Errorf("TB4: %s [%s]", k, strings.Join(slices.Sorted(maps.Keys(s.short[k])), ", "))
	}
	for _, k := range slices.Sorted(maps.Keys(s.open)) {
		t.Logf("TB4 (open question): %s [%s]", k, strings.Join(slices.Sorted(maps.Keys(s.open[k])), ", "))
	}
	for _, k := range slices.Sorted(maps.Keys(s.logged)) {
		t.Logf("TB4 (logged): %s [%s]", k, strings.Join(slices.Sorted(maps.Keys(s.logged[k])), ", "))
	}
	t.Logf("TB4: %d fields walked, %d table pages they open, %d shortfalls", s.fields, len(s.opens), len(s.short))
}

// Every section and sub-page of a new product of each type, empty: the
// five entries (D1, the UI03 check), no grid (D5) and the TB4 checks,
// and the UI02 rule on every page walked.
func TestTB4WalkNewProducts(t *testing.T) {
	parallel(t)
	sw := newTB4Sweep()
	want := []string{"Default", "Value", "In-force", "Table", "Varies by"}
	short := map[string]map[string]bool{}
	t.Run("walk", func(t *testing.T) {
		for _, typ := range ui02Types {
			t.Run(typ, func(t *testing.T) {
				name := "new_" + typ
				var model string
				var first *env
				newE := func() *env {
					if first == nil {
						first = newEnvWith(t, emptyProjection)
						first.newProduct(typ, name)
						model = filepath.Dir(first.td)
						return first
					}
					return newEnvOn(t, model)
				}
				walkProduct(newE, name, false, func(page string, in walkInput) {
					sw.field(typ, page, in, tb4Waived(page, in.Label)...)
					if in.Kind == "stray" {
						sw.add(short, page+" · prints "+in.Label, typ)
						return
					}
					if q := openQuestion(page, in.Label); q != "" {
						sw.add(sw.open, page+" · "+in.Label+": "+q, typ)
						return
					}
					if signedOff(page, in.Label) {
						return
					}
					var missing []string
					for _, w := range want {
						if !slices.Contains(in.Offers, w) {
							missing = append(missing, w)
						}
					}
					for _, o := range in.Offers {
						if x, ok := strings.CutPrefix(o, "other: "); ok {
							missing = append(missing, "not "+x)
						}
					}
					if len(missing) > 0 {
						sw.add(short, fmt.Sprintf("%s · %s (%s): missing %s", page, in.Label, in.Kind, strings.Join(missing, ", ")), typ)
					}
				}, func(e *env, route, rel string, p walkPage) {
					sw.rules(e, typ, rel)
					p.Probes = e.tb4Probe()
					sw.page(typ, route, rel, p)
				})
			})
		}
	})
	for _, k := range slices.Sorted(maps.Keys(short)) {
		t.Errorf("%s [%s]", k, strings.Join(slices.Sorted(maps.Keys(short[k])), ", "))
	}
	sw.report(t)
}

// tb4Waived are the TB4 checks an input on the open questions
// skips: D13 where the question is about its Varies by… (a new sales
// policy's: a split, on Model points); none otherwise (D1, the menu, is
// the UI03 check's own).
func tb4Waived(page, label string) []string {
	if q := openQuestion(page, label); strings.Contains(q, "Varies by") {
		return []string{"D13"}
	}
	return nil
}
