package invariants

import "testing"

// knownFindings are the relations that fail on main, by the key a relation
// reports (relation/line/...): the spec that fixes it and the finding,
// with its first differing cell. A known finding is skipped; once it
// holds, the test fails until it is removed here. Each fix spec removes
// its own (SPEC_40a, 40c, 41, 42). An entry marked NEW is a finding of this
// suite that no spec of the wave names: the PR lists them for review.
//
// Keys are exact, not prefixes: the roll-forward's new sale failures
// depend on which months the generated records' premiums and anniversaries
// fall in, so a line can fail at one valuation date and hold at another.
//
// Only real findings go here: a relation that should hold and does not.
var knownFindings = map[string]string{
	// NEW (USL02_1 Phase 2): ISWL's contract steps moved to the
	// monthiversary, where main fails the same way at cash_flow_timing 0 (so
	// it predates this change): G027_ISWL_SINGLE_F60, a thin single premium
	// fund with a loan, coi_charges 704.4402121266, rolled forward
	// 704.4402103276 at month 12 (an anniversary): 2.6e-9 of the charge, a net
	// amount at risk about 0.013 apart on a face of 5,000,000, above the
	// round-off allowance. Not traced.
	"roll-forward/inforce/iswl_loans/2026-04-30": "ISWL with a loan rolled forward at the monthiversary step: coi_charges 1.8e-6 apart at month 12 (NEW, USL02_1 Phase 2)",
}

// knownFull are the findings only the full set (-invariants.full) shows,
// on records the pairwise set does not generate; the full set reads
// knownFindings too.
var knownFull = map[string]string{}

// check reports a relation's result: diff is "" when it holds.
func check(t *testing.T, key, diff string) {
	t.Helper()
	known, isKnown := knownFindings[key]
	if k, ok := knownFull[key]; ok && *full {
		known, isKnown = k, true
	}
	switch {
	case diff == "" && isKnown && *full:
		// The full set's records are not the pairwise set's: a known
		// finding may not show on them.
		t.Logf("%s holds on the full set (known: %s)", key, known)
	case diff == "" && isKnown:
		t.Errorf("%s holds now: remove its known finding (%s) from knownFindings", key, known)
	case diff != "" && isKnown:
		t.Skipf("known: %s\n%s", known, diff)
	case diff != "":
		t.Errorf("%s:\n%s", key, diff)
	}
}
