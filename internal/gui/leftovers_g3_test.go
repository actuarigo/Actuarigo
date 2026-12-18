package gui

import (
	"errors"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// An accidental death rider with no claim rate (the loader's blank: a rate
// of 0) says so in its read-back, never "at .'s rates".
func TestRiderReadBackBlankRate(t *testing.T) {
	r := &assumptions.Rider{Name: "ADB", Kind: assumptions.RiderAccidentalDeath,
		ClaimRate: assumptions.Flat(&assumptions.RiderRate{Scalar: 1})}
	got := riderReadBack(r)
	if want := "ADB pays its face on an accidental death, at a rate of 0 (none is set), for life. It has no premium of its own."; got != want {
		t.Errorf("read-back:\n got %q\nwant %q", got, want)
	}
	r.ClaimRate = assumptions.Flat(&assumptions.RiderRate{Scalar: 1, Path: "tables/adb_q.csv"})
	if got := riderReadBack(r); !strings.Contains(got, "at adb_q.csv's rates,") {
		t.Errorf("read-back with a table: %q", got)
	}
}

// The endowment loader's message on one survival benefit reaches the page
// by its payment's number and the payment table's words, no keys.
func TestSurvivalBenefitWords(t *testing.T) {
	for in, want := range map[string]string{
		"endowment.survival_benefits: [0]: give policy_year and pct_of_face":                                                     "Survival benefits, payment 1: give the policy year it is paid at and its share of face",
		"endowment.survival_benefits: [1]: policy_year 3 must be after the one before (5): list them in increasing policy years": "Survival benefits, payment 2: policy year 3 must be after the one before (5): list them in increasing policy years",
	} {
		if got := uiMessage(errors.New(in)).Text; got != want {
			t.Errorf("%q:\n got %q\nwant %q", in, got, want)
		}
	}
}
