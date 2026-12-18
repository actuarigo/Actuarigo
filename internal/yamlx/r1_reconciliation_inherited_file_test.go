package yamlx

import (
	"os"
	"path/filepath"
	"testing"
)

// A child opened by a relative path that extends its base by an absolute
// path: the base's relative table path must still name the file beside the
// base.
func TestR1AuditExtendsAbsoluteBaseRelativeChild(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "base"), 0o755)
	os.MkdirAll(filepath.Join(root, "child"), 0o755)
	base := filepath.Join(root, "base", "b.yaml")
	os.WriteFile(base, []byte("mortality:\n  table: t.csv\n"), 0o644)
	os.WriteFile(filepath.Join(root, "child", "c.yaml"), []byte("extends: "+base+"\n"), 0o644)
	t.Chdir(root)
	doc, _, _, err := LoadMerged("child/c.yaml", []string{"mortality.table"})
	if err != nil {
		t.Fatal(err)
	}
	got := Rel("child/c.yaml", doc.Get("mortality").Get("table").Str)
	want := filepath.Join("base", "t.csv")
	ga, _ := filepath.Abs(got)
	wa, _ := filepath.Abs(want)
	if ga != wa {
		t.Errorf("base's table resolves to %s, want %s", ga, wa)
	}
}
