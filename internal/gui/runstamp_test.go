package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The run line's words (CL2a, P15): the version and the short commit, the
// version alone for a run with no commit recorded, nothing for text that is
// not a stamp.
func TestRanWithWords(t *testing.T) {
	at := time.Date(2026, 11, 26, 9, 30, 0, 0, time.Local)
	for program, want := range map[string]string{
		"actuarigo 0.2.0 (rev 0123456789ab)":                             "Run with Actuarigo 0.2.0 (0123456789ab) on 2026-11-26 09:30.",
		"actuarigo 0.2.0 (rev 0123456789ab+modified)":                    "Run with Actuarigo 0.2.0 (0123456789ab+modified) on 2026-11-26 09:30.",
		"actuarigo 0.2.0 (rev 0123456789abcdef0123456789abcdef01234567)": "Run with Actuarigo 0.2.0 (0123456789ab) on 2026-11-26 09:30.",
		"actuarigo dev (rev unknown)":                                    "Run with Actuarigo dev on 2026-11-26 09:30.",
		"actuarigo 0.1.0":                                                "Run with Actuarigo 0.1.0 on 2026-11-26 09:30.",
		"test":                                                           "",
	} {
		if got := ranWith(program, at); got != want {
			t.Errorf("ranWith(%q) = %q, want %q", program, got, want)
		}
	}
	if got := ranWithBuild("actuarigo 0.2.0 (rev 0123456789abcdef0123456789abcdef01234567+modified)"); got != "with Actuarigo 0.2.0 (0123456789ab+modified)" {
		t.Errorf("ranWithBuild = %q", got)
	}
}

// /api/runs?dir= gives the asked folder's run line: from run_inputs.csv's
// program and finished rows, or, for a run made before CL2a, its program
// at the time the folder was written; none for a run that did not finish.
func TestRunsRanWith(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("HOME", root)
	written := time.Date(2026, 11, 20, 14, 5, 0, 0, time.Local)
	finished := time.Date(2026, 11, 26, 9, 31, 0, 0, time.UTC)
	folder := func(name, inputs string, incomplete bool) string {
		dir := filepath.Join(root, name)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "aggregate_summary.csv"), []byte("x\n"), 0o644)
		os.Chtimes(filepath.Join(dir, "aggregate_summary.csv"), written, written)
		os.WriteFile(filepath.Join(dir, runInputsFile), []byte(inputs), 0o644)
		if incomplete {
			os.WriteFile(filepath.Join(dir, "RUN_INCOMPLETE.txt"), []byte("x"), 0o644)
		}
		return dir
	}
	head := "role,file,size_bytes,modified,sha256\n"
	cases := map[string]string{
		folder("new", head+"program,actuarigo 0.2.0 (rev 0123456789ab),,,\nstarted,2026-11-26T09:30:00Z,,,\nfinished,2026-11-26T09:31:00Z,,,\n", false): "Run with Actuarigo 0.2.0 (0123456789ab) on " + ranAt(finished) + ".",
		folder("old", head+"program,actuarigo 0.1.0,,,\n", false):    "Run with Actuarigo 0.1.0 on " + ranAt(written) + ".",
		folder("stopped", head+"program,actuarigo 0.1.0,,,\n", true): "",
	}
	s := &Server{}
	for dir, want := range cases {
		rec := httptest.NewRecorder()
		handle(s.runs)(rec, httptest.NewRequest("GET", "/api/runs?dir="+url.QueryEscape(dir), nil))
		var got struct {
			Runs []runFolder `json:"runs"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("%v: %s", err, rec.Body)
		}
		line := "<no row>"
		for _, r := range got.Runs {
			if r.Dir == dir {
				line = r.RanWith
			}
		}
		if line != want {
			t.Errorf("%s: ran_with %q, want %q", filepath.Base(dir), line, want)
		}
	}
}

// Results' subtitle gains the build after "ran <date time>" (CL2a).
func TestResultsSubtitleRanWith(t *testing.T) {
	row := homeValuation{State: valUpToDate, ran: "2026-11-26 09:31", ranWith: "with Actuarigo 0.2.0 (0123456789ab)"}
	if got := resultsSubtitle("2026-01-31", row); got != "Valuation date 2026-01-31 · ran 2026-11-26 09:31 with Actuarigo 0.2.0 (0123456789ab) · up to date" {
		t.Errorf("subtitle %q", got)
	}
	row.State, row.Why = valOutOfDate, "Assumptions changed"
	if got := resultsSubtitle("2026-01-31", row); got != "Valuation date 2026-01-31 · ran 2026-11-26 09:31 with Actuarigo 0.2.0 (0123456789ab) · out of date · Assumptions changed" {
		t.Errorf("subtitle %q", got)
	}
	row.ranWith = ""
	if got := resultsSubtitle("2026-01-31", row); got != "Valuation date 2026-01-31 · ran 2026-11-26 09:31 · out of date · Assumptions changed" {
		t.Errorf("subtitle without a build %q", got)
	}
}

// About shows the build's full stamp.
func TestAboutBuild(t *testing.T) {
	s := &Server{version: "0.2.0"}
	if got := s.about()["build"]; got != "actuarigo 0.2.0 (rev unknown)" {
		t.Errorf("about build %q", got)
	}
}

// A GUI run's run_log.txt starts with the runner's stamp line, then the run
// file; the finished run's status carries its run line, from the folder's
// run_inputs.csv (CL2a).
func TestRunLogStampAndStatus(t *testing.T) {
	s, runFile, out := runServer(t)
	if rec := s.call("POST", "/api/run", map[string]any{"path": runFile}); rec.Code != http.StatusOK {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	if st := waitRun(t, s); st.Error != "" {
		t.Fatalf("run: %+v", st)
	}
	raw, err := os.ReadFile(filepath.Join(out, "run_log.txt"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitN(string(raw), "\n", 3)
	if len(lines) < 3 || !strings.HasPrefix(lines[0], "actuarigo dev (rev unknown), started ") || lines[1] != "run file    "+runFile {
		t.Errorf("run_log.txt starts %q", lines[:min(2, len(lines))])
	}
	status := reportingOK(t, s, "GET", "/api/run/status", nil)
	if w, _ := status["ran_with"].(string); !strings.HasPrefix(w, "Run with Actuarigo dev on ") || !strings.HasSuffix(w, ".") {
		t.Errorf("status ran_with %q", status["ran_with"])
	}
}
