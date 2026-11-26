// Package reporting is the reporting tree: regime packages, periods and the
// analysis of change, built on the engine.
//
// The rule: the reporting tree consumes the engine; the engine never imports
// it. Nothing in projection, assets, reserves, financials, scenarios,
// assumptions or internal/runner may have reporting or reporting/... in its
// dependencies (internal/archtest, TestImportEdges). Only internal/gui and
// cmd/* may import it: the GUI and the CLI are the only doors.
//
// Everything in this tree sits behind one switch, the model's valuations:
// list (projection.Settings.Reporting, EB2a). With the list absent nothing
// of reporting loads, runs or shows. With it present and no basis named,
// projections still ignore it. Two tests hold the line:
// TestValuationsOffEqualsAbsent (internal/drift) shows that a model listing
// a valuation of no basis writes the same outputs as one without it, and
// TestGolden (internal/drift) is the release-to-release half of the flag-off
// guarantee: flag-off output is byte-identical to the release before this
// series, and no spec of the series may regenerate a golden unless it says
// so.
package reporting
