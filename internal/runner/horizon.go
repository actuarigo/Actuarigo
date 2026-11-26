package runner

// The horizon in the run log (projection/horizon.go): after each line and
// scenario, a warning when the business still in force at the end of the
// projection, before any lapse at the horizon, is at least
// horizonWarnShare of the line's policies at the start plus its new
// issues; and, on a line with lapse_at_horizon, what the lapse at the
// horizon paid.

import (
	"fmt"
	"slices"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// horizonWarnShare is the share of the line's policies (in force at the
// start and issued) still in force at the horizon that the run warns of.
const horizonWarnShare = 0.01

// HorizonFacts are the facts behind the warning that business is still
// in force at the horizon (D10): the line, its product, the scenario
// projected (0: none read), the policies in force at the end of the last
// month before any lapse at the horizon and the policies at the start plus
// those issued, the horizon's date (the last day projected), the value in
// force (Value, an account value when AccountValue, else a cash value,
// none for a payout annuity) and whether lapse_at_horizon paid them out.
// The run log (horizonNotes) and a valuation's information (the reporting
// compiler, through Model.Horizon) say the same facts.
type HorizonFacts struct {
	Line         string
	Product      string
	Scenario     int
	InForce      float64
	Policies     float64
	Date         time.Time
	Value        float64
	AccountValue bool
	Lapsed       bool
}

// Share is the share of the line's policies still in force at the horizon.
func (h HorizonFacts) Share() float64 { return h.InForce / h.Policies }

// horizonFacts are the facts for a line's total; warn reports whether they
// reach horizonWarnShare (the one threshold). ok is false when the total or
// the calendar is missing.
func horizonFacts(line projection.Line, total *projection.Aggregate, periodStarts []time.Time, lapses bool, scenario int) (f HorizonFacts, warn, ok bool) {
	if total == nil || len(periodStarts) == 0 {
		return HorizonFacts{}, false, false
	}
	h := total.Horizon
	f = HorizonFacts{Line: line.Name, Product: line.Product, Scenario: scenario, InForce: h.InForce, Policies: total.Policies,
		Date: projection.AddMonths(periodStarts[0], len(periodStarts)).AddDate(0, 0, -1), Value: h.Value,
		AccountValue: projection.ProductTakes(line.Product, "account_value"), Lapsed: lapses}
	warn = total.Policies > 0 && h.InForce >= horizonWarnShare*total.Policies
	return f, warn, true
}

// horizonNotes are the run log's lines on the horizon for a line's total:
// the lapse at the horizon (lapse_at_horizon) and the warning; none when
// neither applies. scenario is the scenario projected (0: none read).
func horizonNotes(line projection.Line, total *projection.Aggregate, periodStarts []time.Time, lapses bool, scenario int) []string {
	f, warn, ok := horizonFacts(line, total, periodStarts, lapses, scenario)
	if !ok {
		return nil
	}
	h := total.Horizon
	name := line.Name
	if scenario > 0 {
		name = fmt.Sprintf("%s, scenario %d", line.Name, scenario)
	}
	date := f.Date.Format(yamlx.DateLayout)
	var notes []string
	if lapses {
		note := fmt.Sprintf("horizon     %s: %.2f policies lapsed at the horizon %s (lapse_at_horizon), paid %.2f, of which %.2f netted from loans (%.2f of loan balance written off)",
			name, h.Lapsed, date, h.Paid, h.LoanNetting, h.LoanWriteOff)
		if h.CededPaid != 0 { // coinsurance and modco recover their share with it, at the month-end
			note += fmt.Sprintf(" and %.2f recovered from the reinsurers", h.CededPaid)
		}
		notes = append(notes, note)
	}
	if !warn {
		return notes
	}
	value := ""
	switch {
	case f.AccountValue:
		value = fmt.Sprintf(" with an account value of %.2f", h.Value)
	case h.Value != 0:
		value = fmt.Sprintf(" with a cash value of %.2f", h.Value)
	}
	what := "lapse_at_horizon is off: they stay in force, and what they would be paid after the horizon is not in the projection"
	if lapses {
		what = "lapse_at_horizon lapsed them at the end of the last month, paying their account or cash value"
	}
	notes = append(notes, fmt.Sprintf("warning     %s: %.2f policies (%.1f%% of the %.2f in force at the start and issued) are still in force at the horizon %s%s; %s",
		name, h.InForce, 100*h.InForce/total.Policies, total.Policies, date, value, what))
	return notes
}

// Horizon are the horizon facts of a line value (HorizonFacts), on the
// calendar and lapse_at_horizon of the line's base basis in the model;
// warn reports whether they reach the run log's threshold. ok is false for
// a value with no total.
func (m *Model) Horizon(v *LineValue) (f HorizonFacts, warn, ok bool, err error) {
	if v == nil || v.lr == nil {
		return HorizonFacts{}, false, false, nil
	}
	pl, err := m.line(v.Line, variant{})
	if err != nil {
		return HorizonFacts{}, false, false, err
	}
	unlock := m.lock(v.Line, variant{})
	starts := slices.Clone(pl.engine.PeriodStarts())
	unlock()
	f, warn, ok = horizonFacts(pl.line, v.Total(), starts, pl.basis.LapseAtHorizon, v.Scenario)
	return f, warn, ok, nil
}

// indexLengthWarning is the run log's warning when an index scenario file
// gives levels to an earlier month than the horizon (months, the horizon
// in months: a term ending in the last projection month reads the level at
// month months, the end of that month): its shortest scenario is named, as
// the months after its last level repeat that level and credit no index
// return; "" when every scenario reaches the horizon.
func indexLengthWarning(l *scenarios.IndexLevels, months int) string {
	if l == nil || len(l.Scenarios) == 0 {
		return ""
	}
	short, m := 0, len(l.Scenarios[0].Levels)-1
	for i, s := range l.Scenarios {
		if last := len(s.Levels) - 1; last < m {
			short, m = i, last
		}
	}
	if m >= months {
		return ""
	}
	return fmt.Sprintf("index scenarios %s: scenario %d gives levels to month %d, but the projection runs %d months (%d years); later months repeat the last level, so no index return is credited after month %d",
		l.LayoutFile, short+1, m, months, months/12, m)
}
