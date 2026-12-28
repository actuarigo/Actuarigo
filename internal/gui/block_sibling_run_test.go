package gui

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// floorByAge is a guaranteed minimum rate by issue age: 2% below 55, 9%
// from 55.
func floorByAge() string {
	var b strings.Builder
	b.WriteString("issue_age,value\n")
	for age := range 121 {
		x := "0.02"
		if age >= 55 {
			x = "0.09"
		}
		fmt.Fprintf(&b, "%d,%s\n", age, x)
	}
	return b.String()
}

// fingerprint is an input file's fingerprint or name, as the summary gives
// them.
var fingerprint = regexp.MustCompile(`\b[0-9a-f]{64}\b|[^,;\s]*act458\w*\.yaml|;`)

// An FDA's guaranteed minimum read from a table by issue age (columns), its
// ceiling edited on the page and saved, on the product and on a
// sensitivity's own block: the line runs to the results of the same file
// with the ceiling typed in it by hand (ACT-458: the save dropped columns,
// and every policy was given the table's first row).
func TestSiblingEditRunsTheSame(t *testing.T) {
	const read, was, edited = "{from_table: floor_age.csv, columns: {issue_age: issue_age}}", "ceiling: 0.2\n", "ceiling: 0.19\n"
	td := copyTree(t)
	fixture := string(readFile(t, filepath.Join(td, "liability_assumptions_fda.yaml")))
	with := func(floor, ceiling string) string {
		text := strings.Replace(fixture, "    floor: 0.01  ", "    floor: "+floor+"  ", 1)
		text = strings.Replace(text, "    ceiling: 0.20\n", "    "+ceiling, 1)
		if !strings.Contains(text, floor) || !strings.Contains(text, ceiling) {
			t.Fatal("the FDA's crediting is not as the test expects")
		}
		return text
	}
	writeTestFile(t, filepath.Join(td, "floor_age.csv"), floorByAge())
	run := func(path string) map[string]string {
		proj := filepath.Join(td, "act458_projection.yaml")
		writeTestFile(t, proj, "valuation_date: 2026-01-31\nhorizon_years: 30\ntime_step: monthly\nscenarios: {interest: interest_scenarios.yaml, run: 1}\nlines_of_business:\n"+
			"  - {name: fda, product: fda, inforce: modelpoints_fda.csv, inforce_layout: inforce/actuarigo_fda.yaml, assumptions: "+path+", reserve_method: pv_cash_flows}\n")
		out := t.TempDir()
		if err := runner.Run(context.Background(), runner.Options{Projection: proj, Out: out, Nonforfeiture: "none", Financials: "none", Detail: "all", Workers: 2, Log: io.Discard}); err != nil {
			t.Fatal(err)
		}
		files := map[string]string{}
		paths, _ := filepath.Glob(filepath.Join(out, "fda", "*.csv"))
		for _, p := range paths {
			// But for the input files' names and fingerprints.
			files[filepath.Base(p)] = fingerprint.ReplaceAllString(string(readFile(t, p)), "")
		}
		if len(files) < 2 {
			t.Fatalf("no results in %s", out)
		}
		return files
	}
	byHand := filepath.Join(td, "act458_by_hand.yaml")
	writeTestFile(t, byHand, with(read, edited))
	want := run(byHand)
	writeTestFile(t, byHand, with("0.02", edited)) // the table's first row for every policy
	if cashFlowDiff(want, run(byHand)) == "" {
		t.Fatal("the table's ages move no result: the test shows nothing")
	}

	product, own := filepath.Join(td, "act458.yaml"), filepath.Join(td, "act458_own.yaml")
	writeTestFile(t, product, with(read, was))
	writeTestFile(t, filepath.Join(td, "act458_base.yaml"), with("0.01", was))
	writeTestFile(t, own, "extends: act458_base.yaml\nformat_version: 2\n\naccount_value:\n  crediting: {floor: "+read+", ceiling: 0.2}\n")
	inherits := filepath.Join(td, "act458_inherits.yaml")
	writeTestFile(t, filepath.Join(td, "act458_read.yaml"), with(read, was))
	writeTestFile(t, inherits, "extends: act458_read.yaml\nformat_version: 2\n")
	for name, path := range map[string]string{"product": product, "sensitivity": own, "sensitivity that leaves the block to its base": inherits} {
		t.Run(name, func(t *testing.T) {
			s := fixtureRun(t, path)
			d := apiGetDoc(t, s, docLiability, path, "fda")
			rule := d.Values["account_value.crediting"].([]any)[0].(map[string]any)
			rule["value"].(map[string]any)["ceiling"] = 0.19
			req := reqFrom(d, "fda")
			if path == inherits {
				req.Overrides = append(req.Overrides, "account_value.crediting")
			}
			if out := apiSaveDoc(t, s, req); !loads(out) {
				t.Fatalf("not saved: %v", out["errors"])
			}
			text, _ := os.ReadFile(path)
			if strings.Contains(string(text), "floor: "+read) == (path == inherits) || !strings.Contains(string(text), "ceiling: 0.19") {
				t.Errorf("the saved file does not hold the floor as it was and the new ceiling:\n%s", text)
			}
			if diff := cashFlowDiff(want, run(path)); diff != "" {
				t.Errorf("the saved file runs to other results: %s", diff)
			}
		})
	}
}

// The same edit in a sensitivity's every-product file, which a save writes
// whole: the floor keeps every key.
func TestSiblingEditEveryProductFile(t *testing.T) {
	const read = "{from_table: f.csv, columns: {gender: sex}, between: interpolate}"
	path := filepath.Join(t.TempDir(), "all.yaml")
	writeTestFile(t, path, "format_version: 2\n\naccount_value:\n  crediting: {floor: "+read+", ceiling: 0.2}\n")
	writeTestFile(t, filepath.Join(filepath.Dir(path), "f.csv"), "gender,value\nfemale,0.02\nmale,0.09\n")
	s := &Server{}
	d := apiGetAllLines(t, s, path)
	rule := d.Values["account_value.crediting"].([]any)[0].(map[string]any)
	rule["value"].(map[string]any)["ceiling"] = 0.19
	req := docReq{Kind: docLiability, Path: path, AllLines: true, Values: d.Values, Overrides: d.Overrides, Operators: d.Operators}
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	if text := string(readFile(t, path)); !strings.Contains(text, "floor: "+read) || !strings.Contains(text, "ceiling: 0.19") {
		t.Errorf("the saved file does not hold the floor as it was and the new ceiling:\n%s", text)
	}
}
