package gui

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// A block's part put on Default is left out of the text a save writes, and
// the loader reads the block with that part's blank meaning: the writer
// requires no part the loader does not.
func TestBlankBlockPartsLeftOut(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		v          map[string]any
		want       string
	}{
		{"improvement rate", kindVImprove, map[string]any{"rate": nil, "type": "static", "base_year": 2012.0}, "{type: static, base_year: 2012}"},
		{"improvement rate given", kindVImprove, map[string]any{"rate": 0.0, "type": "static", "base_year": 2012.0}, "{rate: 0, type: static, base_year: 2012}"},
		{"improvement base year", kindVImprove, map[string]any{"rate": 0.01, "type": "static"}, "{rate: 0.01, type: static}"},
		{"improvement base year null", kindVImprove, map[string]any{"rate": 0.01, "type": "static", "base_year": nil}, "{rate: 0.01, type: static}"},
		{"dynamic lapse", kindVDynamicLapse, map[string]any{"market_rate": map[string]any{"tenor": "5y"}}, "{market_rate: {tenor: 5y}}"},
		{"dynamic lapse limits", kindVDynamicLapse, map[string]any{"market_rate": map[string]any{"tenor": "5y"}, "sensitivity": 9.5, "floor": 0.0}, "{market_rate: {tenor: 5y}, sensitivity: 9.5, floor: 0}"},
		{"MVA market rate", kindVMVA, map[string]any{"market_rate": map[string]any{"rate": nil}, "floor": -0.1}, "{floor: -0.1}"},
		{"MVA market rate {}", kindVMVA, map[string]any{"market_rate": map[string]any{}, "renews": true}, "{renews: true}"},
	} {
		if got, err := emitValue(tc.kind, tc.v, ""); err != nil || got != tc.want {
			t.Errorf("%s: %q, %v, want %q", tc.name, got, err, tc.want)
		}
	}
	// A scale or spread with no rate or tenor is not blank: still refused,
	// never dropped.
	if got, err := emitValue(kindVMVA, map[string]any{"market_rate": map[string]any{"spread": 0.01}}, ""); err == nil {
		t.Errorf("a market rate of a spread alone is written as %q", got)
	}
	mi, _, err := assumptions.ReadImprovement([]byte("{type: static, base_year: 2012}"), "")
	if err != nil || mi.Rate != 0 || mi.Scale != nil {
		t.Errorf("an improvement with no rate: %+v, %v", mi, err)
	}
	if mi, _, err := assumptions.ReadImprovement([]byte("{rate: 0.01, type: static}"), ""); err != nil || mi.BaseYear != 2015 {
		t.Errorf("an improvement with no base year: %+v, %v", mi, err)
	}
	l, err := assumptions.ReadLapse([]byte("rates_by_policy_year: []\ndynamic: {market_rate: {tenor: 5y}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if d := l.Dynamic.Values()[0]; d.Sensitivity != 0 || d.Floor != 0 || d.Cap != math.MaxFloat64 {
		t.Errorf("a dynamic lapse with only its market rate: %+v", d)
	}
}

// A dynamic multiple with no maximum says so, never the largest number.
func TestDynamicLapseNoCapWords(t *testing.T) {
	v := lapseFlat(map[string]any{"market_rate": map[string]any{"tenor": "5y"}, "sensitivity": 10.0, "floor": 0.5})
	d := dynamicLapseSummary(describeRequest{Product: "ul", Value: map[string]any{lapseDynamicKey: v}})
	if !strings.HasSuffix(d.Text, "− credited rate), kept at 0.5 or more") || len(d.Errors) != 0 {
		t.Errorf("summary %q %v", d.Text, d.Errors)
	}
	l, err := assumptions.ReadLapse([]byte("rates_by_policy_year: []\ndynamic: {market_rate: {tenor: 5y}, sensitivity: 10}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := dynamicWords(l.Dynamic, "surrenders"); !strings.HasSuffix(got, "by a multiple kept at 0 or more.") {
		t.Errorf("read-back %q", got)
	}
}

// A premium mode's rule left blank is written blank, its policies on their
// own mode, whatever its place in the list; a table's still asks for its
// file (ACT-346).
func TestBlankModeRuleWritten(t *testing.T) {
	rules := []any{map[string]any{"when": map[string]any{"sex": "male"}, "value": nil}, map[string]any{"when": map[string]any{}, "value": "monthly"}}
	f, _ := fieldByKey("premium.mode")
	if got, err := emitField(f, rules, "", ""); err != nil || !strings.Contains(got, `{sex: male, value: ""}`) || !strings.Contains(got, "{value: monthly}") {
		t.Errorf("a blank mode rule: %q, %v", got, err)
	}
	f, _ = fieldByKey("mortality.table")
	if _, err := emitField(f, rules, "", ""); err == nil || !strings.Contains(err.Error(), "choose a table file") {
		t.Errorf("a blank table rule: %v", err)
	}
}

// A crediting rate put on Default ({} or {rate: null} from the page) is
// left out of the text, and what is written runs as the same rules with the
// rate its blank means given: the current (stub) and renewal rates 0, the
// at-issue rate the renewal's, a held rate's renewal not read.
func TestBlankCreditingRates(t *testing.T) {
	const base = "../../testdata/us_stat/d1_fda.yaml"
	raw, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`(?m)^  crediting:.*\n(?:    .*\n)*`)
	if n := len(block.FindAllString(string(raw), -1)); n != 1 {
		t.Fatalf("%s has %d crediting blocks, want 1", base, n)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	load := func(text string) assumptions.AVCrediting {
		t.Helper()
		f, err := os.CreateTemp(t.TempDir(), "*.yaml")
		if err != nil {
			t.Fatal(err)
		}
		body := block.ReplaceAllLiteralString(string(raw), "  crediting: "+text+"\n")
		if _, err := f.WriteString(strings.ReplaceAll(body, "../../", root+"/")); err != nil {
			t.Fatal(err)
		}
		f.Close()
		b, err := assumptions.LoadBasis(f.Name())
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		p, err := b.For(assumptions.Policy{Sex: assumptions.Male, IssueAge: 60})
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		return p.AccountValue.Crediting
	}
	rate := func(x float64) map[string]any { return map[string]any{"rate": x} }
	for _, tc := range []struct {
		name  string
		rates map[string]any
		blank string
		text  string // what the page writes
		runs  string // the same rules with the blank rate given
	}{
		{"stub", map[string]any{"issue": rate(0.05), "renewal": rate(0.035)}, "stub",
			"{guarantee_months: 12, issue: {rate: 0.05}, renewal: {rate: 0.035}, floor: 0.01}",
			"{guarantee_months: 12, stub: {rate: 0}, issue: {rate: 0.05}, renewal: {rate: 0.035}, floor: 0.01}"},
		{"issue", map[string]any{"stub": rate(0.04), "renewal": rate(0.035)}, "issue",
			"{guarantee_months: 12, stub: {rate: 0.04}, renewal: {rate: 0.035}, floor: 0.01}",
			"{guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.035}, renewal: {rate: 0.035}, floor: 0.01}"},
		{"renewal", map[string]any{"stub": rate(0.04), "issue": rate(0.05)}, "renewal",
			"{guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.05}, floor: 0.01}",
			"{guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.05}, renewal: {rate: 0}, floor: 0.01}"},
		{"renewal, the stub held", map[string]any{"stub": rate(0.04), "issue": rate(0.05), "hold_stub": true}, "renewal",
			"{guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.05}, floor: 0.01, hold_stub: true}",
			"{guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.05}, renewal: {rate: 0}, floor: 0.01, hold_stub: true}"},
	} {
		for form, blank := range map[string]any{"{}": map[string]any{}, "a null rate": map[string]any{"rate": nil}} {
			v := map[string]any{"guarantee_months": 12.0, "floor": 0.01, tc.blank: blank}
			for k, x := range tc.rates {
				v[k] = x
			}
			got, err := emitValue(kindVCrediting, v, "")
			if err != nil || got != tc.text {
				t.Errorf("%s as %s: %q, %v, want %q", tc.name, form, got, err, tc.text)
				continue
			}
			g, w := load(got), load(tc.runs)
			if g.HoldStub && w.HoldStub { // the renewal rate is not read
				g.Renewal, w.Renewal = scenarios.RateSource{}, scenarios.RateSource{}
			}
			if !reflect.DeepEqual(g, w) {
				t.Errorf("%s as %s runs as %+v, want %+v", tc.name, form, g, w)
			}
		}
	}
}

// A dynamic lapse whose market rate is on Default is written without it and
// runs on a market rate of 0 in every month, as one that gives 0.
func TestBlankDynamicLapseMarketRate(t *testing.T) {
	read := func(text string) *assumptions.DynamicLapse {
		t.Helper()
		l, err := assumptions.ReadLapse([]byte("rates_by_policy_year: []\ndynamic: " + text + "\n"))
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		return l.Dynamic.Values()[0]
	}
	want := read("{market_rate: {rate: 0}, sensitivity: 10, floor: 0.5, cap: 3}")
	for form, blank := range map[string]any{"{}": map[string]any{}, "a null rate": map[string]any{"rate": nil}} {
		got, err := emitValue(kindVDynamicLapse, map[string]any{"market_rate": blank, "sensitivity": 10.0, "floor": 0.5, "cap": 3.0}, "")
		if err != nil || got != "{sensitivity: 10, floor: 0.5, cap: 3}" {
			t.Errorf("%s: %q, %v", form, got, err)
			continue
		}
		d := read(got)
		if !reflect.DeepEqual(d, want) {
			t.Errorf("%s runs as %+v, want %+v", form, d, want)
		}
		market, err := d.MarketRates(nil, 0, 3)
		if err != nil || !reflect.DeepEqual(market, []float64{0, 0, 0}) {
			t.Errorf("%s: market rates %v, %v, want 0 each month", form, market, err)
		}
	}
}
