package gui

import (
	"strings"
	"testing"
)

// id is fixtureID (document kind plus every containing list and field
// key), prefixed with every/ for an all-lines override. No display text,
// temporary paths or validation messages participate in the comparison.
type refusalKey struct{ area, product, id, source string }

// Reviewed against ce76971d. These are individual cases, never patterns.
// The two strategy pages use the same invest_new_money starter settings.
const (
	otherStrategy = "the invest_new_money fixture cannot take target mix or duration settings"
	universePair  = "a purchase universe needs its CSV and layout together"
	vm20Files     = "VM-20 spread mappings need the method and matching rating files"
	yearTargets   = "the weights schedule accepts weights, only the targets schedule accepts targets"
	templateName  = "renaming a template alone leaves weights referring to the old name"
	cashflowPair  = "an asset cash flow file and its layout must be supplied together"
)

var replayRefusalKnown = map[refusalKey]string{
	{"document", "", "asset_overlay/replace.spreads.pbr_rating_table", srcValue}:       "the overlay fixture lacks the replacement PBR rating table",
	{"document", "", "asset_overlay/replace.spreads.rating_columns", srcValue}:         "the overlay fixture lacks the replacement rating column file",
	{"document", "", "projection/asset_portfolios/classes/cashflows/file", srcValue}:   cashflowPair,
	{"document", "", "projection/asset_portfolios/classes/cashflows/layout", srcValue}: cashflowPair,
	{"document", "", "projection/lines_of_business/new_sales_of", srcValue}:            "a new-sales line needs a sales plan and a matching parent line",
	{"document", "", "reinsurance/treaties/form", srcValue}:                            "changing the treaty basis alone retains incompatible rates or allowances",
	{"sensitivity", "", "every/liability/basis_name", srcValue}:                        "an all-lines override cannot name a single basis",
	{"sensitivity", "", "portfolio_stress/ratings.scheme", srcValue}:                   "letters matches the base and NAIC conflicts with the bond default ratings",
	{"sensitivity", "", "strategy/kind", srcValue}:                                     "none conflicts with inherited purchases and target mix needs buckets and targets",
	{"sensitivity", "", "strategy/spreads.method", srcValue}:                           "the starter spread table lacks VM-20 columns",
	{"document", "", "strategy/rebalance_months", srcValue}:                            otherStrategy,
	{"document", "", "strategy/measure", srcValue}:                                     otherStrategy,
	{"document", "", "strategy/tolerance", srcValue}:                                   otherStrategy,
	{"document", "", "strategy/targets_by_projection_year/from_year", srcValue}:        otherStrategy,
	{"document", "", "strategy/targets_by_projection_year/weights", srcValue}:          otherStrategy,
	{"document", "", "strategy/targets_by_projection_year/targets", srcValue}:          otherStrategy,
	{"document", "", "strategy/buckets/templates", srcValue}:                           otherStrategy,
	{"document", "", "strategy/buckets/name", srcValue}:                                otherStrategy,
	{"document", "", "strategy/buckets/ratings", srcValue}:                             otherStrategy,
	{"document", "", "strategy/buckets/term_band", srcValue}:                           otherStrategy,
	{"document", "", "strategy/targets", srcValue}:                                     otherStrategy,
	{"document", "", "strategy/target", srcValue}:                                      otherStrategy,
	{"document", "", "strategy/tolerance_years", srcValue}:                             otherStrategy,
	{"document", "", "strategy/tenors", srcValue}:                                      otherStrategy,
	{"document", "", "strategy/universe.file", srcValue}:                               universePair,
	{"document", "", "strategy/universe.layout", srcValue}:                             universePair,
	{"document", "", "strategy/spreads.pbr_rating_table", srcValue}:                    vm20Files,
	{"document", "", "strategy/spreads.rating_columns", srcValue}:                      vm20Files,
	{"document", "", "strategy/weights_by_projection_year/targets", srcValue}:          yearTargets,
	{"document", "", "strategy/templates/name", srcValue}:                              templateName,
	{"sensitivity", "", "strategy/rebalance_months", srcValue}:                         otherStrategy,
	{"sensitivity", "", "strategy/measure", srcValue}:                                  otherStrategy,
	{"sensitivity", "", "strategy/tolerance", srcValue}:                                otherStrategy,
	{"sensitivity", "", "strategy/targets_by_projection_year/from_year", srcValue}:     otherStrategy,
	{"sensitivity", "", "strategy/targets_by_projection_year/weights", srcValue}:       otherStrategy,
	{"sensitivity", "", "strategy/targets_by_projection_year/targets", srcValue}:       otherStrategy,
	{"sensitivity", "", "strategy/buckets/templates", srcValue}:                        otherStrategy,
	{"sensitivity", "", "strategy/buckets/name", srcValue}:                             otherStrategy,
	{"sensitivity", "", "strategy/buckets/ratings", srcValue}:                          otherStrategy,
	{"sensitivity", "", "strategy/buckets/term_band", srcValue}:                        otherStrategy,
	{"sensitivity", "", "strategy/targets", srcValue}:                                  otherStrategy,
	{"sensitivity", "", "strategy/target", srcValue}:                                   otherStrategy,
	{"sensitivity", "", "strategy/tolerance_years", srcValue}:                          otherStrategy,
	{"sensitivity", "", "strategy/tenors", srcValue}:                                   otherStrategy,
	{"sensitivity", "", "strategy/universe.file", srcValue}:                            universePair,
	{"sensitivity", "", "strategy/universe.layout", srcValue}:                          universePair,
	{"sensitivity", "", "strategy/spreads.pbr_rating_table", srcValue}:                 vm20Files,
	{"sensitivity", "", "strategy/spreads.rating_columns", srcValue}:                   vm20Files,
	{"sensitivity", "", "strategy/weights_by_projection_year/targets", srcValue}:       yearTargets,
	{"sensitivity", "", "strategy/templates/name", srcValue}:                           templateName,
}

// An empty refusal means the case saved and restored. Validation wording
// is diagnostic only. A change on either side requires review.
func (c replayCase) coverage(known map[refusalKey]string, refusal string) (status, problem string) {
	reason := known[refusalKey{c.area, c.product, c.id, c.source}]
	switch {
	case reason == "" && refusal != "":
		return "NEW", "new refusal, investigate the save or replay fixture: " + refusal
	case reason != "" && refusal == "":
		return "", "now exercised, remove from replayRefusalKnown: " + reason
	case reason != "":
		return "held: " + reason, ""
	}
	return "", ""
}

func TestReplayRefusalCoverage(t *testing.T) {
	held := replayCase{area: "sensitivity", product: "term", id: "liability/riders/rate", source: srcRules}
	known := map[refusalKey]string{
		{"sensitivity", "term", "liability/riders/rate", srcRules}: "missing fixture",
	}
	held.name = "a changed display label"
	if status, problem := held.coverage(known, "new wording"); problem != "" || !strings.Contains(status, "missing fixture") {
		t.Fatalf("held refusal: %q, %q", status, problem)
	}
	// Swap a passing case with the held one. The count stays at one,
	// but both changes must be reported, even within one area/source.
	for _, change := range []func(*replayCase){
		func(c *replayCase) { c.area = "item" },
		func(c *replayCase) { c.product = "ul" },
		func(c *replayCase) { c.id = "other/riders/rate" },
		func(c *replayCase) { c.id = "liability/expenses/rate" },
		func(c *replayCase) { c.id = "liability/riders/fee" },
		func(c *replayCase) { c.source = srcTable },
	} {
		pass := held
		change(&pass)
		if _, problem := pass.coverage(known, ""); problem != "" {
			t.Errorf("unselected hold affected %+v: %s", pass, problem)
		}
		if _, problem := pass.coverage(known, "deliberate refusal"); !strings.Contains(problem, "deliberate refusal") {
			t.Errorf("missed new refusal for %+v: %s", pass, problem)
		}
	}
	if _, problem := held.coverage(known, ""); !strings.Contains(problem, "remove from replayRefusalKnown") {
		t.Errorf("missed obsolete hold: %s", problem)
	}
}

func TestReplayCoverageSummary(t *testing.T) {
	r := replayRun{counts: map[string]int{}}
	r.count("document", srcValue)
	r.count("item", srcRules)
	r.count("item", "two edits")
	r.pairs = []string{"one pair"}
	r.failures = []string{"read-back mismatch"}
	c := replayCase{area: "document", id: "example/field", source: srcValue, quiet: true}
	r.notExercised(t, c, "first fixture refused")
	if len(r.outcomes) != 0 {
		t.Fatal("intermediate refusal counted")
	}
	r.checkCoverage(t, c, "")
	r.recordOutcome(t, replayCase{area: "item", id: "example/rate", source: srcRules}, "exercised")
	r.recordOutcome(t, replayCase{area: "item", id: "example/a+example/b", source: "two edits"}, "exercised")
	if got := r.coverageSummary(); got != "coverage: 3 selected, 3 exercised, 0 refused" {
		t.Fatal(got)
	}
	r.count("sensitivity", srcValue)
	r.notExercised(t, replayCase{area: "sensitivity", id: "every/liability/basis_name", source: srcValue}, "all fixtures refused")
	if got := r.coverageSummary(); got != "coverage: 4 selected, 3 exercised, 1 refused" {
		t.Fatal(got)
	}
}

// Record only the final outcome after candidate and fixture retries.
func (r *replayRun) recordOutcome(t *testing.T, c replayCase, outcome string) {
	t.Helper()
	k := refusalKey{c.area, c.product, c.id, c.source}
	r.mu.Lock()
	if r.outcomes == nil {
		r.outcomes = make(map[refusalKey]string)
	}
	previous, duplicate := r.outcomes[k]
	r.outcomes[k] = outcome
	r.mu.Unlock()
	if duplicate {
		r.fail(t, c.area, c.name, c.source, "duplicate replay identity "+c.product+"/"+c.id+": "+previous+" and "+outcome)
	}
}
