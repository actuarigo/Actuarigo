package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// serve calls one of the server's handlers with a JSON body (nil for none)
// and decodes its answer into out.
func serve(t *testing.T, h http.HandlerFunc, method, url string, body, out any) {
	t.Helper()
	var r *http.Request
	if body == nil {
		r = httptest.NewRequest(method, url, nil)
	} else {
		raw, _ := json.Marshal(body)
		r = httptest.NewRequest(method, url, bytes.NewReader(raw))
	}
	rec := httptest.NewRecorder()
	h(rec, r)
	if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
		t.Fatalf("%s %s: %v: %s", method, url, err, rec.Body)
	}
}

func listOf(t *testing.T, s *Server) portfoliosResp {
	t.Helper()
	var out portfoliosResp
	serve(t, handle(s.getPortfolios), "GET", "/api/portfolios", nil, &out)
	return out
}

func changeP(t *testing.T, s *Server, req portfoliosReq) (bool, []string) {
	t.Helper()
	var out struct {
		OK     bool     `json:"ok"`
		Errors []string `json:"errors"`
	}
	serve(t, handle(s.postPortfolios), "POST", "/api/portfolios", req, &out)
	return out.OK, out.Errors
}

func changeS(t *testing.T, s *Server, req portfoliosReq) (bool, []string) {
	t.Helper()
	var out struct {
		OK     bool     `json:"ok"`
		Errors []string `json:"errors"`
	}
	serve(t, handle(s.postStrategies), "POST", "/api/strategies", req, &out)
	return out.OK, out.Errors
}

func removeP(t *testing.T, s *Server, req removeReq) removePlan {
	t.Helper()
	var out removePlan
	serve(t, handle(s.remove), "POST", "/api/remove", req, &out)
	return out
}

// setRun changes the current run file.
func setRun(t *testing.T, s *Server, change func(*runner.RunFile)) {
	t.Helper()
	rf, err := runner.LoadRunFile(s.prefs.RunFile)
	if err != nil {
		t.Fatal(err)
	}
	change(&rf)
	if err := runner.SaveRunFile(s.prefs.RunFile, rf); err != nil {
		t.Fatal(err)
	}
}

// The list's income is the run's financials' investment income: nier
// when the file says so, none when the run has no financials.
func TestPortfoliosIncome(t *testing.T) {
	s, dir := almModel(t)
	os.WriteFile(filepath.Join(dir, "fin.yaml"), []byte("format_version: 2\n\nnier: 0.04\ninitial_surplus: 500000\n"), 0o644)
	if got := listOf(t, s).Income; got != "nier" {
		t.Errorf("nier financials: income %q", got)
	}
	rf, _ := runner.LoadRunFile(s.prefs.RunFile)
	rf.Financials = "none"
	runner.SaveRunFile(s.prefs.RunFile, rf)
	if got := listOf(t, s).Income; got != "none" {
		t.Errorf("no financials: income %q", got)
	}
}

// The list: the starter portfolio with what it holds file by file, its
// totals, the projection selecting it; the strategy in words and the
// projection running it.
func TestPortfoliosList(t *testing.T) {
	s, _ := almModel(t)
	l := listOf(t, s)
	if len(l.Portfolios) != 1 || len(l.Strategies) != 1 || l.Income != "asset_portfolio" {
		t.Fatalf("list: %+v", l)
	}
	p := l.Portfolios[0]
	if p.Name != "starter" || !p.Complete || p.Bonds != 12 || p.External != 0 || p.Par <= 0 || p.Book <= 0 || len(p.Errors) != 0 || !slices.Equal(p.Tags, []string{"starter"}) {
		t.Errorf("portfolio: %+v", p)
	}
	if len(p.Files) != 1 || p.Files[0].Kind != "Bond holdings" || p.Files[0].Rows != 12 || p.Files[0].Accepted != 12 || p.Files[0].Rejected != 0 || p.Files[0].Par != p.Par {
		t.Errorf("files: %+v", p.Files)
	}
	if !slices.Equal(p.UsedBy, []string{"run"}) || len(p.Layouts) != 1 || !strings.HasSuffix(p.Layouts[0], "starter_bonds.yaml") {
		t.Errorf("used by %v, layouts %v", p.UsedBy, p.Layouts)
	}
	st := l.Strategies[0]
	if st.Name != "starter_fixed" || st.Kind != "invest_new_money" || st.Text != "Invest new money by weight in 2 bonds" || !slices.Equal(st.UsedBy, []string{"run"}) || len(st.Errors) != 0 {
		t.Errorf("strategy: %+v", st)
	}
	if !slices.Equal(l.Tags, []string{"starter"}) {
		t.Errorf("tags %v", l.Tags)
	}
}

// A new portfolio is listed at once, incomplete and in no projection; its
// files are added (bonds and external holdings, then their cash flows),
// each read through its format, the cross-file check saying what does not
// agree; Duplicate with extend gives a file extending its assumptions and
// no holdings. A reserved or taken name is refused.
func TestPortfolioCreateAndFiles(t *testing.T) {
	s, dir := almModel(t)
	if ok, errs := changeP(t, s, portfoliosReq{Action: "create", Name: "treaty_b", Tags: []string{"treaty_b", "reinsurer_a"}}); !ok {
		t.Fatalf("create: %v", errs)
	}
	for _, bad := range []string{"treaty_b", "corporate", "reinvestment", "a b"} {
		if ok, _ := changeP(t, s, portfoliosReq{Action: "create", Name: bad}); ok {
			t.Errorf("%q created", bad)
		}
	}
	l := listOf(t, s)
	p := l.Portfolios[1]
	if p.Name != "treaty_b" || p.Complete || p.Incomplete != "no holdings yet" || len(p.UsedBy) != 0 || p.Assumptions != filepath.Join(dir, "assets", "treaty_b_assumptions.yaml") {
		t.Fatalf("new portfolio: %+v", p)
	}
	if _, err := assets.LoadPortfolioAssumptions(p.Assumptions, nil); err != nil {
		t.Errorf("its assumptions do not load: %v", err)
	}
	td, _ := filepath.Abs("../../testdata/assets")
	hold, flows := filepath.Join(td, "asset_inforce_external.csv"), filepath.Join(td, "external_cashflows.csv")
	if ok, errs := changeP(t, s, portfoliosReq{Action: "add_file", Name: "treaty_b", File: hold, Layout: assets.BuiltinLegacyHoldings}); !ok {
		t.Fatalf("add holdings: %v", errs)
	}
	p = listOf(t, s).Portfolios[1]
	if !p.Complete || p.External == 0 || p.Bonds == 0 || p.Problems.NoFlows.Count == 0 {
		t.Errorf("holdings without their flows: %+v", p)
	}
	if ok, errs := changeP(t, s, portfoliosReq{Action: "add_file", Name: "treaty_b", File: flows, Layout: assets.BuiltinLegacyCashflows}); !ok {
		t.Fatalf("add flows: %v", errs)
	}
	if ok, _ := changeP(t, s, portfoliosReq{Action: "add_file", Name: "treaty_b", File: flows, Layout: assets.BuiltinLegacyCashflows}); ok {
		t.Error("the same file added twice")
	}
	p = listOf(t, s).Portfolios[1]
	if p.Problems.NoFlows.Count != 0 || p.Problems.NoHolding.Count != 0 || len(p.Files) != 2 || p.Files[1].Role != "cashflows" || p.Files[1].Assets == 0 {
		t.Errorf("with its flows: %+v", p)
	}
	if ok, errs := changeP(t, s, portfoliosReq{Action: "set_tags", Name: "treaty_b", Tags: []string{"treaty_c"}}); !ok || !slices.Equal(listOf(t, s).Portfolios[1].Tags, []string{"treaty_c"}) {
		t.Errorf("tags: %v", errs)
	}
	if ok, errs := changeP(t, s, portfoliosReq{Action: "duplicate", From: "starter", Name: "starter_2", How: "extend"}); !ok {
		t.Fatalf("duplicate: %v", errs)
	}
	d := listOf(t, s).Portfolios[2]
	if d.BasedOn != filepath.Join(dir, "assets", "portfolio_assumptions.yaml") || len(d.Files) != 0 || d.Complete {
		t.Errorf("duplicate: %+v", d)
	}
	if text := read(t, d.Assumptions); !strings.Contains(text, "extends: portfolio_assumptions.yaml") {
		t.Errorf("extending file:\n%s", text)
	}
}

// A portfolio's file is taken out of it and stays on disk; a portfolio is
// removed from the model and every projection listing it, refused while a
// projection lists it alone, its assumptions deleted only when asked and
// never its holdings; a strategy is refused while a projection runs it.
func TestRemovePortfolioAndStrategy(t *testing.T) {
	s, dir := almModel(t)
	holdings := filepath.Join(dir, "assets", "holdings.csv")
	before := read(t, holdings)
	// A second holdings file: the same bonds under other IDs.
	var b strings.Builder
	for i, l := range strings.Split(strings.TrimSpace(before), "\n") {
		if i > 0 {
			l = "B" + l
		}
		b.WriteString(l + "\n")
	}
	os.WriteFile(filepath.Join(dir, "assets", "holdings_b.csv"), []byte(b.String()), 0o644)
	if ok, errs := changeP(t, s, portfoliosReq{Action: "create", Name: "second", Start: "copy", From: "starter"}); !ok {
		t.Fatalf("create: %v", errs)
	}
	if ok, errs := changeP(t, s, portfoliosReq{Action: "add_file", Name: "second", File: filepath.Join(dir, "assets", "holdings_b.csv"), Layout: filepath.Join(dir, "formats", "assets", "starter_bonds.yaml")}); !ok {
		t.Fatalf("add: %v", errs)
	}
	setRun(t, s, func(rf *runner.RunFile) { rf.Portfolios = []string{"starter"} })
	if plan := removeP(t, s, removeReq{Kind: "portfolio", Name: "starter", Dry: true}); len(plan.Refused) != 1 || !strings.Contains(plan.Refused[0], "selects only starter") {
		t.Errorf("only portfolio: %+v", plan)
	}
	setRun(t, s, func(rf *runner.RunFile) { rf.Portfolios = []string{"starter", "second"} })
	plan := removeP(t, s, removeReq{Kind: "portfolio", Name: "starter", Dry: true})
	if len(plan.Refused) != 0 || !slices.Equal(plan.Projections, []string{"run"}) || len(plan.Deletable) != 1 || plan.Deletable[0] != filepath.Join(dir, "assets", "portfolio_assumptions.yaml") {
		t.Fatalf("plan: %+v", plan)
	}
	removeP(t, s, removeReq{Kind: "portfolio", Name: "starter", DeleteFiles: plan.Deletable})
	if rf, _ := runner.LoadRunFile(s.prefs.RunFile); !slices.Equal(rf.Portfolios, []string{"second"}) {
		t.Errorf("run portfolios %v", rf.Portfolios)
	}
	if l := listOf(t, s); len(l.Portfolios) != 1 || l.Portfolios[0].Name != "second" {
		t.Errorf("after: %+v", l.Portfolios)
	}
	if _, err := os.Stat(plan.Deletable[0]); err == nil {
		t.Error("the assumptions file was kept")
	}
	if read(t, holdings) != before {
		t.Error("the holdings file changed")
	}

	// The file out of its portfolio, kept on disk.
	other := filepath.Join(dir, "assets", "holdings_b.csv")
	removeP(t, s, removeReq{Kind: "asset_file", Name: "second", Path: other})
	if p := listOf(t, s).Portfolios[0]; len(p.Files) != 0 || p.Complete {
		t.Errorf("after the file: %+v", p)
	}

	// The strategy: refused while the run uses it, then removed.
	if plan := removeP(t, s, removeReq{Kind: "strategy", Name: "starter_fixed", Dry: true}); len(plan.Refused) == 0 {
		t.Errorf("strategy in use: %+v", plan)
	}
	setRun(t, s, func(rf *runner.RunFile) { rf.Strategy = "" })
	plan = removeP(t, s, removeReq{Kind: "strategy", Name: "starter_fixed", Dry: true})
	if len(plan.Refused) != 0 || len(plan.Deletable) != 1 {
		t.Fatalf("strategy plan: %+v", plan)
	}
	removeP(t, s, removeReq{Kind: "strategy", Name: "starter_fixed"})
	if l := listOf(t, s); len(l.Strategies) != 0 {
		t.Errorf("strategies %+v", l.Strategies)
	}
	if _, err := os.Stat(plan.Deletable[0]); err != nil {
		t.Error("the strategy file was deleted unasked")
	}
}

// A strategy is created by kind, duplicated as a file that extends it (its
// overrides mode: the base's values, nothing of its own), and its universe's
// weight column moved to the file's weights, the format no longer reading
// the column and the universe file unchanged.
func TestStrategiesAndWeights(t *testing.T) {
	s, dir := almModel(t)
	for _, k := range []string{"none", "invest_new_money", "target_mix"} {
		if ok, errs := changeS(t, s, portfoliosReq{Action: "create", Name: "s_" + k, Kind: k}); !ok {
			t.Fatalf("%s: %v", k, errs)
		}
	}
	if ok, _ := changeS(t, s, portfoliosReq{Action: "create", Name: "none", Kind: "none"}); ok {
		t.Error("a strategy named none")
	}
	l := listOf(t, s)
	if len(l.Strategies) != 4 || l.Strategies[1].Text != "Hold to maturity: buy nothing, keep cash in cash" || len(l.Strategies[1].Errors) != 0 {
		t.Errorf("strategies: %+v", l.Strategies)
	}
	if ok, errs := changeS(t, s, portfoliosReq{Action: "duplicate", From: "starter_fixed", Name: "variant", How: "extend"}); !ok {
		t.Fatalf("duplicate: %v", errs)
	}
	d, err := s.loadDoc(docStrategy, filepath.Join(dir, "strategies", "variant.yaml"), "")
	if err != nil || d.ExtendsPath == "" || len(d.Overrides) != 0 || d.Values["kind"] != "invest_new_money" || d.BaseValues["kind"] != "invest_new_money" || len(d.Errors) != 0 {
		t.Fatalf("variant: %+v %v", d, err)
	}

	// A universe with a weight column, through a format of its own.
	os.MkdirAll(filepath.Join(dir, "universe"), 0o755)
	uni := filepath.Join(dir, "universe", "core.csv")
	os.WriteFile(uni, []byte("name,term,freq,rating,w\nust_5y,5,2,AAA,0.3\ncorp_a_10y,10,2,A,0.7\n"), 0o644)
	lay := filepath.Join(dir, "formats", "assets", "core_universe.yaml")
	os.WriteFile(lay, []byte("name: Core universe\nrecord: purchase_universe\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  name: {column: name}\n  term_years: {column: term}\n  frequency: {column: freq}\n  rating: {column: rating}\n  weight: {column: w}\n"), 0o644)
	sf := filepath.Join(dir, "strategies", "core.yaml")
	os.WriteFile(sf, []byte("format_version: 3\n\nkind: invest_new_money\nuniverse:\n  file: ../universe/core.csv\n  layout: ../formats/assets/core_universe.yaml\nshortfall: sell_pro_rata\nspreads: {table: ../assets/spreads.csv}\ncash: {rate: {tenor: 3m}}\nbought_assets:\n  investment_expense: 0.001\n  defaults:\n    rate: 0.002\n"), 0o644)
	_, ss, _ := modelAssets(s.files(), filepath.Join(dir, "projection.yaml"))
	if err := s.writeStrategies(filepath.Join(dir, "projection.yaml"), append(ss, strategyForm{Name: "core", File: "strategies/core.yaml"})); err != nil {
		t.Fatal(err)
	}
	var u universeResp
	serve(t, handle(s.strategyUniverse), "GET", "/api/strategies/universe?path="+sf, nil, &u)
	if u.Error != "" || len(u.Rows) != 2 || u.Rows[0].Weight == nil || *u.Rows[0].Weight != 0.3 || u.Rows[1].Rating != "A" {
		t.Fatalf("universe: %+v", u)
	}
	csvBefore := read(t, uni)
	if ok, errs := changeS(t, s, portfoliosReq{Action: "move_weights", Name: "core"}); !ok {
		t.Fatalf("move: %v", errs)
	}
	if read(t, uni) != csvBefore {
		t.Error("the universe file changed")
	}
	if strings.Contains(read(t, lay), "weight:") {
		t.Errorf("the format still reads the weight column:\n%s", read(t, lay))
	}
	text := read(t, sf)
	if !strings.Contains(text, "ust_5y: 0.3") || !strings.Contains(text, "corp_a_10y: 0.7") {
		t.Errorf("weights not in the strategy:\n%s", text)
	}
	if err := s.checkStrategyInRun(sf); err != nil {
		t.Errorf("the strategy does not load after the move: %v", err)
	}
	// The built-in universe format cannot lose its column.
	os.WriteFile(sf, []byte(strings.Replace(text, "../formats/assets/core_universe.yaml", "builtin:purchase_universe", 1)), 0o644)
	if ok, _ := changeS(t, s, portfoliosReq{Action: "move_weights", Name: "core"}); ok {
		t.Error("moved from the built-in format")
	}
}

// A portfolio file extending another opens in overrides mode (the base's
// values, none of its own), and so does an asset class file (AC1); a save
// scaling the class's default rate writes that one key as {times: 1.5}
// under its extends, and loads.
func TestPortfolioOverridesSave(t *testing.T) {
	s, dir := almModel(t)
	if ok, errs := changeP(t, s, portfoliosReq{Action: "duplicate", From: "starter", Name: "up", How: "extend"}); !ok {
		t.Fatal(errs)
	}
	if d, err := s.loadDoc(docPortfolio, filepath.Join(dir, "assets", "up_assumptions.yaml"), ""); err != nil || len(d.Overrides) != 0 || d.Sources["defaults.method"] != "portfolio_assumptions.yaml" {
		t.Fatalf("opened the portfolio file: %+v %v", d, err)
	}
	path := filepath.Join(dir, "assets", "up_class.yaml")
	os.WriteFile(path, []byte("format_version: 3\nextends: bonds_assumptions.yaml\n"), 0o644)
	d, err := s.loadDoc(docAssetClass, path, "")
	if err != nil || len(d.Overrides) != 0 || d.BaseValues["investment_expense"] == nil || d.Sources["defaults.rate"] != "bonds_assumptions.yaml" {
		t.Fatalf("opened: %+v %v", d, err)
	}
	req := docReq{Kind: docAssetClass, Path: path, Values: d.Values, Extends: d.ExtendsPath, Overrides: []string{"defaults.rate"},
		Operators: map[string]fieldOp{"defaults.rate": {Op: "times", Operand: 1.5}}}
	if out := apiSaveDoc(t, s, req); out["ok"] != true {
		t.Fatalf("save: %v", out)
	}
	text := read(t, path)
	if !strings.Contains(text, "extends: bonds_assumptions.yaml") || !strings.Contains(text, "times: 1.5") || strings.Contains(text, "investment_expense") {
		t.Errorf("saved:\n%s", text)
	}
	a, err := assets.LoadClassAssumptions(path, nil)
	if err != nil || len(a.Operators) == 0 {
		t.Errorf("loads: %v %+v", err, a)
	}
	if d, _ := s.loadDoc(docAssetClass, path, ""); !slices.Equal(d.Overrides, []string{"defaults.rate"}) || d.Operators["defaults.rate"].Operand != 1.5 {
		t.Errorf("reopened: %+v", d)
	}
}

// Settings' writes are the changed lines only: the run file's portfolios
// and strategy, the financials' investment income.
func TestSettingsWritesArePatches(t *testing.T) {
	s, dir := almModel(t)
	run := s.prefs.RunFile
	before := strings.Split(read(t, run), "\n")
	d, _ := s.loadDoc(docRun, run, "")
	d.Values["portfolios"] = []any{"starter"}
	d.Values["strategy"] = nil
	if out := apiSaveDoc(t, s, docReq{Kind: docRun, Path: run, Values: d.Values}); out["ok"] != true || out["mode"] != "patched" {
		t.Fatalf("run: %v", out)
	}
	after := strings.Split(read(t, run), "\n")
	if diff := linesDiffering(before, after); len(diff) > 3 || !slices.ContainsFunc(diff, func(l string) bool { return strings.Contains(l, "portfolios:") }) {
		t.Errorf("run file diff: %q", diff)
	}
	fin := filepath.Join(dir, "fin.yaml")
	before = strings.Split(read(t, fin), "\n")
	f, _ := s.loadDoc(docFinancials, fin, "")
	f.Values["opening_assets.scale_to"] = "liabilities"
	if out := apiSaveDoc(t, s, docReq{Kind: docFinancials, Path: fin, Values: f.Values}); out["mode"] != "patched" || out["ok"] != true {
		t.Fatalf("financials: %v", out)
	}
	if diff := linesDiffering(before, strings.Split(read(t, fin), "\n")); len(diff) != 2 || !strings.Contains(diff[1], "scale_to: liabilities") {
		t.Errorf("financials diff: %q", diff)
	}
}

// linesDiffering lists the lines of a and b that the other does not have.
func linesDiffering(a, b []string) []string {
	var out []string
	for _, l := range a {
		if !slices.Contains(b, l) {
			out = append(out, "-"+l)
		}
	}
	for _, l := range b {
		if !slices.Contains(a, l) {
			out = append(out, "+"+l)
		}
	}
	return out
}

// Asset formats say who reads files through them, and one in use is not
// removed; the search finds portfolios, strategies and tags.
func TestAssetLayoutUsersAndSearch(t *testing.T) {
	s, dir := almModel(t)
	var out struct {
		Layouts []assetLayoutInfo `json:"layouts"`
	}
	serve(t, handle(s.assetLayouts), "GET", "/api/layouts/assets", nil, &out)
	if len(out.Layouts) != 1 || len(out.Layouts[0].UsedBy) != 1 || out.Layouts[0].UsedBy[0].Portfolio != "starter" || out.Layouts[0].UsedBy[0].File != "holdings.csv" {
		t.Fatalf("layouts: %+v", out.Layouts)
	}
	if plan := removeP(t, s, removeReq{Kind: "layout", Path: filepath.Join(dir, "formats", "assets", "starter_bonds.yaml"), Dry: true}); len(plan.Refused) != 1 {
		t.Errorf("layout in use: %+v", plan)
	}
	var kinds []string
	for _, e := range s.buildSearchIndex() {
		if e.Kind == "portfolio" && e.Route == "#/portfolio/starter" || e.Kind == "strategy" && e.Route == "#/strategy/starter_fixed" || e.Kind == "tag" && e.Title == "starter" {
			kinds = append(kinds, e.Kind)
		}
		if e.Kind == "field" && e.Item == "assets/portfolios" && e.Title == "Default rate" && e.Route != "#/portfolio/starter?s=field-defaults.rate" {
			t.Errorf("default rate at %s", e.Route)
		}
	}
	slices.Sort(kinds)
	if !slices.Equal(kinds, []string{"portfolio", "strategy", "tag"}) {
		t.Errorf("search entries %v", kinds)
	}
}
