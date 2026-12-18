package yamlx

import (
	"strings"
	"testing"
)

// Patch.Set keeps the comment after an inline value when the new value is
// inline too.
func TestAuditPatchKeepsTrailingComment(t *testing.T) {
	for _, value := range []string{"1", "'a # b'", `"a \"note\" # b"`, "'it''s # literal'", "it's plain", `"prix spécifié # note"`, `{s: "a # b"}`} {
		for _, note := range []string{"", "  # keep me", "  # the owner's \"pricing memo\"", "  # see \"pricing memo\""} {
			src := "a: " + value + note + "\nb: 2\n"
			p, err := NewPatch([]byte(src))
			if err != nil {
				t.Fatal(err)
			}
			if err := p.Set("a", func(string) string { return " 5" }, nil); err != nil {
				t.Fatal(err)
			}
			want := "a: 5\nb: 2\n"
			if note != "" {
				want = "a: 5" + strings.Repeat(" ", len(value)+1) + strings.TrimLeft(note, " ") + "\nb: 2\n"
			}
			if got := string(p.Bytes()); got != want {
				t.Errorf("Set a=5 on %q: got %q, want %q", src, got, want)
			}
		}
	}
}
