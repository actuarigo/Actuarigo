// Package stress is the regression suite of the stability review
// (SPEC_12, the stability review): one test per
// review item, each feeding the review's input and asserting a clean error,
// or the right behaviour, within a deadline of a few seconds. The suite runs
// in go test ./... and stays under 10 s.
package stress

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// testdata is the frozen fixtures' folder, absolute.
func testdata(t *testing.T) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	return td
}

// within runs f and fails the test when it does not return within d.
func within(t *testing.T, d time.Duration, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("did not finish within %s", d)
	}
}

// preneedRun writes a projection with one preneed line on in-force rows
// (each "id" and the rest of a row of testdata/modelpoints.csv; nil keeps
// the fixture's 29 rows, n > 0 repeats them to n rows with new IDs) and a
// run file for it, seriatim, and returns the run file, the projection and
// the output folder.
func preneedRun(t *testing.T, ids []string, n, workers int) (runFile, projection, out string) {
	t.Helper()
	td := testdata(t)
	raw, err := os.ReadFile(filepath.Join(td, "modelpoints.csv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	var b strings.Builder
	b.WriteString(lines[0] + "\n")
	rows := lines[1:]
	switch {
	case ids != nil:
		for i, id := range ids {
			_, rest, _ := strings.Cut(rows[i%len(rows)], ",")
			b.WriteString(csvField(id) + "," + rest + "\n")
		}
	case n > 0:
		for i := range n {
			_, rest, _ := strings.Cut(rows[i%len(rows)], ",")
			fmt.Fprintf(&b, "P%07d,%s\n", i, rest)
		}
	default:
		for _, r := range rows {
			b.WriteString(r + "\n")
		}
	}
	dir := t.TempDir()
	inforce := filepath.Join(dir, "inforce.csv")
	projection = filepath.Join(dir, "projection.yaml")
	runFile = filepath.Join(dir, "run.yaml")
	out = filepath.Join(dir, "out")
	write(t, inforce, b.String())
	// The fixture's basis with the inputs the GUI's run check asks a
	// preneed page for given their fixture values: no maturity (0) and no
	// lapse (a zero rate, as [] projects).
	basis := filepath.Join(dir, "assumptions.yaml")
	write(t, basis, fmt.Sprintf("format_version: 2\nextends: %s\nmaturity_age: 0\nlapse:\n  rates_by_policy_year: [0]\n", filepath.Join(td, "liability_assumptions.yaml")))
	write(t, projection, fmt.Sprintf(`valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
cash_flow_timing: 0.5
lines_of_business:
  - name: preneed
    product: preneed
    inforce: %s
    inforce_layout: %s
    assumptions: %s
`, inforce, filepath.Join(td, "inforce", "actuarigo_standard.yaml"), basis))
	write(t, runFile, fmt.Sprintf("projection: %s\nreserves: none\nnonforfeiture: none\nfinancials: none\nout: out\nlines: []\nseriatim: true\nworkers: %d\n", projection, workers))
	return runFile, projection, out
}

func csvField(s string) string {
	if strings.ContainsAny(s, "\",\n") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// guiServer is a GUI server with its prefs in a temporary folder.
func guiServer(t *testing.T) *gui.Server {
	t.Helper()
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("HOME", cfg)
	t.Setenv("AppData", cfg)
	s, err := gui.New("", gui.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// call sends one API request to s, with its token.
func call(s *gui.Server, method, url string, body any) *httptest.ResponseRecorder {
	var r *http.Request
	if body == nil {
		r = httptest.NewRequest(method, url, nil)
	} else {
		raw, _ := json.Marshal(body)
		r = httptest.NewRequest(method, url, bytes.NewReader(raw))
	}
	r.Header.Set("X-Token", s.Token())
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, r)
	return rec
}

type runStatus struct {
	Running bool   `json:"running"`
	Started bool   `json:"started"`
	Error   string `json:"error"`
	Stopped string `json:"stopped"`
	Log     string `json:"log"`
}

func status(t *testing.T, s *gui.Server) runStatus {
	t.Helper()
	rec := call(s, "GET", "/api/run/status", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	var st runStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	return st
}

// waitRun polls the status until the run has ended.
func waitRun(t *testing.T, s *gui.Server) runStatus {
	t.Helper()
	for {
		if st := status(t, s); st.Started && !st.Running {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
}
