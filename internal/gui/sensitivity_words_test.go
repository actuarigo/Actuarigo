package gui

import "testing"

// TestSensitivityChoiceWords: a choice's own words are its page's labels,
// never the engine's value (P10): the corridor's GPT and None.
func TestSensitivityChoiceWords(t *testing.T) {
	for _, f := range assumptionFields {
		if f.Key != "universal_life.corridor" {
			continue
		}
		for v, want := range map[string]string{"gpt": "GPT", "none": "None"} {
			if got := valueText(f, "ul", "", v); got != want {
				t.Errorf("corridor %s reads %q, want %q", v, got, want)
			}
		}
		return
	}
	t.Fatal("no corridor field")
}
