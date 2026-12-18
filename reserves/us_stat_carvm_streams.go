package reserves

// PRODUCT: FDA and FIA (the CARVM and AG35 methods, us_stat_carvm.go and
// us_stat_ag35.go).
// VALUATION BASIS: Legacy us_stat CARVM, AG33 integrated benefit streams:
// the extra elective streams hook.
// REGULATORY REGIME: US statutory; not vetted. These calculations have not been vetted. Do not rely on them for valuation reporting.
// The simplifications to review are listed in us_stat_carvm.go.
//
// The stream kernel (grid.best, us_stat_carvm.go) values surrender,
// annuitization and the free withdrawal streams. This hook gives it any
// further elective stream the contract guarantees: each a list of payments
// by grid point in one or more parts, each part valued on its own plan type
// (as the contract's withdrawals, or as a life annuity on the Plan A rate),
// with the death benefits along the stream, and the guaranteed charge the
// fund takes for the streams' rider (carvmFundCharge, us_stat_carvm_fund.go).
// A GLWB rider's lifetime income streams and its fee in the fund are
// glwbStreams (us_stat_carvm_glwb.go, not vetted).

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// carvmStreams is the extra elective streams hook of a policy's CARVM set-up.
type carvmStreams interface {
	// extra is the extra streams on grid g (its fund, survival and dates
	// filled; point j's policy month is g.month(k, j)) of a valuation k
	// policy months after issue.
	extra(p *carvmPolicy, g *grid, k int) ([]carvmStream, error)
	// fundCharge is the guaranteed charge the fund takes for the streams'
	// rider in every stream (carvmFundCharge), or nil for none.
	fundCharge(p *carvmPolicy) carvmFundCharge
}

// carvmStream is one extra elective stream on a grid: its payments in parts
// and the death benefits along it. The kernel values it as
// Σ_j p_j × pay_j × d_j over every part and point (j = 0 is the valuation
// point), plus Σ_j p_{j−1} × q_j × db_j at the death discount, and takes it
// when it is strictly greater than every stream before it.
type carvmStream struct {
	binding projection.CARVMBinding // what the detail column names when it binds
	t       int                     // the grid point the stream is elected at, for the binding duration
	db      []float64               // death benefit per policy paid at the end of the interval ending at j; nil: none
	parts   []carvmStreamPart
}

// carvmStreamPart is the part of a stream's payments valued on one plan
// type.
type carvmStreamPart struct {
	pay []float64 // payment per policy at grid point j, to the survivors
	// planA says the part is a life annuity valued on the Plan A rate for
	// electionYear policy years from issue to its first payment; false: as
	// the contract's withdrawals (the surrender rate).
	planA        bool
	electionYear int
	// tail, on a Plan A part, is the valuation mortality from the last grid
	// point: its payment there is the annual amount of a life annuity-
	// immediate from that point, converted at the part's rate with its
	// discount (so each deposit year converts at its own rate).
	tail []float64
	d    []float64 // the discount to each grid point: filled by the valuation rates hook
}

// carvmStreamsBand is a band's extra streams options (none today).
type carvmStreamsBand struct{}

// carvmStreamsOptionKeys are the band options the extra streams hook reads
// (none today); they are accepted among the fda band's options.
var carvmStreamsOptionKeys []string

// parseCARVMStreamsBand reads the extra streams options of a band's options
// at key.
func parseCARVMStreamsBand(string, map[string]any) (carvmStreamsBand, []error) {
	return carvmStreamsBand{}, nil
}

// newCARVMStreams is a contract's extra streams hook, or the refusal of a
// contract it cannot value.
func newCARVMStreams(terms *assumptions.PolicyAccountValue, _ *carvmBand) (carvmStreams, error) {
	if terms.GLWB != nil || terms.HasGLWB() {
		return newGLWBStreams(terms)
	}
	return noExtraStreams{}, nil
}

// noExtraStreams is today's: no stream beyond the kernel's own.
type noExtraStreams struct{}

func (noExtraStreams) extra(*carvmPolicy, *grid, int) ([]carvmStream, error) { return nil, nil }

func (noExtraStreams) fundCharge(*carvmPolicy) carvmFundCharge { return nil }

// streamsHook is the policy's extra streams hook (today's when unset).
func (p *carvmPolicy) streamsHook() carvmStreams {
	if p.streams == nil {
		return noExtraStreams{}
	}
	return p.streams
}
