//go:build audit

package yamlx

import (
	"testing"
)

// RewriteMoves (the text `actuarigo upgrade` writes) must read back as the
// tree ApplyMoves builds from the old text (what the loader reads).
func auditCompare(t *testing.T, name, src string, moves []Move) {
	t.Helper()
	out, made, err := RewriteMoves([]byte(src), moves)
	if err != nil {
		t.Fatalf("%s: RewriteMoves: %v", name, err)
	}
	got, err := parseNode(out, "")
	if err != nil {
		t.Fatalf("%s: rewritten text does not parse: %v\n%s", name, err, out)
	}
	want, _ := parseNode([]byte(src), "")
	if _, err := ApplyMoves(want, moves); err != nil {
		t.Fatalf("%s: ApplyMoves: %v", name, err)
	}
	if g, w := canon(got), canon(want); g != w {
		t.Errorf("%s: made %v\nrewritten text:\n%s\nreads as  %s\nloader has %s", name, made, out, g, w)
	}
}

func TestAuditRewriteMovesNestedToNewTopBlock(t *testing.T) {
	moves := []Move{
		{From: "lapse_by_policy_year", To: "lapse.rates_by_policy_year"},
		{From: "universal_life.lapse_scalar_while_guaranteed", To: "lapse.scalar_while_guaranteed"},
	}
	src := `basis_name: x
universal_life:
  lapse_scalar_while_guaranteed: 0.8
  no_lapse_guarantee_years: 10
  target_premium: 100
discount_rate: 0.05
`
	auditCompare(t, "ul key first, no top-level lapse key", src, moves)
	src2 := `universal_life:
  target_premium: 100
  lapse_scalar_while_guaranteed: 0.8
  no_lapse_guarantee_years: 10
lapse_by_policy_year: [0.05]
`
	auditCompare(t, "ul block before top-level lapse key", src2, moves)
}

func canon(n *Node) string { b, _ := n.Canonical(); return string(b) }
