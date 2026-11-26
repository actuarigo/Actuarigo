package runner

import (
	"reflect"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/financials"
)

// statementViews are where a statement's amounts are shown: the CSVs
// (statementCols), the console statement (consoleRows, consoleBalanceRows)
// and the workbook (financials.IncomeStatementRows, BalanceSheetRows).
const (
	viewCSV      = "csv"
	viewConsole  = "console"
	viewWorkbook = "workbook"
)

// notShown are the statement fields a view leaves out by design, with the
// reason. Every other amount of financials.Year must reach every view.
var notShown = map[string]map[string]string{
	"PreTaxIncome":      {viewConsole: "the console prints it as its own total line, after the rows"},
	"NetPremiums":       {viewConsole: "the parts are rows", viewWorkbook: "a subtotal of its parts"},
	"NetBenefits":       {viewConsole: "the parts are rows", viewWorkbook: "a subtotal of its parts"},
	"GrossReserves":     {viewConsole: "the console shows the reserves carried", viewWorkbook: "the reserves carried, the credit and the offset added back"},
	"ReserveCredit":     {viewConsole: "the console shows the reserves carried"},
	"TerminalDividends": {viewConsole: "a memo, in the death benefits and surrenders"},
	"Liabilities":       {viewConsole: "the console shows the reserves carried", viewWorkbook: "a subtotal of its parts"},
	"PolicyLoans":       {viewConsole: "the console shows the reserves carried"},
	"LoanOffset":        {viewConsole: "the console shows the reserves carried"},
	"BondsBook":         {viewConsole: "the console shows total assets"},
	"AccruedInterest":   {viewConsole: "the console shows total assets"},
	"Cash":              {viewConsole: "the console shows total assets"},
	"Borrowings":        {viewConsole: "the console shows total assets"},
	"MarketValue":       {viewConsole: "the console shows total assets"},
	"TaxableIncome":     {viewConsole: "the console shows the tax and the net income"},
	"TaxReserves":       {viewConsole: "a memo: the console shows the reserves carried"},
	"NetIncome":         {viewWorkbook: "a total of its rows"},
	"OpeningSurplus":    {viewCSV: "the previous row's capital_and_surplus", viewConsole: "the previous year's capital and surplus"},
}

// TestStatementFieldsInEveryView checks that every amount of a statement
// period (financials.Year) is shown in the statement CSVs, the console
// statement and the workbook, unless notShown says why not: a new
// statement line missing from one of them fails.
func TestStatementFieldsInEveryView(t *testing.T) {
	// Every optional line on: both loan treatments, a portfolio with trades.
	var sts []*financials.Statement
	for _, treatment := range financials.LoanTreatments {
		sts = append(sts, &financials.Statement{Taxed: true, Reinsured: true, Recaptures: true, Inception: true, Chargebacks: true, Hedged: true, Loans: true,
			LoanTreatment: treatment, Riders: true, Par: true, Portfolio: &assets.Result{Trades: []assets.Trade{{}}}})
	}
	cols := newStatementCols(sts)
	shown := func(view string, y financials.Year) bool {
		switch view {
		case viewCSV:
			cells := append(cols.incomeRow(nil, y), cols.balanceRow(nil, true, y)...)
			return slices.ContainsFunc(cells, func(c string) bool { return c != ff6(0) && c != "" })
		case viewConsole:
			for _, s := range sts {
				for _, r := range slices.Concat(consoleRows(s), consoleTaxRows(s), consoleBalanceRows(s)) {
					if r.get(y) != 0 {
						return true
					}
				}
			}
		case viewWorkbook:
			for _, r := range append(financials.IncomeStatementRows(), financials.BalanceSheetRows()...) {
				if r.Value != nil && r.Value(y) != 0 {
					return true
				}
			}
		}
		return false
	}
	typ := reflect.TypeOf(financials.Year{})
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.Type.Kind() != reflect.Float64 {
			continue
		}
		var y financials.Year
		reflect.ValueOf(&y).Elem().Field(i).SetFloat(1)
		for _, view := range []string{viewCSV, viewConsole, viewWorkbook} {
			reason, exempt := notShown[f.Name][view]
			switch got := shown(view, y); {
			case !got && !exempt:
				t.Errorf("Year.%s is not shown in the %s view: add its row, or say why in notShown", f.Name, view)
			case got && exempt:
				t.Errorf("Year.%s is shown in the %s view, but notShown says %q: drop the entry", f.Name, view, reason)
			}
		}
	}
	for name := range notShown {
		if f, ok := typ.FieldByName(name); !ok || f.Type.Kind() != reflect.Float64 {
			t.Errorf("notShown names %s, which is not an amount of financials.Year", name)
		}
	}
}
