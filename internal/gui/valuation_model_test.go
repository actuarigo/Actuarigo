package gui

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/scenarios"
)

// TestValuationPagesReadModelAsValuation: no valuation page or route reads
// the model any way but as a valuation (owner, 2026-12-13): its settings
// without the model's index scenarios, a model loaded as a valuation on
// the index the valuation names (valuation_model.go). Every file of the
// valuation pages and routes (valuation*.go, reporting*.go) is scanned, so
// a new page path that loads the model another way fails here.
func TestValuationPagesReadModelAsValuation(t *testing.T) {
	forbidden := map[string]bool{
		"projection.LoadSettings": true, "projection.InspectSettings": true,
		"runner.LoadModel": true, "runner.LoadRolledModel": true, "compile.PreviewModel": true,
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "valuation_model.go" || !(strings.HasPrefix(f, "valuation") || strings.HasPrefix(f, "reporting")) {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); ok && forbidden[x.Name+"."+sel.Sel.Name] {
				t.Errorf("%s: %s reads the model on a valuation's page: use valuation_model.go's", fset.Position(sel.Pos()), x.Name+"."+sel.Sel.Name)
			}
			// The page cache's reads of the model's settings and of a
			// line's basis on them (parsecache.go) read its index file.
			if inner, ok := sel.X.(*ast.SelectorExpr); ok && inner.Sel.Name == "parsed" && (sel.Sel.Name == "settings" || sel.Sel.Name == "runBasis") {
				t.Errorf("%s: parsed.%s reads the model's index on a valuation's page: use valuation_model.go's", fset.Position(sel.Pos()), sel.Sel.Name)
			}
			return true
		})
	}
}

// indexModelServer is a server on testdata/reporting/index_scenarios (its
// three valuations; the model's own file names model_index.yaml), the
// fixture copied and the rest of testdata linked, and the fixture's
// folder. The copy is made to reach every preview a valuation's page
// loads the model for: an indexed universal life record issued in 2021
// (valued under VM-20 beside the 2016 one under the legacy method, so US
// statutory draws its option pricing rows and its split of a block's
// starting assets), and the block valued by the scenario-based approach
// under Bermuda EBS on a segment of one portfolio (its asset rules checked
// on a save, its holdings before a run).
func indexModelServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	repo, _ := filepath.Abs("../..")
	for _, dir := range []string{"regimes", "tables"} {
		if err := os.Symlink(filepath.Join(repo, dir), filepath.Join(root, dir)); err != nil {
			t.Fatal(err)
		}
	}
	td := filepath.Join(root, "testdata")
	if err := os.MkdirAll(filepath.Join(td, "reporting"), 0o755); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Join(repo, "testdata"))
	for _, e := range entries {
		if e.Name() != "reporting" {
			if err := os.Symlink(filepath.Join(repo, "testdata", e.Name()), filepath.Join(td, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, d := range []string{"ebs", "ifrs17"} {
		if err := os.Symlink(filepath.Join(repo, "testdata", "reporting", d), filepath.Join(td, "reporting", d)); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(td, "reporting", "index_scenarios")
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(repo, "testdata", "reporting", "index_scenarios"))); err != nil {
		t.Fatal(err)
	}
	edit := func(name, old, new string) {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		next := strings.Replace(string(raw), old, new, 1)
		if next == string(raw) {
			t.Fatalf("%s: no %q", name, old)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(next), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	edit("iul.csv", "nonsmoker,legacy\n", "nonsmoker,legacy\nIUL_NEW,IUL1,F,45,2021-02-01,250000,10,annual,50,3000,,A,3000,,SP500_SPREAD|SP500_TRIGGER|NDX_CAP|FIXED,10000|10000|10000|10000,,,0.3|0.3|0.2|0.2,,,,,,,,nonsmoker,new\n")
	edit("blocks.yaml", "fungibility: pooled,", "fungibility: pooled, segment: seg, strategy: strat,")
	if err := os.WriteFile(filepath.Join(dir, "segments.yaml"), []byte("format_version: 1\nsegments:\n  - {name: seg, entity: co, portfolios: [port]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(repo, "testdata", "reporting", "ebs", "assets", "holdings.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "holdings.csv"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	edit("projection.yaml", "blocks: blocks.yaml}", "blocks: blocks.yaml, segments: segments.yaml}")
	edit("projection.yaml", "lines_of_business:", `asset_portfolios:
  - name: port
    assumptions: ../ebs/assets/assumptions.yaml
    classes:
      - {name: port, file: holdings.csv, layout: ../ebs/assets/layout.yaml, assumptions: ../ebs/assets/class_assumptions.yaml}
asset_strategies:
  - {name: strat, file: ../ebs/assets/strategy.yaml}
lines_of_business:`)
	edit("valuations/ebs.yaml", "bel_method: standard", "bel_method: sba\n  sba_curve: rf\n  sba_asset_rules: sba_asset_rules.yaml")
	raw, err = os.ReadFile(filepath.Join(repo, "testdata", "reporting", "ebs", "reporting", "sba_asset_rules.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.ReplaceAll(string(raw), "../assets/spreads.csv", "../../ebs/assets/spreads.csv"))
	if err := os.WriteFile(filepath.Join(dir, "valuations", "sba_asset_rules.yaml"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	run := filepath.Join(root, "run.yaml")
	if err := os.WriteFile(run, []byte("projection: testdata/reporting/index_scenarios/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s, err := New(run, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.OpenRunFile(run)
	return s, dir
}

// TestValuationPagesIgnoreModelIndex: every valuation's page (every
// section, its previews among them), a save of Bermuda EBS's asset rules
// (their check over the block's starting assets) and a run's stop (the
// holdings check) read the same with the model's own index file missing
// or not readable as with it whole, and none of them reads that file: a
// watcher on every index file read (scenarios.WatchIndexReads) fails the
// test on any read of it while a valuation's request is served, through
// whatever helper, the page cache emptied before each so a cached read
// is a read. The fixture reaches each preview a page loads the model for
// (indexModelServer): US statutory's option pricing rows (the risk-free
// rate's row and one per index, NDX and SP500) and its split of a block's
// starting assets (drawn while a block holds legacy and VM-20 records),
// EBS's asset rules check and its holdings check. The Index scenarios
// row's list of choices is the one difference allowed: it lists the index
// scenario sets under Economics, which the model's file is one of.
func TestValuationPagesIgnoreModelIndex(t *testing.T) {
	s, dir := indexModelServer(t)
	guard, guarded := modelIndexGuard(t, s, dir)
	holdings := filepath.Join(dir, "holdings.csv")
	kept, _ := os.ReadFile(holdings)
	read := func() map[string]string {
		t.Helper()
		out := map[string]string{}
		for _, name := range []string{"ifrs17", "ebs", "us_stat"} {
			guard("GET /api/valuation?name=" + name)
			page := reportingOK(t, s, "GET", "/api/valuation?name="+name, nil)
			if row := valuationRowOf(page, "close:index_scenarios"); row != nil {
				delete(row, "options")
			}
			raw, _ := json.Marshal(page)
			out[name] = string(raw)
		}
		// Two saves, each changing the rules, so each is checked over the
		// block's starting assets (rulesOverBlocks); the page after the
		// second is compared.
		guard("POST /api/valuation?name=ebs (asset rules)")
		reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"rules:replace.investment_expense": 0.0015}})
		saved := reportingOK(t, s, "POST", "/api/valuation?name=ebs", map[string]any{"values": map[string]any{"rules:replace.investment_expense": 0.002}})
		if row := valuationRowOf(saved, "close:index_scenarios"); row != nil {
			delete(row, "options")
		}
		raw, _ := json.Marshal(saved)
		out["ebs saved"] = string(raw)
		if err := os.Remove(holdings); err != nil {
			t.Fatal(err)
		}
		guard("POST /api/valuation/run?name=ebs")
		end := runValuationOf(t, s, "ebs")
		out["ebs run"] = end.Error
		guard("")
		if err := os.WriteFile(holdings, kept, 0o644); err != nil {
			t.Fatal(err)
		}
		guard("GET /api/home")
		raw, _ = json.Marshal(reportingOK(t, s, "GET", "/api/home", nil)["valuations"])
		guard("")
		out["home"] = string(raw)
		return out
	}
	read() // the first save writes the rules and the first run stops: both as they will stand
	whole := read()
	us := whole["us_stat"]
	for _, want := range []string{`"input":"close_option_pricing:risk_free"`, `"input":"close_option_pricing:indices.NDX"`, `"input":"close_option_pricing:indices.SP500"`, `"input":"block:us_stat.asset_split.driver"`} {
		if !strings.Contains(us, want) {
			t.Errorf("US statutory's page has no %s: the fixture no longer reaches its preview", want)
		}
	}
	if want := "The holdings file holdings.csv (portfolio port) cannot be found"; whole["ebs run"] != want {
		t.Errorf("the run's stop is %q, not %q: the fixture no longer reaches the holdings check", whole["ebs run"], want)
	}
	for _, broken := range []string{"not,an,index,file\n", ""} {
		path := filepath.Join(dir, "model_index.csv")
		if broken == "" {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(path, []byte(broken), 0o644); err != nil {
			t.Fatal(err)
		}
		got := read()
		for k := range whole {
			if !reflect.DeepEqual(got[k], whole[k]) {
				a, b := whole[k], got[k]
				i := 0
				for i < len(a) && i < len(b) && a[i] == b[i] {
					i++
				}
				t.Errorf("%s reads otherwise with the model's index file %s, from: whole %q, broken %q", k, map[bool]string{true: "missing", false: "not readable"}[broken == ""], a[max(i-200, 0):min(i+300, len(a))], b[max(i-200, 0):min(i+300, len(b))])
			}
		}
	}
	guarded()
}

// modelIndexGuard watches every index scenario file read
// (scenarios.WatchIndexReads) for reads of the model's own index file
// (dir's model_index.yaml) while a valuation's request is served: guard
// arms it for the request named what ("" disarms) and empties the page
// cache and the scenario sets' descriptions (setCache), so a cached read
// is a read; guarded fails the test once per
// request that read it, whatever helper or file the read went through.
// The one read allowed is the Index scenarios row's list of choices
// (indexChoices), which describes each index scenario set under
// Economics, the model's own file among them, as a set the valuation may
// choose: recognized by that function on the read's stack, so any other
// path to the file (through the same describer or not) is caught.
func modelIndexGuard(t *testing.T, s *Server, dir string) (guard func(what string), guarded func()) {
	t.Helper()
	model := filepath.Join(dir, "model_index.yaml")
	var mu sync.Mutex
	var reads []string
	armed := ""
	stop := scenarios.WatchIndexReads(func(path string) {
		mu.Lock()
		defer mu.Unlock()
		if armed != "" && filepath.Clean(path) == model && !strings.Contains(string(debug.Stack()), "internal/gui.(*Server).indexChoices(") {
			reads = append(reads, armed)
		}
	})
	t.Cleanup(stop)
	guard = func(what string) {
		mu.Lock()
		armed = what
		mu.Unlock()
		s.parsed = parseCache{}
		setCache.Lock()
		setCache.m = map[string]setCached{}
		setCache.Unlock()
	}
	guarded = func() {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		slices.Sort(reads)
		for _, r := range slices.Compact(reads) {
			t.Errorf("%s read the model's own index file (model_index.yaml)", r)
		}
		reads = nil
	}
	return guard, guarded
}

// valuationRoutes are the routes a valuation's pages call, as the server
// mounts them: every route under /api/valuation, /api/valuations and
// /api/reporting any file of the package mounts (the source's HandleFunc
// patterns, as TestEveryRouteInAPIJS reads them), each checked to be the
// pattern the server's own mux routes it to, so a new route is found with
// nothing added here.
func valuationRoutes(t *testing.T, s *Server) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`HandleFunc\("((?:GET|POST) (/api/[^"]+))"`).FindAllStringSubmatch(string(raw), -1) {
			path := m[2]
			if !strings.HasPrefix(path, "/api/valuation") && !strings.HasPrefix(path, "/api/reporting") {
				continue
			}
			method, _, _ := strings.Cut(m[1], " ")
			req := httptest.NewRequest(method, strings.ReplaceAll(path, "{date}", "2026-01-31"), nil)
			if _, pattern := s.mux.Handler(req); pattern != m[1] {
				t.Fatalf("%s is routed to %q", m[1], pattern)
			}
			out = append(out, m[1])
		}
	}
	if len(out) < 10 {
		t.Fatalf("only %d valuation routes found: %v", len(out), out)
	}
	return out
}

// TestValuationRoutesNeverReadModelIndex: no valuation route reads the
// model's own index file (owner, 2026-12-13), GET or POST, for any of the
// fixture's valuations (indexModelServer: their lines credit from an
// index; every preview reached). Each route of valuationRoutes is called
// on a fresh copy of the model, so a route that writes files writes the
// test's own, with the guard armed until any run or job it starts has
// ended (modelIndexGuard). A route's request is a plain one (the
// valuation's name; a POST's body empty) and, where one reaches further,
// each body of routeBodies; a route's {date} is the fixture's close,
// run first.
func TestValuationRoutesNeverReadModelIndex(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	routeBodies := map[string]func(name string) []map[string]any{
		"POST /api/valuation": func(string) []map[string]any { return []map[string]any{{"values": map[string]any{}}} },
		"POST /api/valuation/close": func(string) []map[string]any {
			return []map[string]any{{"date": "2026-03-31", "dry": true}, {"date": "2026-03-31"}}
		},
		"POST /api/valuation/scenario-file": func(string) []map[string]any { return []map[string]any{{"path": "../index_three.yaml"}} },
		"POST /api/valuations": func(name string) []map[string]any {
			return []map[string]any{
				{"action": "create", "name": "fresh", "basis": name, "entities": []string{"co"}, "date": "2026-01-31"},
				{"action": "rename", "name": name, "to": name + "_renamed"},
				{"action": "remove", "name": name},
			}
		},
		"POST /api/reporting/periods/{date}/sign":   func(string) []map[string]any { return []map[string]any{{"by": "tester"}} },
		"POST /api/reporting/periods/{date}/reopen": func(string) []map[string]any { return []map[string]any{{"reason": "test"}} },
	}
	probe, _ := indexModelServer(t)
	routes := valuationRoutes(t, probe)
	for _, route := range routes {
		method, path, _ := strings.Cut(route, " ")
		for _, name := range []string{"ifrs17", "ebs", "us_stat"} {
			var bodies []map[string]any
			if method == "POST" {
				bodies = []map[string]any{{}}
			} else {
				bodies = []map[string]any{nil}
			}
			if more := routeBodies[route]; more != nil {
				bodies = append(bodies, more(name)...)
			}
			for i, body := range bodies {
				s, dir := indexModelServer(t)
				guard, guarded := modelIndexGuard(t, s, dir)
				if strings.Contains(path, "{date}") {
					runValuationOf(t, s, name)
				}
				url := strings.ReplaceAll(path, "{date}", "2026-01-31") + "?name=" + name
				guard(fmt.Sprintf("%s?name=%s (request %d)", route, name, i))
				s.call(method, url, body)
				waitIdle(t, s)
				guard("")
				guarded()
			}
		}
	}
}

// waitIdle waits until no run or job the server started is running.
func waitIdle(t *testing.T, s *Server) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Minute)
	for {
		var st struct {
			Running bool `json:"running"`
		}
		if err := json.Unmarshal(s.call("GET", "/api/run/status", nil).Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		if !st.Running {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the run did not end")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestNoProjectionIndexWords: no valuation page reads the runner's words on
// a projection's index file: a close reads the valuation's own index
// scenarios, never the projection's, so no close says them.
func TestNoProjectionIndexWords(t *testing.T) {
	const said = "interest scenarios vm20_exclusion.yaml: 16 scenarios, and the projection's index file index.yaml has 1"
	for _, n := range usStatStatement.notes {
		if n.match.MatchString(said) {
			t.Errorf("US statutory's Results still read the projection's index file's words (%s)", n.match)
		}
	}
	for _, r := range usStatStatement.reasons {
		if r.match.MatchString(said) {
			t.Errorf("US statutory's Results still read the projection's index file's words (%s)", r.match)
		}
	}
}
