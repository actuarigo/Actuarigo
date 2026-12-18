package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A call that must go through one shared mechanism (the project rules, Conventions):
// the call is allowed only in the packages under owner and at the sites in
// allow ("dir/file.go Func": why), and every allowed site must still exist.
type forbiddenCall struct {
	pkg, name string   // the call: name in the package whose import path is pkg
	owner     []string // module directories (and their subdirectories) where it is allowed
	in        []string // where the rule holds: module directories (and subdirectories); empty is everywhere
	rule      string   // what to call instead
	allow     map[string]string
}

var forbiddenCalls = []forbiddenCall{
	{pkg: "strconv", name: "ParseFloat", owner: []string{"internal/yamlx"},
		rule: "parse with yamlx.ParseFinite, which rejects NaN and ±Inf",
		allow: map[string]string{
			"internal/runner/sensitivities.go delta": "parses the run's own output, and treats an error as blank",
		}},
	{pkg: "os", name: "WriteFile", owner: []string{"internal/yamlx"}, in: writers,
		rule: "write user files with yamlx.WriteFileAtomic, output files with createOutput"},
	{pkg: "os", name: "Create", owner: []string{"internal/yamlx"}, in: writers,
		rule: "write output files with createOutput (internal/runner/outfile.go), user files with yamlx.WriteFileAtomic",
		allow: map[string]string{
			"internal/runner/outfile.go createOutput": "the output files' temp-and-rename helper",
		}},
	{pkg: "encoding/csv", name: "NewReader", owner: []string{"internal/yamlx"},
		rule: "open CSV input with yamlx.NewCSVReader, which drops a UTF-8 byte-order mark"},
	{pkg: "os", name: "Open", owner: []string{"internal/yamlx"}, in: loaders,
		rule: "open input files with yamlx.Open, the one place a run's inputs are opened",
		allow: map[string]string{
			"internal/runner/lcfstore.go readEntry":   "reads the LCF store's own entries and file-hash records; it reads no run input",
			"internal/runner/lcfstore.go entryHeader": "reads an LCF store entry's header line; it reads no run input",
		}},
	{pkg: "os", name: "ReadFile", owner: []string{"internal/yamlx"}, in: loaders,
		rule: "read input files with yamlx.ReadFile, the one place a run's inputs are opened",
		allow: map[string]string{
			"cmd/actuarigo/upgrade.go topKeys":           "actuarigo upgrade rewrites files; it reads no run input",
			"scenarios/upgrade.go UpgradeProjectionTree": "actuarigo upgrade-scenarios rewrites files; it reads no run input",
			"internal/runner/lineresult.go keepStreamed": "reads back the line's own output files, just streamed, into its result; it reads no run input",
		}},
	{pkg: "github.com/actuarigo/actuarigo/internal/layout", name: "NewReader", owner: []string{"internal/layout"}, in: []string{"assets", "internal/gui"},
		rule: "open an asset record file with assets.NewRecordReader, which fills the fields its format gives by rules or a table"},
	{pkg: "github.com/actuarigo/actuarigo/internal/layout", name: "NewReaderWithOptions", owner: []string{"internal/layout"}, in: []string{"assets", "internal/gui"},
		rule: "open an asset record file with assets.NewRecordReader, which fills the fields its format gives by rules or a table and reads a column the file lacks as the in-force reader does",
		allow: map[string]string{
			"assets/derive.go NewRecordReader": "the one place an asset record file's reader is opened",
		}},
}

// loaders are the engine and loader packages, where a run's input files
// are read (through yamlx.Open and yamlx.ReadFile). The GUI reads through
// its own Files seam; the docs generator and actuarigo upgrade read no run
// input.
var loaders = []string{"assets", "assumptions", "financials", "projection", "reinsurance", "reserves", "scenarios",
	"internal/layout", "internal/runner", "internal/xlsx", "cmd/actuarigo", "cmd/actuarigo-gui"}

// writers are where files are written, atomically (the project rules, Conventions).
var writers = []string{"internal/gui", "internal/runner", "internal/rungraph", "internal/upgrade", "cmd"}

func TestForbiddenCalls(t *testing.T) {
	root := "../.."
	fset := token.NewFileSet()
	seen := map[string]bool{}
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
		imports := map[string]string{} // local name → import path
		for _, im := range file.Imports {
			p := strings.Trim(im.Path.Value, `"`)
			name := p[strings.LastIndex(p, "/")+1:]
			if im.Name != nil {
				name = im.Name.Name
			}
			imports[name] = p
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			var where string
			if ok {
				where = rel + " " + fn.Name.Name
			} else {
				where = rel + " (package level)"
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				x, ok := sel.X.(*ast.Ident)
				if !ok {
					return true
				}
				for _, fc := range forbiddenCalls {
					if sel.Sel.Name != fc.name || imports[x.Name] != fc.pkg {
						continue
					}
					if under(dir, fc.owner) || len(fc.in) > 0 && !under(dir, fc.in) {
						continue
					}
					if _, ok := fc.allow[where]; ok {
						seen[where] = true
						continue
					}
					t.Errorf("%s: %s.%s in %s: %s (or allowlist the site in forbiddenCalls, with why)", fset.Position(call.Pos()), x.Name, fc.name, where, fc.rule)
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, fc := range forbiddenCalls {
		for where := range fc.allow {
			if !seen[where] {
				t.Errorf("forbiddenCalls allows %s.%s in %s, which no longer calls it: remove the entry", fc.pkg, fc.name, where)
			}
		}
	}
}

// under reports whether dir is one of dirs or below one.
func under(dir string, dirs []string) bool {
	return slices.ContainsFunc(dirs, func(d string) bool { return dir == d || strings.HasPrefix(dir, d+"/") })
}
