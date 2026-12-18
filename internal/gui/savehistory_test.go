package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A save that puts a file back to what it was earlier in the session
// writes it as it was then, byte for byte (comments, spelling); another
// session (a new server) writes the GUI's own text.
func TestSaveBackWritesTheEarlierText(t *testing.T) {
	td := copyTree(t)
	p := filepath.Join(td, "liability_assumptions.yaml")
	orig, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	// A hand-written spelling the save would not write.
	text := strings.Replace(string(orig), "discount_rate: 0.05", "discount_rate: 0.0500", 1)
	if text == string(orig) {
		t.Fatal("no discount_rate: 0.05 in the fixture")
	}
	os.WriteFile(p, []byte(text), 0o644)
	set := func(s *Server, v any) []byte {
		t.Helper()
		req := reqFrom(apiGetDoc(t, s, docLiability, p, "preneed"), "preneed")
		req.Values["discount_rate"] = v
		if out := apiSaveDoc(t, s, req); out["saved"] != true {
			t.Fatalf("not saved: %v", out["errors"])
		}
		raw, _ := os.ReadFile(p)
		return raw
	}
	s := &Server{}
	if got := set(s, 0.06); bytes.Equal(got, []byte(text)) || !strings.Contains(string(got), "discount_rate: 0.06") {
		t.Fatalf("0.06 not written:\n%s", got)
	}
	if got := set(s, 0.05); string(got) != text {
		t.Errorf("put back in the same session, not the file as it was:\n%s", firstDiff([]byte(text), got))
	}
	set(s, 0.06)
	if got := set(&Server{}, 0.05); string(got) == text || !strings.Contains(string(got), "discount_rate: 0.05") {
		t.Errorf("put back in another session: want the GUI's own text:\n%s", got)
	}
}

// An earlier text is written back only when it says exactly the same: a
// value that differs, a key outside the schema, a key only one of them
// writes (at its default too, either way), a feature's block, all count;
// the comparison never ignores them.
func TestSameDocumentIsExact(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "liability_assumptions_endowment.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	with := func(s string) []byte { return append(append([]byte{}, raw...), []byte("\n"+s)...) }
	for _, c := range []struct {
		name string
		a, b []byte
	}{
		{"a value", with("discount_rate: 0.06\n"), with("discount_rate: 0.07\n")},
		{"a key outside the schema", with("not_a_key: 1\n"), raw},
		{"a key outside the schema, added", raw, with("not_a_key: 1\n")},
		{"a key the earlier text writes at its default, left out", with("premium:\n  type: fixed_amount\n"), raw},
		{"a key written at its default where the earlier text gave none", raw, with("premium:\n  type: fixed_amount\n")},
		{"a number written at its default where the earlier text gave none", raw, with("maturity_age: 0\n")},
		{"a feature's block (loans), added", raw, with("policy_loans:\n  overloan_lapse: true\n")},
		{"a feature's block (loans), left out", with("policy_loans:\n  overloan_lapse: true\n"), raw},
		{"a key at its default beside a value that differs", with("discount_rate: 0.06\n"), with("discount_rate: 0.07\npremium:\n  type: fixed_amount\n")},
	} {
		if sameDocument(c.a, c.b) {
			t.Errorf("%s: read as the same", c.name)
		}
	}
}

// A file changed outside the app between two saves (edited in a text
// editor) is never overwritten with a text the session remembers of it.
func TestSaveForgetsAFileChangedOutside(t *testing.T) {
	td := copyTree(t)
	p := filepath.Join(td, "liability_assumptions.yaml")
	orig, _ := os.ReadFile(p)
	set := func(s *Server, v any) []byte {
		t.Helper()
		req := reqFrom(apiGetDoc(t, s, docLiability, p, "preneed"), "preneed")
		req.Values["discount_rate"] = v
		if out := apiSaveDoc(t, s, req); out["saved"] != true {
			t.Fatalf("not saved: %v", out["errors"])
		}
		raw, _ := os.ReadFile(p)
		return raw
	}
	s := &Server{}
	set(s, 0.06)
	// Edited outside: a comment, and discount_rate typed back by hand.
	edited := strings.Replace(string(orig), "discount_rate: 0.05", "discount_rate: 0.06", 1) + "# edited by hand\n"
	os.WriteFile(p, []byte(edited), 0o644)
	got := set(s, 0.05)
	if bytes.Equal(got, orig) || !strings.Contains(string(got), "# edited by hand") {
		t.Errorf("a file edited outside the app was overwritten with the remembered text:\n%s", firstDiff([]byte(edited), got))
	}
}
