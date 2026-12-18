//go:build audit

package assumptions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A format 2 file's lapse.additive out of range is refused naming the key
// the file has (lapse.additive), not the format 1 key lapse_additive.
func TestR1AuditLapseAdditiveMessageNamesKey(t *testing.T) {
	dir := t.TempDir()
	base, _ := filepath.Abs(filepath.Join("..", "testdata", "liability_assumptions.yaml"))
	p := filepath.Join(dir, "over.yaml")
	if err := os.WriteFile(p, []byte("format_version: 2\nextends: "+base+"\nlapse:\n  additive: 2\n  scalar: -1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadBasis(p)
	if err == nil {
		t.Fatal("loaded")
	}
	msg := err.Error()
	t.Log(msg)
	if !strings.Contains(msg, "lapse.additive") || !strings.Contains(msg, "lapse.scalar") {
		t.Fatalf("error does not name lapse.additive / lapse.scalar:\n%s", msg)
	}
}
