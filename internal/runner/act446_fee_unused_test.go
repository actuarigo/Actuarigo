package runner

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// feeRuns runs the preneed block under a treaty file, on copies in a
// folder of its own.
type feeRuns struct{ root, td string }

func newFeeRuns(t *testing.T) feeRuns {
	t.Helper()
	root := copyTree(t)
	r := feeRuns{root, filepath.Join(root, "testdata")}
	// src_rate (0.01 to 0.04 by row) and src_year (2 to 4 by row).
	addColumns(t, r.td, "modelpoints.csv", "is_preneed.csv", "inforce/actuarigo_standard.yaml", "inforce/is_preneed.yaml")
	writeTo(t, filepath.Join(r.td, "fee_by_sex.csv"), "sex,value\nM,0.04\nF,0.06\n")
	return r
}

// run is the line's output folder and run log with treaty (its keys, indented) as its
// one treaty.
func (r feeRuns) run(t *testing.T, tag, treaty string) (out, log string, err error) {
	t.Helper()
	writeTo(t, filepath.Join(r.td, "fee_"+tag+"_re.yaml"), "format_version: 2\ntreaties:\n  - name: c\n"+treaty)
	proj := filepath.Join(r.td, "fee_"+tag+".yaml")
	writeTo(t, proj, "valuation_date: 2026-01-31\nhorizon_years: 20\ntime_step: monthly\nlines_of_business:\n"+
		"  - {name: pre, product: preneed, inforce: is_preneed.csv, inforce_layout: inforce/is_preneed.yaml, assumptions: liability_assumptions.yaml, reinsurance: fee_"+tag+"_re.yaml, reserve_method: pv_cash_flows}\n")
	out = filepath.Join(r.root, "out", tag)
	var b bytes.Buffer
	err = Run(context.Background(), Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Out: out, Detail: "all", PolicySummary: true, Workers: 2, Batch: 100, Log: &b})
	return out, b.String(), err
}

var feeForms = []struct{ name, keys string }{
	{"coinsurance", "    form: coinsurance\n    quota_share: 0.5\n    allowance_pct_of_premium_by_policy_year: [0.3, 0.05]\n"},
	{"modco", "    form: modco\n    quota_share: 0.5\n    allowance_pct_of_premium_by_policy_year: [0.3, 0.05]\n    modco_rate: {rate: 0.03}\n"},
	{"yrt", "    form: yrt\n    quota_share: 0.5\n    rates: {rate: 0.02}\n"},
}

// lineDiffers are the line's result files that differ between two runs, byte
// for byte: every policy's cash flows, the policy summary, the aggregates.
// aggregate_summary.csv is compared without its hashes and path of the input files.
func lineDiffers(t *testing.T, a, b string) []string {
	t.Helper()
	var out []string
	fs, _ := filepath.Glob(filepath.Join(a, "pre", "*"))
	gs, _ := filepath.Glob(filepath.Join(b, "pre", "*"))
	if len(fs) < 5 || len(fs) != len(gs) {
		t.Fatalf("%d and %d result files", len(fs), len(gs))
	}
	for _, f := range append(fs, filepath.Join(a, "aggregate_cashflows.csv")) {
		rel, _ := filepath.Rel(a, f)
		g := filepath.Join(b, rel)
		if filepath.Base(f) == "aggregate_summary.csv" {
			rows := func(path string) []map[string]string {
				rs := readRows(t, path)
				for _, r := range rs {
					maps.DeleteFunc(r, func(k, _ string) bool { return strings.HasSuffix(k, "_sha256") || k == "reinsurance_basis" })
				}
				return rs
			}
			if !slices.EqualFunc(rows(f), rows(g), maps.Equal[map[string]string, map[string]string]) {
				out = append(out, rel)
			}
			continue
		}
		x, err1 := os.ReadFile(f)
		y, err2 := os.ReadFile(g)
		if err1 != nil || err2 != nil {
			t.Fatal(err1, err2)
		}
		if !bytes.Equal(x, y) {
			out = append(out, rel)
		}
	}
	return out
}

// A treaty with a recapture fee and no recapture runs to the same results,
// byte for byte, as with no fee (ACT-446): each fee, from each source, on a
// treaty of each form. With a recapture the same fee moves them.
func TestRecaptureFeeUnusedMovesNothing(t *testing.T) {
	r := newFeeRuns(t)
	run := func(tag, keys string) (string, string) {
		out, log, err := r.run(t, tag, keys)
		if err != nil {
			t.Fatalf("%s: %v", tag, err)
		}
		return out, log
	}
	const unused = "treaty c: the recapture fee is not used"
	for _, f := range feeForms {
		none, log := run(f.name+"_none", f.keys)
		if strings.Contains(log, unused) {
			t.Errorf("%s, no fee: the run log says one is not used", f.name)
		}
		for key, amount := range map[string]string{"recapture_fee": "5", "recapture_fee_pct_of_ceded_reserve": "0.05"} {
			for source, v := range map[string]string{"typed": amount, "rules": "[{sex: female, value: " + amount + "}, {value: 0.01}]",
				"table": "{from_table: fee_by_sex.csv}", "column": "{from_inforce: src_rate}"} {
				tag := f.name + "_" + key + "_" + source
				out, log := run(tag, f.keys+"    "+key+": "+v+"\n")
				if d := lineDiffers(t, none, out); len(d) > 0 {
					t.Errorf("%s: not the results with no fee: %v", tag, d)
				}
				if strings.Count(log, unused) != 1 {
					t.Errorf("%s: the run log does not say once the fee is not used:\n%s", tag, log)
				}
			}
		}
		const year = "    recapture_after_policy_year: 9\n"
		a, _ := run(f.name+"_year", f.keys+year)
		b, log := run(f.name+"_year_fee", f.keys+year+"    recapture_fee: 5\n")
		if len(lineDiffers(t, a, b)) == 0 {
			t.Errorf("%s: with a recapture, the fee moves nothing: the case shows nothing", f.name)
		}
		if strings.Contains(log, unused) {
			t.Errorf("%s: with a recapture, the run log says the fee is not used", f.name)
		}
		// A share of the ceded reserve: YRT cedes none, so the fee is 0 (the
		// treaty page says it is not used).
		c, _ := run(f.name+"_year_pct", f.keys+year+"    recapture_fee_pct_of_ceded_reserve: 0.05\n")
		var paid float64
		for _, m := range readRows(t, filepath.Join(c, "pre", "reinsurance_cashflows.csv")) {
			x, err := strconv.ParseFloat(m["recapture_payment"], 64)
			if err != nil {
				t.Fatal(err)
			}
			paid += math.Abs(x)
		}
		if (paid == 0) != (f.name == "yrt") {
			t.Errorf("%s: with a recapture, a fee as a share of the ceded reserve: payments of %v", f.name, paid)
		}
	}
}

// A recapture year that some policies have not (no rule value, no row of
// the table) beside a fee: they run as with neither, and the run log says
// how many. A blank cell of an in-force column with no default stops the
// run at its record, with a fee or without.
func TestRecaptureFeeUnusedForSomePolicies(t *testing.T) {
	r := newFeeRuns(t)
	writeTo(t, filepath.Join(r.td, "year_by_sex.csv"), "sex,value\nM,9\n")
	rows := readRows(t, filepath.Join(r.td, "is_preneed.csv"))
	women := 0
	for _, row := range rows {
		if row["sex"] == "F" {
			women++
		}
	}
	keys := feeForms[0].keys
	none, _, err := r.run(t, "neither", keys)
	if err != nil {
		t.Fatal(err)
	}
	for tag, year := range map[string]string{"table": "{from_table: year_by_sex.csv}", "rules": "[{sex: male, value: 9}, {}]"} {
		out, log, err := r.run(t, tag, keys+"    recapture_after_policy_year: "+year+"\n    recapture_fee: 5\n")
		if err != nil {
			t.Fatalf("%s: %v", tag, err)
		}
		want := fmt.Sprintf("treaty c: %d records have a recapture fee and no recapture: the fee is not used for them", women)
		if women < 2 || strings.Count(log, want) != 1 {
			t.Errorf("%s: the run log has not once %q:\n%s", tag, want, log)
		}
		sum := func(out, id string) map[string]string {
			for _, x := range readRows(t, filepath.Join(out, "pre", "policy_summary.csv")) {
				if x["id"] == id {
					return x
				}
			}
			t.Fatalf("no policy %s", id)
			return nil
		}
		moved := false
		for _, row := range rows {
			if same := maps.Equal(sum(out, row["id"]), sum(none, row["id"])); row["sex"] == "F" && !same {
				t.Errorf("%s: %s has no recapture, and its results are not those with neither", tag, row["id"])
			} else if row["sex"] != "F" && !same {
				moved = true
			}
		}
		if !moved {
			t.Errorf("%s: no recaptured policy moved: the case shows nothing", tag)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(r.td, "is_preneed.csv"))
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	lines[1] = lines[1][:strings.LastIndex(lines[1], ",")+1] // its src_year blank
	writeTo(t, filepath.Join(r.td, "is_preneed.csv"), strings.Join(lines, "\n")+"\n")
	for tag, fee := range map[string]string{"column": "", "column_fee": "    recapture_fee: 5\n"} {
		if _, _, err := r.run(t, tag, keys+"    recapture_after_policy_year: {from_inforce: src_year}\n"+fee); err == nil || !strings.Contains(err.Error(), "src_year is blank") {
			t.Errorf("%s: a blank year: %v", tag, err)
		}
	}
}
