package archtest

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// largeByValue are, by type, the parameters, receivers and results of a
// struct type over largeStruct bytes (amd64 sizes) passed by value in the
// non-test files of projection/ and assumptions/, as of SPEC_7. The counts
// can only go down: a struct that size is passed by pointer on hot paths
// (cold paths, such as the loaders and Validate, may keep theirs). When a
// change removes one, lower its count here (or delete the entry). At
// 9739325 there were 126 (CashFlows 8, PolicyBasis 22); SPEC_7 item 2 moved
// the per-month and per-policy ones to pointers.
var largeByValue = map[string]int{
	"assumptions.ContractTerms":       1,
	"assumptions.FIAStrategy":         1,
	"assumptions.PolicyBasis":         3,
	"assumptions.SecondaryGuarantee":  1,
	"projection.AccountFlows":         1,
	"projection.AccountValueBasis":    13,
	"projection.AccountValueContract": 4,
	"projection.AccountValueFlows":    1,
	"projection.AccountValueResult":   2,
	"projection.CashFlows":            2,
	"projection.CashValueContract":    4,
	"projection.CashValueResult":      4,
	"projection.CededFlows":           2,
	"projection.ModelPoint":           18,
	"projection.Result":               2,
	"projection.Settings":             1, // LoadSettings's result, a cold loader path
	"projection.Summary":              17,
}

// largeStruct is the size above which a struct counts.
const largeStruct = 256

func TestLargeStructsByValue(t *testing.T) {
	got := map[string]int{}
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "source", nil)
	sizes := types.SizesFor("gc", "amd64")
	for _, dir := range []string{"assumptions", "projection"} {
		files, err := filepath.Glob(filepath.Join("../..", dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		var parsed []*ast.File
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(fset, f, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			parsed = append(parsed, file)
		}
		info := &types.Info{Defs: map[*ast.Ident]types.Object{}}
		conf := types.Config{Importer: imp.(types.ImporterFrom), Sizes: sizes}
		if _, err := conf.Check(module+"/"+dir, fset, parsed, info); err != nil {
			t.Fatal(err)
		}
		for _, file := range parsed {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok {
					continue
				}
				sig := info.Defs[fn.Name].(*types.Func).Type().(*types.Signature)
				if sig.TypeParams().Len() > 0 || sig.RecvTypeParams().Len() > 0 {
					continue // generic: no sizes until instantiated
				}
				vars := []*types.Var{}
				if r := sig.Recv(); r != nil {
					vars = append(vars, r)
				}
				for i := 0; i < sig.Params().Len(); i++ {
					vars = append(vars, sig.Params().At(i))
				}
				for i := 0; i < sig.Results().Len(); i++ {
					vars = append(vars, sig.Results().At(i))
				}
				for _, v := range vars {
					named, ok := v.Type().(*types.Named)
					if !ok {
						continue
					}
					if _, ok := named.Underlying().(*types.Struct); !ok || sizes.Sizeof(named) <= largeStruct {
						continue
					}
					got[named.Obj().Pkg().Name()+"."+named.Obj().Name()]++
				}
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(got)) {
		if n, want := got[name], largeByValue[name]; n > want {
			t.Errorf("%s: passed by value at %d sites, %d allowed: pass it by pointer (it is over %d bytes)", name, n, want, largeStruct)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(largeByValue)) {
		if n, want := got[name], largeByValue[name]; n < want {
			t.Errorf("%s: passed by value at %d sites, %d recorded: lower the count in largeByValue", name, n, want)
		}
	}
	if testing.Verbose() {
		total := 0
		var lines []string
		for _, name := range slices.Sorted(maps.Keys(got)) {
			total += got[name]
			lines = append(lines, fmt.Sprintf("\t%q: %d,", name, got[name]))
		}
		t.Logf("%d by-value sites of structs over %d bytes:\n%s", total, largeStruct, strings.Join(lines, "\n"))
	}
}
