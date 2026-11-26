package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// retiredTails are the error-message tails the shared checks in
// internal/yamlx (check.go) replaced: a check written the old way fails here.
// Only string literals count; a comment may still use the words.
var retiredTails = map[string]string{
	"must be 0 or more": "yamlx.NonNegative (must not be negative)",
	"must exceed -1":    "yamlx.AboveMinusOne (must be greater than -1)",
	"must be in [0, 1]": "yamlx.Unit (is outside [0, 1])",
	"must be one of":    "yamlx.Choice (must be a, b or c)",
}

func TestNoRetiredMessageTails(t *testing.T) {
	fset := token.NewFileSet()
	root := "../.."
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == "testdata" || strings.HasPrefix(n, ".") && path != root {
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
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			for tail, use := range retiredTails {
				if strings.Contains(s, tail) {
					t.Errorf("%s: %q: use %s", fset.Position(lit.Pos()), tail, use)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
