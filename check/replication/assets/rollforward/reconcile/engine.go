//go:build ignore

// Matched native asset-engine run. Run from the repository root.
package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"slices"
	"strconv"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/projection"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func main() {
	set := must(projection.LoadSettings("examples/starter/model/config/projections/all_blocks.projection.yaml")) // the dates are the projection's own (#517)
	block := set.Structure.BlockOf("bm_myga")
	if block == nil || block.Name != "bm_myga" || block.Fungibility != projection.FungibilityStandalone {
		panic("expected standalone bm_myga block")
	}
	i := slices.IndexFunc(set.Structure.Segments, func(s projection.Segment) bool { return s.Name == block.Segment })
	if i < 0 {
		panic("missing starter segment")
	}
	segment := set.Structure.Segments[i]
	if len(segment.Portfolios) != 1 || len(segment.Where) != 0 {
		panic("expected one whole starter portfolio")
	}
	var spec assets.PortfolioSpec
	for _, p := range set.Portfolios {
		if p.Name != segment.Portfolios[0] {
			continue
		}
		spec = assets.PortfolioSpec{Name: p.Name, Tags: p.Tags, Assumptions: p.Assumptions}
		for _, g := range p.Classes {
			spec.Classes = append(spec.Classes, assets.ClassSpec{Name: g.Name, Type: g.Type, Holdings: assets.FileRef{File: g.File, Layout: g.Layout}, Assumptions: g.Assumptions})
		}
	}
	var strategy *assets.StrategyRef
	for _, s := range set.Strategies {
		if s.Name == block.Strategy {
			strategy = &assets.StrategyRef{Name: s.Name, File: s.File}
		}
	}
	if strategy == nil {
		panic("missing starter strategy")
	}
	pool := assets.PoolSpec{Source: set.SourceFile, ValuationDate: set.ValuationDate, Portfolios: []assets.PortfolioSpec{spec}}
	opts := assets.LoadOptions{InterestRates: set.InterestRates}
	hold := must(assets.LoadPool(pool, opts))
	pool.Strategy = strategy
	configured := must(assets.LoadPool(pool, opts))
	hold.Cash.Rate = configured.Cash.Rate // Retain the cash rate only. No trades or floor.
	hold = must(hold.ForScenario(1))
	if len(hold.Bonds) != 294 {
		panic(fmt.Sprintf("loaded %d holdings, want 294", len(hold.Bonds)))
	}
	r := must(assets.Project(hold, assets.Options{ValuationDate: set.ValuationDate, Months: 12 * set.HorizonYears, OpeningCash: segment.OpeningCash, NoCashFloor: true}))
	if len(r.Trades) != 0 {
		panic("matched case traded")
	}
	w := csv.NewWriter(os.Stdout)
	put := func(a ...string) {
		if err := w.Write(a); err != nil {
			panic(err)
		}
	}
	row := func(m int, values ...float64) {
		a := []string{strconv.Itoa(m)}
		for _, v := range values {
			a = append(a, strconv.FormatFloat(v, 'f', 8, 64))
		}
		put(a...)
	}
	put("month", "coupon_cash", "principal_cash", "cash_interest", "total_asset_cash_flow", "net_investment_income", "ending_holdings_book", "ending_accrued_interest", "ending_cash", "ending_book_including_cash_excluding_accrued")
	row(0, 0, 0, 0, 0, 0, r.OpeningBookValue, r.OpeningAccruedInterest, r.OpeningCash, r.OpeningBookValue+r.OpeningCash)
	for i, c := range r.Cash {
		row(i+1, r.Coupons[i], r.Principal[i], r.CashInterest[i], r.Coupons[i]+r.Principal[i]+r.CashInterest[i], r.NetInvestmentIncome[i], r.BookValue[i], r.AccruedInterest[i], c, r.BookValue[i]+c)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		panic(err)
	}
}
