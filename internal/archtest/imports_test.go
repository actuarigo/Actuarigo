// Package archtest holds the architecture drift checks: which package may
// import which, the one third-party module, and the product-type
// comparisons outside the feature table. Test-only.
package archtest

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const module = "github.com/actuarigo/actuarigo"

// allowedImports are the module's packages and the module packages each
// may import (non-test files), as of the drift checks spec. The layers:
//
//	internal/yamlx ← scenarios ← assumptions ← assets, reinsurance ← projection
//	← reserves, financials ← internal/runner ← internal/upgrade, internal/gui, cmd/*
//	internal/yamlx ← internal/layout (record file layouts) ← scenarios, assets, projection, internal/gui
//
// A new edge, or a new package, fails until it is added here: say why in
// the PR. An edge that goes away is fine (remove it here).
var allowedImports = map[string][]string{
	"internal/yamlx": {},
	// Root finder and tail statistics: a leaf, standard library only.
	// Anything may import it (assets: bond calibration's bisection).
	"internal/numeric": {},
	// The model's tables (XL1b, P4): the shipped library, putting a table
	// into a model, adding CSVs and the tags a folder fills in, shared by
	// the GUI and the command line. XL2a: the Used-by walk (which table
	// files a model's documents name) moved here from internal/gui, so the
	// command line's export reads the same places: projection for a linked
	// line's inherited files, internal/runner for run files and
	// sensitivities, reporting for the run store's folder and the
	// valuations' setups. The export (XL2a): internal/tablebook and
	// internal/xlsx write the workbook; assumptions, assets and
	// reporting/compile say which prescribed tables a model's runs read
	// (the functions beside each read of tables.Prescribed).
	"internal/modeltables": {"assets", "assumptions", "internal/runner", "internal/tablebook", "internal/xlsx", "internal/yamlx", "projection", "reporting", "reporting/compile", "tables"},
	// Writes a copied model's paths with \ for the tests that run it as one
	// saved on Windows (ACT-386): a leaf, imported by tests only.
	"internal/backslash": {},
	// The build's stamp (CL2a): the one reader of the binary's build
	// information and the one maker of "actuarigo <version> (rev <commit>)";
	// standard library only. The runner, reporting/period, the GUI and the
	// commands import it.
	"internal/buildstamp": {},
	// The record files' layouts and reader: the in-force file's and the
	// asset files' (assets imports it, never projection).
	"internal/layout": {"internal/yamlx"},
	// Disposable typed input artifacts; no engine, runner or GUI dependency.
	"internal/parquetcache": {"internal/layout", "internal/yamlx"},
	// scenarios reads its files' file block, header and rows by the
	// layout package's rules (layout.OpenCSV).
	"scenarios": {"internal/layout", "internal/numeric", "internal/yamlx"},
	// tables: VM-20's prescribed grading table and mortality margins,
	// embedded (US1d), read by the mortality assumption's toward block.
	"assumptions": {"internal/yamlx", "scenarios", "tables"},
	// The prescribed tables the engine reads without a file a model
	// names, embedded beside the shipped tables (US1d): a leaf.
	"tables": {},
	// assets reads its holdings and cash flows through layouts, and its
	// assumptions' varies-by rules on holdings (assumptions.HoldingRules);
	// assumptions never imports assets.
	// tables: VM-20 Table K, embedded, read when a rules file leaves its
	// pbr_rating_table blank (US2a).
	"assets": {"assumptions", "internal/layout", "internal/numeric", "internal/yamlx", "scenarios", "tables"},
	// The scenario generators write the engine's scenario files; the
	// engine never imports them.
	"scenarios/generate": {"internal/yamlx", "scenarios"},
	"reinsurance":        {"assumptions", "internal/yamlx", "scenarios"},
	"projection":         {"assumptions", "internal/layout", "internal/yamlx", "reinsurance", "scenarios"},
	// reserves: internal/numeric's root finder solves Model 585's guaranteed
	// maturity premium and a shadow account's minimum premium (us_stat_ul.go).
	"reserves": {"assumptions", "internal/numeric", "internal/yamlx", "projection"},
	// assumptions: the fixed earned rate's table by projection year is read
	// through the shared table reader (PJ1c, assumptions.HoldingRules).
	"financials": {"assets", "assumptions", "internal/yamlx", "projection"},
	// internal/store: the LCF store files a line's result under its key's hash (lcfstore.go).
	// internal/layout: the rolled snapshot (rolled.go, VB01_3e) writes a line's rolled records through
	// the line's own in-force layout in reverse (layout.WriteRecords) and reads its raw rows by the
	// layout's delimiter and skip_rows; the layout package imports neither runner nor projection.
	"internal/runner": {"assets", "assumptions", "financials", "internal/buildstamp", "internal/layout", "internal/numeric", "internal/store", "internal/xlsx", "internal/yamlx", "projection", "reinsurance", "reserves", "scenarios"},
	// projection: payment_timing's deprecated values, rewritten in an
	// in-force layout (upgrade.layoutValues).
	"internal/upgrade": {"assumptions", "internal/yamlx", "projection"},
	// The statements workbook's writer: the standard library, and yamlx's
	// number parser to read its own output back (tests, the golden dump).
	"internal/xlsx": {"internal/yamlx"},
	// The table tab format (XL1a): a table file as a workbook tab and back,
	// on the workbook reader and writer; assumptions for its index columns.
	// No model, no run: XL2a's export and XL2b's import call it.
	"internal/tablebook": {"assumptions", "internal/xlsx", "internal/yamlx"},
	// The content-addressed blob store: opens files through yamlx.Open and
	// writes through yamlx.CreateAtomic.
	"internal/store": {"internal/yamlx"},
	// The run graph (VB01_3f): node keys are store hashes; its budget is
	// checked against yamlx's limits. The runner never imports it: the
	// reporting tree builds graphs whose nodes call the runner.
	"internal/rungraph": {"internal/store", "internal/yamlx"},
	// scenarios: Economics › Scenario sets reads each scenario layout's
	// count and tenors or indices (scenariosets.go). tables: the table
	// library (CL4a, library.go), every shipped table, copied into a model.
	// internal/xlsx: a close's results workbook (VX, valuation_workbook.go).
	"internal/gui": {"internal/buildstamp", "internal/modeltables", "internal/rungraph", "internal/xlsx", "reporting/compile", "reporting/period", "reporting/plan", "reporting/session", "assets", "assumptions", "financials", "internal/layout", "internal/runner", "internal/store", "internal/upgrade", "internal/yamlx", "projection", "regimes", "reinsurance", "reporting", "reserves", "scenarios", "scenarios/generate", "tables"},
	// internal/gui: a close's results workbook is built from the valuation
	// pages' own exhibits (VX, gui.Workbooks), as the GUI builds it.
	"cmd/actuarigo":     {"internal/gui", "reporting/session", "financials", "internal/buildstamp", "internal/layout", "internal/modeltables", "internal/runner", "internal/upgrade", "internal/yamlx", "projection", "reporting", "reporting/aoc", "reporting/period", "scenarios", "scenarios/generate"},
	"cmd/actuarigo-gui": {".", "internal/buildstamp", "internal/gui"}, // ".": the module root's embedded documentation, for Help
	// The standalone CSV migration tool shares the table metadata codec.
	"tools/convert_select_ultimate": {"internal/yamlx"},
	// The expense and commission list converter (EC1) writes through the
	// atomic writer.
	"tools/ecconvert": {"internal/yamlx"},
	// The module root only embeds the actuarial documentation (helpdocs.go);
	// cmd/actuarigo-gui hands it to the server, so internal/gui never
	// imports the root and its tests pass their own files.
	".": {},
	// The reporting tree consumes the engine; the engine never imports it
	// (the transitive ban in TestImportEdges). Later specs widen this, each
	// with its reason.
	// The built-in bases (EB1a): their files embedded, written into a run
	// store through yamlx; nothing of the engine.
	"regimes":   {"internal/yamlx"},
	"reporting": {"internal/yamlx", "regimes", "reporting/adequacy"},
	// Optional statutory election and CSV interchange, shared by setup,
	// period snapshots and compiler. Resolve pools on the held structure.
	"reporting/adequacy": {"internal/yamlx", "projection"},
	// The plan format (VB01_2g): loads plan.yaml through yamlx; nothing else.
	"reporting/plan": {"internal/yamlx"},
	// The plan compiler (VB01_5a): the compiler builds graphs of runner
	// calls (assets for the solve targets and the asset overlay; scenarios
	// for the market snapshot's curves, pv_at_curve; scenarios/generate for
	// a snapshot's deterministic shock sets, VB01_12f: the generators'
	// deterministic engine run on the snapshot's curve, consumed as the
	// GUI and the CLI consume it; tables for the shipped 2017 CSO the VM-20
	// chapter writes beside its net premium reserve basis, US4).
	"reporting/compile": {"internal/layout", "assets", "internal/rungraph", "internal/runner", "internal/store", "internal/yamlx", "projection", "regimes", "reporting", "reporting/adequacy", "reporting/plan", "scenarios", "scenarios/generate", "tables"},
	// The period (VB01_6a): inputs snapshotted into the store, the model
	// loaded through the runner, compiled and executed as a run graph, the
	// node outputs written and retained; projection for groups.csv (VB01_7a);
	// scenarios for the files a market snapshot names (VB01_12a, namedBy).
	// VB02_2c: assumptions supplies the canonical liability basis/overlay
	// loader for engine-owned stress readbacks, moved intact out of the GUI.
	"reporting/period": {"assumptions", "internal/buildstamp", "internal/rungraph", "internal/runner", "internal/store", "internal/yamlx", "projection", "regimes", "reporting", "reporting/adequacy", "reporting/compile", "reporting/plan", "scenarios"},
	// The analysis of change's ladder (VB01_8a): each rung a period's
	// inputs with roles replaced (the store's blobs; the rolled snapshot and
	// the new issues through the runner and the in-force reader), compiled
	// into the period's one graph; the rolled holdings mapped onto the
	// pool's files (assets) and the market snapshot rolled forward
	// (scenarios), VB01_12b.
	"reporting/session": {"reporting/aoc", "reporting/period"},
	// AoC reuses the treaty loader for declared asset associations; it performs no projection here.
	"reporting/aoc": {"internal/layout", "assets", "internal/rungraph", "internal/runner", "internal/store", "internal/yamlx", "projection", "reinsurance", "reporting", "reporting/compile", "reporting/period", "reporting/plan", "scenarios"},
	// Test-only packages: no non-test imports.
	"internal/archtest":   {},
	"internal/drift":      {},
	"internal/invariants": {}, // the invariant suite (SPEC_40i)
	"internal/docscheck":  {}, // the documentation checks (DC1): links, layout, worked examples
	"internal/stress":     {},
	"tools/audit":         {}, // starter workbook regression checks
}

// engine are the packages that must never reach the runner or the GUI,
// even through another package.
var engine = []string{"internal/yamlx", "internal/numeric", "internal/layout", "scenarios", "assumptions", "assets", "reinsurance", "projection", "reserves", "financials"}

// allowedModules are the modules non-test code may use: this one and the
// approved third-party modules (the project rules, "Dependencies").
// A new module needs approval first; add it here with the date
// and what it is for.
var allowedModules = []string{
	module,
	"github.com/goccy/go-yaml", // YAML

	// Parquet files for large inputs such as external asset cash flows
	// (approved 2026-11-04): the reader/writer and the modules it pulls in.
	"github.com/parquet-go/parquet-go",
	"github.com/klauspost/compress",
	"github.com/pierrec/lz4/v4",
	"github.com/andybalholm/brotli",
	"github.com/google/uuid",
	"golang.org/x/sys",

	// The desktop window (`-tags desktop`; approved 2026-11-19, DW D1):
	// Wails and the modules its window pulls in on the Mac and Windows
	// (TestDesktopModules).
	"github.com/wailsapp/wails/v3",
	"github.com/go-ole/go-ole",
	"golang.org/x/term",
	// D-Bus, pulled in by the desktop window library on Linux only; in no
	// shipped package (approved 2026-11-25).
	"github.com/godbus/dbus/v5",
}

type goPackage struct {
	ImportPath string
	Imports    []string
	Deps       []string
	Standard   bool
	Module     *struct{ Path string }
}

// listPackages runs go list over the module: every package with its
// non-test imports and dependencies, then every dependency.
func listPackages(t *testing.T) []goPackage {
	t.Helper()
	cmd := exec.Command("go", "list", "-e", "-deps", "-json", "./...")
	cmd.Dir = "../.."
	cmd.Stderr = os.Stderr // -e: a package that does not build (an import cycle) is still listed
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	var pkgs []goPackage
	dec := json.NewDecoder(strings.NewReader(string(out)))
	for {
		var p goPackage
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		pkgs = append(pkgs, p)
	}
	return pkgs
}

func local(path string) (string, bool) {
	if path == module {
		return ".", true
	}
	rel, ok := strings.CutPrefix(path, module+"/")
	return rel, ok
}

// reportingEdge reports, for the package name with the dependencies deps,
// each reporting package an engine package or internal/runner reaches: the
// reporting tree consumes the engine and the runner (a period calls the
// runner), never the reverse. Only internal/gui and cmd/* are its doors.
func reportingEdge(name string, deps []string) []string {
	if name != "internal/runner" && !slices.Contains(engine, name) {
		return nil
	}
	var out []string
	for _, d := range deps {
		if dep, ok := local(d); ok && (dep == "reporting" || strings.HasPrefix(dep, "reporting/")) {
			out = append(out, fmt.Sprintf("%s depends on %s: the engine and the runner never reach the reporting tree (it consumes them; the GUI and the CLI are its only doors)", name, dep))
		}
	}
	return out
}

// A package of the engine or the runner that reaches reporting, even through
// another package, is named with the edge; the GUI and the CLI may.
func TestReportingEdgeBan(t *testing.T) {
	r := module + "/reporting"
	fixture := []struct {
		name string
		deps []string
		bad  bool
	}{
		{"projection", []string{module + "/internal/yamlx", r}, true},
		{"assets", []string{module + "/reporting/plan"}, true},
		{"internal/runner", []string{r}, true},
		{"internal/yamlx", []string{r}, true},
		{"internal/gui", []string{r}, false},
		{"cmd/actuarigo", []string{r}, false},
		{"projection", []string{module + "/internal/yamlx"}, false},
	}
	for _, f := range fixture {
		got := reportingEdge(f.name, f.deps)
		if (len(got) > 0) != f.bad {
			t.Errorf("%s with deps %v: got %v, want bad=%v", f.name, f.deps, got, f.bad)
		}
		for _, m := range got {
			if !strings.Contains(m, f.name) || !strings.Contains(m, "reporting") {
				t.Errorf("message %q does not name the edge", m)
			}
		}
	}
}

func TestImportEdges(t *testing.T) {
	pkgs := listPackages(t)
	seen := map[string]bool{}
	for _, p := range pkgs {
		name, ok := local(p.ImportPath)
		if !ok {
			continue
		}
		seen[name] = true
		allowed, known := allowedImports[name]
		if !known {
			t.Errorf("package %s is not in allowedImports: add it with the module packages it imports", name)
			continue
		}
		for _, imp := range p.Imports {
			if dep, ok := local(imp); ok && !slices.Contains(allowed, dep) {
				t.Errorf("%s imports %s: not an allowed edge (allowedImports)", name, dep)
			}
		}
		if slices.Contains(engine, name) {
			for _, d := range p.Deps {
				if dep, ok := local(d); ok && (dep == "internal/runner" || dep == "internal/gui") {
					t.Errorf("%s depends on %s: the engine must not reach the runner or the GUI", name, dep)
				}
			}
		}
		for _, msg := range reportingEdge(name, p.Deps) {
			t.Error(msg)
		}
		if name == "projection" {
			for _, d := range p.Deps {
				if dep, _ := local(d); dep == "reserves" {
					t.Errorf("projection depends on reserves: reserve methods register with the engine (projection.ReserveBasis), not the reverse")
				}
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(allowedImports)) {
		if !seen[name] {
			t.Errorf("allowedImports lists %s, which go list does not report: remove it", name)
		}
	}
}

// TestDesktopModules is TestThirdPartyModules for the desktop window's
// build (-tags desktop), on the Mac, on Windows and on Linux, and for the
// packages' release build (-tags desktop,production, tools/package_beta.sh): the
// modules they pull in are listed in allowedModules too.
func TestDesktopModules(t *testing.T) {
	for _, tags := range []string{"desktop", "desktop,production"} {
		for _, target := range [][2]string{{"darwin", "arm64"}, {"darwin", "amd64"}, {"windows", "amd64"}, {"linux", "amd64"}, {"linux", "arm64"}} {
			cmd := exec.Command("go", "list", "-tags", tags, "-deps", "-f", "{{with .Module}}{{.Path}}{{end}}", "./cmd/actuarigo-gui")
			cmd.Dir = "../.."
			cmd.Env = append(os.Environ(), "GOOS="+target[0], "GOARCH="+target[1])
			cmd.Stderr = os.Stderr
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("go list -tags %s (%s/%s): %v", tags, target[0], target[1], err)
			}
			for _, m := range strings.Fields(string(out)) {
				if !slices.Contains(allowedModules, m) {
					t.Errorf("the desktop window's build (-tags %s, %s/%s) uses module %s, which is not in allowedModules: a new dependency needs approval (the project rules, Dependencies)", tags, target[0], target[1], m)
				}
			}
		}
	}
}

func TestThirdPartyModules(t *testing.T) {
	for _, p := range listPackages(t) {
		if p.Standard || p.Module == nil {
			continue
		}
		if !slices.Contains(allowedModules, p.Module.Path) {
			t.Errorf("non-test code uses module %s (package %s), which is not in allowedModules: a new dependency needs approval (the project rules, Dependencies)", p.Module.Path, p.ImportPath)
		}
	}
}

// productComparisons are the == and != comparisons with a product type
// (ProductX, projection.ProductX) in non-test files outside
// projection/products.go, by file and function, and how many each has. The
// count can only go down: behavior flags belong in the feature table
// (projection/products.go). When a refactor removes one, lower its count
// here (or delete the entry) so that the slot is not reused.
var productComparisons = map[string]int{
	"internal/runner/load.go:loadLineSettings": 1,
	"projection/group.go:groupBy":              2,
	"projection/inforce.go:accept":             1,
	"projection/stream.go:AddPolicy":           1,
}

func TestProductComparisons(t *testing.T) {
	got := map[string]int{}
	fset := token.NewFileSet()
	for _, dir := range []string{"projection", "reserves", "internal/runner"} {
		files, err := filepath.Glob(filepath.Join("../..", dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			rel := dir + "/" + filepath.Base(f)
			if strings.HasSuffix(f, "_test.go") || rel == "projection/products.go" {
				continue
			}
			file, err := parser.ParseFile(fset, f, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, decl := range file.Decls {
				site := rel + ":(package)"
				if fn, ok := decl.(*ast.FuncDecl); ok {
					site = rel + ":" + fn.Name.Name
				}
				ast.Inspect(decl, func(n ast.Node) bool {
					if b, ok := n.(*ast.BinaryExpr); ok && (b.Op == token.EQL || b.Op == token.NEQ) && (isProduct(b.X) || isProduct(b.Y)) {
						got[site]++
					}
					return true
				})
			}
		}
	}
	for _, site := range slices.Sorted(maps.Keys(got)) {
		if n, want := got[site], productComparisons[site]; n > want {
			t.Errorf("%s: %d product-type comparisons, %d allowed: put the behavior in the feature table (projection/products.go), not in a new == Product branch", site, n, want)
		}
	}
	for _, site := range slices.Sorted(maps.Keys(productComparisons)) {
		if n, want := got[site], productComparisons[site]; n < want {
			t.Errorf("%s: %d product-type comparisons, %d recorded: lower the count in productComparisons", site, n, want)
		}
	}
	total := 0
	for _, n := range got {
		total += n
	}
	t.Logf("%d product-type comparisons outside projection/products.go, at %d sites", total, len(got))
}

// isProduct reports whether an expression is a product type constant:
// ProductX or pkg.ProductX (not ProductTypes).
func isProduct(e ast.Expr) bool {
	var name string
	switch x := e.(type) {
	case *ast.Ident:
		name = x.Name
	case *ast.SelectorExpr:
		name = x.Sel.Name
	default:
		return false
	}
	rest, ok := strings.CutPrefix(name, "Product")
	return ok && rest != "" && rest != "Types" && rest[0] >= 'A' && rest[0] <= 'Z'
}
