package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/financials"
)

// sameOutputs reports every file that is in one tree and not the other or
// whose bytes differ, but for the files skip names (relative paths) and
// with each of the projection files projs' path and SHA-256 read as the
// same (the provenance columns name the projection file).
func sameOutputs(t *testing.T, a, b string, skip func(rel string) bool, projs ...string) {
	t.Helper()
	files := func(root string) map[string][]byte {
		out := map[string][]byte{}
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			if filepath.Base(rel) == "run_inputs.csv" || filepath.Base(rel) == ManifestFile { // which files each run read
				return nil
			}
			if skip == nil || !skip(rel) {
				x, _ := os.ReadFile(p)
				for _, pr := range projs {
					raw, _ := os.ReadFile(pr)
					sum := sha256.Sum256(raw)
					x = bytes.ReplaceAll(x, []byte(hex.EncodeToString(sum[:])), []byte("(projection sha256)"))
					x = bytes.ReplaceAll(x, []byte(pr), []byte("(projection)"))
				}
				out[rel] = x
			}
			return nil
		})
		return out
	}
	fa, fb := files(a), files(b)
	if len(fa) < 2 {
		t.Fatalf("%d files in %s", len(fa), a)
	}
	for rel, x := range fa {
		y, ok := fb[rel]
		if !ok {
			t.Errorf("%s: only in the first run", rel)
			continue
		}
		if !bytes.Equal(x, y) {
			xl, yl := strings.Split(string(x), "\n"), strings.Split(string(y), "\n")
			for i := range min(len(xl), len(yl)) {
				if xl[i] != yl[i] {
					t.Errorf("%s differs at line %d:\n%.300s\n%.300s", rel, i+1, xl[i], yl[i])
					break
				}
			}
		}
	}
	for rel := range fb {
		if _, ok := fa[rel]; !ok {
			t.Errorf("%s: only in the second run", rel)
		}
	}
}

// salesRun runs a new business projection as tools/run_outputs.sh does, with
// statements, every scenario and the sales-down sensitivities, and returns
// the output folder and the run log.
func salesRun(t *testing.T, proj string, extra func(*Options)) (string, string) {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	out := t.TempDir()
	var log strings.Builder
	o := Options{Projection: filepath.Join(td, proj), Reserves: td + "/reserves/reserves.yaml", Nonforfeiture: td + "/nonforfeiture/preneed_us_snfl.yaml",
		Financials: td + "/financials.yaml", Scenarios: "all", Sensitivities: td + "/sensitivities_nb.yaml", Detail: "3_202703",
		Workers: 1, Out: out, Log: &log}
	if extra != nil {
		extra(&o)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatalf("%s: %v\n%s", proj, err, log.String())
	}
	return out, log.String()
}

// The old form (new_business on an in-force line) and the same plans
// written as linked new-sales lines run to the same outputs, file for file.
func TestLinkedLinesEqualOldForm(t *testing.T) {
	old, oldLog := salesRun(t, "projection_nb.yaml", nil)
	linked, linkedLog := salesRun(t, "projection_nb_linked.yaml", nil)
	td, _ := filepath.Abs("../../testdata")
	sameOutputs(t, old, linked, nil, td+"/projection_nb.yaml", td+"/projection_nb_linked.yaml")
	for _, l := range []string{"preneed", "term_re", "fda_3"} {
		if !strings.Contains(oldLog, "warning     "+l+": new_business on an in-force line is the old form; it runs as the linked new-sales line "+l+"_nb") {
			t.Errorf("old form: no note for %s", l)
		}
	}
	if strings.Contains(linkedLog, "old form") {
		t.Errorf("the new form is noted as the old")
	}
	if !strings.Contains(linkedLog, "new sales of fda_3") {
		t.Errorf("the linked line's header does not name its parent")
	}
}

// writeSalesProjection writes a projection YAML of the given lines (each an
// entry's keys, two-space indented under its dash) to dir.
func writeSalesProjection(t *testing.T, dir, name, lines string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n" + lines
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// fdaLine is the shipped FDA in-force line's keys, named name, on
// assumptions a, with new_business plan when plan is not "".
func fdaLine(td, name, a, plan string) string {
	s := "  - name: " + name + "\n    product: fda\n    inforce: " + td + "/modelpoints_fda.csv\n    inforce_layout: " + td + "/inforce/actuarigo_fda.yaml\n    assumptions: " + a + "\n"
	if plan != "" {
		s += "    new_business: " + plan + "\n"
	}
	return s
}

func runQuiet(t *testing.T, proj, lines string) (string, string) {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	out := t.TempDir()
	var log strings.Builder
	o := Options{Projection: proj, Reserves: td + "/reserves/reserves.yaml", Nonforfeiture: "none", Financials: "none", Lines: lines, Workers: 1, Out: out, Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	return out, log.String()
}

// A linked line whose assumptions extend its parent's and set a higher
// crediting rate: the parent's outputs are those of a run without the
// linked line, and the linked line's those of the old form's <line>_nb run
// on the parent's assumptions edited to that rate. The same plan on a
// new-sales-only line on the same assumptions gives the linked line's
// outputs. The selection: each line alone, and both, with the partial-run
// warning when one runs without the other.
func TestLinkedLineDifferences(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	own := filepath.Join(dir, "fda_new_sales.yaml")
	if err := os.WriteFile(own, []byte("extends: "+td+"/liability_assumptions_fda.yaml\naccount_value:\n  crediting:\n    issue: {rate: 0.0550}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	base := td + "/liability_assumptions_fda.yaml"
	plan := td + "/nb_fda.yaml"
	alone := writeSalesProjection(t, dir, "alone.yaml", fdaLine(td, "fda", base, ""))
	linked := writeSalesProjection(t, dir, "linked.yaml", fdaLine(td, "fda", base, "")+"  - name: fda_new_sales\n    new_sales_of: fda\n    new_business: "+plan+"\n    assumptions: "+own+"\n")
	oldForm := writeSalesProjection(t, dir, "old.yaml", fdaLine(td, "fda", own, plan))
	salesOnly := writeSalesProjection(t, dir, "sales_only.yaml", "  - name: spda\n    product: fda\n    new_business: "+plan+"\n    assumptions: "+own+"\n    inforce_layout: "+td+"/inforce/actuarigo_fda.yaml\n")
	projs := []string{alone, linked, oldForm, salesOnly}

	outAlone, _ := runQuiet(t, alone, "")
	outLinked, log := runQuiet(t, linked, "")
	outOld, _ := runQuiet(t, oldForm, "")
	outSales, _ := runQuiet(t, salesOnly, "")
	sameOutputs(t, filepath.Join(outAlone, "fda"), filepath.Join(outLinked, "fda"), nil, projs...)
	sameOutputs(t, filepath.Join(outOld, "fda_nb"), filepath.Join(outLinked, "fda_new_sales"), nil, projs...)
	sameOutputs(t, filepath.Join(outLinked, "fda_new_sales"), filepath.Join(outSales, "spda"), nil, projs...)
	if strings.Contains(log, "runs without") {
		t.Errorf("both lines run: %s", log)
	}
	// The higher rate moved the new sales: the linked line is not the
	// parent's new business on the parent's own assumptions.
	outBase, _ := runQuiet(t, writeSalesProjection(t, dir, "base.yaml", fdaLine(td, "fda", base, plan)), "")
	a, _ := os.ReadFile(filepath.Join(outBase, "fda_nb", "aggregate_summary.csv"))
	b, _ := os.ReadFile(filepath.Join(outLinked, "fda_new_sales", "aggregate_summary.csv"))
	if bytes.Equal(a, b) {
		t.Errorf("the linked line's own crediting rate changed nothing")
	}

	for _, c := range []struct{ lines, ran, warn string }{
		{"fda", "fda", "fda runs without fda_new_sales (its new sales)"},
		{"fda_new_sales", "fda_new_sales", "fda_new_sales runs without fda (its in-force)"},
		{"fda,fda_new_sales", "fda,fda_new_sales", ""},
	} {
		out, log := runQuiet(t, linked, c.lines)
		for _, l := range []string{"fda", "fda_new_sales"} {
			_, err := os.Stat(filepath.Join(out, l))
			if want := strings.Contains(","+c.ran+",", ","+l+","); want != (err == nil) {
				t.Errorf("-lines %s: %s run = %v", c.lines, l, err == nil)
			}
		}
		if c.warn != "" && strings.Count(log, "warning     "+c.warn+"\n") != 1 {
			t.Errorf("-lines %s: no warning %q in\n%s", c.lines, c.warn, log)
		}
		if c.warn == "" && strings.Contains(log, "runs without") {
			t.Errorf("-lines %s: warns", c.lines)
		}
	}
}

// cashflows is a line folder's aggregate_cashflows.csv.
func cashflows(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "aggregate_cashflows.csv"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A sensitivity's override of a parent reaches its linked lines: its own
// keys over the linked line's assumptions (the linked line's own crediting
// rate kept, a key both set the stress's); a sensitivity naming the linked
// line uses its own entry alone; a plan override on a new-sales-only line
// works.
func TestSensitivitiesReachLinkedLines(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	base := td + "/liability_assumptions_fda.yaml"
	plan := td + "/nb_fda.yaml"
	own := write("own.yaml", "extends: "+base+"\naccount_value:\n  crediting:\n    issue: {rate: 0.0550}\n")
	lapse := "lapse:\n  scalar:\n    - {value: 1.50}\n"
	write("parent_lapse.yaml", "extends: "+base+"\n"+lapse)
	write("parent_rate.yaml", "extends: "+base+"\naccount_value:\n  crediting:\n    issue: {rate: 0.0600}\n")
	write("linked_own.yaml", "extends: "+own+"\nmortality:\n  scalar: 1.10\n")
	sens := write("sens.yaml", "sensitivities:\n"+
		"  - name: lapse_up\n    lines:\n      fda: parent_lapse.yaml\n"+
		"  - name: rate_up\n    lines:\n      fda: parent_rate.yaml\n"+
		"  - name: named\n    lines:\n      fda: parent_lapse.yaml\n      fda_new_sales: linked_own.yaml\n"+
		"  - name: plan_down\n    lines:\n      spda: {new_business: "+td+"/nb_fda_down_20.yaml}\n")
	proj := writeSalesProjection(t, dir, "p.yaml", fdaLine(td, "fda", base, "")+
		"  - name: fda_new_sales\n    new_sales_of: fda\n    new_business: "+plan+"\n    assumptions: "+own+"\n"+
		"  - name: spda\n    product: fda\n    new_business: "+plan+"\n    assumptions: "+base+"\n    inforce_layout: "+td+"/inforce/actuarigo_fda.yaml\n")
	out := t.TempDir()
	var log strings.Builder
	o := Options{Projection: proj, Reserves: td + "/reserves/reserves.yaml", Nonforfeiture: "none", Financials: "none", Sensitivities: sens, Workers: 1, Out: out, Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	// What each sensitivity's linked line must equal: a run of the linked
	// line on the merged assumptions written out.
	direct := func(name, body string) string {
		a := write(name+".yaml", body)
		p := writeSalesProjection(t, dir, name+"_p.yaml", fdaLine(td, "fda", base, "")+"  - name: fda_new_sales\n    new_sales_of: fda\n    new_business: "+plan+"\n    assumptions: "+a+"\n")
		d, _ := runQuiet(t, p, "fda_new_sales")
		return cashflows(t, filepath.Join(d, "fda_new_sales"))
	}
	sensDir := func(s, line string) string { return filepath.Join(out, "sensitivities", s, line) }
	if got, want := cashflows(t, sensDir("lapse_up", "fda_new_sales")), direct("lapse_own", "extends: "+own+"\n"+lapse); got != want {
		t.Errorf("lapse_up: the linked line is not on its own assumptions with the stressed lapse")
	}
	if cashflows(t, sensDir("lapse_up", "fda_new_sales")) == cashflows(t, filepath.Join(out, "fda_new_sales")) {
		t.Errorf("lapse_up did not change the linked line")
	}
	if got, want := cashflows(t, sensDir("rate_up", "fda_new_sales")), direct("rate_own", "extends: "+base+"\naccount_value:\n  crediting:\n    issue: {rate: 0.0600}\n"); got != want {
		t.Errorf("rate_up: a key both set does not take the stress's value")
	}
	if got, want := cashflows(t, sensDir("named", "fda_new_sales")), direct("named_own", "extends: "+own+"\nmortality:\n  scalar: 1.10\n"); got != want {
		t.Errorf("named: the linked line's own entry is not used alone")
	}
	if _, err := os.Stat(sensDir("lapse_up", "spda")); err == nil {
		t.Errorf("lapse_up re-projected the new-sales-only line, which is no linked line of fda")
	}
	if cashflows(t, sensDir("plan_down", "spda")) == cashflows(t, filepath.Join(out, "spda")) {
		t.Errorf("plan_down did not change the new-sales-only line")
	}
	if !strings.Contains(log.String(), "(its own keys: the override of fda)") {
		t.Errorf("the run log does not say the linked line takes its parent's override:\n%s", log.String())
	}
}

// runFin runs proj with the financials fin, every line.
func runFin(t *testing.T, proj, fin string) string {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	out := t.TempDir()
	var log strings.Builder
	o := Options{Projection: proj, Reserves: td + "/reserves/reserves.yaml", Nonforfeiture: "none", Financials: fin, Workers: 1, Out: out, Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	return out
}

// nier_by_line for the linked line only: the parent's statements are as
// without it, the linked line earns its own rate (month 1 in closed form:
// nothing in force at its start, so the month's net cash flow at its rate
// for 1 − τ of the month), and ALL's investment income is the two lines'
// each month. The map's load errors: a name not in the projection, and
// the key under an asset portfolio.
func TestNIERByLine(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	proj := writeSalesProjection(t, dir, "p.yaml", fdaLine(td, "fda", td+"/liability_assumptions_fda.yaml", "")+
		"  - name: fda_new_sales\n    new_sales_of: fda\n    new_business: "+td+"/nb_fda.yaml\n")
	own := filepath.Join(dir, "fin.yaml")
	const rate = 0.0525
	if err := os.WriteFile(own, []byte("extends: "+td+"/financials.yaml\nnier_by_line:\n  fda_new_sales: 0.0525\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	base, by := runFin(t, proj, td+"/financials.yaml"), runFin(t, proj, own)
	for _, f := range []string{"income_statement_monthly.csv", "income_statement_annual.csv", "balance_sheet_monthly.csv"} {
		a, _ := os.ReadFile(filepath.Join(base, "fda", f))
		b, _ := os.ReadFile(filepath.Join(by, "fda", f))
		if len(a) == 0 || !bytes.Equal(a, b) {
			t.Errorf("fda/%s moved with the linked line's own rate", f)
		}
	}
	is := readTable(t, filepath.Join(by, "income_statement_monthly.csv"))
	byGroup := map[string][][]string{}
	for _, r := range is.rows {
		g := r[is.head["group"]]
		byGroup[g] = append(byGroup[g], r)
	}
	r0 := byGroup["fda_new_sales"][0]
	flow := is.sum(t, r0, "+premiums", "-death_benefits", "-surrenders", "-expenses", "-commissions", "-annuity_payments", "-annuitization_benefits")
	want := flow * (math.Pow(1+rate, 0.5/12) - 1)
	if got := is.num(t, r0, "investment_income"); flow <= 0 || math.Abs(got-want) > 1e-6+1e-9*math.Abs(want) {
		t.Errorf("fda_new_sales month 1: investment income %v, want %v (net cash flow %v at %v)", got, want, flow, rate)
	}
	baseIS := readTable(t, filepath.Join(base, "income_statement_monthly.csv"))
	if baseIS.num(t, baseIS.rows[len(baseIS.rows)-1], "investment_income") == 0 {
		t.Fatal("no investment income")
	}
	for m, all := range byGroup["ALL"] {
		got, sum := is.num(t, all, "investment_income"), is.num(t, byGroup["fda"][m], "investment_income")+is.num(t, byGroup["fda_new_sales"][m], "investment_income")
		if math.Abs(got-sum) > 1.5e-6+1e-9*math.Abs(sum) { // three numbers written to 6 decimals
			t.Fatalf("ALL month %d: investment income %v, the lines' sum %v", m+1, got, sum)
		}
	}

	bad := filepath.Join(dir, "bad.yaml")
	os.WriteFile(bad, []byte("extends: "+td+"/financials.yaml\nnier_by_line:\n  nope: 0.05\n"), 0o644)
	if err := Check(Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: bad}); err == nil || !strings.Contains(err.Error(), "nier_by_line names nope, not a line of the projection") {
		t.Errorf("unknown line: err = %v", err)
	}
	pool := filepath.Join(dir, "pool.yaml")
	os.WriteFile(pool, []byte("investment_income: asset_portfolio\ninitial_surplus: 0\nnier_by_line:\n  fda_new_sales: 0.05\n"), 0o644)
	if _, err := financials.LoadConfig(pool); err == nil || !strings.Contains(err.Error(), "nier_by_line\" is for investment_income: nier: new money for new sales under an asset portfolio is a reinvestment strategy question") {
		t.Errorf("under an asset portfolio: err = %v", err)
	}
}
