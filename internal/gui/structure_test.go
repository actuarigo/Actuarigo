package gui

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/actuarigo/actuarigo/projection"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func structureServer(t *testing.T) (*Server, string) {
	t.Helper()
	s, dir := projectionsModel(t)
	p := filepath.Join(dir, "projection.yaml")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(p, append(raw, []byte("valuations: [{name: v, file: reporting.yaml}]\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func readStructure(t *testing.T, s *Server) structureResponse {
	t.Helper()
	v, err := s.getStructure(httptest.NewRequest("GET", "/api/structure", nil))
	if err != nil {
		t.Fatal(err)
	}
	return v.(structureResponse)
}

func TestStructureReadAndSave(t *testing.T) {
	s, dir := structureServer(t)
	v := readStructure(t, s)
	if len(v.Entities) != 1 || len(v.Blocks) != 1 || len(v.UnassignedLines) != 3 {
		t.Fatalf("default structure: %+v", v)
	}
	p := filepath.Join(dir, "entities.yaml")
	const before = "# Company calendar\nformat_version: 1\nentities:\n  - name: company # Stable identity\n    label: Company # Display name\n    # Fiscal calendar\n    year_end: 12-31 # Calendar close\n    currency: USD\n"
	if err := os.WriteFile(p, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	values := map[string]map[string]any{"entities": {"entities": []any{map[string]any{"name": "company", "label": "Reinsurer A", "year_end": "12-31", "currency": "USD"}}}}
	body, _ := json.Marshal(map[string]any{"documents": values})
	_, err := s.postStructure(httptest.NewRequest("POST", "/api/structure", bytes.NewReader(body)))
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(p)
	if !strings.Contains(string(after), "# Company calendar") || !strings.Contains(string(after), "Reinsurer A") {
		t.Fatalf("comments or edit lost:\n%s", after)
	}
	for _, note := range []string{"Stable identity", "Display name", "Fiscal calendar", "Calendar close"} {
		if strings.Count(string(after), note) != 1 {
			t.Fatalf("inner annotation %q lost or duplicated:\n%s", note, after)
		}
	}
	model, _ := os.ReadFile(filepath.Join(dir, "projection.yaml"))
	if !strings.Contains(string(model), "entities.yaml") {
		t.Fatalf("model doesn't name saved file:\n%s", model)
	}
	if _, err = os.Stat(filepath.Join(dir, "blocks.yaml")); !os.IsNotExist(err) {
		t.Fatal("saving entities unexpectedly wrote blocks")
	}
}

func TestStructureCheckKeepsInvalidAssignmentsEditable(t *testing.T) {
	s, dir := structureServer(t)
	p := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, append(raw, []byte("structure: {blocks: blocks.yaml}\n")...), 0o644)
	os.WriteFile(filepath.Join(dir, "blocks.yaml"), []byte("blocks:\n  - {name: a, entity: company, fungibility: pooled, lines: [term]}\n  - {name: b, entity: company, fungibility: pooled, lines: [term]}\n"), 0o644)
	if !s.reportingOn() {
		t.Fatal("invalid assignments hid reporting")
	}
	v := readStructure(t, s)
	var words []string
	for _, f := range v.Findings {
		words = append(words, f.Text)
	}
	if !strings.Contains(strings.Join(words, "\n"), "term") || !strings.Contains(strings.Join(words, "\n"), "exactly one block") {
		t.Fatalf("loader's partition message missing: %v", words)
	}
	if len(v.Documents["blocks"]["blocks"].([]any)) != 2 {
		t.Fatal("invalid blocks unavailable for repair")
	}
}

// Structure is shown with or without a reporting: key (ST2a, A1): the
// structure is read and saved either way, and the product page's "Belongs
// to" answers (ST3a: it is not behind the key).
func TestStructureWithReportingOff(t *testing.T) {
	s, _ := projectionsModel(t)
	for _, fn := range []func(*httptest.ResponseRecorder){
		func(w *httptest.ResponseRecorder) {
			handle(s.getStructure)(w, httptest.NewRequest("GET", "/api/structure", nil))
		},
		func(w *httptest.ResponseRecorder) {
			handle(s.postStructure)(w, httptest.NewRequest("POST", "/api/structure", strings.NewReader("{}")))
		},
		func(w *httptest.ResponseRecorder) {
			handle(s.postStructureMapping)(w, httptest.NewRequest("POST", "/api/structure/mapping", strings.NewReader("{}")))
		},
	} {
		w := httptest.NewRecorder()
		fn(w)
		if w.Code != 200 {
			t.Fatalf("structure route with reporting off returned %d: %s", w.Code, w.Body)
		}
	}
	w := httptest.NewRecorder()
	handle(s.structureProduct)(w, httptest.NewRequest("GET", "/api/structure/product?line=term", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "In no entity") && !strings.Contains(w.Body.String(), "General") {
		t.Fatalf("product read-back with reporting off returned %d: %s", w.Code, w.Body)
	}
}

func TestStructureBasisScopeReadback(t *testing.T) {
	s, dir := structureServer(t)
	for file, text := range map[string]string{
		"entities.yaml":              "entities: [{name: a}, {name: b}]\n",
		"blocks.yaml":                "blocks:\n - {name: aa, entity: a, fungibility: pooled, segment: ga, lines: [fda, term]}\n - {name: bb, entity: b, fungibility: pooled, segment: gb, lines: [spia]}\n",
		"segments.yaml":              "segments:\n - {name: ga, entity: a, portfolios: []}\n - {name: gb, entity: b, portfolios: []}\n",
		"reporting.yaml":             "basis: regimes/selected\ncloses: periods\nentities: [a]\n",
		"regimes/selected/plan.yaml": "# SYNTHETIC TEST FIXTURE\nregime: selected\nlabel: Synthetic basis\noutput: waterfall\nsteps:\n - {id: value, kind: derived, fn: scale, args: {by: 1}}\n",
	} {
		p := filepath.Join(dir, file)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, append(raw, []byte("structure: {entities: entities.yaml, blocks: blocks.yaml, segments: segments.yaml}\n")...), 0o644)
	v := readStructure(t, s)
	if len(v.Entities) != 2 || len(v.Entities[0].Bases) != 1 || v.Entities[0].Bases[0] != "Synthetic basis" || len(v.Entities[1].Bases) != 0 {
		t.Fatalf("selected basis membership/label: %+v", v.Entities)
	}
	os.WriteFile(filepath.Join(dir, "reporting.yaml"), []byte("basis: regimes/selected\ncloses: periods\nentities: [b]\n"), 0o644)
	v = readStructure(t, s)
	if len(v.Entities) != 2 || len(v.Entities[0].Bases) != 0 || len(v.Entities[1].Bases) != 1 {
		t.Fatalf("an entity the valuation does not list read as in it: %+v", v.Entities)
	}
}

func structureDeleteFixture(t *testing.T) (*Server, string) {
	t.Helper()
	s, dir := structureServer(t)
	for name, raw := range map[string]string{
		"entities.yaml": "# Calendar\nentities:\n - {name: a, label: A} # entity a\n - {name: b,  label: 'B'} # entity b\n",
		"blocks.yaml":   "blocks:\n - {name: aa, entity: a, fungibility: pooled, segment: ga, lines: [fda, term]}\n - {name: bb,  entity: b, fungibility: pooled, segment: gb, lines: [spia]} # keep\n",
		"segments.yaml": "segments:\n - {name: ga, entity: a, portfolios: []}\n - {name: gb,  entity: b, portfolios: []} # keep\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(p)
	raw = append(raw, []byte("# Assignment files\nstructure: {entities: entities.yaml,  blocks: blocks.yaml, segments: segments.yaml} # preserve\n")...)
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return s, dir
}
func postStructureDocuments(s *Server, documents map[string]map[string]any) error {
	body, _ := json.Marshal(map[string]any{"documents": documents})
	_, err := s.postStructure(httptest.NewRequest("POST", "/api/structure", bytes.NewReader(body)))
	return err
}
func TestStructureDeleteOwnedEntries(t *testing.T) {
	for _, kind := range []string{"entities", "blocks", "segments"} {
		t.Run(kind, func(t *testing.T) {
			s, dir := structureDeleteFixture(t)
			v := readStructure(t, s)
			rows := v.Documents[kind][kind].([]any)
			v.Documents[kind][kind] = rows[1:]
			if err := postStructureDocuments(s, map[string]map[string]any{kind: v.Documents[kind]}); err != nil {
				t.Fatal(err)
			}
			after := readStructure(t, s)
			if len(after.Documents[kind][kind].([]any)) != 1 {
				t.Fatalf("delete failed: %+v", after.Documents)
			}
			if kind == "entities" {
				for _, member := range []string{"blocks", "segments"} {
					rows := after.Documents[member][member].([]any)
					if len(rows) != 1 || rows[0].(map[string]any)["entity"] != "b" {
						t.Fatalf("dangling entity: %+v", after.Documents)
					}
				}
			}
			if kind == "segments" {
				rows := after.Documents["blocks"]["blocks"].([]any)
				if rows[0].(map[string]any)["segment"] != "" && rows[0].(map[string]any)["segment"] != nil {
					t.Fatalf("dangling segment: %+v", rows)
				}
			}
			raw, _ := os.ReadFile(filepath.Join(dir, "blocks.yaml"))
			if !strings.Contains(string(raw), " - {name: bb,  entity: b, fungibility: pooled, segment: gb, lines: [spia]} # keep\n") {
				t.Fatalf("untouched block changed: %s", raw)
			}
		})
	}
}

type structureFailureFiles struct {
	Files
	at, calls int
}

func (f *structureFailureFiles) Write(p string, raw []byte) error {
	f.calls++
	if f.calls == f.at {
		return errors.New("injected structure failure")
	}
	return f.Files.Write(p, raw)
}
func TestStructureSaveRollsBackAllFiles(t *testing.T) {
	for fail := 1; fail <= 4; fail++ {
		t.Run(string(rune('0'+fail)), func(t *testing.T) {
			s, dir := structureServer(t)
			v := readStructure(t, s)
			p := filepath.Join(dir, "projection.yaml")
			original, _ := os.ReadFile(p)
			s.fs = &structureFailureFiles{Files: Disk(), at: fail}
			if err := postStructureDocuments(s, v.Documents); err == nil {
				t.Fatal("injected failure missing")
			}
			after, _ := os.ReadFile(p)
			if !bytes.Equal(original, after) {
				t.Fatal("projection not rolled back")
			}
			for _, kind := range []string{"entities", "blocks", "segments"} {
				if _, err := os.Stat(filepath.Join(dir, kind+".yaml")); !os.IsNotExist(err) {
					t.Fatalf("new %s file remains: %v", kind, err)
				}
			}
		})
	}
}
func TestStructureTypedOwnership(t *testing.T) {
	if structureEditable(projection.Block{Derived: true, LinesFrom: "set here"}) {
		t.Fatal("derived block editable")
	}
	if !structureEditable(projection.Block{LinesFrom: "from arbitrary display words"}) {
		t.Fatal("display words determined ownership")
	}
}
func TestStructureSaveNoOpBytes(t *testing.T) {
	s, dir := structureDeleteFixture(t)
	v := readStructure(t, s)
	before := map[string]string{}
	for _, file := range []string{"entities.yaml", "blocks.yaml", "segments.yaml", "projection.yaml"} {
		raw, _ := os.ReadFile(filepath.Join(dir, file))
		before[file] = string(raw)
	}
	if err := postStructureDocuments(s, v.Documents); err != nil {
		t.Fatal(err)
	}
	after := map[string]string{}
	for file := range before {
		raw, _ := os.ReadFile(filepath.Join(dir, file))
		after[file] = string(raw)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("no-op changed source\nbefore: %q\nafter: %q", before, after)
	}
}

func TestStructureBlankNameStillSaves(t *testing.T) {
	s, dir := structureDeleteFixture(t)
	v := readStructure(t, s)
	v.Documents["entities"]["entities"].([]any)[0].(map[string]any)["name"] = ""
	if err := postStructureDocuments(s, map[string]map[string]any{"entities": v.Documents["entities"]}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "entities.yaml"))
	if !strings.Contains(string(raw), "{name: b,  label: 'B'} # entity b") {
		t.Fatalf("untouched entry changed: %s", raw)
	}
}

func TestStructureDeleteLastEntity(t *testing.T) {
	s, dir := structureDeleteFixture(t)
	if err := postStructureDocuments(s, map[string]map[string]any{"entities": {"entities": []any{}}}); err != nil {
		t.Fatal(err)
	}
	v := readStructure(t, s)
	for _, kind := range []string{"entities", "blocks", "segments"} {
		if rows, _ := v.Documents[kind][kind].([]any); len(rows) != 0 {
			t.Fatalf("owned entries remain: %+v", v.Documents)
		}
		raw, _ := os.ReadFile(filepath.Join(dir, kind+".yaml"))
		if strings.Contains(string(raw), "name:") {
			t.Fatalf("entry remains in %s: %s", kind, raw)
		}
	}
}

func TestStructureSuccessiveSavesRetainModelSettings(t *testing.T) {
	s, dir := structureServer(t)
	modelPath := s.modelPath()
	originalModel, err := os.ReadFile(modelPath)
	if err != nil {
		t.Fatal(err)
	}
	view := readStructure(t, s)
	entities := view.Documents["entities"]
	entities["entities"].([]any)[0].(map[string]any)["label"] = "Reinsurer A"
	if err := postStructureDocuments(s, map[string]map[string]any{"entities": entities}); err != nil {
		t.Fatal(err)
	}
	view = readStructure(t, s)
	blocks := jsonRoundMap(view.Documents["blocks"])
	rows := blocks["blocks"].([]any)
	for _, row := range rows {
		block := row.(map[string]any)
		lines, _ := block["lines"].([]any)
		keep := []any{}
		for _, line := range lines {
			if line != "term" {
				keep = append(keep, line)
			}
		}
		block["lines"] = keep
	}
	blocks["blocks"] = append(rows, map[string]any{"name": "term_block", "entity": "company", "fungibility": "pooled", "lines": []any{"term"}, "segment": "", "strategy": ""})
	if err := postStructureDocuments(s, map[string]map[string]any{"blocks": blocks}); err != nil {
		raw, _ := os.ReadFile(modelPath)
		t.Fatalf("second save: %v\nmodel %s:\n%s", err, modelPath, raw)
	}
	if s.modelPath() != modelPath || !s.reportingOn() {
		raw, _ := os.ReadFile(modelPath)
		t.Fatalf("model identity/reporting changed: %s -> %s\n%s", modelPath, s.modelPath(), raw)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "projection.yaml"))
	if !bytes.HasPrefix(raw, originalModel) {
		t.Fatalf("unrelated model bytes changed:\nbefore:\n%s\nafter:\n%s", originalModel, raw)
	}
	if !strings.Contains(string(raw), "valuations: [{name: v, file: reporting.yaml}]") {
		t.Fatalf("reporting reference changed:\n%s", raw)
	}
	result := readStructure(t, s)
	if !slices.ContainsFunc(result.Blocks, func(b structureBlock) bool { return b.Name == "term_block" && slices.Contains(b.Lines, "term") }) {
		t.Fatalf("assignment missing: %+v", result.Blocks)
	}
}

func TestStructureLastEntitySaveReadsFreshOwnedFiles(t *testing.T) {
	s, dir := structureServer(t)
	for name, raw := range map[string]string{
		"entities.yaml": "entities: [{name: company}]\n",
		"blocks.yaml":   "blocks: [{name: general, entity: company, fungibility: pooled, lines: [fda, spia, term]}]\n",
		"segments.yaml": "segments: []\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := s.modelPath()
	model, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	model = append(model, []byte("structure: {entities: entities.yaml, blocks: blocks.yaml, segments: segments.yaml}\n")...)
	if err := os.WriteFile(path, model, 0o644); err != nil {
		t.Fatal(err)
	}
	// Confirm the valid settings cache before editing only its referenced files.
	for i := 0; i < 2; i++ {
		view := readStructure(t, s)
		if len(view.Entities) != 1 {
			t.Fatalf("fixture is not valid: %+v", view)
		}
	}
	if err := postStructureDocuments(s, map[string]map[string]any{"entities": {"entities": []any{}}}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, model) {
		t.Fatalf("structure-only deletion changed model bytes: %v\n%s", err, after)
	}
	view := readStructure(t, s)
	if len(view.Entities) != 0 || len(view.Blocks) != 0 {
		t.Fatalf("deleted owned entries revived from cached settings: entities=%+v blocks=%+v documents=%+v", view.Entities, view.Blocks, view.Documents)
	}
	if len(view.UnassignedLines) != 3 {
		t.Fatalf("current unassigned products were lost: %+v", view.UnassignedLines)
	}
}

// The generic document save removes an entity, block or segment the way the
// Structure page does: the item goes, the rest of the file and its comments
// stay, and nothing reads "not supported".
func TestDocSaveRemovesStructureItems(t *testing.T) {
	s, dir := structureServer(t)
	p := filepath.Join(dir, "entities.yaml")
	const before = "# Company entities\nformat_version: 1\nentities:\n  - name: company # Stable identity\n    label: Company\n  - name: gone # Removed\n    label: Gone\n"
	if err := os.WriteFile(p, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	got := s.save(docReq{Kind: docEntities, Path: p, Values: map[string]any{"format_version": 1, "entities": []any{map[string]any{"name": "company", "label": "Company"}}}})
	if got["ok"] != true {
		t.Fatalf("removal refused: %v", got)
	}
	after, _ := os.ReadFile(p)
	if strings.Contains(string(after), "gone") || !strings.Contains(string(after), "# Company entities") || !strings.Contains(string(after), "Stable identity") {
		t.Fatalf("removal:\n%s", after)
	}
}
