package projection

import (
	"fmt"
	"reflect"
	"strconv"
	"sync/atomic"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The memory a run holds in flight is bounded by yamlx.MaxInFlightBytes:
// the groups' aggregates, counted as they are merged (a run cannot know
// its groups before it projects: seriatim runs, new business and detail
// keep records alone, and grouping gives up on unique records), and the
// batches' monthly detail, estimated before the run starts. An aggregate's
// and a policy's flows' sizes are measured on allocated ones over the run's
// months. A policy's optional features (an FIA's strategies, a GLWB, riders)
// allocate their storage only when projected, so the run measures as it
// goes too: the total aggregate after each merge, which holds every
// feature's storage any group does (groupLimit), and each policy's detail
// as it is kept, before it is queued (checkDetail).

// testInFlightLimit is a test's lower limit in place of
// yamlx.MaxInFlightBytes; 0 is none.
var testInFlightLimit atomic.Int64

// InFlightLimit is the in-flight memory limit: yamlx.MaxInFlightBytes, or a
// test's lower one.
func InFlightLimit() int64 {
	if v := testInFlightLimit.Load(); v > 0 {
		return v
	}
	return yamlx.MaxInFlightBytes
}

// SetInFlightLimitForTest lowers the in-flight memory limit, so a test can
// reach it with a small run; it returns a function that restores it. For
// tests only.
func SetInFlightLimitForTest(bytes int64) (restore func()) {
	prev := testInFlightLimit.Swap(bytes)
	return func() { testInFlightLimit.Store(prev) }
}

// AggregateBytes is the memory of one group's aggregate over the engine's
// months.
func (e *Engine) AggregateBytes() int64 { return sizeOf(reflect.ValueOf(NewAggregate(e.n))) }

// MaxGroups is the most groups a run of e may merge before their
// aggregates pass the in-flight limit, before anything is projected.
func (e *Engine) MaxGroups() int {
	return int(InFlightLimit() / max(e.AggregateBytes(), 1))
}

// MaxGroupsOf is MaxGroups once res is projected: each group counted at its
// total aggregate's size (GroupBytes) when larger.
func (e *Engine) MaxGroupsOf(res RunResult) int {
	return int(InFlightLimit() / max(e.AggregateBytes(), GroupBytes(res), 1))
}

// GroupBytes is the size of res's total aggregate, which holds the storage
// of every feature any of its groups holds: what a run counts for each of
// its groups once merged (groupLimit). 0 without one.
func GroupBytes(res RunResult) int64 {
	if g := res.Groups[TotalGroup]; g != nil {
		return sizeOf(reflect.ValueOf(g))
	}
	return 0
}

// groupLimit is the bytes a run counts for each group's aggregate: a fresh
// aggregate's to start, then the total aggregate's as its features'
// storage grows (merges run in order, so a run's refusal does not depend
// on its workers).
type groupLimit struct{ each int64 }

func (l *groupLimit) max() int { return int(InFlightLimit() / max(l.each, 1)) }

// grew measures the total aggregate after a merge and reports whether it
// is larger than each, taking its size.
func (l *groupLimit) grew(total *Aggregate) bool {
	if b := sizeOf(reflect.ValueOf(total)); b > l.each {
		l.each = b
		return true
	}
	return false
}

// CheckInFlight estimates the monthly detail a run holds in flight, and
// errors when it passes the limit: up to 2 × workers batches are in flight,
// each holding the detail of up to batch policies (fewer when the run has
// fewer records, or wants fewer: opt.Records, opt.DetailMax). With
// opt.DetailValues each policy's detail is its RecordValues, not its
// monthly output (InFlightDetail). The batch size is part of the run's
// definition (it fixes the summation order), so it is never lowered here:
// the error says what to change.
func (e *Engine) CheckInFlight(workers, batch int, opt RunOptions) error {
	need, flow := e.InFlightDetail(workers, batch, opt)
	if limit := InFlightLimit(); need > limit {
		if opt.DetailValues {
			return fmt.Errorf("the values kept per record with batch %d × %d workers × 2 need about %s (%s a policy), over the limit of %s: use a smaller batch or fewer workers",
				batch, workers, fmtBytes(need), fmtBytes(flow), fmtBytes(limit))
		}
		return fmt.Errorf("monthly detail with batch %d × %d workers × 2 needs about %s (%s a policy over %d months), over the limit of %s: use a smaller batch (-batch 100), fewer workers, or list fewer detail policies",
			batch, workers, fmtBytes(need), fmtBytes(flow), e.n, fmtBytes(limit))
	}
	return nil
}

// InFlightDetail is CheckInFlight's estimate: the bytes the batches in
// flight hold of the detail opt.Detail wants, and each policy's (its
// monthly output, or with opt.DetailValues its RecordValues). Without
// Detail, none.
func (e *Engine) InFlightDetail(workers, batch int, opt RunOptions) (need, each int64) {
	if opt.Detail == nil {
		return 0, 0
	}
	held := e.detailHeld(workers, batch, opt)
	if opt.DetailValues {
		each = sizeOf(reflect.ValueOf(RecordValues{}))
	} else {
		each = sizeOf(reflect.ValueOf(e.NewCashFlows()))
	}
	return int64(held) * each, each
}

// detailHeld is the most policies' detail the batches in flight hold: up
// to 2 × workers batches of batch policies, no more than the run has or
// wants (opt.Records, opt.DetailMax); 0 without detail.
func (e *Engine) detailHeld(workers, batch int, opt RunOptions) int {
	if opt.Detail == nil {
		return 0
	}
	held := 2 * workers * batch
	if opt.Records > 0 {
		held = min(held, opt.Records)
	}
	if opt.DetailMax > 0 {
		held = min(held, opt.DetailMax)
	}
	return held
}

// checkDetail measures a policy's detail flows as kept, with the storage
// of the features it projected, and errors when held policies of that size
// pass the limit: CheckInFlight's check on the measured size (a fresh
// buffer's has no feature storage). A policy is checked by its own size, so
// whether a run is refused does not depend on its workers' order.
func (e *Engine) checkDetail(f *CashFlows, held int) error {
	each := sizeOf(reflect.ValueOf(f))
	if limit := InFlightLimit(); int64(held)*each > limit {
		return fmt.Errorf("monthly detail with %d policies in flight needs about %s (%s a policy over %d months, with its features), over the limit of %s: use a smaller batch (-batch 100), fewer workers, or list fewer detail policies",
			held, fmtBytes(int64(held)*each), fmtBytes(each), e.n, fmtBytes(limit))
	}
	return nil
}

// TooManyGroupsError is a run whose groups' aggregates pass the in-flight
// limit.
type TooManyGroupsError struct {
	Groups, Limit int
	Field         string // what the groups are values of ("plan_code"), or ""
	Each          int64  // one aggregate's bytes
}

func (e *TooManyGroupsError) Error() string {
	field := e.Field
	if field == "" {
		field = "the grouping field"
	}
	return fmt.Sprintf("%s groups (%s has %s values: is the policy number mapped to %s?): with the batches in flight, more than the %s group aggregates of about %s each that the memory limit (%s) holds",
		fmtCount(e.Groups), field, fmtCount(e.Groups), field, fmtCount(e.Limit), fmtBytes(e.Each), fmtBytes(InFlightLimit()))
}

// checkGroups errors when merging a batch's groups (keys) would take the
// run past maxGroups aggregates, before they are made: the groups merged,
// and those the batches in flight hold (up to inFlight, and no more than
// the groups there are).
func checkGroups(res RunResult, keys []string, opt RunOptions, maxGroups, inFlight int) error {
	n := len(res.Groups) - 1 // without TotalGroup
	for _, k := range keys {
		if res.Groups[k] == nil {
			n++
		}
	}
	if n+min(inFlight, n) <= maxGroups {
		return nil
	}
	each := int64(0)
	if g := res.Groups[TotalGroup]; g != nil {
		each = sizeOf(reflect.ValueOf(g))
	}
	return &TooManyGroupsError{Groups: n, Limit: maxGroups, Field: opt.GroupByName, Each: each}
}

// fmtCount writes n with thousands separators: 60,000.
func fmtCount(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// fmtBytes writes a size in KB, MB or GB.
func fmtBytes(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(b)/(1<<20))
	}
	return fmt.Sprintf("%.0f KB", float64(b)/(1<<10))
}
