package modeltables

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/tables"
)

// write puts data at path (its folder made).
func write(t *testing.T, path, data string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// treeOf lists the files under dir, slash paths from it.
func treeOf(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out
}

const (
	plainCSV  = "issue_age,rate\n40,0.01\n41,0.02\n"
	taggedCSV = "# actuarigo table: 1\n# name: Budget\n# kind: lapse\nyear,rate\n1,0.05\n"
)

// D16: one file, several, into a subfolder; the same bytes twice is one
// file; different bytes get _2 (then _3), never over the file there; a
// non-CSV and a CSV with a bad header line are refused, nothing copied; a
// CSV with no header lines is copied as it is.
func TestAddCSVs(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "model")
	src := filepath.Join(dir, "from")
	a := write(t, filepath.Join(src, "a.csv"), plainCSV)
	b := write(t, filepath.Join(src, "b.csv"), taggedCSV)

	one, err := AddCSVs(Disk, root, "", []string{a})
	if err != nil || len(one.Files) != 1 || one.Files[0].State != AddCopied || one.Files[0].Link != "tables/a.csv" || one.Refused != 0 {
		t.Fatalf("one: %+v %v", one, err)
	}
	if one.Words != "Added a.csv to this model's tables folder." {
		t.Errorf("one's words %q", one.Words)
	}
	if raw, _ := os.ReadFile(filepath.Join(root, "tables", "a.csv")); string(raw) != plainCSV {
		t.Errorf("a CSV with no header lines was not copied as it is: %q", raw)
	}

	// The same bytes again: the one file.
	again, _ := AddCSVs(Disk, root, "", []string{a})
	if g := again.Files[0]; g.State != AddInModel || g.Link != "tables/a.csv" || g.Words != "a.csv is already in this model's tables folder: that copy is used." {
		t.Errorf("again: %+v", g)
	}

	// Several, into a subfolder.
	sub, err := AddCSVs(Disk, root, "lapse/vm20", []string{a, b})
	if err != nil || len(sub.Files) != 2 || sub.Files[0].Link != "tables/lapse/vm20/a.csv" || sub.Files[1].Link != "tables/lapse/vm20/b.csv" {
		t.Fatalf("into a subfolder: %+v %v", sub, err)
	}
	if sub.Words != "Added a.csv and b.csv to this model's tables folder." {
		t.Errorf("several's words %q", sub.Words)
	}

	// A different budget.csv: _2, then _3; the same _2 again is _2.
	write(t, filepath.Join(root, "tables", "budget.csv"), "x,y\n1,2\n")
	budget := write(t, filepath.Join(src, "budget.csv"), plainCSV)
	r, _ := AddCSVs(Disk, root, "", []string{budget})
	if g := r.Files[0]; g.State != AddRenamed || g.Link != "tables/budget_2.csv" || g.Words != "budget.csv was added as budget_2.csv: the model already has a different budget.csv." {
		t.Errorf("a taken name: %+v", g)
	}
	if r.Words != "budget.csv was added as budget_2.csv: the model already has a different budget.csv." {
		t.Errorf("the line %q", r.Words)
	}
	if raw, _ := os.ReadFile(filepath.Join(root, "tables", "budget.csv")); string(raw) != "x,y\n1,2\n" {
		t.Error("the model's budget.csv was overwritten")
	}
	if g := mustAdd(t, root, budget); g.State != AddInModel || g.Link != "tables/budget_2.csv" {
		t.Errorf("the renamed copy again: %+v", g)
	}
	write(t, budget, taggedCSV)
	if g := mustAdd(t, root, budget); g.State != AddRenamed || g.Link != "tables/budget_3.csv" {
		t.Errorf("a third budget.csv: %+v", g)
	}

	// Refused: not a CSV, a bad header line, not text, empty; nothing copied.
	before := treeOf(t, filepath.Join(root, "tables"))
	bad := []struct{ file, data, reason string }{
		{"notes.txt", plainCSV, "it is not a CSV file"},
		{"badhead.csv", "# actuarigo table: 1\n# shade: red\nage,rate\n1,2\n", "its header lines cannot be read"},
		{"binary.csv", "PK\x03\x04\x00\x00", "it is not a CSV file (it is not text)"},
		{"quote.csv", "a,b\n1,\"2\n", "it cannot be read as a CSV"},
		{"empty.csv", "", "it has no rows"},
	}
	var paths []string
	for _, x := range bad {
		paths = append(paths, write(t, filepath.Join(src, x.file), x.data))
	}
	rep, err := AddCSVs(Disk, root, "", append(paths, a))
	if err != nil || rep.Refused != len(bad) {
		t.Fatalf("refused: %+v %v", rep, err)
	}
	for i, x := range bad {
		g := rep.Files[i]
		if g.State != AddRefused || !strings.HasPrefix(g.Reason, x.reason) || g.File != "" || g.Words != x.file+" was not added: "+g.Reason+"." {
			t.Errorf("%s: %+v", x.file, g)
		}
	}
	if !strings.Contains(rep.Words, "notes.txt was not added: it is not a CSV file.") || !strings.HasSuffix(rep.Words, "a.csv is already in this model's tables folder: that copy is used.") {
		t.Errorf("the line %q", rep.Words)
	}
	if after := treeOf(t, filepath.Join(root, "tables")); !slices.Equal(before, after) {
		t.Errorf("refused files changed the tables folder: %v, was %v", after, before)
	}

	// The call itself: no model, a folder outside tables/.
	if _, err := AddCSVs(Disk, "", "", []string{a}); err == nil {
		t.Error("no model: no error")
	}
	for _, f := range []string{"../x", "/abs", "a/../../x"} {
		if _, err := AddCSVs(Disk, root, f, []string{a}); err == nil {
			t.Errorf("folder %q: no error", f)
		}
	}
}

func mustAdd(t *testing.T, root, src string) Added {
	t.Helper()
	r, err := AddCSVs(Disk, root, "", []string{src})
	if err != nil || len(r.Files) != 1 {
		t.Fatalf("add %s: %+v %v", src, r, err)
	}
	return r.Files[0]
}

// D15: the effective tag rules.
func TestEffectiveTags(t *testing.T) {
	root := filepath.Join(t.TempDir(), "model")
	at := func(rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
	for _, c := range []struct {
		file       string
		m          yamlx.TableMetadata
		want       Tags
		folderKind string
	}{
		{file: "tables/lapse/x.csv", want: Tags{Kind: yamlx.TableKindLapse, KindFromFolder: true}},
		{file: "tables/lapse/vm20/x.csv", want: Tags{Kind: yamlx.TableKindLapse, For: "vm20", KindFromFolder: true, ForFromFolder: true}},
		{file: "tables/reinvestment/x.csv", want: Tags{Kind: yamlx.TableKindOther, For: "reinvestment", ForFromFolder: true}},
		{file: "tables/reinvestment/deeper/x.csv", want: Tags{Kind: yamlx.TableKindOther, For: "reinvestment", ForFromFolder: true}},
		{file: "tables/Mortality_Improvement/x.csv", want: Tags{Kind: yamlx.TableKindImprovement, KindFromFolder: true}},
		{file: "tables/other/x.csv", want: Tags{Kind: yamlx.TableKindOther, For: "other", ForFromFolder: true}},
		// A header's kind over a folder's kind.
		{file: "tables/lapse/x.csv", m: yamlx.TableMetadata{Kind: yamlx.TableKindMortality}, want: Tags{Kind: yamlx.TableKindMortality}},
		{file: "tables/lapse/vm20/x.csv", m: yamlx.TableMetadata{Kind: yamlx.TableKindMortality}, want: Tags{Kind: yamlx.TableKindMortality, For: "vm20", ForFromFolder: true}},
		// A header's "for" with a folder's kind.
		{file: "tables/lapse/vm20/x.csv", m: yamlx.TableMetadata{For: "preneed"}, want: Tags{Kind: yamlx.TableKindLapse, For: "preneed", KindFromFolder: true}},
		{file: "tables/reinvestment/x.csv", m: yamlx.TableMetadata{For: "life"}, want: Tags{Kind: yamlx.TableKindOther, For: "life"}},
		// A file at tables/ itself, and outside it: the header's only.
		{file: "tables/x.csv", want: Tags{Kind: yamlx.TableKindOther}},
		{file: "tables/x.csv", m: yamlx.TableMetadata{Kind: yamlx.TableKindLapse, For: "life"}, want: Tags{Kind: yamlx.TableKindLapse, For: "life"}},
		{file: "config/lapse/x.csv", want: Tags{Kind: yamlx.TableKindOther}},
	} {
		if got := EffectiveTags(root, at(c.file), c.m); got != c.want {
			t.Errorf("%s with %+v: %+v, want %+v", c.file, c.m, got, c.want)
		}
	}
	if got := EffectiveTags("", at("tables/lapse/x.csv"), yamlx.TableMetadata{}); got != (Tags{Kind: yamlx.TableKindOther}) {
		t.Errorf("no model: %+v", got)
	}
}

// The moved library code reads the shipped tables as before: each with
// its path, name, kind, source and SHA-256; use copies, then uses the same
// copy, and never overwrites the model's own version.
func TestLibraryAndUse(t *testing.T) {
	lib := Library()
	if len(lib) == 0 {
		t.Fatal("no shipped tables")
	}
	for _, lt := range lib {
		raw, _ := fs.ReadFile(tables.Library, lt.Path)
		sum := sha256.Sum256(raw)
		if lt.Err != nil || lt.Name == "" || lt.SHA256 != hex.EncodeToString(sum[:]) || !slices.Contains(yamlx.TableKinds, lt.Kind) || lt.KindLabel == "" {
			t.Errorf("%s: %+v", lt.Path, lt)
		}
	}
	vbt, ok := LibraryAt("USA_Mortality/2015_vbt_anb.csv")
	if !ok || vbt.Kind != yamlx.TableKindMortality || vbt.For != "life" {
		t.Fatalf("the 2015 VBT: %+v", vbt)
	}
	root := t.TempDir()
	if in, _, _ := InModel(Disk, root, vbt); in {
		t.Error("in the model before use")
	}
	u, err := Use(Disk, root, vbt, "")
	if err != nil || u.State != UseCopied || u.Link != "tables/USA_Mortality/2015_vbt_anb.csv" {
		t.Fatalf("use: %+v %v", u, err)
	}
	if in, same, file := InModel(Disk, root, vbt); !in || !same || file != u.File {
		t.Errorf("after use: %v %v %s", in, same, file)
	}
	if again, _ := Use(Disk, root, vbt, filepath.Join(root, "config", "a.yaml")); again.State != UseInModel || again.Link != "../tables/USA_Mortality/2015_vbt_anb.csv" {
		t.Errorf("again: %+v", again)
	}
	write(t, u.File, plainCSV)
	if own, _ := Use(Disk, root, vbt, ""); own.State != UseOwn {
		t.Errorf("own: %+v", own)
	}
	if raw, _ := os.ReadFile(u.File); !bytes.Equal(raw, []byte(plainCSV)) {
		t.Error("the model's own version was overwritten")
	}
	if n := LibraryNameOf(filepath.Join(root, "tables", "USA_Mortality", "2015_vbt_anb.csv")); n != vbt.Name {
		t.Errorf("LibraryNameOf: %q", n)
	}
	if ModelFolder(filepath.Join(root, "config", "projection.yaml")) != root || ModelFolder(filepath.Join(root, "projection.yaml")) != root {
		t.Error("ModelFolder")
	}
}
