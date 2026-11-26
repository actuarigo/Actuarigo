package runner

import (
	"fmt"
	"io"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
)

// buildCompany adds up scenario sc's lines (0 in a single run) into the
// company results and builds the statements on fin (nil: none). project
// gives a line's results when it projects the line (ok), on the earned
// rate pass ep (earnedrate.go: ep.apply gives a line reading the asset
// pool's earned rate its path); a line it does not project takes reuse's
// for the scenario. When some line reads the pool's earned rate, the lines
// reading it are projected again, pass by pass, until it settles
// (solveEarned); the others keep their first projection. Each line's
// report goes in out.info[sc]. logLines, when set, logs the company before
// the statements are built.
func (sh shared) buildCompany(sc int, lines []projection.Line, out, reuse *scenarioResults,
	project func(line projection.Line, ep *earnedPass) (lr *lineResult, ok bool, err error),
	fin *financials.Config, logLines func(company projection.RunResult), w io.Writer) (projection.RunResult, []*financials.Statement, error) {
	n := sh.settings.RunConfig().HorizonMonths
	in := ""
	if sc != 0 {
		in = fmt.Sprintf("scenario %d: ", sc)
	}
	statementsOf := func(company projection.RunResult) ([]*financials.Statement, error) {
		cfg, err := sh.segmentedFin(fin, company, lines) // the company's segments, with structure (segments.go)
		if err != nil {
			if in != "" {
				err = fmt.Errorf("scenario %d: %w", sc, err)
			}
			return nil, err
		}
		statements, err := buildStatements(company, out.periodStarts, cfg, sh.finCfg.InitialSurplus, sh.settings.CashFlowTiming, "")
		if err != nil && in != "" {
			err = fmt.Errorf("scenario %d: %w", sc, err)
		}
		return statements, err
	}
	type projected struct {
		total *projection.Aggregate // the line's total, all the company takes of it
		info  *lineInfo
	}
	first := map[string]projected{} // the lines that read no earned rate, as pass 1 projected them
	company, statements, ep, err := sh.solveEarned(sc, fin, w, func(ep *earnedPass) (projection.RunResult, []*financials.Statement, error) {
		company := projection.RunResult{Groups: map[string]*projection.Aggregate{projection.TotalGroup: projection.NewAggregate(n)}}
		out.info[sc] = map[string]*lineInfo{}
		for _, line := range lines {
			if p, ok := first[line.Name]; ok && ep.pass > 1 {
				out.info[sc][line.Name] = p.info
				addAggregate(company, line.Name, p.total)
				continue
			}
			lr, ok, err := project(line, ep)
			if err != nil {
				return company, nil, err
			}
			if !ok {
				addAggregate(company, line.Name, reuse.company[sc].Groups[line.Name])
				out.info[sc][line.Name] = reuse.info[sc][line.Name]
				continue
			}
			if !ep.reads[line.Name] {
				first[line.Name] = projected{lr.res.Groups[projection.TotalGroup], lr.info}
			} else {
				ep.results[line.Name] = lr
			}
			out.info[sc][line.Name] = lr.info
			addToCompany(company, line.Name, lr.res)
		}
		if fin == nil || !ep.iterating() {
			return company, nil, nil // the statements are built once, below
		}
		statements, err := statementsOf(company)
		return company, statements, err
	})
	if err != nil {
		return company, nil, err
	}
	if ep.iterating() {
		// The lines reading the earned rate write their outputs, from the
		// pass the solve ended on.
		ep.writing = true
		for _, line := range lines {
			if !ep.reads[line.Name] {
				continue
			}
			if _, _, err := project(line, ep); err != nil {
				return company, nil, err
			}
		}
	}
	ep.flush(w, lines)
	if logLines != nil {
		logLines(company)
	}
	if fin == nil {
		return company, nil, nil
	}
	if statements == nil {
		if statements, err = statementsOf(company); err != nil {
			return company, nil, err
		}
	}
	for _, note := range statements[len(statements)-1].Notes {
		fmt.Fprintf(w, "assets      %s%s\n", in, note)
	}
	if sh.segments == nil || fin.InvestmentIncome != financials.IncomeAssetPortfolio || fin.Assets == nil {
		if err := sh.checkPoolCash(portfolioOf(statements, projection.TotalGroup), fin.Assets, ep.iterating(), sc, "", w); err != nil {
			return company, nil, err
		}
		return company, statements, nil
	}
	for _, st := range statements {
		if st.Group != projection.TotalGroup {
			continue
		}
		for _, g := range st.Segments {
			if err := sh.checkPoolCash(g.Result, g.Assets, len(ep.readsIn(g.Name)) > 0, sc, g.Name, w); err != nil {
				return company, nil, err
			}
		}
	}
	if segmentStatements != nil {
		segmentStatements(sc, statements)
	}
	return company, statements, nil
}

// writeCompanyOutputs writes the company files into dir (a run's output
// folder, or a scenario's): the aggregates by line, the opening
// reconciliation, the deals' totals (reinsurance_deals.csv, when a line
// names a deal file), and with statements the statements, their workbook
// (labelled label) and the asset outputs, on the financials fin. basisOf
// is each line's basis, by name.
func (sh shared) writeCompanyOutputs(dir string, company projection.RunResult, months int, basisOf map[string]*assumptions.Basis, lines []projection.Line,
	info map[string]*lineInfo, statements []*financials.Statement, fin *financials.Config, label workbookLabel, log io.Writer) error {
	basisFor := basisLookup(basisOf, &assumptions.Basis{Name: "(all lines)"})
	if err := writeAggregates(dir, company, months, basisFor, sh.settings, sh.labelsFor, sh.companyColumns(company, lines, info)); err != nil {
		return err
	}
	if err := writeCompanyReconciliation(dir, company, lines, info); err != nil {
		return err
	}
	if err := writeDeals(dir, company, lines, sh.treaties, months, sh.settings); err != nil {
		return err
	}
	if sh.structure != nil && hasStructureChecks(&sh.settings, dealsWithAssets(sh.settings.Lines, sh.structureTreaties())) {
		if err := writeStructureSummary(dir, company, sh.structure, lines, sh.intercompany, statements, log); err != nil {
			return err
		}
	}
	if err := writeIntercompanyReconciliation(dir, company, lines, sh.intercompany, months, sh.settings, log); err != nil {
		return err
	}
	if statements == nil {
		return nil
	}
	if err := writeStatements(dir, statements, sh.settings); err != nil {
		return err
	}
	if err := writeStatementWorkbook(dir, statements, sh.settings, fin, label); err != nil {
		return err
	}
	return writeAssetOutputs(dir, statements, fin, log)
}
