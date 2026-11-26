package scenarios

import (
	"fmt"
	"testing"
)

// The rates' tenor lookup, built when the file loads, gives exactly the
// package TenorIndex's answer and error for every label: both spellings of
// each tenor, labels not in the file, and malformed ones. A struct literal
// (no lookup) and a shifted copy (the lookup shared) give the same.
func TestInterestRatesTenorIndex(t *testing.T) {
	r, err := LoadInterestRates("../testdata/interest_scenarios.yaml") // 3m, 5y, 10y
	if err != nil {
		t.Fatal(err)
	}
	literal := &InterestRates{Tenors: r.Tenors, Scenarios: r.Scenarios}
	shifted := r.Shift(12)
	labels := []string{"3m", "60m", "5y", "120m", "10y", "1y", "12m", "0m", "03m", "05y", "3M", "3", "y", "", " 3m", "3m ",
		"0.25y", "-3m", "99999999999999999999m", "99999999999999999999y"}
	for _, in := range []struct {
		name string
		r    *InterestRates
	}{{"loaded", &r}, {"literal", literal}, {"shifted", shifted}} {
		for _, label := range labels {
			wantK, wantErr := TenorIndex(r.Tenors, label)
			k, err := in.r.TenorIndex(label)
			if k != wantK || fmt.Sprint(err) != fmt.Sprint(wantErr) {
				t.Errorf("%s: TenorIndex(%q) = %d, %v; want %d, %v", in.name, label, k, err, wantK, wantErr)
			}
		}
	}
	if len(r.index) != 5 {
		t.Errorf("lookup holds %d labels, want 5 (3m, 60m, 5y, 120m, 10y)", len(r.index))
	}
}

// A label the file holds resolves without allocating: the engine looks one
// up for every policy.
func TestInterestRatesTenorIndexAllocs(t *testing.T) {
	r, err := LoadInterestRates("../testdata/interest_scenarios.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if n := testing.AllocsPerRun(100, func() {
		if _, err := r.TenorIndex("60m"); err != nil {
			t.Fatal(err)
		}
	}); n != 0 {
		t.Errorf("TenorIndex allocates %v times per call, want 0", n)
	}
}
