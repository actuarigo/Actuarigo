package yamlx

import (
	"path/filepath"
	"testing"
)

// Resolve and RelTo are each other's inverse: "none" and empty are kept,
// .. paths and trailing slashes come back clean.
func TestResolveRelToRoundTrip(t *testing.T) {
	dir := filepath.FromSlash("/model/projections")
	for _, c := range []struct{ written, abs string }{
		{"liability.yaml", "/model/projections/liability.yaml"},
		{"../shared/basis.yaml", "/model/shared/basis.yaml"},
		{"../../outside/x.csv", "/outside/x.csv"},
		{"inforce/", "/model/projections/inforce"},
		{"none", "none"},
		{"", ""},
	} {
		abs := filepath.FromSlash(c.abs)
		if got := Resolve(dir, c.written); got != abs {
			t.Errorf("Resolve(%q) = %q, want %q", c.written, got, abs)
		}
		want := filepath.ToSlash(filepath.Clean(c.written))
		if c.written == "" || c.written == "none" {
			want = c.written
		}
		if got := RelTo(dir, Resolve(dir, c.written)); got != want {
			t.Errorf("RelTo(Resolve(%q)) = %q, want %q", c.written, got, want)
		}
		if c.abs != "" && c.abs != "none" {
			if got := Resolve(dir, RelTo(dir, abs)); got != abs {
				t.Errorf("Resolve(RelTo(%q)) = %q", abs, got)
			}
		}
	}
	// A trailing slash on the folder changes nothing; an absolute path is
	// cleaned and kept absolute.
	if got := RelTo(dir+string(filepath.Separator), filepath.FromSlash("/model/projections/a.yaml")); got != "a.yaml" {
		t.Errorf("trailing slash: %q", got)
	}
	if got := Resolve(dir, filepath.FromSlash("/model/x/../y.yaml")); got != filepath.FromSlash("/model/y.yaml") {
		t.Errorf("absolute: %q", got)
	}
	// A relative path against an absolute folder cannot be made relative:
	// it is kept.
	if got := RelTo(dir, "a/b.yaml"); got != "a/b.yaml" {
		t.Errorf("relative kept: %q", got)
	}
}
