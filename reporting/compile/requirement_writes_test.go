package compile

import (
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"strings"
	"testing"
)

// compileOnlyWrites are the functions that write the close's requirements
// (c.req) with no guard: they run while the plans are compiled, never from
// a step built while the graph runs. Each says who calls it.
var compileOnlyWrites = map[string]string{
	"CompileInto":    "the compile itself",
	"Finish":         "the deferred steps' compile, before the graph runs",
	"dropRefused":    "CompileInto and Finish",
	"build":          "CompileInto and Finish, a step at a time",
	"flatten":        "CompileInto",
	"ifrs17Basis":    "CompileInto",
	"noEntityHoles":  "CompileInto",
	"records":        "CompileInto",
	"addHole":        "records",
	"addLeftOut":     "records",
	"setRequirement": "build",
	"checkRungReads": "build (a unit's reads are unitRungReads')",
	"keyHole":        "keyChecks, from build",
	"markHoleNode":   "build, and runNodes' marks, which leaves for a unit",
}

// Every function that writes c.req either does so only while the graph is
// not built (c.built) or for no unit (u == nil: a unit's nodes are the ones
// built while the graph runs), or is one compileOnlyWrites lists (ACT-364).
func TestRequirementWritesGuarded(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(f fs.FileInfo) bool { return !strings.HasSuffix(f.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	text := func(n ast.Node) string {
		var b strings.Builder
		if err := printer.Fprint(&b, fset, n); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	used := map[string]bool{}
	writes := 0
	for _, file := range pkgs["compile"].Files {
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			var stack []ast.Node
			ast.Inspect(fn, func(n ast.Node) bool {
				if n == nil {
					stack = stack[:len(stack)-1]
					return true
				}
				stack = append(stack, n)
				at := ""
				switch x := n.(type) {
				case *ast.AssignStmt:
					for _, l := range x.Lhs {
						if strings.HasPrefix(text(l), "c.req.") || text(l) == "c.req" {
							at = text(l)
						}
					}
				case *ast.UnaryExpr:
					if x.Op == token.AND && strings.HasPrefix(text(x.X), "c.req") {
						at = text(x) // an entry taken to be written
					}
				}
				if at == "" {
					return true
				}
				writes++
				if guardedWrite(stack, text) {
					return true
				}
				if compileOnlyWrites[fn.Name.Name] == "" {
					t.Errorf("%s: %s writes %s with no guard: a step built while the graph runs must not (if c.built { return }), or list the function in compileOnlyWrites", fset.Position(n.Pos()), fn.Name.Name, at)
				}
				used[fn.Name.Name] = true
				return true
			})
		}
	}
	if writes < 30 {
		t.Errorf("%d writes found: the scan reads the wrong thing", writes)
	}
	for name := range compileOnlyWrites {
		if !used[name] {
			t.Errorf("compileOnlyWrites lists %s, which has no unguarded write", name)
		}
	}
}

// guardedWrite reports whether the innermost node of stack runs only when
// c.built is false or u is nil: inside an if that says so, or after a
// statement of an enclosing block that leaves when it is not.
func guardedWrite(stack []ast.Node, text func(ast.Node) string) bool {
	for i := len(stack) - 2; i >= 0; i-- {
		switch x := stack[i].(type) {
		case *ast.IfStmt:
			if stack[i+1] != x.Body {
				continue
			}
			for _, c := range conjuncts(x.Cond) {
				if s := text(c); s == "!c.built" || s == "u == nil" {
					return true
				}
			}
		case *ast.BlockStmt:
			for _, s := range x.List {
				if s == stack[i+1] {
					break
				}
				f, ok := s.(*ast.IfStmt)
				if !ok || len(f.Body.List) == 0 {
					continue
				}
				cond, leaves := text(f.Cond), false
				switch f.Body.List[len(f.Body.List)-1].(type) {
				case *ast.ReturnStmt, *ast.BranchStmt:
					leaves = true
				}
				if leaves && (cond == "c.built" || strings.HasSuffix(cond, "|| u != nil")) {
					return true
				}
			}
		}
	}
	return false
}

// conjuncts are the operands of a chain of &&.
func conjuncts(e ast.Expr) []ast.Expr {
	if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.LAND {
		return append(conjuncts(b.X), conjuncts(b.Y)...)
	}
	return []ast.Expr{e}
}
