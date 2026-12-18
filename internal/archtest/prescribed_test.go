package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// prescribedReads are the sites that read the prescribed tables the engine
// reads with no file a model names (tables.Prescribed: "dir/file.go Func"),
// each with the function beside it that says which model settings make a
// run read them (XL2a item 2: a model's export lists the prescribed tables
// its runs read by calling those functions). A new read of
// tables.Prescribed fails until it is listed here with its declaration.
var prescribedReads = map[string]string{
	"assumptions/prudentmortality.go prescribedRows": "PrescribedTablesRead",  // VM-20's Grading Table and margin tables
	"assets/pbrrating.go shippedTableKBytes":         "ReadsShippedTableK",    // VM-20 Table K
	"reporting/compile/npr_basis.go shippedTable":    "ReadsCSO2017LoadedANB", // the 2017 CSO loaded ANB
}

// prescribedSite is a use of tables.Prescribed: where ("dir/file.go Func")
// and its position.
type prescribedSite struct{ where, pos string }

// prescribedSites are every use of tables.Prescribed in the module's
// non-test Go files outside the tables package, and the exported functions
// each folder declares ("dir Func").
func prescribedSites(t *testing.T, root string) (sites []prescribedSite, funcs map[string]bool) {
	t.Helper()
	fset := token.NewFileSet()
	funcs = map[string]bool{}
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
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		dir := filepath.ToSlash(filepath.Dir(rel))
		if dir == "tables" {
			return nil
		}
		local := ""
		for _, im := range file.Imports {
			if p := strings.Trim(im.Path.Value, `"`); p == module+"/tables" {
				local = "tables"
				if im.Name != nil {
					local = im.Name.Name
				}
			}
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			where := rel + " (package level)"
			if ok {
				where = rel + " " + fn.Name.Name
				if fn.Recv == nil {
					funcs[dir+" "+fn.Name.Name] = true
				}
			}
			if local == "" {
				continue
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Prescribed" {
					return true
				}
				if x, ok := sel.X.(*ast.Ident); ok && x.Name == local {
					sites = append(sites, prescribedSite{where, fset.Position(sel.Pos()).String()})
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return sites, funcs
}

// undeclaredPrescribed are the problems with sites against declared: a
// read no entry lists, an entry whose declaring function is not in its
// folder, and an entry no read is at any more.
func undeclaredPrescribed(sites []prescribedSite, funcs map[string]bool, declared map[string]string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range sites {
		if _, ok := declared[s.where]; !ok {
			out = append(out, fmt.Sprintf("%s: tables.Prescribed is read in %s, which no declaration covers: add a function beside it saying which model settings make a run read it, list it in prescribedReads, and call it from internal/modeltables' UsedTables", s.pos, s.where))
			continue
		}
		seen[s.where] = true
	}
	for where, fn := range declared {
		dir := filepath.ToSlash(filepath.Dir(strings.Fields(where)[0]))
		if !funcs[dir+" "+fn] {
			out = append(out, fmt.Sprintf("prescribedReads names %s for %s, which %s does not declare", fn, where, dir))
		}
		if !seen[where] {
			out = append(out, fmt.Sprintf("prescribedReads lists %s, which no longer reads tables.Prescribed: remove the entry", where))
		}
	}
	slices.Sort(out)
	return out
}

// XL2a item 2: every read of tables.Prescribed has its declaration.
func TestPrescribedReadsDeclared(t *testing.T) {
	sites, funcs := prescribedSites(t, "../..")
	for _, p := range undeclaredPrescribed(sites, funcs, prescribedReads) {
		t.Error(p)
	}
}

// The check fails on a read no function declares.
func TestPrescribedReadsUndeclaredFails(t *testing.T) {
	sites, funcs := prescribedSites(t, "../..")
	sites = append(sites, prescribedSite{"assets/newread.go readIt", "assets/newread.go:1:1"})
	got := undeclaredPrescribed(sites, funcs, prescribedReads)
	if len(got) != 1 || !strings.Contains(got[0], "assets/newread.go readIt") {
		t.Errorf("an undeclared read: %q", got)
	}
	got = undeclaredPrescribed(sites[:len(sites)-1], funcs, map[string]string{"assets/pbrrating.go shippedTableKBytes": "NoSuchFunc"})
	if !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "NoSuchFunc") }) {
		t.Errorf("a declaration that is not there: %q", got)
	}
}
