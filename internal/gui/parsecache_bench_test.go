package gui

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"testing"
)

// BenchmarkPageOpen is a page opened again over files that have not
// changed, as the server answers it: the product page's in-force summary,
// File formats, and a basis' document, on the test tree's run_scenarios
// model (FDA, FIA and IUL on the projection's scenarios).
func BenchmarkPageOpen(b *testing.B) {
	dir := b.TempDir()
	for _, d := range []string{"testdata", "tables"} {
		if out, err := exec.Command("cp", "-R", filepath.Join("../..", d), dir).CombinedOutput(); err != nil {
			b.Fatalf("%v: %s", err, out)
		}
	}
	model := filepath.Join(dir, "testdata", "run_scenarios")
	s := &Server{prefs: prefs{RunFile: filepath.Join(model, "run.yaml")}}
	get := func(h func(*Server) func(*http.Request) (any, error), target string) {
		rec := httptest.NewRecorder()
		handle(h(s))(rec, httptest.NewRequest("GET", target, nil))
		if rec.Code != 200 {
			b.Fatalf("%s: %d %s", target, rec.Code, rec.Body.String())
		}
	}
	pages := []struct {
		name   string
		h      func(*Server) func(*http.Request) (any, error)
		target string
	}{
		{"summary", func(s *Server) func(*http.Request) (any, error) { return s.inforceSummary }, "/api/inforce/summary?" + url.Values{"line": {"fia"}}.Encode()},
		{"layouts", func(s *Server) func(*http.Request) (any, error) { return s.layouts }, "/api/layouts"},
		{"doc", func(s *Server) func(*http.Request) (any, error) { return s.getDoc }, "/api/doc?" + url.Values{"kind": {"liability"}, "path": {filepath.Join(model, "fia.yaml")}, "product": {"fia"}}.Encode()},
	}
	for _, p := range pages {
		b.Run(p.name, func(b *testing.B) {
			for range 3 {
				get(p.h, p.target)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				get(p.h, p.target)
			}
		})
	}
}
