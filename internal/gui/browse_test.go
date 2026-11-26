package gui

import (
	"encoding/json"
	"io/fs"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

// deniedFiles is the disk with one folder that cannot be listed, as macOS
// answers for Downloads before the app is allowed in (the tests run as
// root, so a chmod would not do).
type deniedFiles struct {
	Files
	denied string
}

func (d deniedFiles) ReadDir(dir string) ([]fs.DirEntry, error) {
	if dir == d.denied {
		return nil, &fs.PathError{Op: "open", Path: dir, Err: fs.ErrPermission}
	}
	return d.Files.ReadDir(dir)
}

// browseAt calls /api/browse on a server.
func browseAt(t *testing.T, s *Server, params url.Values) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.browse(rec, httptest.NewRequest("GET", "/api/browse?"+params.Encode(), nil))
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s: %v", rec.Body, err)
	}
	return rec.Code, out
}

// The picker's listing: the shortcuts (the model folder, Home and the
// home's Downloads), ~ for home, a file's folder with the file picked, a
// typed path that does not exist, and a folder that cannot be listed.
func TestBrowse(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	model := filepath.Join(root, "model")
	for _, d := range []string{filepath.Join(home, "Downloads"), filepath.Join(home, "pack"), model} {
		os.MkdirAll(d, 0o755)
	}
	os.WriteFile(filepath.Join(home, "pack", "sunset.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(model, "projection.yaml"), []byte("lines_of_business: []\n"), 0o644)
	os.WriteFile(filepath.Join(model, "run.yaml"), []byte("projection: projection.yaml\n"), 0o644)
	t.Setenv("HOME", home)
	s := &Server{prefs: prefs{RunFile: filepath.Join(model, "run.yaml")}, fs: deniedFiles{Disk(), filepath.Join(home, "Downloads")}}

	code, r := browseAt(t, s, url.Values{"dir": {"~"}})
	if code != 200 || r["dir"] != home {
		t.Fatalf("~: %d %v", code, r)
	}
	places := map[string]string{}
	for _, p := range r["places"].([]any) {
		m := p.(map[string]any)
		places[m["label"].(string)] = m["path"].(string)
	}
	if places["Model folder"] != model || places["Home"] != home || places["Downloads"] != filepath.Join(home, "Downloads") || places["Desktop"] != "" {
		t.Errorf("places %v", places)
	}

	if _, r := browseAt(t, s, url.Values{"dir": {"~/pack/sunset.txt"}, "exact": {"1"}}); r["dir"] != filepath.Join(home, "pack") || r["file"] != "sunset.txt" || r["parent_name"] != "home" {
		t.Errorf("a file: %v", r)
	}
	if code, r := browseAt(t, s, url.Values{"dir": {filepath.Join(home, "nowhere")}, "exact": {"1"}}); code != 400 || r["permission"] == true {
		t.Errorf("a typed path that does not exist: %d %v", code, r)
	}
	if _, r := browseAt(t, s, url.Values{"dir": {filepath.Join(home, "nowhere")}}); r["dir"] != home {
		t.Errorf("a start that does not exist walks up: %v", r)
	}
	if code, r := browseAt(t, s, url.Values{"dir": {filepath.Join(home, "Downloads")}}); code != 400 || r["permission"] != true {
		t.Errorf("a folder that cannot be listed: %d %v", code, r)
	}
}
