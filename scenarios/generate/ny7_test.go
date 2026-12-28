package generate

import (
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

func TestNY7(t *testing.T) {
	raw, err := defs.ReadFile(aliases["ny7"])
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(raw)
	if fmt.Sprintf("%x", hash) != "1bd3be805ee98bbb18f277b263285aaaf62b43ce5f622f06e40401596e08a492" {
		t.Fatalf("NY7 definition changed to %x; recheck source and replay evidence", hash)
	}
	t.Logf("embedded %s SHA-256 %x", aliases["ny7"], hash)
	for _, curve := range []string{"1y: 0.04, 5y: 0.04, 30y: 0.04", "1y: 0.01, 5y: 0.03, 30y: 0.05"} {
		for _, h := range []int{1, 11, 12, 13, 360} {
			t.Run(fmt.Sprintf("%s/%d", curve, h), func(t *testing.T) {
				checkNY7(t, curve, h, hash)
			})
		}
	}
}

func checkNY7(t *testing.T, curve string, h int, hash [sha256.Size]byte) {
	names := []string{"level", "up", "up then back", "jump up", "down", "down then back", "jump down"}
	c, err := configText(t, fmt.Sprintf(`generator: ny7
months: %d
valuation_date: 2026-12-31
starting_curve:
  values: {%s}
deterministic: {definition: default}
output: {interest: rates.yaml}
`, h, curve))
	if err != nil {
		t.Fatal(err)
	}
	start := slices.Clone(c.Curve.Values)
	g, p := detBuf(t, c)
	if p.Scenarios != 7 || !slices.Equal(p.ScenarioNames, names) || len(p.Indices) != 0 {
		t.Fatalf("unexpected plan %+v", p)
	}
	s := run(t, c, Options{Workers: 3})
	header, err := os.ReadFile(s.Interest)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{yamlx.UnvettedNote, "11 NYCRR 95.10(d)(1)", "2026-12-14", "equity volatility"} {
		if !strings.Contains(string(header), want) {
			t.Fatalf("missing %q in %s", want, header)
		}
	}
	r, err := scenarios.LoadInterestRates(s.Interest)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Scenarios) != 7 || !slices.Equal(r.Tenors, p.Tenors) || r.Rates != p.Rates {
		t.Fatal("changed scenario count or curve conventions")
	}
	b := newBuf(p)
	for i, sc := range r.Scenarios {
		k := i + 1
		if sc.Number != k || len(sc.Rates) != h+1 {
			t.Fatalf("scenario %d: number %d, rows %d", k, sc.Number, len(sc.Rates))
		}
		if err := g.Generate(k, b); err != nil {
			t.Fatal(err)
		}
		for m, row := range sc.Rates {
			// Closed forms in basis points, independent of the definition steps.
			ramp := float64(min(m, 120)) * 50 / 12
			triangle := float64(max(0, min(m, 120-m))) * 100 / 12
			jump := 300.0
			if m == 0 {
				jump = 0
			}
			shift := []float64{0, ramp, triangle, jump, -ramp, -triangle, -jump}[i] / 10000
			for j, got := range row {
				want := start[j] + shift
				delta := got - want
				if got != b.Rates[m][j] || math.IsNaN(got) || math.Abs(delta) > 1e-12 || (shift == 0 && got != start[j]) || (want == 0 && got != 0) {
					t.Fatalf("definition %x scenario %d %s month %d %s: start %g shift %g generated %g imported %g want %g delta %g tolerance 1e-12", hash, k, names[i], m, p.Tenors[j].Label, start[j], shift, b.Rates[m][j], got, want, delta)
				}
			}
		}
	}
	if !slices.Equal(start, c.Curve.Values) {
		t.Fatal("starting quotes mutated")
	}
	// Month 1 opens on the original curve. Its closing jump is the
	// opening rate for month 2.
	for _, jump := range []struct {
		id    int
		shift float64
	}{{4, 0.03}, {7, -0.03}} {
		opening, err := (scenarios.RateSource{Tenor: "1y", Scalar: 1}).Path(&r, jump.id, 2)
		if err != nil || opening[0] != start[0] || opening[1] != start[0]+jump.shift {
			t.Fatalf("scenario %d opening rates %v, %v", jump.id, opening, err)
		}
	}
}

func TestNY7RequiresSelection(t *testing.T) {
	_, err := configText(t, "generator: deterministic\nmonths: 12\nvaluation_date: 2026-01-31\n"+curveYAML+"deterministic: {definition: default}\noutput: {interest: a.yaml}\n")
	if err == nil || !strings.Contains(err.Error(), "no default set") {
		t.Fatalf("generic deterministic default: %v", err)
	}
}

func TestNY7CustomDefinition(t *testing.T) {
	c := load(t, "ny7_shape.config.yaml")
	c.Generator = "ny7"
	g, p := detBuf(t, c)
	b := newBuf(p)
	if err := g.Generate(5, b); err != nil {
		t.Fatal(err)
	}
	if b.Rates[120][0] != 0.005 || strings.Contains(p.Note, "11 NYCRR") {
		t.Fatalf("custom floor or source lost: %g %s", b.Rates[120][0], p.Note)
	}
	// A custom NY7 file still uses the legacy ten-decimal CSV format,
	// even when a monthly shift has a repeating decimal expansion.
	raw, err := os.ReadFile(csvBeside(run(t, c, Options{}).Interest))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "\n2,1,0.0404166667,0.0424166667,0.0454166667,0.0504166667\n") {
		t.Fatal("custom NY7 month 1 ramp lost its ten-decimal CSV precision")
	}
}

func TestNY7InvalidShiftedRate(t *testing.T) {
	c, err := configText(t, "generator: ny7\nmonths: 1\nvaluation_date: 2026-01-31\nstarting_curve: {values: {1y: -0.98}}\noutput: {interest: a.yaml}\n")
	if err != nil {
		t.Fatal(err)
	}
	g, p := detBuf(t, c)
	if err := g.Generate(7, newBuf(p)); err == nil {
		t.Fatal("accepted a shifted annual spot below -100%")
	}
}

func TestNY7Par(t *testing.T) {
	c, err := configText(t, `generator: ny7
months: 1
valuation_date: 2026-01-31
starting_curve:
  rates: {type: par, compounding: semiannual}
  values: {1y: 0.02, 5y: 0.03, 30y: 0.04}
output: {interest: par.yaml}
`)
	if err != nil {
		t.Fatal(err)
	}
	r, err := scenarios.LoadInterestRates(run(t, c, Options{}).Interest)
	if err != nil {
		t.Fatal(err)
	}
	if r.Rates != c.Curve.Rates {
		t.Fatalf("quote convention changed: %+v", r.Rates)
	}
	for j, v := range c.Curve.Values {
		if got := r.Rate(7, 1, j); got != v-0.03 {
			t.Fatalf("tenor %d: shifted par yield %g, want %g", j, got, v-0.03)
		}
	}
}

// Repeated monthly additions can cross the domain boundary in either
// direction. Both downward ramps reach exactly -100% from -95%.
func TestNY7RampBoundary(t *testing.T) {
	for _, start := range []float64{-0.95, -0.95 + 1e-15} {
		c, err := configText(t, fmt.Sprintf("generator: ny7\nmonths: 120\nvaluation_date: 2026-01-31\nstarting_curve: {values: {1y: %g}}\noutput: {interest: a.yaml}\n", start))
		if err != nil {
			t.Fatal(err)
		}
		g, p := detBuf(t, c)
		for _, k := range []int{5, 6} {
			err := g.Generate(k, newBuf(p))
			if (err != nil) != (start == -0.95) {
				t.Errorf("start %g scenario %d: %v", start, k, err)
			}
		}
	}
}

func TestNY7MissingOverride(t *testing.T) {
	c, err := configText(t, "generator: ny7\nmonths: 12\nvaluation_date: 2026-01-31\n"+curveYAML+"deterministic: {definition: missing.yaml}\noutput: {interest: a.yaml}\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Describe(c, Options{}); err == nil || !strings.Contains(err.Error(), "missing.yaml") {
		t.Fatalf("missing NY7 override: %v", err)
	}
}
