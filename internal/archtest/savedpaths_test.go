package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// handJoins are the functions that join a name to a file's folder, or take
// a path that may be absolute or not, without yamlx.Rel or yamlx.Resolve,
// each with the name it joins: none is a path as a user's file writes it
// ("dir/file.go Func": why).
var handJoins = map[string]string{
	"internal/gui/blankrules.go checkText":                         "a scratch file the program names",
	"internal/gui/deals.go deals":                                  "the model's deals folder, a fixed name",
	"internal/gui/everyproduct_check.go creditingStopped":          "a scratch file the program names",
	"internal/gui/generators.go listGenerators":                    "names listed from the folder",
	"internal/gui/handle.go pagePath":                              "a part with no \\ of a path a page sent whole; one with a \\ goes through yamlx.Resolve",
	"internal/gui/newsales.go loadSalesText":                       "a scratch file the program names",
	"internal/gui/projections.go heldModel":                        "the projections folder's file the program names",
	"internal/gui/keptfiles.go keptSales":                          "a new line's files, named by the program",
	"internal/gui/makemodel.go copiedLink":                         "an absolute path moved to the copy; a relative one goes through yamlx.Resolve",
	"internal/gui/makemodel.go copiedOut":                          "the copy's output folder; the path read goes through yamlx.Resolve",
	"internal/gui/makemodel.go runHistory":                         "names listed from the folder",
	"internal/gui/newproducts.go besideRel":                        "a new file's name; the path read goes through resolve",
	"internal/gui/newproducts.go changeProductsWith":               "new files' names",
	"internal/gui/newsales.go salesCheck":                          "a new plan's name, made by the program",
	"internal/gui/newsales_save.go createSalesPlan":                "a new cells file's name, made by the program",
	"internal/gui/newsales_save.go keptCells":                      "a new cells file's name",
	"internal/gui/portfolios.go changeStrategies":                  "a new strategy's file name, checked as a name",
	"internal/gui/projections.go changeProjections":                "the projections folder and new files' names",
	"internal/gui/projections.go copyShared":                       "a copy's name, made by the program",
	"internal/gui/projections.go ownFile":                          "the projections folder, a fixed name",
	"internal/gui/projections.go projections":                      "the projections folder and its files' names",
	"internal/gui/scenarioimport.go describePath":                  "a new description's file name",
	"internal/gui/sensitivity_page.go sensitivityRename":           "a renamed file's name",
	"internal/gui/shapedtables.go checkShaped":                     "a scratch file the program names",
	"internal/gui/shapedtables.go shapedFiles":                     "names listed from the folder",
	"internal/gui/starter.go starterPlace":                         "a file inside the shipped starter",
	"internal/gui/starter.go startPortfolio":                       "files of the shipped starter",
	"internal/gui/structure.go structureViewOf":                    "the structure files' fixed names; a named one goes through resolve",
	"internal/gui/structure_mapping.go postStructureMappingExport": "an export's name in the folder picked",
	"internal/gui/tablesexport.go tablesExport":                    "a workbook's name in the folder picked, refused with a separator in it",
	"internal/gui/templates.go templatesDir":                       "the templates folder, a fixed name",
	"internal/gui/valuation.go freeRulesFile":                      "a new rules file's name, made by the program",
	"internal/gui/valuation.go rulesStandIn":                       "a scratch file the program names",
	"internal/gui/valuation_copy.go copyTable":                     "a copy's folder, named by the program",
	"internal/gui/valuation_place_closetable.go closeRulesDir":     "the valuation's own folder",
	"internal/gui/valuation_place_save.go valuationSaveFile":       "a file's name in the folder picked, refused with a separator in it",
	"internal/gui/valuation_run_curves.go programCurvesDir":        "the valuation's own folder",
	"internal/gui/valuation_scenarios.go closeCurvesFile":          "the valuation's own folder",
	"internal/gui/valuation_scenarios.go closeTablesDir":           "the valuation's own folder",
	"internal/gui/valuation_scenarios.go curvesFileWords":          "the valuation's own folder",
	"internal/gui/valuation_scenarios.go valuationCurveCheck":      "a scratch file the program names",
	"internal/gui/valuation_scenarios.go withStandIn":              "a scratch file the program names",
	"internal/gui/valuations_home.go createValuation":              "the valuations folder, a fixed name",
	"internal/gui/valuations_home.go renameValuation":              "a renamed file's name",
	"internal/modeltables/add.go addFolder":                        "the command line's -folder, typed on this computer",
	"internal/modeltables/uses.go RunFileCandidates":               "the projections folder, a fixed name",
	"internal/upgrade/assets.go sensitivities":                     "new files' names, made by the upgrade",
	"internal/upgrade/upgrade.go FileText":                         "the signed file's fixed name",
	"internal/xlsx/book.go target":                                 "a part inside a workbook, always written with /",
	"regimes/regimes.go regimeIn":                                  "a built-in plan's own extends; one on the disk goes through yamlx.Rel",
	"reporting/aoc/rolled_asset_files.go stageClassFile":           "a staged copy's name, made by the program",
	"reporting/period/sharedstore.go sharedWith":                   "a model's name as the shared store recorded it, always with /",
	"reporting/setup.go DefaultCloses":                             "the closes folder, named by the program",
}

// A path as a user's file writes it becomes a file's path in one place,
// yamlx.Rel and yamlx.Resolve, which read a \ saved on Windows as a folder
// (ACT-386). A join made by hand in non-test code is found by its shape: a
// name that is not written out, joined (filepath.Join, path.Join, or +) to
// filepath.Dir(...), called there or first put in a variable of the
// function; or any such join in a function that asks filepath.IsAbs. It
// fails until it goes through yamlx or is listed in handJoins, with why.
//
// It does not see a folder handed in as an argument or kept in a field and
// joined with no IsAbs beside it (filepath.Join(p.Dir, name)), nor a second
// join in a function already listed. The runs of the backslash twins
// (internal/drift, reporting/period) stand behind it.
func TestSavedPathsJoinedInOnePlace(t *testing.T) {
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	seen := map[string]bool{}
	call := func(n ast.Node, name string) *ast.CallExpr {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return nil
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != name {
			return nil
		}
		if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "filepath" && x.Name != "path" {
			return nil
		}
		return c
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if n := d.Name(); path != root && (strings.HasPrefix(n, ".") || n == "testdata" || n == "node_modules") || rel == "tools" || rel == "internal/yamlx" {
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
		for _, decl := range file.Decls {
			where := rel + " (package level)"
			if fn, ok := decl.(*ast.FuncDecl); ok {
				where = rel + " " + fn.Name.Name
			}
			asksAbs, folders := false, map[string]bool{}
			ast.Inspect(decl, func(n ast.Node) bool {
				if call(n, "IsAbs") != nil {
					asksAbs = true
				}
				if a, ok := n.(*ast.AssignStmt); ok && len(a.Lhs) == len(a.Rhs) {
					for i, r := range a.Rhs {
						if id, ok := a.Lhs[i].(*ast.Ident); ok && call(r, "Dir") != nil {
							folders[id.Name] = true
						}
					}
				}
				return true
			})
			folder := func(e ast.Expr) bool {
				id, ok := e.(*ast.Ident)
				return ok && folders[id.Name] || call(e, "Dir") != nil
			}
			found := func(at ast.Node) {
				if _, ok := handJoins[where]; ok {
					seen[where] = true
					return
				}
				t.Errorf("%s: %s joins a name to a folder by hand: a path a file names is read with yamlx.Rel or yamlx.Resolve; list any other in handJoins, with why", fset.Position(at.Pos()), where)
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				if b, ok := n.(*ast.BinaryExpr); ok && b.Op == token.ADD {
					if folder(b.X) {
						found(b)
					}
					return true
				}
				j := call(n, "Join")
				if j == nil || len(j.Args) < 2 || !asksAbs && !folder(j.Args[0]) {
					return true
				}
				for _, a := range j.Args[1:] {
					if _, written := a.(*ast.BasicLit); !written {
						found(j)
						break
					}
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for where := range handJoins {
		if !seen[where] {
			t.Errorf("handJoins lists %s, which joins none now: remove the entry", where)
		}
	}
}
