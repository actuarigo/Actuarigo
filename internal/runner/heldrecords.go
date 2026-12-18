package runner

// Held records: a line's in-force records read, checked and grouped once in
// a run, then reused by every later projection of the line whose reader
// set-up is the same (a multi-scenario run's scenarios, an earned rate
// solve's passes). The reader is one goroutine, so reading the file again
// for each scenario was the largest serial part of such a run.
//
// What is held is what the projection takes from the reader: the accepted
// records as the reader returned them (when the projection sees them
// ungrouped, or the load report or mid-term tally observes them), the
// model points grouping served and the record to model point pairs it
// reported, and everything the reader and the grouping report (read stats,
// keep tally, ignored entries, blank fields, table miss notes, secondary
// guarantee and payment timing counts, grouping stats and warnings). A
// later projection replays them in the same order, so every output is the
// same as reading the file again.
//
// The held records are shared by every later projection and must never be
// written to: the engine takes each model point by value and copies what
// it changes through a pointer (TestHeldRecordsUnchanged).
//
// Held records count against the in-flight limit (projection.InFlightLimit)
// beside the LCF store's results; a line too large to hold is read for each
// projection as before, and the run log says so once. They live for the run
// only: nothing is written to disk.

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

// heldRecords are a line's records and the reader's reports, as one
// projection read them (see the top of this file).
type heldRecords struct {
	key string // the reader set-up they were read with (readerKey)
	// raw are the accepted records as the reader returned them, before
	// grouping; nil when grouped and nothing observes them (hasRaw false).
	raw    []projection.ModelPoint
	hasRaw bool
	// grouped are the model points grouping served, in order, with the
	// (record, model point) pairs it reported and its stats; nil when the
	// projection was seriatim.
	grouped    []projection.ModelPoint
	pairs      [][2]string
	groupStats projection.GroupStats

	stats       projection.ReadStats
	keep        *projection.KeepTally
	ignoredSG   int
	oldTimings  int
	faceChanges int
	fundCounts  [2]int // FundByDepositYearCounts
	ignored     []projection.IgnoredEntry
	blanks      []projection.BlankField
	tableMisses []string
	absent      []projection.AbsentColumn

	bytes int64 // what they take of the in-flight limit
}

// heldBudget counts the bytes a run's held records take of the in-flight
// limit. With the run's LCF store they are set aside from it (the store's
// in-memory results and the kept results share the limit); without one
// they are counted here. A copy of shared shares it.
type heldBudget struct {
	mu    sync.Mutex
	bytes int64
}

// take sets aside n more bytes, or reports false when they would pass the
// limit.
func (b *heldBudget) take(n int64, lcf *lcfStore) bool {
	if heldLimitForTest > 0 {
		lcf = nil
	}
	if lcf != nil {
		return lcf.tryReserve(n)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	limit := projection.InFlightLimit()
	if heldLimitForTest > 0 {
		limit = heldLimitForTest
	}
	if b.bytes+n > limit {
		return false
	}
	b.bytes += n
	return true
}

// give returns n bytes taken.
func (b *heldBudget) give(n int64, lcf *lcfStore) {
	if n == 0 {
		return
	}
	if heldLimitForTest > 0 {
		lcf = nil
	}
	if lcf != nil {
		lcf.reserve(-n)
		return
	}
	b.mu.Lock()
	b.bytes -= n
	b.mu.Unlock()
}

// Set by tests only: inforceOpened is called with the line's name each
// time its in-force file is opened for its records (openInforce);
// heldSeen with each model point a capture holds, before it is held, and
// heldReleased with held records as they are dropped
// (TestHeldRecordsUnchanged); holdEvery holds every line's records, as if
// each were projected again, and holdNone none (a benchmark's before);
// heldLimitForTest, when above 0, is the bytes
// held records may take in place of the in-flight limit's.
var (
	inforceOpened    func(line string)
	heldSeen         func(h *heldRecords, mp *projection.ModelPoint)
	heldReleased     func(line string, h *heldRecords)
	holdEvery        bool
	holdNone         bool
	heldLimitForTest int64
	// readerTime, set by a benchmark, adds the time a projection spends
	// serving its records: grouping, and the Next calls of the source the
	// engine reads (the reader's goroutine).
	readerTime *atomic.Int64
)

// timedSource adds the time spent in its source's Next to readerTime.
type timedSource struct {
	src projection.Source
	t   *atomic.Int64
}

func (s timedSource) Next() (projection.ModelPoint, error) {
	start := time.Now()
	mp, err := s.src.Next()
	s.t.Add(int64(time.Since(start)))
	return mp, err
}

// pairBytes is about the memory of one held (record, model point) pair
// beyond the IDs the records hold anyway.
const pairBytes = 32

// heldChunk is how many bytes a capture counts before taking them from the
// budget, so the budget's lock is not taken per record.
const heldChunk = 1 << 20

// readerKey is the reader set-up a projection of the line reads its
// records with: everything the records and the reader's reports depend on
// (inforceReader's settings, the options projectLine gives the reader, the
// grouping's), compared as a whole before held records are reused. The
// engine's scenario and earned path are not in it: nothing the reader or
// the grouping does reads them, except reject_rows' projection check,
// under which nothing is held (holdsRecords).
func (pl *preparedLine) readerKey(o Options, sh shared, observed bool) string {
	l := pl.line
	var b strings.Builder
	fmt.Fprintf(&b, "inforce=%s\nlayout=%s %p\nbasis=%p\nproduct=%s\nduplicates=%t\nkeep=%+v\nvaluation=%s\ntreaties=%p\n",
		l.Inforce, l.InforceLayout, pl.layout, pl.basis, l.Product, l.AllowDuplicateIDs, l.KeepRecords,
		sh.settings.ValuationDate.Format("2006-01-02"), pl.engine.Treaties())
	fmt.Fprintf(&b, "block=%s\nignore_sg=%t\nignore_plt=%t\nreject_rows=%t\nscope=%t %s\nunits=%p %v %p\nseriatim=%t\ndetail=%q\nobserved=%t\n",
		pl.readerBlock(sh), pl.ignoresSG(sh), pl.ignoresPLT(sh), o.RejectRows, o.RecordFilter != nil, o.RecordFilterHash,
		o.unitRules, o.unitYearEnd, o.unitResults, o.Seriatim, strings.TrimSpace(o.Detail), observed)
	return b.String()
}

// holdsRecords reports whether a projection of the line holds its records
// for the next: a line the run projects again (mayRepeat) that has not
// already been found too large, read from its in-force file, without
// reject_rows (whose projection check projects each record on the
// engine's scenario and earned path, so the records accepted can differ
// between two projections).
func (pl *preparedLine) holdsRecords(o Options, sh shared) bool {
	return (pl.mayRepeat || holdEvery) && !holdNone && !pl.heldTooLarge && pl.plan == nil && !o.RejectRows && sh.held != nil
}

// heldFor is the line's held records for the reader set-up key, or nil.
func (pl *preparedLine) heldFor(key string) *heldRecords {
	if h := pl.held; h != nil && h.key == key {
		return h
	}
	return nil
}

// releaseHeld drops the line's held records, returning their bytes to the
// run's budget.
func (pl *preparedLine) releaseHeld(sh shared) {
	if h := pl.held; h != nil {
		if heldReleased != nil {
			heldReleased(pl.line.Name, h)
		}
		sh.held.give(h.bytes, sh.lcf)
		pl.held = nil
	}
}

// releaseAll drops the held records of every line in pls.
func releaseAll(sh shared, pls map[string]*preparedLine) {
	for _, pl := range pls {
		if pl != nil {
			pl.releaseHeld(sh)
		}
	}
}

// heldNote is the run log's line for a line whose records are too large to
// hold: read again for each projection.
func heldNote(line string) string {
	return fmt.Sprintf("note        %s: its in-force records are more than the run's memory limit (%d MB) leaves to hold, so the file is read again each time the line is projected",
		line, projection.InFlightLimit()>>20)
}

// capture is held records being filled by a projection reading the file.
type capture struct {
	h       *heldRecords
	sh      shared
	failed  bool  // over the budget: nothing is held
	done    bool  // finished: the line holds h
	taken   int64 // bytes taken from the budget
	pending int64 // bytes counted, not yet taken
}

func newCapture(key string, keepRaw bool, sh shared) *capture {
	return &capture{h: &heldRecords{key: key, hasRaw: keepRaw}, sh: sh}
}

// add counts n more bytes held, failing the capture once the budget is
// spent.
func (c *capture) add(n int64) {
	if c.failed {
		return
	}
	c.pending += n
	if c.pending >= heldChunk {
		c.flushBudget()
	}
}

func (c *capture) flushBudget() {
	if c.failed || c.pending == 0 {
		return
	}
	if !c.sh.held.take(c.pending, c.sh.lcf) {
		c.fail()
		return
	}
	c.taken += c.pending
	c.pending = 0
}

// fail drops what the capture holds and returns its bytes.
func (c *capture) fail() {
	c.failed = true
	c.sh.held.give(c.taken, c.sh.lcf)
	c.taken, c.pending = 0, 0
	c.h.raw, c.h.grouped, c.h.pairs = nil, nil, nil
}

// abort drops the capture after a projection that failed.
func (c *capture) abort() {
	if c != nil && !c.failed && !c.done {
		c.fail()
	}
}

// rawSource records the reader's records as it returns them.
func (c *capture) rawSource(src projection.Source) projection.Source {
	if !c.h.hasRaw {
		return src
	}
	return recordingSource{src: src, see: func(mp *projection.ModelPoint) {
		if c.failed {
			return
		}
		if heldSeen != nil {
			heldSeen(c.h, mp)
		}
		c.h.raw = append(c.h.raw, *mp)
		c.add(projection.ModelPointBytes(mp))
	}}
}

// groupedSource records the model points grouping serves.
func (c *capture) groupedSource(src projection.Source) projection.Source {
	return recordingSource{src: src, see: func(mp *projection.ModelPoint) {
		if c.failed {
			return
		}
		if heldSeen != nil {
			heldSeen(c.h, mp)
		}
		c.h.grouped = append(c.h.grouped, *mp)
		c.add(projection.ModelPointBytes(mp))
	}}
}

// onRecord records grouping's (record, model point) pairs, then calls
// next, which may be nil.
func (c *capture) onRecord(next func(record, modelPoint string) error) func(record, modelPoint string) error {
	return func(record, modelPoint string) error {
		if !c.failed {
			c.h.pairs = append(c.h.pairs, [2]string{record, modelPoint})
			c.add(pairBytes)
		}
		if next == nil {
			return nil
		}
		return next(record, modelPoint)
	}
}

// finish keeps the capture as the line's held records, with the reader's
// reports, after a projection that succeeded; a capture over the budget
// marks the line too large to hold.
func (c *capture) finish(pl *preparedLine, src *projection.InforceReader) {
	c.flushBudget()
	c.done = true
	if c.failed {
		pl.heldTooLarge = true
		return
	}
	h := c.h
	h.stats, h.keep, h.ignoredSG, h.oldTimings = src.Stats(), src.KeepTally(), src.IgnoredSecondaryGuarantees(), src.OldPaymentTimings()
	h.ignored, h.blanks, h.tableMisses = src.Ignored(), src.BlankFields(), src.TableMissNotes()
	h.absent = src.Absent()
	h.faceChanges = src.FaceChanges()
	h.fundCounts[0], h.fundCounts[1] = src.FundByDepositYearCounts()
	h.bytes = c.taken
	pl.releaseHeld(c.sh)
	pl.held = h
}

// recordingSource passes each model point its source returns to see.
type recordingSource struct {
	src projection.Source
	see func(*projection.ModelPoint)
}

func (s recordingSource) Next() (projection.ModelPoint, error) {
	mp, err := s.src.Next()
	if err == nil {
		s.see(&mp)
	}
	return mp, err
}

// heldSource serves held model points in order.
type heldSource struct {
	mps []projection.ModelPoint
	i   int
}

func (s *heldSource) Next() (projection.ModelPoint, error) {
	if s.i >= len(s.mps) {
		return projection.ModelPoint{}, io.EOF
	}
	s.i++
	return s.mps[s.i-1], nil
}

// drain reads src to its end: the held raw records through the observers
// (load report, mid-term tally) when grouping is replayed, as grouping
// would have read them.
func drain(src projection.Source) error {
	for {
		if _, err := src.Next(); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
	}
}
