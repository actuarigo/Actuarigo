package assumptions

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// pendingWalkGaps are the types known to keep a Varying where neither walk
// (resolveTables, PendingTables) reaches it, each with the spec that closes
// the gap. An entry is removed when its type implements loadTable and
// pendingTables.
var pendingWalkGaps = map[string]string{}

// TestPendingWalkReachesWrappers checks that the table walks can reach
// every Varying a decoded file holds: a struct decoded from YAML (a field
// with a yaml tag, or its own UnmarshalYAML) in assumptions, assets,
// reinsurance or internal/layout that keeps a Varying (directly, or in a
// generic wrapper like HoldingRules) in an unexported field must
// implement tableLoader and pendingTabler, or its tables are never read
// and never reported (the AC3a bug: a pending table loads as the key
// left out). Types outside assumptions cannot implement the unexported
// methods, so there an unexported Varying is a failure outright.
func TestPendingWalkReachesWrappers(t *testing.T) {
	pkgs := map[string]string{"assumptions": ".", "assets": "../assets", "reinsurance": "../reinsurance", "layout": "../internal/layout"}
	types := map[string]*ast.TypeSpec{} // pkg.Name
	methods := map[string][]string{}    // pkg.Name -> method names
	imports := map[string]map[string]string{}
	for pkg, dir := range pkgs {
		fset := token.NewFileSet()
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		imports[pkg] = map[string]string{}
		for _, e := range entries {
			n := e.Name()
			if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fset, filepath.Join(dir, n), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			for _, im := range f.Imports {
				path := strings.Trim(im.Path.Value, `"`)
				name := filepath.Base(path)
				if im.Name != nil {
					name = im.Name.Name
				}
				if _, ok := pkgs[filepath.Base(path)]; ok && strings.Contains(path, "actuarigo") {
					imports[pkg][name] = filepath.Base(path)
				}
			}
			for _, d := range f.Decls {
				switch d := d.(type) {
				case *ast.GenDecl:
					for _, s := range d.Specs {
						if ts, ok := s.(*ast.TypeSpec); ok {
							types[pkg+"."+ts.Name.Name] = ts
						}
					}
				case *ast.FuncDecl:
					if d.Recv == nil || len(d.Recv.List) == 0 {
						continue
					}
					methods[pkg+"."+recvName(d.Recv.List[0].Type)] = append(methods[pkg+"."+recvName(d.Recv.List[0].Type)], d.Name.Name)
				}
			}
		}
	}
	handled := func(name string) bool {
		return slices.Contains(methods[name], "loadTable") && slices.Contains(methods[name], "pendingTables")
	}
	memo := map[string]bool{}
	var holds func(pkg string, e ast.Expr) bool
	named := func(name string) bool {
		if name == "assumptions.Varying" {
			return true
		}
		if v, ok := memo[name]; ok {
			return v
		}
		memo[name] = false // a cycle holds nothing more
		ts, ok := types[name]
		if !ok {
			return false
		}
		pkg, _, _ := strings.Cut(name, ".")
		memo[name] = holds(pkg, ts.Type)
		return memo[name]
	}
	holds = func(pkg string, e ast.Expr) bool {
		switch e := e.(type) {
		case *ast.Ident:
			return named(pkg + "." + e.Name)
		case *ast.SelectorExpr:
			if x, ok := e.X.(*ast.Ident); ok {
				if other, ok := imports[pkg][x.Name]; ok {
					return named(other + "." + e.Sel.Name)
				}
			}
			return false
		case *ast.StarExpr:
			return holds(pkg, e.X)
		case *ast.ArrayType:
			return holds(pkg, e.Elt)
		case *ast.MapType:
			return holds(pkg, e.Key) || holds(pkg, e.Value)
		case *ast.IndexExpr:
			return holds(pkg, e.X) || holds(pkg, e.Index)
		case *ast.IndexListExpr:
			if holds(pkg, e.X) {
				return true
			}
			return slices.ContainsFunc(e.Indices, func(x ast.Expr) bool { return holds(pkg, x) })
		case *ast.StructType:
			for _, f := range e.Fields.List {
				if holds(pkg, f.Type) {
					return true
				}
			}
		case *ast.ChanType:
			return holds(pkg, e.Value)
		}
		return false
	}
	var found []string
	gaps := map[string]bool{}
	names := mapKeys(types)
	slices.Sort(names)
	for _, name := range names {
		st, ok := types[name].Type.(*ast.StructType)
		if !ok || name == "assumptions.Varying" || !decoded(st, methods[name]) {
			continue
		}
		pkg, _, _ := strings.Cut(name, ".")
		if pkg == "assumptions" && handled(name) {
			if _, gap := pendingWalkGaps[name]; gap {
				t.Errorf("%s now implements loadTable and pendingTables: remove it from pendingWalkGaps", name)
			}
			continue
		}
		for _, f := range st.Fields.List {
			unexported := false
			if len(f.Names) == 0 { // embedded: by its type's name
				unexported = !unicode.IsUpper([]rune(recvName(f.Type))[0])
			}
			for _, n := range f.Names {
				unexported = unexported || !n.IsExported()
			}
			if !unexported || !holds(pkg, f.Type) {
				continue
			}
			if _, ok := pendingWalkGaps[name]; ok {
				gaps[name] = true
				break
			}
			found = append(found, name)
			break
		}
	}
	for name, why := range pendingWalkGaps {
		if !gaps[name] {
			t.Errorf("pendingWalkGaps lists %s (%s), which no longer keeps an unreachable Varying: remove the entry", name, why)
		}
	}
	for _, name := range found {
		t.Errorf("%s keeps a Varying in an unexported field: implement loadTable and pendingTables on it (assumptions only), or export the field, so its tables are read and checked", name)
	}
}

// decoded reports whether a struct is decoded from YAML: a field with a
// yaml tag, or its own UnmarshalYAML. A struct built by a loader is not
// walked (the walks run on the decoded file).
func decoded(st *ast.StructType, methods []string) bool {
	if slices.Contains(methods, "UnmarshalYAML") {
		return true
	}
	return slices.ContainsFunc(st.Fields.List, func(f *ast.Field) bool {
		return f.Tag != nil && strings.Contains(f.Tag.Value, "yaml:")
	})
}

// recvName is a receiver's or embedded field's type name, without
// pointer or type parameters.
func recvName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.StarExpr:
		return recvName(e.X)
	case *ast.IndexExpr:
		return recvName(e.X)
	case *ast.IndexListExpr:
		return recvName(e.X)
	case *ast.SelectorExpr:
		return e.Sel.Name
	case *ast.Ident:
		return e.Name
	}
	return "?"
}

func mapKeys[K comparable, V any](m map[K]V) []K {
	out := make([]K, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
