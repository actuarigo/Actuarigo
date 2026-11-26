package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A block's number read from the in-force file and the held stub rate go
// through the form: read, written back, and loaded.
func TestBlockLeafRoundTrip(t *testing.T) {
	src, err := os.ReadFile("../../testdata/liability_assumptions_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	testdata, _ := filepath.Abs("../../testdata")
	tables, _ := filepath.Abs("../../tables")
	s := strings.NewReplacer("interest_scenarios.yaml", filepath.Join(testdata, "interest_scenarios.yaml"), "../tables", tables,
		"floor: 0.01  ", "floor: {from_inforce: guaranteed_min_rate, default: 0.01}",
		"renewal: {tenor: 5y, scalar: 1.0, spread: -0.0100}", "hold_stub: true\n    renewal: {tenor: 5y, scalar: 1.0, spread: {from_inforce: renewal_spread}}").Replace(string(src))
	values, err := parseAssumptions([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	text, err := emitAssumptions(values, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"floor: {from_inforce: guaranteed_min_rate, default: 0.01}", "spread: {from_inforce: renewal_spread}", "hold_stub: true"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	p := filepath.Join(dir, "fda.yaml")
	if err := os.WriteFile(p, text, 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	c, err := b.AccountValue.Crediting.For(assumptions.Policy{Attrs: map[string]string{"guaranteed_min_rate": "0.02", "renewal_spread": "-0.005"}})
	if err != nil || c.Floor != 0.02 || c.Renewal.Spread != -0.005 || !c.HoldStub {
		t.Errorf("%+v %v", c, err)
	}

	// Holding the stub rate, renewal may be left out.
	cr := values["account_value.crediting"].([]rule)
	v := cr[0].Value.(map[string]any)
	delete(v, "renewal")
	if text, err = emitAssumptions(values, dir); err != nil || strings.Contains(string(text), "renewal:") {
		t.Errorf("hold_stub without renewal: %v\n%s", err, text)
	}
	// Not held, it is still written without one: the loader names it (a
	// product being finished saves what it has).
	v["hold_stub"] = false
	if text, err = emitAssumptions(values, dir); err != nil || strings.Contains(string(text), "renewal:") {
		t.Errorf("no renewal, not held: %v\n%s", err, text)
	}
	os.WriteFile(p, text, 0o644)
	if _, err := assumptions.LoadBasis(p); err != nil { // a blank renewal rate is 0 (UI02_2a)
		t.Errorf("no renewal, not held, does not load: %v", err)
	}

	// The emitter's checks on a read.
	for _, c := range []struct {
		v    any
		want string
	}{
		{map[string]any{"from_inforce": ""}, "choose the in-force attribute"},
		{map[string]any{"from_inforce": "Bad Name"}, "lower snake case"},
		{map[string]any{"from_inforce": "x", "default": "abc"}, "blank cells"},
	} {
		if _, err := leafNumber(c.v, false); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.v, err, c.want)
		}
	}
	if s, err := leafNumber(map[string]any{"from_inforce": "term", "default": 12.0}, true); err != nil || s != "{from_inforce: term, default: 12}" {
		t.Errorf("%q %v", s, err)
	}
}
