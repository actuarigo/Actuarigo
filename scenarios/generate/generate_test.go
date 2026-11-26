package generate

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/scenarios"
)

const td = "../../testdata/generate/"

// load reads a test config with its outputs in a temp folder.
func load(t *testing.T, name string) *Config {
	t.Helper()
	c, err := Load(td + name)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	stem := strings.TrimSuffix(name, ".yaml")
	c.Output.Interest = filepath.Join(dir, stem+"_interest.yaml")
	if c.Output.Index != "" {
		c.Output.Index = filepath.Join(dir, stem+"_index.yaml")
	}
	if c.Output.Stats != "" {
		c.Output.Stats = filepath.Join(dir, stem+"_stats.csv")
	}
	return c
}

// configText writes a config into a temp folder and loads it.
func configText(t *testing.T, text string) (*Config, error) {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "gen.yaml")
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(p)
}

func run(t *testing.T, c *Config, opt Options) Summary {
	t.Helper()
	s, err := Run(context.Background(), c, opt)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %.15g, want %.15g (±%g)", what, got, want, tol)
	}
}

// --- RNG ---

func TestInvNormalMatchesErfc(t *testing.T) {
	for _, p := range []float64{1e-300, 1e-20, 1e-10, 1e-5, 0.001, 0.02425, 0.05, 0.1, 0.3, 0.425, 0.5, 0.6, 0.9, 0.975, 0.999, 1 - 1e-10} {
		x := invNormal(p)
		cdf := 0.5 * math.Erfc(-x/math.Sqrt2)
		if math.Abs(cdf-p) > 1e-14*math.Max(p, 1e-300)+1e-300 && math.Abs(cdf-p)/p > 1e-13 {
			t.Errorf("Φ(invNormal(%g)) = %g", p, cdf)
		}
	}
	if invNormal(0.5) != 0 {
		t.Errorf("invNormal(0.5) = %g", invNormal(0.5))
	}
}

// TestRNGKnownValues freezes draws: a change to the mixer or the inverse
// normal moves every generated set, and must be deliberate.
func TestRNGKnownValues(t *testing.T) {
	s := newStream(20260131, 7, streamInterest)
	want := []float64{rngKnown0, rngKnown1, rngKnown2}
	for n, w := range want {
		if got := s.normal(n); got != w {
			t.Errorf("draw %d = %.17g, want %.17g", n, got, w)
		}
	}
	if got := mix(0); got != 0xe220a8397b1dcdaf {
		t.Errorf("mix(0) = %#x", got)
	}
}

const (
	rngKnown0 = -1.3675138986637778
	rngKnown1 = 0.22141073026773025
	rngKnown2 = 0.57282661813931746 // SPEC_G1: explicit FMA in invNormal; the same on every platform
)

// TestRNGDrawsPortable pins 200,000 draws of one stream, both branches of
// invNormal (about 15% fall in the tails, through logPortable), by their
// SHA-256: the hash is the same on amd64 and arm64 (checked under both,
// SPEC_G1), so a fused product the compiler chooses on one platform, or a
// change to the mixer or the quantile, fails here.
func TestRNGDrawsPortable(t *testing.T) {
	h := sha256.New()
	s := newStream(20261101, 7, streamFunds)
	var b [8]byte
	for n := 0; n < 200000; n++ {
		binary.LittleEndian.PutUint64(b[:], math.Float64bits(s.normal(n)))
		h.Write(b[:])
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != rngDrawsSHA256 {
		t.Errorf("draws' sha256 %s, want %s", got, rngDrawsSHA256)
	}
}

const rngDrawsSHA256 = "d07f206ea77a8c29bb977905aa6cfd2a5d3ecc6b22a3ddb76d43e3521e795e3e"

// TestLogPortable checks logPortable within an ulp of math.Log over the
// range the tail draws use (the smallest uniform is 2^-54) and beyond.
// Subnormals are left out: amd64's assembly math.Log is wrong there.
func TestLogPortable(t *testing.T) {
	for _, x := range []float64{1e-300, 5.551115123125783e-17, 1e-10, 1e-5, 0.001, 0.02425, 0.0749999, 0.075, 0.3, 0.5, 0.7071, 0.70711, 1, 1.5, 2, 10, 1e300} {
		got, want := logPortable(x), math.Log(x)
		if math.Abs(got-want) > math.Abs(math.Nextafter(want, 0)-want) {
			t.Errorf("logPortable(%g) = %.17g, math.Log %.17g", x, got, want)
		}
	}
	for n := 1; n < 100000; n++ {
		x := float64(n) / 100000 * 0.075
		if got, want := logPortable(x), math.Log(x); math.Abs(got-want) > math.Abs(math.Nextafter(want, 0)-want) {
			t.Errorf("logPortable(%g) = %.17g, math.Log %.17g", x, got, want)
		}
	}
}

func TestNormalMoments(t *testing.T) {
	s := newStream(1, 1, streamFunds)
	const n = 1_000_000
	var m1, m2, m3, m4 float64
	for i := 0; i < n; i++ {
		x := s.normal(i)
		m1 += x
		m2 += x * x
		m3 += x * x * x
		m4 += x * x * x * x
	}
	m1, m2, m3, m4 = m1/n, m2/n, m3/n, m4/n
	near(t, "mean", m1, 0, 5/math.Sqrt(n))
	near(t, "variance", m2, 1, 5*math.Sqrt(2.0/n))
	near(t, "third moment", m3, 0, 5*math.Sqrt(15.0/n))
	near(t, "fourth moment", m4, 3, 5*math.Sqrt(96.0/n))
}

func TestCholeskyErrors(t *testing.T) {
	if _, err := cholesky([][]float64{{1, 0.9, 0.9}, {0.9, 1, -0.9}, {0.9, -0.9, 1}}, "the matrix"); err == nil || !strings.Contains(err.Error(), "not positive definite") {
		t.Errorf("err = %v", err)
	}
	if _, err := cholesky([][]float64{{1, 0.2}, {0.3, 1}}, "m"); err == nil || !strings.Contains(err.Error(), "symmetric") {
		t.Errorf("err = %v", err)
	}
}

// --- config ---

const curveYAML = `starting_curve:
  rates: {type: par, compounding: semiannual}
  values: {3m: 0.0437, 6m: 0.0424, 1y: 0.0416, 2y: 0.0425, 3y: 0.0427, 5y: 0.0438, 7y: 0.0448, 10y: 0.0458, 20y: 0.0486, 30y: 0.0478}
`

func TestConfigStrict(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"unknown key", "generator: forward\nmonths: 12\nvaluation_date: 2026-01-31\nbogus: 1\n" + curveYAML + "output: {interest: a.yaml}\n", "bogus"},
		{"other generator's key", "generator: forward\nseed: 3\nmonths: 12\nvaluation_date: 2026-01-31\n" + curveYAML + "output: {interest: a.yaml}\n", "seed is for generator airg, not forward"},
		{"other generator's block", "generator: forward\nmonths: 12\nvaluation_date: 2026-01-31\n" + curveYAML + "airg: {mean_reversion_point: {value: 0.04}}\noutput: {interest: a.yaml}\n", "airg is for generator airg, not forward"},
		{"months over the limit", "generator: forward\nmonths: 100000\nvaluation_date: 2026-01-31\n" + curveYAML + "output: {interest: a.yaml}\n", "over the limit"},
		{"scenarios over the limit", "generator: airg\nseed: 1\nscenarios: 20000\nmonths: 12\nvaluation_date: 2026-01-31\n" + curveYAML + "airg: {mean_reversion_point: {value: 0.04}}\noutput: {interest: a.yaml, index: b.yaml}\n", "over the limit"},
		{"hook", "generator: one_factor\n", "not yet supported"},
		{"subset hook", "generator: airg\nseed: 1\nscenarios: 2\nmonths: 12\nvaluation_date: 2026-01-31\n" + curveYAML + "airg: {mean_reversion_point: {value: 0.04}, subset: {method: significance, n: 200}}\noutput: {interest: a.yaml, index: b.yaml}\n", "not yet supported"},
		{"output over the config", "generator: forward\nmonths: 12\nvaluation_date: 2026-01-31\n" + curveYAML + "output: {interest: gen.yaml}\n", "overwrite this config"},
		{"unknown generator", "generator: nope\n", "generator"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := configText(t, c.text)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want it to say %q", err, c.want)
			}
		})
	}
}

func TestUntranscribedAliasRefused(t *testing.T) {
	c, err := configText(t, "generator: ny7\nmonths: 12\nvaluation_date: 2026-01-31\n"+curveYAML+"output: {interest: a.yaml}\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), c, Options{}); err == nil || !strings.Contains(err.Error(), "no shipped definition") {
		t.Errorf("err = %v", err)
	}
}

func TestExtends(t *testing.T) {
	dir := t.TempDir()
	base, _ := os.ReadFile(td + "forward.yaml")
	os.WriteFile(filepath.Join(dir, "base.yaml"), base, 0o644)
	os.WriteFile(filepath.Join(dir, "up.yaml"), []byte("extends: base.yaml\nforward: {shifts: [0.02]}\n"), 0o644)
	c, err := Load(filepath.Join(dir, "up.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Forward.Shifts) != 1 || c.Forward.Shifts[0] != 0.02 || c.Months != 120 {
		t.Errorf("extended config: %+v", c.Forward)
	}
}

// --- streaming and determinism ---

func TestScenarioDependsOnlyOnSeedAndNumber(t *testing.T) {
	c := load(t, "airg.yaml")
	c.Months = 24
	c.Scenarios = 1000
	g, _, err := Describe(c, Options{})
	if err != nil {
		t.Fatal(err)
	}
	p := g.Plan()
	a, b := newBuf(p), newBuf(p)
	if err := g.Generate(7, a); err != nil {
		t.Fatal(err)
	}
	// Generating others first, or many, cannot move scenario 7.
	g.Generate(1, b)
	g.Generate(999, b)
	g.Generate(7, b)
	for t2 := range a.Rates {
		for k := range a.Rates[t2] {
			if a.Rates[t2][k] != b.Rates[t2][k] {
				t.Fatalf("scenario 7 moved at month %d", t2)
			}
		}
	}

	// N = 10 and N = 1,000, one worker and eight: the same rows.
	read := func(n, workers int) string {
		c2 := *c
		c2.Output.Interest = filepath.Join(t.TempDir(), "i.yaml")
		c2.Output.Index = filepath.Join(t.TempDir(), "x.yaml")
		c2.Output.Stats = ""
		run(t, &c2, Options{Scenarios: n, Workers: workers})
		raw, err := os.ReadFile(csvBeside(c2.Output.Interest))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(raw), "\n")
		return strings.Join(lines[:1+10*(c.Months+1)], "\n")
	}
	ten := read(10, 1)
	if got := read(1000, 8); got != ten {
		t.Error("the first 10 scenarios of 1,000 on 8 workers differ from 10 on 1")
	}
	if got := read(10, 3); got != ten {
		t.Error("3 workers differ from 1")
	}
}

func TestRoundTrip(t *testing.T) {
	c := load(t, "airg.yaml")
	c.Months = 36
	s := run(t, c, Options{})
	r, err := scenarios.LoadInterestRates(s.Interest)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Scenarios) != 5 || len(r.Tenors) != 10 || r.Rates.Type != "par" || r.Rates.Compounding != "semiannual" {
		t.Fatalf("read back %d scenarios, %d tenors, %+v", len(r.Scenarios), len(r.Tenors), r.Rates)
	}
	if got := r.Rate(1, 0, 8); got != 0.0486 {
		t.Errorf("month 0 20y = %v, want the starting curve's 0.0486", got)
	}
	l, err := scenarios.LoadIndexLevels(s.Index)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Indices) != 9 || l.Scenarios[0].Level(0, 0) != 1 {
		t.Errorf("index levels: %v, %v", l.Indices, l.Scenarios[0].Level(0, 0))
	}
	if _, err := os.Stat(s.Stats); err != nil {
		t.Error(err)
	}
	for _, p := range []string{s.Interest, s.Index} {
		if _, err := os.Stat(csvBeside(p) + ".tmp"); err == nil {
			t.Errorf("%s.tmp left behind", csvBeside(p))
		}
	}
}

func TestCancelLeavesNothing(t *testing.T) {
	c := load(t, "airg.yaml")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, c, Options{}); err == nil {
		t.Fatal("a cancelled run succeeded")
	}
	entries, _ := os.ReadDir(filepath.Dir(c.Output.Interest))
	if len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
}

// --- deterministic ---

func detBuf(t *testing.T, c *Config) (Generator, Plan) {
	t.Helper()
	g, p, err := Describe(c, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return g, p
}

func TestDeterministicClosedForms(t *testing.T) {
	c := load(t, "ny7_shape.config.yaml")
	g, p := detBuf(t, c)
	if p.Scenarios != 7 {
		t.Fatalf("%d scenarios", p.Scenarios)
	}
	start := c.Curve.Values
	sc := func(k int) *ScenarioBuf {
		b := newBuf(p)
		if err := g.Generate(k, b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	s1, s2, s3, s4, s5, s7 := sc(1), sc(2), sc(3), sc(4), sc(5), sc(7)
	for j := range start {
		near(t, "level, month 240", s1.Rates[240][j], start[j], 1e-15)
		near(t, "scenario 2 month 120", s2.Rates[120][j], start[j]+0.05, 1e-12)
		near(t, "scenario 2 holds", s2.Rates[240][j], start[j]+0.05, 1e-12)
		near(t, "scenario 2 month 1", s2.Rates[1][j], start[j]+0.005/12, 1e-15)
		near(t, "scenario 3 month 60", s3.Rates[60][j], start[j]+0.05, 1e-12)
		near(t, "scenario 3 back at month 120", s3.Rates[120][j], start[j], 1e-12)
		near(t, "pop-up month 0", s4.Rates[0][j], start[j], 0)
		near(t, "pop-up month 1", s4.Rates[1][j], start[j]+0.03, 1e-15)
		near(t, "pop-down month 1", s7.Rates[1][j], max(start[j]-0.03, 0.005), 1e-15)
		// down 0.5% a year for 10 years meets the 0.5% floor
		near(t, "scenario 5 floored", s5.Rates[120][j], max(start[j]-0.05, 0.005), 1e-12)
	}
	if s5.Rates[120][0] != 0.005 {
		t.Errorf("the floor does not bind at the 1y: %v", s5.Rates[120][0])
	}
	if lv := s2.Levels[12][0]; math.Abs(lv-1.04) > 1e-12 {
		t.Errorf("equity level at month 12 = %v, want 1.04", lv)
	}
}

func TestDeterministicTwistAndFlat(t *testing.T) {
	dir := t.TempDir()
	def := `name: twist
grading: annual
scenarios:
  - {number: 1, name: flat, steps: []}
  - number: 2
    name: twist
    steps: [{months: 120, shift_per_year: {1y: -0.0015, 30y: 0.0015}}]
`
	os.WriteFile(filepath.Join(dir, "def.yaml"), []byte(def), 0o644)
	cfg := "generator: deterministic\nmonths: 132\nvaluation_date: 2026-01-31\nstarting_curve:\n  values: {3m: 0.03, 1y: 0.04, 10y: 0.045, 30y: 0.05}\ndeterministic: {definition: def.yaml}\noutput: {interest: out.yaml}\n"
	os.WriteFile(filepath.Join(dir, "gen.yaml"), []byte(cfg), 0o644)
	c, err := Load(filepath.Join(dir, "gen.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	g, p := detBuf(t, c)
	b := newBuf(p)
	g.Generate(1, b)
	for m := range b.Rates {
		for j := range c.Curve.Values {
			if b.Rates[m][j] != c.Curve.Values[j] {
				t.Fatalf("the no-step scenario moved at month %d", m)
			}
		}
	}
	g.Generate(2, b)
	// 10 annual steps; the 3m (outside) takes the 1y's shift, the 10y the
	// interpolated one: −0.0015 + (120−12)/(360−12)·0.003.
	w10 := -0.0015 + float64(120-12)/float64(360-12)*0.003
	near(t, "3m at year 10", b.Rates[120][0], 0.03-0.015, 1e-12)
	near(t, "10y at year 10", b.Rates[120][2], 0.045+10*w10, 1e-12)
	near(t, "30y at year 10", b.Rates[120][3], 0.05+0.015, 1e-12)
	near(t, "annual grading: unchanged at month 11", b.Rates[11][3], 0.05, 0)
	near(t, "annual grading: one step at month 12", b.Rates[12][3], 0.0515, 1e-15)
}

func TestShippedDefinitionsLoad(t *testing.T) {
	entries, err := defs.ReadDir("defs")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() == "airg_parameters.yaml" {
			continue
		}
		tenors := []scenarios.Tenor{{Label: "1y", Months: 12}, {Label: "10y", Months: 120}, {Label: "30y", Months: 360}}
		if _, err := LoadDefinition("embed:defs/"+e.Name(), tenors); err != nil {
			t.Errorf("%s: %v", e.Name(), err)
		}
	}
}

// --- forward ---

func forwardConfig(t *testing.T, curve string, shifts string) *Config {
	t.Helper()
	c, err := configText(t, "generator: forward\nmonths: 240\nvaluation_date: 2026-01-31\nstarting_curve:\n"+curve+"forward: {shifts: "+shifts+"}\noutput: {interest: out.yaml}\n")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestForwardFlat(t *testing.T) {
	c := forwardConfig(t, "  values: {1y: 0.05, 10y: 0.05, 30y: 0.05}\n", "[0]")
	g, p := detBuf(t, c)
	b := newBuf(p)
	g.Generate(1, b)
	for m := range b.Rates {
		for j := range b.Rates[m] {
			near(t, "flat 5%", b.Rates[m][j], 0.05, 1e-12)
		}
	}
}

func TestForwardIdentities(t *testing.T) {
	c := load(t, "forward.yaml")
	c.Forward.Floor = nil
	g, p := detBuf(t, c)
	b := newBuf(p)
	g.Generate(1, b)
	for j := range c.Curve.Values {
		near(t, "par in, par out at month 0 ("+c.Curve.Tenors[j].Label+")", b.Rates[0][j], c.Curve.Values[j], 1e-10)
	}
	fg := g.(*forwardGen)
	// The forward at month t reprices a t-month deferred zero: D(t+τ)/D(t).
	for _, tt := range []int{1, 12, 37, 120} {
		for _, tau := range []int{6, 24, 120} {
			f := forwardSpot(fg.disc, tt, tau)
			got := math.Pow(1+f, -float64(tau)/12)
			near(t, "deferred zero", got, fg.disc[tt+tau]/fg.disc[tt], 1e-12)
		}
	}
	// Annual effective spot input: month 0 reproduces the curve.
	c2 := forwardConfig(t, "  values: {3m: 0.03, 1y: 0.035, 5y: 0.04, 30y: 0.045}\n", "[0]")
	g2, p2 := detBuf(t, c2)
	b2 := newBuf(p2)
	g2.Generate(1, b2)
	for j := range c2.Curve.Values {
		near(t, "spot month 0", b2.Rates[0][j], c2.Curve.Values[j], 1e-12)
	}
}

func TestForwardShiftThenFloor(t *testing.T) {
	c := forwardConfig(t, "  values: {1y: 0.004, 10y: 0.02, 30y: 0.03}\n", "[0, 0.01, -0.01]")
	fl := 0.0
	c.Forward.Floor = &fl
	g, p := detBuf(t, c)
	base, up, down := newBuf(p), newBuf(p), newBuf(p)
	g.Generate(1, base)
	g.Generate(2, up)
	g.Generate(3, down)
	near(t, "up = base + 1%", up.Rates[60][1], base.Rates[60][1]+0.01, 1e-15)
	near(t, "down floored at 0", down.Rates[0][0], 0, 0) // 0.004 − 0.01, then the floor
	near(t, "down unfloored", down.Rates[60][2], base.Rates[60][2]-0.01, 1e-15)
}

// --- AIRG ---

func airgGenFor(t *testing.T) *airgGen {
	t.Helper()
	c := load(t, "airg.yaml")
	g, err := newAIRG(c)
	if err != nil {
		t.Fatal(err)
	}
	return g.(*airgGen)
}

func zeroShocks(int, *[3]float64) {}

func TestAIRGMeanReversionPointFromHistory(t *testing.T) {
	h, err := readHistory(td + "ust20_history.csv")
	if err != nil {
		t.Fatal(err)
	}
	// The workbook's MRP sheet, "NAIC MRP Rounded", at these starting dates.
	// 2026-01-31 is past the history (it ends 2024-12, so has no 2025-12):
	// the latest December, 2024-12, is read instead (SPEC_F1a).
	for _, c := range []struct {
		date string
		want float64
	}{{"2024-12-31", 0.0375}, {"2023-06-30", 0.0325}, {"2010-01-31", 0.05}, {"1990-07-31", 0.09}, {"1961-03-31", 0.035}, {"2026-01-31", 0.04}} {
		d, _ := time.Parse("2006-01-02", c.date)
		got, err := naicMRP(h, d)
		if err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("MRP at %s = %v, want %v", c.date, got, c.want)
		}
	}
	if g := airgGenFor(t); g.mrp != 0.0375 {
		t.Errorf("the config's MRP = %v", g.mrp)
	}
}

func TestAIRGParametersDefault(t *testing.T) {
	p, err := LoadAIRGParameters("default")
	if err != nil {
		t.Fatal(err)
	}
	if p.Beta1 != 0.00509 || p.Psi != 0.25164 || p.Correl12 != -0.19197 || p.Equity[3].MaxVolAfter != 1.1387 || p.Bond[2].Duration != 5.81293 || p.FundCorrelation[9][10] != 0.697 {
		t.Errorf("default parameters: %+v", p)
	}
	// A copy on disk reads the same.
	raw, _ := defs.ReadFile("defs/airg_parameters.yaml")
	path := filepath.Join(t.TempDir(), "p.yaml")
	os.WriteFile(path, raw, 0o644)
	q, err := LoadAIRGParameters(path)
	if err != nil {
		t.Fatal(err)
	}
	if q.Sigma3 != p.Sigma3 || q.Equity[0] != p.Equity[0] {
		t.Error("the file copy reads differently")
	}
	os.WriteFile(path, []byte(strings.Replace(string(raw), "beta1: 0.00509", "beta1: 0.00509\n  bogus: 1", 1)), 0o644)
	if _, err := LoadAIRGParameters(path); err == nil {
		t.Error("an unknown parameter loaded")
	}
}

func TestAIRGZeroShocksConverge(t *testing.T) {
	g := airgGenFor(t)
	cv := g.curves(1800, zeroShocks)
	long, short := cv[1800][airgLong], cv[1800][airgShort]
	near(t, "long rate → MRP", long, g.mrp, 2e-4)
	near(t, "slope → tau2", long-short, g.p.Tau2, 2e-4)
	// Month 0 is the starting curve.
	for i := range g.start {
		if cv[0][i] != g.start[i] {
			t.Errorf("month 0 point %d = %v", i, cv[0][i])
		}
	}
}

func TestAIRGOneMonthByHand(t *testing.T) {
	g := airgGenFor(t)
	p := g.p
	z := [3]float64{0.7, -1.1, 0.4}
	cv := g.curves(1, func(_ int, out *[3]float64) { *out = z })
	// The workbook's equations, written out again.
	L0 := math.Log(0.0486)
	D0 := 0.0486 - 0.0416
	V0 := math.Log(0.0287)
	V1 := (1-0.04001)*V0 + 0.04001*math.Log(0.0287) + 0.11489*z[2]
	L1 := math.Max(math.Log(0.0115), math.Min(math.Log(0.18), (1-0.00509)*L0+0.00509*math.Log(0.0375)+0.25164*(0.01-D0))) + math.Exp(V1)*z[0]
	D1 := (1-0.02685)*D0 + 0.02685*0.01 + 0.0002*(L0-math.Log(0.0375)) + 0.04148*z[1]*math.Exp(L0)
	long, short := math.Exp(L1), math.Exp(L1)-D1
	ns := g.nelsonSiegel(short, long)
	for i := range ns {
		want := math.Max(ns[i]+11.0/12*g.fit[i], 0.0001)
		near(t, "month 1 point", cv[1][i], want, 1e-15)
	}
	near(t, "1y is the short rate", cv[1][airgShort], short+11.0/12*g.fit[airgShort], 1e-15)
	_ = p
}

func TestAIRGFloors(t *testing.T) {
	g := airgGenFor(t)
	// Large negative shocks: the short rate floor and the curve floor hold.
	cv := g.curves(240, func(_ int, z *[3]float64) { *z = [3]float64{-3, 3, 2} })
	for m := range cv {
		for i, r := range cv[m] {
			if r < g.p.CurveFloor {
				t.Fatalf("month %d point %d = %v under the floor", m, i, r)
			}
		}
	}
	// The soft cap: before the shock the log long rate is at most ln 18%.
	cv = g.curves(600, func(_ int, z *[3]float64) { *z = [3]float64{3, 0, 0} })
	if cv[600][airgLong] > 0.18*math.Exp(math.Exp(math.Log(0.0287))*3)*1.0001 {
		t.Errorf("long rate %v past the soft cap's reach", cv[600][airgLong])
	}
}

func TestAIRGFundsZeroShocks(t *testing.T) {
	g := airgGenFor(t)
	n := 24
	cv := g.curves(n, zeroShocks)
	levels := grid(n+1, len(g.funds))
	g.fundLevels(cv, levels, func(int, []float64) {})
	// The equity drift path, by hand: the volatility reverts with no shock.
	e := g.p.Equity[0]
	vol, w := e.InitialVol, 1.0
	for m := 1; m <= n; m++ {
		lv := (1-e.MeanReversion)*math.Log(vol) + e.MeanReversion*math.Log(e.TargetVol)
		vol = math.Max(e.MinVol, math.Min(e.MaxVolAfter, math.Min(e.MaxVolBefore, math.Exp(lv))))
		w *= math.Exp((e.A + e.B*vol + e.C*vol*vol) / 12)
	}
	near(t, "us_equity drift", levels[n][0], w, 1e-12)
	// Money market with no shock: f (r + spread) − duration Δr each month.
	b := g.p.Bond[0]
	w = 1
	for m := 1; m <= n; m++ {
		w *= 1 + b.MonthlyFactor*(cv[m-1][0]+b.Spread) + b.Duration*(cv[m-1][0]-cv[m][0])
	}
	near(t, "money market", levels[n][4], w, 1e-12)
}

func TestAIRGZeroVolatilityFundDeterministic(t *testing.T) {
	g := airgGenFor(t)
	g.p.Equity[1].LogVolSD = 0
	g.p.Equity[1].InitialVol = 0.15
	g.p.Equity[1].TargetVol = 0.15
	n := 12
	cv := g.curves(n, zeroShocks)
	a, b := grid(n+1, 9), grid(n+1, 9)
	g.fundLevels(cv, a, g.fundShocks(1))
	g.fundLevels(cv, b, g.fundShocks(2))
	// The volatility path is the same; only the return shock differs.
	e := g.p.Equity[1]
	if a[n][1] == b[n][1] {
		t.Error("return shocks have no effect")
	}
	// With no volatility at all it is deterministic: e^{A/12} a month.
	g.p.Equity[1].MinVol, g.p.Equity[1].InitialVol = 0, 0
	g.fundLevels(cv, a, g.fundShocks(1))
	g.fundLevels(cv, b, g.fundShocks(2))
	if a[n][1] != b[n][1] {
		t.Errorf("zero volatility fund: %v and %v", a[n][1], b[n][1])
	}
	near(t, "zero volatility fund", a[n][1], math.Exp(e.A*float64(n)/12), 1e-14)
}

func TestAIRGFundShockCorrelation(t *testing.T) {
	g := airgGenFor(t)
	const n = 10_000
	z := make([]float64, 11)
	var s [11]float64
	var ss [11][11]float64
	for k := 1; k <= n; k++ {
		g.fundShocks(k)(1, z)
		for i := range z {
			s[i] += z[i]
			for j := range z {
				ss[i][j] += z[i] * z[j]
			}
		}
	}
	for i := 0; i < 11; i++ {
		for j := 0; j < i; j++ {
			ci := ss[i][i]/n - s[i]*s[i]/n/n
			cj := ss[j][j]/n - s[j]*s[j]/n/n
			r := (ss[i][j]/n - s[i]*s[j]/n/n) / math.Sqrt(ci*cj)
			want := g.p.FundCorrelation[i][j]
			near(t, "fund shock correlation", r, want, 4*(1-want*want)/math.Sqrt(n))
		}
	}
}

// The starting curve and the rate history are headed CSVs (SPEC_D1b): the
// header in any case, whitespace-only lines skipped, and line numbers right
// after a quoted cell over two lines.
func TestCurveAndHistoryCSVLines(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := write("history.csv", "DATE,rate\n2020-01,\"0.04\n\"\n2020-02,abc\n")
	if _, err := readHistory(p); err == nil || err.Error() != p+`: line 4: rate "abc" is not a number` {
		t.Errorf("history: %v", err)
	}
}

// The snapshot's shock sets name the deterministic aliases by
// scenarios.DeterministicAliases: the same names as the registry's aliases.
func TestDeterministicAliases(t *testing.T) {
	var names []string
	for n := range aliases {
		names = append(names, n)
	}
	slices.Sort(names)
	if !slices.Equal(names, scenarios.DeterministicAliases) {
		t.Errorf("aliases %v, scenarios.DeterministicAliases %v", names, scenarios.DeterministicAliases)
	}
}
