package gui

import (
	"context"
	"encoding/json"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/goccy/go-yaml"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func reportingServer(t *testing.T) (*Server, string) {
	t.Helper()
	return reportingServerOn(t, "thin_slice")
}

// reportingServerOn is a server on a copy of the reporting fixture
// testdata/reporting/<fixture>.
func reportingServerOn(t *testing.T, fixture string) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	repo, _ := filepath.Abs("../..")
	for _, dir := range []string{"regimes", "testdata/reporting/" + fixture, "tables"} {
		if err := os.CopyFS(filepath.Join(root, dir), os.DirFS(filepath.Join(repo, dir))); err != nil {
			t.Fatal(err)
		}
	}
	model := filepath.Join(root, "testdata/reporting/"+fixture+"/projection.yaml")
	run := filepath.Join(root, "run.yaml")
	if err := os.WriteFile(run, []byte("projection: testdata/reporting/"+fixture+"/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s, err := New(run, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.OpenRunFile(run)
	return s, model
}

// newTestPeriod makes the fixture valuation's close at date (prior "none"
// for a first close), its files bound, as the old New period route did:
// the route went with Home's Reporting section (VP3c); the period page's
// read-backs it serves stay.
func newTestPeriod(t *testing.T, s *Server, date, prior string, files map[string][]string) *period.Period {
	t.Helper()
	f, _, err := s.reportingFolder("", nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.New(period.Model{Projection: s.modelPath(), Files: files}, date, prior)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func reportingOK(t *testing.T, s *Server, method, path string, body any) map[string]any {
	t.Helper()
	r := s.call(method, path, body)
	if r.Code != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, path, r.Code, r.Body)
	}
	var v map[string]any
	if err := json.Unmarshal(r.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// reportingGenericPVControl selects the generic PV default on the copied plan
// for transport/session/executor controls, independently of EBS financial tests.
func reportingGenericPVControl(t *testing.T, s *Server) {
	t.Helper()
	_, standing, err := s.reportingFolder("", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, basis := range standing.Bases {
		file := filepath.Join(basis, "plan.yaml")
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var document map[string]any
		if err := yaml.Unmarshal(raw, &document); err != nil {
			t.Fatal(err)
		}
		removed := false
		for _, value := range document["steps"].([]any) {
			step := value.(map[string]any)
			if args, ok := step["args"].(map[string]any); ok {
				if _, present := args["cashflow_sign"]; present {
					removed = true
				}
				delete(args, "cashflow_sign")
				delete(args, "path_timing")
			}
		}
		if !removed {
			t.Fatal("generic control did not locate explicit EBS sign opt-in")
		}
		encoded, err := yaml.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, append([]byte("# "+yamlx.UnvettedNote+"\n"), encoded...), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

// closeResults is a close's results as the engine reads them back
// (period.ReadResults), decoded as the pages read JSON.
func closeResults(t *testing.T, s *Server, p *period.Period) map[string]any {
	t.Helper()
	bases, err := p.ReadResults(s.reportingReadbackOptions())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"bases": bases})
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestReportingAPILifecycle(t *testing.T) {
	s, model := reportingServer(t)
	// This is an HTTP/session/comment/job lifecycle control using the generic
	// PV default. Genuine original EBS financial lifecycles are independently
	// covered by the natural-input browser and period acceptance tests.
	reportingGenericPVControl(t, s)
	market := filepath.Join(filepath.Dir(model), "reporting", "market.yaml")
	newTestPeriod(t, s, "2026-01-31", "none", map[string][]string{"market": {market}})
	f, _, err := s.reportingFolder("", nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if draft, err := p.SignAction(); err != nil || draft.Available {
		t.Fatalf("draft must wait for its first run before sign-off: %+v %v", draft, err)
	}
	if resp := s.call("POST", "/api/reporting/periods/2026-01-31/sign", map[string]string{"by": "too early"}); resp.Code != 400 {
		t.Fatalf("draft sign allowed: %d", resp.Code)
	}
	s.reportingJobInBackground(context.Background(), func() {}, func(ctx context.Context) error { _, err := p.Run(ctx); return err })
	result := closeResults(t, s, p)
	basis := result["bases"].([]any)[0].(map[string]any)
	if basis["unvetted"] != true {
		t.Fatal("basis lost unvetted marker")
	}
	waterfall := basis["waterfall"].([]any)
	if len(waterfall) == 0 {
		t.Fatal("no waterfall")
	}
	inspection, err := p.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	var expected []string
	var totalStep string
	for _, step := range inspection.Plans[0].Steps {
		if step.Compose != nil && step.Compose.Level == "block" && step.Compose.Fn == "sum" {
			expected, totalStep = step.Of, step.ID
		}
	}
	for _, group := range waterfall {
		g := group.(map[string]any)
		components := g["components"].([]any)
		if len(components) != len(expected) {
			t.Fatalf("waterfall %v: want declared components %v", g, expected)
		}
		if g["level"] == "block" && g["total"].(map[string]any)["step"] != totalStep {
			t.Fatalf("waterfall total replaced by its component: %v", g)
		}
		for i, part := range components {
			if part.(map[string]any)["node"] == "" {
				t.Fatal("component lost producing node")
			}
			if g["level"] == "block" && part.(map[string]any)["step"] != expected[i] {
				t.Fatalf("waterfall component order differs from plan: %v", g)
			}
		}
	}
	reportingOK(t, s, "POST", "/api/reporting/periods/2026-01-31/sign", map[string]string{"by": "API test"})
	if signed, err := f.Get("2026-01-31"); err != nil || signed.Meta == nil || signed.Meta.Signed == nil {
		t.Fatalf("not signed: %v", err)
	}
	verified, verifyErr := f.Verify(context.Background(), "2026-01-31")
	if verifyErr != nil {
		t.Fatal(verifyErr)
	}
	if verified == nil {
		t.Fatal("Verify returned no file comparison")
	}
	signedPeriod, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	signedTarget, err := signedPeriod.Signed()
	if err != nil {
		t.Fatal(err)
	}
	job := reportingOK(t, s, "POST", "/api/reporting/periods/2026-01-31/verify", map[string]any{})
	if job["kind"] != "period_verify" {
		t.Fatal(job)
	}
	jobStatus := reportingOK(t, s, "GET", "/api/run/status", nil)
	// A valuation's Check (CL1a): named and led back in its words.
	if jobStatus["name"] != "Check the 2026-01-31 close" || !strings.HasPrefix(jobStatus["result_href"].(string), "#/valuation/") || !strings.HasSuffix(jobStatus["result_href"].(string), "/results?close=2026-01-31") {
		t.Fatal(jobStatus)
	}
	status := waitRun(t, s)
	if status.Error != "" {
		t.Fatal(status.Error)
	}
	completed := reportingOK(t, s, "GET", "/api/run/status", nil)
	expectedSummary := "The 2026-01-31 close is as it was signed."
	if completed["result_summary"] != expectedSummary || completed["result_signed"] != signedTarget {
		t.Fatal("Verify outcome did not retain actual typed evidence", completed)
	}
	if !strings.Contains(completed["log"].(string), expectedSummary+"\n") {
		t.Fatal("raw Verify log changed", completed)
	}
	// Use the real projection-start recorder, including queue projection reset.
	_, cancelProjection := context.WithCancel(context.Background())
	defer cancelProjection()
	if !s.run.claim(cancelProjection, nil) {
		t.Fatal("projection slot unavailable")
	}
	s.beginRun(&runner.Options{Out: t.TempDir()}, model)
	projection := reportingOK(t, s, "GET", "/api/run/status", nil)
	if projection["kind"] != "projection" {
		t.Fatal(projection)
	}
	if _, ok := projection["result_summary"]; ok {
		t.Fatal("projection revived Verify result", projection)
	}
	if _, ok := projection["result_signed"]; ok {
		t.Fatal("projection revived Verify target", projection)
	}
	s.run.finish(nil)
	reportingOK(t, s, "POST", "/api/reporting/periods/2026-01-31/reopen", map[string]string{"reason": "test reason"})
	if reopened, err := f.Get("2026-01-31"); err != nil {
		t.Fatal(err)
	} else if now, _ := reopened.Signed(); now == signedTarget {
		t.Fatal("Reopen retained previous signed target", now)
	}
	reportingOK(t, s, "POST", "/api/reporting/periods/2026-01-31/verify", map[string]any{})
	failed := waitRun(t, s)
	if failed.Error == "" {
		t.Fatal("Verify of open period unexpectedly succeeded")
	}
	failedStatus := reportingOK(t, s, "GET", "/api/run/status", nil)
	if _, ok := failedStatus["result_summary"]; ok {
		t.Fatal("failed Verify claimed reproduction", failedStatus)
	}
	if _, ok := failedStatus["result_signed"]; ok {
		t.Fatal("failed Verify retained signed target", failedStatus)
	}
}
func TestReportingAPISharedJob(t *testing.T) {
	s, _ := reportingServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if !s.run.claim(cancel, nil) {
		t.Fatal("claim")
	}
	defer s.run.unclaim()
	_ = ctx
	for _, path := range []string{"periods/2026-01-31/verify"} {
		r := s.call("POST", "/api/reporting/"+path, map[string]string{"date": "2026-01-31"})
		if r.Code != http.StatusConflict {
			t.Fatalf("%s: %d %s", path, r.Code, r.Body)
		}
	}
}
func TestReportingAPIOff(t *testing.T) {
	s, run, _ := runServer(t)
	s.OpenRunFile(run)
	for _, route := range []string{"stresses"} {
		r := s.call("GET", "/api/reporting/"+route, nil)
		if r.Code != 404 {
			t.Fatalf("%s: %d", route, r.Code)
		}
	}
	for _, route := range []string{"periods/2026-01-31/sign", "periods/2026-01-31/reopen", "periods/2026-01-31/verify"} {
		r := s.call("POST", "/api/reporting/"+route, map[string]string{})
		if r.Code != 404 {
			t.Fatalf("%s: %d", route, r.Code)
		}
	}
}

// The routes of the pages VP3c removed (the setup page's save, the Periods
// archive and Home's New period) and of the old period page (CL1b, P11:
// its read-backs, refresh and run) are not served, on a model with a
// valuation, and write nothing.
func TestReportingMenuRoutesGone(t *testing.T) {
	s, model := reportingServer(t)
	file := filepath.Join(filepath.Dir(model), "reporting", "setup.yaml")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ method, path string }{{"POST", "/api/reporting/setup"}, {"GET", "/api/reporting/periods"}, {"POST", "/api/reporting/periods"},
		{"GET", "/api/reporting/setup"}, {"GET", "/api/reporting/periods/2026-01-31"}, {"POST", "/api/reporting/periods/2026-01-31/refresh"}, {"POST", "/api/reporting/periods/2026-01-31/run"},
		{"GET", "/api/reporting/periods/2026-01-31/graph"}, {"GET", "/api/reporting/periods/2026-01-31/results"}, {"GET", "/api/reporting/periods/2026-01-31/requirements"},
		{"GET", "/api/reporting/periods/2026-01-31/movements"}, {"GET", "/api/reporting/node?period=2026-01-31&id=x"}} {
		r := s.call(c.method, c.path, map[string]any{"date": "2026-01-31", "prior": "none", "horizon_years": 30})
		if r.Code == http.StatusOK {
			t.Errorf("%s %s is still served: %s", c.method, c.path, r.Body)
		}
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Error("a removed route wrote the valuation's file")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(file), "periods", "2026-01-31.tmp")); err == nil {
		t.Error("a removed route made a close")
	}
}

// No route or read-back acts on the model's first valuation (VP3c): on a
// model of two valuations (life, re) the closes' routes act on the
// valuation they name (valuation=, reportingFolder), and with none named
// say both names; the declared stresses and Structure's bases read every
// valuation.
func TestReportingActsByValuationName(t *testing.T) {
	s, _ := valuationServer(t, true)
	for _, name := range []string{"life", "re"} {
		_, setup, err := s.reportingFolder(name, nil)
		if err != nil || filepath.Base(setup.File) != name+".yaml" {
			t.Errorf("valuation=%s read %s: %v", name, setup.File, err)
		}
	}
	if r := s.call("POST", "/api/reporting/periods/2026-01-31/sign", map[string]string{"by": "x"}); r.Code == http.StatusOK || !strings.Contains(r.Body.String(), "life, re") {
		t.Errorf("no name on two valuations: %d %s", r.Code, r.Body)
	}
	stresses := reportingOK(t, s, "GET", "/api/reporting/stresses", nil)
	for _, b := range stresses["bases"].([]any) {
		seen := map[string]bool{}
		for _, st := range b.(map[string]any)["stresses"].([]any) {
			key := st.(map[string]any)["name"].(string) + "|" + st.(map[string]any)["file"].(string)
			if seen[key] {
				t.Errorf("stress %s twice", key)
			}
			seen[key] = true
		}
	}
	// Each valuation's blocks on the one row of a stress both declare:
	// life's general (the program's 0.40) and re's deal_7 (its 0.25, 0.20),
	// with re's fda among the products.
	texts := map[string]string{}
	lines := map[string]string{}
	for _, b := range stresses["bases"].([]any) {
		for _, v := range b.(map[string]any)["stresses"].([]any) {
			row := v.(map[string]any)
			lines[row["name"].(string)] = row["lines_text"].(string)
			for _, p := range row["pairs"].([]any) {
				pair := p.(map[string]any)
				texts[row["name"].(string)+" "+pair["member"].(string)] = pair["text"].(string)
			}
		}
	}
	for key, want := range map[string]string{
		"lapse_up general": "lapse rates × 1.40", "lapse_down general": "lapse rates × 0.60",
		"lapse_up deal_7": "lapse rates × 1.25", "lapse_down deal_7": "lapse rates × 0.80",
	} {
		if texts[key] != want {
			t.Errorf("%s: %q, want %q (%v)", key, texts[key], want, texts)
		}
	}
	for _, name := range []string{"lapse_up", "lapse_down"} {
		if !strings.Contains(lines[name], "fda") {
			t.Errorf("%s's products %q leave out re's fda", name, lines[name])
		}
	}
	view, _, err := s.structureView()
	if err != nil {
		t.Fatal(err)
	}
	covered := map[string]bool{}
	for _, e := range view.Entities {
		covered[e.Name] = len(e.Bases) == 1
	}
	if !covered["company_b"] || !covered["reinsurer_a"] {
		t.Errorf("each entity's basis, from its own valuation: %+v", view.Entities)
	}
}

func TestReportingVerifySummaryResetAndCancellation(t *testing.T) {
	s := &Server{}
	s.run.resultSummary, s.run.resultSigned = "old actual verification", "old signed hash"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if !s.run.claim(cancel, nil) {
		t.Fatal("claim failed")
	}
	s.run.finish(nil)
	status, err := s.runStatus(httptest.NewRequest("GET", "/api/run/status", nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := status.(map[string]any)["result_summary"]; ok {
		t.Fatal("new job retained old summary", status)
	}
	if !s.run.claim(cancel, nil) {
		t.Fatal("claim failed")
	}
	// Model cancellation between successful Verify and the shared job's finish.
	s.run.mu.Lock()
	s.run.resultSummary, s.run.resultSigned = "candidate verification", "candidate signed hash"
	s.run.mu.Unlock()
	cancel()
	s.reportingJobInBackground(ctx, func() {}, func(context.Context) error { return nil })
	status, err = s.runStatus(httptest.NewRequest("GET", "/api/run/status", nil))
	if err != nil {
		t.Fatal(err)
	}
	values := status.(map[string]any)
	if values["stopped"] == "" {
		t.Fatal("canceled job was not recorded", values)
	}
	if _, ok := values["result_summary"]; ok {
		t.Fatal("canceled job claimed reproduction", values)
	}
	if _, ok := values["result_signed"]; ok {
		t.Fatal("canceled job retained success target", values)
	}
}

func TestReportingAPINegativeEBSReadback(t *testing.T) {
	server, model := reportingServer(t)
	market := filepath.Join(filepath.Dir(model), "reporting/market.yaml")
	newTestPeriod(t, server, "2026-01-31", "none", map[string][]string{"market": {market}})
	folder, _, err := server.reportingFolder("", nil)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := folder.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	run, err := opened.Run(context.Background())
	if err != nil || len(run.Failed) != 0 {
		t.Fatalf("original negative EBS: %+v %v", run, err)
	}
	result := closeResults(t, server, opened)
	basis := result["bases"].([]any)[0].(map[string]any)
	belFound, marginFound := false, false
	for _, item := range basis["rows"].([]any) {
		row := item.(map[string]any)
		if row["step"] == "bel" && row["level"] == "block" {
			belFound = true
			if row["computed"] != true || row["value"] == nil || row["value"].(float64) >= 0 {
				t.Fatalf("signed BEL hidden: %v", row)
			}
		}
		if row["step"] == "rm_entity" {
			marginFound = true
			if row["computed"] != false || row["value"] != nil || row["reason"] == "" {
				t.Fatalf("unavailable margin invented a zero: %v", row)
			}
		}
	}
	if !belFound || !marginFound {
		t.Fatal("incomplete original negative readback", basis)
	}
	if action, err := opened.SignAction(); err != nil || action.Available || action.Reason == "" {
		t.Fatalf("unavailable action not typed: %+v %v", action, err)
	}
	if response := server.call("POST", "/api/reporting/periods/2026-01-31/sign", map[string]string{"by": "boundary control"}); response.Code != 400 {
		t.Fatalf("signed unavailable original EBS: %d %s", response.Code, response.Body)
	}
}
