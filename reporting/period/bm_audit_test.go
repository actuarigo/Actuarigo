//go:build audit

package period

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditOwnEarnedRateMessageUsesPlainLabels(t *testing.T) {
	m, dir := ownLinesModel(t, false)
	re := filepath.Join(dir, "reporting/re.yaml")
	raw := readText(t, re)
	without := strings.Replace(raw, "financials: ../financials.yaml\n", "", 1)
	if raw == without {
		t.Fatal("fixture no longer has its own financials setup")
	}
	write(t, re, without)
	m.Financials = ""
	_, err := folderOf(t, m, ownB).New(m, "2026-01-31", "")
	if err == nil || !strings.Contains(err.Error(), "earned rate") {
		t.Fatalf("expected specific own-line earned-rate setup error, got %v", err)
	}
	if strings.Contains(err.Error(), "-financials") || strings.Contains(err.Error(), "NIER") {
		t.Fatalf("own-line setup error uses a CLI flag or unexplained jargon: %v", err)
	}
}
