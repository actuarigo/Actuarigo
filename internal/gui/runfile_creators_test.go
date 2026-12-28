package gui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// runFileCreators are the only functions that may create a run file
// (MF1a, P12): the projections' create, duplicate and rename actions,
// and the wrapper they call. Every other write of a run file goes through
// mayWriteRunFile with creating false, which refuses one that does not
// exist.
var runFileCreators = map[string]string{
	"changeProjections": "the projections' create, duplicate and rename actions",
	"createRunFile":     "the creating write those actions call",
	"copyRunFile":       "Save model as, copying the model's run files into the copy (P12)",
}

// runFileWriters are the only functions that may turn a run file into
// text or write it themselves: putRunFile, behind mayWriteRunFile.
var runFileWriters = map[string]string{
	"putRunFile":     "the one write of a run file, behind mayWriteRunFile",
	"patchedRunFile": "the text putRunFile writes over a run file, its own text kept",
}

// runFileFindings are the calls in a file that write a run file outside
// those lists: runner.RunFileText or runner.SaveRunFile outside the
// writers; createRunFile, or putRunFile or mayWriteRunFile with a
// creating argument other than false, outside the creators.
func runFileFindings(fset *token.FileSet, f *ast.File) []string {
	var out []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		where := fn.Name.Name
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			name := sel.Sel.Name
			pos := fset.Position(call.Pos())
			at := filepath.Base(pos.Filename) + " " + where
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == "runner" && (name == "RunFileText" || name == "SaveRunFile") {
				if _, ok := runFileWriters[where]; !ok {
					out = append(out, at+": runner."+name+" writes a run file: use writeRunFile")
				}
				return true
			}
			creating := false
			switch name {
			case "createRunFile":
				creating = true
			case "putRunFile", "mayWriteRunFile":
				if len(call.Args) > 0 {
					last, ok := call.Args[len(call.Args)-1].(*ast.Ident)
					creating = !ok || last.Name != "false"
				}
			}
			if _, ok := runFileCreators[where]; creating && !ok {
				if _, ok := runFileWriters[where]; !ok || name != "mayWriteRunFile" {
					out = append(out, at+": "+name+" may create a run file: only "+strings.Join(sortedKeys(runFileCreators), ", ")+" may")
				}
			}
			return true
		})
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Only the listed functions create a run file (as forbiddenCalls guards
// os.WriteFile), so a later page cannot bring the place-holder "run" back.
func TestRunFileCreators(t *testing.T) {
	fset := token.NewFileSet()
	matches, _ := filepath.Glob("*.go")
	seen := map[string]bool{}
	for _, p := range matches {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range runFileFindings(fset, f) {
			t.Error(x)
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok {
				seen[fn.Name.Name] = true
			}
		}
	}
	for _, m := range []map[string]string{runFileCreators, runFileWriters} {
		for name := range m {
			if !seen[name] {
				t.Errorf("%s is listed but no longer exists", name)
			}
		}
	}
}

// The guard catches a writer added outside the lists.
func TestRunFileCreatorsCatchesNewWriter(t *testing.T) {
	src := `package gui
func (s *Server) sneaky(p string) { s.createRunFile(p, rf) }
func (s *Server) sneaky2(p string, c bool) { s.putRunFile(p, rf, c) }
func (s *Server) sneaky3(p string) { runner.SaveRunFile(p, rf) }
func (s *Server) fine(p string) { s.writeRunFile(p, rf); s.mayWriteRunFile(p, false) }
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "mutation.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := runFileFindings(fset, f)
	if len(got) != 3 || !strings.Contains(got[0], "sneaky") || !strings.Contains(got[1], "sneaky2") || !strings.Contains(got[2], "sneaky3") {
		t.Errorf("findings: %q", got)
	}
}
