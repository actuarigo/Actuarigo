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

// Each line holds reserves on its own method: a line with no reserves key
// takes the run's, one names its own file (relative to the projection YAML),
// and one holds none.
func TestReservesByLine(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "av.yaml"), []byte("method: account_value\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	line := func(name, reserves string) string {
		s := "  - name: " + name + "\n    product: fda\n" +
			"    inforce: " + filepath.Join(td, "modelpoints_fda.csv") + "\n" +
			"    inforce_layout: " + filepath.Join(td, "inforce/actuarigo_fda.yaml") + "\n" +
			"    assumptions: " + filepath.Join(td, "liability_assumptions_fda.yaml") + "\n"
		if reserves != "" {
			s += "    reserves: " + reserves + "\n"
		}
		return s
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 30\ntime_step: monthly\nlines_of_business:\n" +
		line("pv", "") + line("av", "av.yaml") + line("off", "none")
	proj := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(proj, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	o := Options{Projection: proj, Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none", Financials: "none", Out: out, PolicySummary: true}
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

	// A run whose lines all name their own reserves never reads the run's.
	body = "valuation_date: 2026-01-31\nhorizon_years: 30\ntime_step: monthly\nlines_of_business:\n" + line("av", "av.yaml")
	if err := os.WriteFile(proj, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	o.Reserves = filepath.Join(dir, "missing.yaml")
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	o.Reserves = filepath.Join(dir, "bad.yaml")
	os.WriteFile(o.Reserves, []byte("method: nope\n"), 0o644)
	body += line("pv", "")
	os.WriteFile(proj, []byte(body), 0o644)
	if err := Check(o); err == nil || !strings.Contains(err.Error(), "line pv") {
		t.Fatalf("bad run reserves: got %v, want an error naming line pv", err)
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
	o := Options{Projection: proj, Reserves: "none", Nonforfeiture: snfl, Financials: "none", Out: out, Log: &log}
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
	for name, method := range map[string]string{"av.yaml": "account_value", "cv.yaml": "cash_value"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("method: "+method+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	line := func(product, inforce, layout, basis, reserves string) string {
		return "  - name: x\n    product: " + product + "\n" +
			"    inforce: " + filepath.Join(td, inforce) + "\n" +
			"    inforce_layout: " + filepath.Join(td, "inforce", layout) + "\n" +
			"    assumptions: " + filepath.Join(td, basis) + "\n    reserves: " + reserves + "\n"
	}
	wl := func(reserves string) string {
		return line("whole_life", "modelpoints_wl.csv", "actuarigo_standard.yaml", "liability_assumptions_wl.yaml", reserves)
	}
	spia := line("spia", "modelpoints_spia.csv", "actuarigo_spia.yaml", "liability_assumptions_spia.yaml", "cv.yaml")
	for _, c := range []struct {
		name, line, nonforfeiture, want string
	}{
		{"account value on life", wl("av.yaml"), "none", "method account_value is for products fda, fia, ul, iswl and iul"},
		{"cash value on a SPIA", spia, "none", "product spia does not have"},
		{"cash value with none", wl("cv.yaml"), "none", "give the line a nonforfeiture basis"},
		{"cash value with a nonforfeiture basis", wl("cv.yaml"), filepath.Join(td, "nonforfeiture", "preneed_us_snfl.yaml"), ""},
	} {
		proj := filepath.Join(dir, "projection.yaml")
		if err := os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nhorizon_years: 30\ntime_step: monthly\nlines_of_business:\n"+c.line), 0o644); err != nil {
			t.Fatal(err)
		}
		err := Check(Options{Projection: proj, Reserves: "none", Nonforfeiture: c.nonforfeiture, Financials: "none"})
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}
}
