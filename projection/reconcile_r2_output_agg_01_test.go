//go:build audit

package projection

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

// output-agg audit: the in-flight bound measured a fresh NewAggregate (and a
// fresh NewCashFlows), whose feature sub-aggregates and flows are nil until
// a policy is added. A real FIA+GLWB group's aggregate, and a real policy's
// detail flows, are larger, so MaxGroups and CheckInFlight under-counted:
// a limit between the fresh and the real size admitted the run. The run
// now measures as it goes (groupLimit, checkDetail): such a limit refuses
// it.
func TestAuditInFlightUndercount(t *testing.T) {
	e, mp := poolsEngine(t, []float64{0.5}, 100)
	fresh := e.AggregateBytes()
	freshFlow := sizeOf(reflect.ValueOf(e.NewCashFlows()))
	run := func(group bool) (RunResult, []Result, error) {
		var detail []Result
		opt := RunOptions{Workers: 1, BatchSize: 1, Records: 1}
		if group {
			opt.GroupBy = func(m ModelPoint) string { return m.ID }
		} else {
			opt.Detail = func(ModelPoint) bool { return true }
			opt.OnDetail = func(d Result) error { detail = append(detail, d); return nil }
		}
		r, err := e.Run(context.Background(), NewSliceSource([]ModelPoint{mp}), opt)
		return r, detail, err
	}
	r, _, err := run(true)
	if err != nil {
		t.Fatal(err)
	}
	real := sizeOf(reflect.ValueOf(r.Groups[mp.ID]))
	_, detail, err := run(false)
	if err != nil {
		t.Fatal(err)
	}
	realFlow := sizeOf(reflect.ValueOf(&detail[0].Flows))
	t.Logf("months %d; AggregateBytes (fresh) %d; one FIA+GLWB group's aggregate %d (x%.2f)", e.n, fresh, real, float64(real)/float64(fresh))
	t.Logf("NewCashFlows (fresh) %d; one FIA+GLWB policy's detail flows %d (x%.2f)", freshFlow, realFlow, float64(realFlow)/float64(freshFlow))
	if real <= fresh || realFlow <= freshFlow {
		t.Fatal("fixture: the features' storage should make the real sizes larger than the fresh ones")
	}
	if g := GroupBytes(r); g < real {
		t.Errorf("the run counts %d bytes a group, its group holds %d", g, real)
	}

	// One group and the batch in flight are two aggregates: a limit that
	// holds two fresh ones but not two real ones must refuse the run.
	restore := SetInFlightLimitForTest(2*real - 1)
	_, _, err = run(true)
	restore()
	var tooMany *TooManyGroupsError
	if !errors.As(err, &tooMany) {
		t.Errorf("a group's aggregate holds %d bytes, but the limit %d (two groups) admitted the run counting %d each: %v", real, 2*real-1, fresh, err)
	}
	// One policy's detail in flight: a limit above the fresh flows but
	// below the real ones must refuse it.
	restore = SetInFlightLimitForTest(realFlow - 1)
	_, _, err = run(false)
	restore()
	if err == nil {
		t.Errorf("a policy's detail holds %d bytes, but the limit %d admitted it counting %d", realFlow, realFlow-1, freshFlow)
	}
}
