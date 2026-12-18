package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// absProjection writes the test projection with every path absolute, the
// line's assumptions (name: file) swapped where given.
func absProjection(t *testing.T, swap map[string]string) string {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	body := mustReadFile(t, td+"/projection.yaml")
	for _, k := range []string{"modelpoints", "inforce/", "liability_", "fda_three", "reserves/", "reinsurance_", "interest_scenarios"} {
		body = strings.ReplaceAll(body, ": "+k, ": "+td+"/"+k)
	}
	for line, file := range swap {
		at := strings.Index(body, "- name: "+line+"\n")
		i := at + strings.Index(body[at:], "assumptions: ")
		j := i + strings.IndexByte(body[i:], '\n')
		body = body[:i] + "assumptions: " + file + body[j:]
	}
	p := filepath.Join(t.TempDir(), "projection.yaml")
	os.WriteFile(p, []byte(body), 0o644)
	return withFixtureScenarios(t, p)
}

// rowsWithout is a CSV's rows with the named columns blanked.
func rowsWithout(t *testing.T, path string, cols ...string) [][]string {
	t.Helper()
	rows := readCSV(t, path)
	for _, c := range cols {
		for i, h := range rows[0] {
			if h == c {
				for _, r := range rows {
					r[i] = ""
				}
			}
		}
	}
	return rows
}

// An all-lines file is a per-line override on every line, bit for bit: a
// sensitivity with one all-lines file has the results of one giving each
// line its own override file setting the same values. A key a line's
// product does not take is left out for it, with a warning.
func TestAllLinesSensitivity(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("sens/all_lapse_up_10.yaml", "format_version: 2\nlapse:\n  scalar: 1.10\npaid_up_lapse:\n  scalar: 1.10\n")
	write("sens/all_pul.yaml", "format_version: 2\npaid_up_lapse:\n  scalar: 1.10\n")
	each := "  - name: each\n    lines:\n"
	for line, file := range map[string]string{"preneed": "liability_assumptions.yaml", "whole_life": "liability_assumptions_wl.yaml",
		"term": "liability_assumptions_term.yaml", "preneed_re": "liability_assumptions.yaml", "fda_re": "fda_three_scenarios.yaml"} {
		body := "extends: " + td + "/" + file + "\nlapse:\n  scalar: 1.10\n"
		if line != "fda_re" {
			body += "paid_up_lapse:\n  scalar: 1.10\n"
		}
		write("sens/"+line+".yaml", body)
		each += "      " + line + ": sens/" + line + ".yaml\n"
	}
	write("sens/wl_own.yaml", "extends: "+td+"/liability_assumptions_wl.yaml\nlapse:\n  scalar: 0.80\n")
	write("sens/wl_alone.yaml", "extends: "+td+"/liability_assumptions_wl.yaml\nlapse:\n  scalar: 0.80\npaid_up_lapse:\n  scalar: 1.10\n")
	sens := write("sensitivities.yaml", "sensitivities:\n  - name: all\n    all_lines: sens/all_lapse_up_10.yaml\n"+each+
		"  - name: pul\n    all_lines: sens/all_pul.yaml\n"+
		"  - name: own\n    all_lines: sens/all_lapse_up_10.yaml\n    lines:\n      whole_life: sens/wl_own.yaml\n"+
		"  - name: alone\n    lines:\n      whole_life: sens/wl_alone.yaml\n")
	o := sensOptions(t)
	o.Projection, o.Sensitivities, o.LoadReport = withFixtureScenarios(t, absProjection(t, nil)), sens, true
	var log bytes.Buffer
	o.Log = &log
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	lines := []string{"preneed", "whole_life", "term", "preneed_re", "fda_re"}
	out := func(parts ...string) string { return filepath.Join(append([]string{o.Out}, parts...)...) }
	for _, l := range lines {
		for _, f := range []string{"aggregate_cashflows.csv", "policy_summary.csv"} {
			sameFile(t, out("sensitivities/each", l, f), out("sensitivities/all", l, f))
		}
	}
	for _, f := range []string{"aggregate_cashflows.csv", "income_statement_annual.csv", "balance_sheet_annual.csv"} {
		sameFile(t, out("sensitivities/each", f), out("sensitivities/all", f))
	}
	// The bases differ in name (each line's own +all), files and hash only.
	ignore := []string{"basis_name", "basis_sha256", "basis_sources", "basis_format_version"}
	if x, y := rowsWithout(t, out("sensitivities/each/aggregate_summary.csv"), ignore...), rowsWithout(t, out("sensitivities/all/aggregate_summary.csv"), ignore...); !reflect.DeepEqual(x, y) {
		for i := range x {
			if !reflect.DeepEqual(x[i], y[i]) {
				t.Errorf("aggregate_summary.csv differs beyond the basis\n%v\n%v\n%v", x[0], x[i], y[i])
			}
		}
	}
	if !strings.Contains(mustReadFile(t, out("sensitivities/all/aggregate_summary.csv")), "+all") {
		t.Error("the lines' basis names should end +all")
	}

	// The FDA takes no paid-up surrenders: pul leaves its key the base's
	// (VB01_3a), so it reuses the base's results (written into its folder
	// from the base's result, VB01_11a, with the load report's "not
	// applied" row) and the log says so.
	sameFile(t, out("fda_re/aggregate_cashflows.csv"), out("sensitivities/pul/fda_re/aggregate_cashflows.csv"))
	if r := mustReadFile(t, out("sensitivities/pul/fda_re/load_report.csv")); !strings.Contains(r, "warning,sensitivity,pul: not applied to fda_re (it does not take paid_up_lapse)") {
		t.Errorf("fda_re load report:\n%s", r)
	}
	for _, want := range []string{"pul: not applied to fda_re (it does not take paid_up_lapse)", "line        fda_re  reused\n", "line        whole_life  projected (overlay changed)\n"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the log should say %q:\n%s", want, log.String())
		}
	}

	// A line's own override wins over the all-lines file: own's whole life is
	// its override over the all-lines file (lapse 0.80, paid-up 1.10).
	for _, f := range []string{"aggregate_cashflows.csv", "policy_summary.csv"} {
		sameFile(t, out("sensitivities/alone/whole_life", f), out("sensitivities/own/whole_life", f))
	}

	sum := readCSV(t, out("sensitivity_summary.csv"))
	n := 0
	for _, r := range sum[1:] {
		if r[0] == "all" {
			n++
			if r[3] != "Y" {
				t.Errorf("all should re-project %s", r[2])
			}
		}
	}
	if n != len(lines)+1 {
		t.Errorf("%d rows for all, want one per line and ALL", n)
	}
}

// A non-neutral value of a line's own the all-lines file replaces is said,
// in the run log and by AllLinesEffects; a relative table path in the file
// is relative to it.
func TestAllLinesReplaced(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	term := filepath.Join(dir, "term_base.yaml")
	os.WriteFile(term, []byte("extends: "+td+"/liability_assumptions_term.yaml\nlapse:\n  scalar: 1.20\n"), 0o644)
	os.MkdirAll(filepath.Join(dir, "sens"), 0o755)
	// The preneed table, by a path relative to the all-lines file's folder.
	rel, _ := filepath.Rel(filepath.Join(dir, "sens"), filepath.Join(td, "tables/2015_preneed_basic_male_alb.csv"))
	os.WriteFile(filepath.Join(dir, "sens/all.yaml"), []byte("lapse:\n  scalar: 1.10\nmortality:\n  scalar: 1.00\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "sens/table.yaml"), []byte("mortality:\n  table: "+rel+"\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "sens.yaml"), []byte("sensitivities:\n  - name: lapse_up_10\n    all_lines: sens/all.yaml\n  - name: table\n    all_lines: sens/table.yaml\n"), 0o644)
	o := sensOptions(t)
	o.Projection, o.Sensitivities = withFixtureScenarios(t, absProjection(t, map[string]string{"term": term})), filepath.Join(dir, "sens.yaml")
	var log bytes.Buffer
	o.Log = &log
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	want := "lapse_up_10: term's lapse.scalar was 1.20 in its assumptions; this sensitivity sets 1.10"
	if !strings.Contains(log.String(), want) {
		t.Errorf("the log should say %q:\n%s", want, log.String())
	}
	if strings.Contains(log.String(), "preneed's mortality.scalar") || strings.Contains(log.String(), "preneed's lapse.scalar") {
		t.Errorf("only a non-neutral value is said to be replaced:\n%s", log.String())
	}
	if _, err := os.Stat(filepath.Join(o.Out, "sensitivities/table/preneed/aggregate_cashflows.csv")); err != nil {
		t.Errorf("the table sensitivity should run: %v", err)
	}

	effects, err := AllLinesEffects(filepath.Join(dir, "sens/all.yaml"), []projection.Line{
		{Name: "term", Product: projection.ProductTerm, Assumptions: term},
		{Name: "annuity", Product: projection.ProductSPIA, Assumptions: td + "/liability_assumptions_spia.yaml"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Term's mortality scalar varies by issue age.
	if got := effects[0].Replaced; !reflect.DeepEqual(got, []ReplacedValue{{Key: "lapse.scalar", Was: "1.20", Sets: "1.10"}, {Key: "mortality.scalar", Was: "varying by policy", Sets: "1.00"}}) {
		t.Errorf("term replaced %v", got)
	}
	if got := effects[1].NotApplied; !reflect.DeepEqual(got, []string{"lapse"}) {
		t.Errorf("spia not applied %v", got)
	}
}

// An all-lines file names no base and no basis, has only liability
// assumption keys, and each is taken by some line of the run.
func TestAllLinesErrors(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	for _, c := range []struct{ file, want string }{
		{"extends: " + td + "/liability_assumptions.yaml\nlapse:\n  scalar: 1.1\n", "extends is not allowed in an all-lines file"},
		{"basis_name: x\nlapse:\n  scalar: 1.1\n", "basis_name is not allowed in an all-lines file"},
		{"bogus: 1\n", "bogus"},
		{"universal_life:\n  coi:\n    scalar: 1.1\n", "no line in this run takes universal_life.coi.scalar"},
	} {
		os.WriteFile(filepath.Join(dir, "all.yaml"), []byte(c.file), 0o644)
		p := filepath.Join(dir, "sens.yaml")
		os.WriteFile(p, []byte("sensitivities:\n  - name: a\n    all_lines: all.yaml\n"), 0o644)
		o := sensOptions(t)
		o.Sensitivities = p
		if err := Check(o); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v, want %q\n%s", err, c.want, c.file)
		}
	}
}

// An all-lines operator scales each line's own value: lapse.scalar
// {times: 1.1} over a line whose own scalar is 1.20 (term) and lines that
// leave it at its default 1 gives each line's results on its own scalar ×
// 1.1, bit for bit as an override setting that number. The summary's labels
// are those of any all-lines sensitivity; the run log says what each
// operator resolved to.
func TestAllLinesOperator(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	term := write("term_base.yaml", "extends: "+td+"/liability_assumptions_term.yaml\nlapse:\n  scalar: 1.20\n")
	write("sens/all_lapse_x.yaml", "format_version: 2\nlapse:\n  scalar: {times: 1.1}\n")
	own, times := 1.2, 1.1
	each := "  - name: each\n    lines:\n"
	for line, file := range map[string]string{"preneed": td + "/liability_assumptions.yaml", "whole_life": td + "/liability_assumptions_wl.yaml",
		"term": term, "preneed_re": td + "/liability_assumptions.yaml", "fda_re": td + "/fda_three_scenarios.yaml"} {
		scalar := "1.1"
		if line == "term" {
			scalar = yamlx.FormatNumber(own * times)
		}
		write("sens/"+line+".yaml", "extends: "+file+"\nlapse:\n  scalar: "+scalar+"\n")
		each += "      " + line + ": sens/" + line + ".yaml\n"
	}
	sens := write("sensitivities.yaml", "sensitivities:\n  - name: ops\n    all_lines: sens/all_lapse_x.yaml\n"+each)
	o := sensOptions(t)
	o.Projection, o.Sensitivities = withFixtureScenarios(t, absProjection(t, map[string]string{"term": term})), sens
	var log bytes.Buffer
	o.Log = &log
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	out := func(parts ...string) string { return filepath.Join(append([]string{o.Out}, parts...)...) }
	for _, l := range []string{"preneed", "whole_life", "term", "preneed_re", "fda_re"} {
		for _, f := range []string{"aggregate_cashflows.csv", "policy_summary.csv"} {
			sameFile(t, out("sensitivities/each", l, f), out("sensitivities/ops", l, f))
		}
	}
	for _, want := range []string{
		"operators   term  lapse.scalar 1.20 × 1.1 = " + yamlx.FormatNumber(own*times),
		"operators   preneed  lapse.scalar 1 × 1.1 = 1.1 (the default; the base does not set it)",
		"ops: term's lapse.scalar was 1.20 in its assumptions; this sensitivity makes it " + yamlx.FormatNumber(own*times),
	} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the log should say %q:\n%s", want, log.String())
		}
	}
	sum := readCSV(t, out("sensitivity_summary.csv"))
	if !reflect.DeepEqual(sum[0][:6], []string{"sensitivity", "scenario", "line", "reprojected", "extends_line_base", "basis_name"}) {
		t.Errorf("summary header %v", sum[0][:6])
	}
	for _, r := range sum[1:] {
		if r[0] == "ops" && r[2] == "term" && (r[3] != "Y" || r[4] != "" || !strings.HasSuffix(r[5], "+ops")) {
			t.Errorf("ops term row labels %v", r[:6])
		}
	}

	effects, err := AllLinesEffects(filepath.Join(dir, "sens/all_lapse_x.yaml"), []projection.Line{
		{Name: "term", Product: projection.ProductTerm, Assumptions: term},
		{Name: "preneed", Product: projection.ProductPreneed, Assumptions: td + "/liability_assumptions.yaml"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := effects[0].Replaced; len(got) != 1 || got[0].Was != "1.20" || got[0].Op != "× 1.1" || got[0].Result != yamlx.FormatNumber(own*times) {
		t.Errorf("term %+v", got)
	}
	if got := effects[1].Replaced; len(got) != 1 || got[0].Was != "its default" || got[0].Result != "its default × 1.1" {
		t.Errorf("preneed %+v", got)
	}
}
