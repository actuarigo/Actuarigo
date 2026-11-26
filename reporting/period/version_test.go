package period

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// OT2d (VB01_11e QA): period.yaml's format version is read before its
// keys, so a newer file is "upgrade actuarigo", never an unknown key; a
// version 1 or 2 file reads, a version 1 file with a re-opening's blobs
// (written before version 2) too; a file is written at 2 only when its
// history carries the blobs.
func TestPeriodFormatVersion(t *testing.T) {
	const body = "valuation_date: \"2026-03-31\"\nlabel: 2026 Q1\nprior: none\nbases: []\nentities: []\ninputs: {}\n" +
		"model: {projection: p.yaml, reserves: none, nonforfeiture: none, financials: none}\nengine: e\ncreated: \"2026-04-01T00:00:00Z\"\nsigned: null\n"
	const history = "history:\n  - {reason: r, at: \"2026-04-02T00:00:00Z\", signed: abc, balances: " + testBlobHash + "}\n"
	write := func(text string) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, PeriodFile), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	_, err := readMeta(write("format_version: 3\n" + body + "a_key_of_version_3: x\n"))
	if err == nil || !strings.Contains(err.Error(), "format_version 3 is newer than this version of actuarigo reads (2): upgrade actuarigo") {
		t.Errorf("a version 3 file: %v", err)
	}
	for text, want := range map[string]int{body: 1, "format_version: 1\n" + body + history: 1, "format_version: 2\n" + body + history: 2} {
		m, err := readMeta(write(text))
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		if m.FormatVersion != want {
			t.Errorf("read at %d, want %d", m.FormatVersion, want)
		}
		if got, wantW := m.version(), map[bool]int{true: 2, false: 1}[len(m.History) > 0]; got != wantW {
			t.Errorf("written at %d, want %d", got, wantW)
		}
	}
	// Written back: 1 without the history keys, 2 with them.
	dir := write("format_version: 1\n" + body + history)
	m, err := readMeta(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := (&Period{Dir: dir, Meta: m}).writeMeta(); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, PeriodFile)); !strings.Contains(string(raw), "\nformat_version: 2\n") {
		t.Errorf("written:\n%s", raw)
	}
	m.History = nil
	m.FormatVersion = 1
	if err := (&Period{Dir: dir, Meta: m}).writeMeta(); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, PeriodFile)); !strings.Contains(string(raw), "\nformat_version: 1\n") {
		t.Errorf("written:\n%s", raw)
	}
}

// testBlobHash is a blob hash's length of hex.
const testBlobHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
