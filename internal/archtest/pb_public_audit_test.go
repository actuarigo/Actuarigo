//go:build audit

package archtest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func pbAuditRead(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// PB-B05: the legacy text is returned as part of the VM-20 term method's name.
func TestAuditPBVM20LabelVettingText(t *testing.T) {
	src := pbAuditRead(t, "reserves/us_stat_vm20_npr.go")
	if regexp.MustCompile(`(?m)return "VM-20 NPR, Term.*unvetted, not a statutory filing`).MatchString(src) {
		t.Error("VM-20 NPR term label still includes the separate short-form caution")
	}
}

// PB-B10: OFL 1.1 is the license version, not the font version.
func TestAuditPBFontVersionInNotices(t *testing.T) {
	s := pbAuditRead(t, "THIRD_PARTY_NOTICES.md")
	_, fonts, ok := strings.Cut(s, "## Fonts\n")
	if !ok {
		t.Fatal("missing fonts notice")
	}
	fonts, _, _ = strings.Cut(fonts, "\n## ")
	if !regexp.MustCompile(`(?i)IBM Plex[^\n]*(?:version|\bv[0-9])`).MatchString(fonts) {
		t.Error("IBM Plex asset version is not identified in the fonts notice")
	}
}

// PB-B11: package-relative wording does not identify the location for source builds.
func TestAuditPBAboutSourceNoticeLocation(t *testing.T) {
	s := pbAuditRead(t, "internal/gui/help.go")
	if strings.Contains(s, "in the folder Actuarigo came in") && !regexp.MustCompile(`(?im)^\s*Notices\s*=.*(?:source|repository)`).MatchString(s) {
		t.Error("About names only the packaged notice location, not the source repository root")
	}
}
