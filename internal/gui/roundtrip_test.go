package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// copyTree copies testdata/ and tables/ into a temp folder and returns its
// testdata.
func copyTree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, d := range []string{"testdata", "tables"} {
		if out, err := exec.Command("cp", "-R", filepath.Join("../..", d), dir).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	return filepath.Join(dir, "testdata")
}

// docKindOf is the document kind the page opens a fixture as, "" for none.
func docKindOf(kind string) docKind {
	switch kind {
	case upgrade.KindLiability:
		return docLiability
	case upgrade.KindReinsurance:
		return docReinsurance
	case upgrade.KindSensitivities:
		return docSensitivities
	case upgrade.KindFinancials:
		return docFinancials
	case upgrade.KindProjection:
		return docProjection
	case upgrade.KindRun:
		return docRun
	case upgrade.KindPlan:
		return docPlan
	}
	return ""
}

// fixtures lists the temp tree's documents by kind.
func fixtures(t *testing.T, td string) map[string]docKind {
	t.Helper()
	out := map[string]docKind{}
	for _, pat := range []string{"*.yaml", "sens/*.yaml", "assets/*.yaml", "legacy_scenarios/*.yaml", "gui_emitted/*.yaml", "stress/*.yaml"} {
		m, _ := filepath.Glob(filepath.Join(td, pat))
		for _, p := range m {
			kf, _ := upgrade.KindOfFile(p)
			if k := docKindOf(kf); k != "" {
				out[p] = k
			}
		}
	}
	return out
}

func apiGetDoc(t *testing.T, s *Server, kind docKind, path, product string) docResp {
	t.Helper()
	rec := httptest.NewRecorder()
	q := url.Values{"kind": {string(kind)}, "path": {path}, "product": {product}}
	handle(s.getDoc)(rec, httptest.NewRequest("GET", "/api/doc?"+q.Encode(), nil))
	var out docResp
	if rec.Code != 200 {
		t.Fatalf("GET %s: %s", path, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
	return out
}

func apiSaveDoc(t *testing.T, s *Server, req docReq) map[string]any {
	t.Helper()
	body, _ := json.Marshal(req)
	rec := httptest.NewRecorder()
	handle(s.saveDoc)(rec, httptest.NewRequest("POST", "/api/doc", bytes.NewReader(body)))
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
	return out
}

// reqFrom is the save the page makes of a document it opened, with no edit.
func reqFrom(d docResp, product string) docReq {
	req := docReq{Kind: d.Kind, Path: d.Path, Product: product, Values: d.Values}
	if d.ExtendsPath != "" {
		// As doc.js's own(): a file that extends another sends its base,
		// the fields it sets (none when the answer lists none) and its
		// operators.
		req.Extends, req.Overrides, req.Operators = d.ExtendsPath, d.Overrides, d.Operators
		if req.Overrides == nil {
			req.Overrides = []string{}
		}
	}
	return req
}

// Every fixture of every kind, opened and saved with no edit through the
// API, is the same bytes.
func TestRoundTripEveryFixture(t *testing.T) {
	td := copyTree(t)
	s := &Server{}
	fx := fixtures(t, td)
	var paths []string
	for p := range fx {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	counts := map[docKind]int{}
	for _, p := range paths {
		kind := fx[p]
		before, _ := os.ReadFile(p)
		d := apiGetDoc(t, s, kind, p, "")
		out := apiSaveDoc(t, s, reqFrom(d, ""))
		if out["saved"] != true {
			t.Errorf("%s (%s): not saved: %v", p, kind, out["errors"])
			continue
		}
		after, _ := os.ReadFile(p)
		if v, _ := yamlx.Version(before); v < yamlx.FormatVersion && slices.Contains(versionedKinds, kind) {
			// A file in an older format is saved in the current one.
			before, _, _ = upgrade.Text(before, string(kind))
		}
		if !bytes.Equal(before, after) {
			t.Errorf("%s (%s, %v): open and save changed the file:\n%s", rel(td, p), kind, out["mode"], firstDiff(before, after))
		}
		counts[kind]++
	}
	// An every-product file, as its own page opens and saves it: the
	// fixtures', and the rates an earlier version wrote as maps, which merge
	// into each product's, with a comment and an operator (ACT-384).
	every := []string{filepath.Join(td, "examples_legacy", "preneed", "sens", "all_lapse_up_10.yaml"), filepath.Join(td, "gui_messages", "sensitivity", "sens", "all_stress.yaml")}
	for name, rate := range map[string]string{"tenor": "{tenor: 5y}", "rate": "{rate: 0.04}", "times": "{times: 1.1}", "blank": "{tenor: 5y, spread: ~}", "list": "\n    - {value: {tenor: 5y}}"} {
		p := filepath.Join(td, "sens", "every_rate_"+name+".yaml")
		writeTestFile(t, p, "# Made up for testing.\nformat_version: 2\n\npolicy_loans:\n  charged_rate: "+rate+"   # the loan rate\ndividends:\n  accumulation_rate: "+rate+"\n")
		every = append(every, p)
	}
	for _, p := range every {
		before := readFile(t, p)
		d, err := s.loadAllLinesDoc(p)
		if err != nil {
			t.Fatal(err)
		}
		req := reqFrom(*d, "")
		req.AllLines, req.Overrides, req.Operators = true, d.Overrides, d.Operators
		if out := apiSaveDoc(t, s, req); out["saved"] != true {
			t.Errorf("%s (every product): not saved: %v", p, out["errors"])
		}
		if after := readFile(t, p); !bytes.Equal(before, after) {
			t.Errorf("%s (every product): open and save changed the file:\n%s", rel(td, p), firstDiff(before, after))
		}
	}
	t.Logf("round-tripped: %v and %d every-product files", counts, len(every))
	for _, k := range []docKind{docLiability, docReinsurance, docSensitivities, docFinancials, docProjection, docPlan} {
		if counts[k] == 0 {
			t.Errorf("no %s fixture round-tripped", k)
		}
	}
}

func rel(base, p string) string {
	r, err := filepath.Rel(base, p)
	if err != nil {
		return p
	}
	return r
}

// firstDiff shows the first line two texts differ at.
func firstDiff(a, b []byte) string {
	la, lb := strings.Split(string(a), "\n"), strings.Split(string(b), "\n")
	for i := 0; i < max(len(la), len(lb)); i++ {
		var x, y string
		if i < len(la) {
			x = la[i]
		}
		if i < len(lb) {
			y = lb[i]
		}
		if x != y {
			return "line " + itoa(i+1) + ":\n- " + x + "\n+ " + y
		}
	}
	return "(same lines)"
}

func itoa(i int) string { return strings.TrimSpace(strings.Repeat(" ", 0) + fmtNum(float64(i))) }

// onlyStillNeeded is a file's errors: no input is required (UI02_2a), so
// none is a blank's.
func onlyStillNeeded(errs []string) []string { return errs }

// loads reports whether a save's answer is a file that loads.
func loads(out map[string]any) bool { return out["ok"] == true && out["saved"] == true }
