package reserves

import (
	"math"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func TestFDAAG41RedeterminationFixture(t *testing.T) {
	basis, err := assumptions.LoadBasis("../testdata/us_stat/ag41_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err = ResolveMinimumRates(basis); err != nil {
		t.Fatal(err)
	}
	mp := d1MP()
	mp.IssueDate = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	resolved, err := basis.AccountValue.ContractTerms.Resolve(mp.Policy())
	if err != nil {
		t.Fatal(err)
	}
	minimum, err := projection.NewMinimumForward(resolved, &mp, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Suppress mortality and annuitization to isolate the FDA reserve route.
	p := &carvmPolicy{band: &carvmBand{horizonYears: 4}, q: make([]float64, 10), mcv: minimum, iC: .015, iA: .015}
	got, err := p.value(0, 50, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := 100 * math.Pow(1.025/1.015, 4)
	if math.Abs(got.reserve-want) > 1e-9 || got.years != 4 {
		t.Fatalf("FDA AG41: %+v, want reserve %.12f at year 4", got, want)
	}
	// The contractual projection still uses future CMT at redetermination.
	projected := 100.
	for month := 0; month < 48; month++ {
		projected = minimum.Month(projected, month, 0)
	}
	wantProjected := 100 * math.Pow(1.025, 2) * math.Pow(1.0015, 2)
	if math.Abs(projected-wantProjected) > 1e-9 {
		t.Fatalf("projection minimum %.12f, want %.12f", projected, wantProjected)
	}
	// Valuing again after a prior forward run must produce the same reserve.
	replay, err := p.value(0, 50, 100, 0)
	if err != nil || replay != got {
		t.Fatalf("FDA replay: %+v, %v; first %+v", replay, err, got)
	}
}
