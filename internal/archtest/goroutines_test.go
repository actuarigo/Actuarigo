package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// goStmt is one go statement in the non-test code. A panic in a goroutine
// kills the process, so each goroutine recovers (the project rules, Conventions:
// panics become errors where work runs), or says why it cannot panic.
type goStmt struct {
	in string // the function holding the go statement: "dir Func" or "dir Recv.Func"
	// recoverIn is the function, called from the goroutine, whose deferred
	// recover covers it (a recover per batch, say); "" is the goroutine's
	// own function.
	recoverIn string
	noPanic   string // why the goroutine cannot panic, in place of a recover
}

// goStatements are every go statement in the non-test code, in source order
// within each function. A new go statement fails TestGoStatementsRecover
// until it is listed here, with its recover.
var goStatements = []goStmt{
	{in: "internal/gui Server.startReportingJob", recoverIn: "guard"},
	{in: "internal/gui Server.runValuation", recoverIn: "guard"}, // reportingJobInBackground (VP3a)
	{in: "internal/parquetcache New", recoverIn: "execute"},      // each background conversion reports its panic through its Job
	{in: "projection Engine.Run", recoverIn: "projectBatch"},     // the workers: a recover per batch, so the batch still reaches the collector
	{in: "projection Engine.Run"},                                // the reader
	{in: "projection Engine.Run", noPanic: "wg.Wait and close of a channel only it closes"},
	{in: "internal/gui Server.startRun", recoverIn: "guard"},             // runInBackground
	{in: "internal/gui Server.startQueue", recoverIn: "guard"},           // queueInBackground: a guard per run
	{in: "internal/gui Server.ListenAndOpen", recoverIn: "ExitWhenIdle"}, // QuitWhenIdle
	{in: "internal/gui Server.startGenerate", recoverIn: "guard"},        // generateInBackground
	{in: "scenarios/generate Run"},                                       // a generator per scenario: its recover is the scenario's error
	{in: "internal/rungraph execution.launch"},                           // a node of the run graph: runNode's recover is the node's error
	{in: "cmd/actuarigo-gui launcher.start"},                             // the pages' server beside the window (DW1)
	{in: "cmd/actuarigo-gui launcher.openWindow"},                        // -smoke's wait for the page's first ping
	{in: "cmd/actuarigo-gui desktop.run"},                                // the system's quit closing the window (window_desktop.go, -tags desktop)
	{in: "assets runOffEach", recoverIn: "solveScenario"},                // a per-scenario solve's scenarios side by side (PF2): a recover per scenario, its error
}

func TestGoStatementsRecover(t *testing.T) {
	root := "../.."
	type found struct {
		in   string
		dir  string
		stmt *ast.GoStmt
	}
	var got []found
	funcs := map[string]map[string]*ast.FuncDecl{} // dir → function name → declaration
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); path != root && (n == "testdata" || strings.HasPrefix(n, ".") || n == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		dir, _ := filepath.Rel(root, filepath.Dir(path))
		dir = filepath.ToSlash(dir)
		if funcs[dir] == nil {
			funcs[dir] = map[string]*ast.FuncDecl{}
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			funcs[dir][fn.Name.Name] = fn
			name := fn.Name.Name
			if fn.Recv != nil && len(fn.Recv.List) == 1 {
				name = recvName(fn.Recv.List[0].Type) + "." + name
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				if g, ok := n.(*ast.GoStmt); ok {
					got = append(got, found{in: dir + " " + name, dir: dir, stmt: g})
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string][]goStmt{}
	for _, g := range goStatements {
		listed[g.in] = append(listed[g.in], g)
	}
	seen := map[string]int{}
	for _, f := range got {
		i := seen[f.in]
		seen[f.in]++
		pos := fset.Position(f.stmt.Pos())
		if i >= len(listed[f.in]) {
			t.Errorf("%s: a go statement in %s that goStatements does not list: list it, with the recover that keeps a panic in it from killing the process", pos, f.in)
			continue
		}
		g := listed[f.in][i]
		if g.noPanic != "" {
			continue
		}
		body, what := goBody(f.stmt, funcs[f.dir])
		if body == nil {
			t.Errorf("%s: cannot find the function the go statement starts (%s)", pos, what)
			continue
		}
		if g.recoverIn == "" {
			if !hasRecover(body) {
				t.Errorf("%s: the goroutine (%s) has no recover(): a panic in it kills the process", pos, what)
			}
			continue
		}
		fn := funcs[f.dir][g.recoverIn]
		switch {
		case !calls(body, g.recoverIn):
			t.Errorf("%s: the goroutine (%s) does not call %s, whose recover goStatements says covers it", pos, what, g.recoverIn)
		case fn == nil || !hasRecover(fn.Body):
			t.Errorf("%s: %s, which goStatements says covers the goroutine, has no recover()", pos, g.recoverIn)
		}
	}
	for in, gs := range listed {
		if seen[in] < len(gs) {
			t.Errorf("goStatements lists %d go statements in %s, the code has %d: remove the entry", len(gs), in, seen[in])
		}
	}
}

// goBody is the body of the function a go statement starts: a function
// literal's, or a function or method of the same package called by name.
func goBody(g *ast.GoStmt, funcs map[string]*ast.FuncDecl) (*ast.BlockStmt, string) {
	switch fn := g.Call.Fun.(type) {
	case *ast.FuncLit:
		return fn.Body, "a function literal"
	case *ast.Ident:
		if d := funcs[fn.Name]; d != nil {
			return d.Body, fn.Name
		}
		return nil, fn.Name
	case *ast.SelectorExpr:
		if d := funcs[fn.Sel.Name]; d != nil {
			return d.Body, fn.Sel.Name
		}
		return nil, fn.Sel.Name
	}
	return nil, fmt.Sprintf("%T", g.Call.Fun)
}

func hasRecover(body *ast.BlockStmt) bool { return calls(body, "recover") }

// calls reports whether body calls name (a function, or a method by its name).
func calls(body *ast.BlockStmt, name string) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return !found
		}
		switch f := c.Fun.(type) {
		case *ast.Ident:
			found = found || f.Name == name
		case *ast.SelectorExpr:
			found = found || f.Sel.Name == name
		}
		return !found
	})
	return found
}

func recvName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return recvName(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return recvName(t.X)
	}
	return "?"
}
