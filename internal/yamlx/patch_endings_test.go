package yamlx

import (
	"strings"
	"testing"
)

func TestPatchLineEndings(t *testing.T) {
	for _, sep := range []string{"\n", "\r\n"} {
		raw := "# heading" + sep + "fields:" + sep + "  a: 1 # note" + sep + "  b: 2" + sep + "# tail\n"
		p, err := NewPatch([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if string(p.Bytes()) != raw {
			t.Fatal("no-op changed the file")
		}
		if err := p.Set("fields.b", func(string) string { return " 3" }, nil); err != nil {
			t.Fatal(err)
		}
		if err := p.Set("fields.c", func(string) string { return "\n    d: 4" }, nil); err != nil {
			t.Fatal(err)
		}
		want := strings.Replace(raw, "b: 2", "b: 3"+sep+"  c:"+sep+"    d: 4", 1)
		if string(p.Bytes()) != want {
			t.Fatalf("got %q, want %q", p.Bytes(), want)
		}
	}
}

// Removing a file's last key keeps its final line ending, CRLF too.
func TestDeleteLastKeyLineEndings(t *testing.T) {
	for _, sep := range []string{"\n", "\r\n"} {
		p, err := NewPatch([]byte("a: 1" + sep + sep + "b: 2" + sep))
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Delete("b"); err != nil {
			t.Fatal(err)
		}
		if got, want := string(p.Bytes()), "a: 1"+sep; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
