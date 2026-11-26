package gui

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// The GUI's "shares add up to 100%" checks use the engine's rounding: each
// entry of ui.js's TOLERANCE names the Go constant it mirrors, and holds
// its value.
func TestToleranceTableMatchesEngine(t *testing.T) {
	raw, err := fs.ReadFile(webFS, "web/ui.js")
	if err != nil {
		t.Fatal(err)
	}
	table := regexp.MustCompile(`(?s)export const TOLERANCE = \{(.*?)\n\};`).FindSubmatch(raw)
	if table == nil {
		t.Fatal("ui.js has no TOLERANCE table")
	}
	entry := regexp.MustCompile(`(\w+): \{ value: ([^,]+), mirrors: "([^" ]+) (\w+)" \},`)
	entries := entry.FindAllSubmatch(table[1], -1)
	if len(entries) == 0 {
		t.Fatal("ui.js's TOLERANCE table has no entries")
	}
	for _, e := range entries {
		name, file, constName := string(e[1]), string(e[3]), string(e[4])
		js, err := strconv.ParseFloat(string(e[2]), 64)
		if err != nil {
			t.Errorf("TOLERANCE.%s: value %s: %v", name, e[2], err)
			continue
		}
		goValue, ok := goConst(t, filepath.Join("..", "..", file), constName)
		if !ok {
			t.Errorf("TOLERANCE.%s mirrors %s in %s, which has no such constant", name, constName, file)
			continue
		}
		if js != goValue {
			t.Errorf("TOLERANCE.%s is %v; %s in %s is %v", name, js, constName, file, goValue)
		}
	}
}

// goConst is a package-level constant's value in a Go file.
func goConst(t *testing.T, path, name string) (float64, bool) {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, s := range g.Specs {
			v := s.(*ast.ValueSpec)
			for i, n := range v.Names {
				if n.Name != name || i >= len(v.Values) {
					continue
				}
				lit, ok := v.Values[i].(*ast.BasicLit)
				if !ok {
					t.Fatalf("%s in %s is not a literal", name, path)
				}
				x, _ := constant.Float64Val(constant.MakeFromLiteral(lit.Value, lit.Kind, 0))
				return x, true
			}
		}
	}
	return 0, false
}
