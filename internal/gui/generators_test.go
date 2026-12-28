package gui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

// genFolder is a scenarios folder with the generator test configs.
func genFolder(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "scenarios")
	os.MkdirAll(dir, 0o755)
	for _, f := range []string{"forward.yaml", "airg.yaml", "ust20_history.csv", "ny7_shape.yaml", "ny7_shape.config.yaml"} {
		raw, err := os.ReadFile(filepath.Join("../../testdata/generate", f))
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, f), raw, 0o644)
	}
	os.WriteFile(filepath.Join(dir, "not_a_generator.yaml"), []byte("treaties: []\n"), 0o644)
	return dir
}

func decodeJSON(t *testing.T, raw []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
}

func TestListGenerators(t *testing.T) {
	s, _, _ := runServer(t)
	dir := genFolder(t)
	rec := s.call("GET", "/api/generators?dir="+dir, nil)
	var out struct {
		Configs    []genConfig         `json:"configs"`
		Generators []map[string]string `json:"generators"`
	}
	decodeJSON(t, rec.Body.Bytes(), &out)
	var names []string
	for _, c := range out.Configs {
		names = append(names, c.Name+":"+c.Generator)
		if c.Error != "" {
			t.Errorf("%s: %s", c.Name, c.Error)
		}
	}
	if strings.Join(names, " ") != "airg.yaml:airg forward.yaml:forward ny7_shape.config.yaml:deterministic" {
		t.Errorf("configs %v", names)
	}
	// Both models offer NY7. The SBA set remains available only when
	// reporting is enabled.
	var offered []string
	for _, g := range out.Generators {
		offered = append(offered, g["name"])
		if g["name"] == "ny7" && !strings.Contains(g["about"], yamlx.UnvettedNote) {
			t.Errorf("NY7 description lacks the unvetted note: %q", g["about"])
		}
		if g["label"] == "" {
			t.Errorf("generator %s has no label", g["name"])
		}
	}
	if got := strings.Join(offered, " "); got != "airg deterministic forward ny7" {
		t.Errorf("generators offered %q", got)
	}
	if !strings.Contains(out.Generators[0]["about"], "GOES") {
		t.Errorf("the AIRG's description lacks its status: %q", out.Generators[0]["about"])
	}
}

func TestListGeneratorsReportingGate(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "projection", true: "reporting"}[enabled], func(t *testing.T) {
			var s *Server
			if enabled {
				s, _ = reportingServer(t)
			} else {
				var run string
				s, run, _ = runServer(t)
				s.OpenRunFile(run)
			}
			dir := genFolder(t)
			var out struct {
				Generators []map[string]string `json:"generators"`
			}
			decodeJSON(t, s.call("GET", "/api/generators?dir="+dir, nil).Body.Bytes(), &out)
			var names []string
			for _, g := range out.Generators {
				names = append(names, g["name"])
				if g["label"] == "" || g["about"] == "" {
					t.Fatalf("incomplete generator choice: %v", g)
				}
			}
			want := "airg deterministic forward ny7"
			if enabled {
				want = "airg bma_sba deterministic forward ny7"
			}
			if got := strings.Join(names, " "); got != want {
				t.Fatalf("generators offered %q, want %q", got, want)
			}
		})
	}
}

func waitGenerated(t *testing.T, s *Server) map[string]any {
	t.Helper()
	for i := 0; i < 400; i++ {
		var st map[string]any
		decodeJSON(t, s.call("GET", "/api/generate/status", nil).Body.Bytes(), &st)
		if st["running"] == false {
			return st
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("the generation did not finish")
	return nil
}

func TestGenerateInBackground(t *testing.T) {
	s, _, _ := runServer(t)
	dir := genFolder(t)
	path := filepath.Join(dir, "forward.yaml")
	var dry struct {
		OK   bool    `json:"ok"`
		Plan genPlan `json:"plan"`
	}
	decodeJSON(t, s.call("POST", "/api/generate", map[string]any{"path": path, "dry": true}).Body.Bytes(), &dry)
	if !dry.OK || dry.Plan.Scenarios != 3 || len(dry.Plan.Tenors) != 10 || dry.Plan.EstimatedBytes <= 0 {
		t.Fatalf("plan %+v", dry)
	}
	if _, err := os.Stat(filepath.Join(dir, "out")); err == nil {
		t.Fatal("a dry request wrote files")
	}
	rec := s.call("POST", "/api/generate", map[string]any{"path": path})
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	st := waitGenerated(t, s)
	sum, _ := st["summary"].(map[string]any)
	if st["error"] != "" || sum == nil || sum["scenarios"].(float64) != 3 || st["done"].(float64) != 3 {
		t.Fatalf("status %v", st)
	}
	if _, err := os.Stat(sum["interest"].(string)); err != nil {
		t.Error(err)
	}
}

func TestGenerateBadConfig(t *testing.T) {
	s, _, _ := runServer(t)
	dir := genFolder(t)
	path := filepath.Join(dir, "bad.yaml")
	os.WriteFile(path, []byte("generator: forward\nseed: 3\nmonths: 12\nvaluation_date: 2026-01-31\nstarting_curve: {values: {1y: 0.04}}\noutput: {interest: x.yaml}\n"), 0o644)
	var out struct {
		OK     bool     `json:"ok"`
		Errors []string `json:"errors"`
	}
	decodeJSON(t, s.call("POST", "/api/generate", map[string]any{"path": path}).Body.Bytes(), &out)
	if out.OK || len(out.Errors) == 0 || !strings.Contains(strings.Join(out.Errors, "\n"), "seed is for generator airg") {
		t.Errorf("answer %+v", out)
	}
}

// One generation at a time: a second request while one runs is refused.
func TestGenerateOneAtATime(t *testing.T) {
	s, _, _ := runServer(t)
	dir := genFolder(t)
	release := make(chan struct{})
	old := runGenerate
	runGenerate = func(ctx context.Context, c *generate.Config, o generate.Options) (generate.Summary, error) {
		<-release
		return generate.Summary{}, context.Canceled
	}
	t.Cleanup(func() { runGenerate = old })
	path := filepath.Join(dir, "forward.yaml")
	if rec := s.call("POST", "/api/generate", map[string]any{"path": path}); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if !s.busy() {
		t.Error("the app is not busy while a generation runs")
	}
	if rec := s.call("POST", "/api/generate", map[string]any{"path": path}); rec.Code != 409 {
		t.Errorf("a second generation: %d %s", rec.Code, rec.Body)
	}
	close(release)
	st := waitGenerated(t, s)
	if !strings.Contains(st["error"].(string), "stopped") {
		t.Errorf("status %v", st)
	}
}

// A config saved from the page's values loads, and reads back the same.
func TestGeneratorDocRoundTrip(t *testing.T) {
	s, _, _ := runServer(t)
	dir := genFolder(t)
	for _, name := range []string{"airg.yaml", "forward.yaml", "ny7_shape.config.yaml"} {
		src := filepath.Join(dir, name)
		var doc docResp
		decodeJSON(t, s.call("GET", "/api/doc?kind=generator&path="+src, nil).Body.Bytes(), &doc)
		if len(doc.Errors) > 0 {
			t.Fatalf("%s: %v", name, doc.Errors)
		}
		dst := filepath.Join(dir, "copy_"+name)
		var r struct {
			Saved  bool     `json:"saved"`
			OK     bool     `json:"ok"`
			Errors []string `json:"errors"`
		}
		decodeJSON(t, s.call("POST", "/api/doc", map[string]any{"kind": "generator", "path": dst, "values": doc.Values, "rewrite": true}).Body.Bytes(), &r)
		if !r.Saved || !r.OK {
			raw, _ := os.ReadFile(dst)
			t.Fatalf("%s: saved %v ok %v %v\n%s", name, r.Saved, r.OK, r.Errors, raw)
		}
		a, _ := generate.Load(src)
		b, _ := generate.Load(dst)
		a.Path, b.Path = "", ""
		ja, _ := json.Marshal(a)
		jb, _ := json.Marshal(b)
		if string(ja) != string(jb) {
			t.Errorf("%s: the copy reads differently:\n%s\n%s", name, ja, jb)
		}
	}
}

// A GOES import that imports nothing (no file named; a file with no date in
// its name and none typed) answers its one plain line and starts nothing;
// one that imports says the start date, where it came from and, for the
// stochastic set, what is assumed of the layout (OT1e, US1a defect 2).
func TestGenerateGOESPlan(t *testing.T) {
	s, _, _ := runServer(t)
	dir := genFolder(t)
	csv, err := os.ReadFile("../../testdata/generate/goes_stochastic_20261130.csv")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "goes_stochastic_20261130.csv"), csv, 0o644)
	os.WriteFile(filepath.Join(dir, "undated.csv"), csv, 0o644)
	plan := func(name, text string, dry bool) genPlan {
		t.Helper()
		path := filepath.Join(dir, name)
		os.WriteFile(path, []byte(text), 0o644)
		var out struct {
			OK   bool    `json:"ok"`
			Plan genPlan `json:"plan"`
		}
		body := map[string]any{"path": path}
		if dry {
			body["dry"] = true
		}
		decodeJSON(t, s.call("POST", "/api/generate", body).Body.Bytes(), &out)
		if !out.OK {
			t.Fatalf("%s: not ok", name)
		}
		return out.Plan
	}
	for _, dry := range []bool{true, false} {
		p := plan("blank.yaml", "generator: goes_import\noutput: {interest: out/blank.yaml}\n", dry)
		if !p.Nothing || p.Note != generate.GOESNoFile || p.Scenarios != 0 {
			t.Errorf("a blank file (dry %v): %+v", dry, p)
		}
		p = plan("undated.yaml", "generator: goes_import\nfile: undated.csv\noutput: {interest: out/undated.yaml}\n", dry)
		if want := "The GOES file undated.csv has no date in its name (such as 20261031) and no start date is typed, so nothing is imported or written."; !p.Nothing || p.Note != want {
			t.Errorf("no start date (dry %v): %+v", dry, p)
		}
	}
	// Nothing was started or written, and no summary offers a set to use.
	var st map[string]any
	decodeJSON(t, s.call("GET", "/api/generate/status", nil).Body.Bytes(), &st)
	if st["running"] != false || st["summary"] != nil {
		t.Errorf("status after a config that imports nothing: %v", st)
	}
	if _, err := os.Stat(filepath.Join(dir, "out")); err == nil {
		t.Error("a config that imports nothing wrote files")
	}
	p := plan("named.yaml", "generator: goes_import\nfile: goes_stochastic_20261130.csv\noutput: {interest: out/named.yaml}\n", true)
	if p.Nothing || p.Scenarios != 3 || len(p.Tenors) != 33 || p.StartNote != "The scenarios start on 30 Nov 2026, the date in the file's name." ||
		p.Assumed != "The GOES exclusion-test file's layout is checked against a published sample; the stochastic file is assumed to have the same columns." {
		t.Errorf("the stochastic set's plan: %+v", p)
	}
	raw, _ := os.ReadFile("../../testdata/generate/goes_exclusion_test_20261130.csv")
	os.WriteFile(filepath.Join(dir, "sert.csv"), raw, 0o644)
	p = plan("typed.yaml", "generator: goes_import\nfile: sert.csv\nvaluation_date: 2026-10-31\nset: exclusion_test\noutput: {interest: out/typed.yaml}\n", true)
	if p.Nothing || p.Scenarios != 16 || p.StartNote != "The scenarios start on 31 Oct 2026, the start date typed." || p.Assumed != "" {
		t.Errorf("a typed start date on the exclusion-test set: %+v", p)
	}
}

func TestSnapshotGeneratorHelp(t *testing.T) {
	help := marketMeta["shock_sets"].Help
	for _, want := range []string{"ny7 and bma_sba include built-in definitions", "override", "definition"} {
		if !strings.Contains(help, want) {
			t.Fatalf("shock set help lacks %q: %s", want, help)
		}
	}
}
