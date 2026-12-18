package projection

// RecordValues are what a per-record reserve reads of one policy's
// projection (the VM-20 net premium reserve per record, read by the
// reporting tree): the policy's summary and the few numbers of its monthly
// output that reserve reads. A run hands them to RunOptions.OnValues, in
// input order, for each policy Detail wants when RunOptions.DetailValues is
// set, in place of the policy's whole monthly output; they are copied in
// the worker while the buffer is its own (copyFrom).
type RecordValues struct {
	ModelPointID string
	Summary      Summary
	// NPR says the policy's buffer has the VM-20 NPR columns
	// (CashFlows.NPR); OpeningCredit, DETDeathsPE and DETDeathsCSO are
	// theirs (NPRFlows).
	NPR                                      bool
	OpeningCredit, DETDeathsPE, DETDeathsCSO float64
	// DET says the deterministic exclusion test's premium columns are
	// there (as long as the NPR's), DETNet and DETGross their sums over
	// the months, added in month order.
	DET              bool
	DETNet, DETGross float64
	// DeferredPremium says the buffer has the deferred premium asset
	// column (CashFlows.DeferredPremium), DeferredPremiumOpening its value
	// at the valuation date.
	DeferredPremium        bool
	DeferredPremiumOpening float64
	// Measures are RunOptions.RecordMeasure's numbers for the policy, nil
	// without one.
	Measures []float64
}

// copyFrom fills v's numbers from cf, the buffer the policy was just
// projected into.
func (v *RecordValues) copyFrom(cf *CashFlows) {
	if f := cf.NPR; f != nil {
		v.NPR = true
		v.OpeningCredit, v.DETDeathsPE, v.DETDeathsCSO = f.OpeningCredit, f.DETDeathsPE, f.DETDeathsCSO
		if len(f.DETNetPremiums) == len(f.MinimumNPR) {
			v.DET = true
			for t := range f.DETNetPremiums {
				v.DETNet += f.DETNetPremiums[t]
				v.DETGross += f.DETGrossPremiums[t]
			}
		}
	}
	if d := cf.DeferredPremium; d != nil {
		v.DeferredPremium, v.DeferredPremiumOpening = true, d.Opening
	}
}
