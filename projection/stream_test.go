package projection

import (
	"context"
	"fmt"
	"math"
	"os"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// testBlock reads the shipped 29 test records and basis.
func testBlock(t testing.TB) ([]ModelPoint, *Engine) {
	t.Helper()
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open("../testdata/modelpoints.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	mps, err := ReadInforce(f, standardLayout(t), ProductPreneed)
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(b, s.Config(Line{Product: ProductPreneed}))
	if err != nil {
		t.Fatal(err)
	}
	return mps, e
}

func byPlan(mp ModelPoint) string { return mp.PlanCode }

func runGroups(t *testing.T, e *Engine, mps []ModelPoint, workers, batch int) (RunResult, []string) {
	t.Helper()
	var ids []string
	res, err := e.Run(context.Background(), NewSliceSource(mps), RunOptions{
		Workers: workers, BatchSize: batch, GroupBy: byPlan,
		OnPolicy: func(s Summary) error { ids = append(ids, s.ModelPoint.ID); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return res, ids
}

func TestRunIdenticalForAnyWorkerCount(t *testing.T) {
	mps, e := testBlock(t)
	for _, batch := range []int{1, 4, 1000} {
		ref, refIDs := runGroups(t, e, mps, 1, batch)
		for _, workers := range []int{2, 3, 8, 16} {
			got, ids := runGroups(t, e, mps, workers, batch)
			if fmt.Sprint(ids) != fmt.Sprint(refIDs) {
				t.Fatalf("batch %d, workers %d: policy order differs", batch, workers)
			}
			for k, a := range ref.Groups {
				g := got.Groups[k]
				if g == nil || g.PV != a.PV || g.EndInForce != a.EndInForce ||
					fmt.Sprint(g.DeathBenefits, g.Premiums, g.Expenses, g.InForce) != fmt.Sprint(a.DeathBenefits, a.Premiums, a.Expenses, a.InForce) {
					t.Fatalf("batch %d, workers %d: group %s is not bit-for-bit identical", batch, workers, k)
				}
			}
		}
	}
}

func TestBatchSizeOnlyAffectsRounding(t *testing.T) {
	mps, e := testBlock(t)
	a, _ := runGroups(t, e, mps, 4, 1000)
	b, _ := runGroups(t, e, mps, 4, 3)
	x, y := a.Groups[TotalGroup].PV.OutgoLessPremiums(), b.Groups[TotalGroup].PV.OutgoLessPremiums()
	if math.Abs(x-y) > 1e-12*math.Abs(x) {
		t.Fatalf("batch sizes differ by more than rounding: %v vs %v", x, y)
	}
}

func TestAggregatesEqualSumOfPolicies(t *testing.T) {
	mps, e := testBlock(t)
	res, err := e.Run(context.Background(), NewSliceSource(mps), RunOptions{GroupBy: byPlan, BatchSize: 5})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]*Aggregate{TotalGroup: NewAggregate(e.Months())}
	for _, mp := range mps {
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{mp.PlanCode, TotalGroup} {
			if want[k] == nil {
				want[k] = NewAggregate(e.Months())
			}
			want[k].AddPolicy(&r.Flows, Summary{ModelPoint: r.ModelPoint, PV: r.PV, EndInForce: r.EndInForce})
		}
	}
	if len(res.Groups) != len(want) {
		t.Fatalf("groups %v, want %d", res.GroupKeys(), len(want))
	}
	close := func(a, b float64) bool { return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(b)) }
	for k, w := range want {
		g := res.Groups[k]
		if g.Records != w.Records || g.Policies != w.Policies {
			t.Fatalf("%s: records %d policies %v, want %d %v", k, g.Records, g.Policies, w.Records, w.Policies)
		}
		if !close(g.PV.Total(), w.PV.Total()) || !close(g.PV.Premiums, w.PV.Premiums) {
			t.Fatalf("%s: PV %+v, want %+v", k, g.PV, w.PV)
		}
		for m := 0; m < e.Months(); m++ {
			if !close(g.Net(m), w.Net(m)) || !close(g.InForce[m], w.InForce[m]) {
				t.Fatalf("%s month %d: net %v want %v", k, m, g.Net(m), w.Net(m))
			}
		}
	}
	if res.Groups[TotalGroup].Records != len(mps) {
		t.Fatalf("total records %d, want %d", res.Groups[TotalGroup].Records, len(mps))
	}
}

func TestRunMatchesPreviousRelease(t *testing.T) {
	// PV outgo less premiums for every test record, from the release before
	// streaming was added (output/summary.csv at that point), moved to every
	// cash flow at τ = 0.5 (premiums were at the start of the month): the
	// single premium policies with no premiums left are unchanged.
	// MP3A_F70_GR_ROP0 (from 133.060448), SP_M80_ROP0 (from 864.867322) and
	// MP3A_F65_PAIDUP (from 772.434615) moved when lives stopped running past
	// the end of the mortality table (age 110), which they reach within the
	// horizon. Every record with a growing face moved when the record's face
	// became the face in force on the valuation date (SPEC_39), not at the
	// projection start: one more month's growth from month 0 on (A1_M50_G2
	// from 683.087393). MP5M_M50_GR_ROP5 (from -58.945771) moved when its
	// return of premium became the limited death benefit (SPEC_L2), which
	// returns the premiums paid with no interest (rop_interest was 5%).
	want := map[string]float64{
		"A1_M50_G2":        684.018451,
		"MP3A_M50":         242.196061,
		"MP5M_M50_GR_ROP5": -59.126764,
		"MP3A_F70_GR_ROP0": 133.982733,
		"SP_M80_ROP0":      865.816128,
		"MP5M_M55_INF":     231.075611,
		"MP3A_F65_PAIDUP":  773.552236,
		"MP3Q_M60_MIDYR":   101.154530,
		"MP5M_F50_G0_ROP0": -171.959263,
	}
	mps, e := testBlock(t)
	seen := 0
	_, err := e.Run(context.Background(), NewSliceSource(mps), RunOptions{OnPolicy: func(s Summary) error {
		if w, ok := want[s.ModelPoint.ID]; ok {
			seen++
			if got := math.Round(s.PV.OutgoLessPremiums()*1e6) / 1e6; got != w {
				return fmt.Errorf("%s: %v, want %v", s.ModelPoint.ID, got, w)
			}
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if seen != len(want) {
		t.Fatalf("checked %d records, want %d", seen, len(want))
	}
}

func TestDetailOnlyForRequestedPolicies(t *testing.T) {
	mps, e := testBlock(t)
	var got []string
	_, err := e.Run(context.Background(), NewSliceSource(mps), RunOptions{
		Workers: 4, BatchSize: 3,
		Detail:   func(mp ModelPoint) bool { return mp.ID == "SP_M80_GR" || mp.ID == "A1_F50_G3" },
		OnDetail: func(r Result) error { got = append(got, r.ModelPointID); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got) != "[A1_F50_G3 SP_M80_GR]" {
		t.Fatalf("detail for %v", got)
	}
}

func TestRunStopsOnBadRecord(t *testing.T) {
	mps, e := testBlock(t)
	bad := append([]ModelPoint(nil), mps...)
	bad[17].IssueDate = bad[17].IssueDate.AddDate(5, 0, 0) // after the valuation date
	_, err := e.Run(context.Background(), NewSliceSource(bad), RunOptions{Workers: 4, BatchSize: 2})
	if err == nil {
		t.Fatal("want an error for an issue date after the valuation date")
	}
}

func TestRunCollectsDeferredRecordErrorsAcrossBatches(t *testing.T) {
	mps, e := testBlock(t)
	bad := append([]ModelPoint(nil), mps[:6]...)
	for _, i := range []int{0, 1, 4} {
		bad[i].IssueDate = bad[i].IssueDate.AddDate(100, 0, 0)
	}
	var mu sync.Mutex
	var got int
	result, err := e.Run(context.Background(), NewSliceSource(bad), RunOptions{
		Workers: 2, BatchSize: 2,
		DeferProjectionError: func(ModelPoint, error) bool {
			mu.Lock()
			got++
			mu.Unlock()
			return true
		},
	})
	if err == nil || result.Groups != nil || got != 3 {
		t.Fatalf("run error %v, groups %v, collected %d errors", err, result.Groups != nil, got)
	}
}

// BenchmarkRun10k streams 10,000 policies (mixed features) through the engine.
func BenchmarkRun10k(b *testing.B) {
	mps, e := testBlock(b)
	block := make([]ModelPoint, 10000)
	for i := range block {
		block[i] = mps[i%len(mps)]
		block[i].ID = fmt.Sprint(i)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Run(context.Background(), NewSliceSource(block), RunOptions{GroupBy: byPlan}); err != nil {
			b.Fatal(err)
		}
	}
}
