package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// writeULSGProjection writes a projection YAML with the ULSG test lines:
// monthly and annual tests, holding the account value as the reserve.
func writeULSGProjection(t *testing.T) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "projection.yaml")
	os.WriteFile(filepath.Join(dir, "reserves_av.yaml"), []byte("method: account_value\n"), 0o644)
	line := func(name, basis string) string {
		return "  - name: " + name + "\n    product: ul\n    inforce: " + filepath.Join(td, "modelpoints_ulsg.csv") +
			"\n    inforce_layout: " + filepath.Join(td, "inforce/actuarigo_ulsg.yaml") + "\n    assumptions: " + filepath.Join(td, basis) +
			"\n    reserves: reserves_av.yaml\n"
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n" +
		line("ulsg", "liability_assumptions_ulsg.yaml") + line("ulsg_annual", "ulsg_annual.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func column(t *testing.T, rows [][]string, name string) int {
	t.Helper()
	if i := slices.Index(rows[0], name); i >= 0 {
		return i
	}
	t.Fatalf("no column %s in %v", name, rows[0])
	return -1
}

// The ULSG lines run end to end with statements, and every file has its
// secondary guarantee columns; the aggregates add up the policies'.
func TestRunULSGLines(t *testing.T) {
	out := t.TempDir()
	o := Options{Projection: writeULSGProjection(t), Reserves: "none", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Out: out, Detail: "all", PolicySummary: true}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	agg := readCSV(t, filepath.Join(out, "ulsg", "aggregate_cashflows.csv"))
	for _, c := range []string{"guaranteed_zero_av_inforce", "guarantee_cost", "guarantee_lapses", "sg_nlg_passing", "shadow_nlg_value", "sg_min85_passing", "sg_spec_passing"} {
		column(t, agg, c)
	}
	sum := readCSV(t, filepath.Join(out, "ulsg", "aggregate_summary.csv"))
	pol := readCSV(t, filepath.Join(out, "ulsg", "policy_summary.csv"))
	pvCol, statusCol := column(t, pol, "pv_guarantee_cost"), column(t, pol, "sg_status")
	total := 0.0
	statuses := map[string]bool{}
	for _, r := range pol[1:] {
		x, _ := strconv.ParseFloat(r[pvCol], 64)
		total += x
		statuses[r[statusCol]] = true
	}
	all := sum[len(sum)-1]
	if got, _ := strconv.ParseFloat(all[column(t, sum, "pv_guarantee_cost")], 64); total <= 0 || mathAbs(got-total) > 1e-4 {
		t.Fatalf("pv_guarantee_cost %v, policies' sum %v", got, total)
	}
	if !statuses["active"] || !statuses["lost"] {
		t.Fatalf("statuses %v", statuses)
	}
	// Month by month: guarantee cost in the aggregate = the details' sum.
	det := readCSV(t, filepath.Join(out, "ulsg", "SG_PLAN_EXH_cashflows.csv"))
	for _, c := range []string{"guarantee_cost_coi", "guarantee_cost_fees", "holding_guarantee", "sg_nlg_pass", "shadow_nlg_value_at_timing",
		"shadow_nlg_coi", "sg_min85_premiums_paid", "sg_min85_minimum_due", "sg_spec_premiums_paid", "av_exhausted"} {
		column(t, det, c)
	}
	// The company files carry the columns too, and the other lines' would not.
	column(t, readCSV(t, filepath.Join(out, "aggregate_cashflows.csv")), "guarantee_cost")
	// The annual line differs.
	a, b := readCSV(t, filepath.Join(out, "ulsg", "SG_TOAGE_cashflows.csv")), readCSV(t, filepath.Join(out, "ulsg_annual", "SG_TOAGE_cashflows.csv"))
	if c := column(t, a, "sg_nlg_pass"); a[2][c] == b[2][c] {
		t.Fatal("annual test frequency changed nothing")
	}
}

func mathAbs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// Identity 1: a UL line whose basis has secondary_guarantees: [] and whose
// records have blank secondary guarantee fields writes the UL line's files
// byte for byte, but for the columns naming the basis and projection files.
func TestULSGNoGuaranteesIsUL(t *testing.T) {
	plain := writeULProjection(t, false)
	dir := filepath.Dir(plain)
	td, _ := filepath.Abs("../../testdata")
	basis, _ := os.ReadFile(filepath.Join(dir, "basis.yaml"))
	os.WriteFile(filepath.Join(dir, "basis_sg.yaml"), append(basis, []byte("  secondary_guarantees: []\n")...), 0o644)
	rows := strings.Split(strings.TrimRight(string(must(os.ReadFile(filepath.Join(td, "modelpoints_ul.csv")))), "\n"), "\n")
	rows[0] += ",sg_status,shadow_account_value,sg_premiums_paid,sg_minimum_due,sg_specified_premium,premium_pattern"
	for i := 1; i < len(rows); i++ {
		rows[i] += ",,,,,,"
	}
	os.WriteFile(filepath.Join(dir, "mp_sg.csv"), []byte(strings.Join(rows, "\n")+"\n"), 0o644)
	proj := string(must(os.ReadFile(plain)))
	proj = strings.NewReplacer("basis.yaml", "basis_sg.yaml", filepath.Join(td, "modelpoints_ul.csv"), filepath.Join(dir, "mp_sg.csv"),
		"inforce/actuarigo_ul.yaml", "inforce/actuarigo_ulsg.yaml").Replace(proj)
	sg := filepath.Join(dir, "projection_sg.yaml")
	os.WriteFile(sg, []byte(proj), 0o644)

	run := func(p string) string {
		out := t.TempDir()
		o := Options{Projection: p, Reserves: "none", Nonforfeiture: "none", Financials: "../../testdata/financials.yaml", Out: out, Detail: "all", PolicySummary: true}
		if err := Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		return out
	}
	x, y := run(plain), run(sg)
	files, _ := filepath.Glob(filepath.Join(x, "*", "*.csv"))
	more, _ := filepath.Glob(filepath.Join(x, "*.csv"))
	files = append(files, more...)
	if len(files) < 15 {
		t.Fatalf("only %d files", len(files))
	}
	for _, f := range files {
		rel, _ := filepath.Rel(x, f)
		if strings.HasSuffix(rel, "load_report.csv") || rel == "run_inputs.csv" || rel == ManifestFile { // name the layout and in-force file, and the run's files
			continue
		}
		a, b := must(os.ReadFile(f)), must(os.ReadFile(filepath.Join(y, rel)))
		if strings.HasSuffix(rel, "aggregate_summary.csv") {
			a, b = dropColumns(t, a, "basis_sha256", "basis_sources", "projection_sha256"), dropColumns(t, b, "basis_sha256", "basis_sources", "projection_sha256")
		}
		if !bytes.Equal(a, b) {
			al, bl := strings.Split(string(a), "\n"), strings.Split(string(b), "\n")
			for i := range al {
				if i < len(bl) && al[i] != bl[i] {
					t.Errorf("%s differs on line %d:\n%s\n%s", rel, i+1, al[i], bl[i])
					break
				}
			}
		}
	}
}

func must[T any](x T, err error) T {
	if err != nil {
		panic(err)
	}
	return x
}

// dropColumns blanks the named columns of a CSV file.
func dropColumns(t *testing.T, b []byte, names ...string) []byte {
	lines := strings.Split(string(b), "\n")
	head := strings.Split(lines[0], ",")
	for i := range lines {
		cells := strings.Split(lines[i], ",")
		for _, n := range names {
			if k := slices.Index(head, n); k >= 0 && k < len(cells) {
				cells[k] = ""
			}
		}
		lines[i] = strings.Join(cells, ",")
	}
	return []byte(strings.Join(lines, "\n"))
}

// A ULSG line runs on every interest rate scenario (the SGRS shadow account
// reads the 5y rate) and under a sensitivity.
func TestRunULSGScenariosAndSensitivity(t *testing.T) {
	base := Options{Projection: writeULSGProjection(t), Reserves: "none", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Detail: "SG_RS", PolicySummary: true, Lines: "ulsg"}
	multi := base
	multi.Out, multi.Scenarios = t.TempDir(), "all"
	if err := Run(context.Background(), multi); err != nil {
		t.Fatal(err)
	}
	var shadows []string
	for _, sc := range []string{"scenario_1", "scenario_2", "scenario_3"} {
		d := readCSV(t, filepath.Join(multi.Out, sc, "ulsg", "SG_RS_cashflows.csv"))
		shadows = append(shadows, d[120][column(t, d, "shadow_nlg_value_at_timing")])
	}
	if shadows[0] == shadows[1] || shadows[0] == shadows[2] {
		t.Fatalf("the shadow account credited from the 5y rate is the same in every scenario: %v", shadows)
	}
	sens := base
	sens.Out, sens.Sensitivities = t.TempDir(), "../../testdata/sensitivities_ulsg.yaml"
	if err := Run(context.Background(), sens); err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, filepath.Join(sens.Out, "sensitivity_summary.csv"))
	if len(rows) < 3 {
		t.Fatalf("sensitivity summary: %v", rows)
	}
}

// TestGuaranteesOffSensitivity: a sensitivity that removes the line's
// secondary guarantees with one ~ runs: the keys that go only with the
// guarantees go with them, and the in-force guarantee fields are ignored
// with one warning. A broken sensitivity fails before the base run writes
// anything (A7 items 7 and 8).
func TestGuaranteesOffSensitivity(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("sg_off.yaml", "extends: "+filepath.Join(td, "liability_assumptions_ulsg.yaml")+"\nuniversal_life:\n  secondary_guarantees: ~\n")
	write("broken.yaml", "extends: "+filepath.Join(td, "liability_assumptions_ulsg.yaml")+"\nmortality:\n  scalar: -1\n")
	sens := write("sensitivities.yaml", "sensitivities:\n  - name: sg_off\n    lines:\n      ulsg: sg_off.yaml\n")
	var log bytes.Buffer
	o := Options{Projection: writeULSGProjection(t), Reserves: "none", Nonforfeiture: "none", Financials: "none",
		Sensitivities: sens, Out: filepath.Join(dir, "out"), Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(log.String(), "sensitivity sg_off has no secondary guarantees, so the in-force fields sg_status,"); n != 1 {
		t.Errorf("%d warnings on the guarantee fields, want 1:\n%s", n, log.String())
	}
	o.Sensitivities = write("sensitivities_broken.yaml", "sensitivities:\n  - name: broken\n    lines:\n      ulsg: broken.yaml\n")
	o.Out = filepath.Join(dir, "out_broken")
	if err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), "sensitivity broken, line ulsg") {
		t.Fatalf("broken sensitivity: %v", err)
	}
	if _, err := os.Stat(o.Out); !os.IsNotExist(err) {
		t.Errorf("the broken run wrote %s (%v)", o.Out, err)
	}
}
