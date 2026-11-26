package assets

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// definedCurve is a one-scenario curve at tenors with rates of definition def.
func definedCurve(tenors []int, rates []float64, def scenarios.RateDefinition) scenarioCurve {
	r := scenarios.InterestRates{Rates: def, Scenarios: []scenarios.Scenario{{Number: 1, Rates: [][]float64{rates}}}}
	for _, m := range tenors {
		r.Tenors = append(r.Tenors, scenarios.Tenor{Label: "t", Months: m})
	}
	return mustCurve(newScenarioCurve(r, 1))
}

func TestCurveDefinitions(t *testing.T) {
	tenors := []int{3, 12, 60, 120, 360}
	// A flat 5% semiannual par curve: 1.025² − 1 = 5.0625% at every term.
	par := scenarios.RateDefinition{Type: scenarios.RatePar, Compounding: scenarios.CompoundSemiannual}
	flat := definedCurve(tenors, []float64{0.05, 0.05, 0.05, 0.05, 0.05}, par)
	for _, term := range []int{1, 3, 6, 7, 12, 59, 60, 120, 240, 360, 480} {
		if got := flat.Rate(0, term); math.Abs(got-0.050625) > 1e-10 {
			t.Fatalf("flat par, %d months: spot %v, want 5.0625%%", term, got)
		}
	}
	// An upward par curve: its spots reprice semiannual par bonds at 100.
	up := definedCurve(tenors, []float64{0.030, 0.033, 0.040, 0.045, 0.050}, par)
	for k := 1; k <= 60; k++ {
		c := up.quoted(0, 6*k) // the par yield, semiannual
		price := 0.0
		for i := 1; i <= k; i++ {
			price += 100 * c / 2 * math.Pow(1+up.Rate(0, 6*i), -float64(6*i)/12)
		}
		price += 100 * math.Pow(1+up.Rate(0, 6*k), -float64(6*k)/12)
		if math.Abs(price-100) > 1e-8 {
			t.Fatalf("%d-month par bond priced %v on the bootstrapped spots", 6*k, price)
		}
	}
	// Spot rates at other compoundings.
	cont := definedCurve(tenors, []float64{0.03, 0.03, 0.03, 0.03, 0.03}, scenarios.RateDefinition{Type: scenarios.RateSpot, Compounding: scenarios.CompoundContinuous})
	if got := cont.Rate(0, 60); math.Abs(got-(math.Exp(0.03)-1)) > 1e-15 {
		t.Fatalf("continuous 3%%: %v", got)
	}
	semi := definedCurve(tenors, []float64{0.04, 0.04, 0.04, 0.04, 0.04}, scenarios.RateDefinition{Type: scenarios.RateSpot, Compounding: scenarios.CompoundSemiannual})
	if got := semi.Rate(0, 7); math.Abs(got-0.0404) > 1e-15 {
		t.Fatalf("semiannual 4%%: %v", got)
	}
	// Annual spot is the file as read, to the bit.
	plain := definedCurve(tenors, []float64{0.030, 0.033, 0.040, 0.045, 0.050}, scenarios.RateDefinition{Type: scenarios.RateSpot, Compounding: scenarios.CompoundAnnual})
	if plain.conv != nil || plain.Rate(0, 30) != reviewCurve().Rate(0, 30) {
		t.Fatal("spot/annual is not the file as read")
	}
}

func TestRatesBlockLoads(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "r.csv"), []byte("scenario,time,1y,5y\n1,0,0.04,0.05\n"), 0o644)
	layout := "file: {path: r.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 1y, column: 1y}\n  - {tenor: 5y, column: 5y}\n"
	for extra, want := range map[string]string{
		"":                     "spot/annual",
		"rates: {type: par}\n": "par/annual",
		"rates: {type: spot, compounding: continuous}": "spot/continuous",
		"rates: {type: forward}\n":                     "must be spot or par",
		"rates: {compounding: monthly}\n":              "must be annual, semiannual or continuous",
	} {
		p := filepath.Join(dir, "l.yaml")
		os.WriteFile(p, []byte(layout+extra+"\n"), 0o644)
		r, err := scenarios.LoadInterestRates(p)
		if strings.Contains(want, "must") {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%q: %v, want %q", extra, err, want)
			}
			continue
		}
		if err != nil || r.Rates.Type+"/"+r.Rates.Compounding != want {
			t.Errorf("%q: %+v %v, want %s", extra, r.Rates, err, want)
		}
		// Liability rate sources read the values as given.
		if err == nil && r.Rate(1, 0, 1) != 0.05 {
			t.Errorf("%q: the 5y rate read as %v", extra, r.Rate(1, 0, 1))
		}
	}
}

// configCurve is c's curve; a test's curve is good.
func configCurve(c *Config) Curve { return mustCurve(c.curve()) }

func mustCurve[C any](cv C, err error) C {
	if err != nil {
		panic(err)
	}
	return cv
}
