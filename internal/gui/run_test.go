package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// runServer is a server with its prefs in a temporary folder, and a run file
// for the shipped preneed test line, seriatim (so a policy keeps its ID),
// writing into out.
func runServer(t *testing.T) (s *Server, runFile, out string) {
	t.Helper()
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg) // prefs (os.UserConfigDir)
	t.Setenv("HOME", cfg)
	t.Setenv("AppData", cfg)
	s, err := New("", Options{})
	if err != nil {
		t.Fatal(err)
	}
	repo, _ := filepath.Abs("../..")
	dir := t.TempDir()
	// Freshness and editing tests mutate their inputs. Keep both the
	// model files and their relative table references private to this run.
	for _, name := range []string{"testdata", "tables"} {
		if err := os.CopyFS(filepath.Join(dir, name), os.DirFS(filepath.Join(repo, name))); err != nil {
			t.Fatal(err)
		}
	}
	td := filepath.Join(dir, "testdata")
	out = filepath.Join(dir, "out")
	runFile = filepath.Join(dir, "run.yaml")
	// The preneed fixture, with the inputs the page asks for (Run refuses
	// a product that still needs them: missingInforce).
	basis := "extends: " + filepath.Join(td, "liability_assumptions.yaml") + "\nmaturity_age: 121\nlapse:\n  rates_by_policy_year: [0.0]\n"
	proj := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n  - name: preneed\n    product: preneed\n" +
		"    inforce: " + filepath.Join(td, "modelpoints.csv") + "\n    inforce_layout: " + filepath.Join(td, "inforce", "actuarigo_standard.yaml") + "\n    assumptions: basis.yaml\n"
	raw := "projection: projection.yaml\nreserves: none\nnonforfeiture: none\nfinancials: none\nout: out\nlines: [preneed]\nseriatim: true\nworkers: 2\n"
	for name, text := range map[string]string{"basis.yaml": basis, "projection.yaml": proj, "run.yaml": raw} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return s, runFile, out
}

// call sends one API request through the server, with its token.
func (s *Server) call(method, url string, body any) *httptest.ResponseRecorder {
	var r *http.Request
	if body == nil {
		r = httptest.NewRequest(method, url, nil)
	} else {
		raw, _ := json.Marshal(body)
		r = httptest.NewRequest(method, url, bytes.NewReader(raw))
	}
	r.Header.Set("X-Token", s.token)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, r)
	return rec
}

type statusResp struct {
	Running bool   `json:"running"`
	Log     string `json:"log"`
	Error   string `json:"error"`
	Stopped string `json:"stopped"`
	Started bool   `json:"started"`
	RunFile string `json:"run_file"`
	Out     string `json:"out"`
}

// waitRun polls /api/run/status until the run has ended, failing after a
// deadline.
func waitRun(t *testing.T, s *Server) statusResp {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		rec := s.call("GET", "/api/run/status", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status: %d %s", rec.Code, rec.Body)
		}
		var st statusResp
		if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		if st.Started && !st.Running {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatal("the run did not end")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A panic inside the run is the run's error, and the server still answers.
func TestRunPanicIsReported(t *testing.T) {
	s, runFile, out := runServer(t)
	defer projection.SetPanicForTest("A1_F50_G2")()
	if rec := s.call("POST", "/api/run", map[string]any{"path": runFile}); rec.Code != http.StatusOK {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	st := waitRun(t, s)
	if !strings.Contains(st.Error, "internal error") || !strings.Contains(st.Error, "A1_F50_G2") || strings.Contains(st.Error, "goroutine") {
		t.Fatalf("status error %q: want the internal error's first line, naming the policy", st.Error)
	}
	if !strings.Contains(st.Log, "goroutine") {
		t.Fatal("the run log has no stack")
	}
	raw, err := os.ReadFile(filepath.Join(out, "run_log.txt"))
	if err != nil || !strings.Contains(string(raw), "internal error") {
		t.Fatalf("run_log.txt after a failed run: %v %q", err, raw)
	}
	if rec := s.call("GET", "/api/run/status", nil); rec.Code != http.StatusOK {
		t.Fatalf("the server stopped answering: %d", rec.Code)
	}
}

// Stop stops the run: the status and the run log say so, with how far it got.
func TestRunStopIsStopped(t *testing.T) {
	s, runFile, out := runServer(t)
	stopped := make(chan struct{})
	defer func(f func(context.Context, runner.Options) error) { runProjection = f }(runProjection)
	runProjection = func(ctx context.Context, opt runner.Options) error {
		<-stopped // the run goes on after Stop: the projection sees a cancelled context
		return runner.Run(ctx, opt)
	}
	if rec := s.call("POST", "/api/run", map[string]any{"path": runFile}); rec.Code != http.StatusOK {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	s.call("POST", "/api/run/stop", nil)
	close(stopped)
	st := waitRun(t, s)
	// The engine may still merge a batch it read before it saw the stop.
	if st.Error != "" || !regexp.MustCompile(`^stopped by the user after (0|29) of 29 records$`).MatchString(st.Stopped) {
		t.Fatalf("status error %q, stopped %q: want stopped after N of 29 records", st.Error, st.Stopped)
	}
	raw, err := os.ReadFile(filepath.Join(out, "run_log.txt"))
	if err != nil || !strings.Contains(string(raw), "STOPPED: "+st.Stopped) {
		t.Fatalf("run_log.txt after a stopped run: %v %q", err, raw)
	}
}

// Two runs started at once: one starts, the other is refused, and Stop
// stops the one that started.
func TestRunOneAtATime(t *testing.T) {
	s, runFile, _ := runServer(t)
	defer func(f func(context.Context, runner.Options) error) { runProjection = f }(runProjection)
	runProjection = func(ctx context.Context, opt runner.Options) error {
		<-ctx.Done() // a run that goes on until stopped
		return ctx.Err()
	}
	for range 20 {
		codes := make(chan int, 2)
		var start sync.WaitGroup
		start.Add(1)
		for range 2 {
			go func() {
				start.Wait()
				codes <- s.call("POST", "/api/run", map[string]any{"path": runFile}).Code
			}()
		}
		start.Done()
		a, b := <-codes, <-codes
		if min(a, b) != http.StatusOK || max(a, b) != http.StatusConflict {
			t.Fatalf("two runs at once answered %d and %d: want one 200 and one 409", a, b)
		}
		s.call("POST", "/api/run/stop", nil)
		if st := waitRun(t, s); st.Stopped == "" {
			t.Fatalf("Stop did not stop the run that started: %+v", st)
		}
	}
}

// The status names the run file of the run (the run panel names its
// projection by it), and keeps it once the run has ended.
func TestRunStatusNamesRunFile(t *testing.T) {
	s, runFile, out := runServer(t)
	// Starting a projection clears the previous reporting job's destination.
	s.run.resultHref = "#/period/2026-01-31/close"
	defer func(f func(context.Context, runner.Options) error) { runProjection = f }(runProjection)
	runProjection = func(ctx context.Context, opt runner.Options) error { return nil }
	if rec := s.call("POST", "/api/run", map[string]any{"path": runFile}); rec.Code != http.StatusOK {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	st := waitRun(t, s)
	status := reportingOK(t, s, "GET", "/api/run/status", nil)
	if _, present := status["result_href"]; present {
		t.Fatalf("projection status acquired a reporting route: %v", status)
	}
	if st.RunFile != runFile || st.Out != out {
		t.Fatalf("status run_file %q, out %q: want %q, %q", st.RunFile, st.Out, runFile, out)
	}
}
