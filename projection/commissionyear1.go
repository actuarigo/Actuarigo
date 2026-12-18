package projection

// The commissions of policy year 1 (IFRS 17's acquisition cash flows, IP1
// §3): each record's heaped commissions (CommissionsUpfront: every
// commission item's in policy year 1 unless the item says otherwise,
// commissions.items[].heaped), net of the chargebacks made while its
// policies are in policy year 1, totaled by month
// into the aggregate only when the engine is asked (a reporting basis
// that splits commission by policy year): no other run allocates or
// totals them.

// Year1Aggregate holds a group's commissions of policy year 1 by month:
// NetCommissions are the heaped commissions (riders' those paid in their
// base policy's year 1) less the chargebacks made while the policies are
// in policy year 1.
type Year1Aggregate struct {
	NetCommissions []float64
}

// year1AggCols are Year1Aggregate's monthly columns.
var year1AggCols = colSet[Year1Aggregate]{
	{"NetCommissions", func(y *Year1Aggregate) *[]float64 { return &y.NetCommissions }, nil},
}

// SetCommissionYear1 asks every aggregate the engine's runs make to total
// the commissions of policy year 1 (Aggregate.Year1). Like the other
// setters, call it before or after Run, not during one.
func (e *Engine) SetCommissionYear1(on bool) { e.commissionYear1 = on }

// addYear1 adds a record's commissions of policy year 1 into a: its heaped
// commissions in every month, less its chargebacks in the months t with
// duration + t below 12 (policy year 1, as the projection's commissions
// are worked out in, (duration + t)/12 + 1), its durations set as the
// projection sets them. With every heaped setting blank the heaped
// commissions are those paid in policy year 1 (none after), as before.
func (e *Engine) addYear1(a *Aggregate, cf *CashFlows, mp *ModelPoint) error {
	pm := *mp
	if err := e.setDurations(&pm); err != nil {
		return err
	}
	y := orNew(&a.Year1, a.Len(), year1AggCols)
	n := min(a.Len(), len(cf.CommissionsUpfront))
	for t := range n {
		x := cf.CommissionsUpfront[t]
		if pm.DurationMonths+t < 12 && cf.CommissionChargebacks != nil {
			x -= cf.CommissionChargebacks[t]
		}
		y.NetCommissions[t] += x
	}
	return nil
}

// mergeYear1 adds another aggregate's commissions of policy year 1.
func (a *Aggregate) mergeYear1(o *Year1Aggregate) {
	if o == nil {
		return
	}
	year1AggCols.add(orNew(&a.Year1, a.Len(), year1AggCols), o)
}

// NetCommissionsYear1 is month t's commissions of policy year 1 net of
// their chargebacks; 0 for an aggregate that totals none.
func (a *Aggregate) NetCommissionsYear1(t int) float64 {
	if a.Year1 == nil {
		return 0
	}
	return a.Year1.NetCommissions[t]
}
