package yamlx

import "testing"

// Flow's contract: "a string plain when it reads back as the same string,
// else double-quoted".
func TestAuditFlowStringReadsBackAsString(t *testing.T) {
	for _, s := range []string{".5", ".25", ".inf", ".Inf", ".nan"} {
		f := (&Node{Kind: ScalarNode, IsStr: true, Str: s}).Flow()
		n, err := parseNode([]byte("k: "+f+"\n"), "")
		if err != nil {
			t.Errorf("Flow(%q) = %s does not parse: %v", s, f, err)
			continue
		}
		if v := n.Get("k"); !v.IsStr || v.Str != s {
			t.Errorf("Flow(%q) = %s reads back as a number (Raw %q), not the string", s, f, v.Raw)
		}
	}
}
