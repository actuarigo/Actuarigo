package gui

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// Check's and a rejected record's messages name labels, not keys
// (UI02_4); a key inside a file name or a longer key is left.
func TestPlainMessage(t *testing.T) {
	label := func(name string) string {
		for _, f := range projection.Catalogue() {
			if f.Name == name {
				return f.Label
			}
		}
		t.Fatalf("no in-force field %s", name)
		return ""
	}
	mp := labelInSentence(label("modal_premium"), false)
	for _, c := range []struct{ in, want string }{
		{"P1: a new sale needs a modal_premium above 0", "P1: a new sale needs a " + mp + " above 0"},
		{"post-level term needs a positive level modal_premium.", "post-level term needs a positive level " + mp + "."},
		{"modal_premium_by_policy_year starts at 5", label("modal_premium_by_policy_year") + " starts at 5"},
		{"the file tables/modal_premium.csv cannot be read", "the file tables/modal_premium.csv cannot be read"},
		{"mortality.table: choose a table", "Mortality table: choose a table"},
	} {
		if got := plainMessage(c.in); got != c.want {
			t.Errorf("plainMessage(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	for _, msg := range []string{"P1: a new sale needs a modal_premium above 0", "x: premium.modal_factors are missing"} {
		if got := plainMessage(msg); strings.Contains(got, "modal_") {
			t.Errorf("plainMessage(%q) = %q still names a key", msg, got)
		}
	}
}
