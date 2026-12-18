package gui

import (
	"os"
	"strings"
	"testing"
)

// TestProjectionDatesPlain: the projection page's Dates are this
// projection's own, plain fields (PJ3a, D3): its file holds no source
// menu and none of the words of a value taken from elsewhere.
func TestProjectionDatesPlain(t *testing.T) {
	raw, err := os.ReadFile("web/pages/projection_dates.js")
	if err != nil {
		t.Fatal(err)
	}
	low := strings.ToLower(string(raw))
	for _, w := range []string{"inherit", "only this projection", "sourcemenu", "source_menu", "sources:", "onsource", "menuat", "menufield", "revert"} {
		if strings.Contains(low, w) {
			t.Errorf("projection_dates.js holds %q: Dates are plain fields with no source menu and no inheritance", w)
		}
	}
}
