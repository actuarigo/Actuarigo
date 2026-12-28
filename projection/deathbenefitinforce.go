package projection

// The death benefit in force (IFRS 17's death-benefit coverage units: a
// contract provides its death cover in a month whether or not any death is
// expected in it): the death benefit a record's contracts pay on death in
// each month, on the policies in force at its start, every death benefit the projection
// pays through DeathBenefits included, totaled by month into the aggregate
// only when the engine is asked (a reporting basis that measures coverage
// by the death benefit): no other run allocates or totals it.

// DeathBenefitInForceAggregate holds a group's death benefit in force by
// month: the policies in force at the start of each month times their death
// benefit per policy then.
type DeathBenefitInForceAggregate struct {
	DeathBenefitInForce []float64
}

// dbInForceAggCols are DeathBenefitInForceAggregate's monthly columns.
var dbInForceAggCols = colSet[DeathBenefitInForceAggregate]{
	{"DeathBenefitInForce", func(d *DeathBenefitInForceAggregate) *[]float64 { return &d.DeathBenefitInForce }, nil},
}

// SetDeathBenefitInForce asks every aggregate the engine's runs make to
// total the death benefit in force (Aggregate.DBInForce). Like the other
// setters, call it before or after Run, not during one.
func (e *Engine) SetDeathBenefitInForce(on bool) { e.deathBenefitInForce = on }

// addDBInForce adds a record's death benefit in force into a, in each
// month the policies in force at its start times the death benefit a death
// in the month pays, the sum of:
//   - the base: its policies in force (InForce) times its death benefit per
//     policy on death in the month (DeathBenefit, as DeathBenefits pays it),
//     with a participating policy's PUA face or attached bonus and interim
//     bonus (ParFlows.DeathBenefitPerPolicy). It differs from the one at the
//     start of the month (DeathBenefitBOM) where the benefit moves within
//     the month: a traditional return of premium or a limited death benefit
//     refunding premiums (the month's premium counted), universal life
//     option B or C (the account value or premiums after the month's
//     premium and charges) and an ISWL's increased cover;
//   - extended term: the ETI groups' amount in force (ETIFlows.AmountInForce),
//     under a limited death benefit its share in the period (limitStep.paidUp,
//     as their death benefits are paid);
//   - accelerated CI's residual group: its policies (ResidualInForce) times
//     the residual face per policy, 1 − the rider's amount of the base's
//     death benefit in the month (as ciStep.month pays it);
//   - each term and accidental death rider (the riders whose claims are
//     death benefits): its lives in force (RiderColumns.InForce) times its
//     amount, the benefit its claim pays.
//
// mp is the record as projected (its durations set here for the extended
// term's limited share).
func (e *Engine) addDBInForce(a *Aggregate, cf *CashFlows, mp *ModelPoint) error {
	d := orNew(&a.DBInForce, a.Len(), dbInForceAggCols)
	if err := e.addDeathCover(d.DeathBenefitInForce, cf, mp, nil); err != nil {
		return err
	}
	return e.addTreatyCoverage(a, cf, mp)
}

// addDeathCover totals gross cover for a nil share, or the share ceded
// on this policy in each month, including months with no expected death.
func (e *Engine) addDeathCover(x []float64, cf *CashFlows, mp *ModelPoint, share []float64) error {
	n := min(len(x), len(cf.InForce))
	add := func(t int, amount float64) {
		if share != nil {
			amount *= share[t]
		}
		x[t] += amount
	}
	for t := range n {
		if cf.InForce[t] != 0 {
			add(t, cf.InForce[t]*monthDeathBenefit(cf, t))
		}
	}
	if eti := cf.ETI; eti != nil {
		var limit *limitStep
		dur0 := 0
		if cf.steps != nil && cf.steps.limit != nil {
			pm := *mp
			if err := e.setDurations(&pm); err != nil {
				return err
			}
			limit, dur0 = cf.steps.limit, pm.DurationMonths
		}
		for t := range min(n, len(eti.AmountInForce)) {
			if eti.AmountInForce[t] != 0 {
				add(t, limit.paidUp(dur0+t, eti.AmountInForce[t]))
			}
		}
	}
	if r := cf.Riders; r != nil {
		if ci := r.policy.ci; ci != nil {
			for t := range min(n, len(r.ResidualInForce)) {
				if r.ResidualInForce[t] != 0 {
					add(t, r.ResidualInForce[t]*(1-ci.amount)*cf.DeathBenefit[t])
				}
			}
		}
		for i := range r.ByRider {
			col := &r.ByRider[i]
			if !col.Kind.DeathClaims() {
				continue
			}
			amount := r.policy.riders[i].amount
			for t := range min(n, len(col.InForce)) {
				if col.InForce[t] != 0 {
					add(t, col.InForce[t]*amount)
				}
			}
		}
	}
	return nil
}

// monthDeathBenefit is the base's death benefit per policy on death in
// month t (DeathBenefit), with a participating policy's PUA face or
// attached bonus and interim bonus (ParFlows.DeathBenefitPerPolicy).
func monthDeathBenefit(cf *CashFlows, t int) float64 {
	if cf.Par == nil {
		return cf.DeathBenefit[t]
	}
	return cf.DeathBenefit[t] + cf.Par.DeathBenefitPerPolicy[t]
}

// mergeDBInForce adds another aggregate's death benefit in force.
func (a *Aggregate) mergeDBInForce(o *DeathBenefitInForceAggregate) {
	if o == nil {
		return
	}
	dbInForceAggCols.add(orNew(&a.DBInForce, a.Len(), dbInForceAggCols), o)
}

// DeathBenefitInForceAt is month t's death benefit in force; ok is false
// for an aggregate that totals none (the engine was not asked).
func (a *Aggregate) DeathBenefitInForceAt(t int) (x float64, ok bool) {
	if a.DBInForce == nil {
		return 0, false
	}
	return a.DBInForce.DeathBenefitInForce[t], true
}
