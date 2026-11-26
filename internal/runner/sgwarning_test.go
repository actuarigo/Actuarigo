package runner

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reserves"
)

// A line with a secondary guarantee block on account_value or cash_value
// is warned that the reserve ignores the guarantee (USL02_1 1h).
func TestSecondaryGuaranteeReserveWarning(t *testing.T) {
	withSG := &assumptions.Basis{UniversalLife: &assumptions.UniversalLife{SecondaryGuarantees: make([]assumptions.SecondaryGuarantee, 1)}}
	noSG := &assumptions.Basis{UniversalLife: &assumptions.UniversalLife{}}
	for _, c := range []struct {
		method string
		basis  *assumptions.Basis
		want   bool
	}{
		{"account_value", withSG, true}, {"cash_value", withSG, true}, {"pv_cash_flows", withSG, false},
		{"account_value", noSG, false}, {"account_value", &assumptions.Basis{}, false},
	} {
		got := secondaryGuaranteeReserveWarning(&reserves.Basis{Method: c.method}, c.basis)
		if (got != "") != c.want || (c.want && !strings.Contains(got, "ignores the secondary guarantee")) {
			t.Errorf("%s: %q", c.method, got)
		}
	}
	if secondaryGuaranteeReserveWarning(nil, withSG) != "" {
		t.Error("no reserve basis: warned")
	}
}
