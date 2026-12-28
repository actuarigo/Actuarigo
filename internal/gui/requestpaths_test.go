package gui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// A request's text that is no path: the names of body fields and query
// keys that hold a word, a name, a date or a value to write. A name used
// for both (from, file, layout) is a path where its field is tagged
// path:"file", else it is listed by its type below.
var requestWords = strings.Fields(`action name tags how kind role line lines field fields strategies strategy product op to label entity
	value by reason input url title mode date key header rows type delimiter names record
	column tenor index scenario time columns rate_type compounding item block released_rules kept_rules overrides blanked on
	content id shape between edited class portfolio portfolios unset basis entities target values
	request_id confirm cancel copied cells_name parent base cells blank date_format separator default
	value_list leave_out ignore allowed_values table_columns defaults_confirmed`)

// requestWordFields are the fields whose name is a path's elsewhere and that
// hold none here, or one a file keeps as it was written.
var requestWordFields = map[string]string{
	"portfoliosReq.start":     "how a new portfolio starts: blank, copy or extend",
	"portfoliosReq.from":      "a portfolio's name",
	"classesReq.start":        "how a new class starts",
	"classesReq.from":         "a class's name",
	"productsReq.start":       "how a new product starts",
	"productsReq.from":        "a product's name",
	"createSensReq.from":      "a sensitivity's name",
	"renameReq.from":          "a sensitivity's name",
	"valuationCopy.from":      "a valuation's name",
	"tablesAddReq.folder":     "a folder named from the model's tables folder",
	"tablesImportReq.old":     "a workbook's file name, as the model recorded it",
	"salesCheckReq.layout":    "as the model writes it, read through resolve",
	"specState.from_table":    "a layout's own value, written back as the file has it",
	"postRecentModels.remove": "a Recent models entry, matched as listed",
	"docReq.tables":           "receipts (random text tableWrite gives), not paths",
	"valuationSave.known":     "names of the members the page listed, by input: sets, groups, entities, blocks",
	"docReq.before":           "a receipt (random text checkFirst gives), not a path",
	"tableTakeBack.made":      "receipts (random text tableWrite gives), not paths",
}

// requestWordQueries are the query keys that hold no path.
var requestWordQueries = strings.Fields(`id since limit column value name doc set record saved entities blocks lines portfolios line product
	from to key class library reference side valuation period close view kind all_lines template portfolio size months
	statutory_basis picked block entity cohort treaty exact group t`)

// Every text a page's request carries is a path (its field tagged
// path:"file", its query key in pageQueries), which is read as a saved path
// is (pagePath), or is listed above as none (ACT-386). A new field or key
// fails here until it is one or the other.
func TestRequestPathsDeclared(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(f fs.FileInfo) bool { return !strings.HasSuffix(f.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	named := map[string]ast.Expr{}
	var funcs []*ast.FuncDecl
	for _, f := range pkgs["gui"].Files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				funcs = append(funcs, d)
			case *ast.GenDecl:
				for _, s := range d.Specs {
					if ts, ok := s.(*ast.TypeSpec); ok {
						named[ts.Name.Name] = ts.Type
					}
				}
			}
		}
	}
	usedWords, usedQueries, fields := map[string]bool{}, map[string]bool{}, 0
	seen := map[string]bool{}
	var walk func(e ast.Expr, in string)
	walk = func(e ast.Expr, in string) {
		switch x := e.(type) {
		case *ast.Ident:
			if to, ok := named[x.Name]; ok && !seen[x.Name] {
				seen[x.Name] = true
				walk(to, x.Name)
			}
		case *ast.StarExpr:
			walk(x.X, in)
		case *ast.ArrayType:
			walk(x.Elt, in)
		case *ast.MapType:
			walk(x.Value, in)
		case *ast.StructType:
			for _, f := range x.Fields.List {
				walk(f.Type, in)
				if len(f.Names) == 0 || !f.Names[0].IsExported() {
					continue
				}
				tag := ""
				if f.Tag != nil {
					tag, _ = strconv.Unquote(f.Tag.Value)
				}
				key, _, _ := strings.Cut(reflect.StructTag(tag).Get("json"), ",")
				ty := types.ExprString(f.Type)
				isPath := reflect.StructTag(tag).Get("path")
				if isPath != "" && (isPath != "file" || ty != "string" && ty != "[]string") {
					t.Errorf("%s: %s.%s: path:%q goes on a string or []string as path:\"file\"", fset.Position(f.Pos()), in, key, isPath)
				}
				if !strings.Contains(strings.ReplaceAll(ty, "map[string]", ""), "string") || isPath != "" {
					continue
				}
				fields++
				where := in + "." + key
				if _, ok := requestWordFields[where]; ok {
					usedWords[where] = true
				} else if slices.Contains(requestWords, key) {
					usedWords[key] = true
				} else {
					t.Errorf("%s: %s is text a page sends: tag it path:\"file\" when it names a file or a folder whole, else list it in requestWords", fset.Position(f.Pos()), where)
				}
			}
		}
	}
	// A body's type: decode[T], postChange's function, or the variable a
	// handler gives readJSON.
	param := func(fn ast.Expr) ast.Expr {
		switch x := fn.(type) {
		case *ast.FuncLit:
			return x.Type.Params.List[0].Type
		case *ast.SelectorExpr:
			if i := slices.IndexFunc(funcs, func(d *ast.FuncDecl) bool {
				return d.Name.Name == x.Sel.Name && d.Recv != nil && types.ExprString(d.Recv.List[0].Type) == "*Server"
			}); i >= 0 {
				return funcs[i].Type.Params.List[0].Type
			}
		}
		return nil
	}
	bodies := 0
	for _, fn := range funcs {
		if fn.Body == nil {
			continue
		}
		generic := fn.Type.TypeParams != nil
		vars := map[string]ast.Expr{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.ValueSpec:
				for _, id := range x.Names {
					vars[id.Name] = x.Type
				}
			case *ast.IndexExpr:
				if id, ok := x.X.(*ast.Ident); ok && id.Name == "decode" && !generic {
					bodies++
					walk(x.Index, fn.Name.Name)
				}
			case *ast.SelectorExpr:
				if x.Sel.Name == "Body" && types.ExprString(x.X) == "r" && fn.Name.Name != "readJSON" {
					t.Errorf("%s reads a request's body itself: read it with decode or readJSON", fn.Name.Name)
				}
			case *ast.CallExpr:
				switch types.ExprString(x.Fun) {
				case "postChange":
					bodies++
					if ty := param(x.Args[1]); ty != nil {
						walk(ty, fn.Name.Name)
					} else {
						t.Errorf("%s: the type %s sends postChange was not found", fset.Position(x.Pos()), fn.Name.Name)
					}
				case "readJSON":
					if generic {
						break
					}
					bodies++
					v, _ := x.Args[1].(*ast.UnaryExpr)
					if v == nil || vars[types.ExprString(v.X)] == nil {
						t.Errorf("%s: the type %s reads was not found", fset.Position(x.Pos()), fn.Name.Name)
						break
					}
					walk(vars[types.ExprString(v.X)], fn.Name.Name)
				}
				if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Get" && fn.Name.Name != "readQueryPaths" && len(x.Args) == 1 && isQuery(sel.X) {
					lit, ok := x.Args[0].(*ast.BasicLit)
					if !ok {
						t.Errorf("%s: a query key that is not written out", fset.Position(x.Pos()))
						break
					}
					key, _ := strconv.Unquote(lit.Value)
					usedQueries[key] = true
					if !slices.Contains(pageQueries, key) && !slices.Contains(requestWordQueries, key) {
						t.Errorf("%s: ?%s= is text a page sends: add it to pageQueries when it names a file or a folder whole, else to requestWordQueries", fset.Position(x.Pos()), key)
					}
				}
			}
			return true
		})
	}
	if bodies < 45 || fields < 100 || len(usedQueries) < 30 {
		t.Errorf("found only %d bodies, %d text fields and %d query keys", bodies, fields, len(usedQueries))
	}
	for where := range requestWordFields {
		if !usedWords[where] {
			t.Errorf("requestWordFields lists %s, which no request has: remove it", where)
		}
	}
	for _, key := range requestWords {
		if !usedWords[key] {
			t.Errorf("requestWords lists %s, which no request has: remove it", key)
		}
	}
	for _, key := range slices.Concat(pageQueries, requestWordQueries) {
		if !usedQueries[key] {
			t.Errorf("no handler reads ?%s=: remove it from its list", key)
		}
	}
}

// isQuery reports whether x is a request's query: r.URL.Query(), or a
// variable the handlers name for one.
func isQuery(x ast.Expr) bool {
	return slices.Contains([]string{"r.URL.Query()", "q", "query", "vc.view"}, types.ExprString(x))
}
