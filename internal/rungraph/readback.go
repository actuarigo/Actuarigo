package rungraph

// SolverReadback records the actual deterministic solve outcome. Wall-clock
// timing belongs to ProgressEvent and is never included here.
type SolverReadback struct {
	Binding            *int                    `yaml:"binding,omitempty" json:"binding,omitempty" blank:"0" blankclass:"feature"`
	Iterations         int                     `yaml:"iterations" json:"iterations" blank:"0" blankclass:"feature"`
	Passes             int                     `yaml:"passes" json:"passes" blank:"0" blankclass:"feature"`
	CoupledProjections int                     `yaml:"coupled_projections" json:"coupled_projections" blank:"0" blankclass:"feature"`
	Recovery           *EarnedRecoveryReadback `yaml:"recovery,omitempty" json:"recovery,omitempty"`
}

// EarnedRecoveryReadback is copied from the actual solver outcome. The codec
// does not interpret the declared mode or infer whether recovery was used.
type EarnedRecoveryReadback struct {
	Declared       string                  `yaml:"declared" json:"declared"`
	Used           bool                    `yaml:"used" json:"used"`
	Passes         int                     `yaml:"passes" json:"passes" blank:"0" blankclass:"feature"`
	InitialPasses  int                     `yaml:"initial_passes" json:"initial_passes" blank:"0" blankclass:"feature"`
	RecoveryPasses int                     `yaml:"recovery_passes" json:"recovery_passes" blank:"0" blankclass:"feature"`
	RawResidual    *EarnedResidualReadback `yaml:"raw_residual,omitempty" json:"raw_residual,omitempty"`
}

// EarnedResidualReadback records the engine's actual raw annual-rate
// comparison. A present zero/zero is a known zero with no unique maximum
// month; a nil pointer means that no comparison was retained.
type EarnedResidualReadback struct {
	MaximumAnnualRateDifference float64 `yaml:"maximum_annual_rate_difference" json:"maximum_annual_rate_difference" blank:"0" blankclass:"rate"`
	Month                       int     `yaml:"month" json:"month" blank:"0" blankclass:"feature"`
}

// CostOfCapitalReadback is the computation's input and annual capital evidence.
type CostOfCapitalReadback struct {
	CapitalMonths   []int     `yaml:"capital_months,omitempty" json:"capital_months,omitempty" blank:"0" blankclass:"rate"`
	PaymentMonths   []int     `yaml:"payment_months,omitempty" json:"payment_months,omitempty" blank:"0" blankclass:"feature"`
	DiscountFactors []float64 `yaml:"discount_factors,omitempty" json:"discount_factors,omitempty" blank:"0" blankclass:"feature"`
	ChargeWeights   []float64 `yaml:"charge_weights,omitempty" json:"charge_weights,omitempty" blank:"0" blankclass:"feature"`
	Rate            float64   `yaml:"rate" json:"rate" blank:"0" blankclass:"rate"`
	Capital         float64   `yaml:"capital" json:"capital" blank:"0" blankclass:"rate"`
	RunoffYears     int       `yaml:"runoff_years" json:"runoff_years" blank:"0" blankclass:"feature"`
	ModifiedCapital []float64 `yaml:"modified_capital" json:"modified_capital" blank:"0" blankclass:"rate"`
}

// RunOffTerminal retains an actual settled solver endpoint and its existing
// tolerance. It certifies no future values or interpolation.
type RunOffTerminal struct {
	CoveredThroughMonth int     `yaml:"covered_through_month" json:"covered_through_month" blank:"0" blankclass:"feature"`
	Month               int     `yaml:"month" json:"month" blank:"0" blankclass:"feature"`
	Value               float64 `yaml:"value" json:"value" blank:"0" blankclass:"feature"`
	Tolerance           float64 `yaml:"tolerance" json:"tolerance" blank:"0" blankclass:"feature"`
	Source              string  `yaml:"source" json:"source"`
}
