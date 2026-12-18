package gui

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// scopeOf asks GET /api/projection/scope with the query q.
func scopeOf(t *testing.T, s *Server, q url.Values) scopeResp {
	t.Helper()
	rec := httptest.NewRecorder()
	handle(s.getProjectionScope)(rec, httptest.NewRequest("GET", "/api/projection/scope?"+q.Encode(), nil))
	var r scopeResp
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil || rec.Code != 200 {
		t.Fatalf("%d %v: %s", rec.Code, err, rec.Body)
	}
	return r
}

// menuOf is the menu's entries as "value label · small", indented with
// "  ", the rules as "—".
func menuOf(r scopeResp) []string {
	var out []string
	for _, it := range r.Items {
		if it.Rule {
			out = append(out, "—")
			continue
		}
		pad := ""
		if it.Indent {
			pad = "  "
		}
		out = append(out, pad+it.Value+" "+it.Label+" · "+it.Small)
	}
	return out
}

// thinSliceBlocks is the VB01 thin slice (term, wl) with two blocks of
// one entity: Reinsurer A's life (term) and wl_block (wl).
func thinSliceBlocks(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	dir := filepath.Join(root, "testdata/reporting/thin_slice")
	if err := os.CopyFS(dir, os.DirFS("../../testdata/reporting/thin_slice")); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(p)
	for name, text := range map[string]string{
		"projection.yaml": string(raw) + "structure: {entities: entities.yaml, blocks: blocks.yaml}\n",
		"entities.yaml":   "entities:\n  - {name: bermuda, label: Reinsurer A}\n",
		"blocks.yaml":     "blocks:\n  - {name: life, entity: bermuda, fungibility: pooled, lines: [term]}\n  - {name: wl_block, entity: bermuda, fungibility: pooled, lines: [wl]}\n",
		"run.yaml":        "projection: projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}, dir
}

// The Runs menu on the two-block thin slice: the entity and both blocks
// with their counts, and each pick resolved as a run selects it (ST1b's
// resolver: the block's lines, the entity's every line).
func TestProjectionScopeThinSlice(t *testing.T) {
	s, _ := thinSliceBlocks(t)
	r := scopeOf(t, s, url.Values{"saved": {"1"}})
	want := []string{"all Everything in the model · 2 products", "—", "entity:bermuda Reinsurer A · 2 products",
		"  block:life life · 1 product", "  block:wl_block wl_block · 1 product", "—", "custom Custom… · Tick them yourself"}
	if got := menuOf(r); !slices.Equal(got, want) {
		t.Errorf("menu\n got %q\nwant %q", got, want)
	}
	if r.Pick != scopeAll || r.Closed != "Everything in the model" || r.Readback != "Runs every product in the model: 2 products." || r.Saved == nil {
		t.Errorf("saved: %+v", r)
	}
	for _, c := range []struct {
		q                       url.Values
		pick, closed, lines, rb string
	}{
		{url.Values{"blocks": {"wl_block"}}, "block:wl_block", "Reinsurer A › wl_block", "wl",
			"Runs everything in wl_block: 1 product and no portfolios. A product added to wl_block later is included without changing this projection."},
		{url.Values{"entities": {"bermuda"}}, "entity:bermuda", "Reinsurer A", "term,wl",
			"Runs everything in Reinsurer A: 2 products and no portfolios. A product added to Reinsurer A later is included without changing this projection."},
		{url.Values{"lines": {"wl"}}, scopeCustom, "Custom (1 product)", "wl",
			"Runs 1 product. A product added to the model later is not included until it is ticked here."},
		{url.Values{}, scopeAll, "Everything in the model", "term,wl", "Runs every product in the model: 2 products."},
	} {
		got := scopeOf(t, s, c.q)
		if got.Pick != c.pick || got.Closed != c.closed || strings.Join(got.Lines, ",") != c.lines || got.Readback != c.rb || got.Note != "" {
			t.Errorf("%v: %+v", c.q, got)
		}
	}
}

// A two-entity model: each entity with its blocks indented under it (its
// General block "General"), and a hand-written file the menu cannot
// express reads Custom, with its products and the quiet line.
func TestProjectionScopeTwoEntities(t *testing.T) {
	s, dir := entitiesModel(t)
	r := scopeOf(t, s, url.Values{"saved": {"1"}})
	want := []string{"all Everything in the model · 3 products", "—", "entity:A A · 2 products", "  block:a1 a1 · 1 product", "  block:A_general General · 1 product",
		"entity:B Bee · 1 product", "  block:b1 b1 · 1 product", "—", "custom Custom… · Tick them yourself"}
	if got := menuOf(r); !slices.Equal(got, want) {
		t.Errorf("menu\n got %q\nwant %q", got, want)
	}
	if b := scopeOf(t, s, url.Values{"blocks": {"A_general"}}); b.Closed != "A › General" || strings.Join(b.Lines, ",") != "spia" {
		t.Errorf("General: %+v", b)
	}
	// p5: blocks a1 and b1.
	p5 := scopeOf(t, s, url.Values{"saved": {"1"}, "run": {filepath.Join(dir, "projections/p5.yaml")}})
	if p5.Pick != scopeFile || p5.Closed != "Custom" || strings.Join(p5.Lines, ",") != "fda,term" ||
		p5.Note != "This projection's file selects a1 and b1. Picking anything here replaces that." {
		t.Errorf("p5: %+v", p5)
	}
	// p2: an entity with products named beside it.
	p2 := scopeOf(t, s, url.Values{"saved": {"1"}, "run": {filepath.Join(dir, "projections/p2.yaml")}})
	if p2.Pick != scopeFile || strings.Join(p2.Lines, ",") != "fda,spia,term" || !strings.Contains(p2.Note, "selects A, fda and spia.") {
		t.Errorf("p2: %+v", p2)
	}
}

// A model of one entity and no structure files offers two items:
// Everything in the model and Custom….
func TestProjectionScopeNoStructure(t *testing.T) {
	s, _ := projectionsModel(t)
	r := scopeOf(t, s, url.Values{"saved": {"1"}})
	want := []string{"all Everything in the model · 3 products", "—", "custom Custom… · Tick them yourself"}
	if got := menuOf(r); !slices.Equal(got, want) {
		t.Errorf("menu %q", got)
	}
	if r.Pick != scopeAll {
		t.Errorf("pick %q", r.Pick)
	}
}

// Home's products column: a projection on an entity or a block shows its
// name with the products it resolves to; one by product lists them.
func TestHomeScopeColumn(t *testing.T) {
	s, dir := entitiesModel(t)
	for name, text := range map[string]string{
		"projections/byentity.yaml": "projection: ../projection.yaml\nentities: [A]\nout: ../../output/byentity\n",
		"projections/byblock.yaml":  "projection: ../projection.yaml\nblocks: [b1]\nout: ../../output/byblock\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]homeProjection{}
	for _, p := range s.home().Projections {
		got[p.Name] = p
	}
	lineNames := func(p homeProjection) string {
		var out []string
		for _, x := range p.Products {
			out = append(out, x.Line)
		}
		return strings.Join(out, ",")
	}
	if p := got["byentity"]; p.Scope == nil || *p.Scope != (homeScope{"A", 2}) || lineNames(p) != "spia,term" || p.EveryLine {
		t.Errorf("byentity: %+v %s", p.Scope, lineNames(p))
	}
	if p := got["byblock"]; p.Scope == nil || *p.Scope != (homeScope{"b1", 1}) || lineNames(p) != "fda" {
		t.Errorf("byblock: %+v %s", p.Scope, lineNames(p))
	}
	// Two blocks: the products, no name (as Custom).
	if p := got["p5"]; p.Scope != nil || lineNames(p) != "fda,term" {
		t.Errorf("p5: %+v %s", p.Scope, lineNames(p))
	}
	if p := got["run"]; p.Scope != nil || !p.EveryLine {
		t.Errorf("run: %+v", p)
	}
}

// A new projection starts on Everything when every product is ticked,
// whatever the current one selects (entities, blocks, portfolios); with
// products ticked it runs them, by product.
func TestNewProjectionStartsOnEverything(t *testing.T) {
	s, dir := entitiesModel(t)
	run := filepath.Join(dir, "run.yaml")
	if err := os.WriteFile(run, []byte("projection: projection.yaml\nout: ../output\nblocks: [a1]\nportfolios: [p]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, lines := range map[string][]string{"fresh": nil, "some": {"term"}} {
		if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "create", Name: name, Lines: lines}); code != 200 {
			t.Fatalf("%s: %d %s", name, code, body)
		}
		r := scopeOf(t, s, url.Values{"saved": {"1"}, "run": {filepath.Join(dir, "projections", name+".yaml")}})
		want := map[string]string{"fresh": scopeAll, "some": scopeCustom}[name]
		if r.Pick != want || len(r.Saved.Entities)+len(r.Saved.Blocks) != 0 || name == "fresh" && len(r.Saved.Portfolios) != 0 {
			t.Errorf("%s: pick %q, saved %+v", name, r.Pick, r.Saved)
		}
	}
}

// On the ST4 group model, a block whose portfolio is split by a holdings
// column adds ST1b's sentence, the portfolio's name as written.
func TestProjectionScopeSplitSentence(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	s := &Server{prefs: prefs{RunFile: "../../testdata/structure/group/run.yaml"}}
	got := scopeOf(t, s, url.Values{"entities": {"us_sub"}})
	want := "Runs everything in US Sub: 2 products and 1 portfolio. A product added to US Sub later is included without changing this projection. us_bonds is split by its segment column; this run holds the whole portfolio."
	if got.Readback != want {
		t.Errorf("read-back\n got %q\nwant %q", got.Readback, want)
	}
}

// The schema's traditional_life list is the feature table's traditional
// life products (projection.ProductStatLife), the ones the projection
// page's Nonforfeiture basis row is drawn for.
func TestTraditionalLifeProducts(t *testing.T) {
	got := traditionalLifeProducts()
	want := []string{projection.ProductTerm, projection.ProductWholeLife, projection.ProductPreneed, projection.ProductEndowment}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("traditional life products %v, want %v", got, want)
	}
}
