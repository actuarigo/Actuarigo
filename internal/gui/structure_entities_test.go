package gui

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
)

// entitiesModel is projectionsModel with two entities (A and B), blocks
// a1 (term) and b1 (fda) and A's General block, a reporting setup whose
// scope and per-member settings name them, and two run files selecting
// by entity (p2) and by block (p5); comments in every file.
func entitiesModel(t *testing.T) (*Server, string) {
	t.Helper()
	s, dir := projectionsModel(t)
	p := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(p)
	files := map[string]string{
		"projection.yaml":     string(raw) + "valuations: [{name: v, file: reporting.yaml}]\nstructure: {entities: entities.yaml, blocks: blocks.yaml}\n",
		"entities.yaml":       "# The model's entities\nformat_version: 1\nentities:\n  - name: A # first\n    label: A\n    year_end: 12-31\n  - name: B\n    label: Bee\n",
		"blocks.yaml":         "# Blocks\nblocks:\n  - {name: a1, entity: A, fungibility: pooled, lines: [term]} # a1's note\n  - {name: A_general, entity: A, fungibility: pooled, lines: [spia]}\n  - {name: b1, entity: B, fungibility: pooled, lines: [fda]}\n",
		"reporting.yaml":      "# Setup comment\nformat_version: 1\ncloses: periods\nentities: [A, B] # covered\nsettings:\n  # per entity\n  rate:\n    default: 0.01\n    entities:\n      A: 0.02 # A's rate\n      B: 0.03\n  # per block\n  mix:\n    default: 1\n    blocks:\n      a1: 2\n      b1: 3\nat_close:\n  2026-01-31:\n    # a close's value per entity\n    cap:\n      entities:\n        A: 5\n        B: 6\n",
		"projections/p2.yaml": "# p2\nprojection: ../projection.yaml\nentities: [A] # by entity\nlines: [fda, spia]\nout: ../../output/p2\n",
		"projections/p5.yaml": "# p5\nprojection: ../projection.yaml\nblocks: [a1, b1]\nout: ../../output/p5\n",
	}
	for rel, text := range files {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return s, dir
}

// entityChangeOn posts one change to POST /api/structure/entities.
func entityChangeOn(t *testing.T, s *Server, docs map[string]map[string]any, ch entityChange) structureResponse {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"documents": docs, "change": ch})
	v, err := s.postStructureEntities(httptest.NewRequest("POST", "/api/structure/entities", bytes.NewReader(body)))
	if err != nil {
		t.Fatalf("%+v: %v", ch, err)
	}
	return v.(structureResponse)
}

// saveEntities makes the changes in order and saves them as the page does.
func saveEntities(t *testing.T, s *Server, changes ...entityChange) (structureResponse, error) {
	t.Helper()
	docs := readStructure(t, s).Documents
	var edits []entityEdit
	changed := map[string]bool{}
	for _, ch := range changes {
		r := entityChangeOn(t, s, docs, ch)
		docs = r.Documents
		edits = append(edits, r.Edits...)
		for _, k := range r.Changed {
			changed[k] = true
		}
	}
	send := map[string]map[string]any{}
	for k := range changed {
		send[k] = docs[k]
	}
	body, _ := json.Marshal(map[string]any{"documents": send, "edits": edits})
	v, err := s.postStructure(httptest.NewRequest("POST", "/api/structure", bytes.NewReader(body)))
	if err != nil {
		return structureResponse{}, err
	}
	return v.(structureResponse), nil
}

// notOK are the findings that are not the engine's ok lines.
func notOK(fs []structureFinding) []structureFinding {
	var out []structureFinding
	for _, f := range fs {
		if f.Level != "ok" {
			out = append(out, f)
		}
	}
	return out
}

func fileText(t *testing.T, dir, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// mustHave fails unless text has every want and none of the not.
func mustHave(t *testing.T, name, text string, want []string, not []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s lacks %q:\n%s", name, w, text)
		}
	}
	for _, w := range not {
		if strings.Contains(text, w) {
			t.Errorf("%s still has %q:\n%s", name, w, text)
		}
	}
}

func TestEntitiesGroupAddedAndRemoved(t *testing.T) {
	s, dir := entitiesModel(t)
	if _, err := saveEntities(t, s, entityChange{Op: "group", Name: "HoldCo", Label: "HoldCo Ltd"}); err != nil {
		t.Fatal(err)
	}
	text := fileText(t, dir, "entities.yaml")
	mustHave(t, "entities.yaml", text, []string{"# The model's entities", "- name: A # first", "group:\n  name: HoldCo\n  label: HoldCo Ltd\n"}, nil)
	v := readStructure(t, s)
	if v.Group == nil || v.Group.Label != "HoldCo Ltd" || v.EntitiesView.Group == nil || v.EntitiesView.Group.Name != "HoldCo" {
		t.Fatalf("the group read back: %+v %+v", v.Group, v.EntitiesView.Group)
	}
	if _, err := saveEntities(t, s, entityChange{Op: "group", Name: ""}); err != nil {
		t.Fatal(err)
	}
	text = fileText(t, dir, "entities.yaml")
	mustHave(t, "entities.yaml", text, []string{"# The model's entities", "- name: A # first"}, []string{"group", "HoldCo"})
	if v := readStructure(t, s); v.Group != nil || len(notOK(v.Findings)) != 0 {
		t.Fatalf("no group: %+v %+v", v.Group, v.Findings)
	}
}

func TestEntitiesRenameEntity(t *testing.T) {
	s, dir := entitiesModel(t)
	if _, err := saveEntities(t, s, entityChange{Op: "rename_entity", Name: "A", To: "Ark"}); err != nil {
		t.Fatal(err)
	}
	mustHave(t, "entities.yaml", fileText(t, dir, "entities.yaml"), []string{"# The model's entities", "name: Ark # first", "label: Ark"}, []string{"name: A "})
	mustHave(t, "blocks.yaml", fileText(t, dir, "blocks.yaml"), []string{"# Blocks", "{name: a1, entity: Ark,", "# a1's note", "{name: Ark_general, entity: Ark,"}, []string{"entity: A,", "A_general"})
	mustHave(t, "reporting.yaml", fileText(t, dir, "reporting.yaml"), []string{"# Setup comment", "# per entity", "# per block", "entities: [Ark, B] # covered", "Ark: 0.02 # A's rate", "B: 0.03", "a1: 2", "# a close's value per entity", "Ark: 5", "B: 6"}, []string{"A: 0.02", "[A, B]", " A: 5"})
	mustHave(t, "p2.yaml", fileText(t, dir, "projections/p2.yaml"), []string{"# p2", "Ark", "lines: [fda, spia]"}, []string{"[A]"})
	mustHave(t, "p5.yaml", fileText(t, dir, "projections/p5.yaml"), []string{"# p5", "blocks: [a1, b1]"}, nil)
	if f := notOK(readStructure(t, s).Findings); len(f) != 0 {
		t.Fatalf("after the rename: %+v", f)
	}
}

func TestEntitiesRenameBlock(t *testing.T) {
	s, dir := entitiesModel(t)
	if _, err := saveEntities(t, s, entityChange{Op: "rename_block", Name: "a1", To: "life"}); err != nil {
		t.Fatal(err)
	}
	mustHave(t, "blocks.yaml", fileText(t, dir, "blocks.yaml"), []string{"# Blocks", "{name: life, entity: A,", "# a1's note"}, []string{"name: a1"})
	mustHave(t, "reporting.yaml", fileText(t, dir, "reporting.yaml"), []string{"# Setup comment", "life: 2", "b1: 3", "A: 0.02 # A's rate", "[A, B]"}, []string{"a1: 2"})
	mustHave(t, "p5.yaml", fileText(t, dir, "projections/p5.yaml"), []string{"# p5", "life", "b1"}, []string{"a1"})
	mustHave(t, "p2.yaml", fileText(t, dir, "projections/p2.yaml"), []string{"entities: [A] # by entity"}, nil)
}

// Removing a valuation's only listed entity leaves it listing none, never
// every entity (EB2a §5.1, D3): the file's list is written empty, which the
// loader reads as no entity.
func TestEntitiesRemoveOnlyListedEntity(t *testing.T) {
	s, dir := entitiesModel(t)
	file := filepath.Join(dir, "reporting.yaml")
	if err := os.WriteFile(file, []byte(strings.Replace(fileText(t, dir, "reporting.yaml"), "entities: [A, B] # covered", "basis: ebs\nentities: [B] # covered", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := saveEntities(t, s, entityChange{Op: "remove_entity", Name: "B"}); err != nil {
		t.Fatal(err)
	}
	mustHave(t, "reporting.yaml", fileText(t, dir, "reporting.yaml"), []string{"entities: []", "# covered"}, []string{"[B]"})
	setup, err := reporting.LoadSetup(file, "v")
	if err != nil {
		t.Fatal(err)
	}
	if listed := setup.Scope["ebs"].Entities; listed == nil || len(listed) != 0 {
		t.Fatalf("after its only entity was removed the valuation lists %v (nil is every entity)", listed)
	}
}

func TestEntitiesRemoveEntity(t *testing.T) {
	s, dir := entitiesModel(t)
	if _, err := saveEntities(t, s, entityChange{Op: "remove_entity", Name: "B"}); err != nil {
		t.Fatal(err)
	}
	mustHave(t, "entities.yaml", fileText(t, dir, "entities.yaml"), []string{"# The model's entities", "- name: A # first"}, []string{"Bee"})
	mustHave(t, "blocks.yaml", fileText(t, dir, "blocks.yaml"), []string{"# Blocks", "a1", "# a1's note"}, []string{"b1"})
	mustHave(t, "reporting.yaml", fileText(t, dir, "reporting.yaml"), []string{"# Setup comment", "A: 0.02 # A's rate", "a1: 2", "entities: [A]", "# covered", "A: 5"}, []string{"B: 0.03", "b1: 3", "[A, B]", "B: 6"})
	mustHave(t, "p5.yaml", fileText(t, dir, "projections/p5.yaml"), []string{"# p5", "a1"}, []string{"b1"})
	v := readStructure(t, s)
	// fda was in b1: with one entity left, it is in A's General block.
	for _, r := range v.Rows {
		if r.Item == "fda" && r.Entity != "A" {
			t.Fatalf("fda after B is removed: %+v", r)
		}
	}
	if f := notOK(v.Findings); len(f) != 0 {
		t.Fatalf("after the removal: %+v", f)
	}
}

func TestEntitiesRemoveBlock(t *testing.T) {
	s, dir := entitiesModel(t)
	if _, err := saveEntities(t, s, entityChange{Op: "remove_block", Name: "a1"}); err != nil {
		t.Fatal(err)
	}
	mustHave(t, "blocks.yaml", fileText(t, dir, "blocks.yaml"), []string{"# Blocks", "A_general", "term"}, []string{"a1"})
	mustHave(t, "reporting.yaml", fileText(t, dir, "reporting.yaml"), []string{"# Setup comment", "b1: 3"}, []string{"a1"})
	mustHave(t, "p5.yaml", fileText(t, dir, "projections/p5.yaml"), []string{"# p5", "b1"}, []string{"a1"})
	v := readStructure(t, s)
	for _, r := range v.Rows {
		if r.Item == "term" && (r.Entity != "A" || r.Block != "") {
			t.Fatalf("term after a1 is removed is not in A's General block: %+v", r)
		}
	}
}

// A projection that runs only a removed entity would run everything were
// the name dropped: the save goes through, the projection keeps the name
// (so it selects nothing, and a run of it projects nothing), and the plan
// says so.
func TestEntitiesRemovalLeavingAProjectionEmpty(t *testing.T) {
	s, dir := entitiesModel(t)
	run := "projection: ../projection.yaml\nentities: [B]\nout: ../../output/p6\n"
	os.WriteFile(filepath.Join(dir, "projections/p6.yaml"), []byte(run), 0o644)
	docs := readStructure(t, s).Documents
	r := entityChangeOn(t, s, docs, entityChange{Op: "remove_entity", Name: "B"})
	body, _ := json.Marshal(map[string]any{"documents": map[string]any{"entities": r.Documents["entities"], "blocks": r.Documents["blocks"]}, "edits": r.Edits, "dry": true})
	v, err := s.postStructure(httptest.NewRequest("POST", "/api/structure", bytes.NewReader(body)))
	if err != nil {
		t.Fatal(err)
	}
	plan := v.(structureResponse).Plan
	if plan == nil || !strings.Contains(plan.Also, "Projection p6 runs only B, so it will run nothing until it is given another entity, block or product.") || len(plan.Refused) != 0 {
		t.Fatalf("plan %+v", plan)
	}
	if _, err := saveEntities(t, s, entityChange{Op: "remove_entity", Name: "B"}); err != nil {
		t.Fatalf("the save is refused: %v", err)
	}
	if strings.Contains(fileText(t, dir, "entities.yaml"), "name: B") {
		t.Error("B is still in entities.yaml")
	}
	if got := fileText(t, dir, "projections/p6.yaml"); got != run {
		t.Errorf("p6 was rewritten:\n%s", got)
	}
	// The page reads it as selecting nothing, and says why.
	m, err := runner.LoadScopeModel(filepath.Join(dir, "projection.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	sc, err := projectionScope(m, scopeSel{Entities: []string{"B"}})
	if err != nil || len(sc.Lines) != 0 || !strings.Contains(sc.Readback, "B is no longer in the model, so it selects nothing.") {
		t.Errorf("scope %+v, %v", sc, err)
	}
}

// The dry run says which files beyond the structure files a save touches.
func TestEntitiesSavePlan(t *testing.T) {
	s, _ := entitiesModel(t)
	docs := readStructure(t, s).Documents
	r := entityChangeOn(t, s, docs, entityChange{Op: "rename_entity", Name: "A", To: "Ark"})
	body, _ := json.Marshal(map[string]any{"documents": map[string]any{"entities": r.Documents["entities"], "blocks": r.Documents["blocks"]}, "edits": r.Edits, "dry": true})
	v, err := s.postStructure(httptest.NewRequest("POST", "/api/structure", bytes.NewReader(body)))
	if err != nil {
		t.Fatal(err)
	}
	plan := v.(structureResponse).Plan
	if plan == nil || plan.Also != "This also updates 1 projection and the valuation settings." {
		t.Fatalf("plan: %+v", plan)
	}
	// p5 names a1 and b1, not A_general: renaming A's General block with
	// it touches no other projection.
}

// failingThird fails the third write.
type failingThird struct {
	Files
	n int
}

func (f *failingThird) Write(path string, data []byte) error {
	f.n++
	if f.n == 3 {
		return errors.New("disk full")
	}
	return f.Files.Write(path, data)
}

func TestEntitiesWriteFailureWritesNone(t *testing.T) {
	s, dir := entitiesModel(t)
	names := []string{"entities.yaml", "blocks.yaml", "projection.yaml", "reporting.yaml", "projections/p2.yaml", "projections/p5.yaml"}
	before := map[string]string{}
	for _, n := range names {
		before[n] = fileText(t, dir, n)
	}
	docs := readStructure(t, s).Documents
	r := entityChangeOn(t, s, docs, entityChange{Op: "rename_entity", Name: "A", To: "Ark"})
	s.fs = &failingThird{Files: disk}
	body, _ := json.Marshal(map[string]any{"documents": map[string]any{"entities": r.Documents["entities"], "blocks": r.Documents["blocks"]}, "edits": r.Edits})
	if _, err := s.postStructure(httptest.NewRequest("POST", "/api/structure", bytes.NewReader(body))); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("want the write failure, got %v", err)
	}
	for _, n := range names {
		if fileText(t, dir, n) != before[n] {
			t.Errorf("%s was written:\n%s", n, fileText(t, dir, n))
		}
	}
}

// A deal file with intercompany: is left as it is by an entity rename,
// and the model still loads.
func TestEntitiesRenameLeavesIntercompanyDeal(t *testing.T) {
	s, dir := entitiesModel(t)
	deal := "# SYNTHETIC TEST FIXTURE\ndeal: Deal 7\nintercompany: {assumed_by: [fda]}\ntreaties:\n  - {name: q, form: coinsurance, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: []}\n"
	os.MkdirAll(filepath.Join(dir, "deals"), 0o755)
	os.WriteFile(filepath.Join(dir, "deals", "deal7.yaml"), []byte(deal), 0o644)
	p := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(raw), "assumptions: t.yaml}", "assumptions: t.yaml, reinsurance: deals/deal7.yaml}", 1)), 0o644)
	findings := func() []structureFinding { return readStructure(t, s).Findings }
	was := findings()
	if _, err := saveEntities(t, s, entityChange{Op: "rename_entity", Name: "B", To: "Bermuda"}); err != nil {
		t.Fatal(err)
	}
	if fileText(t, dir, "deals/deal7.yaml") != deal {
		t.Fatal("the deal file was written")
	}
	if now := findings(); len(now) != len(was) {
		t.Fatalf("findings before %+v, after %+v", was, now)
	}
	mustHave(t, "blocks.yaml", fileText(t, dir, "blocks.yaml"), []string{"entity: Bermuda"}, nil)
}

// The view: the deal block read-only, the General block marked, counts,
// the year end's message in plain words.
func TestEntitiesView(t *testing.T) {
	s, _ := entitiesModel(t)
	v := readStructure(t, s)
	docs := v.Documents
	r := entityChangeOn(t, s, docs, entityChange{Op: "set_entity", Name: "B", Field: "year_end", Value: "13-45"})
	var b entityRow
	for _, e := range r.EntitiesView.Entities {
		if e.Name == "B" {
			b = e
		}
	}
	if b.YearEnd != "13-45" || !strings.Contains(b.YearEndError, "must be a real month and day as MM-DD") || !strings.HasPrefix(b.YearEndError, "Year end ") {
		t.Fatalf("year end: %+v", b)
	}
	got := map[string]blockRow{}
	for _, x := range v.EntitiesView.Blocks {
		got[x.Name] = x
	}
	if !got["A_general"].General || got["a1"].General || got["a1"].Products != 1 || got["b1"].Entity != "B" {
		t.Fatalf("blocks: %+v", v.EntitiesView.Blocks)
	}
	if _, ok := got["unassigned"]; ok {
		t.Fatal("the unassigned block is listed")
	}
	if _, err := s.postStructureEntities(httptest.NewRequest("POST", "/api/structure/entities", strings.NewReader(`{"change":{"op":"remove_block","name":"A_general"}}`))); err == nil {
		t.Fatal("the General block was removed")
	}
	if _, err := s.postStructureEntities(httptest.NewRequest("POST", "/api/structure/entities", strings.NewReader(`{"change":{"op":"rename_entity","name":"A","to":"b1"}}`))); err == nil {
		t.Fatal("an entity took a block's name")
	}
	r = entityChangeOn(t, s, docs, entityChange{Op: "set_block", Name: "b1", Field: "standalone", Value: "true"})
	for _, x := range r.EntitiesView.Blocks {
		if x.Name == "b1" && !x.Standalone {
			t.Fatal("standalone not set")
		}
	}
}
