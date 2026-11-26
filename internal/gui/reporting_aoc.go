// Unreachable since VP3c: the period page's read-backs (pages/period.js, #/period/ redirected to Home), kept for the series that rebuilds sign-off and the analysis of change on a valuation's page (P1).

package gui

import (
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func reportingAOCLanes(graph *period.DisplayGraph) []any { return period.AOCLanes(graph) }
func aocComponentColumns(components []any) []string      { return period.AOCComponentColumns(components) }
func ladderNodeIDs(graph *period.DisplayGraph, basis, row, prefix string) []string {
	return period.LadderNodeIDs(graph, basis, row, prefix)
}
func movementValue(row map[string]string) (any, error) { return period.MovementValue(row) }
func ladderLevelRows(p *plan.Plan, rung period.LadderRung) []any {
	return period.LadderLevelRows(p, rung)
}
func aocMovementOrder(ladder period.LadderReadback, records []map[string]string) map[string]int {
	return period.AOCMovementOrder(ladder, records)
}
func aocRoleLabel(role string) string { return period.AOCRoleLabel(role) }
func aocRoleReadbacks(ladder period.LadderReadback, rung period.LadderRung, labels []string) []any {
	return period.AOCRoleReadbacks(ladder, rung, labels)
}
func reportingAOCViews(plans []*plan.Plan, graph *period.DisplayGraph, records []map[string]string) ([]any, error) {
	return period.AOCViews(plans, graph, records)
}
