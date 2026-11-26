package projection

// renewalSnapshot retains one term's committed result only for a roll. It
// observes the existing result returned to crediting and flow reporting; export
// never resolves pricing inputs or invokes a new solve.
type renewalSnapshot struct {
	from   int
	result renewalTerm
	valid  bool
}

func newRenewalSnapshot(month, duration int, terms IndexTerms) *renewalSnapshot {
	if month <= 0 {
		return nil
	}
	from := month - mod(duration+month-terms.Start, terms.Months)
	// A term beginning at the valuation instant has not renewed yet: the
	// restarted projection performs that renewal in its ordinary first month.
	if from < 0 || from >= month {
		return nil
	}
	return &renewalSnapshot{from: from}
}

func (s *renewalSnapshot) observe(month int, result renewalTerm) renewalTerm {
	if s != nil && month == s.from {
		s.result, s.valid = result, true
	}
	return result
}

// snapshotRate encodes the solved parameter only when the existing current-rate
// field overrides exactly that parameter. An uncapped result needs a separate
// representation and is refused rather than changed into a zero cap.
func (s *renewalSnapshot) snapshotRate(strategy string, method string, solve string) (*float64, string) {
	if solve == "" { // a specified strategy crediting its budget: the term's budget is its credit
		if s == nil || !s.valid {
			return nil, "strategy " + strategy + " credits its option budget and has no committed term to export through strategy_current_rates"
		}
		v := s.result.Credit // the budget grown over the term (budgetGrowth)
		return &v, ""
	}
	if s == nil || !s.valid || !s.result.Solved {
		return nil, "strategy " + strategy + " renewal.solve " + solve + " has no committed result to export through strategy_current_rates"
	}
	rt := s.result
	if method != solve {
		return nil, "strategy " + strategy + " renewal.solve " + solve + " cannot be represented by strategy_current_rates for method " + method
	}
	if solve == "cap" && !rt.HasCap {
		return nil, "strategy " + strategy + " renewal.solve cap produced an uncapped term, which strategy_current_rates cannot represent"
	}
	v := rt.Rate
	return &v, ""
}
