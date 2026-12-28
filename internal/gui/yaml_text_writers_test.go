package gui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

// Exercise the independent writer entry points, not just their scalar helper.
// The source inventory below keeps new scalar-emitting paths from silently
// escaping this corpus.
var yamlTextWriters = []struct {
	name  string
	sites []string
	read  func(*testing.T, string) any
}{
	{"app settings", []string{"internal/gui/assumptions.go yamlString"}, func(t *testing.T, s string) any {
		return readYAMLText(t, "value: "+yamlString(s)+"\n")["value"]
	}},
	{"app data layouts", []string{
		"internal/gui/layoutwizard.go flowText",
		"internal/gui/layoutwizard.go renderFileBlock",
		"internal/gui/layoutwizard.go renderLayout",
		"internal/gui/layoutwizard.go renderSpec",
		"internal/gui/layoutwizard.go patchLayout",
	}, func(t *testing.T, s string) any {
		// Check both new and replaced block names and column codes.
		st := &layoutState{Name: s, File: fileState{Type: "delimited", Delimiter: ","}, Fields: map[string]*specState{
			"id": {Column: &s, Values: map[string]string{s: s}, ValueList: []string{s}},
		}}
		check := func(raw []byte) {
			t.Helper()
			d := readYAMLText(t, string(raw))
			fields := d["fields"].(map[string]any)
			id := fields["id"].(map[string]any)
			if id["column"] != s || id["values"].(map[string]any)[s] != s || id["value"].([]any)[0] != s {
				t.Errorf("layout field reads as %#v, want %q", id, s)
			}
		}
		rendered := renderLayout(st, "", nil, time.Time{})
		if actual := readYAMLText(t, string(rendered))["name"]; actual != s {
			t.Errorf("layout name reads as %#v, want %q", actual, s)
		}
		check(rendered)
		old := []byte("name: old # layout name\nfile:\n  type: delimited\n  delimiter: '|'\nfields:\n  id: {column: OLD}\n")
		patch, err := patchLayout(old, "layout.yaml", st)
		if err != nil {
			t.Fatal(err)
		}
		check(patch)
		if name := readYAMLText(t, string(patch))["name"]; s != "" && name != s {
			t.Errorf("patched layout name reads as %#v, want %q", name, s)
		}
		return s
	}},
	{"app imported scenario descriptions", []string{"internal/gui/scenarioimport.go renderDescription"}, func(t *testing.T, s string) any {
		raw, err := renderDescription(&scenarioDescription{Name: s}, "scenarios.yaml")
		if err != nil {
			t.Fatal(err)
		}
		return readYAMLText(t, string(raw))["name"]
	}},
	{"command line upgrades", []string{"internal/yamlx/rewrite.go Flow"}, func(t *testing.T, s string) any {
		node := &yamlx.Node{Kind: yamlx.SeqNode, Items: []*yamlx.Node{textNode(s)}}
		return readYAMLText(t, "row: "+node.Flow()+"\n")["row"].([]any)[0]
	}},
	{"block rewrites", []string{"internal/yamlx/extends.go inline", "internal/yamlx/extends.go keyText"}, func(t *testing.T, s string) any {
		node := &yamlx.Node{Kind: yamlx.MapNode, Keys: []string{s}, KeyPos: []yamlx.Pos{{}}, Values: []*yamlx.Node{textNode(s)}}
		raw, _ := node.Canonical()
		return readYAMLText(t, string(raw))[s]
	}},
	{"dotted setting patches", []string{"internal/yamlx/patch.go Set"}, func(t *testing.T, s string) any {
		patch, err := yamlx.NewPatch([]byte("block:\n  old: old\n"))
		if err != nil {
			t.Fatal(err)
		}
		// A dot separates path segments in this API, not a character in
		// a leaf name. Still send the complete text through as its value.
		key := strings.ReplaceAll(s, ".", "-")
		if err := patch.Set("block."+key, func(string) string { return " " + yamlx.TextScalar(s) }, nil); err != nil {
			t.Fatal(err)
		}
		return readYAMLText(t, string(patch.Bytes()))["block"].(map[string]any)[key]
	}},
	{"one-line blocks written one key a line", []string{"internal/yamlx/patch.go expandFlow"}, func(t *testing.T, s string) any {
		// A block value under a block written on one line writes that
		// block one key a line: its key and value, the text, kept.
		patch, err := yamlx.NewPatch([]byte("block: {" + yamlx.QuoteTextScalar(s) + ": " + yamlx.QuoteTextScalar(s) + "}\n"))
		if err != nil {
			t.Fatal(err)
		}
		if err := patch.Set("block.added", func(ind string) string { return "\n" + ind + "- 1" }, nil); err != nil {
			t.Fatal(err)
		}
		return readYAMLText(t, string(patch.Bytes()))["block"].(map[string]any)[s]
	}},
	{"source-preserving rewrites", []string{
		"internal/yamlx/sequencepatch.go sourceInline",
		"internal/yamlx/sequencepatch.go sourceReconcile",
		"internal/yamlx/sequencepatch.go addedKey",
	}, func(t *testing.T, s string) any {
		// A plain value replaced, one in quotes replaced, one nested, and
		// a key added.
		q := yamlx.QuoteTextScalar(s)
		desired := []byte("row: {value: " + q + ", quoted: " + q + ", list: [{in: " + q + "}], codes: {old: x, " + q + ": x}}\n")
		raw, err := yamlx.PatchSourceValues([]byte("row: {value: old, quoted: \"old\", codes: {old: x}} # note\n"), desired)
		if err != nil {
			t.Fatal(err)
		}
		row := readYAMLText(t, string(raw))["row"].(map[string]any)
		if got := row["quoted"]; got != s {
			t.Errorf("the quoted value reads as %#v, want %q", got, s)
		}
		if got := row["list"].([]any)[0].(map[string]any)["in"]; got != s {
			t.Errorf("the nested value reads as %#v, want %q", got, s)
		}
		if got := row["codes"].(map[string]any)[s]; got != "x" {
			t.Errorf("the key %q is not in %#v", s, row["codes"])
		}
		return row["value"]
	}},
	{"saved runs", []string{"internal/runner/runfile.go RunFileText"}, func(t *testing.T, s string) any {
		raw, err := runner.RunFileText("run.yaml", runner.RunFile{Detail: s, Lines: []string{s}})
		if err != nil {
			t.Fatal(err)
		}
		read := readYAMLText(t, string(raw))
		if got := read["detail"]; got != s {
			t.Errorf("run detail reads as %#v, want %q", got, s)
		}
		return read["lines"].([]any)[0]
	}},
	{"generated scenario layouts", []string{
		"scenarios/generate/writer.go indexLayout",
		"scenarios/generate/writer.go interestLayout",
	}, scenarioTextRoundTrip},
}

func textNode(s string) *yamlx.Node {
	return &yamlx.Node{Kind: yamlx.ScalarNode, IsStr: true, Str: s}
}

func readYAMLText(t *testing.T, raw string) map[string]any {
	t.Helper()
	var read map[string]any
	if _, err := yamlx.Parse([]byte(raw), "written.yaml", &read); err != nil {
		t.Fatalf("cannot read %q: %v", raw, err)
	}
	return read
}

var scenarioIndexCharacters = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

func scenarioTextRoundTrip(t *testing.T, s string) any {
	t.Helper()
	config, err := generate.Load("../../testdata/generate/ny7_shape.config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	stem := s
	if runtime.GOOS == "windows" {
		stem = strings.Map(func(r rune) rune {
			if strings.ContainsRune(`<>:"/\|?*`, r) {
				return '_'
			}
			return r
		}, stem)
	}
	file := "paths " + stem + " end"
	config.Output.Interest = filepath.Join(dir, file+".yaml")
	config.Output.Index = filepath.Join(dir, "index "+file+".yaml")
	config.Months = 1
	index := s
	if !scenarioIndexCharacters.MatchString(s) {
		// This setting accepts only letters, digits, or underscores. The
		// corpus still goes through both layouts as part of a file name.
		index = "SP500"
	}
	config.Deterministic.EquityIndices = []string{index}
	summary, err := generate.Run(t.Context(), config, generate.Options{Scenarios: 1, Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{summary.Interest, summary.Index} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		written := readYAMLText(t, string(raw))
		want := strings.TrimSuffix(filepath.Base(path), ".yaml") + ".csv"
		if got := written["file"].(map[string]any)["path"]; got != want {
			t.Errorf("scenario CSV path = %#v, want %q", got, want)
		}
		if path == summary.Index {
			entry := written["indices"].([]any)[0].(map[string]any)
			if entry["index"] != index || entry["column"] != index {
				t.Errorf("scenario index reads as %#v, want both names %q", entry, index)
			}
		}
	}
	return s
}

func TestYAMLTextWritersRoundTrip(t *testing.T) {
	for _, w := range yamlTextWriters {
		for _, s := range []string{
			"Plan A", "1.0", "1e3", "010", "08", ".5", "nan", "inf", ".Inf", "true", "null", "~",
			`a"b`, "a'b", `it's a "note"`, "a: b", "a # b", "a#b", "a[b]", "a]", "a,b", "?", "...",
			" a", "a ", "", "café",
		} {
			t.Run(w.name+"/"+strconv.Quote(s), func(t *testing.T) {
				if got := w.read(t, s); got != s {
					t.Errorf("reads as %#v (%T), want text %q", got, got, s)
				}
			})
		}
	}
}

func TestYAMLTextWriterInventory(t *testing.T) {
	want := map[string]bool{}
	for _, w := range yamlTextWriters {
		for _, site := range w.sites {
			want[site] = true
		}
	}
	// These are existing direct encoders that do not write model settings or
	// belong to the separately maintained valuation and close writers.
	outside := map[string]bool{
		"internal/gui/describe_class.go holdingRulesOf":             true, // an in-memory decode
		"internal/gui/emptymodel.go emptyModelFile":                 true, // only the fixed build stamp
		"internal/gui/inforce.go mappingSource":                     true, // a UI label
		"internal/gui/makemodel.go copyModel":                       true, // only the fixed build stamp
		"internal/gui/reporting.go patchLeaves":                     true,
		"internal/gui/valuation_changed.go changedValue":            true,
		"internal/gui/valuation_place_closetable.go closeRulesText": true,
		"internal/gui/valuation_scenarios.go patchCurveItem":        true,
		"internal/gui/valuations_home.go flowScalar":                true,
	}
	found, exempted := map[string]bool{}, map[string]bool{}
	fmtQuotedYAML := regexp.MustCompile(`(?m)^\s*[a-zA-Z_][a-zA-Z0-9_.-]*:\s*%q(?:\s|$)`)
	fset := token.NewFileSet()
	for _, pattern := range []string{
		"internal/gui/*.go", "internal/yamlx/*.go", "internal/runner/runfile.go",
		"internal/upgrade/*.go", "cmd/actuarigo/*.go", "scenarios/generate/*.go",
	} {
		files, err := filepath.Glob(filepath.Join("../..", pattern))
		if err != nil || len(files) == 0 {
			t.Fatalf("find YAML writers for %q: %v", pattern, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			rel := filepath.ToSlash(strings.TrimPrefix(file, "../../"))
			parsed, err := parser.ParseFile(fset, file, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			imports := map[string]string{}
			for _, im := range parsed.Imports {
				p, _ := strconv.Unquote(im.Path.Value)
				name := filepath.Base(p)
				if p == "github.com/goccy/go-yaml" {
					name = "yaml"
				}
				if im.Name != nil {
					name = im.Name.Name
				}
				imports[name] = p
			}
			for _, decl := range parsed.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok {
					continue
				}
				site := rel + " " + fn.Name.Name
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					if call, ok := n.(*ast.CallExpr); ok {
						if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
							pkg, ok := sel.X.(*ast.Ident)
							if ok && imports[pkg.Name] == "fmt" && (sel.Sel.Name == "Fprintf" || sel.Sel.Name == "Sprintf") {
								i := 0
								if sel.Sel.Name == "Fprintf" {
									i = 1
								}
								if len(call.Args) > i {
									if literal, ok := call.Args[i].(*ast.BasicLit); ok && literal.Kind == token.STRING {
										format, _ := strconv.Unquote(literal.Value)
										if fmtQuotedYAML.MatchString(format) {
											t.Errorf("%s formats a YAML value with %%q; use yamlx.QuoteTextScalar", site)
										}
									}
								}
							}
						}
					}
					if id, ok := n.(*ast.Ident); ok && filepath.Dir(rel) == "internal/yamlx" {
						if rel != "internal/yamlx/textscalar.go" && scalarWriterAPI(id.Name) {
							found[site] = true
						}
					}
					sel, ok := n.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					pkg, ok := sel.X.(*ast.Ident)
					if !ok {
						return true
					}
					switch imports[pkg.Name] {
					case "github.com/actuarigo/actuarigo/internal/yamlx":
						if scalarWriterAPI(sel.Sel.Name) {
							found[site] = true
						}
					case "github.com/goccy/go-yaml", "strconv":
						if rel == "internal/yamlx/textscalar.go" || !strings.HasPrefix(sel.Sel.Name, "Marshal") &&
							sel.Sel.Name != "NewEncoder" && sel.Sel.Name != "Quote" && sel.Sel.Name != "AppendQuote" {
							return true
						}
						if outside[site] {
							exempted[site] = true
						} else {
							t.Errorf("%s independently encodes YAML text; use a shared yamlx text writer", site)
						}
					}
					return true
				})
			}
		}
	}
	for site := range found {
		if !want[site] {
			t.Errorf("%s writes YAML text without a round-trip corpus row", site)
		}
	}
	for site := range want {
		if !found[site] {
			t.Errorf("%s is registered but does not use a shared YAML text writer", site)
		}
	}
	for site := range outside {
		if !exempted[site] {
			t.Errorf("%s no longer independently encodes text; remove its exception", site)
		}
	}
}

func scalarWriterAPI(name string) bool {
	return name == "TextScalar" || name == "blockKeyText" || name == "QuoteTextScalar" || name == "MarshalText"
}
