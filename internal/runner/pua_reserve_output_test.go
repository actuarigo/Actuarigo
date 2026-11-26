package runner

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestPUAReserveOutputRegistry(t *testing.T) {
	p := &projection.PUAReserveFlows{Reserve: []float64{123.5}, Opening: 100}
	a := projection.NewAggregate(1)
	a.PUAReserve = p
	res := projection.RunResult{Groups: map[string]*projection.Aggregate{projection.TotalGroup: a}}
	o := &outCtx{res: res, months: 1, flows: &projection.CashFlows{PUAReserve: p}}
	found := false
	for _, f := range featureOutputs {
		if f.name != "pua_reserve" {
			continue
		}
		found = true
		for _, table := range []outTable{outCashFlows, outDetail} {
			rows := f.cols(table, o)
			if rows == nil || !slices.Equal(rows(0), []string{"pua_reserve_eom"}) {
				t.Fatal("missing PUA column")
			}
			want := "123.500000"
			if table == outDetail {
				want = "123.5000000000"
			}
			if !slices.Equal(rows(1), []string{want}) {
				t.Fatalf("PUA row %v", rows(1))
			}
		}
		a.PUAReserve = nil
		o.flows.PUAReserve = nil
		for _, table := range []outTable{outCashFlows, outDetail} {
			if f.cols(table, o) != nil {
				t.Fatal("column added without additions")
			}
		}
	}
	if !found {
		t.Fatal("PUA reserve output not registered")
	}
}
