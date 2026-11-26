package runner

import (
	"io"

	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
)

// rolledProjection uses the company's ordinary projection and earned settlement
// path. Uncoupled lines keep their first projection, including rolled bytes;
// coupled lines retain only the final pass. Assets are the actual held base.
func rolledProjection(sh shared, pls []*preparedLine, t int, root string, w io.Writer) ([][]rolledFile, []*projection.Aggregate, []*financials.Statement, *rolledHeld, error) {
	if len(pls) == 0 {
		return nil, nil, nil, new(rolledHeld), nil
	}
	type rolledLine struct {
		files  []rolledFile
		held   int64
		result *lineResult
	}
	kept := map[string]rolledLine{}
	prepared := map[string]*preparedLine{}
	var lines []projection.Line
	for _, pl := range pls {
		lines = append(lines, pl.line)
		prepared[pl.line.Name] = pl
	}
	out := &scenarioResults{periodStarts: pls[0].engine.PeriodStarts(), info: map[int]map[string]*lineInfo{}}
	fin := sh.finCfg
	if fin != nil {
		cp := *fin
		cp.RollMonth = t
		fin = &cp
	}
	held := new(rolledHeld)
	_, statements, err := sh.buildCompany(0, lines, out, nil, func(line projection.Line, ep *earnedPass) (*lineResult, bool, error) {
		if ep.writing {
			return kept[line.Name].result, true, nil // rolled bytes already retain the final pass
		}
		pl := prepared[line.Name]
		if _, err := ep.apply(line.Name, pl); err != nil {
			return nil, false, err
		}
		lineHeld := &rolledHeld{bytes: held.bytes}
		fs, total, err := rolledInforce(pl, sh, t, root, lineHeld)
		if err != nil {
			return nil, false, err
		}
		// rolledInforce counted both retained and replacement bytes while building
		// each row. Release the old pass only after its replacement is complete.
		lineBytes := lineHeld.bytes - held.bytes
		held.bytes = lineHeld.bytes - kept[line.Name].held
		lr := &lineResult{res: projection.RunResult{Groups: map[string]*projection.Aggregate{projection.TotalGroup: total}}}
		kept[line.Name] = rolledLine{fs, lineBytes, lr}
		return lr, true, nil
	}, fin, nil, w)
	var files [][]rolledFile
	var totals []*projection.Aggregate
	if err == nil {
		for _, line := range lines {
			k := kept[line.Name]
			files = append(files, k.files)
			totals = append(totals, k.result.res.Groups[projection.TotalGroup])
		}
	}
	return files, totals, statements, held, err
}

// ordinaryRolledProjection preserves the CLI's existing single-pass roll. The
// reporting caller explicitly opts in to held-asset earned settlement above.
func ordinaryRolledProjection(sh shared, pls []*preparedLine, t int, root string) ([][]rolledFile, []*projection.Aggregate, *rolledHeld, error) {
	var files [][]rolledFile
	var totals []*projection.Aggregate
	held := new(rolledHeld)
	for _, pl := range pls {
		fs, total, err := rolledInforce(pl, sh, t, root, held)
		if err != nil {
			return nil, nil, held, err
		}
		files, totals = append(files, fs), append(totals, total)
	}
	return files, totals, held, nil
}
