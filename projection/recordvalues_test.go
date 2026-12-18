package projection

import (
	"reflect"
	"strings"
	"testing"
)

// The values a per-record reserve keeps in flight are a few kilobytes a
// record, whatever the horizon: 20,000 records on 16 workers over 60 years
// hold under 50 MB, well within the limit. The monthly detail of the same
// run is sized as it always was (each policy's whole monthly output), and
// still refused.
func TestRecordValuesInFlight(t *testing.T) {
	e, _ := reuseEngine(t, reuseLines[0])
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg := s.Config(&Line{Product: reuseLines[0].product})
	cfg.HorizonMonths = 720
	e, err = NewEngine(e.basis, cfg)
	if err != nil {
		t.Fatal(err)
	}
	all := func(ModelPoint) bool { return true }
	values := RunOptions{Detail: all, DetailValues: true, Records: 20000}
	need, each := e.InFlightDetail(16, DefaultBatchSize, values)
	if need >= 50<<20 || need != 20000*each {
		t.Errorf("values kept for 20,000 records on 16 workers: %d bytes (%d a record), want under 50 MB", need, each)
	}
	if err := e.CheckInFlight(16, DefaultBatchSize, values); err != nil {
		t.Errorf("values kept for 20,000 records on 16 workers: %v", err)
	}
	detail := RunOptions{Detail: all, Records: 20000}
	need, each = e.InFlightDetail(16, DefaultBatchSize, detail)
	if flow := sizeOf(reflect.ValueOf(e.NewCashFlows())); each != flow || need != 20000*flow {
		t.Errorf("monthly detail: %d bytes (%d a policy), want 20,000 × %d", need, each, flow)
	}
	err = e.CheckInFlight(16, DefaultBatchSize, detail)
	if err == nil || !strings.HasPrefix(err.Error(), "monthly detail with batch 1000 × 16 workers × 2 needs about ") {
		t.Errorf("monthly detail of 20,000 records on 16 workers: %v, want refused as before", err)
	}
}
