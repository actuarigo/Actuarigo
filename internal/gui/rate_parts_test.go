package gui

import (
	"context"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// ACT-381: a part of a rate typed with the rate itself on Default.

// rateSweep are the rates written by emitRateSource, found in the field
// table: a rate with a floor (v_rate) and the blocks holding a rate source
// (each at its key). A new one fails TestRatePartsSweep until it is given
// what its parts mean alone.
var rateSweep = map[string][]string{
	"dividends.accumulation_rate":                            {""},
	"dividends.interest_adjustment.dividend_rate":            {""},
	"policy_loans.charged_rate":                              {""},
	"lapse.dynamic":                                          {"market_rate"},
	"account_value.crediting":                                {"stub", "issue", "renewal"},
	"universal_life.crediting":                               {"stub", "issue", "renewal"},
	"interest_sensitive_whole_life.accumulation_rate":        {"stub", "issue", "renewal"},
	"account_value.contract.market_value_adjustment":         {"market_rate"},
	"fixed_indexed_annuity.contract.market_value_adjustment": {"market_rate"},
	"interest_sensitive_whole_life.market_value_adjustment":  {"market_rate"},
}

// Every rate of the field table with each part alone: a floor is written
// alone where the rate takes one; a scale or a spread, which the loader
// takes only with a tenor, is never written without one.
func TestRatePartsSweep(t *testing.T) {
	seen := map[string]bool{}
	for _, f := range assumptionFields {
		switch f.Kind {
		case kindVRate, kindVCrediting, kindVMVA, kindVDynamicLapse:
		default:
			continue
		}
		seen[f.Key] = true
		at, ok := rateSweep[f.Key]
		if !ok {
			t.Errorf("%s: a rate this sweep does not know", f.Key)
			continue
		}
		for _, key := range at {
			for _, part := range []string{"scalar", "spread"} {
				var v any = map[string]any{part: 0.5}
				if key != "" {
					v = map[string]any{key: v}
				}
				if got, err := emitValue(f.Kind, v, ""); err == nil {
					t.Errorf("%s %s: a %s with no tenor written as %q", f.Key, key, part, got)
				}
			}
		}
		if f.Floor == nil {
			continue
		}
		if got, err := emitValue(f.Kind, map[string]any{"floor": 0.02}, ""); err != nil || got != "{floor: 0.02}" {
			t.Errorf("%s: its floor alone: %q, %v", f.Key, got, err)
		}
	}
	for k := range rateSweep {
		if !seen[k] {
			t.Errorf("%s is not in the field table", k)
		}
	}
}

// parRun is the cash flow files (the line's and each policy's, which name no
// input) of the participating whole life line run on the assumptions file at
// path, by name.
func parRun(t *testing.T, td, path string) map[string]string {
	t.Helper()
	proj := filepath.Join(td, "act381_projection.yaml")
	writeTestFile(t, proj, "valuation_date: 2026-01-31\nhorizon_years: 30\ntime_step: monthly\nscenarios: {interest: interest_scenarios_3.yaml, run: 1}\nlines_of_business:\n"+
		"  - {name: wl, product: whole_life, inforce: modelpoints_wl_par.csv, inforce_layout: inforce/actuarigo_par.yaml, assumptions: "+path+"}\n")
	out := t.TempDir()
	if err := runner.Run(context.Background(), runner.Options{Projection: proj, Out: out, Nonforfeiture: "none", Financials: "none", Detail: "all", Workers: 2, Log: io.Discard}); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	paths, _ := filepath.Glob(filepath.Join(out, "wl", "*cashflows.csv"))
	for _, p := range paths {
		files[filepath.Base(p)] = string(readFile(t, p))
	}
	if len(files) < 2 {
		t.Fatalf("no policy cash flows in %s", out)
	}
	return files
}

// cashFlowDiff is the first file two runs differ in, "" for none.
func cashFlowDiff(a, b map[string]string) string {
	if len(a) != len(b) {
		return "not the same files"
	}
	for _, n := range slices.Sorted(maps.Keys(a)) {
		if a[n] != b[n] {
			return n + ": " + firstDiff([]byte(a[n]), []byte(b[n]))
		}
	}
	return ""
}

// Each rate that takes a floor, its floor typed with the rate on Default:
// saved through the page's save on a product and over a base giving the
// rate as a number, a map and a tenor; the file loads at a rate of 0 with
// the floor, reopens as typed, and runs as {rate: 0, floor: x} written by
// hand, not as the key left out or at the base's rate.
func TestFloorAloneSavesLoadsAndRuns(t *testing.T) {
	const accrue = "  accumulation_rate: 0.035\n"
	const adjust = "  interest_adjustment: {dividend_rate: 0.05, scale_rate: 0.01}\n"
	for _, c := range []struct{ key, was, with string }{
		{"dividends.accumulation_rate", "accumulation_rate: 0.035", "accumulation_rate: "},
		{"dividends.interest_adjustment.dividend_rate", "dividend_rate: 0.05", "dividend_rate: "},
	} {
		td := copyTree(t)
		fixture := string(readFile(t, filepath.Join(td, "liability_assumptions_wl_par.yaml")))
		full := strings.Replace(fixture, accrue, accrue+adjust, 1)
		if full == fixture || !strings.Contains(full, c.was) {
			t.Fatal("the fixture's accumulation rate moved")
		}
		hand := filepath.Join(td, "act381_hand.yaml")
		run := func(rate string) map[string]string {
			writeTestFile(t, hand, strings.Replace(full, c.was, c.with+rate, 1))
			return parRun(t, td, hand)
		}
		want, zero := run("{rate: 0, floor: 0.02}"), run("0")
		if cashFlowDiff(want, zero) == "" {
			t.Fatalf("%s: the floor moves nothing: the comparison proves nothing", c.key)
		}
		if d := cashFlowDiff(want, run("0.02")); d != "" {
			t.Errorf("%s: a rate of 0 with a floor of 2%% does not run as 2%%: %s", c.key, d)
		}
		for _, base := range []string{"", "0.035", "{rate: 0.035, floor: 0.01}", "{tenor: 5y, scalar: 1, spread: 0.01}"} {
			name := c.key + " over " + base
			path := filepath.Join(td, "act381.yaml")
			if base == "" {
				writeTestFile(t, path, full)
			} else {
				writeTestFile(t, filepath.Join(td, "act381_base.yaml"), strings.Replace(full, c.was, c.with+base, 1))
				writeTestFile(t, path, "format_version: 2\nextends: act381_base.yaml\nbasis_name: act381\n")
			}
			s := &Server{}
			req := reqFrom(apiGetDoc(t, s, docLiability, path, "whole_life"), "whole_life")
			req.Values = maps.Clone(req.Values)
			req.Values[c.key] = pageRule(map[string]any{"floor": 0.02})
			if base != "" && !slices.Contains(req.Overrides, c.key) {
				req.Overrides = append(req.Overrides, c.key)
			}
			if out := apiSaveDoc(t, s, req); out["saved"] != true {
				t.Errorf("%s: not saved: %v", name, out["errors"])
				continue
			}
			text := readFile(t, path)
			b, err := assumptions.LoadBasis(path)
			if err != nil && !strings.Contains(base, "tenor") {
				t.Errorf("%s: %v\n%s", name, err, text)
				continue
			}
			if err == nil {
				v := b.Dividends.AccumulationRate
				if strings.Contains(c.key, "interest_adjustment") {
					v = b.Dividends.InterestAdjustment.DividendRate
				}
				if r := v.Values()[0]; r.Source.Rate != 0 || r.Source.ReadsScenario() || r.Floor == nil || *r.Floor != 0.02 {
					t.Errorf("%s loads as %+v\n%s", name, r, text)
				}
			}
			if d := cashFlowDiff(want, parRun(t, td, path)); d != "" {
				t.Errorf("%s does not run as {rate: 0, floor: 0.02}: %s\n%s", name, d, text)
			}
			rules, err := decodeRules(apiGetDoc(t, &Server{}, docLiability, path, "whole_life").Values[c.key])
			if err != nil || len(rules) != 1 {
				t.Fatalf("%s reopened: %v %v", name, rules, err)
			}
			m, _ := rules[0].Value.(map[string]any)
			if !emptyValue(m["rate"]) || !emptyValue(m["tenor"]) || m["floor"] != 0.02 {
				t.Errorf("%s reopens as %v", name, rules[0].Value)
			}
		}
	}
}

// What the loader makes of each part alone, for a rate that takes a floor
// and the loan rate, which takes none and whose blank is each policy's own
// rate, not 0.
func TestRatePartsAloneLoaded(t *testing.T) {
	td := copyTree(t)
	raw := string(readFile(t, filepath.Join(td, "liability_assumptions_wl_par.yaml")))
	p := filepath.Join(td, "act381_parts.yaml")
	for _, c := range []struct {
		part      string
		acc, loan bool // the accumulation rate and the loan rate load
	}{{"floor: 0.02", true, false}, {"scalar: 0.5", false, false}, {"spread: 0.01", false, false}, {"cap: 0.05", false, false}, {"scalar: 1", true, true}, {"spread: 0", true, true}} {
		writeTestFile(t, p, strings.Replace(raw, "accumulation_rate: 0.035", "accumulation_rate: {"+c.part+"}", 1))
		if _, err := assumptions.LoadBasis(p); (err == nil) != c.acc {
			t.Errorf("an accumulation rate of %s: %v", c.part, err)
		}
		writeTestFile(t, p, raw+"\npolicy_loans: {charged_rate: {"+c.part+"}}\n")
		if _, err := assumptions.LoadBasis(p); (err == nil) != c.loan {
			t.Errorf("a loan rate of %s: %v", c.part, err)
		}
	}
	writeTestFile(t, p, raw+"\npolicy_loans: {type: standard}\n")
	if b, err := assumptions.LoadBasis(p); err != nil || !b.PolicyLoans.NoChargedRate {
		t.Errorf("a loan rate left out is not each policy's own: %v", err)
	}
}

// The read-back says the rate a policy earns: the guaranteed minimum where
// that is the higher.
func TestDescribeAccumulationFloor(t *testing.T) {
	values, path := parValues(t)
	values["dividends.option"] = "accumulate"
	for _, c := range []struct {
		v    map[string]any
		want string
	}{
		{map[string]any{"floor": 0.02}, "accumulate at 2% per year."},
		{map[string]any{"rate": 0.035, "floor": 0.02}, "accumulate at 3.5% per year."},
	} {
		values["dividends.accumulation_rate"] = pageRule(c.v)
		if d := describeDividendsOf(t, values, path); !strings.Contains(d.Text, c.want) {
			t.Errorf("%v: %q (errors %v), want %q", c.v, d.Text, d.Errors, c.want)
		}
	}
}
