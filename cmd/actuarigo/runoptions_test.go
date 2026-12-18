package main

import (
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// The options of a run are kept in four places: the command line's flags
// (main.go), the run file's keys (runner.RunFile), RunFile.Options
// (internal/runner/runfile.go), which turns the run file into options, and
// the merge of the two in main.go (pick, and the !set[...] blocks), where a
// flag given on the command line wins. A flag with no run file key, a run
// file key Options does not read, or an option the merge leaves out is set
// one way and ignored the other. The test reads the two files' source and
// ties each to the others.

// flagOnly are the flags that are not a run's options, each with its reason.
var flagOnly = map[string]string{
	"run":         "names the run file itself",
	"version":     "prints the build's stamp and exits; no run",
	"roll-months": "hidden, for tests and maintainers: writes a rolled snapshot and nothing else",
	// A known gap: -batch has no run file
	// key, so a run file cannot set the batch size.
	"batch": "known gap: no run file key",
}

// mergedWith are run file keys with no flag of their own, merged in the
// block of the flag named, each with its reason.
var mergedWith = map[string]string{
	"sensitivities_run": "sensitivities", // which sensitivities of the file to run; goes with -sensitivities
}

type mergePair struct{ dst, src string }

func exprText(t *testing.T, fset *token.FileSet, e ast.Expr) string {
	t.Helper()
	var b strings.Builder
	if err := printer.Fprint(&b, fset, e); err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(b.String(), "&")
}

func stringLit(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

// runOptionsSource reads main.go: each flag's name and the variable it sets
// ("" for one that returns a pointer), and each merge's name and the
// assignments it makes (destination, source).
func runOptionsSource(t *testing.T) (flags map[string]string, merges map[string][]mergePair) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	flags, merges = map[string]string{}, map[string][]mergePair{}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok {
				if x, ok := sel.X.(*ast.Ident); ok && x.Name == "flag" && len(n.Args) >= 2 {
					if strings.HasSuffix(sel.Sel.Name, "Var") {
						if name, ok := stringLit(n.Args[1]); ok {
							flags[name] = exprText(t, fset, n.Args[0])
						}
					} else if name, ok := stringLit(n.Args[0]); ok {
						flags[name] = ""
					}
				}
			}
			if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "pick" && len(n.Args) == 3 {
				if name, ok := stringLit(n.Args[0]); ok {
					merges[name] = append(merges[name], mergePair{exprText(t, fset, n.Args[1]), exprText(t, fset, n.Args[2])})
				}
			}
		case *ast.IfStmt:
			not, ok := n.Cond.(*ast.UnaryExpr)
			if !ok || not.Op != token.NOT {
				return true
			}
			ix, ok := not.X.(*ast.IndexExpr)
			if !ok {
				return true
			}
			if id, ok := ix.X.(*ast.Ident); !ok || id.Name != "set" {
				return true
			}
			name, ok := stringLit(ix.Index)
			if !ok {
				return true
			}
			for _, st := range n.Body.List {
				if as, ok := st.(*ast.AssignStmt); ok && len(as.Lhs) == 1 && len(as.Rhs) == 1 {
					merges[name] = append(merges[name], mergePair{exprText(t, fset, as.Lhs[0]), exprText(t, fset, as.Rhs[0])})
				}
			}
		}
		return true
	})
	if len(flags) == 0 || len(merges) == 0 {
		t.Fatal("main.go: no flags or no merge found: the test no longer reads the source")
	}
	return flags, merges
}

// runFileOptions reads RunFile.Options (internal/runner/runfile.go): for
// each option it sets (Select's as Select.Entities and Select.Blocks), the
// RunFile fields its value reads.
func runFileOptions(t *testing.T) map[string][]string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "../../internal/runner/runfile.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "Options" || fn.Recv == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			prefix := ""
			switch id := lit.Type.(type) {
			case *ast.Ident:
				switch id.Name {
				case "Options":
				case "StructureSelection":
					prefix = "Select."
				default:
					return true
				}
			default:
				return true
			}
			for _, el := range lit.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key := prefix + kv.Key.(*ast.Ident).Name
				out[key] = []string{}
				ast.Inspect(kv.Value, func(n ast.Node) bool {
					if sel, ok := n.(*ast.SelectorExpr); ok {
						if x, ok := sel.X.(*ast.Ident); ok && x.Name == "r" {
							out[key] = append(out[key], sel.Sel.Name)
						}
					}
					return true
				})
			}
			return true
		})
	}
	delete(out, "Select") // set from sel, the StructureSelection above
	if len(out) == 0 {
		t.Fatal("internal/runner/runfile.go: no RunFile.Options found: the test no longer reads the source")
	}
	return out
}

func TestRunOptionsTied(t *testing.T) {
	flags, merges := runOptionsSource(t)
	options := runFileOptions(t)

	// The run file's keys, by field.
	keyOf := map[string]string{}
	var keys []string
	ty := reflect.TypeFor[runner.RunFile]()
	for i := 0; i < ty.NumField(); i++ {
		k := strings.Split(ty.Field(i).Tag.Get("yaml"), ",")[0]
		keyOf[ty.Field(i).Name] = k
		keys = append(keys, k)
	}
	flagOf := func(key string) string { return strings.ReplaceAll(key, "_", "-") }

	// Each run file field is read by RunFile.Options, but a removed key that
	// LoadRunFile reads only to refuse (a deprecated:"refused" tag).
	for field, key := range keyOf {
		if f, _ := ty.FieldByName(field); f.Tag.Get("deprecated") == "refused" {
			continue
		}
		read := false
		for _, fs := range options {
			read = read || slices.Contains(fs, field)
		}
		if !read {
			t.Errorf("run file key %s (RunFile.%s, internal/runner/runfile.go) is not read by RunFile.Options (internal/runner/runfile.go): a run file that sets it is ignored", key, field)
		}
	}

	// Each flag is a run file key and is merged, or is not a run's option.
	for name := range flags {
		if _, only := flagOnly[name]; only {
			if _, merged := merges[name]; merged {
				t.Errorf("flag -%s is listed as not a run's option (flagOnly, this test) but main.go merges it: take it off flagOnly", name)
			}
			continue
		}
		if !slices.Contains(keys, strings.ReplaceAll(name, "-", "_")) {
			t.Errorf("flag -%s (cmd/actuarigo/main.go) has no run file key (RunFile, internal/runner/runfile.go): a run file cannot set it", name)
		}
		if _, merged := merges[name]; !merged {
			t.Errorf("flag -%s (cmd/actuarigo/main.go) is not merged with the run file (pick or !set[%q] in main.go): with -run, the run file's value is ignored", name, name)
		}
	}
	for name := range flagOnly {
		if _, ok := flags[name]; !ok {
			t.Errorf("flagOnly (this test) names -%s, which cmd/actuarigo/main.go does not define", name)
		}
	}

	// Each merge copies the run file's option of its own name (or one
	// mergedWith puts under it) into the variable its flag sets.
	merged := map[string]bool{} // RunFile.Options' options the merge copies
	for name, pairs := range merges {
		target, isFlag := flags[name]
		if !isFlag {
			t.Errorf("main.go merges %q, which is not a flag of cmd/actuarigo/main.go", name)
			continue
		}
		setsFlag := false
		for _, p := range pairs {
			setsFlag = setsFlag || p.dst == target
			opt := ""
			switch {
			case strings.HasPrefix(p.src, "fromFile."):
				opt = strings.TrimPrefix(p.src, "fromFile.")
			case strings.HasPrefix(p.src, "sel."):
				opt = "Select." + strings.TrimPrefix(p.src, "sel.")
			default:
				t.Errorf("main.go: the merge of -%s reads %s, not the run file's options", name, p.src)
				continue
			}
			merged[opt] = true
			fields, ok := options[opt]
			if !ok {
				t.Errorf("main.go: the merge of -%s reads option %s, which RunFile.Options (internal/runner/runfile.go) does not set", name, opt)
				continue
			}
			for _, field := range fields {
				key := keyOf[field]
				if flagOf(key) != name && mergedWith[key] != name {
					t.Errorf("main.go: the merge of -%s copies run file key %s (RunFile.%s, internal/runner/runfile.go), which is not its own", name, key, field)
				}
			}
		}
		if !setsFlag {
			t.Errorf("main.go: the merge of -%s does not set %s, the variable the flag sets", name, target)
		}
	}

	// Each option RunFile.Options sets from the run file reaches the run.
	for opt, fields := range options {
		if len(fields) == 0 || merged[opt] {
			continue // RunFile: the run file's own path, set from -run
		}
		t.Errorf("option %s, set by RunFile.Options from run file key %s (internal/runner/runfile.go), is not merged in cmd/actuarigo/main.go: with -run, it is ignored", opt, keyOf[fields[0]])
	}
	for key, flag := range mergedWith {
		if !slices.Contains(keys, key) {
			t.Errorf("mergedWith (this test) names run file key %s, which RunFile does not have", key)
		}
		if _, ok := flags[flag]; !ok {
			t.Errorf("mergedWith (this test) puts %s under -%s, which cmd/actuarigo/main.go does not define", key, flag)
		}
	}
}
