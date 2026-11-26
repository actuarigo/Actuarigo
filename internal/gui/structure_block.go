package gui

// ST3a: Structure › Mapping › a block. The block as a balance sheet, read
// only: its products with their sizes from the product page's own in-force
// summary (summaryFor) and its portfolios with their holdings' market value
// from the holdings table's read (readHoldings). GET /api/structure/block
// sends the whole view, every number formatted; the page draws what it
// is sent. Nothing here computes a reserve or a cash flow, and nothing is
// edited: every view links back to Mapping.

import (
	"errors"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/projection"
)

// Measures a row's size is (the unit of its amount); measureCount is a
// row with a policy count and no amount.
const (
	measureAccountValue = "account_value"
	measureFace         = "face"
	measureMarketValue  = "market_value"
	measurePar          = "par"
	measureCount        = "count"
)

var measureWords = map[string]string{measureAccountValue: "Account value", measureFace: "Face amount", measureMarketValue: "Market value", measurePar: "Par"}

// blockItem is one row of a column: a product or a portfolio.
type blockItem struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"` // mapProduct, mapNewSales, mapPortfolio
	Href    string   `json:"href"`
	Measure string   `json:"measure"`
	Amount  *float64 `json:"amount,omitempty"`
	Text    string   `json:"text"`  // the amount as drawn, "" for none
	Small   string   `json:"small"` // the policy or holdings count
	// Error is a file that could not be read, in the engine's words.
	Error string `json:"error,omitempty"`
}

// blockColumn is Liabilities or Assets. Heading is the measure's word when
// every row is the same measure, else "Size"; Total only in the first case.
type blockColumn struct {
	Title   string      `json:"title"`
	Heading string      `json:"heading"`
	Rows    []blockItem `json:"rows"`
	Total   string      `json:"total,omitempty"`
}

type blockViewResp struct {
	Name string `json:"name"` // as the page titles it ("General" for a General block)
	// Header is the line under the title: entity, currency, standalone or
	// pooled, valuation date, where the sizes come from.
	Header      string      `json:"header"`
	Source      string      `json:"source,omitempty"` // a deal block's "From deal9.yaml"
	Liabilities blockColumn `json:"liabilities"`
	Assets      blockColumn `json:"assets"`
	ChangeHref  string      `json:"change_href"`
}

// blockAmount is n to two decimals with thousands separators (mono
// numerals on the page, no currency symbol).
func blockAmount(n float64) string {
	s := strconv.FormatFloat(math.Abs(n), 'f', 2, 64)
	whole, frac, _ := strings.Cut(s, ".")
	var parts []string
	for len(whole) > 3 {
		parts = append([]string{whole[len(whole)-3:]}, parts...)
		whole = whole[:len(whole)-3]
	}
	parts = append([]string{whole}, parts...)
	out := strings.Join(parts, ",") + "." + frac
	if n < 0 && s != "0.00" {
		out = "-" + out
	}
	return out
}

func blockCount(n float64, one, many string) string {
	w := many
	if n == 1 {
		w = one
	}
	return blockWhole(n) + " " + w
}

func blockWhole(n float64) string {
	t := blockAmount(math.Round(n))
	return strings.TrimSuffix(t, ".00")
}

// finishColumn sets a column's heading and total from its rows: a total
// only when every row is the same measure and has an amount.
func finishColumn(c *blockColumn) {
	c.Heading = "Size"
	if len(c.Rows) == 0 {
		return
	}
	measure, sum := c.Rows[0].Measure, 0.0
	for _, r := range c.Rows {
		if r.Measure != measure || r.Amount == nil {
			return
		}
		sum += *r.Amount
	}
	if w, ok := measureWords[measure]; ok {
		c.Heading, c.Total = w, blockAmount(sum)
	}
}

// productItem is a product's row: the size its in-force summary reports.
func (s *Server) productItem(l projection.Line) blockItem {
	it := blockItem{Name: l.Name, Kind: mapProduct, Href: "#/product/" + pathEsc(l.Name), Measure: measureCount}
	if l.NewSalesOf != "" {
		// A new-sales line has no in-force file, by design: no size, and
		// no file note.
		it.Kind, it.Href = mapNewSales, "#/newsales/edit/"+pathEsc(l.Name)
		it.Small = "New sales of " + l.NewSalesOf
		return it
	}
	sum, err := s.summaryFor("", "", l.Name)
	switch {
	case err != nil:
		it.Error = uiErr(err)
		return it
	case sum.NoFile:
		it.Small = "No in-force file yet"
		return it
	case sum.Error != "":
		it.Error = sum.Error
		return it
	}
	policies, ok := sum.Totals["policies"]
	if !ok {
		policies = float64(sum.Records)
	}
	it.Small = blockCount(policies, "policy", "policies")
	// Account value for account value products, face amount for the rest
	// that have one; a product with neither (a payout annuity: the summary
	// has no income total) is its policy count only.
	m := ""
	switch {
	case projection.ProductTakesAccountValue(l.Product):
		m = measureAccountValue
	case projection.ProductTakes(l.Product, "face"):
		m = measureFace
	}
	if v, has := sum.Totals[m]; has {
		it.Measure, it.Amount, it.Text = m, &v, blockAmount(v)
	}
	return it
}

// holdingsSize is a portfolio's size in a block: the holdings' market
// value, their par when none states a market value.
func holdingsSize(marketValue, par float64) (string, float64) {
	if marketValue == 0 {
		return measurePar, par
	}
	return measureMarketValue, marketValue
}

// portfolioItem is a portfolio's row for block: the market value of its
// holdings in the block's segment, par when no holding states one.
func (s *Server) portfolioItem(st *projection.Structure, portfolio, block string) blockItem {
	it := blockItem{Name: portfolio, Kind: mapPortfolio, Href: "#/portfolio/" + pathEsc(portfolio), Measure: measureCount}
	read, err := s.readHoldings(portfolio)
	switch {
	case err != nil:
		it.Error = uiErr(err)
		return it
	case read.Problem != "":
		it.Error = read.Problem
		return it
	}
	var mv, par float64
	var n int
	for _, h := range read.Rows {
		if !slices.Contains(holdingBlocks(st, portfolio, h.Segment), block) {
			continue
		}
		n++
		mv += h.MarketValue
		par += h.Par
	}
	it.Small = blockCount(float64(n), "holding", "holdings")
	var size float64
	it.Measure, size = holdingsSize(mv, par)
	it.Amount, it.Text = &size, blockAmount(size)
	return it
}

func (s *Server) structureBlock(r *http.Request) (any, error) {
	name := r.URL.Query().Get("name")
	set, inspected, loadErr := s.inspectStructure()
	if inspected == nil || inspected.Structure == nil {
		if loadErr == nil {
			loadErr = errors.New("the model does not load")
		}
		return nil, loadErr
	}
	st := inspected.Structure
	var b *projection.Block
	for i := range st.Blocks {
		// The built block in no entity is not a block of the model's.
		if st.Blocks[i].Name == name && !st.Blocks[i].InNoEntity() {
			b = &st.Blocks[i]
		}
	}
	if b == nil {
		return nil, notFound(errors.New("the model has no block " + name))
	}
	view, _, err := s.structureViewOf(set, inspected, loadErr)
	if err != nil {
		return nil, err
	}
	out := blockViewResp{Name: name, ChangeHref: "#/structure/mapping?block=" + pathEsc(name)}
	if isGeneralBlock(b, len(st.Entities)) {
		out.Name = "General"
	}
	parts := []string{b.Entity}
	for _, e := range view.EntitiesView.Entities {
		if e.Name == b.Entity {
			parts = []string{e.Label}
			if e.Currency != "" {
				parts = append(parts, e.Currency)
			}
		}
	}
	if b.Fungibility == projection.FungibilityStandalone {
		parts = append(parts, "standalone")
	} else {
		parts = append(parts, "pooled")
	}
	if set != nil && !set.ValuationDate.IsZero() {
		parts = append(parts, "valuation date "+set.ValuationDate.Format("2 Jan 2006"))
	}
	parts = append(parts, "from the in-force and holdings files")
	out.Header = strings.Join(parts, " · ")
	if b.Derived {
		if _, file := dealSource(b.LinesFrom); file != "" {
			out.Source = "From " + file
		} else {
			out.Source = "From a deal"
		}
	}
	out.Liabilities = blockColumn{Title: "Liabilities", Rows: []blockItem{}}
	out.Assets = blockColumn{Title: "Assets", Rows: []blockItem{}}
	if set != nil {
		for _, l := range set.Lines {
			if slices.Contains(b.Lines, l.Name) {
				out.Liabilities.Rows = append(out.Liabilities.Rows, s.productItem(l))
			}
		}
	}
	for _, g := range st.Segments {
		if g.Name != b.Segment || b.Segment == "" {
			continue
		}
		for _, p := range g.Portfolios {
			if !slices.ContainsFunc(out.Assets.Rows, func(x blockItem) bool { return x.Name == p }) {
				out.Assets.Rows = append(out.Assets.Rows, s.portfolioItem(st, p, b.Name))
			}
		}
	}
	finishColumn(&out.Liabilities)
	finishColumn(&out.Assets)
	return out, nil
}
