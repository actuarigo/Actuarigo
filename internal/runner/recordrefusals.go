package runner

import (
	"context"
	"errors"
	"maps"
	"sync"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reserves"
)

// recordRefusalScope identifies the basis a prepared line uses so a
// refusal can be applied to the same scope when the close is rebuilt.
type recordRefusalScope struct {
	records *recordRefusals
	reserve string
}

type refusalLine struct {
	line, reserve string
}

// recordRefusals holds the method's typed refusals found while projecting
// a close. A recompilation can then filter them exactly like those the
// method found before projection, including when partitioning the records.
type recordRefusals struct {
	mu     sync.Mutex
	byLine map[refusalLine]map[string]*reserves.Refusal
	count  int
	blocks map[string]string
}

func (r *recordRefusals) add(line, reserve, id string, err error) bool {
	var refusal *reserves.Refusal
	if !errors.As(err, &refusal) {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	key := refusalLine{line, reserve}
	ids := r.byLine[key]
	if ids == nil {
		ids = map[string]*reserves.Refusal{}
		r.byLine[key] = ids
	}
	if ids[id] == nil {
		ids[id] = refusal
		r.count++
	}
	return true
}

func (r *recordRefusals) get(line, reserve, id string) *reserves.Refusal {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.byLine[refusalLine{line, reserve}][id]
}

// ProjectedRefusals is the number of different record and reserve pairs
// refused by a typed method error during the close's runs.
func (m *Model) ProjectedRefusals() int {
	r := m.recordRefusals
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.count
}

// StatutoryRecordRefused reports whether a reserve method declined a record.
func StatutoryRecordRefused(err error) bool {
	var refusal *reserves.Refusal
	return errors.As(err, &refusal)
}

// RecordBlockFailure retains an independently attributed statutory run error.
// A reserve refusal is handled record by record instead, and a result that
// is not a finite number (projection.NonFiniteError) fails its calculation.
func (m *Model) RecordBlockFailure(block string, err error) {
	r := m.recordRefusals
	if r == nil || block == "" || err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return
	}
	if StatutoryRecordRefused(err) {
		return
	}
	var nonFinite *projection.NonFiniteError
	if errors.As(err, &nonFinite) {
		return // a result that is not a finite number (IV1d) is a failed calculation, never a block left open
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.blocks == nil {
		r.blocks = map[string]string{}
	}
	why := err.Error()
	if old := r.blocks[block]; old == "" || why < old {
		r.blocks[block] = why
	}
}

func (m *Model) recordFailedLine(run LineRun, err error) {
	if run.Sensitivity != "" || run.Interest != "" || run.ReserveBasis != "" || run.Gross ||
		run.Scenario != 0 && run.Scenario != m.sh.scenario {
		return
	}
	if m.recordRefusals != nil {
		if st := m.Structure(); st != nil {
			if block := st.BlockOf(run.Line); block != nil {
				m.RecordBlockFailure(block.Name, err)
			}
		}
	}
}

// FailedBlocks is the run failure reason by statutory block.
func (m *Model) FailedBlocks() map[string]string {
	r := m.recordRefusals
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return maps.Clone(r.blocks)
}

// BlockRunError identifies which block caused a shared solve to fail.
type BlockRunError struct {
	Block string
	Err   error
}

func (e BlockRunError) Error() string { return e.Err.Error() }

func (e BlockRunError) Unwrap() error { return e.Err }
