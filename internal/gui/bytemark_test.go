package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const byteMark = "\ufeff"

// markYAML puts a UTF-8 byte-order mark at the start of every YAML file
// under dir, as Windows Notepad's "UTF-8 with BOM" does.
func markYAML(t *testing.T, dir string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !isYAML(p) {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(p, append([]byte(byteMark), raw...), 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Every fixture of every kind, each file starting with a byte-order mark,
// opens with the values it has without one, and saved with no edit is what
// the file without the mark is saved as (the same bytes, but for an older
// format's: TestRoundTripEveryFixture), the mark kept.
func TestByteOrderMarkRoundTrip(t *testing.T) {
	td, plain := copyTree(t), copyTree(t)
	markYAML(t, td)
	s, sp := &Server{}, &Server{}
	fx := fixtures(t, plain)
	if len(fx) < 10 {
		t.Fatalf("%d fixtures", len(fx))
	}
	for q, kind := range fx {
		rel, _ := filepath.Rel(plain, q)
		p := filepath.Join(td, rel)
		d, want := apiGetDoc(t, s, kind, p, ""), apiGetDoc(t, sp, kind, q, "")
		// The whole answer, so the page starts as it does without the mark
		// (the errors sorted: their order varies from one open to the next).
		for _, r := range []*docResp{&d, &want} {
			slices.Sort(r.Errors)
			slices.SortFunc(r.Messages, func(a, b message) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) })
		}
		a, _ := json.Marshal(d)
		b, _ := json.Marshal(want)
		if x, y := strings.ReplaceAll(string(a), td, ""), strings.ReplaceAll(string(b), plain, ""); x != y {
			t.Errorf("%s: opens otherwise than without the mark:\n%s", rel, firstDiff([]byte(strings.ReplaceAll(y, ",", ",\n")), []byte(strings.ReplaceAll(x, ",", ",\n"))))
		}
		out := apiSaveDoc(t, s, reqFrom(d, ""))
		if out["saved"] != true {
			t.Errorf("%s (%s): not saved: %v", rel, kind, out["errors"])
			continue
		}
		if out := apiSaveDoc(t, sp, reqFrom(want, "")); out["saved"] != true {
			t.Errorf("%s (%s) without the mark: not saved: %v", rel, kind, out["errors"])
			continue
		}
		after, _ := os.ReadFile(p)
		wantText, _ := os.ReadFile(q)
		if string(after) != byteMark+string(wantText) {
			t.Errorf("%s (%s): saved otherwise than without the mark:\n%s", rel, kind, firstDiff([]byte(byteMark+string(wantText)), after))
		}
	}
}

// An edit of such a file changes that value alone and keeps the one mark;
// a UTF-16 file is refused in words that name the encoding.
func TestByteOrderMarkEditAndUTF16(t *testing.T) {
	td := copyTree(t)
	const kind = docLiability
	p := filepath.Join(td, "liability_assumptions.yaml")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	markYAML(t, td)
	s := &Server{}
	d := apiGetDoc(t, s, kind, p, "")
	req := reqFrom(d, "")
	req.Values["discount_rate"] = 0.0123
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Fatalf("not saved: %v", out)
	}
	after, _ := os.ReadFile(p)
	if !bytes.HasPrefix(after, []byte(byteMark)) || bytes.Count(after, []byte(byteMark)) != 1 || !bytes.Contains(after, []byte("0.0123")) {
		t.Errorf("after an edit:\n%.200q", after)
	}
	if bytes.Equal(after[len(byteMark):], raw) {
		t.Error("the edit was not written")
	}

	if err := os.WriteFile(p, []byte("\xff\xfea\x00:\x00 \x001\x00\n\x00"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	handle(s.getDoc)(rec, httptest.NewRequest("GET", "/api/doc?"+url.Values{"kind": {string(kind)}, "path": {p}}.Encode(), nil))
	if rec.Code == 200 || !strings.Contains(rec.Body.String(), "not saved as UTF-8 text") {
		t.Errorf("UTF-16: %d %s", rec.Code, rec.Body.String())
	}
}

// A model whose every YAML file starts with the mark runs, and its results
// are up to date, also when each file is saved again with the same bytes
// (the recorded hashes are of the files as they are on disk). A file that
// only loses its mark is a changed file: its bytes differ.
func TestByteOrderMarkFreshness(t *testing.T) {
	s, runFile, out := runServer(t)
	model := filepath.Dir(runFile)
	markYAML(t, model)
	if rec := s.call("POST", "/api/run", map[string]any{"path": runFile}); rec.Code != 200 {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	if st := waitRun(t, s); st.Error != "" {
		t.Fatal(st.Error)
	}
	last, ok := readRunFolder(out)
	if !ok {
		t.Fatal("no run folder")
	}
	_, inputs, err := readRunInputs(disk, filepath.Join(last.Dir, runInputsFile))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, in := range inputs {
		if raw, err := os.ReadFile(in.path); err == nil && isYAML(in.path) && bytes.HasPrefix(raw, []byte(byteMark)) {
			n++
			touch(t, in.path)
		}
	}
	if n < 2 {
		t.Fatalf("the run read %d marked files", n)
	}
	if got := s.freshnessOf(disk, &last, model, s.version); got.State != freshUpToDate {
		t.Errorf("each file saved again as it was: %+v", got)
	}
	raw, _ := os.ReadFile(runFile)
	os.WriteFile(runFile, bytes.TrimPrefix(raw, []byte(byteMark)), 0o644)
	if got := s.freshnessOf(disk, &last, model, s.version); got.State != freshOutOfDate || got.First != "run.yaml changed" {
		t.Errorf("a run file that lost its mark: %+v", got)
	}
}

// The cache keeps a marked file's place in an extends chain: its second
// read is served, not loaded again.
func TestByteOrderMarkExtendsCached(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "child.yaml")
	if err := os.WriteFile(p, []byte(byteMark+"extends: base.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := &parseCache{}
	first := c.extendsOf(p)
	n := c.loads
	if again := c.extendsOf(p); first.base == "" || first.stop || again != first || c.loads != n {
		t.Errorf("first %+v, again %+v; %d loads, then %d", first, again, n, c.loads)
	}
}
