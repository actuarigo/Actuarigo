package runner

import (
	"bytes"
	"context"
	"encoding/csv"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// writeProjection writes a projection YAML with one line on the FDA test
// fixtures, as the given product type and with the given assumptions file.
func writeProjection(t *testing.T, product, basis string) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	body := `valuation_date: 2026-01-31
horizon_years: 30
time_step: monthly
lines_of_business:
  - name: annuities
    product: ` + product + `
    inforce: ` + filepath.Join(td, "modelpoints_fda.csv") + `
    inforce_layout: ` + filepath.Join(td, "inforce/actuarigo_fda.yaml") + `
    assumptions: ` + basisPath(td, basis) + `
`
	p := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// basisPath is basis as an absolute path: itself if it is one, else the
// testdata fixture of that name.
func basisPath(td, basis string) string {
	if filepath.IsAbs(basis) {
		return basis
	}
	return filepath.Join(td, basis)
}

// writeFDABasis writes the FDA fixture with raw[start:end] replaced by
// block into a temporary folder, never under testdata (other packages copy
// that tree in parallel), with the fixture's relative paths made absolute.
func writeFDABasis(t *testing.T, raw []byte, start, end int, block string) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw[:start]) + block + string(raw[end:])
	body = strings.ReplaceAll(body, "../tables/", filepath.Join(td, "..", "tables")+"/")
	body = strings.ReplaceAll(body, "interest_scenarios: interest_scenarios.yaml", "interest_scenarios: "+filepath.Join(td, "interest_scenarios.yaml"))
	path := filepath.Join(t.TempDir(), "liability_assumptions_fda.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// An FDA line runs end to end, with the financial statements, and writes
// its account value.
func TestRunFDALine(t *testing.T) {
	out := t.TempDir()
	o := Options{Projection: writeProjection(t, "fda", "liability_assumptions_fda.yaml"), Reserves: "none", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Out: out, Detail: "SP7_M60_A", PolicySummary: true}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(out, "annuities", "aggregate_cashflows.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	col := slices.Index(rows[0], "account_value_eom")
	if col < 0 {
		t.Fatalf("no account_value_eom column in %v", rows[0])
	}
	if av, _ := strconv.ParseFloat(rows[1][col], 64); av <= 0 {
		t.Fatalf("account value %v in the first month", rows[1][col])
	}
	for _, name := range []string{"annuities/SP7_M60_A_cashflows.csv", "annuities/policy_summary.csv", "income_statement_annual.csv"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Error(err)
		}
	}
}

// The line's product type and its basis must agree.
func TestFDAProductMismatch(t *testing.T) {
	for _, c := range []struct{ product, basis, want string }{
		{"whole_life", "liability_assumptions_fda.yaml", "a whole_life product does not use the account_value block"},
		// A life basis has no account_value block: it loads blank (every key
		// at its blank meaning); the life blocks it has are the mismatch.
		{"fda", "liability_assumptions_wl.yaml", "an fda product does not use the"},
	} {
		o := Options{Projection: writeProjection(t, c.product, c.basis), Reserves: "none", Nonforfeiture: "none", Financials: "none"}
		if err := Check(o); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s on %s: got %v", c.product, c.basis, err)
		}
	}
}

// fdaAccountValues runs the FDA fixture with its crediting block replaced and
// returns the first model point's aggregate account value by month.
func fdaAccountValues(t *testing.T, crediting, financials string) []float64 {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/liability_assumptions_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(string(raw), "  crediting:")
	end := strings.Index(string(raw), "  contract:")
	if start < 0 || end < start {
		t.Fatal("no crediting block in the fixture")
	}
	path := writeFDABasis(t, raw, start, end, crediting)
	out := t.TempDir()
	o := Options{Projection: writeProjection(t, "fda", path), Reserves: "none", Nonforfeiture: "none", Financials: financials, Out: out}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(out, "annuities", "aggregate_cashflows.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	col := slices.Index(rows[0], "account_value_eom")
	var av []float64
	for _, r := range rows[1:] {
		v, _ := strconv.ParseFloat(r[col], 64)
		av = append(av, v)
	}
	return av
}

// An earned rate follows the financials config: on the NIER basis, a
// scalar of 1 and no spread credits the NIER, the same as specifying it.
func TestFDACreditingEarnedRate(t *testing.T) {
	nier := 0.05
	if raw, err := os.ReadFile("../../testdata/financials.yaml"); err != nil || !strings.Contains(string(raw), "nier: 0.05") {
		t.Skip("fixture NIER is not 5%")
	}
	earned := fdaAccountValues(t, `  crediting:
    guarantee_months: 12
    stub:    {rate: 0.05}
    renewal: {earned_rate: portfolio}
    floor: 0.01
    ceiling: 0.20
`, "../../testdata/financials.yaml")
	specified := fdaAccountValues(t, `  crediting:
    guarantee_months: 12
    stub:    {rate: 0.05}
    issue:   {rate: 0.05}
    renewal: {rate: 0.05}
    floor: 0.01
    ceiling: 0.20
`, "../../testdata/financials.yaml")
	if len(earned) == 0 || !slices.Equal(earned, specified) {
		t.Errorf("earned at NIER %v differs from specified at the same rate", nier)
	}
	// Spread lowers the credited rate, so the account value is lower.
	lower := fdaAccountValues(t, `  crediting:
    stub:    {rate: 0.05}
    renewal: {earned_rate: portfolio, spread: -0.01}
    guarantee_months: 12
    floor: 0.01
`, "../../testdata/financials.yaml")
	if lower[len(lower)-1] >= earned[len(earned)-1] {
		t.Errorf("a −1%% spread did not lower the account value: %v vs %v", lower[len(lower)-1], earned[len(earned)-1])
	}
}

// An earned rate has no portfolio to follow when statements are off.
func TestFDACreditingEarnedRateNeedsFinancials(t *testing.T) {
	raw, _ := os.ReadFile("../../testdata/liability_assumptions_fda.yaml")
	start, end := strings.Index(string(raw), "  crediting:"), strings.Index(string(raw), "  policy_fee:")
	path := writeFDABasis(t, raw, start, end, "  crediting: {guarantee_months: 12, stub: {rate: 0.04}, renewal: {earned_rate: portfolio}, floor: 0.01}\n")
	o := Options{Projection: writeProjection(t, "fda", path), Reserves: "none", Nonforfeiture: "none", Financials: "none"}
	if err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "earned") {
		t.Errorf("err = %v", err)
	}
}

// A stub rate above the crediting ceiling (left out: 1.00) warns once for
// the line, naming the policies and the first cells; within it, nothing.
func TestRateClampedWarning(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/liability_assumptions_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const stub, ceiling = "    stub:    {rate: 0.0425}", "\n    ceiling: 0.20"
	run := func(basis string) string {
		var log bytes.Buffer
		o := Options{Projection: writeProjection(t, "fda", basis), Reserves: "none", Nonforfeiture: "none", Financials: "none", Out: t.TempDir(), Log: &log}
		if err := Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		return log.String()
	}
	const warning = "have a stub, issue or in-force credited rate outside the crediting floor and ceiling; it is credited at the floor or ceiling (a ceiling left out is 1)"
	if log := run("liability_assumptions_fda.yaml"); strings.Contains(log, warning) {
		t.Fatalf("rates within the floor and ceiling warn:\n%s", log)
	}
	i, j := strings.Index(string(raw), stub), strings.Index(string(raw), ceiling)
	if i < 0 || j < 0 {
		t.Fatal("test setup: the stub rate or ceiling is not in the fixture")
	}
	text := strings.Replace(string(raw), ceiling, "", 1)
	i = strings.Index(text, stub)
	log := run(writeFDABasis(t, []byte(text), i, i+len(stub), "    stub:    {rate: 1.25}"))
	if n := strings.Count(log, warning); n != 1 || !strings.Contains(log, "warning     annuities: ") || !strings.Contains(log, " cells (") {
		t.Fatalf("%d warnings, want 1:\n%s", n, log)
	}
}

// A renewal on the earned rate (SPEC_V15): on NIER financials (NIER 0.05)
// with spread −0.015, a single FDA issued 6 months before the valuation
// date (6 policy months completed) on a 12-month period credits its stub
// 0.0425 for 6 months, then 0.035 at each renewal.
func TestFDARenewalOnEarnedRate(t *testing.T) {
	if raw, err := os.ReadFile("../../testdata/financials.yaml"); err != nil || !strings.Contains(string(raw), "nier: 0.05") {
		t.Skip("fixture NIER is not 5%")
	}
	raw, err := os.ReadFile("../../testdata/liability_assumptions_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	start, end := strings.Index(string(raw), "  crediting:"), strings.Index(string(raw), "  contract:")
	basis := writeFDABasis(t, raw, start, end, `  crediting:
    guarantee_months: 12
    stub:    {rate: 0.0425}
    renewal: {earned_rate: portfolio, spread: -0.015}
    floor: 0.01
`)
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	inforce := filepath.Join(dir, "inforce.csv")
	if err := os.WriteFile(inforce, []byte("id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,cohort\n"+
		"ONE,SPDA7,M,60,2025-08-15,1,single,1,100000.00,102000.00,,test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\nlines_of_business:\n  - name: fda\n    product: fda\n"+
		"    inforce: "+inforce+"\n    inforce_layout: "+filepath.Join(td, "inforce/actuarigo_fda.yaml")+"\n    assumptions: "+basis+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: filepath.Join(td, "financials.yaml"), Out: t.TempDir(), Detail: "ONE"}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	credited := colValues(t, filepath.Join(o.Out, "fda", "ONE_cashflows.csv"), "", "credited_rate")
	for m, r := range credited {
		want := 0.035
		if m < 6 {
			want = 0.0425
		}
		if math.Abs(r-want) > 1e-12 {
			t.Fatalf("month %d credits %v, want %v", m+1, r, want)
		}
	}
}
