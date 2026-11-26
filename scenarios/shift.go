package scenarios

// Shift returns the scenarios as seen from projection month m: month t of
// the result is month m+t of r (past the end of a scenario, its last month,
// as Rate reads it). The engine projects a policy issued in projection
// month m on them, so that its month 0 reads the true month m. The rate
// rows are shared, not copied; m <= 0 returns r.
func (r *InterestRates) Shift(m int) *InterestRates {
	if r == nil || m <= 0 {
		return r
	}
	out := *r
	out.Scenarios = make([]Scenario, len(r.Scenarios))
	for i, s := range r.Scenarios {
		out.Scenarios[i] = Scenario{Number: s.Number, Rates: s.Rates[min(m, len(s.Rates)-1):]}
	}
	return &out
}

// Shift returns the index levels as seen from projection month m, as
// InterestRates.Shift does the rates: month t of the result is month m+t of
// l. m <= 0 returns l.
func (l *IndexLevels) Shift(m int) *IndexLevels {
	if l == nil || m <= 0 {
		return l
	}
	out := *l
	out.Scenarios = make([]IndexScenario, len(l.Scenarios))
	for i, s := range l.Scenarios {
		out.Scenarios[i] = IndexScenario{Number: s.Number, Levels: s.Levels[min(m, len(s.Levels)-1):]}
	}
	return &out
}
