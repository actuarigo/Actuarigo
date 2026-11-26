package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// badRowsProjection is the preneed line on modelpoints_bad_rows.csv: the
// 29 records of modelpoints.csv with four bad rows among them (a short row
// at line 4, a bad date at 12, an unknown sex at 23, a duplicate id at 24).
func badRowsProjection(t *testing.T) string {
	t.Helper()
	p := ledgerProjection(t, "")
	body, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, bytes.Replace(body, []byte("modelpoints.csv"), []byte("modelpoints_bad_rows.csv"), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// reportValues reads load_report.csv as section/key -> value.
func reportValues(t *testing.T, path string) map[string]string {
	t.Helper()
	rows := readCSV(t, path)
	if !slices.Equal(rows[0], []string{"section", "key", "value"}) {
		t.Fatalf("header %v", rows[0])
	}
	out := map[string]string{}
	for _, r := range rows[1:] {
		out[r[0]+"/"+r[1]] = r[2]
	}
	return out
}

// The load report against the fixture counted by hand, the rejected rows
// with their line numbers, and the run log's note.
func TestLoadReportAndRejectedRows(t *testing.T) {
	var log bytes.Buffer
	o := Options{Projection: badRowsProjection(t), Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Out: t.TempDir(), LoadReport: true, RejectRows: true, Workers: 1, Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	got := reportValues(t, filepath.Join(o.Out, "preneed", "load_report.csv"))
	for k, want := range map[string]string{
		"about/counts":     "in-force records as read, before grouping into model points",
		"records/read":     "33",
		"records/accepted": "29",
		"records/rejected": "4",
		"totals/policies":  "29.000000",
		"totals/face":      "29000.000000",
		// MP3, MP5 and MP10 pay modal premiums; MP3A_F65_PAIDUP has paid up.
		"totals/annualised_premium":    "2885.000000",
		"totals/single_premium":        "10690.000000",
		"group=A1/records":             "12",
		"group=A1/face":                "12000.000000",
		"group=A1/single_premium":      "8890.000000",
		"group=MP3/records":            "6",
		"group=MP3/annualised_premium": "1468.000000",
		"group=MP5/records":            "8",
		"group=MP10/records":           "1",
		"group=SP/records":             "2",
		"issue_year=2026/records":      "26",
		"issue_year=2020/records":      "1",
		"sex/M":                        "20",
		"sex/F":                        "9",
		"premium_mode/single":          "14",
		"issue_age/min":                "50.000000",
		"issue_age/median":             "50.000000",
		"issue_age/max":                "80.000000",
		"modal_premium/max":            "920.000000",
	} {
		if got[k] != want {
			t.Errorf("%s = %q, want %q", k, got[k], want)
		}
	}
	if _, ok := got["totals/account_value"]; ok {
		t.Error("a preneed report has an account value")
	}
	for _, k := range []string{"rop/N", "rop/Y", "graded/N", "graded/Y"} {
		if _, ok := got[k]; ok {
			t.Errorf("a preneed report counts %s: its death benefit limit is in the inputs (SPEC_L2)", k)
		}
	}
	if _, ok := got["plt/N"]; ok {
		t.Error("a preneed report counts post-level term, a term field")
	}

	rej := readCSV(t, filepath.Join(o.Out, "preneed", "rejected_records.csv"))
	if !slices.Equal(rej[0], []string{"line", "reason", "row"}) || len(rej) != 5 {
		t.Fatalf("rejected_records.csv: %v", rej)
	}
	for i, w := range []struct{ line, reason, row string }{
		{"4", "the row has 5 columns", "BAD_SHORT,A1,M,50,2026-01-01"},
		{"12", "issue_date", "BAD_DATE,"},
		{"23", `unknown sex "X"`, "BAD_SEX,"},
		{"24", `duplicate id "A1_M50_G2"`, "A1_M50_G2,"},
	} {
		if r := rej[i+1]; r[0] != w.line || !strings.Contains(r[1], w.reason) || !strings.HasPrefix(r[2], w.row) {
			t.Errorf("rejected row %d: %q, want line %s, reason with %q, row %s...", i, r, w.line, w.reason, w.row)
		}
	}
	if !strings.Contains(log.String(), "loaded      33 in-force rows: 29 accepted, 4 rejected") ||
		!strings.Contains(log.String(), "rejected    4 in-force rows, see "+filepath.Join(o.Out, "preneed", "rejected_records.csv")) {
		t.Errorf("run log:\n%s", log.String())
	}
	// Every summary file says rows were rejected.
	for _, p := range []string{filepath.Join(o.Out, "preneed", "aggregate_summary.csv"), filepath.Join(o.Out, "aggregate_summary.csv")} {
		rows := summaryRows(t, p)
		if rows["ALL"]["rejected_records"] != "4" {
			t.Errorf("%s: rejected_records %q, want 4", p, rows["ALL"]["rejected_records"])
		}
	}
}

// A rejected row is in no aggregate: with the bad rows rejected, the line's
// aggregates are those of the clean file. Without reject_rows the run stops
// at the first bad row, as before.
func TestRejectedRowsInNoAggregate(t *testing.T) {
	clean := Options{Projection: ledgerProjection(t, ""), Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Out: t.TempDir(), Workers: 1}
	if err := Run(context.Background(), clean); err != nil {
		t.Fatal(err)
	}
	bad := clean
	bad.Projection, bad.RejectRows, bad.Out = badRowsProjection(t), true, t.TempDir()
	if err := Run(context.Background(), bad); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"aggregate_cashflows.csv", "balance_sheet_monthly.csv", "income_statement_monthly.csv"} {
		for _, dir := range []string{"", "preneed"} {
			a, _ := os.ReadFile(filepath.Join(clean.Out, dir, f))
			b, _ := os.ReadFile(filepath.Join(bad.Out, dir, f))
			if len(a) == 0 || !bytes.Equal(a, b) {
				t.Errorf("%s: differs from the clean file's", filepath.Join(dir, f))
			}
		}
	}
	a, b := summaryRows(t, filepath.Join(clean.Out, "preneed", "aggregate_summary.csv")), summaryRows(t, filepath.Join(bad.Out, "preneed", "aggregate_summary.csv"))
	for g, row := range a {
		for k, v := range row {
			if k != "projection_sha256" && b[g][k] != v { // the projection YAMLs name different in-force files
				t.Errorf("group %s %s: %q with rejected rows, %q clean", g, k, b[g][k], v)
			}
		}
		if b[g]["rejected_records"] != "4" {
			t.Errorf("group %s: rejected_records %q", g, b[g]["rejected_records"])
		}
	}

	bad.RejectRows, bad.Out = false, t.TempDir()
	if err := Run(context.Background(), bad); err == nil || !strings.Contains(err.Error(), "in-force line 4: face: the row has 5 columns") {
		t.Fatalf("without reject_rows: %v", err)
	}
}

// load_report off writes no report; a run that rejects nothing writes no
// rejected_records.csv, and its summaries have no rejected_records column.
func TestLoadReportOff(t *testing.T) {
	o := Options{Projection: ledgerProjection(t, ""), Reserves: "none", Nonforfeiture: "none", Financials: "none", Out: t.TempDir(), RejectRows: true, Workers: 1}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"load_report.csv", "rejected_records.csv"} {
		if _, err := os.Stat(filepath.Join(o.Out, "preneed", f)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: %v, want no file", f, err)
		}
	}
	if _, ok := summaryRows(t, filepath.Join(o.Out, "aggregate_summary.csv"))["ALL"]["rejected_records"]; ok {
		t.Error("a run that rejected nothing has a rejected_records column")
	}
}

// A sensitivity run that rejected rows says so in sensitivity_summary.csv.
func TestRejectedRowsInSensitivitySummary(t *testing.T) {
	dir := t.TempDir()
	sens := filepath.Join(dir, "sens.yaml")
	body := "sensitivities:\n  - name: mort_up_10\n    lines:\n      preneed: " + filepath.Join(td(t), "sens/preneed_mort_up_10.yaml") + "\n"
	if err := os.WriteFile(sens, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	o := Options{Projection: badRowsProjection(t), Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Sensitivities: sens, Out: t.TempDir(), RejectRows: true, Workers: 1}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, filepath.Join(o.Out, "sensitivity_summary.csv"))
	col := slices.Index(rows[0], "rejected_records")
	if col < 0 || len(rows) != 5 {
		t.Fatalf("sensitivity_summary.csv: %v", rows)
	}
	for _, r := range rows[1:] {
		if r[col] != "4" {
			t.Errorf("row %v: rejected_records %q, want 4", r[:3], r[col])
		}
	}
}

// The median is exact while the values are kept, and within a bucket after.
func TestStreamHistogram(t *testing.T) {
	var h streamHistogram
	for _, x := range []float64{5, 1, 4, 2} {
		h.add(x)
	}
	if h.median() != 3 || h.min != 1 || h.max != 5 {
		t.Fatalf("median %v, min %v, max %v", h.median(), h.min, h.max)
	}
	// 10,000 values 0..9999 in a scrambled order, so the histogram's range
	// grows both ways from the first 1,025.
	var g streamHistogram
	for i := 0; i < 10000; i++ {
		g.add(float64((i*7919 + 5000) % 10000))
	}
	if g.counts == nil || g.min != 0 || g.max != 9999 {
		t.Fatalf("histogram %v, min %v, max %v", g.counts != nil, g.min, g.max)
	}
	if m := g.median(); math.Abs(m-4999.5) > g.w {
		t.Fatalf("median %v, want 4999.5 within a bucket (%v)", m, g.w)
	}
	var c streamHistogram
	for i := 0; i < 3000; i++ {
		c.add(7)
	}
	if c.median() != 7 {
		t.Fatalf("constant: median %v", c.median())
	}
}

// An ISWL line's report counts the records with a blank guaranteed fund and,
// converting to paid-up additions, those whose guaranteed fund is above the
// fund, which it also warns of.
func TestLoadReportISWLGuaranteedFund(t *testing.T) {
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	f := func(x float64) *float64 { return &x }
	for _, c := range []struct {
		increase              string
		blank, above, warning string
	}{
		{assumptions.ISWLPaidUpAdditions, "2", "1", "1 records: no excess interest converts until the fund exceeds it"},
		{assumptions.ISWLCreditedToFund, "2", "", ""},
	} {
		r := newLoadReport(projection.Line{Name: "iswl", Product: projection.ProductISWL}, val, nil)
		r.basis = &assumptions.Basis{ISWL: &assumptions.InterestSensitiveWholeLife{Increase: c.increase}}
		for i, g := range []*float64{nil, nil, f(1200), f(900), f(1000)} {
			mp := projection.ModelPoint{ID: fmt.Sprint(i), PolicyCount: 1, IssueDate: val.AddDate(-3, 0, 0), Face: 10000}
			mp.AccountValue.Value = 1000
			mp.ISWL.GuaranteedFund = g
			r.observe(&mp)
		}
		p := filepath.Join(t.TempDir(), "load_report.csv")
		if err := r.write(p, false, "", nil); err != nil {
			t.Fatal(err)
		}
		got := reportValues(t, p)
		if got["iswl/guaranteed_fund_blank"] != c.blank || got["iswl/guaranteed_fund_above_fund"] != c.above || got["warning/guaranteed_fund"] != c.warning {
			t.Errorf("%s: blank %q, above %q, warning %q; want %q, %q, %q", c.increase, got["iswl/guaranteed_fund_blank"],
				got["iswl/guaranteed_fund_above_fund"], got["warning/guaranteed_fund"], c.blank, c.above, c.warning)
		}
	}
}

// A post-level term record past its level term pays ART premiums, which the
// annualised premium counts: PLT10_M50_PAST (10-year level, issued at 50 on
// 2014-08-01, annual, 138 months paid at 2026-01-31) pays at policy month
// 144, policy year 13, attained age 62: 8.45 per 1,000 of 250,000 plus the
// 65 fee.
func TestLoadReportARTPremium(t *testing.T) {
	b, err := assumptions.LoadBasis("../../testdata/liability_assumptions_term_plt.yaml")
	if err != nil {
		t.Fatal(err)
	}
	l, err := projection.LoadInforceLayout("../../testdata/inforce/actuarigo_term_plt.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open("../../testdata/modelpoints_term_plt.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	mps, err := projection.ReadInforce(f, l, projection.ProductTerm)
	if err != nil {
		t.Fatal(err)
	}
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	r := newLoadReport(projection.Line{Name: "term_plt", Product: projection.ProductTerm}, val, nil)
	r.basis = b
	for i := range mps {
		if mps[i].ID == "PLT10_M50_PAST" {
			if pm := paidMonths(&mps[i], val); pm != 138 {
				t.Fatalf("paid months %d, want 138", pm)
			}
			r.observe(&mps[i])
		}
	}
	if want := (8.45/1000*250000 + 65) * 40; r.total.records != 1 || math.Abs(r.total.annualPrem-want) > 1e-9 || r.byYear[2014].annualPrem != r.total.annualPrem || r.byGroup["T10"].annualPrem != r.total.annualPrem {
		t.Errorf("annualised premium %v (issue year %v, group %v), want %v", r.total.annualPrem, r.byYear[2014].annualPrem, r.byGroup["T10"].annualPrem, want)
	}
}

// A SPIA line's report counts the records whose refund is exhausted
// (payments_to_date at or above the premium), and says nothing when none is.
func TestLoadReportRefundExhausted(t *testing.T) {
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		paid []float64
		want string
	}{
		{[]float64{320000, 100000, 99999.99}, "2"},
		{[]float64{50000}, ""},
	} {
		r := newLoadReport(projection.Line{Name: "spia", Product: projection.ProductSPIA}, val, nil)
		for i, paid := range c.paid {
			mp := projection.ModelPoint{ID: fmt.Sprint(i), PolicyCount: 1, IssueDate: val.AddDate(-26, 0, 0), PremiumMode: projection.Single, ModalPremium: 100000}
			mp.Annuity.Form, mp.Annuity.Refund = projection.AnnuityLife, projection.RefundCash
			mp.Annuity.PaymentsToDate, mp.Annuity.PaymentsToDateGiven = paid, true
			r.observe(&mp)
		}
		p := filepath.Join(t.TempDir(), "load_report.csv")
		if err := r.write(p, false, "", nil); err != nil {
			t.Fatal(err)
		}
		if got := reportValues(t, p)["spia/refund_exhausted"]; got != c.want {
			t.Errorf("payments to date %v: refund_exhausted %q, want %q", c.paid, got, c.want)
		}
	}
}

// A line some of whose records give premiums_paid reports, per totals
// section, the total given (× policy count) and the records leaving it
// blank; a line with none says nothing of it.
func TestLoadReportPremiumsPaid(t *testing.T) {
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	paid := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		paid       []*float64
		total, gA  string
		blank, bgB string
	}{
		{[]*float64{paid(1000), nil, paid(250)}, "2500.000000", "2500.000000", "1", "1"},
		{[]*float64{nil, nil}, "", "", "", ""},
	} {
		r := newLoadReport(projection.Line{Name: "wl", Product: projection.ProductWholeLife}, val, nil)
		for i, p := range c.paid {
			mp := projection.ModelPoint{ID: fmt.Sprint(i), PlanCode: []string{"A", "B", "A"}[i], PolicyCount: 2, IssueDate: val.AddDate(-3, 0, 0),
				PremiumMode: projection.Annual, PayYears: 10, ModalPremium: 100, PremiumsPaid: p}
			r.observe(&mp)
		}
		p := filepath.Join(t.TempDir(), "load_report.csv")
		if err := r.write(p, false, "", nil); err != nil {
			t.Fatal(err)
		}
		got := reportValues(t, p)
		if got["totals/premiums_paid"] != c.total || got["group=A/premiums_paid"] != c.gA || got["totals/premiums_paid_blank"] != c.blank || got["group=B/premiums_paid_blank"] != c.bgB {
			t.Errorf("premiums paid %v: report %v", c.paid, got)
		}
	}
}
