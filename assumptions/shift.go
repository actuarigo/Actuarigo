package assumptions

import "github.com/actuarigo/actuarigo/scenarios"

// ShiftScenarios returns a copy of the basis whose interest rate and index
// scenario files are seen from projection month m (scenarios.InterestRates.Shift):
// month t of the copy reads month m+t of the files. The engine projects a
// policy issued in projection month m (new business) on it, so that every
// scenario-dependent rate of its policy month t is the true projection
// month m+t's. Only the blocks that hold a scenario file are copied; the
// rest is shared. m <= 0 returns b.
//
// ProjectionInterestRates is left unshifted: nothing reads it by month on
// a new issue's basis (the modco rates read it once per engine, and
// Engine.from starts their paths at month m itself).
func (b *Basis) ShiftScenarios(m int) *Basis {
	if m <= 0 {
		return b
	}
	out := *b
	shifted := map[*scenarios.InterestRates]*scenarios.InterestRates{} // a file two blocks share stays shared
	rates := func(r *scenarios.InterestRates) *scenarios.InterestRates {
		if r == nil {
			return nil
		}
		if s, ok := shifted[r]; ok {
			return s
		}
		s := r.Shift(m)
		shifted[r] = s
		return s
	}
	ul := func(u *UniversalLife) *UniversalLife {
		if u == nil {
			return nil
		}
		c := *u
		c.InterestRates = rates(u.InterestRates)
		return &c
	}
	fia := func(f *FixedIndexedAnnuity) *FixedIndexedAnnuity {
		if f == nil {
			return nil
		}
		c := *f
		c.InterestRates = rates(f.InterestRates)
		c.IndexLevels = f.IndexLevels.Shift(m)
		return &c
	}
	if b.AccountValue != nil {
		c := *b.AccountValue
		c.InterestRates = rates(c.InterestRates)
		out.AccountValue = &c
	}
	out.UniversalLife = ul(b.UniversalLife)
	out.FixedIndexedAnnuity = fia(b.FixedIndexedAnnuity)
	if b.ISWL != nil {
		c := *b.ISWL
		c.InterestRates = rates(c.InterestRates)
		out.ISWL = &c
	}
	if b.IndexedUniversalLife != nil {
		c := *b.IndexedUniversalLife
		c.UL, c.Indexed = ul(c.UL), fia(c.Indexed)
		out.IndexedUniversalLife = &c
	}
	if b.Dividends != nil {
		c := *b.Dividends
		c.InterestRates = rates(c.InterestRates)
		out.Dividends = &c
	}
	if b.PolicyLoans != nil {
		c := *b.PolicyLoans
		c.InterestRates = rates(c.InterestRates)
		out.PolicyLoans = &c
	}
	return &out
}
