package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// mappingServer is a model of three products (fda, spia, term), a
// new-sales line of fda (fda_ns) and two asset portfolios (pa, pb), with
// no reporting: key (ST2a: Mapping does not depend on one); files are the
// structure files and the structure: block, nil for none.
func mappingServer(t *testing.T, files map[string]string) (*Server, string) {
	t.Helper()
	s, dir := projectionsModel(t)
	p := filepath.Join(dir, "projection.yaml")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, []byte("  - {name: fda_ns, new_sales_of: fda, new_business: plan.yaml}\nasset_portfolios:\n  - {name: pa, assumptions: pf.yaml}\n  - {name: pb, assumptions: pf.yaml}\n")...)
	var keys []string
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		keys = append(keys, name+": "+name+".yaml")
	}
	if len(keys) > 0 {
		slices.Sort(keys)
		raw = append(raw, []byte("structure: {"+strings.Join(keys, ", ")+"}\n")...)
	}
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func postMapping(t *testing.T, s *Server, req map[string]any) structureResponse {
	t.Helper()
	body, _ := json.Marshal(req)
	v, err := s.postStructureMapping(httptest.NewRequest("POST", "/api/structure/mapping", bytes.NewReader(body)))
	if err != nil {
		t.Fatal(err)
	}
	return v.(structureResponse)
}

// rowsText is the rows as "item kind entity/block", a new-sales line's
// following marked ~, a read-only row's !.
func mappingText(rows []mappingRow) string {
	var out []string
	for _, r := range rows {
		x := r.Item + " " + r.Kind + " " + r.Entity + "/" + r.Block
		if r.Follows != "" {
			x += " ~"
		}
		if r.ReadOnly {
			x += " !"
		}
		out = append(out, x)
	}
	return strings.Join(out, "; ")
}

// saveMapping saves the documents a mapping answer changed, and checks the
// engine then reads the rows the answer said (one source of truth).
func saveMapping(t *testing.T, s *Server, v structureResponse) structureResponse {
	t.Helper()
	documents := map[string]map[string]any{}
	for _, k := range v.Changed {
		documents[k] = v.Documents[k]
	}
	if err := postStructureDocuments(s, documents); err != nil {
		t.Fatal(err)
	}
	after := readStructure(t, s)
	if got, want := mappingText(after.Rows), mappingText(v.Rows); got != want {
		t.Fatalf("the engine reads other rows than the mapping said\n got %s\nwant %s", got, want)
	}
	// The fixture's portfolios hold nothing (a warning of their own); no
	// finding is the structure's.
	for _, f := range after.Findings {
		if f.Level == "error" || strings.Contains(f.Text, "block") || strings.Contains(f.Text, "segment") || strings.Contains(f.Text, "entit") {
			t.Fatalf("a mapping save leaves a structure finding: %+v", f)
		}
	}
	return after
}

func mappingDoc(t *testing.T, dir, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return ""
	}
	return string(raw)
}

// A one-entity model with no structure files: every row is Company's
// General block; moving a product makes a block and writes blocks.yaml
// only; a new-sales line follows, then is set on its own, then follows
// again; Company is labelled so.
func TestMappingOneEntityProducts(t *testing.T) {
	s, dir := mappingServer(t, nil)
	v := readStructure(t, s)
	if got := mappingText(v.Rows); got != "fda product company/; spia product company/; term product company/; fda_ns new_sales company/ ~; pa portfolio company/; pb portfolio company/" {
		t.Fatalf("rows: %s", got)
	}
	if !v.Choices.Implicit || v.Choices.None || len(v.Choices.Entities) != 1 || v.Choices.Entities[0].Label != "Company" {
		t.Fatalf("choices: %+v", v.Choices)
	}
	if v.Readback != "6 items across 1 entity and 1 block." {
		t.Fatalf("read-back: %q", v.Readback)
	}
	v = postMapping(t, s, map[string]any{"documents": v.Documents, "changes": []any{map[string]any{"item": "fda", "kind": "product", "entity": "company", "block": "annuities"}}})
	if got := mappingText(v.Rows); !strings.HasPrefix(got, "fda product company/annuities; spia product company/; term product company/; fda_ns new_sales company/annuities ~") {
		t.Fatalf("moved: %s", got)
	}
	if !reflect.DeepEqual(v.Changed, []string{"blocks"}) || !slices.Contains(v.Choices.Blocks["company"], "annuities") {
		t.Fatalf("changed %v, choices %+v", v.Changed, v.Choices)
	}
	for _, f := range []string{"blocks.yaml", "entities.yaml", "segments.yaml"} {
		if mappingDoc(t, dir, f) != "" {
			t.Fatalf("the mapping wrote %s", f)
		}
	}
	saveMapping(t, s, v)
	if mappingDoc(t, dir, "blocks.yaml") == "" || mappingDoc(t, dir, "entities.yaml") != "" || mappingDoc(t, dir, "segments.yaml") != "" {
		t.Fatal("moving a product writes blocks.yaml only")
	}
	if strings.Contains(mappingDoc(t, dir, "blocks.yaml"), "fda_ns") || !strings.Contains(mappingDoc(t, dir, "projection.yaml"), "blocks: blocks.yaml") {
		t.Fatalf("blocks or projection:\n%s\n%s", mappingDoc(t, dir, "blocks.yaml"), mappingDoc(t, dir, "projection.yaml"))
	}
	// Set on its own, then followed again.
	v = readStructure(t, s)
	v = postMapping(t, s, map[string]any{"documents": v.Documents, "changes": []any{map[string]any{"item": "fda_ns", "kind": "new_sales", "own": true}}})
	if got := mappingText(v.Rows); !strings.Contains(got, "fda_ns new_sales company/annuities;") {
		t.Fatalf("own: %s", got)
	}
	saveMapping(t, s, v)
	if !strings.Contains(mappingDoc(t, dir, "blocks.yaml"), "fda_ns") {
		t.Fatal("set on its own is not listed")
	}
	v = readStructure(t, s)
	v = postMapping(t, s, map[string]any{"documents": v.Documents, "changes": []any{map[string]any{"item": "fda_ns", "kind": "new_sales", "follow": true}}})
	saveMapping(t, s, v)
	if strings.Contains(mappingDoc(t, dir, "blocks.yaml"), "fda_ns") {
		t.Fatal("following is still listed")
	}
	// Back to General: the General block, made once.
	v = readStructure(t, s)
	for _, item := range []string{"spia", "term"} {
		v = postMapping(t, s, map[string]any{"documents": v.Documents, "changes": []any{map[string]any{"item": item, "kind": "product", "entity": "company", "block": "annuities"}}})
		v = saveMapping(t, s, v)
	}
	v = postMapping(t, s, map[string]any{"documents": v.Documents, "changes": []any{
		map[string]any{"item": "spia", "kind": "product", "entity": "company", "block": ""},
		map[string]any{"item": "term", "kind": "product", "entity": "company", "block": ""}}})
	saveMapping(t, s, v)
	if n := strings.Count(mappingDoc(t, dir, "blocks.yaml"), "name: general"); n != 1 {
		t.Fatalf("General made %d times:\n%s", n, mappingDoc(t, dir, "blocks.yaml"))
	}
}

// Portfolios: one mapped to a block with no segment gets a segment named
// after the block (both files written); a segment left empty that no block
// names is removed.
func TestMappingPortfolios(t *testing.T) {
	s, dir := mappingServer(t, map[string]string{
		"blocks":   "blocks:\n  - {name: general, entity: company, fungibility: pooled, lines: [fda, spia, term]}\n  - {name: life, entity: company, fungibility: pooled, lines: []}\n",
		"segments": "segments:\n  - {name: loose, entity: company, portfolios: [pb]}\n",
	})
	v := readStructure(t, s)
	if got := mappingText(v.Rows); !strings.HasSuffix(got, "pa portfolio company/; pb portfolio company/") {
		t.Fatalf("rows: %s", got)
	}
	v = postMapping(t, s, map[string]any{"documents": v.Documents, "changes": []any{map[string]any{"item": "pa", "kind": "portfolio", "entity": "company", "block": "life"}}})
	if !reflect.DeepEqual(v.Changed, []string{"blocks", "segments"}) {
		t.Fatalf("changed %v", v.Changed)
	}
	v = saveMapping(t, s, v)
	if !strings.Contains(mappingDoc(t, dir, "blocks.yaml"), "segment: life") || !strings.Contains(mappingDoc(t, dir, "segments.yaml"), "name: life") {
		t.Fatalf("no segment made for the block:\n%s\n%s", mappingDoc(t, dir, "blocks.yaml"), mappingDoc(t, dir, "segments.yaml"))
	}
	if got := mappingText(v.Rows); !strings.HasSuffix(got, "pa portfolio company/life; pb portfolio company/") {
		t.Fatalf("rows: %s", got)
	}
	v = postMapping(t, s, map[string]any{"documents": v.Documents, "changes": []any{map[string]any{"item": "pb", "kind": "portfolio", "entity": "company", "block": "life"}}})
	saveMapping(t, s, v)
	if strings.Contains(mappingDoc(t, dir, "segments.yaml"), "loose") {
		t.Fatalf("the empty segment stays:\n%s", mappingDoc(t, dir, "segments.yaml"))
	}
}

// Two entities: None puts an item in no entity (the run's unassigned
// block), the read-back says so, and an entity change resets the block to
// that entity's General block (<entity>_general).
func TestMappingTwoEntities(t *testing.T) {
	s, dir := mappingServer(t, map[string]string{
		"entities": "entities:\n  - {name: a, label: Reinsurer A}\n  - {name: b, label: US Sub}\n",
		"blocks":   "blocks:\n  - {name: life, entity: b, fungibility: pooled, lines: [fda, spia, term]}\n",
		"segments": "segments:\n  - {name: life, entity: b, portfolios: [pa, pb]}\n",
	})
	if err := os.WriteFile(filepath.Join(dir, "blocks.yaml"), []byte("blocks:\n  - {name: life, entity: b, fungibility: pooled, segment: life, lines: [fda, spia, term]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	v := readStructure(t, s)
	if !v.Choices.None || v.Choices.Implicit {
		t.Fatalf("choices %+v", v.Choices)
	}
	v = postMapping(t, s, map[string]any{"documents": v.Documents, "changes": []any{map[string]any{"item": "term", "kind": "product", "entity": "", "block": ""}}})
	if !strings.Contains(mappingText(v.Rows), "term product /;") || !strings.Contains(v.Readback, "term is in no entity: projections run it") {
		t.Fatalf("None: %s / %s", mappingText(v.Rows), v.Readback)
	}
	saveMapping(t, s, v)
	v = readStructure(t, s)
	v = postMapping(t, s, map[string]any{"documents": v.Documents, "changes": []any{map[string]any{"item": "spia", "kind": "product", "entity": "a", "block": ""}}})
	if !strings.Contains(mappingText(v.Rows), "spia product a/;") {
		t.Fatalf("entity change: %s", mappingText(v.Rows))
	}
	saveMapping(t, s, v)
	if !strings.Contains(mappingDoc(t, dir, "blocks.yaml"), "a_general") {
		t.Fatalf("no General block for a:\n%s", mappingDoc(t, dir, "blocks.yaml"))
	}
	v = readStructure(t, s)
	if v.Readback != "6 items across 2 entities and 2 blocks. term is in no entity: projections run it, and valuations leave it out until it is given one." {
		t.Fatalf("read-back %q", v.Readback)
	}
}

// Export CSV writes into the folder picked the bytes the CSV export
// gives, structure_mapping.csv then structure_mapping_2.csv; a folder that
// is not one is refused, and nothing is written.
func TestMappingExportWrites(t *testing.T) {
	s, dir := mappingServer(t, nil)
	rec := httptest.NewRecorder()
	s.getStructureMappingCSV(rec, httptest.NewRequest("GET", "/api/structure/mapping.csv", nil))
	want := rec.Body.Bytes()
	out := filepath.Join(dir, "exports")
	os.MkdirAll(out, 0o755)
	export := func(d string) (string, error) {
		body, _ := json.Marshal(map[string]string{"dir": d})
		v, err := s.postStructureMappingExport(httptest.NewRequest("POST", "/api/structure/mapping/export", bytes.NewReader(body)))
		if err != nil {
			return "", err
		}
		return v.(map[string]string)["path"], nil
	}
	for _, name := range []string{"structure_mapping.csv", "structure_mapping_2.csv"} {
		p, err := export(out)
		if err != nil {
			t.Fatal(err)
		}
		if p != filepath.Join(out, name) {
			t.Errorf("wrote %s, want %s", p, name)
		}
		if got, _ := os.ReadFile(p); !bytes.Equal(got, want) {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, want)
		}
	}
	for _, d := range []string{"", "exports", filepath.Join(out, "structure_mapping.csv"), filepath.Join(out, "nosuch")} {
		if _, err := export(d); err == nil {
			t.Errorf("%q: exported", d)
		}
	}
	if files, _ := os.ReadDir(out); len(files) != 2 {
		t.Errorf("%d files in the folder, want 2", len(files))
	}
}

// Export, import unchanged: nothing to save; an import naming an item the
// model lacks and a row set in a file are skipped and counted; a new block
// and entity are made.
func TestMappingCSV(t *testing.T) {
	s, dir := mappingServer(t, nil)
	rec := httptest.NewRecorder()
	s.getStructureMappingCSV(rec, httptest.NewRequest("GET", "/api/structure/mapping.csv", nil))
	export := rec.Body.String()
	if export != "item,kind,entity,block,set_in\nfda,product,company,,\nspia,product,company,,\nterm,product,company,,\nfda_ns,new_sales,company,,\npa,portfolio,company,,\npb,portfolio,company,,\n" {
		t.Fatalf("export:\n%s", export)
	}
	p := filepath.Join(dir, "mapping.csv")
	os.WriteFile(p, []byte(export), 0o644)
	v := readStructure(t, s)
	v = postMapping(t, s, map[string]any{"documents": v.Documents, "csv": p})
	if len(v.Changed) != 0 || v.Note != "" {
		t.Fatalf("unchanged import: changed %v, note %q", v.Changed, v.Note)
	}
	// Order free, an extra column, a moved product, two missing items, one
	// marked as set in a file.
	os.WriteFile(p, []byte("\ufeffkind,block,item,entity,notes\nproduct,annuities,fda,company,x\nproduct,,nosuch,company,\nportfolio,,nosuch,,\nportfolio,annuities,pa,,\n"), 0o644)
	v = postMapping(t, s, map[string]any{"documents": v.Documents, "csv": p})
	if got := mappingText(v.Rows); got != "fda product company/annuities; spia product company/; term product company/; fda_ns new_sales company/annuities ~; pa portfolio company/annuities; pb portfolio company/" {
		t.Fatalf("imported: %s", got)
	}
	if v.Note != "2 rows were skipped: 2 name items not in this model." {
		t.Fatalf("note %q", v.Note)
	}
	saveMapping(t, s, v)
	rec = httptest.NewRecorder()
	s.getStructureMappingCSV(rec, httptest.NewRequest("GET", "/api/structure/mapping.csv", nil))
	if !strings.Contains(rec.Body.String(), "fda,product,company,annuities,\n") {
		t.Fatalf("export after import:\n%s", rec.Body)
	}
	// A new entity: what was in the one entity stays there.
	os.WriteFile(p, []byte("item,kind,entity,block,set_in\nterm,product,us,life,\nspia,product,,,blocks.yaml\n"), 0o644)
	v = readStructure(t, s)
	v = postMapping(t, s, map[string]any{"documents": v.Documents, "csv": p})
	if v.Note != "1 row was skipped: 1 is marked as set in another file." {
		t.Fatalf("note %q", v.Note)
	}
	if got := mappingText(v.Rows); got != "fda product company/annuities; spia product company/general; term product us/life; fda_ns new_sales company/annuities ~; pa portfolio company/annuities; pb portfolio company/general" {
		t.Fatalf("a new entity: %s", got)
	}
	saveMapping(t, s, v)
	if !strings.Contains(mappingDoc(t, dir, "entities.yaml"), "name: us") {
		t.Fatalf("entities:\n%s", mappingDoc(t, dir, "entities.yaml"))
	}
	// No header the import reads.
	os.WriteFile(p, []byte("name,where\nfda,x\n"), 0o644)
	body, _ := json.Marshal(map[string]any{"csv": p})
	if _, err := s.postStructureMapping(httptest.NewRequest("POST", "/api/structure/mapping", bytes.NewReader(body))); err == nil || !strings.Contains(err.Error(), "item, kind, entity and block") {
		t.Fatalf("no header: %v", err)
	}
}

// A product of a deal with its own assets, and a portfolio split by its
// holdings' segment column, are read-only rows: a change to them is
// skipped, and the export names where they are set.
func TestMappingReadOnlyRows(t *testing.T) {
	s, dir := mappingServer(t, map[string]string{
		"blocks":   "blocks:\n  - {name: general, entity: company, fungibility: pooled, segment: owned, lines: [fda, spia, term]}\n  - {name: other, entity: company, fungibility: pooled, segment: rest, lines: []}\n",
		"segments": "segments:\n  - {name: owned, entity: company, portfolios: [pa], where: {segment: owned}}\n  - {name: rest, entity: company, portfolios: [pa], where: {segment: rest}}\n  - {name: second, entity: company, portfolios: [pb]}\n",
	})
	v := readStructure(t, s)
	var split *mappingRow
	for i := range v.Rows {
		if v.Rows[i].Item == "pa" {
			split = &v.Rows[i]
		}
	}
	if split == nil || !split.ReadOnly || split.Set != setBySplit || split.Source != "Split by the holdings' segment column · 2 blocks" || !strings.HasPrefix(split.Href, "#/doc/segments/") {
		t.Fatalf("split row: %+v", split)
	}
	if v.Readback != "6 items across 1 entity and 2 blocks." {
		t.Fatalf("read-back %q", v.Readback)
	}
	v = postMapping(t, s, map[string]any{"documents": v.Documents, "changes": []any{map[string]any{"item": "pa", "kind": "portfolio", "entity": "company", "block": "other"}}})
	if len(v.Changed) != 0 {
		t.Fatalf("a read-only row changed %v", v.Changed)
	}
	rec := httptest.NewRecorder()
	s.getStructureMappingCSV(rec, httptest.NewRequest("GET", "/api/structure/mapping.csv", nil))
	if !strings.Contains(rec.Body.String(), "pa,portfolio,company,general;other,segments.yaml\n") {
		t.Fatalf("export:\n%s", rec.Body)
	}
	_ = dir
}
