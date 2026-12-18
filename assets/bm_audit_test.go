//go:build audit

package assets

import (
	"math"
	"reflect"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

type auditRunOffTrace struct {
	RunOff
	starts *[]float64
	seen   map[*Result]bool
}

// Value records the starting assets of each distinct trial projection the
// solve reads, in order (a projection read twice counts once).
func (r auditRunOffTrace) Value(p *Result, liabs []float64) (float64, error) {
	if p.trial && !r.seen[p] {
		r.seen[p] = true
		*r.starts = append(*r.starts, startValue(p))
	}
	return r.RunOff.Value(p, liabs)
}

func traceSolve(t *testing.T, c *Config, liabs []float64, ro RunOff) (SolveResult, []float64) {
	t.Helper()
	var starts []float64
	r := toleranceSolve(t, c, liabs, auditRunOffTrace{ro, &starts, map[*Result]bool{}})
	return r, starts
}

// The cold search (main at d06c474: f(0), a bracket about [0, 2], then the
// grid) made 6 trial projections on this fixture, [0, 20m, 10m, 5m,
// 5.062m, 5.063m], before settling at 5,063,000, the smallest funded point
// on the 1,000 grid (closed form 5,062,212.53). A rerun told that answer (a
// coupled block's next pass) made 4: 0, 20m, then the answer and the grid
// point below it.
const (
	coldTrials      = 6
	coldRerunTrials = 4
	coldAnswer      = 5_063_000.00
)

// TestAuditRunOffDoesNotStartCold (LIM-EBS-021): the run-off solve starts at
// the assets held (10m) and from a previous answer when it has one, makes
// fewer trial projections than the cold search, and settles at the same
// answer.
func TestAuditRunOffDoesNotStartCold(t *testing.T) {
	c, liabs, closed := toleranceFixture(t)
	r, starts := traceSolve(t, c, liabs, RunOff{Tolerance: 1000})
	t.Logf("first solve: %d trials %v, settled at %.2f", len(starts), starts, r.StartMarketValue)
	if len(starts) == 0 || starts[0] < 2_500_000 || starts[0] > 15_000_000 {
		t.Errorf("first trial %v, want it near the 10,000,000 held", starts)
	}
	if len(starts) >= coldTrials {
		t.Errorf("%d trial projections, the cold search's %d: no saving", len(starts), coldTrials)
	}
	if math.Abs(r.StartMarketValue-coldAnswer) > 0.005 || math.Abs(r.StartMarketValue-closed) > 1000 {
		t.Errorf("settled at %.2f, the cold search's answer is %.2f (closed form %.2f)", r.StartMarketValue, coldAnswer, closed)
	}
	again, starts := traceSolve(t, c, liabs, RunOff{Tolerance: 1000, start: r.Scale})
	t.Logf("rerun told %.6f: %d trials %v, settled at %.2f", r.Scale, len(starts), starts, again.StartMarketValue)
	if len(starts) == 0 || math.Abs(starts[0]-r.StartMarketValue) > 0.005 {
		t.Errorf("the rerun's first trial %v, want the previous answer %.2f", starts, r.StartMarketValue)
	}
	if len(starts) >= coldRerunTrials {
		t.Errorf("rerun: %d trial projections, the cold search's %d: no saving", len(starts), coldRerunTrials)
	}
	if again.StartMarketValue != r.StartMarketValue {
		t.Errorf("rerun settled at %.2f, first solve at %.2f", again.StartMarketValue, r.StartMarketValue)
	}
}

func TestAuditCollarKeepsOnlyScenarioValues(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\n")
	var liabs [][]float64
	for k := 1; k <= 10; k++ {
		liabs = append(liabs, flowAt(12, map[int]float64{12: -10 * float64(k)}))
	}
	col := &Collar{Width: .02, Statistic: Statistic{Kind: StatisticCTE, Level: .70}, Discount: Discount{Kind: DiscountEarnedRate}, EarnedBaseShare: CollarEarnedBaseShareDefault}
	r, err := SolveSet(repeatConfig(c, 10), setOpts(c, liabs...), col)
	if err != nil || !r.Settled || len(r.PerScenario) != 10 || r.Reserve != 90 {
		t.Fatalf("invalid solve: %v, %s, reserve %v", err, r.Reason, r.Reserve)
	}
	if len(r.Results) > 1 && r.Results[1] != nil {
		t.Fatalf("ten scalar scenario reserves are present, but so are %d full asset results (%d monthly market values in scenario 2)", len(r.Results), len(r.Results[1].MarketValue))
	}
}

func TestAuditTrialDoesNotPriceMonthsWithoutSales(t *testing.T) {
	c := solveFixture(t, tradingRows(12), "", tradingStrategy+noBorrowing)
	liabs := make([]float64, 12)
	a, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 12, LiabilityCashFlow: liabs, OpeningCash: 100000, trial: true})
	if err != nil {
		t.Fatal(err)
	}
	priced := 0
	for m, mv := range a.MarketValue {
		if a.SalesProceeds[m] != 0 {
			t.Fatal("unintended sale in positive cash fixture")
		}
		if mv != 0 {
			priced++
		}
	}
	if priced != 0 {
		t.Fatalf("no sales and no requested market series, yet %d trial months have market values", priced)
	}
}

func TestAuditParCurvePrebuiltReadsDoNotLock(t *testing.T) {
	def := scenarios.RateDefinition{Type: scenarios.RatePar, Compounding: scenarios.CompoundSemiannual}
	c := definedCurve([]int{12, 60}, []float64{.05, .05}, def)
	want := c.Rate(0, 24)
	if c.conv == nil || len(c.conv.byMonth) == 0 || len(c.conv.byMonth[0]) == 0 || want <= 0 {
		t.Fatal("expected a prebuilt par month")
	}
	// The conversion holds no lock a lookup could wait for.
	ct := reflect.TypeOf(*c.conv)
	for i := range ct.NumField() {
		if f := ct.Field(i); f.Type == reflect.TypeOf(sync.Mutex{}) || f.Type == reflect.TypeOf(sync.RWMutex{}) {
			t.Fatalf("lookup for an already bootstrapped month waits for the conversion mutex (%s)", f.Name)
		}
	}
	// Concurrent lookups (run with -race) read the same prebuilt value.
	var wg sync.WaitGroup
	got := make([]float64, 8)
	for i := range got {
		wg.Add(1)
		go func() { defer wg.Done(); got[i] = c.Rate(0, 24) }()
	}
	wg.Wait()
	for _, g := range got {
		if g != want {
			t.Fatalf("rate %v, want %v", g, want)
		}
	}
}
