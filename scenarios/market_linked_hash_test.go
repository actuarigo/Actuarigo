package scenarios

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// A snapshot's identity covers the curve files it links: the same YAML
// over a revised curve CSV is another snapshot. One that links none keeps
// its file's hash.
func TestSnapshotHashCoversLinkedCurves(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	inline := write("inline.yaml", "valuation_date: 2026-01-31\ncurves:\n  - {name: rf, values: {1y: 0.01, 10y: 0.02}}\n")
	s, err := LoadSnapshot(inline)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(inline)
	if sum := sha256.Sum256(raw); s.SHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("an inline snapshot's hash %s is not its file's", s.SHA256)
	}
	linked := write("linked.yaml", "valuation_date: 2026-01-31\ncurves:\n  - {name: rf, file: rf.csv}\n")
	var hashes []string
	for _, body := range []string{"tenor,rate\n1y,0.01\n10y,0.02\n", "tenor,rate\n1y,0.08\n10y,0.09\n"} {
		write("rf.csv", body)
		s, err := LoadSnapshot(linked)
		if err != nil {
			t.Fatal(err)
		}
		hashes = append(hashes, s.SHA256)
	}
	if hashes[0] == hashes[1] {
		t.Errorf("a revised linked curve file keeps the snapshot hash %s", hashes[0])
	}
}
