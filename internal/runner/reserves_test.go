package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Each product of one projection holds reserves on its own method
// (reserve_method): present value, account value, and none for a product
// that names none.
func TestReservesByLine(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	line := func(name, method string) string {
		s := "  - name: " + name + "\n    product: fda\n" +
			"    inforce: " + filepath.Join(td, "modelpoints_fda.csv") + "\n" +
			"    inforce_layout: " + filepath.Join(td, "inforce/actuarigo_fda.yaml") + "\n" +
			"    assumptions: " + filepath.Join(td, "liability_assumptions_fda.yaml") + "\n"
		if method != "" {
			s += "    reserve_method: " + method + "\n"
		}
		return s
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 30\ntime_step: monthly\nlines_of_business:\n" +
		line("pv", "pv_cash_flows") + line("av", "account_value") + line("off", "")
	proj := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(proj, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	o := Options{Projection: withFixtureScenarios(t, proj), Nonforfeiture: "none", Financials: "none", Out: out, PolicySummary: true}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}

	rows := readCSV(t, filepath.Join(out, "aggregate_summary.csv"))
	col := func(name string) int { return slices.Index(rows[0], name) }
	method, opening := map[string]string{}, map[string]float64{}
	for _, r := range rows[1:] {
		method[r[0]] = r[col("reserve_basis")]
		opening[r[0]], _ = strconv.ParseFloat(r[col("opening_reserve")], 64)
	}
	if !strings.HasPrefix(method["pv"], "PV of future net cash flows") || method["av"] != "account value" || method["off"] != "none" || method["ALL"] != "(by line)" {
		t.Fatalf("reserve bases %v", method)
	}
	if opening["off"] != 0 || opening["av"] <= 0 || opening["pv"] == opening["av"] {
		t.Fatalf("opening reserves %v", opening)
	}
	if got, want := opening["ALL"], opening["pv"]+opening["av"]; got < want-1e-6 || got > want+1e-6 {
		t.Fatalf("ALL opening reserve %v, want %v", got, want)
	}

	// A line's own files carry its own method.
	for name, want := range map[string]string{"av": "account value", "off": ""} {
		ps := readCSV(t, filepath.Join(out, name, "policy_summary.csv"))
		c := slices.Index(ps[0], "reserve_method")
		if ps[1][c] != want {
			t.Errorf("line %s: reserve_method %q, want %q", name, ps[1][c], want)
		}
	}
}

// Each line has its own nonforfeiture basis: a line with no nonforfeiture
// key takes the run's, one names its own file, and one has none.
func TestNonforfeitureByLine(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	snfl := filepath.Join(td, "nonforfeiture", "preneed_us_snfl.yaml")
	dir := t.TempDir()
	// The line with none elects no reduced paid-up, which would need one.
	noRPU := filepath.Join(dir, "no_rpu.yaml")
	if err := os.WriteFile(noRPU, []byte("extends: "+filepath.ToSlash(filepath.Join(td, "liability_assumptions_wl.yaml"))+"\nrpu_election: 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	line := func(name, nf string) string {
		basis := filepath.Join(td, "liability_assumptions_wl.yaml")
		if nf == "none" {
			basis = noRPU
		}
		s := "  - name: " + name + "\n    product: whole_life\n" +
			"    inforce: " + filepath.Join(td, "modelpoints_wl.csv") + "\n" +
			"    inforce_layout: " + filepath.Join(td, "inforce/actuarigo_standard.yaml") + "\n" +
			"    assumptions: " + basis + "\n"
		if nf != "" {
			s += "    nonforfeiture: " + nf + "\n"
		}
		return s
	}
	proj := filepath.Join(dir, "projection.yaml")
	body := "valuation_date: 2026-01-31\nhorizon_years: 30\ntime_step: monthly\nlines_of_business:\n" +
		line("run", "") + line("own", snfl) + line("off", "none")
	if err := os.WriteFile(proj, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	var log strings.Builder
	o := Options{Projection: withFixtureScenarios(t, proj), Nonforfeiture: snfl, Financials: "none", Out: out, Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, filepath.Join(out, "aggregate_summary.csv"))
	col := func(name string) int { return slices.Index(rows[0], name) }
	basis, cash := map[string]string{}, map[string]float64{}
	for _, r := range rows[1:] {
		basis[r[0]] = r[col("nonforfeiture_basis")]
		cash[r[0]], _ = strconv.ParseFloat(r[col("opening_cash_value")], 64)
	}
	if !strings.Contains(basis["run"], "nonforfeiture") || basis["own"] != basis["run"] || basis["off"] != "none" || basis["ALL"] != "(by line)" {
		t.Fatalf("nonforfeiture bases %v", basis)
	}
	if cash["run"] <= 0 || cash["own"] != cash["run"] || cash["off"] != 0 {
		t.Fatalf("opening cash values %v", cash)
	}
	if !strings.Contains(log.String(), "for lines run, own") {
		t.Fatalf("the run log should name the lines on the nonforfeiture basis:\n%s", log.String())
	}
}

// A reserve method must suit the line: the account value only for an FDA,
// and the cash value only for a line with cash values.
func TestReserveMethodSuitsLine(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	line := func(product, inforce, layout, basis, method string) string {
		return "  - name: x\n    product: " + product + "\n" +
			"    inforce: " + filepath.Join(td, inforce) + "\n" +
			"    inforce_layout: " + filepath.Join(td, "inforce", layout) + "\n" +
			"    assumptions: " + filepath.Join(td, basis) + "\n    reserve_method: " + method + "\n"
	}
	wl := func(method string) string {
		return line("whole_life", "modelpoints_wl.csv", "actuarigo_standard.yaml", "liability_assumptions_wl.yaml", method)
	}
	spia := line("spia", "modelpoints_spia.csv", "actuarigo_spia.yaml", "liability_assumptions_spia.yaml", "cash_value")
	for _, c := range []struct {
		name, line, nonforfeiture, want string
	}{
		{"account value on life", wl("account_value"), "none", "method account_value is for products fda, fia, ul, iswl and iul"},
		{"cash value on a SPIA", spia, "none", "product spia does not have"},
		{"cash value with none", wl("cash_value"), "none", "give the line a nonforfeiture basis"},
		{"cash value with a nonforfeiture basis", wl("cash_value"), filepath.Join(td, "nonforfeiture", "preneed_us_snfl.yaml"), ""},
	} {
		proj := filepath.Join(dir, "projection.yaml")
		if err := os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nhorizon_years: 30\ntime_step: monthly\nlines_of_business:\n"+c.line), 0o644); err != nil {
			t.Fatal(err)
		}
		err := Check(Options{Projection: withFixtureScenarios(t, proj), Nonforfeiture: c.nonforfeiture, Financials: "none"})
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}
}

// A product's reserve method it cannot use is the method's error; a
// product on legacy US statutory with no settings file loads and runs with
// no reserve, and the run's log says so once (PJ1b).
func TestReserveMethodOnTheProduct(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	write := func(keys string) string {
		p := filepath.Join(t.TempDir(), "projection.yaml")
		body := "valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\nlines_of_business:\n" +
			"  - {name: deal9_term, product: term, inforce: " + td + "/modelpoints_term.csv, inforce_layout: " + td + "/inforce/actuarigo_standard.yaml, " +
			"assumptions: " + td + "/liability_assumptions_term.yaml" + keys + "}\n"
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return withFixtureScenarios(t, p)
	}
	err = Check(Options{Projection: write(", reserve_method: account_value"), Nonforfeiture: "none", Financials: "none"})
	if err == nil || !strings.Contains(err.Error(), "reserve_method account_value is for products fda, fia, ul, iswl and iul, which have an account value; product term has none") {
		t.Errorf("account value on a term product: %v", err)
	}
	err = Check(Options{Projection: write(", reserve_method: account_value, reserve_anchor: ledger"), Nonforfeiture: "none", Financials: "none"})
	if err == nil || !strings.Contains(err.Error(), "reserve_method account_value takes no reserve_anchor") {
		t.Errorf("an anchor on account value: %v", err)
	}

	out := t.TempDir()
	o := Options{Projection: write(", reserve_method: us_stat"), Nonforfeiture: "none", Financials: "none", Out: out, Workers: 1}
	log, err := runCapture(t, o)
	if err != nil {
		t.Fatal(err)
	}
	const note = "deal9_term: Legacy US statutory has no settings file, so no reserve is calculated."
	if strings.Count(log, note) != 1 {
		t.Errorf("the log says %d times %q:\n%s", strings.Count(log, note), note, log)
	}
	rows := readCSV(t, filepath.Join(out, "aggregate_summary.csv"))
	c, r := slices.Index(rows[0], "reserve_basis"), slices.Index(rows[0], "opening_reserve")
	if c < 0 || r < 0 || rows[1][c] != "none" || rows[1][r] != "0.000000" {
		t.Errorf("summary %v", rows[:2])
	}
}

// A run file that still names reserves fails to load, saying where the
// setting is now.
func TestRunFileReservesRemoved(t *testing.T) {
	p := filepath.Join(t.TempDir(), "run.yaml")
	if err := os.WriteFile(p, []byte("projection: projection.yaml\nreserves: reserves/reserves.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRunFile(p); err == nil || !strings.Contains(err.Error(), "reserves is no longer a setting here: the reserve method is set on each product (reserve_method)") {
		t.Errorf("a run file naming reserves: %v", err)
	}
}
