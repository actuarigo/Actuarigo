package projection

// PUAReserveFlows holds the US statutory reserve for paid-up additions and
// attached bonuses, inside the total reserve. Nil when no additions are held.
// Reserve is for month-end survivors; Opening is at the valuation date.
type PUAReserveFlows struct {
	Reserve []float64
	Opening float64
}

var puaReserveCols = colSet[PUAReserveFlows]{
	{"Reserve", func(p *PUAReserveFlows) *[]float64 { return &p.Reserve }, nil},
}

func (p *PUAReserveFlows) clone() *PUAReserveFlows { return cloneFlows(p, puaReserveCols) }

// PaidUpAdditionReserves supplies cleared reserve columns for the basis.
func (c *CashFlows) PaidUpAdditionReserves() *PUAReserveFlows {
	p := reuse(&c.PUAReserve, c.Len(), puaReserveCols)
	puaReserveCols.clear(p)
	p.Opening = 0
	return p
}

func (a *Aggregate) addPUAReserve(p *PUAReserveFlows) {
	if p == nil {
		return
	}
	dst := orNew(&a.PUAReserve, a.Len(), puaReserveCols)
	puaReserveCols.add(dst, p)
	dst.Opening += p.Opening
}
