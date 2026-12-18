package runner

import (
	"context"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/xlsx"
)

// evalFormula evaluates a workbook formula of the two forms the workbook
// writes: SUM over a range of one column and single cells, added or taken
// off ("SUM(B8:B10)+B12-B14"), or a difference of two cells ("B15-B30").
func evalFormula(t *testing.T, s *xlsx.SheetContents, f string) float64 {
	t.Helper()
	cellRe := regexp.MustCompile(`^([A-Z]+)(\d+)$`)
	value := func(ref string) float64 {
		c, ok := s.Cell(ref)
		if !ok || !c.IsNum {
			t.Fatalf("%s: formula %s refers to %s, which holds no number", s.Name, f, ref)
		}
		return c.Number
	}
	total := 0.0
	for _, m := range regexp.MustCompile(`([+-]?)(SUM\(([A-Z]+\d+):([A-Z]+\d+)\)|[A-Z]+\d+)`).FindAllStringSubmatch(f, -1) {
		sign := 1.0
		if m[1] == "-" {
			sign = -1
		}
		if m[3] == "" {
			total += sign * value(m[2])
			continue
		}
		a, b := cellRe.FindStringSubmatch(m[3]), cellRe.FindStringSubmatch(m[4])
		if a[1] != b[1] {
			t.Fatalf("%s: formula %s sums across columns", s.Name, f)
		}
		from, _ := strconv.Atoi(a[2])
		to, _ := strconv.Atoi(b[2])
		for r := from; r <= to; r++ {
			total += sign * value(a[1]+strconv.Itoa(r))
		}
	}
	if !regexp.MustCompile(`^(SUM\([A-Z]+\d+:[A-Z]+\d+\)|[A-Z]+\d+)([+-](SUM\([A-Z]+\d+:[A-Z]+\d+\)|[A-Z]+\d+))*$`).MatchString(f) {
		t.Fatalf("%s: formula %s is not of the two forms", s.Name, f)
	}
	return total
}

func relNear(a, b float64) bool {
	return math.Abs(a-b) <= 1e-6*math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
}

// rowOf is the sheet row (1-based) of the label in column A, or 0.
func rowOf(s *xlsx.SheetContents, label string) int {
	for _, c := range s.Cells {
		if strings.HasPrefix(c.Ref, "A") && c.Text == label {
			if _, err := strconv.Atoi(c.Ref[1:]); err == nil {
				n, _ := strconv.Atoi(c.Ref[1:])
				return n
			}
		}
	}
	return 0
}

// amountsOf are the amounts of the row labeled label from column B on,
// one per column of cols (NaN where blank).
func amountsOf(t *testing.T, s *xlsx.SheetContents, label string, cols int) []float64 {
	t.Helper()
	r := rowOf(s, label)
	if r == 0 {
		t.Fatalf("%s: no row %q", s.Name, label)
	}
	out := make([]float64, cols)
	for i := range out {
		c, ok := s.Cell(xlsx.Ref(r-1, i+1))
		out[i] = math.NaN()
		if ok && c.IsNum {
			out[i] = c.Number
		}
	}
	return out
}

func labelOf(rows []financials.Row, key string) string {
	for _, r := range rows {
		if r.Key == key {
			return r.Label
		}
	}
	panic(key)
}

// checkWorkbook checks the workbook in dir against its folder's CSVs and
// itself: every formula evaluates to its cached amount; pre-tax income is
// the CSVs' each year; total assets equal total liabilities, capital and
// surplus in every column, total liabilities are the CSVs' (and the
// borrowings), capital and surplus rolls forward by pre-tax income to the
// CSVs' surplus, and the portfolio's asset lines add up to the assets.
func checkWorkbook(t *testing.T, dir string) *xlsx.Contents {
	t.Helper()
	wb, err := xlsx.ReadFile(filepath.Join(dir, statementWorkbook))
	if err != nil {
		t.Fatal(err)
	}
	if len(wb.Sheets) != 3 || wb.Sheets[0].Name != "Income statement" || wb.Sheets[1].Name != "Balance sheet" || wb.Sheets[2].Name != "Notes" {
		t.Fatalf("%s: sheets %+v", dir, wb.Sheets)
	}
	for i := range wb.Sheets[:2] {
		s := &wb.Sheets[i]
		for _, c := range s.Cells {
			if c.Formula == "" {
				continue
			}
			if got := evalFormula(t, s, c.Formula); !relNear(got, c.Number) {
				t.Errorf("%s %s!%s: %s evaluates to %v, cached %v", dir, s.Name, c.Ref, c.Formula, got, c.Number)
			}
		}
	}
	is := statementRows(t, filepath.Join(dir, "income_statement_annual.csv"), "ALL")
	bs := statementRows(t, filepath.Join(dir, "balance_sheet_annual.csv"), "ALL")
	inc, bal := &wb.Sheets[0], &wb.Sheets[1]
	isRows, bsRows := financials.IncomeStatementRows(), financials.BalanceSheetRows()
	pretax := amountsOf(t, inc, labelOf(isRows, "pretax"), len(is))
	for i, r := range is {
		if want := num(t, r["pretax_income"]); !relNear(pretax[i], want) {
			t.Errorf("%s %s: pre-tax income %v from the rows, %v in the CSV", dir, r["year"], pretax[i], want)
		}
	}
	ta := amountsOf(t, bal, labelOf(bsRows, "total_assets"), len(bs))
	tlcs := amountsOf(t, bal, labelOf(bsRows, "total_lcs"), len(bs))
	tl := amountsOf(t, bal, labelOf(bsRows, "total_liab"), len(bs))
	end := amountsOf(t, bal, labelOf(bsRows, "cs_end"), len(bs))
	for i, r := range bs {
		borrowed := 0.0
		if b, ok := r["borrowings"]; ok && b != "" {
			borrowed = num(t, b)
			if got, want := num(t, r["bonds_book"])+num(t, r["accrued_interest"])+num(t, r["cash"])-borrowed, num(t, r["assets"]); !relNear(got, want) {
				t.Errorf("%s %s: bonds, accrued interest and cash less borrowings %v, assets %v", dir, r["as_of"], got, want)
			}
		}
		if !relNear(ta[i], tlcs[i]) {
			t.Errorf("%s %s: total assets %v, total liabilities, capital and surplus %v", dir, r["as_of"], ta[i], tlcs[i])
		}
		if want := num(t, r["total_liabilities"]) + borrowed; !relNear(tl[i], want) {
			t.Errorf("%s %s: total liabilities %v, want %v", dir, r["as_of"], tl[i], want)
		}
		if want := num(t, r["assets"]) + borrowed; !relNear(ta[i], want) {
			t.Errorf("%s %s: total assets %v, want %v", dir, r["as_of"], ta[i], want)
		}
		switch {
		case i == 0 && !math.IsNaN(end[i]):
			t.Errorf("%s: capital and surplus, end of year, in the opening column", dir)
		case i > 0 && !relNear(end[i], num(t, r["capital_and_surplus"])):
			t.Errorf("%s %s: capital and surplus rolls forward to %v, is %v", dir, r["as_of"], end[i], r["capital_and_surplus"])
		}
	}
	return wb
}

// checkAllWorkbooks checks the workbook of every folder under out that has
// income_statement_annual.csv, and that no other folder has one; it
// returns how many it checked.
func checkAllWorkbooks(t *testing.T, out string) int {
	t.Helper()
	n := 0
	filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		_, errCSV := os.Stat(filepath.Join(p, "income_statement_annual.csv"))
		_, errXLSX := os.Stat(filepath.Join(p, statementWorkbook))
		switch {
		case errCSV == nil && errXLSX != nil:
			t.Errorf("%s: statements without the workbook", p)
		case errCSV != nil && errXLSX == nil:
			t.Errorf("%s: the workbook without the statements", p)
		case errCSV == nil:
			checkWorkbook(t, p)
			n++
		}
		return nil
	})
	return n
}

// goldenOptions runs the golden subset's run (projection, financials) into
// out.
func goldenOptions(projection, fin, out string) Options {
	in := "../../testdata/golden/inputs/"
	return Options{Projection: in + projection, Nonforfeiture: in + "nonforfeiture/preneed_us_snfl.yaml",
		Financials: in + fin, Out: out, Workers: 1, Batch: 100}
}

func runOK(t *testing.T, o Options) {
	t.Helper()
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
}

func cellOf(t *testing.T, wb *xlsx.Contents, sheet, ref string) xlsx.CellContents {
	t.Helper()
	c, ok := wb.Sheet(sheet).Cell(ref)
	if !ok {
		t.Fatalf("no cell %s!%s", sheet, ref)
	}
	return c
}

// On the golden main run's company folder the workbook shows the mockup's
// figures: gross premiums in 2026, total assets at the valuation date and
// capital and surplus at the end of 2026; modco drops (nil), the partial
// years are footnoted, and every statement folder has its workbook.
func TestStatementWorkbookMain(t *testing.T) {
	out := t.TempDir()
	o := goldenOptions("projection.yaml", "financials.yaml", out)
	o.Version = "9.9.9"
	runOK(t, o)
	wb := checkWorkbook(t, out)
	inc, bal := wb.Sheet("Income statement"), wb.Sheet("Balance sheet")
	isRows, bsRows := financials.IncomeStatementRows(), financials.BalanceSheetRows()
	check := func(s *xlsx.SheetContents, label string, col int, want float64, style xlsx.StyleID) {
		t.Helper()
		r := rowOf(s, label)
		c, ok := s.Cell(xlsx.Ref(r-1, col))
		if !ok || !c.IsNum || math.Abs(c.Number-want) > 5e-7 || c.Style != style {
			t.Errorf("%s %q column %d: %+v, want %v (%s)", s.Name, label, col, c, want, style.Name())
		}
	}
	check(inc, labelOf(isRows, "gross_premiums"), 1, 47046774.21870245, xlsx.Amount) // the records issued on the valuation date in force, their first premiums paid (SPEC_42)
	// AF1g independent marginal calculation on the two changed GLWB cells:
	// raw 2012 IAM/G2 survival, contractual 5% roll-ups, 15-year 4.5% PV,
	// half coinsurance. Net opening liability/assets rise 79,406.36869124473.
	// At 5% NIER and midpoint payments, sum 2026 net benefit + investment
	// income - reserve movement raises surplus 354.025363361794.
	// Added to the prior fixture checkpoints; no workbook/statement output
	// supplies either expectation (derivation in AF1g report).
	check(bal, labelOf(bsRows, "total_assets"), 1, 340587542.4475876, xlsx.TotalAmount) // the GLWB lines' two pools (SPEC_40a); the preneed line's ceded reserve on its loans (SPEC_40c); the valuation-date records in force (SPEC_42); the preneed line's new loans gone (SPEC_V14); the term and fda lines' ceded reserve on their flows (SPEC_G2b)
	// The four ULSG records with opening loans recover another 13.666397939992343
	// over the 11 months of 2026 (raw ULSG replay on the golden inputs, accruing
	// each exit to mid-month and capping recovery at its benefit). Reserves
	// and the ending loan offset are unchanged. Apply the 5% NIER for the
	// remaining half-month to the extra recoveries.
	loanSurplus := 13.666397939992343 * math.Pow(1.05, 0.5/12)
	check(bal, labelOf(bsRows, "total_cs"), 2, -8096715.817790413+loanSurplus, xlsx.SubtotalAmount) // UL, IUL and ISWL steps at the monthiversary (USL02_1 Phase 2); with the WP claims ceded (SPEC_30e); reserves at each line's rate (SPEC_31b); the FDA and ISWL MVAs on the crediting rate, no FIA MVA (SPEC_40b); the preneed line's ceded reserve on its loans (SPEC_40c); the FIA line's exits at least its minimum cash value (SPEC_41); the valuation-date records in force (SPEC_42); the preneed line's new loans gone (SPEC_V14); the term, term_nb and fda lines' ceded reserve on their flows (SPEC_G2b)
	if c := cellOf(t, wb, "Balance sheet", xlsx.Ref(rowOf(bal, labelOf(bsRows, "total_assets"))-1, 1)); c.Formula == "" {
		t.Error("total assets hold no formula")
	}
	if rowOf(inc, labelOf(isRows, "modco")) != 0 {
		t.Error("the modco adjustment, nil in every year, is shown")
	}
	for _, label := range []string{labelOf(isRows, "ceded_premiums"), labelOf(isRows, "net_premiums"), labelOf(isRows, "chargebacks"),
		labelOf(isRows, "recoveries"), labelOf(isRows, "loan_cf"), labelOf(bsRows, "res_credit"), labelOf(bsRows, "loan_offset")} {
		if rowOf(inc, label) == 0 && rowOf(bal, label) == 0 {
			t.Errorf("no row %q", label)
		}
	}
	// The partial years: 11 months in 2026, one in 2041.
	for _, want := range []struct{ ref, text string }{
		{"B6", "2026 (1)"}, {"Q6", "2041 (2)"}, {"C6", "2027"},
	} {
		if c := cellOf(t, wb, "Income statement", want.ref); c.Text != want.text {
			t.Errorf("Income statement!%s = %q, want %q", want.ref, c.Text, want.text)
		}
	}
	text := wb.Dump()
	for _, want := range []string{
		`"(1) Eleven months, February 1 to December 31, 2026."`,
		`"(2) One month, January 1 to January 31, 2041."`,
		`"Projection output, not a valuation. Generated by Actuarigo 9.9.9."`,
		`"Valuation date January 31, 2026 · Scenario 1 · (in thousands)"`,
		`Balance sheet!B5 = "January 31"`, `Balance sheet!C5 = "December 31"`,
		"amount format = " + xlsx.FormatThousands,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the workbook has no %s", want)
		}
	}
	if c := cellOf(t, wb, "Income statement", "A1"); c.Style != xlsx.Title {
		t.Errorf("no company name: A1 is %+v, want the title", c)
	}
	// The line folders: each has its workbook, headed by its line.
	if n := checkAllWorkbooks(t, out); n != 12 {
		t.Errorf("%d workbooks, want 12 (the company and 11 lines)", n)
	}
	line, err := xlsx.ReadFile(filepath.Join(out, "preneed", statementWorkbook))
	if err != nil {
		t.Fatal(err)
	}
	if c := cellOf(t, line, "Income statement", "A3"); c.Text != "Valuation date January 31, 2026 · Scenario 1 · Line: preneed · (in thousands)" {
		t.Errorf("line header %q", c.Text)
	}
	// The same run again writes the same bytes.
	out2 := t.TempDir()
	o.Out = out2
	runOK(t, o)
	for _, f := range []string{statementWorkbook, filepath.Join("fda", statementWorkbook)} {
		a, _ := os.ReadFile(filepath.Join(out, f))
		b, _ := os.ReadFile(filepath.Join(out2, f))
		if string(a) != string(b) {
			t.Errorf("%s differs between two runs", f)
		}
	}
}

// company_name, when set, heads the statements; statement_units: millions
// changes the number format and the header's words, not the amounts.
func TestStatementWorkbookCompanyAndUnits(t *testing.T) {
	dir := t.TempDir()
	fin := filepath.Join(dir, "financials.yaml")
	if err := os.WriteFile(fin, []byte("nier: 0.05\ninitial_surplus: 0\ncompany_name: Company A\nstatement_units: millions\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	in, _ := filepath.Abs("../../testdata/golden/inputs")
	out := filepath.Join(dir, "out")
	o := goldenOptions("projection.yaml", "financials.yaml", out)
	o.Financials, o.Lines = fin, "preneed,fda"
	o.Projection = withFixtureScenarios(t, filepath.Join(in, "projection.yaml"))
	runOK(t, o)
	wb := checkWorkbook(t, out)
	if c := cellOf(t, wb, "Income statement", "A1"); c.Text != "COMPANY A" || c.Style != xlsx.Company {
		t.Errorf("A1 = %+v, want the company name", c)
	}
	if c := cellOf(t, wb, "Income statement", "A4"); c.Text != "Valuation date January 31, 2026 · Scenario 1 · (in millions)" {
		t.Errorf("A4 = %q", c.Text)
	}
	if wb.AmountFormat != xlsx.FormatMillions {
		t.Errorf("amount format %s", wb.AmountFormat)
	}
	// The same amounts as in thousands.
	o.Financials, o.Out = filepath.Join(in, "financials.yaml"), filepath.Join(dir, "thousands")
	runOK(t, o)
	th, err := xlsx.ReadFile(filepath.Join(o.Out, statementWorkbook))
	if err != nil {
		t.Fatal(err)
	}
	label := labelOf(financials.IncomeStatementRows(), "pretax")
	a, b := amountsOf(t, wb.Sheet("Income statement"), label, 15), amountsOf(t, th.Sheet("Income statement"), label, 15)
	for i := range a {
		if a[i] != b[i] {
			t.Errorf("column %d: %v in millions, %v in thousands", i, a[i], b[i])
		}
	}
	// A bad unit is an error naming the three.
	if err := os.WriteFile(fin, []byte("nier: 0.05\ninitial_surplus: 0\nstatement_units: billions\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := financials.LoadConfig(fin); err == nil || !strings.Contains(err.Error(), "thousands, units or millions") {
		t.Errorf("statement_units: billions: %v", err)
	}
}

// The alm run: the asset portfolio's lines (bonds, accrued interest, cash,
// borrowings, realized gains, the market value memo), in each scenario's
// folder, headed by its scenario.
func TestStatementWorkbookPortfolio(t *testing.T) {
	out := t.TempDir()
	o := goldenOptions("projection_alm.yaml", "financials_alm.yaml", out)
	o.Strategy = "assets_external" // the golden alm run's (internal/drift)
	runOK(t, o)
	if n := checkAllWorkbooks(t, out); n == 0 {
		t.Fatal("no workbooks")
	}
	sc, err := filepath.Glob(filepath.Join(out, "scenario_*", statementWorkbook))
	if err != nil || len(sc) == 0 {
		t.Fatalf("no scenario workbooks: %v", err)
	}
	wb, err := xlsx.ReadFile(sc[0])
	if err != nil {
		t.Fatal(err)
	}
	num := strings.TrimPrefix(filepath.Base(filepath.Dir(sc[0])), "scenario_")
	if c := cellOf(t, wb, "Income statement", "A3"); !strings.Contains(c.Text, "Scenario "+num+" ·") {
		t.Errorf("scenario header %q", c.Text)
	}
	bsRows, isRows := financials.BalanceSheetRows(), financials.IncomeStatementRows()
	for _, k := range []string{"bonds", "accrued", "memo_mv"} {
		if rowOf(wb.Sheet("Balance sheet"), labelOf(bsRows, k)) == 0 {
			t.Errorf("no %s", k)
		}
	}
	if rowOf(wb.Sheet("Balance sheet"), labelOf(bsRows, "invested")) != 0 {
		t.Error("cash and invested assets shown with a portfolio")
	}
	if rowOf(wb.Sheet("Income statement"), labelOf(isRows, "realized_gains")) == 0 {
		t.Error("no realized gains with a trading strategy")
	}
	if !strings.Contains(wb.Dump(), "Net investment income is from the projected asset portfolio.") {
		t.Error("no portfolio basis footnote")
	}
}

// Participating business, in the par statements' lines and the with-profits
// lines with a sensitivity: policyholder dividends below the gain before
// dividends, and the sensitivity's folder headed by its name.
func TestStatementWorkbookPar(t *testing.T) {
	out := t.TempDir()
	runOK(t, Options{Projection: withReserveKeys(t, withFixtureScenarios(t, writeParStatementsProjection(t)), "reserve_method: cash_value"),
		Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml", Financials: "../../testdata/financials.yaml", Out: out})
	if n := checkAllWorkbooks(t, out); n != 6 {
		t.Errorf("%d workbooks, want 6", n)
	}
	wb, err := xlsx.ReadFile(filepath.Join(out, "par_acc", statementWorkbook))
	if err != nil {
		t.Fatal(err)
	}
	isRows := financials.IncomeStatementRows()
	inc := wb.Sheet("Income statement")
	total, gain, div, pretax := rowOf(inc, labelOf(isRows, "total_ben")), rowOf(inc, labelOf(isRows, "gain_pre_div")), rowOf(inc, labelOf(isRows, "dividends")), rowOf(inc, labelOf(isRows, "pretax"))
	if !(total > 0 && total < gain && gain < div && div < pretax) {
		t.Errorf("rows: total benefits %d, gain before dividends %d, dividends %d, pre-tax %d", total, gain, div, pretax)
	}
	if rowOf(wb.Sheet("Balance sheet"), labelOf(financials.BalanceSheetRows(), "div_acc")) == 0 {
		t.Error("no dividend accumulations")
	}

	out = t.TempDir()
	sens, _ := filepath.Abs("../../testdata/sensitivities_bonus.yaml")
	runOK(t, Options{Projection: withPVReserves(t, withFixtureScenarios(t, writeBonusProjection(t, ""))), Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Sensitivities: sens, Out: out})
	checkAllWorkbooks(t, out)
	dirs, _ := filepath.Glob(filepath.Join(out, "sensitivities", "*"))
	if len(dirs) == 0 {
		t.Fatal("no sensitivity folders")
	}
	name := filepath.Base(dirs[0])
	for _, f := range []string{statementWorkbook, filepath.Join("wl_bonus", statementWorkbook)} {
		wb, err := xlsx.ReadFile(filepath.Join(dirs[0], f))
		if err != nil {
			t.Fatal(err)
		}
		if c := cellOf(t, wb, "Income statement", "A3"); !strings.Contains(c.Text, "Sensitivity: "+name) {
			t.Errorf("%s: header %q, want the sensitivity", f, c.Text)
		}
	}
}

// Policy loans carried as an asset: the loan asset, its interest and the
// paid-up closures; and a treaty with a recapture and an effective date:
// the recapture payment, the initial premium and the ceding commission.
func TestStatementWorkbookLoansAndSettlements(t *testing.T) {
	out := runLoans(t, writeLoanProjection(t, "", ""), "../../testdata/financials_loans_asset.yaml")
	checkAllWorkbooks(t, out)
	wb, err := xlsx.ReadFile(filepath.Join(out, statementWorkbook))
	if err != nil {
		t.Fatal(err)
	}
	bsRows, isRows := financials.BalanceSheetRows(), financials.IncomeStatementRows()
	if rowOf(wb.Sheet("Balance sheet"), labelOf(bsRows, "policy_loans")) == 0 || rowOf(wb.Sheet("Income statement"), labelOf(isRows, "loan_interest")) == 0 {
		t.Error("no policy loan asset or interest")
	}
	if rowOf(wb.Sheet("Balance sheet"), labelOf(bsRows, "loan_offset")) != 0 {
		t.Error("a loan offset under the asset treatment")
	}
	// On a reserve that values the loan flows (pv_cash_flows), whose
	// reserves carried add the balance back.
	out = t.TempDir()
	o := goldenOptions("projection.yaml", "financials.yaml", out)
	o.Lines = "preneed"
	o.Financials, _ = filepath.Abs("../../testdata/financials_loans_asset.yaml")
	runOK(t, o)
	checkAllWorkbooks(t, out)

	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	re, proj := filepath.Join(dir, "re.yaml"), filepath.Join(dir, "projection.yaml")
	os.WriteFile(re, []byte("treaties:\n  - {name: c, form: coinsurance, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: [0.3, 0.05], "+
		"recapture_after_policy_year: 8, effective: 2027-06-30, initial_ceding_commission: 5}\n"), 0o644)
	os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nhorizon_years: 20\ntime_step: monthly\nlines_of_business:\n"+
		"  - {name: x, product: preneed, inforce: "+td+"/modelpoints.csv, inforce_layout: "+td+"/inforce/actuarigo_standard.yaml, assumptions: "+
		td+"/liability_assumptions.yaml, reinsurance: "+re+"}\n"), 0o644)
	out = filepath.Join(dir, "out")
	runOK(t, Options{Projection: withPVReserves(t, withFixtureScenarios(t, proj)), Nonforfeiture: td + "/nonforfeiture/preneed_us_snfl.yaml",
		Financials: td + "/financials.yaml", Out: out, Workers: 1})
	checkAllWorkbooks(t, out)
	wb, err = xlsx.ReadFile(filepath.Join(out, statementWorkbook))
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"recapture", "ceding_comm", "initial_prem"} {
		if rowOf(wb.Sheet("Income statement"), labelOf(isRows, k)) == 0 {
			t.Errorf("no %s", k)
		}
	}
}

// -financials none writes no workbook.
func TestNoStatementsNoWorkbook(t *testing.T) {
	out := t.TempDir()
	o := goldenOptions("projection.yaml", "financials.yaml", out)
	o.Financials, o.Lines = "none", "fda"
	runOK(t, o)
	if _, err := os.Stat(filepath.Join(out, statementWorkbook)); err == nil {
		t.Error("a workbook with no statements")
	}
	if _, err := os.Stat(filepath.Join(out, "fda", statementWorkbook)); err == nil {
		t.Error("a line's workbook with no statements")
	}
}
