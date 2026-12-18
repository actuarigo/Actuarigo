package gui

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// treeOf lists the files and folders under dir, relative, sorted (folders
// end in /).
func treeOf(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		r, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			r += "/"
		}
		out = append(out, filepath.ToSlash(r))
		return nil
	})
	sort.Strings(out)
	return out
}

// makeServer is a server on model M (root/M, a packaged model with
// run.yaml), its preferences and home under root; files nil is the disk.
func makeServer(t *testing.T, files Files) (s *Server, root, m string) {
	t.Helper()
	root = t.TempDir()
	m = filepath.Join(root, "M")
	writeTestFile(t, filepath.Join(m, "config", "projection.yaml"), "format_version: 2\ncreated_with: \"0.0.9\"\nlines_of_business: []\n")
	writeTestFile(t, filepath.Join(m, "config", "run.yaml"), "projection: projection.yaml\nout: ../output\n")
	s, err := New(filepath.Join(m, "config", "run.yaml"), Options{ConfigDir: filepath.Join(root, "prefs"), HomeDir: root, Version: "9.9.9", Files: files})
	if err != nil {
		t.Fatal(err)
	}
	return s, root, m
}

// New model writes one file, config/projection.yaml, emptyModelFile's
// text: no run file, nothing else. An empty folder of the name is used; a
// folder that is not empty refuses it, nothing written; a bad name too.
func TestNewModel(t *testing.T) {
	s, root, _ := makeServer(t, nil)
	where := filepath.Join(root, "models")
	os.MkdirAll(where, 0o755)

	r := s.call("POST", "/api/models/new", map[string]any{"name": "Pricing 2026", "where": where})
	var resp makeModelResp
	decodeBody(t, r.Body.Bytes(), &resp)
	dst := filepath.Join(where, "Pricing 2026")
	if r.Code != http.StatusOK || resp.Projection != filepath.Join(dst, "config", "projection.yaml") {
		t.Fatalf("new model: %d %s", r.Code, r.Body)
	}
	if got := strings.Join(treeOf(t, dst), "|"); got != "config/|config/projection.yaml" {
		t.Errorf("the new model's folder holds %s, want config/projection.yaml only", got)
	}
	if raw, _ := os.ReadFile(resp.Projection); string(raw) != emptyModelFile("9.9.9") {
		t.Errorf("the model file:\n%s\nwant\n%s", raw, emptyModelFile("9.9.9"))
	}

	// A folder of that name that is not empty: refused, nothing written.
	r = s.call("POST", "/api/models/new", map[string]any{"name": "Pricing 2026", "where": where})
	if r.Code != http.StatusConflict || !strings.Contains(r.Body.String(), "There is already a folder named Pricing 2026 there. Choose another name.") {
		t.Errorf("a clash: %d %s", r.Code, r.Body)
	}
	busy := filepath.Join(where, "Busy")
	writeTestFile(t, filepath.Join(busy, "notes.txt"), "mine\n")
	r = s.call("POST", "/api/models/new", map[string]any{"name": "Busy", "where": where})
	if r.Code != http.StatusConflict || strings.Join(treeOf(t, busy), "|") != "notes.txt" {
		t.Errorf("a clash with a folder of files: %d %s, it holds %v", r.Code, r.Body, treeOf(t, busy))
	}

	// An empty folder of the name is used.
	empty := filepath.Join(where, "Empty")
	os.MkdirAll(empty, 0o755)
	if r = s.call("POST", "/api/models/new", map[string]any{"name": "Empty", "where": where}); r.Code != http.StatusOK || strings.Join(treeOf(t, empty), "|") != "config/|config/projection.yaml" {
		t.Errorf("an empty folder: %d %s, %v", r.Code, r.Body, treeOf(t, empty))
	}

	// Names: / and \ refused; Where must be a folder.
	for _, n := range []string{"a/b", `a\b`, "..", " "} {
		if r = s.call("POST", "/api/models/new", map[string]any{"name": n, "where": where}); r.Code == http.StatusOK {
			t.Errorf("name %q was taken", n)
		}
	}
	// A Where that does not exist is made, the folders above it too (CL3
	// item 4); a Where under a file cannot be, and says so.
	deep := filepath.Join(root, "gone", "deeper")
	if r = s.call("POST", "/api/models/new", map[string]any{"name": "X", "where": deep}); r.Code != http.StatusOK || strings.Join(treeOf(t, filepath.Join(root, "gone")), "|") != "deeper/|deeper/X/|deeper/X/config/|deeper/X/config/projection.yaml" {
		t.Errorf("no such Where: %d %s, %v", r.Code, r.Body, treeOf(t, filepath.Join(root, "gone")))
	}
	writeTestFile(t, filepath.Join(root, "afile"), "x\n")
	if r = s.call("POST", "/api/models/new", map[string]any{"name": "X", "where": filepath.Join(root, "afile", "below")}); r.Code == http.StatusOK || !strings.Contains(r.Body.String(), "There is no folder") {
		t.Errorf("a Where under a file: %d %s", r.Code, r.Body)
	}
	// Save model as keeps its rule: Where must be a folder that exists.
	if r = s.call("POST", "/api/models/copy", map[string]any{"name": "C", "where": filepath.Join(root, "other")}); r.Code == http.StatusOK || !strings.Contains(r.Body.String(), "There is no folder") {
		t.Errorf("Save model as to no such Where: %d %s", r.Code, r.Body)
	}
}

// Save model as copies the model's files but not its run history (D9):
// no output folder, store or closes folder; a link inside stays relative;
// links outside are absolute and reach their files, and are listed; each
// run file's out resolves inside the copy; created_with is this version;
// comments are kept.
func TestCopyModel(t *testing.T) {
	s, root, m := makeServer(t, nil)
	cfg := filepath.Join(m, "config")
	writeTestFile(t, filepath.Join(cfg, "projection.yaml"), "format_version: 2\ncreated_with: \"0.0.9\"\nvaluations:\n  - name: stat\n    file: valuations/stat.yaml\nlines_of_business: []\n")
	writeTestFile(t, filepath.Join(cfg, "valuations", "stat.yaml"), "format_version: 1\ncloses: ../../closes_custom\n")
	writeTestFile(t, filepath.Join(m, "closes_custom", "notes.txt"), "a close\n")
	writeTestFile(t, filepath.Join(m, "output", "run_1", "summary.csv"), "a,b\n")
	writeTestFile(t, filepath.Join(cfg, "store", "blobs", "ab"), "blob\n")
	writeTestFile(t, filepath.Join(m, "tables", "mort.csv"), "age,q\n")
	writeTestFile(t, filepath.Join(root, "shared", "lapse.csv"), "year,rate\n")
	abs := filepath.Join(root, "shared", "abs.csv")
	writeTestFile(t, abs, "year,rate\n")
	writeTestFile(t, filepath.Join(cfg, "liab.yaml"), "# the product's assumptions\nmortality:\n  table: ../tables/mort.csv # inside\nlapse:\n  table: \"../../shared/lapse.csv\"\nexpenses:\n  table: "+abs+"\n")
	writeTestFile(t, filepath.Join(cfg, "other.yaml"), "projection: projection.yaml\nout: "+filepath.Join(root, "elsewhere")+"\n")
	os.MkdirAll(filepath.Join(m, "notes"), 0o755) // an empty folder: kept

	where := filepath.Join(root, "copies")
	os.MkdirAll(where, 0o755)
	r := s.call("POST", "/api/models/copy", map[string]any{"name": "M copy", "where": where})
	var resp makeModelResp
	decodeBody(t, r.Body.Bytes(), &resp)
	dst := filepath.Join(where, "M copy")
	if r.Code != http.StatusOK || resp.Projection != filepath.Join(dst, "config", "projection.yaml") {
		t.Fatalf("copy: %d %s", r.Code, r.Body)
	}
	want := "config/|config/liab.yaml|config/other.yaml|config/projection.yaml|config/run.yaml|config/valuations/|config/valuations/stat.yaml|notes/|tables/|tables/mort.csv"
	if got := strings.Join(treeOf(t, dst), "|"); got != want {
		t.Errorf("the copy holds\n%s\nwant\n%s", got, want)
	}
	lapse := filepath.Join(root, "shared", "lapse.csv")
	if got := strings.Join(resp.Outside, "|"); got != strings.Join([]string{abs, lapse}, "|") {
		t.Errorf("outside: %q", resp.Outside)
	}
	raw, _ := os.ReadFile(filepath.Join(dst, "config", "liab.yaml"))
	text := string(raw)
	if !strings.Contains(text, "# the product's assumptions") || !strings.Contains(text, "table: ../tables/mort.csv # inside") ||
		!strings.Contains(text, "table: "+lapse) || !strings.Contains(text, "table: "+abs) {
		t.Errorf("the copied assumptions:\n%s", text)
	}
	raw, _ = os.ReadFile(resp.Projection)
	if !strings.Contains(string(raw), `created_with: "9.9.9"`) || strings.Contains(string(raw), "0.0.9") {
		t.Errorf("the copy's model file:\n%s", raw)
	}
	for _, rf := range []string{"run.yaml", "other.yaml"} {
		p := filepath.Join(dst, "config", rf)
		f, err := runner.LoadRunFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if out, _ := filepath.Abs(f.Options(p).Out); !inside(dst, out) {
			t.Errorf("%s's out %q resolves to %s, outside the copy", rf, f.Out, out)
		}
	}
	// The original is as it was.
	if _, err := os.Stat(filepath.Join(m, "output", "run_1", "summary.csv")); err != nil {
		t.Error(err)
	}

	// Inside the model's own folder: refused.
	if r = s.call("POST", "/api/models/copy", map[string]any{"name": "inner", "where": m}); r.Code == http.StatusOK {
		t.Errorf("a copy inside the model: %d %s", r.Code, r.Body)
	}
}

// failingWrites fails the nth write and every one after.
type failingWrites struct {
	Files
	n, calls atomic.Int32
}

func (f *failingWrites) Write(path string, data []byte) error {
	if f.calls.Add(1) >= f.n.Load() {
		return errors.New("disk full")
	}
	return f.Files.Write(path, data)
}

func (f *failingWrites) WriteFrom(path string, r io.Reader) error {
	if f.calls.Add(1) >= f.n.Load() {
		return errors.New("disk full")
	}
	return f.Files.WriteFrom(path, r)
}

// A failure part-way through Save model as leaves no new folder, and
// nothing else touched.
func TestCopyModelFailure(t *testing.T) {
	fw := &failingWrites{Files: Disk()}
	fw.n.Store(1 << 30)
	s, root, m := makeServer(t, fw)
	writeTestFile(t, filepath.Join(m, "tables", "a", "mort.csv"), "age,q\n")
	writeTestFile(t, filepath.Join(m, "tables", "b", "lapse.csv"), "year,rate\n")
	where := filepath.Join(root, "copies")
	os.MkdirAll(where, 0o755)
	fw.n.Store(3)
	r := s.call("POST", "/api/models/copy", map[string]any{"name": "Broken", "where": where})
	if r.Code == http.StatusOK || !strings.Contains(r.Body.String(), "disk full") {
		t.Fatalf("the copy: %d %s", r.Code, r.Body)
	}
	if fw.calls.Load() < 3 {
		t.Fatalf("only %d writes: the failure was not part-way", fw.calls.Load())
	}
	if got := treeOf(t, where); len(got) != 0 {
		t.Errorf("a failed copy left %v", got)
	}
	if got := strings.Join(treeOf(t, m), "|"); got != "config/|config/projection.yaml|config/run.yaml|tables/|tables/a/|tables/a/mort.csv|tables/b/|tables/b/lapse.csv" {
		t.Errorf("the model was touched: %s", got)
	}

	// New model, failing at its one write: nothing left either.
	fw.calls.Store(0)
	fw.n.Store(1)
	if r = s.call("POST", "/api/models/new", map[string]any{"name": "New", "where": where}); r.Code == http.StatusOK {
		t.Fatalf("new model: %d %s", r.Code, r.Body)
	}
	if got := treeOf(t, where); len(got) != 0 {
		t.Errorf("a failed new model left %v", got)
	}
}

// New model and Save model as are refused while a run is going.
func TestMakeModelBusy(t *testing.T) {
	s, root, _ := makeServer(t, nil)
	release, err := s.holdJob("a test's job")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for _, url := range []string{"/api/models/new", "/api/models/copy"} {
		r := s.call("POST", url, map[string]any{"name": "N", "where": root})
		if r.Code != http.StatusConflict || !strings.Contains(r.Body.String(), "A run is going") {
			t.Errorf("%s while a job is held: %d %s", url, r.Code, r.Body)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "N")); err == nil {
		t.Error("a folder was made while a job was held")
	}
}

// wholeReads refuses a whole-file Read of the files named, so a test sees
// they are streamed (Open and WriteFrom), never held whole.
type wholeReads struct {
	Files
	refuse map[string]bool
}

func (f wholeReads) Read(path string) ([]byte, error) {
	if f.refuse[path] {
		return nil, errors.New("read whole: " + path)
	}
	return f.Files.Read(path)
}

// Save model as of a model with a file larger than the copy's buffer
// (CL3 item 5): the file is streamed, never read whole, and the copy is
// byte for byte the original.
func TestCopyModelLargeFile(t *testing.T) {
	refuse := map[string]bool{}
	s, root, m := makeServer(t, wholeReads{Files: Disk(), refuse: refuse})
	big := make([]byte, 3<<20+17) // over io.Copy's 32 KiB buffer, many times
	for i := range big {
		big[i] = byte(i*7 + i/4099)
	}
	src := filepath.Join(m, "config", "inforce", "big.csv")
	os.MkdirAll(filepath.Dir(src), 0o755)
	if err := os.WriteFile(src, big, 0o644); err != nil {
		t.Fatal(err)
	}
	refuse[src] = true
	where := filepath.Join(root, "copies")
	os.MkdirAll(where, 0o755)
	r := s.call("POST", "/api/models/copy", map[string]any{"name": "Big", "where": where})
	if r.Code != http.StatusOK {
		t.Fatalf("the copy: %d %s", r.Code, r.Body)
	}
	got, err := os.ReadFile(filepath.Join(where, "Big", "config", "inforce", "big.csv"))
	if err != nil || string(got) != string(big) {
		t.Fatalf("the copied file: %d bytes (%v), want the original's %d byte for byte", len(got), err, len(big))
	}
	if left := treeOf(t, filepath.Join(where, "Big", "config", "inforce")); strings.Join(left, "|") != "big.csv" {
		t.Errorf("the copy's folder holds %v (a temporary file left?)", left)
	}
}
