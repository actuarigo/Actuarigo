package compile

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// Settings of a regime no active plan uses are kept, not refused: a basis
// turned off keeps its settings in the file. The compiler says so once, as
// information, so a misspelled regime name is still seen.
func TestUnusedSettingsKept(t *testing.T) {
	c := &compiler{setup: reporting.Setup{Settings: map[string]map[string]any{"ebs": {"coc_rate": 0.06}, "ifrs17": {"ra": "coc"}}}}
	if err := c.checkSettingsRegimes(nil); err != nil {
		t.Fatalf("unused settings refused: %v", err)
	}
	if len(c.unusedSettings) != 2 || !strings.Contains(c.unusedSettings[0], "ebs") || !strings.Contains(c.unusedSettings[1], "ifrs17") {
		t.Fatalf("unused settings not said: %q", c.unusedSettings)
	}
}
