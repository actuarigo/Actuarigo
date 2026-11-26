package gui

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// POST /api/open opens a workbook inside an output folder the app knows
// (the run file's out) with the default application, and refuses anything
// else: a CSV, a workbook outside the outputs, a way out by .. or by a
// symbolic link. An opener's failure is the request's error.
func TestOpenOutput(t *testing.T) {
	s, runFile, out := runServer(t)
	s.OpenRunFile(runFile)
	var opened []string
	s.opener = func(p string) error { opened = append(opened, p); return nil }
	outside := t.TempDir()
	for _, f := range []string{filepath.Join(out, "financial_statements.xlsx"), filepath.Join(out, "fda", "financial_statements.xlsx"),
		filepath.Join(out, "income_statement_annual.csv"), filepath.Join(outside, "other.xlsx")} {
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte("x"), 0o644)
	}
	link := filepath.Join(out, "link.xlsx")
	if err := os.Symlink(filepath.Join(outside, "other.xlsx"), link); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	for _, c := range []struct {
		path string
		code int
	}{
		{filepath.Join(out, "financial_statements.xlsx"), http.StatusOK},
		{filepath.Join(out, "fda", "financial_statements.xlsx"), http.StatusOK},
		{filepath.Join(out, "fda", "..", "financial_statements.xlsx"), http.StatusOK},
		{filepath.Join(out, "income_statement_annual.csv"), http.StatusBadRequest},
		{filepath.Join(outside, "other.xlsx"), http.StatusBadRequest},
		{filepath.Join(out, "..", filepath.Base(outside), "other.xlsx"), http.StatusBadRequest},
		{link, http.StatusBadRequest},
		{filepath.Join(out, "missing.xlsx"), http.StatusBadRequest},
		{"", http.StatusBadRequest},
	} {
		if rec := s.call("POST", "/api/open", map[string]string{"path": c.path}); rec.Code != c.code {
			t.Errorf("%s: %d %s, want %d", c.path, rec.Code, rec.Body, c.code)
		}
	}
	if len(opened) != 3 {
		t.Errorf("opened %q, want the three workbooks in the outputs", opened)
	}
	s.opener = func(string) error { return os.ErrPermission }
	if rec := s.call("POST", "/api/open", map[string]string{"path": filepath.Join(out, "financial_statements.xlsx")}); rec.Code != http.StatusInternalServerError {
		t.Errorf("a failing opener: %d %s", rec.Code, rec.Body)
	}
}
