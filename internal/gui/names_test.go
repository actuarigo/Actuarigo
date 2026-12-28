package gui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// Reserved and taken names compare in any case, as the engine does: a
// portfolio named Total, TREASURY or All and a strategy named None are
// refused, as are STARTER and STARTER_FIXED beside starter and
// starter_fixed. The list's reserved names are the engine's.
func TestNamesAnyCase(t *testing.T) {
	s, _ := almModel(t)
	for _, n := range []string{"Total", "TREASURY", "All", "Reinvestment", "STARTER"} {
		if ok, _ := changeP(t, s, portfoliosReq{Action: "create", Name: n}); ok {
			t.Errorf("portfolio %q created", n)
		}
		if ok, _ := changeP(t, s, portfoliosReq{Action: "duplicate", From: "starter", Name: n, How: "copy"}); ok {
			t.Errorf("portfolio %q duplicated", n)
		}
	}
	for _, n := range []string{"None", "NONE", "STARTER_FIXED"} {
		if ok, _ := changeS(t, s, portfoliosReq{Action: "create", Name: n, Kind: "none"}); ok {
			t.Errorf("strategy %q created", n)
		}
	}
	l := listOf(t, s)
	if !slices.Equal(l.Reserved.Portfolio, runner.ReservedPortfolioNames()) || !slices.Equal(l.Reserved.Strategy, []string{projection.StrategyNone}) {
		t.Errorf("reserved %+v", l.Reserved)
	}
	for _, n := range l.Reserved.Portfolio {
		for _, c := range []string{n, strings.ToUpper(n), strings.ToLower(n)} {
			if !runner.ReservedPortfolioName(c) || !reservedPortfolio(c) {
				t.Errorf("%q is not reserved", c)
			}
		}
	}
}

// New and Duplicate generator never write over a file: a save marked new
// is refused where a file is, which stays as it was; the list names the
// folder's files (the names in use).
func TestNewGeneratorNotOverFile(t *testing.T) {
	s, model := removeModel(t, nil)
	dir := filepath.Join(model, "scenarios")
	path := filepath.Join(dir, "gen.yaml")
	before := read(t, path)
	r := apiSaveDoc(t, s, docReq{Kind: docGenerator, Path: path, New: true, Values: map[string]any{"generator": "forward", "months": 12}})
	if r["saved"] != false || !strings.Contains(strings.Join(anyStrings(r["errors"]), " "), "already exists") {
		t.Errorf("saved over gen.yaml: %v", r)
	}
	if read(t, path) != before {
		t.Error("gen.yaml changed")
	}
	var out map[string]any
	serve(t, handle(s.listGenerators), "GET", "/api/generators?dir="+dir, nil, &out)
	used := anyStrings(out["used"])
	if !slices.Contains(used, "gen") || !slices.Contains(used, "gen_interest") {
		t.Errorf("used %v", used)
	}
}

func anyStrings(v any) []string {
	var out []string
	for _, x := range anySlice(v) {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func anySlice(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case []string:
		var out []any
		for _, s := range x {
			out = append(out, s)
		}
		return out
	}
	return nil
}

// changeProd posts a product change.
func changeProd(t *testing.T, s *Server, req productsReq) map[string]any {
	t.Helper()
	var out map[string]any
	serve(t, handle(s.postProducts), "POST", "/api/products", req, &out)
	return out
}

// Duplicate product and New product go through the server: the copy and
// its line are written; a target file that exists (no line uses it) is
// refused and left as it is, the projection unchanged; a name taken in
// another case is refused; nothing is written while a run is in progress.
func TestProductsActionGuards(t *testing.T) {
	s, model := removeModel(t, map[string]string{"liability_assumptions_e.yaml": "basis_name: unused\n"})
	proj := filepath.Join(model, "projection.yaml")
	if r := changeProd(t, s, productsReq{Action: "duplicate", From: "c", Name: "d", How: "copy"}); r["ok"] != true {
		t.Fatalf("duplicate: %v", r)
	}
	if got := read(t, filepath.Join(model, "liability_assumptions_d.yaml")); got != "basis_name: c\n" {
		t.Errorf("the copy: %q", got)
	}
	if !strings.Contains(read(t, proj), "liability_assumptions_d.yaml") {
		t.Errorf("the line was not added:\n%s", read(t, proj))
	}
	// b's treaties copied beside its file.
	if r := changeProd(t, s, productsReq{Action: "duplicate", From: "b", Name: "b2", How: "share", Treaties: true}); r["ok"] != true {
		t.Fatalf("duplicate b: %v", r)
	}
	if got := read(t, filepath.Join(model, "reinsurance_b2.yaml")); got != "treaties: []\n" {
		t.Errorf("the treaty copy: %q", got)
	}
	before := read(t, proj)
	for _, req := range []productsReq{
		{Action: "duplicate", From: "c", Name: "e", How: "copy"},
		{Action: "create", Name: "e", Product: "term", Start: "blank"},
		{Action: "duplicate", From: "c", Name: "C", How: "copy"},
		{Action: "create", Name: "A", Product: "term", Start: "blank"},
	} {
		if r := changeProd(t, s, req); r["ok"] != false {
			t.Errorf("%+v: %v", req, r)
		}
	}
	if got := read(t, filepath.Join(model, "liability_assumptions_e.yaml")); got != "basis_name: unused\n" {
		t.Errorf("the unused file was changed: %q", got)
	}
	if read(t, proj) != before {
		t.Error("a refused change changed the projection")
	}
	s.run.running = true
	r := changeProd(t, s, productsReq{Action: "create", Name: "f", Product: "term", Start: "blank"})
	if r["ok"] != false || !strings.Contains(strings.Join(anyStrings(r["errors"]), " "), "run is in progress") {
		t.Errorf("during a run: %v", r)
	}
	if _, err := os.Stat(filepath.Join(model, "liability_assumptions_f.yaml")); err == nil {
		t.Error("written during a run")
	}
	s.run.running = false
	if r := changeProd(t, s, productsReq{Action: "create", Name: "f", Product: "term", Start: "blank"}); r["ok"] != true {
		t.Fatalf("create: %v", r)
	}
	if _, err := os.Stat(filepath.Join(model, "liability_assumptions_f.yaml")); err != nil {
		t.Errorf("the blank file: %v", err)
	}
	if !strings.Contains(read(t, proj), "liability_assumptions_f.yaml") {
		t.Errorf("the new line was not added:\n%s", read(t, proj))
	}
}

// A copy of an asset class's, a portfolio's or a treaty's file in another
// folder keeps reading the tables its values name.
func TestRebaseCopyFromTable(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "own.yaml")
	os.WriteFile(src, []byte("investment_expense: {from_table: tables/x.csv}\n"), 0o644)
	for name, keys := range map[string][]string{"class": assets.ClassPathKeys, "portfolio": assets.PortfolioPathKeys, "strategy": assets.StrategyPathKeys, "treaty": reinsurance.PathKeys} {
		got, err := rebaseCopy(disk, src, filepath.Join(dir, "sens", "copy.yaml"), keys)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(got, "../tables/x.csv") {
			t.Errorf("%s: the copy one folder down:\n%s", name, got)
		}
	}
}

// rebaseCopy writes a copy one folder down with its relative table path
// and its extends pointing one folder up; a copy in the same folder keeps
// the text, comments and all.
func TestRebaseCopy(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "over.yaml")
	text := "# a comment\nformat_version: 2\nextends: base.yaml\nbasis_name: x\nmortality:\n  table: tables/x.csv\n"
	os.WriteFile(src, []byte(text), 0o644)
	got, err := rebaseCopy(disk, src, filepath.Join(dir, "sens", "over_2.yaml"), assumptions.PathKeys)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `table: "../tables/x.csv"`) || !strings.Contains(got, "extends: ../base.yaml") {
		t.Errorf("the copy one folder down:\n%s", got)
	}
	if got, _ := rebaseCopy(disk, src, filepath.Join(dir, "over_3.yaml"), assumptions.PathKeys); got != text {
		t.Errorf("the copy beside it:\n%s", got)
	}
	// No path to move: the text, with extends rewritten.
	plain := filepath.Join(dir, "plain.yaml")
	os.WriteFile(plain, []byte("# kept\nextends: base.yaml\nbasis_name: x\n"), 0o644)
	if got, _ := rebaseCopy(disk, plain, filepath.Join(dir, "sens", "plain.yaml"), assumptions.PathKeys); got != "# kept\nextends: ../base.yaml\nbasis_name: x\n" {
		t.Errorf("the plain copy:\n%s", got)
	}
}
