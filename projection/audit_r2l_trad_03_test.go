//go:build audit

package projection

import (
	"strings"
	"testing"
)

// trad-03: a layout giving riders as a constant list (every record holds
// these riders) and mapping no rider_amounts reads every record with no
// rider at all, silently: pairRiders turns each missing amount into N.
// Expected: either the riders are attached (held with no amount, as a
// blank entry is in every other form) or the layout/record is refused.
func TestAuditRidersConstantListNoAmounts(t *testing.T) {
	const layoutPath = "../testdata/inforce/actuarigo_riders.yaml"
	rows := csvRows(t, "../testdata/modelpoints_riders_term.csv")
	l := riderLayout(t, layoutPath, map[string]string{"riders": "{value: [ADB]}"})
	mps, err := ReadInforce(strings.NewReader(writeCSV(t, rows)), l, ProductTerm)
	if err != nil {
		return // refused: acceptable
	}
	held := 0
	for _, mp := range mps {
		held += len(mp.Riders.Attached)
	}
	if held == 0 {
		t.Errorf("riders: {value: [ADB]} with no rider_amounts: %d records read, none holds ADB, no error", len(mps))
	}
	// Even a name the basis does not define passes, since nothing is held.
	l = riderLayout(t, layoutPath, map[string]string{"riders": "{value: [NO_SUCH_RIDER]}"})
	if _, err := ReadInforce(strings.NewReader(writeCSV(t, rows)), l, ProductTerm); err == nil {
		t.Logf("riders: {value: [NO_SUCH_RIDER]} reads with no error")
	}
}
