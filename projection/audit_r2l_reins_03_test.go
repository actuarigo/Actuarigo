//go:build audit

package projection

import (
	"testing"

	"github.com/actuarigo/actuarigo/reinsurance"
)

// Probe: CededAt (the GUI's reinsurance check) on a treaty set the docs say
// is never compared (in-force only 80% beside new business only 80%).
func TestAuditCededAtScopedPair(t *testing.T) {
	inf := coinsurance("inforce", 0.8, 0.1)
	inf.AppliesTo = reinsurance.ScopeInforceOnly
	nb := coinsurance("nb", 0.8, 0.1)
	nb.AppliesTo = reinsurance.ScopeNewBusinessOnly
	ts := &reinsurance.Treaties{Treaties: []*reinsurance.Treaty{inf, nb}, SourceFile: "t.yaml"}
	if err := ts.CheckBands(""); err != nil {
		t.Fatalf("band check refuses: %v", err)
	}
	ceded, kept := CededAt(ts, ProductWholeLife, 100000)
	if kept < 0 {
		t.Errorf("CededAt 100,000: ceded %v, kept %v", ceded, kept)
	}
}
