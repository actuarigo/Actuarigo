package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// actualsLinesSaid is "What the file gives"'s lines in short: a heading's
// label; a line's label, then (a cohort column) its cohort and its claims.
func actualsLinesSaid(tbl map[string]any) string {
	var got []string
	for _, l := range tbl["lines"].([]any) {
		l := l.(map[string]any)
		cells, _ := l["cells"].([]any)
		row := l["label"].(string)
		if len(cells) == 7 {
			row += "|" + cells[0].(map[string]any)["text"].(string) + "|" + cells[2].(map[string]any)["text"].(string)
		}
		got = append(got, row)
	}
	return strings.Join(got, ";")
}

// ACT-5/7 walk 11: the rows for products the valuation does not value
// are said in one quiet line beneath the table, by product and why (out
// of scope; another legal entity's), never dropped silently.
func TestValuationActualsNotValued(t *testing.T) {
	s, dir := ifrsTwoServer(t)
	file := filepath.Join(dir, "mar_actuals.csv")
	if err := os.WriteFile(file, []byte("line,item,amount\nterm_m,premiums,1\nwl_out,premiums,500000\nwl_out,claims,2\nterm,premiums,1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	page := reportingOK(t, s, "POST", "/api/valuation?name=mar_ifrs17", map[string]any{"values": map[string]any{vinClose + ":" + reporting.ActualsKey: file}})
	tbl := valuationRowOf(page, vinComputed+":"+actualsGivenKey)["value"].(map[string]any)
	want := "The rows for wl_out are not used: wl_out is not valued under IFRS 17. The row for term is not used: term is not valued in this valuation."
	if tbl["foot"] != want {
		t.Errorf("the line beneath: %q, want %q", tbl["foot"], want)
	}
	if err := os.WriteFile(file, []byte("line,item,amount\nterm_m,premiums,1\nwl_out,premiums,500000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	page = reportingOK(t, s, "POST", "/api/valuation?name=mar_ifrs17", map[string]any{"values": map[string]any{vinClose + ":" + reporting.ActualsKey: file}})
	tbl = valuationRowOf(page, vinComputed+":"+actualsGivenKey)["value"].(map[string]any)
	if tbl["foot"] != "The row for wl_out is not used: wl_out is not valued under IFRS 17." {
		t.Errorf("one row: %q", tbl["foot"])
	}
}

// ACT-5/7 walk 12: a file naming a cohort that is not one of this close:
// the Cohort column shows it, and once the close has run the quiet line
// beneath says so, by the file's line, as the run keeps its amounts
// against the product as a whole.
func TestValuationActualsUnknownCohort(t *testing.T) {
	s, dir := ifrs17FixtureServer(t, "payout")
	if end := runValuationOf(t, s, "ifrs17"); end.Error != "" {
		t.Fatalf("the run: %v", end.Error)
	}
	file := filepath.Join(dir, "actuals", "cohorts.csv")
	body := "# Actuals.\nline,cohort,item,amount\nspia,Payout annuity (SPIA / DIA) 2026 · Other,claims,5\n\nspia,Payout annuity (SPIA / DIA) 2031 · Other,claims,6\n"
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	page := reportingOK(t, s, "POST", "/api/valuation?name=ifrs17", map[string]any{"values": map[string]any{vinClose + ":" + reporting.ActualsKey: file}})
	tbl := valuationRowOf(page, vinComputed+":"+actualsGivenKey)["value"].(map[string]any)
	if got := actualsLinesSaid(tbl); got != "payout;spia|Payout annuity (SPIA / DIA) 2026 · Other|5.00;spia|Payout annuity (SPIA / DIA) 2031 · Other|6.00" {
		t.Errorf("the lines: %q", got)
	}
	want := "Cohort Payout annuity (SPIA / DIA) 2031 · Other of spia (line 5) is not a cohort of this close; its amounts are kept against spia as a whole."
	if tbl["foot"] != want {
		t.Errorf("the line beneath: %q, want %q", tbl["foot"], want)
	}
}
