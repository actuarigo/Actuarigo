package gui

import (
	"path/filepath"
	"testing"
)

func TestRelToAndResolve(t *testing.T) {
	base := filepath.FromSlash("/data/actuarigo/config")
	abs := filepath.FromSlash("/data/actuarigo/examples/mp.csv")
	rel := relTo(base, abs)
	if rel != "../examples/mp.csv" {
		t.Fatalf("relTo = %q", rel)
	}
	if got := resolve(base, rel); got != abs {
		t.Fatalf("resolve = %q, want %q", got, abs)
	}
	for _, p := range []string{"", "none", "already/relative.yaml"} {
		if relTo(base, p) != p || (p != "already/relative.yaml" && resolve(base, p) != p) {
			t.Errorf("%q should pass through unchanged", p)
		}
	}
}

// relInside writes a file in the folder relative and one outside absolute.
func TestRelInside(t *testing.T) {
	base := filepath.FromSlash("/data/model")
	in, out := filepath.FromSlash("/data/model/inforce/mp.csv"), filepath.FromSlash("/home/me/Downloads/sunset.txt")
	if got := relInside(base, in); got != "inforce/mp.csv" {
		t.Errorf("inside: %q", got)
	}
	if got := relInside(base, out); got != out {
		t.Errorf("outside: %q", got)
	}
}
