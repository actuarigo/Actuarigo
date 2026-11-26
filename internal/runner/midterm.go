package runner

// Index strategy terms in progress at the projection start with no return
// to date (FIA and IUL): a strategy reading the index scenarios whose term
// started before the valuation date credits, at that term's end, the index
// return from the projection start only, unless the record gives
// strategy_term_returns_to_date (projection.ModelPoint.MidTermWithoutReturn).
// The run log warns once per line, with the count and the first record; the
// load report counts them (section strategies).

import (
	"fmt"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// midTermTally counts a line's records holding such a strategy as they are
// read.
type midTermTally struct {
	basis         *assumptions.Basis
	valuationDate time.Time
	// records hold a strategy mid-term with no return to date, first is the
	// first of them; averaged hold one measured by monthly average (which
	// takes no return to date).
	records, averaged int
	first             string
}

// newMidTermTally is a line's tally; nil for a product without index
// strategies.
func newMidTermTally(product string, basis *assumptions.Basis, valuationDate time.Time) *midTermTally {
	if !projection.ProductTakesStrategies(product) {
		return nil
	}
	return &midTermTally{basis: basis, valuationDate: valuationDate}
}

// see adds a record.
func (m *midTermTally) see(mp *projection.ModelPoint) {
	n, avg := mp.MidTermWithoutReturn(m.basis, durationMonths(mp, m.valuationDate))
	if n == 0 {
		return
	}
	if m.records == 0 {
		m.first = mp.ID
	}
	m.records++
	if avg > 0 {
		m.averaged++
	}
}

// warning is the run log's warning for line; "" when no record holds such a
// strategy.
func (m *midTermTally) warning(line string) string {
	if m == nil || m.records == 0 {
		return ""
	}
	w := fmt.Sprintf("warning     %s: %d records (the first %s) hold an index strategy whose term is in progress at the projection start and give no strategy_term_returns_to_date: "+
		"the term's credit reads the index from the projection start only; give the index return from the term's start to the valuation date", line, m.records, m.first)
	if m.averaged > 0 {
		w += fmt.Sprintf(". %d of them hold a monthly_average strategy, which takes no return to date: its credit averages the levels from the projection start only", m.averaged)
	}
	return w
}

// rows are the load report's rows: section strategies, and a warning.
func (m *midTermTally) rows(row func(section, key, value string)) {
	if m == nil {
		return
	}
	row("strategies", "mid_term_without_return_to_date", fmt.Sprint(m.records))
	row("strategies", "mid_term_monthly_average", fmt.Sprint(m.averaged))
	if m.records > 0 {
		row("strategies", "mid_term_first_record", m.first)
	}
}
