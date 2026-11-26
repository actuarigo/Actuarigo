package assumptions

import (
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

func yearRules(t *testing.T, src string) (HoldingRules[YearList], error) {
	t.Helper()
	var x struct {
		CPR HoldingRules[YearList] `yaml:"cpr"`
	}
	err := yaml.Unmarshal([]byte(src), &x)
	return x.CPR.Named("cpr"), err
}

// TestYearListForms: a scalar is a one-element list, a list by year keeps
// its values, rules take either, and the last value carries forward.
func TestYearListForms(t *testing.T) {
	flat, err := yearRules(t, "cpr: 0.03\n")
	if err != nil {
		t.Fatal(err)
	}
	got, err := flat.ForHolding(bond)
	if err != nil || !slices.Equal(got, YearList{0.03}) || got.At(1) != 0.03 || got.At(40) != 0.03 {
		t.Fatalf("scalar: %v, %v", got, err)
	}
	list, err := yearRules(t, "cpr: [0, 0.02, 0.05]\n")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := list.ForHolding(bond); !slices.Equal(got, YearList{0, 0.02, 0.05}) || got.At(2) != 0.02 || got.At(9) != 0.05 {
		t.Fatalf("list: %v", got)
	}
	rules, err := yearRules(t, `cpr:
  - {kind: mortgages, sector: hotel, value: [0.00, 0.02, 0.05, 0.08]}
  - {kind: mortgages, value: 0.03}
  - {value: 0}
`)
	if err != nil {
		t.Fatal(err)
	}
	hotel := with(func(h *Holding) { h.Kind, h.Sector = "mortgages", "hotel" })
	office := with(func(h *Holding) { h.Kind, h.Sector = "mortgages", "office" })
	if got, _ := rules.ForHolding(hotel); !slices.Equal(got, YearList{0, 0.02, 0.05, 0.08}) {
		t.Fatalf("hotel rule: %v", got)
	}
	if got, _ := rules.ForHolding(office); !slices.Equal(got, YearList{0.03}) {
		t.Fatalf("mortgage rule: %v", got)
	}
	if got, _ := rules.ForHolding(bond); !slices.Equal(got, YearList{0}) {
		t.Fatalf("catch-all: %v", got)
	}
	from, err := yearRules(t, "cpr: {from_holdings: cpr_attr, default: 0.01}\n")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := from.ForHolding(with(func(h *Holding) { h.Attrs["cpr_attr"] = "0.04" })); err != nil || !slices.Equal(got, YearList{0.04}) {
		t.Fatalf("from_holdings: %v, %v", got, err)
	}
}

// TestYearListErrors: not a number, an empty list, a list longer than the
// horizon limit.
func TestYearListErrors(t *testing.T) {
	long := "cpr: [" + strings.Repeat("0.01, ", 150) + "0.01]\n"
	for src, want := range map[string]string{
		"cpr: [0.01, x]\n": "year 2",
		"cpr: []\n":        "empty",
		long:               "over the limit",
	} {
		if _, err := yearRules(t, src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.30q: %v, want %q", src, err, want)
		}
	}
}

// TestHoldingRulesMatches: a holding no rule names is told apart from one
// a rule matches.
func TestHoldingRulesMatches(t *testing.T) {
	r, err := yearRules(t, "cpr: [{kind: mortgages, value: 0.03}]\n")
	if err != nil {
		t.Fatal(err)
	}
	if r.Matches(bond) || !r.Matches(with(func(h *Holding) { h.Kind = "mortgages" })) {
		t.Fatal("Matches")
	}
}
