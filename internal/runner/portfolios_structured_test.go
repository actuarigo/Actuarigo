package runner

import "testing"

// The pool's lines count structured holdings by structure (AM2c), and say
// nothing with none, so a run without them logs as before.
func TestStructuredCount(t *testing.T) {
	if got := structuredCount(nil); got != "" {
		t.Errorf("none: %q", got)
	}
	if got, want := structuredCount(map[string]int{"clo": 1, "cmbs": 2}), ", 3 structured (cmbs 2, clo 1)"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
