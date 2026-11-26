package compile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func usStatMethods(t *testing.T, elections any) *methodTable {
	t.Helper()
	table, err := filepath.Abs("../../regimes/us_stat/methods.csv")
	if err != nil {
		t.Fatal(err)
	}
	st := &projection.Structure{Entities: []projection.Entity{{Name: "a"}, {Name: "b"}},
		Blocks: []projection.Block{{Name: "ba", Entity: "a", Lines: []string{"term_a", "spia_a", "ul_a", "pn_a"}}, {Name: "bb", Entity: "b", Lines: []string{"term_b", "spia_b"}}}}
	d := &plan.MethodsDecl{Table: table, Elections: "elections", Transition: "legacy"}
	m, err := loadMethods(d, map[string]any{"elections": elections}, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// US2b §2, §7.2: the shipped rule table, read through the unit rules.
// Records issued either side of each boundary land in their chapter; a row
// with an election reads the transition chapter for an entity that has not
// made it; a record with no issue date, or a product no row names, has none.
func TestUSStatRuleTable(t *testing.T) {
	none := usStatMethods(t, nil)
	elected := usStatMethods(t, map[string]any{"entities": map[string]any{"a": []any{"vm20_early", "vm22_early"}}})
	at := func(d string) *projection.ModelPoint {
		x, err := time.Parse(time.DateOnly, d)
		if err != nil {
			t.Fatal(err)
		}
		return &projection.ModelPoint{IssueDate: x}
	}
	term := &projection.Line{Name: "term_a", Product: "term"}
	spia := &projection.Line{Name: "spia_a", Product: "spia"}
	pn := &projection.Line{Name: "pn_a", Product: "preneed"}
	termB := &projection.Line{Name: "term_b", Product: "term"}
	for _, c := range []struct {
		m             *methodTable
		line          *projection.Line
		issued, want  string
		transitioning bool
	}{
		{none, term, "2016-12-31", "legacy", false},
		{none, term, "2017-01-01", "legacy", true},
		{none, term, "2019-12-31", "legacy", true},
		{none, term, "2020-01-01", "vm20", false},
		{elected, term, "2016-12-31", "legacy", false},
		{elected, term, "2017-01-01", "vm20", false},
		{elected, term, "2020-01-01", "vm20", false},
		{elected, termB, "2017-01-01", "legacy", true}, // the election is entity a's
		{none, spia, "2025-12-31", "legacy", false},
		{none, spia, "2026-01-01", "legacy", true},
		{none, spia, "2028-12-31", "legacy", true},
		{none, spia, "2029-01-01", "vm22", false},
		{elected, spia, "2026-01-01", "vm22", false},
		{none, pn, "2030-01-01", "legacy", false},
	} {
		ch, row := c.m.chapterOf(c.line, at(c.issued))
		if ch != c.want || (row != nil) != c.transitioning {
			t.Errorf("%s issued %s: %s (transition %v), want %s (%v)", c.line.Name, c.issued, ch, row != nil, c.want, c.transitioning)
		}
	}
	if ch := none.chapter(term, &projection.ModelPoint{}); ch != "" {
		t.Errorf("no issue date: %q", ch)
	}
	if !strings.Contains(none.decl.Label("vm22"), "vm22") {
		t.Errorf("an unlabelled name reads as itself: %q", none.decl.Label("vm22"))
	}
}

// A malformed rule table is the plan's error, naming the file and line.
func TestRuleTableErrors(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"header":  {"product,from,before,chapter,election\n", "the header is"},
		"product": {"product,issued_from,issued_before,chapter,election\nboat,,,legacy,\n", `product "boat"`},
		"date":    {"product,issued_from,issued_before,chapter,election\nterm,2020-13-01,,vm20,\n", "is not a date"},
		"order":   {"product,issued_from,issued_before,chapter,election\nterm,2020-01-01,2019-01-01,vm20,\n", "not before"},
		"overlap": {"product,issued_from,issued_before,chapter,election\nterm,,2020-01-01,legacy,\nterm,2019-01-01,,vm20,\n", "overlaps line 2"},
		"chapter": {"product,issued_from,issued_before,chapter,election\nterm,,,,\n", "names its chapter"},
	} {
		path := filepath.Join(t.TempDir(), "methods.csv")
		if err := os.WriteFile(path, []byte(c.body), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := loadMethods(&plan.MethodsDecl{Table: path, Transition: "legacy"}, nil, nil, nil)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
