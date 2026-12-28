package gui

// Remove for the Assets menu (spec 19), on remove.go's endpoint: a
// portfolio, a strategy, a portfolio's holdings or cash flow file, and an
// asset file format. Data files (holdings, cash flows, universes) are never
// deleted; a portfolio's assumptions file or a strategy's file only when the
// dialog's box is ticked and nothing else reads it.

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// sensFilesOf are the sensitivities files the model's projections name,
// each once.
func (s *Server) sensFilesOf(list projectionsResp) []string {
	var out []string
	for _, p := range list.Projections {
		if rf, ok := readRunFileWith(s.files(), p.RunFile); ok && rf.Sensitivities != "" {
			if f := resolve(filepath.Dir(p.RunFile), rf.Sensitivities); !slices.Contains(out, f) && s.files().Exists(f) {
				out = append(out, f)
			}
		}
	}
	return out
}

// planPortfolio is the plan for removing a portfolio: from the model, from
// every projection that lists it (refused where it is the only one), from
// every sensitivity's portfolios: (refused where that is all the
// sensitivity changes); the box may delete its assumptions file when no
// other portfolio, strategy or sensitivity reads it.
func (s *Server) planPortfolio(name string) (*removePlan, error) {
	plan, err := s.planHead("portfolio", name, false)
	if err != nil {
		return nil, err
	}
	ps, _, err := modelAssets(s.files(), plan.model)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(ps, func(p portfolioForm) bool { return p.Name == name })
	if i < 0 {
		return nil, fmt.Errorf("the model has no portfolio %s", name)
	}
	list := s.projections()
	plan.dropFromRuns(list, s.files(), func(rf *runner.RunFile) []string { return rf.Portfolios }, "portfolios",
		func(n string) bool { return n == name },
		func(proj string) string {
			return fmt.Sprintf("projection %s selects only %s: remove that projection, or tick another portfolio in it, first", proj, name)
		})
	dir := filepath.Dir(plan.model)
	others := map[string]bool{} // files something left reads
	for _, p := range ps {
		if p.Name != name && p.Assumptions != "" {
			chainInto(others, s.files(), resolve(dir, p.Assumptions))
		}
	}
	for _, f := range s.sensFilesOf(list) {
		var drop []string
		for _, x := range readSensitivityForms(f) {
			for _, n := range x.PortfolioOrder {
				if n != name {
					chainInto(others, s.files(), x.Portfolios[n])
				}
			}
			if x.AllPortfolios != "" {
				others[x.AllPortfolios] = true
			}
			if !slices.Contains(x.PortfolioOrder, name) {
				continue
			}
			if len(x.PortfolioOrder) == 1 && len(x.LineOrder) == 0 && x.Financials == "" && x.AllLines == "" && x.AllPortfolios == "" && x.Strategy == "" {
				plan.Refused = append(plan.Refused, fmt.Sprintf("sensitivity %s changes only %s: remove it on Sensitivities first", x.Name, name))
				continue
			}
			plan.Sensitivities = append(plan.Sensitivities, x.Name)
			// Its override extends the assumptions: they are read, so kept.
			chainInto(others, s.files(), x.Portfolios[name])
			if !slices.Contains(drop, name) {
				drop = append(drop, name)
			}
		}
		if len(drop) > 0 {
			plan.sens = append(plan.sens, sensEdit{f, drop, "portfolios"})
		}
	}
	if a := ps[i].Assumptions; a != "" {
		abs, _ := filepath.Abs(resolve(dir, a))
		if !others[abs] && inside(dir, abs) && s.files().Exists(abs) {
			plan.Deletable = append(plan.Deletable, abs)
		}
	}
	lines, err := projectionLines(plan.model)
	if err != nil {
		return nil, err
	}
	s.refuseDeals(plan, lines, []string{name})
	return plan, s.planStructure(plan, []string{name})
}

// planStrategy is the plan for removing a strategy no projection or
// sensitivity uses; the box may delete its file when no other strategy
// extends it.
func (s *Server) planStrategy(name string) (*removePlan, error) {
	plan, err := s.planHead("strategy", name, false)
	if err != nil {
		return nil, err
	}
	_, ss, err := modelAssets(s.files(), plan.model)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(ss, func(x strategyForm) bool { return x.Name == name })
	if i < 0 {
		return nil, fmt.Errorf("the model has no strategy %s", name)
	}
	list := s.projections()
	var users []removeUser
	for _, p := range list.Projections {
		if rf, ok := readRunFileWith(s.files(), p.RunFile); ok && strings.TrimSpace(rf.Strategy) == name {
			users = append(users, removeUser{Name: p.Name, Kind: "projection"})
		}
	}
	blocks, err := s.strategyBlocks(plan.model, name)
	if err != nil {
		return nil, err
	}
	if users = append(users, blocks...); len(users) > 0 {
		plan.refuseUsedBy(users, "choose another strategy there first")
	}
	dir := filepath.Dir(plan.model)
	others := map[string]bool{}
	for j, x := range ss {
		if j != i {
			chainInto(others, s.files(), resolve(dir, x.File))
		}
	}
	for _, f := range s.sensFilesOf(list) {
		for _, x := range readSensitivityForms(f) {
			switch {
			case x.Strategy == name:
				plan.Refused = append(plan.Refused, fmt.Sprintf("sensitivity %s runs it: change or remove that sensitivity first", x.Name))
			case x.Strategy != "" && !s.modelStrategy(x.Strategy):
				chainInto(others, s.files(), x.StrategyFile)
			}
		}
	}
	abs, _ := filepath.Abs(resolve(dir, ss[i].File))
	if !others[abs] && inside(dir, abs) && s.files().Exists(abs) {
		plan.Deletable = append(plan.Deletable, abs)
	}
	return plan, nil
}

// planAssetFile is the plan for taking a holdings or cash flow file out of
// a portfolio; the file stays on disk. A portfolio left with no holdings
// file is incomplete: a projection that lists it beside others then lists
// the others; one that lists it alone is left (its run says why).
func (s *Server) planAssetFile(name, path string) (*removePlan, error) {
	plan, err := s.planHead("asset_file", name, false)
	if err != nil {
		return nil, err
	}
	ps, _, err := modelAssets(s.files(), plan.model)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(ps, func(p portfolioForm) bool { return p.Name == name })
	if i < 0 {
		return nil, fmt.Errorf("the model has no portfolio %s", name)
	}
	dir := filepath.Dir(plan.model)
	abs, _ := filepath.Abs(path)
	plan.file = abs
	in := func(fs []assetFileForm) bool {
		return slices.ContainsFunc(fs, func(f assetFileForm) bool { return resolve(dir, f.File) == abs })
	}
	if !in(ps[i].files()) {
		return nil, fmt.Errorf("portfolio %s does not read %s", name, filepath.Base(path))
	}
	left := removeClassFile(ps[i], dir, abs)
	if len(left.Classes) > 0 {
		return plan, nil
	}
	for _, p := range s.projections().Projections {
		rf, ok := readRunFileWith(s.files(), p.RunFile)
		if !ok || len(rf.Portfolios) < 2 || !slices.Contains(rf.Portfolios, name) {
			continue
		}
		plan.Projections = append(plan.Projections, p.Name)
		plan.runs = append(plan.runs, runEdit{p.RunFile, slices.DeleteFunc(slices.Clone(rf.Portfolios), func(n string) bool { return n == name }), "portfolios"})
	}
	return plan, nil
}

// planAssetLayout is the plan for removing an asset file format no
// portfolio's file nor strategy's universe reads.
func (s *Server) planAssetLayout(plan *removePlan, abs string) (*removePlan, error) {
	dir := filepath.Dir(plan.model)
	ps, ss, err := modelAssets(s.files(), plan.model)
	if err != nil {
		return nil, err
	}
	var users []removeUser
	for _, p := range ps {
		for _, f := range p.files() {
			u := removeUser{Name: p.Name, Kind: "portfolio"}
			if !layout.Builtin(f.Layout) && resolve(dir, f.Layout) == abs && !slices.Contains(users, u) {
				users = append(users, u)
			}
		}
	}
	for _, st := range ss {
		if row := describeStrategy(s.files(), dir, st, "", nil); row.Layout == abs {
			users = append(users, removeUser{Name: st.Name, Kind: "strategy"})
		}
	}
	if len(users) > 0 {
		plan.refuseUsedBy(users, "give "+themIt(len(users))+" another format first")
	}
	plan.Deletable = append(plan.Deletable, abs)
	return plan, nil
}

// removeClassFile is p without the file abs: a class whose holdings file it
// is goes with its companions and cash flows; a companion or cash flow file
// leaves its class.
func removeClassFile(p portfolioForm, dir, abs string) portfolioForm {
	gone := func(f assetFileForm) bool { return resolve(dir, f.File) == abs }
	var cs []classForm
	for _, c := range p.Classes {
		if gone(assetFileForm{File: c.File}) {
			continue
		}
		c.Companions = slices.DeleteFunc(slices.Clone(c.Companions), gone)
		c.Cashflows = slices.DeleteFunc(slices.Clone(c.Cashflows), gone)
		cs = append(cs, c)
	}
	p.Classes = cs
	return p
}

// removeAsset changes the model for a portfolio, strategy or asset_file
// plan.
func (s *Server) removeAsset(plan *removePlan) error {
	ps, ss, err := modelAssets(s.files(), plan.model)
	if err != nil {
		return err
	}
	dir := filepath.Dir(plan.model)
	switch plan.Kind {
	case "portfolio":
		err = s.writePortfolios(plan.model, slices.DeleteFunc(ps, func(p portfolioForm) bool { return p.Name == plan.Name }))
	case "strategy":
		err = s.writeStrategies(plan.model, slices.DeleteFunc(ss, func(x strategyForm) bool { return x.Name == plan.Name }))
	case "asset_file":
		for i := range ps {
			if ps[i].Name == plan.Name {
				ps[i] = removeClassFile(ps[i], dir, plan.file)
			}
		}
		err = s.writePortfolios(plan.model, ps)
	}
	if err != nil {
		return err
	}
	plan.Changed = append(plan.Changed, plan.model)
	return nil
}
