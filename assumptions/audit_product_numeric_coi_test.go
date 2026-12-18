package assumptions

import (
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAuditInheritedNumericCOIFilename(t *testing.T) {
	dir := t.TempDir()
	childDir := filepath.Join(dir, "sensitivity")
	if err := os.Mkdir(childDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(p, body string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	table := filepath.Join(dir, "2026")
	write(table, "attained_age,rate\n40,2\n50,6\n")
	base := filepath.Join(dir, "base.yaml")
	write(base, `format_version: 2
universal_life:
  coi:
    table: {file: "2026", between: interpolate}
`)
	child := filepath.Join(childDir, "basis.yaml")
	write(child, "format_version: 2\nextends: ../base.yaml\n")
	for _, p := range []string{base, child} {
		b, err := LoadBasis(p)
		if err != nil || b == nil {
			t.Fatalf("%s: load COI table %s: %v", p, table, err)
		}
		pb, err := b.For(Policy{IssueAge: 45})
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		// At age 45 linear interpolation halfway between 2 and 6 is 4.
		if got := pb.UniversalLife.COITable.Qx(45, 1); got != 4 {
			t.Errorf("%s: COI %v, want 4 per thousand", p, got)
		}
		if !slices.ContainsFunc(b.InputFiles, func(x yamlx.PathValue) bool { return x.Path == table }) {
			t.Errorf("%s: COI table missing from declared inputs: %v", p, b.InputFiles)
		}
	}
}
