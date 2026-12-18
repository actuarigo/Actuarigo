//go:build ignore

// Export actual engine results for each of the two at-par starter CLOs.
// Run explicitly by filename from the repository root.
package main

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/scenarios"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	p := func(s string) string {
		return filepath.Join("examples/starter/model/config", s)
	}
	rates, err := scenarios.LoadInterestRates(p("scenarios/interest_scenarios.yaml"))
	check(err)
	val := time.Date(2025, time.December, 31, 0, 0, 0, 0, time.UTC)
	spec := assets.PoolSpec{
		Source: p("projection.yaml"), ValuationDate: val,
		Portfolios: []assets.PortfolioSpec{{
			Name: "p_us_preneed", Assumptions: p("assets/portfolio_assumptions.yaml"),
			Classes: []assets.ClassSpec{{
				Name: "us_preneed CLO tranches", Type: "clo",
				Holdings:    assets.FileRef{File: p("assets/clo_us_preneed.csv"), Layout: p("formats/assets/clo_holdings.yaml")},
				Assumptions: p("assets/structured_assumptions.yaml"),
			}},
		}},
	}
	c, err := assets.LoadPool(spec, assets.LoadOptions{InterestRates: &rates})
	check(err)
	w := csv.NewWriter(os.Stdout)
	check(w.Write([]string{"asset_id", "scenario", "month", "date", "coupon_rate", "opening_par", "opening_book_value", "interest_accrual", "interest", "scheduled_principal", "balloon", "prepayment", "default_cost", "closing_par", "book_value", "accrued_interest"}))
	for _, id := range []string{"c1_0000", "c1_0002"} {
		sub, sel, err := c.FilterHoldings(&assets.HoldingsFilter{Field: "asset_id", Keep: []string{id}})
		check(err)
		if len(sel.KeptIDs) != 1 || len(sub.Bonds) != 1 || sub.Bonds[0].ID != id {
			panic(fmt.Sprintf("expected exactly one holding %s", id))
		}
		r, err := assets.Project(sub, assets.Options{
			ValuationDate: val, Months: 78, Strategy: assets.NoTrades{}, Unscaled: true,
		})
		check(err)
		b := sub.Bonds[0]
		if !b.Floating || b.Par != b.BookValue || b.Structured == nil || r.CalledPrincipal != nil || r.ExtendedPrincipal != nil || r.Prepayment != nil {
			panic(fmt.Sprintf("%s is not an at-par floating tranche with only scheduled principal", id))
		}
		op, ob := r.OpeningPar, r.OpeningBookValue
		f := func(x float64) string { return strconv.FormatFloat(x, 'g', -1, 64) }
		for t := 0; t < r.Len(); t++ {
			end := time.Date(val.Year(), val.Month()+time.Month(t)+2, 0, 0, 0, 0, 0, time.UTC)
			rate := 0.0
			if op != 0 {
				if math.Abs(r.DefaultLosses[t]) > 0.01 {
					panic("rate inference requires no defaults")
				}
				rate = r.InterestIncome[t] * 12 / op
			}
			check(w.Write([]string{id, strconv.Itoa(sub.Scenario), strconv.Itoa(t + 1), end.Format("2006-01-02"), f(rate), f(op), f(ob), f(r.InterestIncome[t]), f(r.Coupons[t]), f(r.Principal[t]), "0", "0", f(r.DefaultLosses[t]), f(r.Par[t]), f(r.BookValue[t]), f(r.AccruedInterest[t])}))
			op, ob = r.Par[t], r.BookValue[t]
		}
	}
	w.Flush()
	check(w.Error())
}
