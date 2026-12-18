package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// Every key of the run file, read and rewritten through /api/doc, comes
// back unchanged. Every RunFile field
// is set, so a key added to the run file but not carried by the page's
// requests fails here.
func TestRunFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}
	var rf runner.RunFile
	v := reflect.ValueOf(&rf).Elem()
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		name := v.Type().Field(i).Name
		if v.Type().Field(i).Tag.Get("deprecated") == "refused" {
			continue // a removed key, read only to refuse it
		}
		switch f.Kind() {
		case reflect.String:
			f.SetString("x_" + name + ".yaml")
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Int:
			f.SetInt(int64(3 + i))
		case reflect.Slice:
			f.Set(reflect.ValueOf([]string{"preneed", "ul"}))
		case reflect.Pointer:
			if f.Type().Elem().Kind() != reflect.Bool {
				t.Fatalf("RunFile.%s: kind %s not covered by this test", name, f.Type())
			}
			f.Set(reflect.ValueOf(new(bool))) // false, a *bool's value that is not its default
		default:
			t.Fatalf("RunFile.%s: kind %s not covered by this test", name, f.Kind())
		}
	}
	rf.Projection, rf.Scenarios, rf.Detail, rf.Nonforfeiture = "projection.yaml", "1-3,7", "A1,B2", "none"
	if err := runner.SaveRunFile(s.prefs.RunFile, rf); err != nil {
		t.Fatal(err)
	}
	d := apiGetDoc(t, s, docRun, s.prefs.RunFile, "")
	req := reqFrom(d, "")
	req.Rewrite = true
	if out := apiSaveDoc(t, s, req); out["ok"] != true {
		t.Fatalf("save: %v", out)
	}
	got, err := runner.LoadRunFile(s.prefs.RunFile)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, rf) {
		t.Errorf("run file round trip:\n got  %+v\n want %+v", got, rf)
	}
}

// GET /api/run-file only reads; POST /api/run-file makes the run file the
// current projection, in the preferences.
func TestRunFileGetDoesNotSelect(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("HOME", cfg)
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("AppData", cfg)
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.yaml"), filepath.Join(dir, "b.yaml")
	for _, p := range []string{a, b} {
		if err := runner.SaveRunFile(p, runner.DefaultRunFile()); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{prefs: prefs{RunFile: a}}
	rec := httptest.NewRecorder()
	handle(s.getRunFile)(rec, httptest.NewRequest("GET", "/api/run-file?path="+url.QueryEscape(b), nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"exists":true`) {
		t.Fatalf("GET: %d %s", rec.Code, rec.Body)
	}
	if s.prefs.RunFile != a {
		t.Errorf("GET changed the current run file to %s", s.prefs.RunFile)
	}
	rec = httptest.NewRecorder()
	body, _ := json.Marshal(map[string]string{"path": b})
	handle(s.selectRunFile)(rec, httptest.NewRequest("POST", "/api/run-file", bytes.NewReader(body)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"exists":true`) {
		t.Fatalf("POST: %d %s", rec.Code, rec.Body)
	}
	if s.prefs.RunFile != b {
		t.Errorf("POST left the current run file at %s, want %s", s.prefs.RunFile, b)
	}
}
