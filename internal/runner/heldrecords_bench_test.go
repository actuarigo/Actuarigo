package runner

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// writeHeldBench writes a projection of one FDA line of records records on
// an interest rate file of scenarios scenarios, and a sensitivities file of
// three sensitivities each re-projecting the line (its mortality scaled);
// it returns their paths.
func writeHeldBench(b testing.TB, records, scenarios int) (projection, sensitivities string) {
	b.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		b.Fatal(err)
	}
	dir := b.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			b.Fatal(err)
		}
		return p
	}
	var in strings.Builder
	in.WriteString("id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,cohort\n")
	for i := range records {
		plan, sex := "SPDA7", "M"
		if i%3 == 0 {
			plan = "SPDA5"
		}
		if i%2 == 0 {
			sex = "F"
		}
		age := 50 + i%30
		year, month := 2016+(i/30)%10, 1+(i/7)%12
		prem := 20000 + 1000*(i%50)
		fmt.Fprintf(&in, "P%05d,%s,%s,%d,%d-%02d-15,1,single,1,%d.00,%d.00,,bench\n", i, plan, sex, age, year, month, prem, prem+prem/10)
	}
	inforce := write("inforce.csv", in.String())
	var sc strings.Builder
	sc.WriteString("scenario,time,3m,5y,10y\n")
	for k := 1; k <= scenarios; k++ {
		r := 0.02 + 0.005*float64(k)
		fmt.Fprintf(&sc, "%d,0,0.05,0.05,0.05\n%d,12,%.4f,%.4f,%.4f\n", k, k, r, r, r)
	}
	write("interest_scenarios.csv", sc.String())
	rates := write("interest_scenarios.yaml", "name: bench\nfile:\n  path: interest_scenarios.csv\nscenario: {column: scenario}\ntime:     {column: time}\n"+
		"tenors:\n  - {tenor: 3m,  column: 3m}\n  - {tenor: 5y,  column: 5y}\n  - {tenor: 10y, column: 10y}\n")
	basis := write("fda.yaml", "format_version: 2\nextends: "+filepath.Join(td, "fda_three_scenarios.yaml")+"\naccount_value:\n  interest_scenarios: "+rates+"\n")
	var sens strings.Builder
	sens.WriteString("format_version: 2\nsensitivities:\n")
	for i := 1; i <= 3; i++ {
		over := write(fmt.Sprintf("fda_mort_%d.yaml", i), fmt.Sprintf("format_version: 2\nextends: %s\nmortality:\n  scalar: %.2f\n", basis, 1+0.05*float64(i)))
		fmt.Fprintf(&sens, "  - name: mort_%d\n    lines:\n      fda: %s\n", i, over)
	}
	proj := write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 30\ntime_step: monthly\nlines_of_business:\n  - name: fda\n    product: fda\n"+
		"    inforce: "+inforce+"\n    inforce_layout: "+filepath.Join(td, "inforce/actuarigo_fda.yaml")+"\n    assumptions: "+basis+"\n")
	return proj, write("sensitivities.yaml", sens.String())
}

// BenchmarkHeldRecordsScenarios runs an FDA line of 5,000 records on 10
// scenarios, at one worker and at every core, reading the in-force file
// for each scenario (before: nothing held) and once (held); then once with
// three sensitivities. It reports the time in the reader (grouping and the
// engine's reads from the source, heldrecords.go's readerTime) beside the
// wall time. Not run by go test ./...: go test ./internal/runner -run '^$'
// -bench HeldRecords.
func BenchmarkHeldRecordsScenarios(b *testing.B) {
	proj, sens := writeHeldBench(b, 5000, 10)
	run := func(b *testing.B, workers int, sensitivities string, before bool) {
		holdNone = before
		var rt atomic.Int64
		readerTime = &rt
		defer func() { holdNone, readerTime = false, nil }()
		out := b.TempDir()
		for b.Loop() {
			o := Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Scenarios: "all",
				Sensitivities: sensitivities, PolicySummary: true, LoadReport: true, Workers: workers, Out: out, Log: io.Discard}
			if err := Run(context.Background(), o); err != nil {
				b.Fatal(err)
			}
		}
		b.ReportMetric(float64(rt.Load())/1e6/float64(b.N), "reader-ms/op")
	}
	for _, workers := range []int{1, runtime.NumCPU()} {
		for _, before := range []bool{true, false} {
			mode := "held"
			if before {
				mode = "before"
			}
			b.Run(fmt.Sprintf("scenarios10/workers%d/%s", workers, mode), func(b *testing.B) { run(b, workers, "", before) })
		}
	}
	for _, before := range []bool{true, false} {
		mode := "held"
		if before {
			mode = "before"
		}
		b.Run(fmt.Sprintf("scenarios10_sensitivities3/workers%d/%s", runtime.NumCPU(), mode), func(b *testing.B) { run(b, runtime.NumCPU(), sens, before) })
	}
}
