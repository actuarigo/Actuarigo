package period

import (
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/store"
	"io"
)

// ReadbackOptions permits read-only injected files, including the GUI's Files
// implementation. A nil callback uses the local filesystem.
type ReadbackOptions struct {
	ReadFile func(string) ([]byte, error)
	Open     func(string) (io.ReadCloser, error)
	Glob     func(string) ([]string, error)
	// Nodes, when set, are the only nodes ReadNodes reads (the period
	// page's provenance drawer asks for one); the rest are not opened.
	Nodes []string
}

type NodeReadback struct {
	RunOffTerminals       []rungraph.RunOffTerminal       `json:"run_off_terminals,omitempty"`
	PathMonths            []int                           `json:"path_months,omitempty"`
	MonthlyPath           []float64                       `json:"monthly_path,omitempty"`
	PathNotComputed       string                          `json:"path_not_computed,omitempty"`
	SuccessfulNoScalar    bool                            `json:"successful_no_scalar,omitempty"`
	ID                    string                          `json:"id"`
	Key                   store.Hash                      `json:"key"`
	Engine                string                          `json:"engine"`
	Scalars               []rungraph.Scalar               `json:"scalars"`
	Notes                 []string                        `json:"notes"`
	NotComputed           string                          `json:"not_computed,omitempty"`
	Scenarios             *rungraph.ScenarioTable         `json:"scenarios"`
	Parts                 map[string][]float64            `json:"parts"`
	Path                  []float64                       `json:"path,omitempty"`
	SolverReadback        *rungraph.SolverReadback        `json:"solver,omitempty"`
	CostOfCapitalReadback *rungraph.CostOfCapitalReadback `json:"cost_of_capital,omitempty"`
}

type DisplayScalar struct {
	ID         string   `json:"id"`
	ScalarName string   `json:"scalar_name"`
	Step       string   `json:"step"`
	Label      string   `json:"label"`
	Member     string   `json:"member"`
	Level      string   `json:"level"`
	Value      *float64 `json:"value"`
	Current    *float64 `json:"current"`
	Prior      *float64 `json:"prior"`
	Change     *float64 `json:"change"`
	Node       string   `json:"node"`
	Computed   bool     `json:"computed"`
	Reason     string   `json:"reason,omitempty"`
	Provenance []string `json:"provenance,omitempty"`
}

type DisplayWaterfall struct {
	Level      string          `json:"level"`
	Member     string          `json:"member"`
	Components []DisplayScalar `json:"components"`
	Total      DisplayScalar   `json:"total"`
}

type DisplayBasisResults struct {
	Regime    string                `json:"regime"`
	Label     string                `json:"label"`
	Unvetted  bool                  `json:"unvetted"`
	Note      string                `json:"note"`
	Output    string                `json:"output"`
	Rows      []DisplayScalar       `json:"rows"`
	Waterfall []DisplayWaterfall    `json:"waterfall"`
	Nodes     []NodeReadback        `json:"nodes"`
	Details   []DisplayResultDetail `json:"details"`
}

type DisplayAction struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

// DisplayResultDetail is presentation of retained typed engine evidence.
type DisplayResultDetail struct {
	Stress   bool                            `json:"stress"`
	Kind     string                          `json:"kind"`
	Label    string                          `json:"label"`
	Member   string                          `json:"member"`
	Level    string                          `json:"level,omitempty"`
	Node     string                          `json:"node"`
	Table    *DisplayScenarioTable           `json:"table,omitempty"`
	Notes    []string                        `json:"notes"`
	Parts    map[string][]DisplayPathValue   `json:"parts,omitempty"`
	Text     string                          `json:"text,omitempty"`
	Readback *rungraph.CostOfCapitalReadback `json:"readback,omitempty"`
}
type DisplayScenarioTable struct {
	Rows    []DisplayScenarioRow `json:"rows"`
	Summary string               `json:"summary"`
}
type DisplayScenarioRow struct {
	Number  int     `json:"number"`
	Name    string  `json:"name"`
	Value   float64 `json:"value"`
	Binding bool    `json:"binding"`
}
type DisplayPathValue struct {
	Month *int    `json:"month,omitempty"`
	Label string  `json:"label,omitempty"`
	Year  int     `json:"year"`
	Value float64 `json:"value"`
}
