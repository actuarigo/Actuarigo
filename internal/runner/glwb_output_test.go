package runner

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// A line listing GLWB designs adds each design's columns after the line's,
// in the designs' order, 0 for a group without the design; a line with one
// block adds none.
func TestGLWBDesignColumns(t *testing.T) {
	agg := func(withdrawals float64, designs ...*projection.GLWBAggregate) *projection.Aggregate {
		a := projection.NewAggregate(1)
		g := &projection.GLWBAggregate{Withdrawals: []float64{withdrawals}, Fees: []float64{0}, Payments: []float64{0}, BaseEOM: []float64{0}, ZeroAV: []float64{0},
			PVPayments: withdrawals, ByDesign: designs}
		a.GLWB = g
		return a
	}
	design := func(name string, order int, withdrawals float64) *projection.GLWBAggregate {
		return &projection.GLWBAggregate{Withdrawals: []float64{withdrawals}, Fees: []float64{0}, Payments: []float64{0}, BaseEOM: []float64{0}, ZeroAV: []float64{0},
			PVPayments: withdrawals, Design: name, DesignOrder: order}
	}
	res := projection.RunResult{Groups: map[string]*projection.Aggregate{
		"fia":                 agg(30, design("INC5", 0, 10), design("INC7", 1, 20)),
		"fia_one":             agg(5),
		projection.TotalGroup: agg(35, design("INC5", 0, 10), design("INC7", 1, 20)),
	}}
	o := &outCtx{res: res, months: 1}
	cols := glwbColumns(outCashFlows, o)
	head := cols(0)
	want := []string{"glwb_withdrawals", "glwb_fees", "glwb_payments", "glwb_benefit_base_eom", "glwb_inforce_zero_av",
		"glwb_INC5_withdrawals", "glwb_INC5_fees", "glwb_INC5_payments", "glwb_INC5_benefit_base_eom", "glwb_INC5_inforce_zero_av",
		"glwb_INC7_withdrawals", "glwb_INC7_fees", "glwb_INC7_payments", "glwb_INC7_benefit_base_eom", "glwb_INC7_inforce_zero_av"}
	if !slices.Equal(head, want) {
		t.Fatalf("header %q", head)
	}
	// Groups in key order: fia, fia_one, total.
	for n, w := range map[int][3]string{1: {"30.000000", "10.000000", "20.000000"}, 2: {"5.000000", "0.000000", "0.000000"}} {
		row := cols(n)
		if row[0] != w[0] || row[5] != w[1] || row[10] != w[2] {
			t.Errorf("row %d: %q", n, row)
		}
	}
	sum := glwbColumns(outSummary, o)
	if h := sum(0); !slices.Equal(h, []string{"pv_glwb_payments", "pv_glwb_INC5_payments", "pv_glwb_INC7_payments"}) {
		t.Fatalf("summary header %q", h)
	}
	if r := sum(2); !slices.Equal(r, []string{"5.000000", "0.000000", "0.000000"}) {
		t.Errorf("summary of the one block's group: %q", r)
	}
	// One block: the line's columns only.
	one := &outCtx{res: projection.RunResult{Groups: map[string]*projection.Aggregate{"fia": agg(5), projection.TotalGroup: agg(5)}}, months: 1}
	if h := glwbColumns(outCashFlows, one)(0); len(h) != 5 {
		t.Errorf("one block: %q", h)
	}
}
