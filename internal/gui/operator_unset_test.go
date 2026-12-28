package gui

import (
	"path/filepath"
	"testing"
)

// TestEmptyListNotScaled: a product with an empty schedule, or none, has
// nothing for Scale and Add there, in every form a file writes it; one that
// gives a schedule does. A number its blank stands for is always scaled.
func TestEmptyListNotScaled(t *testing.T) {
	const key = "lapse.skew_by_policy_year"
	base := filepath.Join(copyTree(t), "liability_assumptions_ulsg.yaml")
	for text, want := range map[string]bool{"[]": true, "~": true, "[{value: ~}]": true, "[{sex: male, value: []}, {value: ~}]": true,
		"[0.1]": false, "[{sex: male, value: [0.1]}, {value: ~}]": false} {
		p := filepath.Join(t.TempDir(), "line.yaml")
		writeTestFile(t, p, "format_version: 2\nextends: "+base+"\nlapse:\n  skew_by_policy_year: "+text+"\n")
		own, err := readLineOwn(p, "ul")
		if err != nil {
			t.Fatal(err)
		}
		if own.unset[key] != want {
			t.Errorf("%s: %s: nothing to scale %v, want %v", key, text, own.unset[key], want)
		}
		if own.unset["mortality.scalar"] {
			t.Error("mortality.scalar: nothing to scale")
		}
	}
}
