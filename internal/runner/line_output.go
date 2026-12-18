package runner

import (
	"path/filepath"

	"github.com/actuarigo/actuarigo/projection"
)

// streams reports whether the line's projection streams some output file
// the run asks for: policy_summary.csv, monthly detail,
// rejected_records.csv (reject_rows) or model_point_groups.csv (an in-force
// line's records grouped). Its other files are written from its results
// (writeOutputs).
func (pl *preparedLine) streams(o Options) bool {
	inforce := pl.plan == nil
	return o.PolicySummary || detailFilter(o.Detail) != nil || inforce && (o.RejectRows || !o.Seriatim)
}

// writeLine writes the files of the line's result lr that are written from
// it, not streamed while the line projects: load_report.csv (from the
// projection's load report), the aggregates, the opening reconciliation,
// the reinsurance flows and the line's statements. A result read back
// rather than projected (lr.replay) writes the streamed files it kept
// first, as the projection would have.
func (pl *preparedLine) writeLine(o Options, sh shared, dir string, lr *lineResult) error {
	engine := pl.engine
	if lr.replay {
		if err := pl.writeStreamed(o, dir, lr); err != nil {
			return err
		}
	}
	res, info := lr.res, lr.info
	if o.LoadReport {
		groups, limit := len(res.Groups)-1, engine.MaxGroupsOf(res)
		if groupsLimitForTest != nil {
			limit = groupsLimitForTest(groups)
		}
		if err := lr.writeLoadReport(filepath.Join(dir, "load_report.csv"), groupsWarning(o, groups, limit), sh.notAppliedRows(pl.line.Name)); err != nil {
			return err
		}
	}
	labels := func(string) basisLabels { return sh.labelsFor(pl.line.Name) }
	if err := writeAggregates(dir, res, engine.Months(), basisLookup(nil, pl.basis), sh.settings, labels, info.columns(res)); err != nil {
		return err
	}
	if pl.ledger != nil {
		if err := writeReconciliation(filepath.Join(dir, "opening_reconciliation.csv"), "group", lineReconciliation(res, info), pl.ledger.Has); err != nil {
			return err
		}
	}
	if engine.Treaties() != nil {
		if err := writeReinsurance(dir, res, sh.settings, engine.Treaties()); err != nil {
			return err
		}
	}
	if sh.finCfg != nil {
		fin := sh.finCfg
		if pl.fin != nil {
			fin = pl.fin
		}
		fin = fin.ForLine(pl.line.Name)
		statements, err := buildStatements(res, engine.PeriodStarts(), fin, 0, sh.settings.CashFlowTiming, pl.line.Name)
		if err != nil {
			return err
		}
		if err := writeStatements(dir, statements, sh.settings); err != nil {
			return err
		}
		if err := writeStatementWorkbook(dir, statements, sh.settings, fin, sh.workbookLabelFor(o, pl.line.Name, pl.scenario, []projection.Line{pl.line})); err != nil {
			return err
		}
	}
	if lineWritten != nil && !lr.replay {
		return lineWritten(pl, o, sh, dir, lr)
	}
	return nil
}
