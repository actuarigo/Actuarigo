//go:build audit

package assumptions

import (
	"os"
	"path/filepath"
	"testing"
)

func r1write(t *testing.T, s string) string {
	dir := t.TempDir()
	base, _ := filepath.Abs(filepath.Join("..", "testdata", "liability_assumptions_wl.yaml"))
	p := filepath.Join(dir, "over.yaml")
	if err := os.WriteFile(p, []byte("format_version: 2\nextends: "+base+"\n"+s), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAuditR1MaturityAgeFromInforce(t *testing.T) {
	b, err := LoadBasis(r1write(t, "maturity_age: {from_inforce: mat, default: 0}\n"))
	if err != nil {
		t.Fatal(err)
	}
	bad := 0
	for _, cell := range []string{"100", "85.5", "85.99", "-3", "400"} {
		pb, err := b.For(Policy{Sex: Male, IssueAge: 40, Attrs: map[string]string{"mat": cell}})
		t.Logf("mat=%s: MaturityAge %d err %v", cell, pb.MaturityAge, err)
		if cell != "100" && err == nil {
			bad++
		}
	}
	_, err = LoadBasis(r1write(t, "maturity_age: 85.5\n"))
	t.Logf("yaml 85.5: %v", err)
	if bad > 0 {
		t.Fatalf("%d in-force maturity ages the YAML check refuses were accepted", bad)
	}
}
