//go:build audit

package gui

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// gui-rb-av-06: the lapse scalar while guaranteed, with no zero-AV rates.
func TestAuditSGLapseScalarWords(t *testing.T) {
	u, err := assumptions.ReadGuarantees([]byte("secondary_guarantees:\n  - {name: s, kind: specified_premium, lifetime: true, specified_premium_annual: 1200}\nscalar_while_guaranteed: 0.5\n"), "")
	if err != nil {
		t.Fatal(err)
	}
	txt := guaranteesText(u)
	t.Logf("read-back: %s", txt)
	if strings.Contains(txt, "While a guarantee holds, policies lapse at 0.5 × the base lapse rate") && !strings.Contains(txt, "above") {
		t.Errorf("read-back says the scalar applies while a guarantee holds; the engine (newGuaranteeLapse) applies it only while the account value is above 0, and a policy the guarantee holds at a zero account value lapses at the base rate unscaled: %q", txt)
	}
}
