package projection

// What a reserve basis that values a fixed deferred annuity's guarantees
// (the us_stat CARVM method's surrender value hook,
// reserves/us_stat_carvm_surrender.go) reads of a contract's market value
// adjustment after its projection. Nothing here changes the projection; a
// line without such a reserve basis reads none of it.

// DeferredMVAOpening is a fixed deferred annuity's surrender value with its
// market value adjustment per policy at the valuation date (the opening cash
// value's adjusted component, before the minimum cash value), the account
// value per policy it is on, and whether the contract has an adjustment.
// Read it right after the policy's projection, before the next contract.
func (c *CashFlows) DeferredMVAOpening() (value, av float64, ok bool) {
	if c.cvs == nil {
		return 0, 0, false
	}
	v, ok := c.cvs.opening.ctx.values[fdaMVAValue]
	total := c.cvs.opening.flows.Total.AVAtTiming
	if !ok || len(v) == 0 || len(total) == 0 {
		return 0, 0, false
	}
	return v[0], total[0], true
}
