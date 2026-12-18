package gui

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// datesReadIn are the files of this package that may read a loaded
// projection's valuation date or horizon (projection.Settings'
// ValuationDate and HorizonYears), with why. No page outside a projection
// reads one (PJ1a §5, D10): what depends on the date is worked out in a
// run, with that projection's own date.
var datesReadIn = map[string]string{
	// The starter asset portfolio is set up for the current projection's
	// run (its run file and financials are changed with it): the holdings'
	// maturities move by the months from the starter's date to that
	// projection's own date, so they keep their terms.
	"starter.go": "the starter portfolio, set up for the current projection's run",
}

// TestPagesReadNoProjectionDate: outside the files datesReadIn lists, no
// file of the package reads ValuationDate or HorizonYears from a loaded
// projection.Settings. A projection's own dates are read from its own
// file (ownDate, projections.go), never through Settings.
func TestPagesReadNoProjectionDate(t *testing.T) {
	fset := token.NewFileSet()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, n := range names {
		if strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, n, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if !buildsHere(f) {
			continue
		}
		files = append(files, f)
	}
	info := &types.Info{Selections: map[*ast.SelectorExpr]*types.Selection{}}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil), Error: func(error) {}}
	conf.Check("github.com/actuarigo/actuarigo/internal/gui", fset, files, info)
	found := map[string][]string{}
	for sel, s := range info.Selections {
		if s.Kind() != types.FieldVal || (sel.Sel.Name != "ValuationDate" && sel.Sel.Name != "HorizonYears") {
			continue
		}
		recv := s.Recv()
		if p, ok := recv.(*types.Pointer); ok {
			recv = p.Elem()
		}
		named, ok := recv.(*types.Named)
		if !ok || named.Obj().Name() != "Settings" || named.Obj().Pkg() == nil || named.Obj().Pkg().Path() != "github.com/actuarigo/actuarigo/projection" {
			continue
		}
		pos := fset.Position(sel.Pos())
		found[filepath.Base(pos.Filename)] = append(found[filepath.Base(pos.Filename)], pos.String())
	}
	var bad []string
	for file, at := range found {
		if _, ok := datesReadIn[file]; !ok {
			sort.Strings(at)
			bad = append(bad, strings.Join(at, ", "))
		}
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Errorf("a page reads a projection's valuation date or horizon (no page outside a projection reads one; worked out in a run): %s", b)
	}
	for file := range datesReadIn {
		if _, ok := found[file]; !ok {
			if _, err := os.Stat(file); err == nil {
				t.Errorf("datesReadIn names %s, which reads no projection's date: take it off", file)
			}
		}
	}
}

// buildsHere reports whether a file has no build constraint that leaves
// it out of the default build (a desktop-only file).
func buildsHere(f *ast.File) bool {
	for _, cg := range f.Comments {
		if cg.Pos() > f.Package {
			break
		}
		for _, c := range cg.List {
			if strings.HasPrefix(c.Text, "//go:build") {
				return false
			}
		}
	}
	return true
}

// scriptDatesReadIn are the page scripts (web/, by path from it) that may
// read a valuation date or horizon: the projection's own pages and Home's
// projection rows. No other page reads one (PJ1a §5); a generator's date
// is its own input, pre-filled with today's (generators.js).
var scriptDatesReadIn = map[string]string{
	"pages/projection.js":       "a projection's own Dates card",
	"pages/projection_model.js": "a projection's own file, for its page",
	"pages/home.js":             "each projection's row: its own date",
}

// scriptDateRead is a script reading a valuation date or horizon off a
// value: .valuation_date, ["horizon_years"], dateOf("valuation_date").
var scriptDateRead = regexp.MustCompile(`\.(valuation_date|horizon_years)\b|\[["'](valuation_date|horizon_years)["']\]|dateOf\(["'](valuation_date|horizon_years)["']`)

// TestScriptsReadNoProjectionDate: outside scriptDatesReadIn, no page
// script reads a valuation date or horizon.
func TestScriptsReadNoProjectionDate(t *testing.T) {
	err := filepath.WalkDir("web", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".js") {
			return err
		}
		rel, _ := filepath.Rel("web", path)
		rel = filepath.ToSlash(rel)
		if _, ok := scriptDatesReadIn[rel]; ok {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if scriptDateRead.MatchString(line) {
				t.Errorf("%s:%d reads a valuation date or horizon (no page outside a projection reads one): %s", rel, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The guard catches the read generators.js made before PJ1a.
	if !scriptDateRead.MatchString(`const date = (proj && proj.values.valuation_date) || today;`) {
		t.Error("the guard misses a projection date read")
	}
}
