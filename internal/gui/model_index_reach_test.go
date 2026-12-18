package gui

import (
	"bufio"
	"bytes"
	"fmt"
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// projectionRoutes are the routes that serve the model's projections and
// its other pages (Home, the documents, products, portfolios, structure,
// sensitivities, the runs), not a valuation's: they may read the model's
// own index scenarios (a projection runs on them). Every other route the package
// mounts, a new one included, must reach no reader of the model's index
// file (TestRoutesReachNoModelIndexReader).
var projectionRoutes = []string{
	"GET /api/deals",
	"GET /api/doc",
	"GET /api/home",
	"GET /api/inforce/summary",
	"GET /api/layouts",
	"GET /api/newsales/recent",
	"GET /api/portfolios",
	"GET /api/portfolios/holdings",
	"GET /api/scenario-sets",
	"GET /api/schema",
	"GET /api/search-index",
	"GET /api/sensitivities/changes",
	"GET /api/strategies/universe",
	"GET /api/structure",
	"GET /api/structure/block",
	"GET /api/structure/mapping.csv",
	"GET /api/structure/product",
	"POST /api/asset-classes",
	"POST /api/assets/starter",
	"POST /api/check",
	"POST /api/deals",
	"POST /api/describe",
	"POST /api/doc",
	"POST /api/doc/preview",
	"POST /api/file",
	"POST /api/layouts/attribute",
	"POST /api/models/copy",
	"POST /api/newsales/check",
	"POST /api/newsales/plan",
	"POST /api/portfolios",
	"POST /api/products",
	"POST /api/projections",
	"POST /api/rate-table/check",
	"POST /api/reinsurance/check",
	"POST /api/remove",
	"POST /api/run",
	"POST /api/run/queue",
	"POST /api/scenario-save",
	"POST /api/scenario-sniff",
	"POST /api/strategies",
	"POST /api/structure",
	"POST /api/structure/check",
	"POST /api/structure/entities",
	"POST /api/structure/mapping",
	"POST /api/structure/mapping/export",
}

// modelIndexReaders are the calls that read the model's own index file:
// a function's full name, and whether the call reads it only when the
// calling function does not set the valuation's own index
// (runner.Options.ValuationIndex: a model loaded as a valuation).
var modelIndexReaders = map[string]bool{
	"github.com/actuarigo/actuarigo/projection.LoadSettings":         false,
	"github.com/actuarigo/actuarigo/projection.InspectSettings":      false,
	"github.com/actuarigo/actuarigo/scenarios.LoadIndexLevels":       false,
	"github.com/actuarigo/actuarigo/scenarios.ParseIndexLevels":      false,
	"github.com/actuarigo/actuarigo/internal/runner.LoadModel":       true,
	"github.com/actuarigo/actuarigo/internal/runner.LoadRolledModel": true,
	"github.com/actuarigo/actuarigo/reporting/compile.PreviewModel":  true,
}

// TestRoutesReachNoModelIndexReader: no route but projectionRoutes
// reaches a call that reads the model's own index file
// (modelIndexReaders) in the package's own call graph (owner,
// 2026-12-13: no valuation page reads it, for any purpose), whatever file
// or helper the call is in, so a new route, or a new path from one, is
// checked by default. The graph is built from the package's sources
// type-checked with the standard library (go/types, the dependencies'
// export data from go list), from every route a non-test file mounts
// (HandleFunc, Handle):
//   - a function or method named anywhere in a function's body (called,
//     or taken as a value: a handler, a place's Read) is reached;
//   - a package variable named is reached with everything its
//     initializer names (the placement and places tables);
//   - an interface method called reaches every method of the package of
//     that name whose type implements the interface;
//   - a variable or field the package writes with a value read from a
//     reader (directly, or through a local variable or a function that
//     reaches one) is a cache of it: a function naming that variable or
//     field reaches the writer.
//
// The one path allowed is the Index scenarios row's list of choices
// (indexChoices), which describes each index scenario set under
// Economics, the model's own file among them, as a set the valuation may
// choose. Not covered: a call inside another package (the reporting
// tree's own tests hold it to the valuation's index:
// TestNoValuationReadsModelIndex), a function value passed as an argument
// and called by the callee (the function passing it names it, so it is
// reached from there), and a function stored in a field by code no route
// reaches.
func TestRoutesReachNoModelIndexReader(t *testing.T) {
	g := loadCallGraph(t)
	allowed := map[string]bool{}
	for _, r := range projectionRoutes {
		if strings.Contains(r, "/api/valuation") || strings.Contains(r, "/api/reporting") {
			t.Errorf("%s is a valuation's route: it cannot be allowed to read the model's index", r)
		}
		allowed[r] = true
	}
	mounted := map[string]bool{}
	for _, r := range g.routes {
		mounted[r.pattern] = true
		if allowed[r.pattern] {
			continue
		}
		if chain := g.reachReader(r.roots); chain != nil {
			t.Errorf("route %s reaches a read of the model's index file: %s", r.pattern, strings.Join(chain, " → "))
		}
	}
	for _, r := range projectionRoutes {
		if !mounted[r] {
			t.Errorf("projectionRoutes lists %s, which no file mounts", r)
		}
	}
	if len(g.routes) < 50 {
		t.Fatalf("only %d routes found", len(g.routes))
	}
}

// route is a mounted route and the package's objects its handler names.
type route struct {
	pattern string
	roots   []types.Object
}

// callGraph is the package's functions and variables (types.Object) and
// what each reaches.
type callGraph struct {
	fset   *token.FileSet
	routes []route
	// edges: what an object's body or initializer reaches.
	edges map[types.Object][]types.Object
	// reader: the reader a function calls directly ("" for none).
	reader map[types.Object]string
	// skip: the one function a route may reach a reader through.
	skip types.Object
}

// reachReader is the chain from roots to a reader, nil when none.
func (g *callGraph) reachReader(roots []types.Object) []string {
	prev := map[types.Object]types.Object{}
	seen := map[types.Object]bool{}
	queue := []types.Object{}
	for _, r := range roots {
		if !seen[r] {
			seen[r] = true
			queue = append(queue, r)
		}
	}
	for len(queue) > 0 {
		o := queue[0]
		queue = queue[1:]
		if o == g.skip {
			continue
		}
		if why := g.reader[o]; why != "" {
			chain := []string{why}
			for x := o; x != nil; x = prev[x] {
				chain = append([]string{objName(x)}, chain...)
			}
			return chain
		}
		for _, n := range g.edges[o] {
			if !seen[n] {
				seen[n] = true
				prev[n] = o
				queue = append(queue, n)
			}
		}
	}
	return nil
}

// objName is an object as a chain names it: a method with its type.
func objName(o types.Object) string {
	if f, ok := o.(*types.Func); ok {
		if recv := f.Signature().Recv(); recv != nil {
			t := recv.Type()
			if p, ok := t.(*types.Pointer); ok {
				t = p.Elem()
			}
			if n, ok := t.(*types.Named); ok {
				return n.Obj().Name() + "." + f.Name()
			}
		}
	}
	if v, ok := o.(*types.Var); ok && v.IsField() {
		return "field " + v.Name()
	}
	return o.Name()
}

// loadCallGraph type-checks the package's non-test files and builds its
// call graph.
func loadCallGraph(t *testing.T) *callGraph {
	t.Helper()
	exports := map[string]string{}
	cmd := exec.Command("go", "list", "-export", "-deps", "-f", "{{.ImportPath}}\t{{.Export}}", ".")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.String())
	}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		if path, file, ok := strings.Cut(sc.Text(), "\t"); ok && file != "" {
			exports[path] = file
		}
	}
	bp, err := build.Default.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range bp.GoFiles {
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	conf := types.Config{Importer: importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		file, ok := exports[path]
		if !ok {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(file)
	})}
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}, Types: map[ast.Expr]types.TypeAndValue{}}
	pkg, err := conf.Check(bp.ImportPath, fset, files, info)
	if err != nil {
		t.Fatal(err)
	}
	g := &callGraph{fset: fset, edges: map[types.Object][]types.Object{}, reader: map[types.Object]string{}}
	g.skip = methodOf(pkg, "Server", "indexChoices")
	if g.skip == nil {
		t.Fatal("no Server.indexChoices")
	}

	// The package's methods by name, for an interface method's call.
	byName := map[string][]*types.Func{}
	for _, name := range pkg.Scope().Names() {
		tn, ok := pkg.Scope().Lookup(name).(*types.TypeName)
		if !ok {
			continue
		}
		ms := types.NewMethodSet(types.NewPointer(tn.Type()))
		for i := range ms.Len() {
			if f, ok := ms.At(i).Obj().(*types.Func); ok && f.Pkg() == pkg {
				byName[f.Name()] = append(byName[f.Name()], f)
			}
		}
	}
	implementers := func(iface *types.Interface, name string) []types.Object {
		var out []types.Object
		for _, f := range byName[name] {
			recv := f.Signature().Recv().Type()
			if types.Implements(recv, iface) || types.Implements(types.NewPointer(recv), iface) {
				out = append(out, f)
			} else if p, ok := recv.(*types.Pointer); ok && types.Implements(p.Elem(), iface) {
				out = append(out, f)
			}
		}
		return out
	}

	// The bodies: each function's, each package variable's initializer.
	type body struct {
		obj  types.Object
		node ast.Node
	}
	var bodies []body
	for _, f := range files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Body != nil {
					bodies = append(bodies, body{info.Defs[d.Name], d})
				}
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					vs, ok := sp.(*ast.ValueSpec)
					if !ok || d.Tok != token.VAR {
						continue
					}
					for _, n := range vs.Names {
						if o := info.Defs[n]; o != nil {
							bodies = append(bodies, body{o, vs})
						}
					}
				}
			}
		}
	}
	add := func(from, to types.Object) {
		if from != nil && to != nil && from != to && !slices.Contains(g.edges[from], to) {
			g.edges[from] = append(g.edges[from], to)
		}
	}
	ours := func(o types.Object) bool { return o != nil && o.Pkg() == pkg }
	// The Server's own state: a field selected on a *Server.
	server := pkg.Scope().Lookup("Server").Type()
	onServer := func(e ast.Expr) bool {
		t := info.TypeOf(e)
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		return t != nil && types.Identical(t, server)
	}
	// held is the cache a written expression is part of, nil for none: a
	// package variable, or a field of the Server (state that lasts from
	// one request to the next; a local value's fields do not).
	held := func(e ast.Expr) types.Object {
		for {
			switch x := e.(type) {
			case *ast.Ident:
				if o := info.Uses[x]; ours(o) && o.Parent() == pkg.Scope() {
					return o
				}
				return nil
			case *ast.SelectorExpr:
				if onServer(x.X) {
					return info.Uses[x.Sel]
				}
				e = x.X
			case *ast.IndexExpr:
				e = x.X
			case *ast.StarExpr:
				e = x.X
			case *ast.ParenExpr:
				e = x.X
			default:
				return nil
			}
		}
	}
	// storeMethods are a cache's methods that put a value in it.
	storeMethods := map[string]bool{"Store": true, "LoadOrStore": true, "Swap": true, "Put": true, "put": true, "Set": true, "set": true}
	type write struct {
		writer, target types.Object
		rhs            []ast.Expr
	}
	var writes []write
	locals := map[types.Object][]ast.Expr{} // a local variable's assigned values
	for _, b := range bodies {
		setsValuationIndex := false
		ast.Inspect(b.node, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Name == "ValuationIndex" {
				if v, ok := info.Uses[id].(*types.Var); ok && v.IsField() && v.Pkg() != nil && v.Pkg().Path() == "github.com/actuarigo/actuarigo/internal/runner" {
					setsValuationIndex = true
				}
			}
			return true
		})
		ast.Inspect(b.node, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.Ident:
				o := info.Uses[x]
				switch o := o.(type) {
				case *types.Func:
					if ours(o) {
						if recv := o.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
							for _, impl := range implementers(recv.Type().Underlying().(*types.Interface), o.Name()) {
								add(b.obj, impl)
							}
						} else {
							add(b.obj, o.Origin())
						}
						return true
					}
					if recv := o.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
						for _, impl := range implementers(recv.Type().Underlying().(*types.Interface), o.Name()) {
							add(b.obj, impl)
						}
						return true
					}
					full := o.FullName()
					if valuationOK, isReader := modelIndexReaders[full]; isReader && !(valuationOK && setsValuationIndex) {
						if g.reader[b.obj] == "" {
							g.reader[b.obj] = full
						}
					}
				case *types.Var:
					if ours(o) && o.Parent() == pkg.Scope() {
						add(b.obj, o)
					}
				}
			case *ast.SelectorExpr:
				if onServer(x.X) {
					if v, ok := info.Uses[x.Sel].(*types.Var); ok && v.IsField() {
						add(b.obj, v)
					}
				}
			case *ast.AssignStmt:
				for i, l := range x.Lhs {
					rhs := x.Rhs
					if len(x.Rhs) == len(x.Lhs) {
						rhs = x.Rhs[i : i+1]
					}
					if id, ok := l.(*ast.Ident); ok {
						if o := info.Defs[id]; o != nil {
							locals[o] = append(locals[o], rhs...)
							continue
						}
						if o := info.Uses[id]; o != nil && o.Parent() != pkg.Scope() {
							locals[o] = append(locals[o], rhs...)
							continue
						}
					}
					if o := held(l); o != nil {
						writes = append(writes, write{writer: b.obj, target: o, rhs: rhs})
					}
				}
			case *ast.ValueSpec:
				for i, id := range x.Names {
					if o := info.Defs[id]; o != nil && o.Parent() != pkg.Scope() && i < len(x.Values) {
						locals[o] = append(locals[o], x.Values[i])
					}
				}
			case *ast.CallExpr:
				// A value handed to a variable's or field's method (a
				// cache's Store or Put) is a write of it.
				if sel, ok := x.Fun.(*ast.SelectorExpr); ok && len(x.Args) > 0 && storeMethods[sel.Sel.Name] {
					if o := held(sel.X); o != nil {
						writes = append(writes, write{writer: b.obj, target: o, rhs: x.Args})
					}
				}
			}
			return true
		})
	}
	// A function reaches a reader: by its edges, to a fixed point
	// (caches included, below).
	reaches := func() map[types.Object]bool {
		out := map[types.Object]bool{}
		for o, r := range g.reader {
			if r != "" {
				out[o] = true
			}
		}
		for changed := true; changed; {
			changed = false
			for o, es := range g.edges {
				if out[o] || o == g.skip {
					continue
				}
				if slices.ContainsFunc(es, func(e types.Object) bool { return out[e] }) {
					out[o], changed = true, true
				}
			}
		}
		return out
	}
	// A value read from a reader: it names a reader, a function that
	// reaches one, or a local variable holding such a value.
	tainted := func(e ast.Expr, r, held map[types.Object]bool) bool {
		found := false
		ast.Inspect(e, func(n ast.Node) bool {
			if found {
				return false
			}
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			o := info.Uses[id]
			if f, ok := o.(*types.Func); ok {
				_, isReader := modelIndexReaders[f.FullName()]
				found = isReader || r[f.Origin()]
				return true
			}
			found = o != nil && (held[o] || r[o])
			return true
		})
		return found
	}
	// Caches: a variable or field written with a value read from a reader
	// reaches its writer; to a fixed point.
	for changed := true; changed; {
		changed = false
		r := reaches()
		held := map[types.Object]bool{} // locals holding a value read from a reader
		for grew := true; grew; {
			grew = false
			for o, vals := range locals {
				if !held[o] && slices.ContainsFunc(vals, func(e ast.Expr) bool { return tainted(e, r, held) }) {
					held[o], grew = true, true
				}
			}
		}
		for _, w := range writes {
			if slices.Contains(g.edges[w.target], w.writer) {
				continue
			}
			if slices.ContainsFunc(w.rhs, func(e ast.Expr) bool { return tainted(e, r, held) }) {
				add(w.target, w.writer)
				changed = true
			}
		}
	}

	// The routes: every pattern a non-test file mounts, and what its
	// handler names.
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "HandleFunc" && sel.Sel.Name != "Handle") {
				return true
			}
			tv, ok := info.Types[call.Args[0]]
			if !ok || tv.Value == nil {
				return true
			}
			pattern, err := strconv.Unquote(tv.Value.ExactString())
			if err != nil {
				return true
			}
			var roots []types.Object
			ast.Inspect(call.Args[1], func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					if o := info.Uses[id]; ours(o) {
						if f, ok := o.(*types.Func); ok {
							o = f.Origin()
						}
						roots = append(roots, o)
					}
				}
				return true
			})
			g.routes = append(g.routes, route{pattern: pattern, roots: roots})
			return true
		})
	}
	return g
}

// methodOf is the package's method name of type typ.
func methodOf(pkg *types.Package, typ, name string) types.Object {
	tn, ok := pkg.Scope().Lookup(typ).(*types.TypeName)
	if !ok {
		return nil
	}
	o, _, _ := types.LookupFieldOrMethod(types.NewPointer(tn.Type()), true, pkg, name)
	return o
}
