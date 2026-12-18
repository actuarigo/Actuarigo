package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// numericSyntax includes numbers nested in slices, maps and varied inputs.
// The guard examines declarations rather than a hand-maintained allowlist.
func numericSyntax(x ast.Expr, definitions map[string][]ast.Expr) bool {
	seen := map[string]bool{}
	var number func(ast.Expr) bool
	number = func(x ast.Expr) bool {
		switch x := x.(type) {
		case *ast.Ident:
			switch x.Name {
			case "float64", "float32", "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64":
				return true
			}
			if seen[x.Name] {
				return false
			}
			seen[x.Name] = true
			defer delete(seen, x.Name)
			for _, d := range definitions[x.Name] {
				if number(d) {
					return true
				}
			}
		case *ast.StarExpr:
			return number(x.X)
		case *ast.ArrayType:
			return number(x.Elt)
		case *ast.MapType:
			return number(x.Value)
		case *ast.IndexExpr:
			return number(x.Index)
		case *ast.IndexListExpr:
			for _, p := range x.Indices {
				if number(p) {
					return true
				}
			}
		case *ast.SelectorExpr:
			return number(x.Sel)
		case *ast.StructType:
			// A value that decodes itself, with a number form among its
			// forms (a number or a table: financials' earnedRateFile),
			// marks that form's field form:"number": an input of it is a
			// number input, and declares its blank.
			for _, f := range x.Fields.List {
				if f.Tag == nil {
					continue
				}
				raw, _ := strconv.Unquote(f.Tag.Value)
				if reflect.StructTag(raw).Get("form") == "number" && number(f.Type) {
					return true
				}
			}
		}
		return false
	}
	return number(x)
}

type blankDeclaration struct {
	File, Type, Key string
	Line            int
	yamlx.BlankDefault
}

func blankDeclarations(file *ast.File, fset *token.FileSet, path string, definitions map[string][]ast.Expr) []blankDeclaration {
	var out []blankDeclaration
	owner := "document"
	ast.Inspect(file, func(n ast.Node) bool {
		if t, ok := n.(*ast.TypeSpec); ok {
			owner = t.Name.Name
		}
		if s, ok := n.(*ast.StructType); ok {
			input := false
			for _, f := range s.Fields.List {
				if f.Tag != nil {
					raw, _ := strconv.Unquote(f.Tag.Value)
					key, _, _ := strings.Cut(reflect.StructTag(raw).Get("yaml"), ",")
					if key != "" && key != "-" {
						input = true
						break
					}
				}
			}
			if input {
				for _, f := range s.Fields.List {
					if f.Tag == nil && len(f.Names) > 0 && f.Names[0].IsExported() && numericSyntax(f.Type, definitions) {
						out = append(out, blankDeclaration{File: path, Type: owner, Key: f.Names[0].Name, Line: fset.Position(f.Pos()).Line})
					}
				}
			}
		}
		f, ok := n.(*ast.Field)
		if !ok || f.Tag == nil {
			return true
		}
		raw, err := strconv.Unquote(f.Tag.Value)
		if err != nil {
			return true
		}
		tag := reflect.StructTag(raw)
		if !numericSyntax(f.Type, definitions) && tag.Get("form") != "map" {
			return true
		}
		key, _, _ := strings.Cut(tag.Get("yaml"), ",")
		if key == "" || key == "-" {
			return true
		}
		out = append(out, blankDeclaration{File: path, Type: owner, Key: key, Line: fset.Position(f.Pos()).Line,
			BlankDefault: yamlx.BlankDefault{Value: tag.Get("blank"), Class: tag.Get("blankclass"), Help: tag.Get("blankhelp")}})
		return true
	})
	return out
}

func declaredInputs(t *testing.T) []blankDeclaration {
	t.Helper()
	var out []blankDeclaration
	definitions := map[string][]ast.Expr{}
	parsed := map[string]*ast.File{}
	fset := token.NewFileSet()
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && strings.HasPrefix(d.Name(), ".") && path != "../.." {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("../..", path)
		parsed[rel] = f
		ast.Inspect(f, func(n ast.Node) bool {
			if d, ok := n.(*ast.TypeSpec); ok {
				definitions[d.Name.Name] = append(definitions[d.Name.Name], d.Type)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	paths := make([]string, 0, len(parsed))
	for p := range parsed {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	for _, p := range paths {
		out = append(out, blankDeclarations(parsed[p], fset, p, definitions)...)
	}
	return out
}

func TestNumericInputsDeclareBlank(t *testing.T) {
	inputs := declaredInputs(t)
	if len(inputs) < 400 {
		t.Fatalf("found only %d numeric declarations", len(inputs))
	}
	for _, f := range inputs {
		if err := f.Check(); err != nil {
			t.Errorf("%s:%d %s.%s: %v", f.File, f.Line, f.Type, f.Key, err)
		}
	}
}

func numericCatalogs() []*layout.Catalog {
	return append(assets.Catalogs(), projection.InforceCatalog())
}

func TestCatalogNumericInputsDeclareBlank(t *testing.T) {
	for _, cat := range numericCatalogs() {
		for _, f := range cat.Fields {
			if f.Kind != layout.Number && f.Kind != layout.Integer && f.Kind != layout.List {
				continue
			}
			if err := f.Blank.Check(); err != nil {
				t.Errorf("%s.%s: %v", cat.RecordName(), f.Name, err)
			}
		}
	}
}

// Prove the guard rejects a deliberately undeclared field, including
// one added next to a correctly declared zero-valued field.
func TestNumericBlankGuardRejectsUndeclared(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "mutation.go", "package mutation\ntype input struct { Known *float64 `yaml:\"known\" blank:\"0\" blankclass:\"additive\"`; Added []float64 `yaml:\"added\"` }", 0)
	if err != nil {
		t.Fatal(err)
	}
	got := blankDeclarations(f, fset, "mutation.go", nil)
	if len(got) != 2 || got[0].Check() != nil || got[1].Check() == nil {
		t.Fatalf("guard accepted mutation: %+v", got)
	}
	for _, declaration := range []string{
		"type Amount float64; type input struct { Added *Amount `yaml:\"added\"` }",
		"type input struct { Added Pair[string,float64] `yaml:\"added\"` }",
		"type input struct { Name string `yaml:\"name\"`; Added float64 }",
	} {
		f, err := parser.ParseFile(fset, "mutation.go", "package mutation; "+declaration, 0)
		if err != nil {
			t.Fatal(err)
		}
		defs := map[string][]ast.Expr{}
		ast.Inspect(f, func(n ast.Node) bool {
			if d, ok := n.(*ast.TypeSpec); ok {
				defs[d.Name.Name] = append(defs[d.Name.Name], d.Type)
			}
			return true
		})
		got := blankDeclarations(f, fset, "mutation.go", defs)
		if len(got) != 1 || got[0].Check() == nil {
			t.Fatalf("guard accepted named or generic mutation: %+v", got)
		}
	}
}

func TestBD1SchemaInventory(t *testing.T) {
	var b strings.Builder
	b.WriteString("# BD1 numeric declaration inventory\n\nThis inventory follows the existing loader declarations. Shared declarations apply to every product or asset class that reads the named block. An editor starting example is separate from a blank default.\n\nMultiplicative inputs preserve their base at one. Additive inputs add zero. Rate inputs keep their existing declared value, guarantee and scenario order. Feature inputs remain off or retain their documented policy terms. Split inputs retain their current allocation rule.\n\nThe section and input columns identify the declaration without renaming any file key. A blank rule or source cell previously could use zero or fail even when an absent multiplicative input used one. The shared load step now uses the declaration. Explicit zero remains zero.\n\n| Product or asset class | Section | Input key | Current blank result | Class | Proposed default | Fixture results move |\n| --- | --- | --- | --- | --- | --- | --- |\n")
	classNames := map[string]string{yamlx.Multiplicative: "Multiplicative", yamlx.Additive: "Additive", yamlx.ExistingRate: "Rate that must exist", yamlx.FeatureOff: "Feature switch proxies", yamlx.WholeShare: "Shares that split a whole"}
	for _, f := range declaredInputs(t) {
		area, _, _ := strings.Cut(f.File, "/")
		switch area {
		case "assumptions":
			area = "Liability products sharing this block"
		case "assets":
			area = "Asset classes sharing this block"
		case "reinsurance":
			area = "Reinsured products"
		case "scenarios":
			area = "Liabilities and assets using these economics"
		case "reserves":
			area = "Liability valuation bases"
		case "financials":
			area = "Financial statements"
		case "projection":
			area = "Projection settings and product records"
		case "internal":
			area = "Run settings and mapped records"
		case "reporting":
			area = "Reporting bases and aggregation"
		}
		before := f.Value
		if f.Class == yamlx.Multiplicative {
			before += " when absent; blank rules could be zero"
		}
		clean := func(s string) string { return strings.ReplaceAll(s, "|", " or ") }
		fmt.Fprintf(&b, "| %s | %s in %s | %s | %s | %s | %s | N |\n", area, f.Type, f.File, f.Key, clean(before), classNames[f.Class], clean(f.Readback()))
	}
	for _, cat := range numericCatalogs() {
		for _, f := range cat.Fields {
			if f.Kind != layout.Number && f.Kind != layout.Integer && f.Kind != layout.List {
				continue
			}
			fmt.Fprintf(&b, "| %s | Record mapping | %s | %s | %s | %s | N |\n", cat.RecordName(), f.Name, f.Blank.Value, classNames[f.Blank.Class], f.Blank.Readback())
		}
	}
	b.WriteString("\nTable cells and decoder forms are discussed in BD1_sources. Fixture movement and verification are recorded in BD1_report.\n\nInputs that can be confused:\n\n- Premium scale: label Change to the scheduled premium, by policy year. Help Multiply the scheduled premium by this amount. Blank runs as one.\n- Premium persistency: label Share of scheduled premium paid, by policy year. Help Share of each scheduled premium actually paid. Blank runs as one, so all scheduled premiums are paid.\n- Index participation and credit multiplier: participation scales the index return before the strategy formula; the credit multiplier scales the resulting credit. Each uses one when its own value is blank.\n- Premium load and premium paid: a load is the share kept from a payment; the paid share is the share received. A blank load keeps nothing; a blank paid share receives the full scheduled payment.\n")
	path := "testdata/bd1_inventory.md"
	if os.Getenv("BD1_UPDATE") == "1" {
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != b.String() {
		t.Fatal("BD1 inventory differs from numeric declarations; run BD1_UPDATE=1 go test ./internal/archtest -run TestBD1SchemaInventory")
	}
}
