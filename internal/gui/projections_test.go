package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// projectionsModel writes a model folder: projection.yaml (the model),
// run.yaml on it, projections/p2.yaml (lines fda and spia) on it,
// projections/p3.yaml on its own projection file changing the valuation
// date, projections/p4.yaml whose own file defines lines, and other.yaml,
// another model's run file. The server's current run file is run.yaml.
func projectionsModel(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	model := filepath.Join(root, "model")
	files := map[string]string{
		"projection.yaml":                 "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n  - {name: fda, product: fda, inforce: a.csv, inforce_layout: l.yaml, assumptions: f.yaml}\n  - {name: spia, product: spia, inforce: a.csv, inforce_layout: l.yaml, assumptions: s.yaml}\n  - {name: term, product: term, inforce: a.csv, inforce_layout: l.yaml, assumptions: t.yaml}\n",
		"run.yaml":                        "projection: projection.yaml\nout: ../output\n",
		"projections/p2.yaml":             "projection: ../projection.yaml\nlines: [fda, spia]\nout: ../../output/p2\n",
		"projections/p3.yaml":             "projection: p3.projection.yaml\nout: ../../output/p3\nscenarios: 1-3\n",
		"projections/p3.projection.yaml":  "extends: ../projection.yaml\nvaluation_date: 2027-01-31\n",
		"projections/p4.yaml":             "projection: p4.projection.yaml\nout: ../../output/p4\n",
		"projections/p4.projection.yaml":  "extends: ../projection.yaml\nlines_of_business:\n  - {name: fda, product: fda, inforce: a.csv, inforce_layout: l.yaml, assumptions: f.yaml}\n",
		"other.yaml":                      "projection: other_projection.yaml\nout: ../elsewhere\n",
		"other_projection.yaml":           "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business: []\n",
		"liability_assumptions_fda.yaml":  "basis_name: x\n",
		"projections/notes.yaml":          "a: 1\n",
		"projections/p9.projection.yaml":  "extends: ../projection.yaml\n",
		"../output/aggregate_summary.csv": "x\n",
	}
	for rel, text := range files {
		p := filepath.Join(model, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &Server{prefs: prefs{RunFile: filepath.Join(model, "run.yaml")}}, model
}

func getProjectionsOf(t *testing.T, s *Server) projectionsResp {
	t.Helper()
	rec := httptest.NewRecorder()
	handle(s.getProjections)(rec, httptest.NewRequest("GET", "/api/projections", nil))
	var resp projectionsResp
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	return resp
}

// postProjections posts a change; code is the answer's status.
func postProjectionsOf(t *testing.T, s *Server, req projectionsReq) (int, projectionsResp, string) {
	t.Helper()
	body, _ := json.Marshal(req)
	rec := httptest.NewRecorder()
	handle(s.postProjections)(rec, httptest.NewRequest("POST", "/api/projections", bytes.NewReader(body)))
	var resp projectionsResp
	json.Unmarshal(rec.Body.Bytes(), &resp)
	return rec.Code, resp, rec.Body.String()
}

func rowOf(t *testing.T, resp projectionsResp, name string) projectionRow {
	t.Helper()
	for _, p := range resp.Projections {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("no projection %s in %+v", name, resp.Projections)
	return projectionRow{}
}

// The model's projections: the current first, each with its lines, its
// valuation date and the keys it changes; another model's run file is not
// listed, and one whose own file defines lines carries a warning.
func TestProjectionsList(t *testing.T) {
	s, model := projectionsModel(t)
	resp := getProjectionsOf(t, s)
	if resp.Model != filepath.Join(model, "projection.yaml") {
		t.Errorf("model %q", resp.Model)
	}
	var names []string
	for _, p := range resp.Projections {
		names = append(names, p.Name)
	}
	if want := []string{"run", "p2", "p3", "p4"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("projections %v, want %v", names, want)
	}
	run, p2, p3, p4 := rowOf(t, resp, "run"), rowOf(t, resp, "p2"), rowOf(t, resp, "p3"), rowOf(t, resp, "p4")
	if !run.Current || run.Editable || !run.Removable || len(run.Lines) != 0 || run.ValuationDate != "2026-01-31" || len(run.OwnKeys) != 0 {
		t.Errorf("run: %+v", run)
	}
	if run.Out != filepath.Join(filepath.Dir(model), "output") || run.LastRun == nil {
		t.Errorf("run's output folder %q, last run %v", run.Out, run.LastRun)
	}
	if !reflect.DeepEqual(p2.Lines, []string{"fda", "spia"}) || p2.ValuationDate != "2026-01-31" || len(p2.OwnKeys) != 0 || !p2.Editable || !p2.Removable || p2.Current {
		t.Errorf("p2: %+v", p2)
	}
	if !reflect.DeepEqual(p3.OwnKeys, []string{"valuation_date"}) || p3.ValuationDate != "2027-01-31" || p3.Scenarios != "1-3" || len(p3.Lines) != 0 {
		t.Errorf("p3: %+v", p3)
	}
	if p4.Warning == "" || !strings.Contains(p4.Warning, "defines its own products") {
		t.Errorf("p4's warning: %q", p4.Warning)
	}
	if run.Warning != "" || p2.Warning != "" || p3.Warning != "" {
		t.Errorf("warnings on run, p2, p3: %q %q %q", run.Warning, p2.Warning, p3.Warning)
	}

	// From p3, the model is still projection.yaml, and the page's state
	// says so (the Liabilities pages write its lines).
	s.prefs.RunFile = filepath.Join(model, "projections", "p3.yaml")
	if got := s.modelPath(); got != filepath.Join(model, "projection.yaml") {
		t.Errorf("model from p3: %q", got)
	}
	if got := s.runProjectionPath(); got != filepath.Join(model, "projections", "p3.projection.yaml") {
		t.Errorf("p3's projection: %q", got)
	}
	if first := getProjectionsOf(t, s).Projections[0]; first.Name != "p3" || !first.Current {
		t.Errorf("first row from p3: %+v", first)
	}
}

// Create writes the run file and the projection's own file, which extends
// the model and holds the dates of the projection it was made from, and
// makes it current. Its dates are saved in its own file through /api/doc:
// no other projection's file changes and the model's file never does. The
// override action takes the scenario sets only. The files are ordinary:
// the runner's loaders read them.
func TestProjectionsCreateOverrideRevert(t *testing.T) {
	s, model := projectionsModel(t)
	before := listFiles(t, model)
	code, resp, body := postProjectionsOf(t, s, projectionsReq{Action: "create", Name: "p5", Lines: []string{"fda", "spia"}})
	if code != 200 {
		t.Fatalf("create: %d %s", code, body)
	}
	run := filepath.Join(model, "projections", "p5.yaml")
	own := filepath.Join(model, "projections", "p5.projection.yaml")
	if got, want := listFiles(t, model), append(slices.Clone(before), "projections/p5.projection.yaml", "projections/p5.yaml"); !sameSet(got, want) {
		t.Errorf("files after create: %v", got)
	}
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	if rf.Projection != "p5.projection.yaml" || !reflect.DeepEqual(rf.Lines, []string{"fda", "spia"}) || rf.Out != "../../output/p5" || rf.Reserves != nil {
		t.Errorf("p5's run file: %+v", rf)
	}
	if s.prefs.RunFile != run || !rowOf(t, resp, "p5").Current {
		t.Errorf("current after create: %q", s.prefs.RunFile)
	}
	// The dates of the projection it was made from (run, on the model's file).
	if raw, _ := os.ReadFile(own); string(raw) != "extends: ../projection.yaml\nvaluation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\n" {
		t.Errorf("own projection file after create:\n%s", raw)
	}

	// The dates change on p5: saved in its own file, as the page saves them.
	others := map[string][]byte{}
	for _, f := range []string{"projection.yaml", "projections/p3.projection.yaml", "projections/p4.projection.yaml", "projections/p9.projection.yaml"} {
		others[f], _ = os.ReadFile(filepath.Join(model, f))
	}
	d := apiGetDoc(t, s, docProjection, own, "")
	values := map[string]any{}
	for k, v := range d.Values {
		values[k] = v
	}
	values["valuation_date"], values["horizon_years"], values["cash_flow_timing"] = "2027-06-30", 40.0, nil
	if out := apiSaveDoc(t, s, docReq{Kind: docProjection, Path: own, Values: values}); out["saved"] != true || out["ok"] != true {
		t.Fatalf("save p5's dates: %v", out)
	}
	raw, _ := os.ReadFile(own)
	if !strings.Contains(string(raw), "extends: ../projection.yaml") || !strings.Contains(string(raw), "valuation_date: \"2027-06-30\"") || !strings.Contains(string(raw), "horizon_years: 40") ||
		!strings.Contains(string(raw), "time_step: monthly") || strings.Contains(string(raw), "lines_of_business") {
		t.Errorf("own projection file:\n%s", raw)
	}
	for f, was := range others {
		if now, _ := os.ReadFile(filepath.Join(model, f)); string(now) != string(was) {
			t.Errorf("saving p5's dates changed %s:\n%s", f, now)
		}
	}
	resp = getProjectionsOf(t, s)
	if p5 := rowOf(t, resp, "p5"); p5.ValuationDate != "2027-06-30" || p5.OwnFile != own {
		t.Errorf("p5 after the save: %+v", p5)
	}
	if r := rowOf(t, resp, "run"); r.ValuationDate != "2026-01-31" {
		t.Errorf("run's date moved: %q", r.ValuationDate)
	}
	if r := rowOf(t, resp, "p3"); r.ValuationDate != "2027-01-31" {
		t.Errorf("p3's date moved: %q", r.ValuationDate)
	}
	// The runner reads it: its lines from the model, its dates its own.
	set, err := projection.LoadSettings(own)
	if err != nil {
		t.Fatal(err)
	}
	if set.ValuationDate.Format("2006-01-02") != "2027-06-30" || set.HorizonYears != 40 || len(set.Lines) != 3 {
		t.Errorf("settings read from the own file: %v, %d years, %d lines", set.ValuationDate, set.HorizonYears, len(set.Lines))
	}

	// The override action takes no date, on any projection.
	if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "override", RunFile: run, Set: map[string]any{"valuation_date": "2027-01-31"}}); code == 200 || !strings.Contains(body, "is not a key a projection sets for itself") {
		t.Errorf("a date override on p5: %d %s", code, body)
	}
	if code, _, _ := postProjectionsOf(t, s, projectionsReq{Action: "override", RunFile: filepath.Join(model, "run.yaml"), Set: map[string]any{"valuation_date": "2027-01-31"}}); code == 200 {
		t.Error("a date override on run was accepted")
	}
	if code, _, _ := postProjectionsOf(t, s, projectionsReq{Action: "override", RunFile: run, Set: map[string]any{"lines_of_business": "x"}}); code == 200 {
		t.Error("an override of lines_of_business was accepted")
	}
	// A name is new and plain.
	for _, n := range []string{"p2", "../x", "a b", ""} {
		if code, _, _ := postProjectionsOf(t, s, projectionsReq{Action: "create", Name: n}); code == 200 {
			t.Errorf("create %q was accepted", n)
		}
	}
}

// The "own" action gives a projection whose run file names the model's
// file directly its own file, holding the model's dates as they read today,
// and points the run file at it; the model's file is not touched.
func TestProjectionsOwnAction(t *testing.T) {
	s, model := projectionsModel(t)
	wasModel, _ := os.ReadFile(filepath.Join(model, "projection.yaml"))
	runFile := filepath.Join(model, "run.yaml")
	if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "own", RunFile: runFile}); code != 200 {
		t.Fatalf("own: %d %s", code, body)
	}
	own := filepath.Join(model, "run.projection.yaml")
	if raw, _ := os.ReadFile(own); string(raw) != "extends: projection.yaml\nvaluation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\n" {
		t.Errorf("run's own file:\n%s", raw)
	}
	if rf, _ := runner.LoadRunFile(runFile); rf.Projection != "run.projection.yaml" {
		t.Errorf("run's projection: %q", rf.Projection)
	}
	if now, _ := os.ReadFile(filepath.Join(model, "projection.yaml")); string(now) != string(wasModel) {
		t.Errorf("the model's file changed:\n%s", now)
	}
	// Twice is once.
	if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "own", RunFile: runFile}); code != 200 {
		t.Fatalf("own again: %d %s", code, body)
	}
	if rf, _ := runner.LoadRunFile(runFile); rf.Projection != "run.projection.yaml" {
		t.Errorf("run's projection after the second: %q", rf.Projection)
	}
}

// Detach deletes an empty own projection file and points the run file
// back at the model.
func TestProjectionsDetach(t *testing.T) {
	s, model := projectionsModel(t)
	run := filepath.Join(model, "projections", "p3.yaml")
	if code, _, _ := postProjectionsOf(t, s, projectionsReq{Action: "detach", RunFile: run}); code == 200 {
		t.Fatal("detach of a file that changes the valuation date was accepted")
	}
	own := filepath.Join(model, "projections", "p3.projection.yaml")
	os.WriteFile(own, []byte("extends: ../projection.yaml\n"), 0o644)
	if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "detach", RunFile: run}); code != 200 {
		t.Fatalf("detach: %d %s", code, body)
	}
	if _, err := os.Stat(own); !os.IsNotExist(err) {
		t.Errorf("own file kept: %v", err)
	}
	if rf, _ := runner.LoadRunFile(run); rf.Projection != "../projection.yaml" || rf.Scenarios != "1-3" {
		t.Errorf("p3 after detach: %+v", rf)
	}
}

// Remove deletes the projection's run file and its own projection file
// only, and refuses any other path; any projection can go, the base and
// the last too. Rename moves both files and the current projection with
// them.
func TestProjectionsRemoveRename(t *testing.T) {
	s, model := projectionsModel(t)
	before := listFiles(t, model)
	for _, p := range []string{"projection.yaml", "other.yaml", "liability_assumptions_fda.yaml", "projections/p3.projection.yaml", "projections/notes.yaml", "projections/p9.projection.yaml", "../output/aggregate_summary.csv", "/etc/passwd"} {
		path := p
		if !filepath.IsAbs(p) {
			path = filepath.Join(model, p)
		}
		if code, _, _ := postProjectionsOf(t, s, projectionsReq{Action: "remove", RunFile: path}); code == 200 {
			t.Errorf("remove %s was accepted", p)
		}
		if code, _, _ := postProjectionsOf(t, s, projectionsReq{Action: "detach", RunFile: path}); code == 200 {
			t.Errorf("detach %s was accepted", p)
		}
	}
	if got := listFiles(t, model); !sameSet(got, before) {
		t.Fatalf("files changed by refused requests: %v", got)
	}

	// Rename p3 (current): both files, and prefs.
	s.prefs.RunFile = filepath.Join(model, "projections", "p3.yaml")
	if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "rename", RunFile: s.prefs.RunFile, Name: "q3"}); code != 200 {
		t.Fatalf("rename: %d %s", code, body)
	}
	q3 := filepath.Join(model, "projections", "q3.yaml")
	if rf, err := runner.LoadRunFile(q3); err != nil || rf.Projection != "q3.projection.yaml" || rf.Scenarios != "1-3" {
		t.Errorf("q3: %+v %v", rf, err)
	}
	for _, gone := range []string{"p3.yaml", "p3.projection.yaml"} {
		if _, err := os.Stat(filepath.Join(model, "projections", gone)); !os.IsNotExist(err) {
			t.Errorf("%s kept after rename", gone)
		}
	}
	if s.prefs.RunFile != q3 {
		t.Errorf("current after rename: %q", s.prefs.RunFile)
	}

	// Remove q3 (current): its two files go; the model, the output and the
	// others stay; the current is another projection.
	code, resp, body := postProjectionsOf(t, s, projectionsReq{Action: "remove", RunFile: q3})
	if code != 200 {
		t.Fatalf("remove: %d %s", code, body)
	}
	for _, gone := range []string{"q3.yaml", "q3.projection.yaml"} {
		if _, err := os.Stat(filepath.Join(model, "projections", gone)); !os.IsNotExist(err) {
			t.Errorf("%s kept after remove", gone)
		}
	}
	for _, kept := range []string{"projection.yaml", "run.yaml", "projections/p2.yaml", "../output/aggregate_summary.csv"} {
		if _, err := os.Stat(filepath.Join(model, kept)); err != nil {
			t.Errorf("%s removed: %v", kept, err)
		}
	}
	if s.prefs.RunFile == q3 || !rowOf(t, resp, "run").Current {
		t.Errorf("current after remove: %q", s.prefs.RunFile)
	}
	// Down to the last, then none: the base goes like any other, and the
	// model and its products stay open with no projection.
	for _, n := range []string{"p2", "p4"} {
		postProjectionsOf(t, s, projectionsReq{Action: "remove", RunFile: filepath.Join(model, "projections", n+".yaml")})
	}
	resp = getProjectionsOf(t, s)
	if len(resp.Projections) != 1 || !resp.Projections[0].Removable || resp.Projections[0].Name != "run" {
		t.Fatalf("the last projection: %+v", resp.Projections)
	}
	if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "remove", RunFile: filepath.Join(model, "run.yaml")}); code != 200 {
		t.Fatalf("remove the last: %d %s", code, body)
	}
	resp = getProjectionsOf(t, s)
	if len(resp.Projections) != 0 || resp.Model != filepath.Join(model, "projection.yaml") {
		t.Fatalf("no projection: model %q, %+v", resp.Model, resp.Projections)
	}
	for _, kept := range []string{"projection.yaml", "liability_assumptions_fda.yaml", "../output/aggregate_summary.csv"} {
		if _, err := os.Stat(filepath.Join(model, kept)); err != nil {
			t.Errorf("%s removed with the last projection: %v", kept, err)
		}
	}
	if _, err := os.Stat(s.prefs.RunFile); !os.IsNotExist(err) {
		t.Errorf("the place-holder run file %s was written: %v", s.prefs.RunFile, err)
	}
	// New projection with none to copy: the defaults, over the model, its
	// own file with no date.
	if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "create", Name: "fresh"}); code != 200 {
		t.Fatalf("create with no projection: %d %s", code, body)
	}
	fresh := filepath.Join(model, "projections", "fresh.yaml")
	if rf, err := runner.LoadRunFile(fresh); err != nil || rf.Projection != "fresh.projection.yaml" || s.prefs.RunFile != fresh {
		t.Errorf("fresh: %+v %v, current %q", rf, err, s.prefs.RunFile)
	}
	if raw, _ := os.ReadFile(filepath.Join(model, "projections", "fresh.projection.yaml")); string(raw) != "extends: ../projection.yaml\n" {
		t.Errorf("fresh's own file:\n%s", raw)
	}
}

// The base (run.yaml beside the model) renames where it is: it stays the
// projection that edits the model's own dates.
func TestProjectionsRenameBase(t *testing.T) {
	s, model := projectionsModel(t)
	run := filepath.Join(model, "run.yaml")
	code, resp, body := postProjectionsOf(t, s, projectionsReq{Action: "rename", RunFile: run, Name: "life"})
	if code != 200 {
		t.Fatalf("rename the base: %d %s", code, body)
	}
	life := filepath.Join(model, "life.yaml")
	if rf, err := runner.LoadRunFile(life); err != nil || rf.Projection != "projection.yaml" {
		t.Errorf("life: %+v %v", rf, err)
	}
	if _, err := os.Stat(run); !os.IsNotExist(err) {
		t.Errorf("run.yaml kept: %v", err)
	}
	if r := rowOf(t, resp, "life"); r.Editable || !r.Current || s.prefs.RunFile != life {
		t.Errorf("life: editable %v, current %v (%q)", r.Editable, r.Current, s.prefs.RunFile)
	}
}

// Duplicate copies a projection with its own projection file, extending
// the model from the new place, and an output folder of its own beside the
// original's.
func TestProjectionsDuplicate(t *testing.T) {
	s, model := projectionsModel(t)
	code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "duplicate", RunFile: filepath.Join(model, "projections", "p3.yaml"), Name: "p3b"})
	if code != 200 {
		t.Fatalf("duplicate: %d %s", code, body)
	}
	rf, err := runner.LoadRunFile(filepath.Join(model, "projections", "p3b.yaml"))
	if err != nil || rf.Projection != "p3b.projection.yaml" || rf.Out != "../../output/p3b" || rf.Scenarios != "1-3" {
		t.Errorf("p3b: %+v %v", rf, err)
	}
	if set, err := projection.LoadSettings(filepath.Join(model, "projections", "p3b.projection.yaml")); err != nil || set.ValuationDate.Format("2006-01-02") != "2027-01-31" {
		t.Errorf("p3b's own file: %v %v", set.ValuationDate, err)
	}
	if s.prefs.RunFile != filepath.Join(model, "run.yaml") {
		t.Errorf("duplicate changed the current: %q", s.prefs.RunFile)
	}
	// A projection on the model's file directly: the copy's own file holds
	// the dates it reads.
	if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "duplicate", RunFile: filepath.Join(model, "projections", "p2.yaml"), Name: "p2b"}); code != 200 {
		t.Fatalf("duplicate p2: %d %s", code, body)
	}
	if rf, err := runner.LoadRunFile(filepath.Join(model, "projections", "p2b.yaml")); err != nil || rf.Projection != "p2b.projection.yaml" || !reflect.DeepEqual(rf.Lines, []string{"fda", "spia"}) {
		t.Errorf("p2b: %+v %v", rf, err)
	}
	if raw, _ := os.ReadFile(filepath.Join(model, "projections", "p2b.projection.yaml")); string(raw) != "extends: ../projection.yaml\nvaluation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\n" {
		t.Errorf("p2b's own file:\n%s", raw)
	}
}

// The testdata model: a projection made in the GUI is a run file the
// runner checks as it stands, running only its lines.
func TestProjectionRunFileChecks(t *testing.T) {
	td := copyTree(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(td, "config"))
	run := filepath.Join(td, "run_p.yaml")
	os.WriteFile(run, []byte("projection: projection.yaml\nnonforfeiture: none\nfinancials: none\nout: ../output\n"), 0o644)
	s := &Server{prefs: prefs{RunFile: run}}
	if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "create", Name: "p2", Lines: []string{"term", "fda_re"}}); code != 200 {
		t.Fatalf("create: %d %s", code, body)
	}
	p2 := filepath.Join(td, "projections", "p2.yaml")
	rf, err := runner.LoadRunFile(p2)
	if err != nil {
		t.Fatal(err)
	}
	opt := rf.Options(p2)
	if opt.Lines != "term,fda_re" || opt.Out != filepath.Join(filepath.Dir(td), "output", "p2") {
		t.Errorf("p2's options: lines %q, out %q", opt.Lines, opt.Out)
	}
	if err := runner.Check(opt); err != nil {
		t.Errorf("p2 does not check: %v", err)
	}
}

// listFiles lists the files under dir and its parent's output folder,
// relative to dir.
func listFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, root := range []string{dir, filepath.Join(filepath.Dir(dir), "output")} {
		filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
			if err == nil && !fi.IsDir() {
				rel, _ := filepath.Rel(dir, p)
				out = append(out, filepath.ToSlash(rel))
			}
			return nil
		})
	}
	slices.Sort(out)
	return out
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// Every projection can be removed: the base (run.yaml beside the model,
// listed as run), another run file beside the model, and the last one.
func TestProjectionsRemoveWhy(t *testing.T) {
	s, model := projectionsModel(t)
	os.WriteFile(filepath.Join(model, "run_stress.yaml"), []byte("projection: projection.yaml\nout: ../output_stress\n"), 0o644)
	resp := getProjectionsOf(t, s)
	for _, r := range resp.Projections {
		if !r.Removable || r.RemoveWhy != "" {
			t.Errorf("%s: removable %v, why %q", r.Name, r.Removable, r.RemoveWhy)
		}
	}
	base := rowOf(t, resp, "run")
	if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "remove", RunFile: base.RunFile}); code != 200 {
		t.Fatalf("remove run: %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(model, "projection.yaml")); err != nil {
		t.Errorf("the model went with run: %v", err)
	}
	// The others still read the model.
	for _, r := range getProjectionsOf(t, s).Projections {
		if r.Name == "p2" && r.ValuationDate != "2026-01-31" {
			t.Errorf("p2 after run went: %+v", r)
		}
	}
}

// scenariosModel is projectionsModel with scenario sets in model/scenarios:
// base_interest.yaml (the model's), up_interest.yaml and
// index_scenarios.yaml (the model's index set).
func scenariosModel(t *testing.T) (*Server, string) {
	t.Helper()
	s, model := projectionsModel(t)
	in := filepath.Join("..", "..", "testdata", "golden", "inputs")
	for src, dst := range map[string]string{
		"interest_scenarios_3.yaml": "base_interest.yaml", "interest_scenarios_3.csv": "interest_scenarios_3.csv",
		"index_scenarios.yaml": "index_scenarios.yaml", "index_scenarios.csv": "index_scenarios.csv",
	} {
		raw, err := os.ReadFile(filepath.Join(in, src))
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Join(model, "scenarios"), 0o755)
		if err := os.WriteFile(filepath.Join(model, "scenarios", dst), raw, 0o644); err != nil {
			t.Fatal(err)
		}
		if dst == "base_interest.yaml" {
			os.WriteFile(filepath.Join(model, "scenarios", "up_interest.yaml"), raw, 0o644)
		}
	}
	proj := filepath.Join(model, "projection.yaml")
	raw, _ := os.ReadFile(proj)
	raw = append(raw, "scenarios:\n  interest: scenarios/base_interest.yaml\n  index: scenarios/index_scenarios.yaml\n"...)
	if err := os.WriteFile(proj, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return s, model
}

// A projection sets its own interest rate set: written relative to its own
// file's folder, the index set still the model's (key-by-key merge). Each
// projection reports the sets it reads and which others share them.
func TestProjectionsOwnScenarios(t *testing.T) {
	s, model := scenariosModel(t)
	if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "create", Name: "p5"}); code != 200 {
		t.Fatalf("create: %d %s", code, body)
	}
	run := filepath.Join(model, "projections", "p5.yaml")
	code, resp, body := postProjectionsOf(t, s, projectionsReq{Action: "override", RunFile: run, Set: map[string]any{"scenarios.interest": "scenarios/up_interest.yaml"}})
	if code != 200 {
		t.Fatalf("override: %d %s", code, body)
	}
	own := filepath.Join(model, "projections", "p5.projection.yaml")
	raw, err := os.ReadFile(own)
	if err != nil {
		t.Fatalf("no own projection file: %v", err)
	}
	if !strings.Contains(string(raw), "extends: ../projection.yaml") || !strings.Contains(string(raw), "scenarios:\n  interest: ../scenarios/up_interest.yaml") {
		t.Errorf("own projection file:\n%s", raw)
	}
	set, err := projection.LoadSettings(own)
	if err != nil {
		t.Fatal(err)
	}
	up, base, index := filepath.Join(model, "scenarios", "up_interest.yaml"), filepath.Join(model, "scenarios", "base_interest.yaml"), filepath.Join(model, "scenarios", "index_scenarios.yaml")
	if set.InterestRates == nil || set.InterestRates.LayoutFile != up || set.IndexLevels == nil || set.IndexLevels.LayoutFile != index {
		t.Errorf("settings read from the own file: %+v %+v", set.InterestRates, set.IndexLevels)
	}

	for _, c := range []struct {
		name          string
		interest, set string
		own           bool
		shared        []string
	}{
		{"run", base, "base", false, []string{"p2", "p3", "p4"}}, // the model's own projection (run.yaml)
		{"p2", base, "base", false, []string{"p3", "p4", "run"}}, // inherits, no own file
		{"p3", base, "base", false, []string{"p2", "p4", "run"}}, // inherits, own file with a date
		{"p5", up, "up", true, []string{}},
	} {
		r := rowOf(t, resp, c.name)
		if r.InterestFile != c.interest || r.InterestSet != c.set || r.IndexFile != index || r.IndexSet != "index_scenarios" || r.OwnScenarios != c.own {
			t.Errorf("%s: interest %q (%q), index %q (%q), own %v", c.name, r.InterestFile, r.InterestSet, r.IndexFile, r.IndexSet, r.OwnScenarios)
		}
		got := slices.Sorted(slices.Values(resp.SharedWith[r.RunFile]))
		if !slices.Equal(got, c.shared) {
			t.Errorf("%s shared with %v, want %v", c.name, got, c.shared)
		}
	}

	// The scenarios to run are the run file's, not an override key.
	if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "override", RunFile: run, Set: map[string]any{"scenarios.run": "1-3"}}); code == 200 || !strings.Contains(body, "is not a key a projection sets for itself") {
		t.Errorf("an override of scenarios.run: %d %s", code, body)
	}

	// Both sets reverted: the own file stays, with its dates.
	postProjectionsOf(t, s, projectionsReq{Action: "override", RunFile: run, Set: map[string]any{"scenarios.index": "scenarios/index_scenarios.yaml"}})
	if raw, _ := os.ReadFile(own); !strings.Contains(string(raw), "  index: ../scenarios/index_scenarios.yaml") {
		t.Errorf("index not set:\n%s", raw)
	}
	code, resp, body = postProjectionsOf(t, s, projectionsReq{Action: "override", RunFile: run, Unset: []string{"scenarios.interest", "scenarios.index"}})
	if code != 200 {
		t.Fatalf("revert: %d %s", code, body)
	}
	if raw, _ := os.ReadFile(own); strings.Contains(string(raw), "scenarios") || !strings.Contains(string(raw), "extends: ../projection.yaml") {
		t.Errorf("the own file after revert:\n%s", raw)
	}
	if p5 := rowOf(t, resp, "p5"); p5.ProjectionFile != own || p5.OwnScenarios || p5.InterestFile != base {
		t.Errorf("p5 after revert: %+v", p5)
	}

	// On an own file that sets a date too, the scenarios block goes and the date stays.
	p3 := filepath.Join(model, "projections", "p3.yaml")
	postProjectionsOf(t, s, projectionsReq{Action: "override", RunFile: p3, Set: map[string]any{"scenarios.index": "scenarios/index_scenarios.yaml"}})
	postProjectionsOf(t, s, projectionsReq{Action: "override", RunFile: p3, Unset: []string{"scenarios.index"}})
	if raw, _ := os.ReadFile(filepath.Join(model, "projections", "p3.projection.yaml")); string(raw) != "extends: ../projection.yaml\nvaluation_date: 2027-01-31\n" {
		t.Errorf("p3's own file after revert:\n%s", raw)
	}
}

// scenarioChoices reads the current projection's sets and the scenarios it
// runs: the run file's, else the chain's, else 1.
func TestScenarioChoicesPerProjection(t *testing.T) {
	s, model := scenariosModel(t)
	c := s.scenarioChoices()
	if c["interest_set"] != "base" || c["index_set"] != "index_scenarios" || c["run"] != "1" || c["run_own"] != false || c["interest_count"] != 3 {
		t.Errorf("the model's own projection: %v", c)
	}
	s.prefs.RunFile = filepath.Join(model, "projections", "p3.yaml")
	if c := s.scenarioChoices(); c["run"] != "1-3" || c["run_own"] != true {
		t.Errorf("p3 (run file scenarios 1-3): %v", c)
	}
	proj := filepath.Join(model, "projection.yaml")
	raw, _ := os.ReadFile(proj)
	os.WriteFile(proj, append(raw, "  run: 2\n"...), 0o644)
	s.prefs.RunFile = filepath.Join(model, "projections", "p2.yaml")
	if c := s.scenarioChoices(); c["run"] != "2" || c["run_own"] != false {
		t.Errorf("p2 (the model's scenarios.run): %v", c)
	}
}

func TestSetName(t *testing.T) {
	for in, want := range map[string]string{
		"bma_sba_2026q3_interest.yaml": "bma_sba_2026q3",
		"plan.yaml":                    "plan",
		"x_index.yaml":                 "x",
		"/m/scenarios/out/bma_sba_2026q3_interest.yaml": "bma_sba_2026q3",
		"scenarios/out/airg_index.yaml":                 "airg",
		"_interest.yaml":                                "_interest",
		"":                                              "",
	} {
		if got := setName(in); got != want {
			t.Errorf("setName(%q) = %q, want %q", in, got, want)
		}
	}
}

// With every projection removed the model stays open: the Liabilities
// pages read it (modelPath, the run-file read's projection) though no run
// file exists, also when the model file is not called projection.yaml; a
// sensitivities file made then names no run file; OpenModel opens a model
// with no run.yaml, on its first projection or on none.
func TestNoProjectionsKeepsModel(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	dir := filepath.Join(root, "m")
	os.MkdirAll(dir, 0o755)
	model := filepath.Join(dir, "deal.yaml")
	os.WriteFile(model, []byte("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n  - {name: fda, product: fda, inforce: a.csv, inforce_layout: l.yaml, assumptions: f.yaml}\n"), 0o644)
	run := filepath.Join(dir, "run.yaml")
	os.WriteFile(run, []byte("projection: deal.yaml\nout: ../output\n"), 0o644)
	s := &Server{prefs: prefs{RunFile: run}}
	if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "remove", RunFile: run}); code != 200 {
		t.Fatalf("remove: %d %s", code, body)
	}
	if got := s.modelPath(); got != model {
		t.Errorf("model with no projection: %q, want %q", got, model)
	}
	resp, err := s.runFileFor("", "")
	if err != nil || resp.Exists || resolve(filepath.Dir(resp.Path), resp.Run.Projection) != model {
		t.Errorf("run-file read with no projection: %+v %v", resp, err)
	}
	if err := s.pointRunFile(filepath.Join(dir, "sensitivities.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.prefs.RunFile); !os.IsNotExist(err) {
		t.Errorf("a sensitivities file wrote the place-holder run file: %v", err)
	}

	// Opened afresh: none, then the first projection.
	s2 := &Server{}
	s2.OpenModel(model)
	if s2.modelPath() != model || len(s2.projections().Projections) != 0 {
		t.Errorf("OpenModel with no projection: model %q, %+v", s2.modelPath(), s2.projections().Projections)
	}
	os.MkdirAll(filepath.Join(dir, "projections"), 0o755)
	p1 := filepath.Join(dir, "projections", "life.yaml")
	os.WriteFile(p1, []byte("projection: ../deal.yaml\nout: ../../output/life\n"), 0o644)
	s3 := &Server{}
	s3.OpenModel(model)
	if s3.prefs.RunFile != p1 {
		t.Errorf("OpenModel's current: %q, want %q", s3.prefs.RunFile, p1)
	}
}

// A projection's own scenario set saved to a file that does not load is
// saved, and what keeps it from loading listed (ACT-425).
func TestProjectionOverrideListsErrors(t *testing.T) {
	s, model := scenariosModel(t)
	if code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "create", Name: "p5"}); code != 200 {
		t.Fatalf("create: %d %s", code, body)
	}
	run := filepath.Join(model, "projections", "p5.yaml")
	set := projectionsReq{Action: "override", RunFile: run, Set: map[string]any{"scenarios.interest": "scenarios/up_interest.yaml"}}
	if code, resp, body := postProjectionsOf(t, s, set); code != 200 || len(resp.Errors) > 0 {
		t.Fatalf("a projection that loads: %d %q %s", code, resp.Errors, body)
	}
	proj := filepath.Join(model, "projections", "p5.projection.yaml")
	raw, _ := os.ReadFile(proj)
	if err := os.WriteFile(proj, regexp.MustCompile(`(?m)^time_step:.*$`).ReplaceAll(raw, []byte("time_step: weekly")), 0o644); err != nil {
		t.Fatal(err)
	}
	set.Set = map[string]any{"scenarios.interest": "scenarios/base_interest.yaml"}
	code, resp, body := postProjectionsOf(t, s, set)
	if code != 200 || len(resp.Errors) != 1 || !strings.Contains(resp.Errors[0], "weekly") {
		t.Errorf("a projection that does not load: %d %q %s", code, resp.Errors, body)
	}
	if text := read(t, proj); !strings.Contains(text, "base_interest.yaml") {
		t.Errorf("not saved:\n%s", text)
	}
}
