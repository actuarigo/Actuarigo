//go:build audit

package runner

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type ivProbe struct {
	line, product, inforce, layout, basis, id string
	change                                    map[string]string
}

func ivRead(t *testing.T, p string) []byte {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func ivWrite(t *testing.T, p string, b []byte) {
	t.Helper()
	if e := os.WriteFile(p, b, 0600); e != nil {
		t.Fatal(e)
	}
}
func ivCSV(t *testing.T, p string) [][]string {
	t.Helper()
	a, e := csv.NewReader(bytes.NewReader(ivRead(t, p))).ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	return a
}
func ivNumber(t *testing.T, p, key string, i int) float64 {
	t.Helper()
	a := ivCSV(t, p)
	for j, k := range a[0] {
		if k == key {
			v, e := strconv.ParseFloat(a[i][j], 64)
			if e != nil {
				t.Fatal(e)
			}
			return v
		}
	}
	t.Fatalf("no %s column in %s", key, p)
	return 0
}
func ivScenario(t *testing.T) string {
	t.Helper()
	p, e := filepath.Abs("../../examples/starter/model/config/scenarios/interest_scenarios.yaml")
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func ivRun(t *testing.T, root string, c ivProbe, extras string, pre func(*Options, string)) (string, string, error) {
	t.Helper()
	root, e := filepath.Abs(root)
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	rows := ivCSV(t, filepath.Join(root, c.inforce))
	var row []string
	for _, r := range rows[1:] {
		if r[0] == c.id {
			row = r
			break
		}
	}
	if row == nil {
		t.Fatalf("no %s", c.id)
	}
	for k, v := range c.change {
		found := false
		for i, h := range rows[0] {
			if h == k {
				row[i], found = v, true
				break
			}
		}
		if !found {
			t.Fatalf("no %s", k)
		}
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.WriteAll([][]string{rows[0], row})
	if e := w.Error(); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(dir, "inforce.csv")
	ivWrite(t, p, b.Bytes())
	proj := filepath.Join(dir, "projection.yaml")
	settings := fmt.Sprintf("valuation_date: 2025-12-31\nhorizon_years: 3\ntime_step: monthly\ncash_flow_timing: 0.5\nscenarios: {interest: %s, run: 1}\nlines_of_business:\n  - name: %s\n    product: %s\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n%s", ivScenario(t), c.line, c.product, p, filepath.Join(root, c.layout), filepath.Join(root, c.basis), extras)
	ivWrite(t, proj, []byte(settings))
	var log bytes.Buffer
	opts := Options{Projection: proj, Financials: "none", Nonforfeiture: "none", Out: filepath.Join(dir, "out"), Seriatim: true, Detail: c.id, Log: &log, LoadReport: true, PolicySummary: true}
	if pre != nil {
		pre(&opts, p)
	}
	e = Run(context.Background(), opts)
	return filepath.Join(opts.Out, c.line), log.String(), e
}

const ivStarter = "../../examples/starter/model/config"

var ivTerm = ivProbe{"us_term", "term", "inforce/us_term.csv", "inforce/term_layout.yaml", "assumptions/term.yaml", "T0000000", nil}
var ivSPIA = ivProbe{"bm_spia", "spia", "inforce/bermuda_spia.csv", "inforce/payout_annuity_layout.yaml", "assumptions/payout_annuity.yaml", "S0000000", nil}

func TestAuditIVA9CertainPeriodOverflow(t *testing.T) {
	c := ivSPIA
	c.change = map[string]string{"annuity_form": "certain", "certain_years": "10"}
	p, _, e := ivRun(t, ivStarter, c, "", nil)
	if e != nil {
		t.Fatal(e)
	}
	good := ivNumber(t, filepath.Join(p, "policy_summary.csv"), "pv_annuity_payments", 1)
	c.change["certain_years"] = "1537228672809129306"
	p, _, e = ivRun(t, ivStarter, c, "", nil)
	if e != nil && strings.Contains(e.Error(), "certain_years") {
		return
	}
	if e != nil {
		t.Fatal(e)
	}
	got := ivNumber(t, filepath.Join(p, "policy_summary.csv"), "pv_annuity_payments", 1)
	t.Fatalf("expected a certain_years diagnostic, got PV %.2f against 10-year control %.2f", got, good)
}

func TestAuditIVC2RecaptureBeforeEffective(t *testing.T) {
	path, _ := filepath.Abs(ivStarter + "/reinsurance")
	treaty := strings.ReplaceAll(string(ivRead(t, filepath.Join(path, "term_yrt.yaml"))), "table: yrt_rates.csv", "table: "+filepath.Join(path, "yrt_rates.csv"))
	treaty = strings.Replace(treaty, "    form: yrt\n", "    form: yrt\n    effective: 2027-01-01\n", 1)
	p := filepath.Join(t.TempDir(), "treaty.yaml")
	ivWrite(t, p, []byte(treaty))
	line := "    reinsurance: " + p + "\n"
	d, _, e := ivRun(t, ivStarter, ivTerm, line, nil)
	if e != nil {
		t.Fatal(e)
	}
	good := ivNumber(t, filepath.Join(d, "reinsurance_cashflows.csv"), "yrt_premiums", 13)
	ivWrite(t, p, []byte(strings.Replace(treaty, "    form: yrt\n", "    form: yrt\n    recapture_date: 2026-12-31\n", 1)))
	d, _, e = ivRun(t, ivStarter, ivTerm, line, nil)
	if e != nil && strings.Contains(e.Error(), "yrt_above_200k") {
		return
	}
	if e != nil {
		t.Fatal(e)
	}
	got := ivNumber(t, filepath.Join(d, "reinsurance_cashflows.csv"), "yrt_premiums", 13)
	t.Fatalf("expected treaty date refusal, month 13 YRT premium %.6f vs %.6f", got, good)
}

func TestAuditIVB8EmptyInforceDiagnostic(t *testing.T) {
	_, _, e := ivRun(t, ivStarter, ivTerm, "", func(_ *Options, p string) { ivWrite(t, p, nil) })
	if e == nil || !strings.Contains(strings.ToLower(strings.SplitN(e.Error(), "in-force file:", 2)[len(strings.SplitN(e.Error(), "in-force file:", 2))-1]), "empty") || !strings.Contains(strings.ToLower(e.Error()), "header") {
		t.Fatalf("expected empty file and missing header, got %v", e)
	}
}

func TestAuditIVC5UnlabeledTrailingCell(t *testing.T) {
	a, _, e := ivRun(t, ivStarter, ivTerm, "", nil)
	if e != nil {
		t.Fatal(e)
	}
	b, _, e := ivRun(t, ivStarter, ivTerm, "", func(_ *Options, p string) {
		data := ivRead(t, p)
		ivWrite(t, p, []byte(strings.TrimSpace(string(data))+",6\n"))
	})
	if e != nil {
		t.Fatal(e)
	}
	for _, f := range []string{"aggregate_cashflows.csv", "policy_summary.csv"} {
		if !bytes.Equal(ivRead(t, filepath.Join(a, f)), ivRead(t, filepath.Join(b, f))) {
			t.Fatalf("%s changed", f)
		}
	}
}

func TestAuditIVC7SavedNegativeWorkers(t *testing.T) {
	_, _, e := ivRun(t, ivStarter, ivTerm, "", func(o *Options, p string) {
		dir := filepath.Dir(p)
		run := filepath.Join(dir, "run.yaml")
		ivWrite(t, run, []byte("projection: projection.yaml\nworkers: -2\n"))
		f, err := LoadRunFile(run)
		if err != nil {
			if strings.Contains(err.Error(), "workers") {
				t.Skip("already refused at load", err)
			}
			t.Fatal(err)
		}
		o.Workers = f.Workers
	})
	if e == nil || !strings.Contains(e.Error(), "workers") {
		t.Fatalf("expected negative workers diagnostic from saved run, got %v", e)
	}
}

// IV A6/C3 and D06 use the exact one-row GLWB reporting fixture,
// without the linked reserve basis, to isolate projection flows.
func ivGLWB(t *testing.T, id, origin, years, amount string) (string, string, error) {
	t.Helper()
	src, _ := filepath.Abs("../../testdata/us_stat")
	d := t.TempDir()
	lines := strings.Split(strings.TrimSuffix(string(ivRead(t, filepath.Join(src, "glwb/glwb.csv"))), "\n"), "\n")
	for i := range lines {
		if i == 0 {
			lines[i] += ",glwb_roll_up_years"
		} else {
			lines[i] += "," + years
		}
	}
	ivWrite(t, filepath.Join(d, "glwb.csv"), []byte(strings.Join(lines, "\n")+"\n"))
	layout := append(ivRead(t, filepath.Join(src, "glwb/glwb_layout.yaml")), []byte("\n  glwb_roll_up_years: {column: glwb_roll_up_years}\n")...)
	ivWrite(t, filepath.Join(d, "glwb_layout.yaml"), layout)
	basis := strings.Replace(string(ivRead(t, filepath.Join(src, "glwb/glwb_fda.yaml"))), "extends: ../d1_fda.yaml", "extends: "+filepath.Join(src, "d1_fda.yaml"), 1)
	basis = strings.Replace(basis, "from: issue", "from: "+origin, 1)
	ivWrite(t, filepath.Join(d, "glwb_fda.yaml"), []byte(basis))
	ch := map[string]string{}
	if amount != "" {
		ch["glwb_guaranteed_amount"] = amount
	}
	c := ivProbe{"us_glwb", "fda", "glwb.csv", "glwb_layout.yaml", "glwb_fda.yaml", id, ch}
	return ivRun(t, d, c, "", func(o *Options, _ string) {
		p := o.Projection
		data := strings.Replace(string(ivRead(t, p)), "2025-12-31\nhorizon_years: 3", "2026-01-31\nhorizon_years: 2", 1)
		ivWrite(t, p, []byte(data))
	})
}
func TestAuditIVA6OpeningGLWBAmount(t *testing.T) {
	const id = "GLWB_STARTED_M70"
	p, _, e := ivGLWB(t, id, "issue", "0", "")
	if e != nil {
		t.Fatal(e)
	}
	good := ivNumber(t, filepath.Join(p, id+"_cashflows.csv"), "glwb_payments", 1)
	p, log, e := ivGLWB(t, id, "issue", "0", "15000000")
	if e != nil && strings.Contains(e.Error(), "glwb_guaranteed_amount") {
		return
	}
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(log, "glwb_guaranteed_amount") {
		return
	}
	got := ivNumber(t, filepath.Join(p, id+"_cashflows.csv"), "glwb_payments", 1)
	t.Fatalf("no opening amount reconciliation diagnostic: month-one insurer payments %.2f vs %.2f", got, good)
}
func TestAuditIVC3ElapsedGLWBRollUp(t *testing.T) {
	const id = "GLWB_ROLLUP_F58"
	value := func(origin, years string) (float64, string, error) {
		p, l, e := ivGLWB(t, id, origin, years, "")
		if e != nil {
			return 0, l, e
		}
		return ivNumber(t, filepath.Join(p, id+"_cashflows.csv"), "glwb_benefit_base", 24), l, nil
	}
	good, _, e := value("valuation", "0")
	if e != nil {
		t.Fatal(e)
	}
	max, _, e := value("valuation", "10")
	if e != nil {
		t.Fatal(e)
	}
	got, log, e := value("valuation", "999")
	if e != nil && strings.Contains(e.Error(), "glwb_roll_up_years") {
		return
	}
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(log, "glwb_roll_up_years") {
		return
	}
	t.Fatalf("no elapsed-years diagnostic: month 24 base %.2f vs %.2f (ten years used) and %.2f (zero)", got, max, good)
}

// D06 (group 233): an issue-based roll-up reads the policy years, not the
// record's count of completed increases, and the results are the same with
// or without it; the run log says the count was not read.
func TestAuditD06IssueGLWBIgnoredCountNoted(t *testing.T) {
	const id = "GLWB_ROLLUP_F58"
	p0, log0, e := ivGLWB(t, id, "issue", "0", "")
	if e != nil {
		t.Fatal(e)
	}
	p3, log3, e := ivGLWB(t, id, "issue", "3", "")
	if e != nil {
		t.Fatal(e)
	}
	b0 := ivNumber(t, filepath.Join(p0, id+"_cashflows.csv"), "glwb_benefit_base", 24)
	b3 := ivNumber(t, filepath.Join(p3, id+"_cashflows.csv"), "glwb_benefit_base", 24)
	if b0 != b3 {
		t.Fatalf("the issue-based roll-up read the count: month 24 base %.2f with 0, %.2f with 3", b0, b3)
	}
	if strings.Contains(log0, "glwb_roll_up_years") {
		t.Errorf("a record giving no count has the note:\n%s", log0)
	}
	if !strings.Contains(log3, "glwb_roll_up_years") || !strings.Contains(log3, "not read") {
		t.Fatalf("no note that the issue-based roll-up did not read glwb_roll_up_years 3; log:\n%s", log3)
	}
}
