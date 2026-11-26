package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// removeModel writes a model folder: lines a (its own assumptions a.yaml,
// its treaties treaty.yaml, which b shares), b and c; run.yaml on every
// line with the sensitivities file sens.yaml, projections/p2.yaml on a and
// b; s1 changes a and b, s2 a_nb (a's new business) and the financials;
// two layouts, one used; a generator config. The server's current run
// file is run.yaml.
func removeModel(t *testing.T, extra map[string]string) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	model := filepath.Join(root, "model")
	files := map[string]string{
		"projection.yaml": `# The model.
valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - {name: a, product: fda, inforce: a.csv, inforce_layout: inforce/used.yaml, assumptions: a.yaml, reinsurance: treaty.yaml, new_business: plan.yaml}
  - {name: b, product: spia, inforce: b.csv, inforce_layout: inforce/used.yaml, assumptions: b.yaml, reinsurance: treaty.yaml}
  - {name: c, product: term, inforce: c.csv, inforce_layout: inforce/used.yaml, assumptions: c.yaml}
`,
		"run.yaml":            "# The model's own run.\nprojection: projection.yaml\nreserves: none\nout: ../output\nlines: []\nsensitivities: sens.yaml\n",
		"projections/p2.yaml": "projection: ../projection.yaml\nlines: [a, b]\nout: ../../output/p2\n",
		"sens.yaml": `format_version: 2

sensitivities:
  - name: s1
    # a comment kept
    lines:
      a: sens/a_s1.yaml
      b: sens/b_s1.yaml
  - name: s2
    lines:
      a_nb: {new_business: sens/nb.yaml}
    financials: sens/fin.yaml
`,
		"a.yaml":                      "basis_name: a\n",
		"b.yaml":                      "basis_name: b\n",
		"c.yaml":                      "basis_name: c\n",
		"treaty.yaml":                 "treaties: []\n",
		"a.csv":                       "x\n",
		"inforce/used.yaml":           "name: used\n",
		"inforce/free.yaml":           "name: free\n",
		"scenarios/gen.yaml":          "generator: forward\nstarting_curve: {}\noutput: {interest: gen_interest.yaml}\n",
		"scenarios/gen_interest.yaml": "x: 1\n",
	}
	for k, v := range extra {
		files[k] = v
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

// postRemove posts a removal; code is the answer's status.
func postRemove(t *testing.T, s *Server, req removeReq) (int, removePlan, string) {
	t.Helper()
	body, _ := json.Marshal(req)
	rec := httptest.NewRecorder()
	handle(s.remove)(rec, httptest.NewRequest("POST", "/api/remove", bytes.NewReader(body)))
	var plan removePlan
	json.Unmarshal(rec.Body.Bytes(), &plan)
	return rec.Code, plan, rec.Body.String()
}

func read(t *testing.T, p string) string {
	t.Helper()
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// snapshot reads every file under dir.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out[p] = read(t, p)
		}
		return nil
	})
	return out
}

// Removing a line: the dry run lists the projections and sensitivities it
// is removed from and its own assumptions file as deletable (not the
// treaties b shares); done with the box unticked, it leaves the model, the
// projection listing it and the sensitivities file without it (and its
// _nb), comments kept, and deletes nothing.
func TestRemoveLine(t *testing.T) {
	s, model := removeModel(t, nil)
	code, plan, body := postRemove(t, s, removeReq{Kind: "line", Name: "a", Dry: true})
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if !slices.Equal(plan.Projections, []string{"p2"}) || !slices.Equal(plan.Sensitivities, []string{"s1", "s2"}) || len(plan.Refused) != 0 {
		t.Errorf("plan %+v", plan)
	}
	if !slices.Equal(plan.Deletable, []string{filepath.Join(model, "a.yaml")}) {
		t.Errorf("deletable %v, want a.yaml only", plan.Deletable)
	}
	run := read(t, filepath.Join(model, "run.yaml"))
	code, plan, body = postRemove(t, s, removeReq{Kind: "line", Name: "a"})
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	proj := read(t, filepath.Join(model, "projection.yaml"))
	if strings.Contains(proj, "name: a,") || !strings.Contains(proj, "name: b") || !strings.Contains(proj, "# The model.") {
		t.Errorf("model after:\n%s", proj)
	}
	if lines, _ := projectionLines(filepath.Join(model, "projection.yaml")); len(lines) != 2 {
		t.Errorf("lines %+v", lines)
	}
	if rf, err := runner.LoadRunFile(filepath.Join(model, "projections", "p2.yaml")); err != nil || !slices.Equal(rf.Lines, []string{"b"}) {
		t.Errorf("p2 lines %v (%v)", rf.Lines, err)
	}
	if read(t, filepath.Join(model, "run.yaml")) != run {
		t.Error("run.yaml (every line) was changed")
	}
	sens := read(t, filepath.Join(model, "sens.yaml"))
	got, err := runner.LoadSensitivities(filepath.Join(model, "sens.yaml"))
	if err != nil || len(got) != 2 || !slices.Equal(got[0].LineOrder, []string{"b"}) || len(got[1].LineOrder) != 0 || got[1].Financials == "" {
		t.Errorf("sensitivities %+v (%v):\n%s", got, err, sens)
	}
	if !strings.Contains(sens, "# a comment kept") {
		t.Errorf("the comment went:\n%s", sens)
	}
	for _, f := range []string{"a.yaml", "treaty.yaml", "a.csv"} {
		if _, err := os.Stat(filepath.Join(model, f)); err != nil {
			t.Errorf("%s deleted with the box unticked", f)
		}
	}
	want := []string{filepath.Join(model, "projection.yaml"), filepath.Join(model, "projections", "p2.yaml"), filepath.Join(model, "sens.yaml")}
	if !slices.Equal(plan.Changed, want) {
		t.Errorf("changed %v, want %v", plan.Changed, want)
	}
}

// With the box ticked, the line's own files go; the treaties b shares,
// and the in-force data, stay.
func TestRemoveLineDeletesItsFiles(t *testing.T) {
	s, model := removeModel(t, nil)
	code, _, body := postRemove(t, s, removeReq{Kind: "line", Name: "a", DeleteFiles: []string{filepath.Join(model, "a.yaml")}})
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(model, "a.yaml")); err == nil {
		t.Error("a.yaml kept")
	}
	for _, f := range []string{"treaty.yaml", "a.csv", "inforce/used.yaml"} {
		if _, err := os.Stat(filepath.Join(model, f)); err != nil {
			t.Errorf("%s deleted", f)
		}
	}
}

// A file another line's assumptions extend is not deletable.
func TestRemoveLineKeepsExtendedFile(t *testing.T) {
	s, model := removeModel(t, map[string]string{"c.yaml": "extends: a.yaml\nbasis_name: c\n"})
	_, plan, _ := postRemove(t, s, removeReq{Kind: "line", Name: "a", Dry: true})
	if len(plan.Deletable) != 0 {
		t.Errorf("deletable %v: c.yaml extends a.yaml", plan.Deletable)
	}
	_, plan, _ = postRemove(t, s, removeReq{Kind: "line", Name: "c", Dry: true})
	if !slices.Equal(plan.Deletable, []string{filepath.Join(model, "c.yaml")}) {
		t.Errorf("deletable %v, want c.yaml", plan.Deletable)
	}
}

// A path the plan does not list as deletable is refused, and nothing is
// changed.
func TestRemoveRefusesUnlistedPath(t *testing.T) {
	s, model := removeModel(t, nil)
	before := snapshot(t, model)
	for _, p := range []string{filepath.Join(model, "treaty.yaml"), filepath.Join(model, "a.csv"), filepath.Join(model, "..", "elsewhere.yaml")} {
		code, _, body := postRemove(t, s, removeReq{Kind: "line", Name: "a", DeleteFiles: []string{p}})
		if code != 400 || !strings.Contains(body, "not a file this removal may delete") {
			t.Errorf("%s: %d %s", p, code, body)
		}
	}
	if after := snapshot(t, model); len(after) != len(before) {
		t.Fatalf("files changed")
	} else {
		for p, text := range before {
			if after[p] != text {
				t.Errorf("%s changed", p)
			}
		}
	}
}

// A projection running only the line refuses its removal (an empty list
// would run every line), naming it; so does a sensitivity changing only
// it, and a run in progress.
func TestRemoveLineRefused(t *testing.T) {
	s, model := removeModel(t, map[string]string{"projections/p3.yaml": "projection: ../projection.yaml\nlines: [c]\nout: ../../output/p3\n",
		"sens.yaml": "sensitivities:\n  - name: only_c\n    lines:\n      c: sens/c.yaml\n"})
	before := snapshot(t, model)
	_, plan, _ := postRemove(t, s, removeReq{Kind: "line", Name: "c", Dry: true})
	if len(plan.Refused) != 2 || !strings.Contains(plan.Refused[0], "p3") || !strings.Contains(plan.Refused[1], "only_c") {
		t.Errorf("refused %q", plan.Refused)
	}
	code, _, body := postRemove(t, s, removeReq{Kind: "line", Name: "c"})
	if code != 409 {
		t.Errorf("%d %s", code, body)
	}
	for p, text := range before {
		if read(t, p) != text {
			t.Errorf("%s changed", p)
		}
	}
	s.run.running = true
	_, plan, _ = postRemove(t, s, removeReq{Kind: "line", Name: "b", Dry: true})
	if len(plan.Refused) != 1 || !strings.Contains(plan.Refused[0], "run is in progress") {
		t.Errorf("during a run: %q", plan.Refused)
	}
}

// Unassigning an in-force file clears the line's inforce and
// inforce_layout and keeps it out of the runs: the run on every line names
// the others, the one listing it drops it; the data file stays.
func TestRemoveInforce(t *testing.T) {
	s, model := removeModel(t, nil)
	code, plan, body := postRemove(t, s, removeReq{Kind: "inforce", Name: "a"})
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	lines, _ := projectionLines(filepath.Join(model, "projection.yaml"))
	if len(lines) != 3 || lines[0].Inforce != "" || lines[0].InforceLayout != "" || lines[0].Assumptions != "a.yaml" || lines[1].Inforce != "b.csv" {
		t.Errorf("lines %+v", lines)
	}
	for f, want := range map[string][]string{"run.yaml": {"b", "c"}, "projections/p2.yaml": {"b"}} {
		if rf, _ := runner.LoadRunFile(filepath.Join(model, f)); !slices.Equal(rf.Lines, want) {
			t.Errorf("%s lines %v, want %v", f, rf.Lines, want)
		}
	}
	if !strings.Contains(read(t, filepath.Join(model, "run.yaml")), "# The model's own run.") {
		t.Error("run.yaml lost its comment")
	}
	if _, err := os.Stat(filepath.Join(model, "a.csv")); err != nil {
		t.Error("the in-force file was deleted")
	}
	if len(plan.Deletable) != 0 {
		t.Errorf("deletable %v", plan.Deletable)
	}
}

// A generator config goes, what it generated stays; a file that is not a
// generator config is refused.
func TestRemoveGenerator(t *testing.T) {
	s, model := removeModel(t, nil)
	gen := filepath.Join(model, "scenarios", "gen.yaml")
	code, _, body := postRemove(t, s, removeReq{Kind: "generator", Path: gen})
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if _, err := os.Stat(gen); err == nil {
		t.Error("the config is still there")
	}
	if _, err := os.Stat(filepath.Join(model, "scenarios", "gen_interest.yaml")); err != nil {
		t.Error("its output was deleted")
	}
	code, _, _ = postRemove(t, s, removeReq{Kind: "generator", Path: filepath.Join(model, "a.yaml")})
	if code != 400 {
		t.Errorf("a.yaml as a generator: %d", code)
	}
}

// A layout no line uses goes; a used one is refused, naming its lines.
func TestRemoveLayout(t *testing.T) {
	s, model := removeModel(t, nil)
	_, plan, _ := postRemove(t, s, removeReq{Kind: "layout", Path: filepath.Join(model, "inforce", "used.yaml"), Dry: true})
	if len(plan.Refused) != 1 || !strings.Contains(plan.Refused[0], "a, b, c") {
		t.Errorf("used layout: %q", plan.Refused)
	}
	if code, _, _ := postRemove(t, s, removeReq{Kind: "layout", Path: filepath.Join(model, "inforce", "used.yaml")}); code != 409 {
		t.Errorf("used layout removed: %d", code)
	}
	free := filepath.Join(model, "inforce", "free.yaml")
	if code, _, body := postRemove(t, s, removeReq{Kind: "layout", Path: free}); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if _, err := os.Stat(free); err == nil {
		t.Error("free.yaml kept")
	}
	if code, _, _ := postRemove(t, s, removeReq{Kind: "layout", Path: filepath.Join(model, "a.csv")}); code != 400 {
		t.Errorf("a.csv as a layout: %d", code)
	}
}

// dropSensitivityLines keeps the other entries, a mapping entry's lines
// with it, and comments; a lines: left empty goes.
func TestDropSensitivityLines(t *testing.T) {
	in := "sensitivities:\n  - name: x\n    lines:\n      a: f.yaml\n      a_nb:\n        new_business: p.yaml\n      # note\n      b: g.yaml\n    financials: h.yaml\n  - name: y\n    lines:\n      a: f.yaml\n    all_lines: z.yaml\n"
	out, err := dropSensitivityLines([]byte(in), func(l string) bool { return l == "a" || l == "a_nb" })
	want := "sensitivities:\n  - name: x\n    lines:\n      # note\n      b: g.yaml\n    financials: h.yaml\n  - name: y\n    all_lines: z.yaml\n"
	if err != nil || string(out) != want {
		t.Errorf("got (%v)\n%s\nwant\n%s", err, out, want)
	}
}
