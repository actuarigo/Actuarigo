package financials

// The company's asset segments (VB01_4e; decision D11). Company statements,
// asset_portfolio investment income, any regime: with structure, the
// company's asset projection is the sum of its segments' projections, each
// segment projected on the liabilities of the blocks using it:
//
//   - a pooled segment (the general account) opens with today's company
//     rule: cash = its blocks' opening liabilities + the initial surplus
//     (held by the first pooled segment) − its holdings' book value and
//     accrued interest, after opening_assets.scale_to as the financials set
//     it;
//   - a standalone segment (a trust or funds-withheld account) opens as the
//     account stands: its holdings and its own opening_cash, never scaled
//     and nothing derived from liabilities (the view the asset solve takes,
//     VB01_2e). When its holdings at market plus accrued interest and cash
//     are less than its blocks' opening liabilities, a note says so; the
//     projection runs on what it holds, and the strategy's shortfall rule
//     meets the flows it cannot.
//
// The company statement's investment income is the summed segments'; its
// opening assets are the segments' (a standalone account's own position in
// place of its liabilities). A model with one pooled segment of every line
// and portfolio is exactly the projection without structure.

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/projection"
)

// Segment is one asset segment of the company, as the runner gives it.
type Segment struct {
	Name string
	// Assets is the segment's holdings on the run's scenario, unscaled:
	// its portfolios (or the holdings its where selects) under its blocks'
	// strategy. ScaleTo is the financials' for a pooled segment, none for a
	// standalone one.
	Assets *assets.Config
	// Standalone is a segment of standalone blocks (or of none): the
	// account as it stands. OpeningCash is its own opening_cash.
	Standalone  bool
	OpeningCash float64
	// Account is the account's kind for the notes ("trust", "funds
	// withheld account"; "account" when none is known).
	Account string
	// Blocks are the blocks using the segment, named in its notes.
	Blocks []string
	// Liabilities are its blocks' lines summed (the company total itself
	// for a segment of every line); nil for none.
	Liabilities *projection.Aggregate
	// Surplus is set on the segment holding the initial surplus: the first
	// pooled segment. With initial_surplus per entity
	// (Config.InitialSurplusByEntity, VB01_12e) it is set on each entity's
	// first pooled segment, and SurplusAmount is what it holds: its
	// entities' amounts.
	Surplus       bool
	SurplusAmount float64
}

// SegmentResult is a segment's projection behind the company statements.
type SegmentResult struct {
	Name               string
	Standalone         bool
	Assets             *assets.Config // the config projected (scaled, for a pooled segment with scale_to)
	Result             *assets.Result
	OpeningLiabilities float64
	OpeningScale       float64 // opening_assets.scale_to's factor, or 0
	// Short is how far a standalone account's opening holdings at market,
	// accrued interest and cash fall short of its opening liabilities (0
	// when they do not).
	Short float64
}

// segmentIncome is portfolioIncome for the company total with segments:
// each projected on its own liabilities, the statement's portfolio their
// sum.
func (s *Statement) segmentIncome(a *projection.Aggregate, cfg *Config, initialSurplus float64) (func(t int, reservesBOM, start, flow float64) float64, error) {
	n := a.Len()
	multi := len(cfg.Segments) > 1
	in := func(g *Segment) string {
		if multi {
			return "segment " + g.Name + ": "
		}
		return ""
	}
	var results []*assets.Result
	adjust, delta, surplusHeld := false, 0.0, false
	byEntity := cfg.InitialSurplusByEntity != nil
	held := 0.0 // with initial_surplus per entity: the amounts the segments hold
	for i := range cfg.Segments {
		g := &cfg.Segments[i]
		if g.Assets == nil {
			return nil, fmt.Errorf("segment %s: no holdings loaded", g.Name)
		}
		opt := assets.Options{ValuationDate: s.PeriodStart[0].AddDate(0, 0, -1), Months: n, MarketValues: true, ByPortfolio: multi}
		liab := 0.0
		// Each segment pays the tax on its own blocks' taxable income and
		// its own investment income, so the segments' tax is the company's.
		var err error
		if opt.MonthEndCashFlow, err = cfg.taxFlow(g.Liabilities, s.PeriodStart, n); err != nil {
			return nil, fmt.Errorf("segment %s: %w", g.Name, err)
		}
		switch {
		case g.Liabilities == a:
			opt.LiabilityCashFlow, liab = LiabilityNetCashFlows(a), s.OpeningLiabilities()
		case g.Liabilities != nil:
			opt.LiabilityCashFlow = LiabilityNetCashFlows(g.Liabilities)
			var err error
			if liab, err = openingLiabilities(g.Liabilities, cfg, s.PeriodStart); err != nil {
				return nil, fmt.Errorf("segment %s: %w", g.Name, err)
			}
		default:
			opt.LiabilityCashFlow = make([]float64, n)
		}
		sr := SegmentResult{Name: g.Name, Standalone: g.Standalone, OpeningLiabilities: liab}
		portfolio := g.Assets
		opening := 0.0
		for i := range portfolio.Bonds {
			b := &portfolio.Bonds[i]
			opening += b.BookValue + b.AccruedInterest()
		}
		if g.Standalone {
			if portfolio.ScaleTo != assets.ScaleNone && portfolio.ScaleTo != "" {
				return nil, fmt.Errorf("segment %s is standalone: opening_assets.scale_to %s applies to pooled segments only; a standalone account is projected as it stands", g.Name, portfolio.ScaleTo)
			}
			opt.OpeningCash = g.OpeningCash
			held := g.OpeningCash
			for i := range portfolio.Bonds {
				b := &portfolio.Bonds[i]
				held += b.MarketValue + b.AccruedInterest()
			}
			if short := liab - held; short > 0.005 {
				sr.Short = short
				s.Notes = append(s.Notes, fmt.Sprintf("%s: %s holds %s against opening liabilities of %s, short by %s",
					shortOf(g), account(g.Account), Amount(held), Amount(liab), Amount(short)))
			}
			adjust = true
			delta += opening + g.OpeningCash - liab
		} else {
			surplus := 0.0
			switch {
			case byEntity:
				if g.Surplus {
					surplus = g.SurplusAmount
					held += surplus
				}
			case g.Surplus && !surplusHeld:
				surplus, surplusHeld = initialSurplus, true
			}
			if to := portfolio.ScaleTo; to == assets.ScaleLiabilities || to == assets.ScaleLiabilitiesPlusSurplus {
				target := liab
				if to == assets.ScaleLiabilitiesPlusSurplus {
					target += surplus
				}
				if !(opening > 0) || !(target > 0) {
					return nil, fmt.Errorf("%s%s: opening_assets.scale_to %s: cannot scale holdings of %.2f to %.2f", in(g), portfolio.SourceFile, to, opening, target)
				}
				portfolio = portfolio.Scale(target / opening)
				sr.OpeningScale = portfolio.OpeningScale
				if !multi {
					s.OpeningAssetScale = portfolio.OpeningScale
				}
				s.Notes = append(s.Notes, fmt.Sprintf("%sopening assets scaled by %.10f (opening_assets.scale_to %s): holdings %.2f to %.2f", in(g), portfolio.OpeningScale, to, opening, target))
				opening = target
			}
			opt.OpeningCash = liab + surplus - opening
			before := len(s.Notes)
			if err := s.checkOpeningCash(portfolio, opt.OpeningCash, liab); err != nil {
				if multi {
					return nil, fmt.Errorf("segment %s: %w", g.Name, err)
				}
				return nil, err
			}
			for k := before; k < len(s.Notes); k++ {
				s.Notes[k] = in(g) + s.Notes[k]
			}
		}
		opt.SnapshotMonths = s.YearEndMonths()
		if m := cfg.RollMonth; m > 0 && !slices.Contains(opt.SnapshotMonths, m) {
			opt.SnapshotMonths = append(opt.SnapshotMonths, m)
		}
		r, err := assets.Project(portfolio, opt)
		if err != nil {
			if multi {
				return nil, fmt.Errorf("segment %s: %w", g.Name, err)
			}
			return nil, err
		}
		if multi {
			for k := range r.Snapshots {
				for j := range r.Snapshots[k].Holdings {
					r.Snapshots[k].Holdings[j].Segment = g.Name
				}
			}
		}
		sr.Assets, sr.Result = portfolio, r
		s.Segments = append(s.Segments, sr)
		results = append(results, r)
	}
	if byEntity {
		// An entity's first pooled segment that holds nothing in this run
		// leaves its amount unheld, as the scalar form's does.
		if un := initialSurplus - held; math.Abs(un) > 0.005 {
			adjust = true
			delta -= un
			s.Notes = append(s.Notes, fmt.Sprintf("%s of the initial surplus is held by no segment: an entity's first pooled segment holds nothing in this run, so the company's opening assets leave it out", Amount(un)))
		}
	} else if !surplusHeld && initialSurplus != 0 {
		// Every segment is standalone: no account holds the initial surplus.
		adjust = true
		delta -= initialSurplus
		s.Notes = append(s.Notes, fmt.Sprintf("the initial surplus of %s is held by no segment: every segment is a standalone account, so the company's opening assets are the accounts'", Amount(initialSurplus)))
	}
	if adjust {
		s.OpeningAssets += delta
		s.OpeningSurplus += delta
	}
	r := assets.Sum(results...)
	s.Portfolio = r
	copy(s.InvestmentExpenses, r.InvestmentExpenses)
	copy(s.DefaultLosses, r.DefaultLosses)
	return func(t int, _, _, _ float64) float64 { return r.NetInvestmentIncome[t] }, nil
}

// openingLiabilities are the opening liabilities a statement of the
// aggregate a gives (Statement.OpeningLiabilities): the reserves carried
// net of the reserve credit, and dividend accumulations, at the valuation
// date. It builds the statement on the NIER basis (the opening position
// does not depend on the income basis).
func openingLiabilities(a *projection.Aggregate, cfg *Config, periodStarts []time.Time) (float64, error) {
	cp := *cfg
	cp.InvestmentIncome, cp.Assets, cp.Segments = IncomeNIER, nil, nil
	st, err := build(projection.TotalGroup, a, periodStarts, &cp, 0, 0.5, nil)
	if err != nil {
		return 0, err
	}
	return st.OpeningLiabilities(), nil
}

// shortOf names a standalone segment in its shortfall note: the blocks
// using it and the segment ("deal7 (segment tr07)"), or the segment alone.
func shortOf(g *Segment) string {
	if len(g.Blocks) == 0 {
		return g.Name
	}
	names := g.Blocks[0]
	for i, b := range g.Blocks[1:] {
		if i == len(g.Blocks)-2 {
			names += " and " + b
		} else {
			names += ", " + b
		}
	}
	return names + " (segment " + g.Name + ")"
}

func account(kind string) string {
	if kind == "" {
		return "account"
	}
	return kind
}

// Amount is a money amount for a note: millions with one decimal
// ("812.4m") from a million up, else to the cent.
func Amount(x float64) string {
	if math.Abs(x) >= 1e6 {
		return fmt.Sprintf("%.1fm", x/1e6)
	}
	return fmt.Sprintf("%.2f", x)
}
