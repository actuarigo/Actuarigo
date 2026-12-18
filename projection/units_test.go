package projection

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeUnits(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "units.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func day(s string) time.Time {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return d
}

const allParts = `format_version: 1
units:
  name: all_parts
  key:
    - {line: name}
    - {line: product}
    - {issue_year: calendar}
    - {issue_year: fiscal}
    - {field: plan_code}
    - {attribute: portfolio}
    - {map: {field: plan_code, values: {T10: term, T20: term}, default: other}}
    - {bands: {field: issue_date, edges: [2017-01-01, 2029-01-01], labels: [pre_pbr, vm20, vm22]}}
    - {bands: {field: issue_age, edges: [50], labels: [young, old]}}
`

func TestUnitLabelParts(t *testing.T) {
	u, err := LoadUnitRules(writeUnits(t, allParts))
	if err != nil {
		t.Fatal(err)
	}
	line := &Line{Name: "term_a", Product: "term"}
	mp := &ModelPoint{PlanCode: "T10", IssueDate: day("2026-02-15"), IssueAge: 50, Attrs: map[string]string{"portfolio": "P1"}}
	got, err := u.Label(mp, line, MonthDay{3, 31})
	if err != nil {
		t.Fatal(err)
	}
	if want := "term_a/term/2026/2026/T10/P1/term/vm20/old"; got != want {
		t.Errorf("label %q, want %q", got, want)
	}
	// Fiscal years with a 03-31 year end, named by the year they end in
	// (FY2027 = Apr 2026 to Mar 2027); calendar is unchanged.
	for _, c := range []struct {
		date string
		ye   MonthDay
		want int
	}{{"2026-02-15", MonthDay{3, 31}, 2026}, {"2026-03-31", MonthDay{3, 31}, 2026}, {"2026-04-01", MonthDay{3, 31}, 2027}, {"2026-06-30", MonthDay{3, 31}, 2027}, {"2026-12-31", MonthDay{}, 2026}, {"2026-01-01", MonthDay{}, 2026}} {
		if g := FiscalYear(day(c.date), c.ye); g != c.want {
			t.Errorf("fiscal year of %s: %d, want %d", c.date, g, c.want)
		}
	}
	// The spec's case in a unit label: a record issued 2026-06-30 with a
	// 03-31 year end is in FY2027.
	fy := &UnitRules{parts: []unitPart{{kind: unitIssueYear, arg: "fiscal"}}}
	if l, err := fy.Label(&ModelPoint{IssueDate: day("2026-06-30")}, line, MonthDay{3, 31}); err != nil || l != "2027" {
		t.Errorf("fiscal unit label %q, %v; want 2027", l, err)
	}
	// Bands: an edge belongs to the band it starts.
	for _, c := range []struct{ date, want string }{{"2016-12-31", "pre_pbr"}, {"2017-01-01", "vm20"}, {"2028-12-31", "vm20"}, {"2029-01-01", "vm22"}} {
		mp := &ModelPoint{PlanCode: "X", IssueDate: day(c.date), IssueAge: 30, Attrs: map[string]string{"portfolio": "P"}}
		l, err := u.Label(mp, line, MonthDay{})
		if err != nil || !strings.Contains(l, "/other/"+c.want+"/young") {
			t.Errorf("%s: %q, %v", c.date, l, err)
		}
	}
}

func TestUnitLabelMissingValues(t *testing.T) {
	u, err := LoadUnitRules(writeUnits(t, `units:
  name: n
  key:
    - {map: {field: plan_code, values: {T10: term}}}
    - {attribute: portfolio}
`))
	if err != nil {
		t.Fatal(err)
	}
	line := &Line{Name: "l"}
	if _, err := u.Label(&ModelPoint{PlanCode: "Z", Attrs: map[string]string{"portfolio": "p"}}, line, MonthDay{}); err == nil || !strings.Contains(err.Error(), `"Z" is not in the map`) {
		t.Errorf("unmapped: %v", err)
	}
	if _, err := u.Label(&ModelPoint{PlanCode: "T10"}, line, MonthDay{}); err == nil || !strings.Contains(err.Error(), "portfolio attribute") {
		t.Errorf("blank attribute: %v", err)
	}
	if _, err := (&UnitRules{parts: []unitPart{{kind: unitIssueYear, arg: "calendar"}}}).Label(&ModelPoint{}, line, MonthDay{}); err == nil {
		t.Error("no issue date accepted")
	}
}

func TestUnitRulesStrict(t *testing.T) {
	for name, body := range map[string]string{
		"unknown key":   "units:\n  name: n\n  extra: 1\n  key: [{line: name}]\n",
		"two kinds":     "units:\n  name: n\n  key: [{line: name, field: plan_code}]\n",
		"bad field":     "units:\n  name: n\n  key: [{field: face}]\n",
		"no name":       "units:\n  key: [{line: name}]\n",
		"label count":   "units:\n  name: n\n  key: [{bands: {field: issue_age, edges: [50], labels: [a]}}]\n",
		"edges order":   "units:\n  name: n\n  key: [{bands: {field: issue_age, edges: [50, 40], labels: [a, b, c]}}]\n",
		"blank default": "units:\n  name: n\n  key: [{map: {field: plan_code, values: {A: a}, default: \"\"}}]\n",
		"year kind":     "units:\n  name: n\n  key: [{issue_year: lunar}]\n",
		"newer format":  "format_version: 99\nunits:\n  name: n\n  key: [{line: name}]\n",
	} {
		if _, err := LoadUnitRules(writeUnits(t, body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestUnitLabelAllocs(t *testing.T) {
	u, err := LoadUnitRules(writeUnits(t, allParts))
	if err != nil {
		t.Fatal(err)
	}
	line := &Line{Name: "term_a", Product: "term"}
	mp := &ModelPoint{PlanCode: "T10", IssueDate: day("2026-02-15"), IssueAge: 50, Attrs: map[string]string{"portfolio": "P1"}}
	n := testing.AllocsPerRun(100, func() { u.Label(mp, line, MonthDay{3, 31}) })
	t.Logf("allocations per label: %v", n)
	if n > 1 {
		t.Errorf("%v allocations per label, want the one string", n)
	}
}

// A rule set that makes too many units fails in the groups check naming it.
func TestUnitRulesTooManyUnitsNamesRuleSet(t *testing.T) {
	res := RunResult{Groups: map[string]*Aggregate{TotalGroup: NewAggregate(1)}}
	err := checkGroups(res, []string{"a", "b", "c"}, RunOptions{GroupByName: "ldti_cohort"}, 1, 1)
	if err == nil || !strings.Contains(err.Error(), "ldti_cohort") {
		t.Errorf("error %v", err)
	}
}

// Two records identical but for the attribute a rule reads merge without
// rules and stay apart under them.
func TestGroupNeverCrossesUnit(t *testing.T) {
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	d := time.Date(2020, 6, 3, 0, 0, 0, 0, time.UTC)
	mk := func(id, pf string) ModelPoint {
		return ModelPoint{ID: id, Sex: assumptions.Male, IssueAge: 50, IssueDate: d, Face: 10000, PolicyCount: 2,
			PremiumMode: Annual, PayYears: 10, ModalPremium: 400, Attrs: map[string]string{"portfolio": pf}}
	}
	mps := []ModelPoint{mk("a", "P1"), mk("b", "P2"), mk("c", "P1")}
	b := basisWith(flatTable(t, 0.01))
	b.DiscountRate, b.LapseByPolicyYear = 0.05, assumptions.Flat([]float64{0.03})
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 120, ValuationDate: val})
	if err != nil {
		t.Fatal(err)
	}
	if n := grouped(t, e, mps); n != 1 {
		t.Fatalf("without rules %d model points, want 1", n)
	}
	u := &UnitRules{Name: "pf", parts: []unitPart{{kind: unitAttribute, arg: "portfolio"}}}
	e.SetUnitRules(u, &Line{Name: "l"}, MonthDay{})
	if n := grouped(t, e, mps); n != 2 {
		t.Fatalf("with rules %d model points, want 2", n)
	}
}

// ---- VB01_2f: sticky units and rules over a run result ----

const stickyRules = `format_version: 1
units:
  name: grp
  sticky: true
  key:
    - {line: name}
    - {map: {field: plan_code, values: {T10: term, T20: term}, default: other}}
`

func stickyRecs() []ModelPoint {
	return []ModelPoint{{ID: "A", PlanCode: "T10"}, {ID: "B", PlanCode: "T20"}, {ID: "C", PlanCode: "W1"}}
}

func assignAll(t *testing.T, u *UnitRules, mps []ModelPoint, tab *UnitTable, period string) {
	t.Helper()
	line := &Line{Name: "L"}
	for i := range mps {
		unit, formed, err := u.Assign(&mps[i], line, tab, period, MonthDay{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := tab.Put(UnitRow{u.Name, line.Name, mps[i].ID, unit, formed, u.Basis()}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUnitsFileRoundTrip(t *testing.T) {
	tab := NewUnitTable()
	for _, r := range []UnitRow{
		{"r2", "L", "B", "u,1", "2026Q3", "fields"},
		{"r1", "M", "Q", "u", FormedInitial, "result:s"},
		{"r1", "L", "Z", "u", "2026Q3", "fields"},
		{"r1", "L", "A", "v", "2026Q3", "fields"},
	} {
		if err := tab.Put(r); err != nil {
			t.Fatal(err)
		}
	}
	var b1, b2 strings.Builder
	if err := WriteUnits(&b1, tab); err != nil {
		t.Fatal(err)
	}
	want := "rules,line,id,unit,formed,basis\nr1,L,A,v,2026Q3,fields\nr1,L,Z,u,2026Q3,fields\nr1,M,Q,u,initial,result:s\nr2,L,B,\"u,1\",2026Q3,fields\n"
	if b1.String() != want {
		t.Fatalf("got\n%s\nwant\n%s", b1.String(), want)
	}
	back, err := ReadUnits(strings.NewReader(b1.String()))
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteUnits(&b2, back); err != nil {
		t.Fatal(err)
	}
	if b1.String() != b2.String() {
		t.Errorf("second write differs:\n%s\n%s", b1.String(), b2.String())
	}
	if _, err := ReadUnits(strings.NewReader("a,b\n")); err == nil {
		t.Error("bad header accepted")
	}
}

func TestStickyAssign(t *testing.T) {
	u1, err := LoadUnitRules(writeUnits(t, stickyRules))
	if err != nil {
		t.Fatal(err)
	}
	tab := NewUnitTable()
	assignAll(t, u1, stickyRecs(), tab, "1")
	if r, _ := tab.Get("grp", "L", "C"); r.Unit != "L/other" || r.Formed != "1" {
		t.Fatalf("period 1: %+v", r)
	}
	// Period 2: W1 now maps to whole_life, and record D is new.
	u2, err := LoadUnitRules(writeUnits(t, strings.Replace(stickyRules, "T20: term}", "T20: term, W1: whole_life}", 1)))
	if err != nil {
		t.Fatal(err)
	}
	mps := append(stickyRecs(), ModelPoint{ID: "D", PlanCode: "W1"})
	assignAll(t, u2, mps, tab, "2")
	for id, want := range map[string][2]string{"A": {"L/term", "1"}, "B": {"L/term", "1"}, "C": {"L/other", "1"}, "D": {"L/whole_life", "2"}} {
		if r, _ := tab.Get("grp", "L", id); r.Unit != want[0] || r.Formed != want[1] {
			t.Errorf("%s: %+v, want %v", id, r, want)
		}
	}
	// A departed record stays: period 3 has only D.
	assignAll(t, u2, mps[3:], tab, "3")
	if tab.Len() != 4 {
		t.Errorf("table has %d rows, want 4", tab.Len())
	}
	// Not sticky: the carried unit is ignored.
	ns, _ := LoadUnitRules(writeUnits(t, strings.Replace(stickyRules, "  sticky: true\n", "", 1)))
	if unit, formed, _ := ns.Assign(&mps[2], &Line{Name: "L"}, tab, "3", MonthDay{}, nil); unit != "L/other" || formed != "3" {
		t.Errorf("non-sticky: %s %s", unit, formed)
	}
	// An id in another line is an error.
	if _, _, err := u2.Assign(&mps[0], &Line{Name: "M"}, tab, "3", MonthDay{}, nil); err == nil || !strings.Contains(err.Error(), "ids are per line") {
		t.Errorf("cross-line id: %v", err)
	}
	if err := tab.Put(UnitRow{"grp", "M", "A", "x", "3", "fields"}); err == nil {
		t.Error("Put accepted an id in two lines")
	}
}

func TestStickyNeedsID(t *testing.T) {
	u, err := LoadUnitRules(writeUnits(t, stickyRules))
	if err != nil {
		t.Fatal(err)
	}
	if err := u.CheckStickyLine(&Line{Name: "X"}, &InforceLayout{}); err == nil || err.Error() != "line X has no policy number column: sticky groups need one" {
		t.Errorf("got %v", err)
	}
	if _, _, err := u.Assign(&ModelPoint{PlanCode: "T10"}, &Line{Name: "X"}, NewUnitTable(), "1", MonthDay{}, nil); err == nil {
		t.Error("record without id accepted")
	}
	ns, _ := LoadUnitRules(writeUnits(t, strings.Replace(stickyRules, "  sticky: true\n", "", 1)))
	if err := ns.CheckStickyLine(&Line{Name: "X"}, &InforceLayout{}); err != nil {
		t.Errorf("non-sticky refused: %v", err)
	}
}

func TestUnitResultPart(t *testing.T) {
	u, err := LoadUnitRules(writeUnits(t, `format_version: 1
units:
  name: ifrs17_group
  sticky: true
  key:
    - {line: name}
    - {result: profitability, from: inception_test}
`))
	if err != nil {
		t.Fatal(err)
	}
	if n := u.Needs(); len(n) != 1 || n[0] != (ResultRef{"profitability", "inception_test", 0}) {
		t.Fatalf("needs %v", n)
	}
	if u.Basis() != "result:inception_test" {
		t.Errorf("basis %s", u.Basis())
	}
	line := &Line{Name: "L"}
	res := UnitResults{{"profitability", "inception_test", 0}: {"P1": "onerous"}}
	tab := NewUnitTable()
	unit, formed, err := u.Assign(&ModelPoint{ID: "P1"}, line, tab, "1", MonthDay{}, res)
	if err != nil || unit != "L/onerous" || formed != "1" {
		t.Fatalf("%s %s %v", unit, formed, err)
	}
	_ = tab.Put(UnitRow{u.Name, "L", "P1", unit, formed, u.Basis()})
	// A new record with no result errors.
	_, _, err = u.Assign(&ModelPoint{ID: "P123"}, line, tab, "2", MonthDay{}, res)
	if err == nil || err.Error() != "no profitability for record P123 from inception_test" {
		t.Errorf("got %v", err)
	}
	// A carried one does not need it.
	if unit, _, err := u.Assign(&ModelPoint{ID: "P1"}, line, tab, "2", MonthDay{}, nil); err != nil || unit != "L/onerous" {
		t.Errorf("carried: %s %v", unit, err)
	}
	// Label without a result table.
	if _, err := u.Label(&ModelPoint{ID: "P1"}, line, MonthDay{}); err == nil {
		t.Error("Label without results succeeded")
	}
	// from is required.
	if _, err := LoadUnitRules(writeUnits(t, "units:\n  name: x\n  key:\n    - {result: p}\n")); err == nil {
		t.Error("result without from accepted")
	}
}

// A result part may name the scenario of the run step it reads (OT2d,
// VB01_12c's question): the scenario is part of what it needs and of the
// value it looks up; scenario goes with result only, and is a number
// from 1, or 0 (as blank) for none named.
func TestUnitResultScenario(t *testing.T) {
	u, err := LoadUnitRules(writeUnits(t, "units:\n  name: x\n  key:\n    - {result: pv, from: base, scenario: 3}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if n := u.Needs(); len(n) != 1 || n[0] != (ResultRef{Name: "pv", From: "base", Scenario: 3}) {
		t.Fatalf("needs %v", n)
	}
	res := UnitResults{{Name: "pv", From: "base"}: {"P1": "first"}, {Name: "pv", From: "base", Scenario: 3}: {"P1": "third"}}
	if l, err := u.Label(&ModelPoint{ID: "P1"}, &Line{Name: "L"}, MonthDay{}, res); err != nil || l != "third" {
		t.Errorf("label %q %v, want scenario 3's", l, err)
	}
	for body, want := range map[string]string{
		"    - {line: name, scenario: 2}\n":              "scenario goes with result",
		"    - {result: pv, from: base, scenario: -1}\n": "a scenario number, from 1",
	} {
		if _, err := LoadUnitRules(writeUnits(t, "units:\n  name: x\n  key:\n"+body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
	for _, body := range []string{"    - {result: pv, from: base, scenario: 0}\n", "    - {result: pv, from: base, scenario: }\n"} {
		u, err := LoadUnitRules(writeUnits(t, "units:\n  name: x\n  key:\n"+body))
		if err != nil {
			t.Fatalf("%q: %v", body, err)
		}
		if n := u.Needs(); len(n) != 1 || n[0] != (ResultRef{Name: "pv", From: "base"}) {
			t.Errorf("%q: needs %v, want none named", body, n)
		}
	}
}

// A result part with edges and labels bands a numeric result; a value on an
// edge is in the band below (VB01_12c: "onerous above 0").
func TestUnitResultBands(t *testing.T) {
	u, err := LoadUnitRules(writeUnits(t, `format_version: 1
units:
  name: ifrs17_group
  key:
    - {result: pv, from: base, edges: [-100, 0], labels: [nsr, other, onerous]}
`))
	if err != nil {
		t.Fatal(err)
	}
	res := UnitResults{{"pv", "base", 0}: {"A": "-100.000000", "B": "-99.5", "C": "0.000000", "D": "0.000001", "E": "abc", "F": "NaN"}}
	for id, want := range map[string]string{"A": "nsr", "B": "other", "C": "other", "D": "onerous"} {
		if got, err := u.Label(&ModelPoint{ID: id}, &Line{Name: "L"}, MonthDay{}, res); err != nil || got != want {
			t.Errorf("%s: %s %v, want %s", id, got, err, want)
		}
	}
	for _, id := range []string{"E", "F"} {
		if _, err := u.Label(&ModelPoint{ID: id}, &Line{Name: "L"}, MonthDay{}, res); err == nil || !strings.Contains(err.Error(), "is not a finite number") {
			t.Errorf("%s: %v", id, err)
		}
	}
	for body, want := range map[string]string{
		"    - {result: pv, from: base, labels: [a]}\n":                      "labels need edges",
		"    - {result: pv, from: base, edges: [0], labels: [a]}\n":          "1 labels: 1 edges need 2",
		"    - {result: pv, from: base, edges: [0, 0], labels: [a, b, c]}\n": "must be increasing",
		"    - {result: pv, from: base, edges: [x], labels: [a, b]}\n":       "is not a number",
		"    - {result: pv, from: base, edges: [0], labels: [a, \" \"]}\n":   "blank label",
		"    - {field: plan_code, edges: [0], labels: [a, b]}\n":             "edges and labels go with result",
	} {
		if _, err := LoadUnitRules(writeUnits(t, "units:\n  name: x\n  key:\n"+body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", body, err, want)
		}
	}
}

// An edge a setting gives (LoadUnitRulesWith): a blank lowest edge drops its
// band; a setting's edge equal to the next leaves the band between empty,
// so it is dropped (an IFRS 17 margin of 0); literal equal edges are still
// an error.
func TestUnitResultSettingEdges(t *testing.T) {
	body := "format_version: 1\nunits:\n  name: g\n  key:\n    - {result: pv, from: base, edges: [setting.m, 0], labels: [nsr, other, onerous]}\n"
	res := UnitResults{{"pv", "base", 0}: {"A": "-0.5", "B": "-0.000001", "C": "0", "D": "0.000001"}}
	for _, c := range []struct {
		x     float64
		blank bool
		want  map[string]string
	}{
		{-0.1, false, map[string]string{"A": "nsr", "B": "other", "C": "other", "D": "onerous"}},
		{0, false, map[string]string{"A": "nsr", "B": "nsr", "C": "nsr", "D": "onerous"}},
		{math.Copysign(0, -1), false, map[string]string{"A": "nsr", "B": "nsr", "C": "nsr", "D": "onerous"}},
		{0, true, map[string]string{"A": "other", "B": "other", "C": "other", "D": "onerous"}},
	} {
		u, err := LoadUnitRulesWith(writeUnits(t, body), func(string) (float64, bool, error) { return c.x, c.blank, nil })
		if err != nil {
			t.Fatalf("edge %v blank %v: %v", c.x, c.blank, err)
		}
		for id, want := range c.want {
			if got, err := u.Label(&ModelPoint{ID: id}, &Line{Name: "L"}, MonthDay{}, res); err != nil || got != want {
				t.Errorf("edge %v blank %v: %s in %s %v, want %s", c.x, c.blank, id, got, err, want)
			}
		}
	}
	// A setting's edge above the next is still out of order.
	if _, err := LoadUnitRulesWith(writeUnits(t, body), func(string) (float64, bool, error) { return 0.1, false, nil }); err == nil || !strings.Contains(err.Error(), "must be increasing") {
		t.Errorf("an edge above the next: %v", err)
	}
}

// A part value containing "/" is refused, naming the part (VB01_13a): two
// tuples could otherwise print the same label ("a/b" + "c" and "a" + "b/c").
func TestUnitLabelRefusesSlash(t *testing.T) {
	u, err := LoadUnitRules(writeUnits(t, `units:
  name: n
  key:
    - {field: plan_code}
    - {attribute: portfolio}
    - {map: {field: plan_code, values: {T10: term/a}, default: other}}
`))
	if err != nil {
		t.Fatal(err)
	}
	line := &Line{Name: "l"}
	if _, err := u.Label(&ModelPoint{PlanCode: "A/B", Attrs: map[string]string{"portfolio": "p"}}, line, MonthDay{}); err == nil || !strings.Contains(err.Error(), `part 1 (field: plan_code) has the value "A/B"`) {
		t.Errorf("plan code with /: %v", err)
	}
	if _, err := u.Label(&ModelPoint{PlanCode: "A", Attrs: map[string]string{"portfolio": "p/q"}}, line, MonthDay{}); err == nil || !strings.Contains(err.Error(), `part 2 (attribute: portfolio)`) {
		t.Errorf("attribute with /: %v", err)
	}
	if _, err := u.Label(&ModelPoint{PlanCode: "T10", Attrs: map[string]string{"portfolio": "p"}}, line, MonthDay{}); err == nil || !strings.Contains(err.Error(), `part 3 (map: plan_code) has the value "term/a"`) {
		t.Errorf("mapped value with /: %v", err)
	}
	if l, err := u.Label(&ModelPoint{PlanCode: "A", Attrs: map[string]string{"portfolio": "p"}}, line, MonthDay{}); err != nil || l != "A/p/other" {
		t.Errorf("plain label %q, %v", l, err)
	}
}

// The basis part (US2b): yes when the line's basis has secondary
// guarantees, else no; a map may look up several parts' joined values
// (the VM-20 reserving categories: term, ulsg, all_other).
func TestUnitBasisPartAndMapOf(t *testing.T) {
	u, err := ParseUnitRules([]byte(`units:
  name: vm20_category
  key:
    - map:
        of: [{line: product}, {basis: secondary_guarantees}]
        values: {term/no: term, ul/yes: ulsg, iul/yes: ulsg}
        default: all_other
`), "categories.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mp := &ModelPoint{IssueDate: day("2022-01-01")}
	for _, c := range []struct {
		line Line
		want string
	}{
		{Line{Name: "a", Product: "term"}, "term"},
		{Line{Name: "b", Product: "ul", SecondaryGuarantees: true}, "ulsg"},
		{Line{Name: "c", Product: "iul", SecondaryGuarantees: true}, "ulsg"},
		{Line{Name: "d", Product: "ul"}, "all_other"},
		{Line{Name: "e", Product: "whole_life"}, "all_other"},
	} {
		if got, err := u.Label(mp, &c.line, MonthDay{}); err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.line.Product, got, err, c.want)
		}
	}
	plain, err := ParseUnitRules([]byte("units:\n  name: sg\n  key: [{basis: secondary_guarantees}]\n"), "sg.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := plain.Label(mp, &Line{SecondaryGuarantees: true}, MonthDay{}); got != "yes" {
		t.Errorf("basis part %q", got)
	}
	if got, _ := plain.Label(mp, &Line{}, MonthDay{}); got != "no" {
		t.Errorf("basis part %q", got)
	}
	for name, body := range map[string]string{
		"unknown attribute": "units:\n  name: n\n  key: [{basis: face}]\n",
		"field and of":      "units:\n  name: n\n  key: [{map: {field: plan_code, of: [{line: name}], values: {a: b}}}]\n",
		"empty of":          "units:\n  name: n\n  key: [{map: {of: [], values: {a: b}}}]\n",
		"map in of":         "units:\n  name: n\n  key: [{map: {of: [{bands: {field: issue_age, edges: [1], labels: [a, b]}}], values: {a: b}}}]\n",
	} {
		if _, err := ParseUnitRules([]byte(body), name); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	noDefault, err := ParseUnitRules([]byte("units:\n  name: n\n  key: [{map: {of: [{line: product}], values: {term: t}}}]\n"), "n.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := noDefault.Label(mp, &Line{Product: "ul"}, MonthDay{}); err == nil || !strings.Contains(err.Error(), `line: product "ul" is not in the map`) {
		t.Errorf("unmapped: %v", err)
	}
}

// TestUnitLabelLineEntity: a line: entity part reads SetEntities, and a
// line of no entity reads DefaultEntity.
func TestUnitLabelLineEntity(t *testing.T) {
	u, err := ParseUnitRules([]byte("units:\n  name: groups\n  key: [{line: product}, {line: entity}]\n"), "groups.yaml")
	if err != nil {
		t.Fatal(err)
	}
	u.SetEntities(map[string]string{"a": "first_co", "b": "second_co"})
	mp := &ModelPoint{IssueDate: day("2022-01-01")}
	for _, c := range []struct {
		line Line
		want string
	}{
		{Line{Name: "a", Product: "term"}, "term/first_co"},
		{Line{Name: "b", Product: "term"}, "term/second_co"},
		{Line{Name: "c", Product: "term"}, "term/" + DefaultEntity},
	} {
		if got, err := u.Label(mp, &c.line, MonthDay{}); err != nil || got != c.want {
			t.Errorf("line %s: %q, %v; want %q", c.line.Name, got, err, c.want)
		}
	}
}
