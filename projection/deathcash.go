package projection

// The cash value at death (IFRS 17's investment component on death of an
// account value contract): for each record, in each month, the contracts
// dying times the smaller of the death benefit paid per death and the cash
// value a surrender would pay per policy that month before any market
// value adjustment (the account value net of the surrender charge, and of
// a guarantee deficit, as a surrender is paid), whether or not any
// contract surrenders. Totaled by month into the aggregate only when the
// engine is asked (a reporting basis that separates the investment
// component): no other run writes or totals it. The positive market value
// adjustments paid on full surrender, the part of a surrender that is not
// an investment component, are totaled with it.

// DeathCashAggregate holds a group's cash value at death by month: the sum
// over its account value records of deaths × min(death benefit per death,
// cash value per policy before any MVA). Each record's policies are alike,
// so the cap is each contract's own.
type DeathCashAggregate struct {
	DeathCashValue []float64
	// SurrenderMVAGains is the positive market value adjustments paid on
	// full surrender: the sum over records of max(surrenders × (cash value
	// paid − cash value before any MVA), 0). A record's negative
	// adjustment is not netted against another's gain, as AVAggregate.MVA
	// nets them, and an adjustment on a partial withdrawal is not in it.
	SurrenderMVAGains []float64
}

// deathCashAggCols are DeathCashAggregate's monthly columns.
var deathCashAggCols = colSet[DeathCashAggregate]{
	{"DeathCashValue", func(d *DeathCashAggregate) *[]float64 { return &d.DeathCashValue }, nil},
	{"SurrenderMVAGains", func(d *DeathCashAggregate) *[]float64 { return &d.SurrenderMVAGains }, nil},
}

// SetDeathCashValue asks every aggregate the engine's runs make to total
// the cash value at death (Aggregate.DeathCash). Like the other setters,
// call it before or after Run, not during one.
func (e *Engine) SetDeathCashValue(on bool) { e.deathCashValue = on }

// setDeathCash writes cf's cash value at death from its cash value
// projection, when the engine totals it: each month's deaths × min(the
// death benefit paid per death, res.PaidBeforeMVA). Called with the
// surrender charges (writeSurrenders) and again once a minimum cash value
// has topped up the death benefits (writeMinimumAtExits). An amount, so a
// GLWB cell's pools add (mergePool).
func (e *Engine) setDeathCash(cf *CashFlows, res *CashValueResult) {
	if !e.deathCashValue {
		return
	}
	cf.deathCash, cf.surrenderMVAGains = sized(cf.deathCash, e.n), sized(cf.surrenderMVAGains, e.n)
	for t := range cf.deathCash {
		cf.deathCash[t], cf.surrenderMVAGains[t] = 0, 0
		if t < len(res.SurrenderMVA) {
			cf.surrenderMVAGains[t] = max(res.SurrenderMVA[t], 0)
		}
		if deaths := cf.Deaths[t]; deaths > 0 && t < len(res.PaidBeforeMVA) {
			cf.deathCash[t] = deaths * min(cf.DeathBenefits[t]/deaths, max(res.PaidBeforeMVA[t], 0))
		}
	}
}

// addDeathCash adds a record's cash value at death into a. A record that
// writes no surrender charges (grpUL: not an account value contract) adds
// nothing, but the aggregate still carries the column.
func addDeathCash(a *Aggregate, cf *CashFlows) {
	d := orNew(&a.DeathCash, a.Len(), deathCashAggCols)
	if cf.written&grpUL == 0 {
		return
	}
	for t := range min(a.Len(), len(cf.deathCash)) {
		d.DeathCashValue[t] += cf.deathCash[t]
		d.SurrenderMVAGains[t] += cf.surrenderMVAGains[t]
	}
}

// mergeDeathCash adds another aggregate's cash value at death.
func (a *Aggregate) mergeDeathCash(o *DeathCashAggregate) {
	if o == nil {
		return
	}
	deathCashAggCols.add(orNew(&a.DeathCash, a.Len(), deathCashAggCols), o)
}

// DeathCashValue is month t's cash value at death, and whether the
// aggregate totals it (the engine was asked: SetDeathCashValue).
func (a *Aggregate) DeathCashValue(t int) (float64, bool) {
	if a.DeathCash == nil {
		return 0, false
	}
	return a.DeathCash.DeathCashValue[t], true
}

// SurrenderMVAGain is month t's positive market value adjustments paid on
// full surrender, each record's own, and whether the aggregate totals them
// (the engine was asked: SetDeathCashValue). Not totaled is not zero.
func (a *Aggregate) SurrenderMVAGain(t int) (float64, bool) {
	if a.DeathCash == nil || a.DeathCash.SurrenderMVAGains == nil {
		return 0, false
	}
	return a.DeathCash.SurrenderMVAGains[t], true
}
