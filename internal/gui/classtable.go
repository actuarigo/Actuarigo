package gui

// The coverage check of a table on an asset class key (TB1b):
//
//	POST /api/rate-table/check {portfolio, class, key, file}
//
// loads the portfolio alone as a run reads it (loadPortfolioAlone, the
// saved files) and answers how many of the class's holdings the key's
// table has no row for, by combination: the records and combinations the
// load counted (assets.ClassInfo.TableMisses), which ran at the key's
// blank value. The answer has rateTableCheck's shape (Records the class's
// holdings, Missing those without a row, Combos their key values), with no
// columns: TB2a reads it for a class field's amber state.

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/actuarigo/actuarigo/assets"
)

// classTableKeys are the class keys that vary by holding, so may read a
// table (assets' holding rules, as their loader names them).
var classTableKeys = []string{"investment_expense", "defaults.rate", "calls.threshold", "extension.trigger", "extension.share",
	"extension.months", "extension.refinance_term_years", "prepayment.cpr"}

// checkClassTable is the check of an asset class key's table.
func (s *Server) checkClassTable(req rateTableCheckReq) (*rateTableCheck, error) {
	if !slices.Contains(classTableKeys, req.Key) {
		return nil, fmt.Errorf("%s is not a class key that varies by holding", req.Key)
	}
	model := s.modelPath()
	if model == "" {
		return nil, errNoModel
	}
	ps, _, err := modelAssets(s.files(), model)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(ps, func(p portfolioForm) bool { return p.Name == req.Portfolio })
	if i < 0 {
		return nil, fmt.Errorf("the model has no asset portfolio %q", req.Portfolio)
	}
	out := &rateTableCheck{File: req.File, Columns: []rateTableColumnRead{}, Options: []string{}, Errors: []string{}, Combos: []tableMissCombo{}}
	set := s.runSettings()
	if set == nil {
		out.Errors = append(out.Errors, "the projection does not load, so the class is not checked as a run reads it")
		return out, nil
	}
	dir, p := filepath.Dir(model), ps[i]
	c, err := loadPortfolioAlone(dir, p, resolve(dir, p.Assumptions), set)
	if err != nil {
		out.Errors = append(out.Errors, uiTexts(err)...)
		return out, nil
	}
	if len(c.Pool.Portfolios) == 0 {
		return out, nil
	}
	classes := c.Pool.Portfolios[0].Classes
	k := slices.IndexFunc(classes, func(x assets.ClassInfo) bool { return x.Name == req.Class })
	if k < 0 {
		return nil, errors.New("the portfolio has no asset class " + req.Class)
	}
	out.Checked, out.Records = true, classes[k].Holdings
	out.FirstValueOnly = classes[k].Assumptions.FirstValueOnly(req.Key, req.File)
	for _, m := range classes[k].TableMisses {
		if m.Key == req.Key && (req.File == "" || m.File == req.File) {
			out.Missing += m.Missing
			out.Combos = append(out.Combos, comboWords(m.Combos)...)
		}
	}
	return out, nil
}
