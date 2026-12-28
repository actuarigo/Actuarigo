package gui

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// No handler touches the disk but through Files (files.go), so a build
// that runs the handlers elsewhere swaps Files and nothing else.
func TestNoDiskOutsideFiles(t *testing.T) {
	disk := regexp.MustCompile(`\bos\.(ReadFile|WriteFile|Open|OpenFile|Create|Stat|Lstat|ReadDir|MkdirAll|Mkdir|Remove|RemoveAll|Rename|MkdirTemp|CreateTemp)\(`)
	// A table's check loads copies the loaders read from the real disk, in a
	// temporary folder of its own (checkTable); Files has no such folder.
	allowed := map[string]string{"tableown.go": "os.MkdirTemp(\"\", tableCheckFolder)"}
	paths, _ := filepath.Glob("*.go")
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") || p == "files.go" {
			continue
		}
		raw, _ := os.ReadFile(p)
		for i, line := range strings.Split(string(raw), "\n") {
			if ok := allowed[p]; disk.MatchString(line) && (ok == "" || !strings.Contains(line, ok)) {
				t.Errorf("%s:%d: %s (use Files)", p, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// The in-force summary lists each field's values and how many records hold
// each strategy.
func TestInforceSummary(t *testing.T) {
	td := copyTree(t)
	rec := httptest.NewRecorder()
	q := url.Values{"inforce": {filepath.Join(td, "modelpoints_fia.csv")}, "layout": {filepath.Join(td, "inforce", "actuarigo_fia.yaml")}}
	handle((&Server{}).inforceSummary)(rec, httptest.NewRequest("GET", "/api/inforce/summary?"+q.Encode(), nil))
	var out inforceSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Error != "" || out.Records == 0 {
		t.Fatalf("%+v", out)
	}
	if sex := out.Fields["sex"]; sex == nil || len(sex.Values) != 2 {
		t.Errorf("sex: %+v", sex)
	}
	if out.HeldBy["strategies"]["SP500_CAP"] == 0 {
		t.Errorf("held by: %v", out.HeldBy)
	}
}
