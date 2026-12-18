//go:build ignore

// Export the native portfolio result of each starter mortgage in isolation.
package main

import (
	"encoding/csv"
	"fmt"
	"log"
	"os"
	"strconv"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/projection"
)

func main() {
	const model = "examples/starter/model/config/projections/all_blocks.projection.yaml" // the dates are the projection's own (#517)
	s, err := projection.LoadSettings(model)
	if err != nil {
		log.Fatal(err)
	}
	var portfolios []assets.PortfolioSpec
	for _, p := range s.Portfolios {
		if p.Name != "p_us_wl" {
			continue
		}
		for _, c := range p.Classes {
			if c.Type == "cml" {
				portfolios = append(portfolios, assets.PortfolioSpec{
					Name: p.Name, Assumptions: p.Assumptions,
					Classes: []assets.ClassSpec{{
						Name: c.Name, Type: c.Type, Assumptions: c.Assumptions,
						Holdings: assets.FileRef{File: c.File, Layout: c.Layout},
					}},
				})
			}
		}
	}
	full, err := assets.LoadPool(assets.PoolSpec{
		Source: model, ValuationDate: s.ValuationDate, Portfolios: portfolios,
	}, assets.LoadOptions{InterestRates: s.InterestRates})
	if err != nil {
		log.Fatal(err)
	}
	w := csv.NewWriter(os.Stdout)
	write := func(row []string) {
		if err := w.Write(row); err != nil {
			log.Fatal(err)
		}
	}
	write([]string{"asset_id", "rating", "projection_month", "month_end", "opening_par", "opening_book_value",
		"scheduled_interest", "principal", "prepayment", "default_cost", "book_amortization", "closing_par", "closing_book_value"})
	for _, id := range []string{"m2_0000", "m2_0005"} {
		var single []assets.Bond
		for _, b := range full.Bonds {
			if b.ID == id {
				single = append(single, b)
			}
		}
		if len(single) != 1 {
			log.Fatalf("expected one holding for %s, got %d", id, len(single))
		}
		cfg := *full
		cfg.Bonds = single
		r, err := assets.Project(&cfg, assets.Options{
			ValuationDate: s.ValuationDate, Months: s.HorizonYears * 12, Strategy: assets.NoTrades{}, Unscaled: true,
		})
		if err != nil {
			log.Fatal(err)
		}
		par, book := r.OpeningPar, r.OpeningBookValue
		for n := range r.Par {
			end := s.ValuationDate.AddDate(0, 0, 1).AddDate(0, n+1, -1)
			prepayment := 0.0
			if r.Prepayment != nil {
				prepayment = r.Prepayment[n]
			}
			row := []string{id, single[0].Rating, strconv.Itoa(n + 1), end.Format("2006-01-02")}
			for _, v := range []float64{par, book, r.Coupons[n], r.Principal[n], prepayment,
				r.DefaultLosses[n], r.Amortization[n], r.Par[n], r.BookValue[n]} {
				row = append(row, strconv.FormatFloat(v, 'g', -1, 64))
			}
			write(row)
			par, book = r.Par[n], r.BookValue[n]
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		log.Fatal(fmt.Errorf("write engine trace: %w", err))
	}
}
