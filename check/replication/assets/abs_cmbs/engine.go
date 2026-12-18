//go:build audit

// engine writes line-level engine results without any replication arithmetic.
// Run from the repository root with go run check/replication/assets/abs_cmbs/engine.go.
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
)

const cmLayout = `name: CMBS replication fixture
record: structured_holdings
file: {type: delimited, delimiter: ",", header: true}
fields:
  asset_id: {column: asset_id}
  structure: {column: structure}
  coupon_type: {column: coupon_type}
  par: {column: par}
  book_value: {column: book_value}
  market_value: {column: market_value}
  coupon_rate: {column: coupon_rate}
  frequency: {column: frequency}
  window_start_date: {column: window_start_date}
  window_end_date: {column: window_end_date}
  legal_final_date: {column: legal_final_date}
  rating: {column: rating}
  default_rate: {column: annual_default_rate}
`

const fixtures = "check/replication/assets/abs_cmbs/"
const starter = "examples/starter/model/config/"

func checked(err error) {
	if err != nil {
		panic(err)
	}
}

func load(valuation time.Time, kind, file, layout string) *assets.Config {
	c, err := assets.LoadPool(assets.PoolSpec{
		ValuationDate: valuation,
		Portfolios: []assets.PortfolioSpec{{
			Name:        "Replication",
			Assumptions: starter + "assets/portfolio_assumptions.yaml",
			Classes: []assets.ClassSpec{{
				Type:        kind,
				Holdings:    assets.FileRef{File: file, Layout: layout},
				Assumptions: starter + "assets/structured_assumptions.yaml",
			}},
		}},
	}, assets.LoadOptions{})
	checked(err)
	return c
}

func writeHolding(out *csv.Writer, c *assets.Config, id string) {
	for i := range c.Bonds {
		if c.Bonds[i].ID != id {
			continue
		}
		single := *c
		single.Bonds = c.Bonds[i : i+1]
		b := &single.Bonds[0]
		r, err := assets.Project(&single, assets.Options{
			ValuationDate: c.ValuationDate, Months: b.MaturityMonth(),
			Strategy: assets.NoTrades{}, Unscaled: true, NoCashFloor: true,
		})
		checked(err)
		par, book, accrued := r.OpeningPar, r.OpeningBookValue, r.OpeningAccruedInterest
		for t := range r.Par {
			end := time.Date(c.ValuationDate.Year(), c.ValuationDate.Month()+time.Month(t+2), 0, 0, 0, 0, 0, time.UTC)
			row := []string{id, b.Structured.Structure, strconv.Itoa(t + 1), end.Format(time.DateOnly)}
			prepay := 0.0
			if r.Prepayment != nil {
				prepay = r.Prepayment[t]
			}
			// The engine has no separate cash field for a structured bullet.
			// If scheduled principal is shown, it is total less calls and prepayments.
			for _, v := range []float64{
				par, book, accrued, b.DefaultRate, math.Pow(1+b.BookYield(), 1.0/12) - 1,
				r.InterestIncome[t], r.Coupons[t], r.Principal[t] - prepay, 0, prepay,
				r.Principal[t], r.DefaultLosses[t], r.Amortization[t],
				r.Par[t], r.BookValue[t], r.AccruedInterest[t],
			} {
				row = append(row, strconv.FormatFloat(v, 'g', -1, 64))
			}
			checked(out.Write(row))
			par, book, accrued = r.Par[t], r.BookValue[t], r.AccruedInterest[t]
		}
		return
	}
	panic(fmt.Sprintf("holding not found: %s", id))
}

func main() {
	// Same valuation date as examples/starter/model/config/projection.yaml.
	valuation := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	dir, err := os.MkdirTemp("", "actuarigo-abs-cmbs-")
	checked(err)
	defer os.RemoveAll(dir)
	cm := filepath.Join(dir, "cmbs.yaml")
	checked(os.WriteFile(cm, []byte(cmLayout), 0600))
	out := csv.NewWriter(os.Stdout)
	checked(out.Write([]string{
		"asset_id", "structure", "month", "month_end", "par_beg", "book_beg", "accrued_beg",
		"annual_default_rate", "monthly_book_yield", "interest_accrued", "interest_paid",
		"scheduled_principal", "balloon", "prepayment", "total_principal", "default_cost",
		"amortization", "par_end", "book_end", "accrued_end",
	}))
	a := load(valuation, "abs", starter+"assets/abs_us_fda.csv", starter+"formats/assets/abs_holdings.yaml")
	writeHolding(out, a, "a3_0000")
	writeHolding(out, a, "a3_0001")
	writeHolding(out, load(valuation, "cmbs", fixtures+"cmbs_window.csv", cm), "rep_cmbs_window")
	writeHolding(out, load(valuation, "cmbs", fixtures+"cmbs_balloon.csv", cm), "rep_cmbs_balloon")
	out.Flush()
	checked(out.Error())
}
