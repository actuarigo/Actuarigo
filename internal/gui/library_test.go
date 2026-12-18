package gui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/tables"
)

// libraryUseCall is POST /api/library/use's answer (a failed call fails
// the test).
func libraryUseCall(t *testing.T, s *Server, req libraryUseReq) libraryUseResp {
	t.Helper()
	raw, _ := json.Marshal(req)
	rec := httptest.NewRecorder()
	handle(s.libraryUse)(rec, httptest.NewRequest("POST", "/api/library/use", bytes.NewReader(raw)))
	if rec.Code != http.StatusOK {
		t.Fatalf("use %+v: %d %s", req, rec.Code, rec.Body)
	}
	var out libraryUseResp
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// CL4a item 5: the list is read from the embedded files' headers: 24
// tables, each with its path, name, a kind on the list, a source, its
// SHA-256 and a shape; the 2015 VBT with its date.
func TestLibraryList(t *testing.T) {
	ts := library()
	if len(ts) != 24 {
		t.Fatalf("%d tables in the library, want 24", len(ts))
	}
	for _, lt := range ts {
		raw, err := fs.ReadFile(tables.Library, lt.Path)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		if lt.Error != "" || lt.Name == "" || lt.Source == "" || lt.Shape == "" || lt.SHA256 != hex.EncodeToString(sum[:]) ||
			!slices.Contains(yamlx.TableKinds, lt.Kind) || lt.KindLabel == "" {
			t.Errorf("%s: %+v", lt.Path, lt)
		}
	}
	vbt, ok := libraryAt("USA_Mortality/2015_vbt_anb.csv")
	if !ok || vbt.Date != "2015-07-01" || vbt.Kind != yamlx.TableKindMortality || vbt.For != "life" || vbt.Name != "2015 VBT, age nearest birthday" {
		t.Errorf("the 2015 VBT: %+v", vbt)
	}
	if !strings.HasPrefix(vbt.Shape, "Rows: ") {
		t.Errorf("the 2015 VBT's shape: %q", vbt.Shape)
	}
	for _, lt := range ts {
		if lt.Date != "" && lt.Path != vbt.Path {
			t.Errorf("%s has a date of its own, %s: only the 2015 VBT has one today", lt.Path, lt.Date)
		}
	}
	if k := tableKindChoices(); len(k) != len(yamlx.TableKinds) || k[len(k)-1].Label != "Other" {
		t.Errorf("the kinds: %+v", k)
	}
}

// libraryGet is GET /api/library's answer.
func libraryGet(t *testing.T, s *Server) libraryResp {
	t.Helper()
	r := s.call("GET", "/api/library", nil)
	var out libraryResp
	if r.Code != http.StatusOK {
		t.Fatalf("library: %d %s", r.Code, r.Body)
	}
	decodeBody(t, r.Body.Bytes(), &out)
	return out
}

// entryAt is the listed entry for path.
func entryAt(t *testing.T, l libraryResp, p string) libraryEntry {
	t.Helper()
	for _, e := range l.Tables {
		if e.Path == p {
			return e
		}
	}
	t.Fatalf("%s is not listed", p)
	return libraryEntry{}
}

// CL4a items 6 and 7, on a blank model: using a library table copies it
// to tables/<its path> at the model's root and links it from the file that
// will name it, a link the assumption loader opens; a second use is the
// same one file; a changed copy is the model's own, never overwritten.
func TestLibraryUse(t *testing.T) {
	s, root, _ := makeServer(t, nil)
	where := filepath.Join(root, "models")
	os.MkdirAll(where, 0o755)
	r := s.call("POST", "/api/models/new", map[string]any{"name": "Blank", "where": where})
	var made makeModelResp
	decodeBody(t, r.Body.Bytes(), &made)
	if r = s.call("POST", "/api/models/open", map[string]any{"path": filepath.Join(where, "Blank")}); r.Code != http.StatusOK {
		t.Fatalf("open: %d %s", r.Code, r.Body)
	}
	model := filepath.Join(where, "Blank")
	if got := s.libraryRoot(); got != model {
		t.Fatalf("the model's folder %q, want %q", got, model)
	}
	const p = "USA_Mortality/2015_vbt_anb.csv"
	l := libraryGet(t, s)
	if !l.Model || len(l.Kinds) != len(yamlx.TableKinds) || len(l.Tables) != 24 {
		t.Fatalf("the library: model %v, %d kinds, %d tables", l.Model, len(l.Kinds), len(l.Tables))
	}
	if e := entryAt(t, l, p); e.InModel || e.Same {
		t.Errorf("before use: %+v", e)
	}
	from := filepath.Join(model, "config", "assumptions", "term.yaml")
	use := libraryUseCall(t, s, libraryUseReq{Path: p, From: from})
	copyAt := filepath.Join(model, "tables", "USA_Mortality", "2015_vbt_anb.csv")
	if use.State != libraryCopied || use.File != copyAt || use.Link != "../../tables/USA_Mortality/2015_vbt_anb.csv" || use.Words == "" {
		t.Fatalf("use: %+v", use)
	}
	shipped, _ := fs.ReadFile(tables.Library, p)
	if raw, err := os.ReadFile(copyAt); err != nil || !bytes.Equal(raw, shipped) {
		t.Fatalf("the copy: %v", err)
	}
	writeTestFile(t, from, "mortality:\n  table: "+use.Link+"\n")
	b, err := assumptions.LoadBasis(from)
	if err != nil {
		t.Fatalf("the assumption loader on the link: %v", err)
	}
	if b == nil {
		t.Fatal("no basis")
	}
	if e := entryAt(t, libraryGet(t, s), p); !e.InModel || !e.Same || e.File != copyAt {
		t.Errorf("after use: %+v", e)
	}
	// Twice: the one file, used as it is.
	again := libraryUseCall(t, s, libraryUseReq{Path: p, From: filepath.Join(model, "config", "assumptions", "wl.yaml")})
	if again.State != libraryInModel || again.File != copyAt || again.Link != use.Link {
		t.Errorf("used again: %+v", again)
	}
	if got := treeOf(t, filepath.Join(model, "tables")); strings.Join(got, "|") != "USA_Mortality/|USA_Mortality/2015_vbt_anb.csv" {
		t.Errorf("the model's tables folder: %v", got)
	}
	// A changed copy is the model's own: left as it is, its link given.
	mine := []byte("# actuarigo table: 1\n# name: mine\nsex,smoker,issue_age,policy_year,rate\nM,,0,1,0.001\n")
	os.WriteFile(copyAt, mine, 0o644)
	own := libraryUseCall(t, s, libraryUseReq{Path: p})
	if own.State != libraryOwn || own.File != copyAt || own.Link != "tables/USA_Mortality/2015_vbt_anb.csv" || !strings.Contains(own.Words, "its own version") {
		t.Errorf("over a changed copy: %+v", own)
	}
	if raw, _ := os.ReadFile(copyAt); !bytes.Equal(raw, mine) {
		t.Error("the model's own version was overwritten")
	}
	if e := entryAt(t, libraryGet(t, s), p); !e.InModel || e.Same {
		t.Errorf("a changed copy: %+v", e)
	}
	// Not a library table: refused, nothing written.
	r = s.call("POST", "/api/library/use", libraryUseReq{Path: "../tables.go"})
	if r.Code == http.StatusOK {
		t.Errorf("a path outside the library was used: %s", r.Body)
	}
}

// CL4a item 8: the table page saves a kind and a for on a user's table as
// its two header lines and reads them back; a table saved with neither has
// no tag lines.
func TestTablePageTags(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tables", "mine.csv")
	s := &Server{}
	write := func(m *yamlx.TableMetadata) string {
		t.Helper()
		raw, _ := json.Marshal(tableWriteReq{Path: path, Key: "mortality.table", Header: []string{"attained_age", "rate"}, Rows: [][]string{{"0", "0.001"}, {"1", "0.002"}}, Metadata: m})
		rec := httptest.NewRecorder()
		handle(s.tableWrite)(rec, httptest.NewRequest("POST", "/api/table/write", bytes.NewReader(raw)))
		if rec.Code != http.StatusOK {
			t.Fatalf("write: %d %s", rec.Code, rec.Body)
		}
		out, _ := os.ReadFile(path)
		return string(out)
	}
	plain := write(&yamlx.TableMetadata{Name: "mine", Source: "User supplied", Units: yamlx.TableUnitRate})
	for _, line := range []string{"# kind", "# for", "# table date"} {
		if strings.Contains(plain, line) {
			t.Errorf("a table saved with no tags has %q:\n%s", line, plain)
		}
	}
	tagged := write(&yamlx.TableMetadata{Name: "mine", Kind: yamlx.TableKindMortality, For: "preneed", Source: "User supplied", Units: yamlx.TableUnitRate})
	if !strings.Contains(tagged, "# name: mine\n# kind: mortality\n# for: preneed\n# source: User supplied\n") || strings.Count(tagged, "# kind") != 1 {
		t.Errorf("tagged:\n%s", tagged)
	}
	g := readTableGrid(path)
	if g.Error != "" || g.Metadata.Kind != yamlx.TableKindMortality || g.Metadata.For != "preneed" {
		t.Errorf("read back: %+v (%s)", g.Metadata, g.Error)
	}
	// The tags taken off again: no tag lines.
	untagged := write(&yamlx.TableMetadata{Name: "mine", Source: "User supplied", Units: yamlx.TableUnitRate})
	if strings.Contains(untagged, "# kind") || strings.Contains(untagged, "# for") || untagged != plain {
		t.Errorf("untagged:\n%s\nwant\n%s", untagged, plain)
	}
	if _, err := assumptions.LoadSelectUltimateCSV(path); err != nil {
		t.Errorf("the loader on the saved table: %v", err)
	}
	// The input says what it takes, and the kinds a page may tag with.
	if in := inputOf("mortality.table", false, ""); in.TableKind != yamlx.TableKindMortality || len(in.TagKinds) != len(yamlx.TableKinds) {
		t.Errorf("the mortality table's input: kind %q, %d kinds", in.TableKind, len(in.TagKinds))
	}
}

// CL4a item 9: the table inputs that declare a kind declare one on the
// list: the mortality tables mortality, the improvement scale mortality
// improvement, the lapse tables lapse; every other declares none.
func TestTableKindsDeclared(t *testing.T) {
	want := map[string]string{
		"mortality.table": yamlx.TableKindMortality, "mortality.toward.table": yamlx.TableKindMortality,
		"mortality.improvement": yamlx.TableKindImprovement, "lapse.rates_table": yamlx.TableKindLapse,
	}
	for _, f := range assumptionFields {
		if f.TableKind == "" {
			continue
		}
		if !slices.Contains(yamlx.TableKinds, f.TableKind) {
			t.Errorf("%s declares %q, not a kind on the list", f.Key, f.TableKind)
		}
		mortality, improvement, lapse := strings.HasSuffix(f.Key, "mortality") || strings.HasSuffix(f.Key, "mortality.table") || f.Key == "mortality.toward.table",
			f.Key == "mortality.improvement", strings.Contains(f.Key, "lapse")
		if !mortality && !improvement && !lapse {
			t.Errorf("%s declares %q: only the mortality, improvement and lapse tables declare a kind", f.Key, f.TableKind)
		}
	}
	for k, kind := range want {
		if f, ok := fieldByKey(k); !ok || f.TableKind != kind {
			t.Errorf("%s declares %q, want %q", k, f.TableKind, kind)
		}
	}
}
