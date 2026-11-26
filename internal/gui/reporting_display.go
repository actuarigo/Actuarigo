// Unreachable since VP3c: the period page's read-backs (pages/period.js, #/period/ redirected to Home), kept for the series that rebuilds sign-off and the analysis of change on a valuation's page (P1).

package gui

import "github.com/actuarigo/actuarigo/reporting/period"

func (s *Server) reportingDisplayInspection(p *period.Period) (*period.Inspection, *period.DisplayGraph, error) {
	return p.DisplayInspection(s.reportingReadbackOptions())
}
func (s *Server) reportingDisplayGraph(p *period.Period) (*period.DisplayGraph, error) {
	return p.ReadDisplayGraph(s.reportingReadbackOptions())
}
