// Unreachable since VP3c: the period page's read-backs (pages/period.js, #/period/ redirected to Home), kept for the series that rebuilds sign-off and the analysis of change on a valuation's page (P1).

package gui

import (
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func reportingStage(kind string) string { return period.Stage(kind) }
func reportingDeclaration(plans []*plan.Plan, id string) *plan.Step {
	return period.Declaration(plans, id)
}
func (s *Server) reportingPageFacts(name string, p *period.Period) (any, error) {
	raw, err := p.ReadPeriodFacts(s.reportingReadbackOptions())
	if err != nil {
		return nil, err
	}
	view, err := p.InspectForDisplay()
	if err != nil {
		return nil, err
	}
	f, _, err := s.reportingFolder(name, nil)
	if err != nil {
		return nil, err
	}
	index, err := period.Scan(f.Dir)
	if err != nil {
		return nil, err
	}
	entry, _ := index.Get(p.Date)
	s.run.mu.Lock()
	running := s.run.running && (s.run.kind == "period" || s.run.kind == "period_verify") && (s.run.name == "Period "+p.Date || s.run.name == "Verify period "+p.Date)
	s.run.mu.Unlock()
	return p.PageFacts(raw, view, index, entry, running)
}

func reportingScenarioDisplay(node map[string]any) map[string]any {
	return period.ScenarioDisplay(node)
}
func reportingResultDetails(pl *plan.Plan, nodes []map[string]any, aliases map[string]string) []any {
	return period.ResultDetails(pl, nodes, aliases)
}
func reportingInactiveWaterfall(pl *plan.Plan, groups []any, inactive []compile.InactiveStep) []any {
	return period.InactiveWaterfall(pl, groups, inactive)
}
