package gui

// A valuation's pages read the model as a valuation does (owner,
// 2026-12-13): never its own index scenarios. Every read of the model's
// settings or every load of its model on a valuation's page or route goes
// through these (TestValuationPagesReadModelAsValuation, valuation_model_test.go):
// the settings without the index file (compile.ModelSettings), a model
// loaded as a valuation reading the index the valuation names, or none.

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/scenarios"
)

// valuationModelSettings are the model's settings at path as a valuation
// reads them.
func valuationModelSettings(path string) (projection.Settings, error) {
	return compile.ModelSettings(path)
}

// valuationModelView is projection.InspectSettings as a valuation reads
// the model: what reads, even where the file does not load.
func valuationModelView(path string) (*projection.Settings, error) {
	return projection.InspectSettingsWithoutIndex(path)
}

// valuationPreview loads the model as the valuation's close on its page's
// date reads it (compile.PreviewModel): o with the valuation's own lines,
// as a valuation, on the index scenarios the valuation names.
func (s *Server) valuationPreview(vc *valuationCtx, o runner.Options) (*runner.Model, error) {
	o.Projection = s.modelPath()
	if o.Select == nil {
		o.Select = period.OwnLines(vc.set, vc.setup)
	}
	o.Valuation, o.ValuationIndex = true, compile.ValuationIndex(vc.setup, vc.date)
	return compile.PreviewModel(o, vc.date, vc.setup.HorizonYears)
}

// valuationModelAt loads the model at path as a valuation does, on the
// index scenarios it names (compile.ValuationIndex; nil none: a flat
// index; missingHoldings).
func valuationModelAt(path string, index *runner.ValuationIndex) (*runner.Model, error) {
	return runner.LoadModel(runner.Options{Projection: path, Nonforfeiture: "none", Financials: "none", Valuation: true, ValuationIndex: index})
}

// valuationLineBasis is a line's assumptions (path) as a valuation's run loads
// them: on the model's interest scenarios (set, read as a valuation reads
// it) and a flat index in place of the model's own index scenarios
// (runner.ValuationIndex), so a strategy's index is read by its name.
func valuationLineBasis(set projection.Settings, path string) (*assumptions.Basis, error) {
	return assumptions.LoadBasisWith(path, valuationLiabilityOptions(set))
}

// valuationLiabilityOptions are the liability loader's options as a
// valuation's run reads a line's assumptions: the model's interest
// scenarios (set, read as a valuation reads it) and a flat index in place
// of the model's own index scenarios (runner.ValuationIndex).
func valuationLiabilityOptions(set projection.Settings) assumptions.LoadOptions {
	return assumptions.LoadOptions{InterestRates: set.InterestRates, IndexLevels: scenarios.FlatIndexLevels(max(set.ScenarioCount(), 1))}
}
