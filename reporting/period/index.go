package period

// The period index (VB01_7a; handoff 01 §4): the chain of periods read from
// the folders, at GUI startup and on demand. Never a source of truth and
// never written: Scan rebuilds it from period.yaml, SIGNED and
// requirements.yaml (no results, no blobs). No cache file: if a scan ever
// gets slow, cache it keyed by the folder's mtime (handoff §4).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Entry is one period as the index reads it.
type Entry struct {
	Date, Label, Dir string
	Bases, Entities  []string
	// State is draft, open, signed, interrupted or needs_rerun; Note says
	// why for interrupted and needs_rerun.
	State, Note string
	// Prior is the prior period's date, "none" for a first period;
	// PriorSigned the prior's SIGNED hash the period was run on.
	Prior, PriorSigned string
	// Signed is the period's SIGNED hash, "" when it has none.
	Signed string
	// Requirements are the open requirements in requirements.yaml, Failed
	// its failed or skipped nodes (0 when the period has not been run).
	Requirements, Failed int
	// Restated counts the period's re-openings (period.yaml's history).
	Restated int
}

// The levels of a chain finding.
const (
	FindingError = "error"
	FindingWarn  = "warn"
)

// Finding is a check on the chain: a fork, a prior that does not exist, a
// gap (a quarter missing), two folders for one date.
type Finding struct {
	Level, Text string
}

// Index is the chain of periods in a periods folder, by date.
type Index struct {
	Dir      string
	Periods  []Entry
	Findings []Finding
	byDate   map[string]int
}

// Get is the period of a date.
func (x *Index) Get(date string) (Entry, bool) {
	i, ok := x.byDate[date]
	if !ok {
		return Entry{}, false
	}
	return x.Periods[i], true
}

// Successors are the periods whose prior is date, by date.
func (x *Index) Successors(date string) []Entry {
	var out []Entry
	for _, e := range x.Periods {
		if e.Prior == date {
			out = append(out, e)
		}
	}
	return out
}

// Later are the periods measured from date, directly or through others
// (its successors, theirs, and so on), by date, that have been run: what
// re-opening date leaves needing a re-run (a draft has nothing to re-run).
// Read only (CL1a: the valuation page's Re-open… names them).
func (x *Index) Later(date string) []Entry {
	from := map[string]bool{date: true}
	var out []Entry
	for _, e := range x.Periods {
		if e.Date <= date || !from[e.Prior] {
			continue
		}
		from[e.Date] = true
		if e.State != StateDraft {
			out = append(out, e)
		}
	}
	return out
}

// Scan reads the chain of periods in periodsDir: each period's date, label,
// bases, entities, state, prior and requirement count, the computed
// needs_rerun, and the chain's findings. A missing folder is an empty
// index.
func Scan(periodsDir string) (*Index, error) {
	x := &Index{Dir: periodsDir, byDate: map[string]int{}}
	entries, err := os.ReadDir(periodsDir)
	if errors.Is(err, os.ErrNotExist) {
		return x, nil
	}
	if err != nil {
		return nil, err
	}
	for _, de := range entries {
		if !de.IsDir() {
			continue
		}
		name := de.Name()
		date, open := strings.CutSuffix(name, openSuffix)
		if _, err := time.Parse(time.DateOnly, date); err != nil {
			continue
		}
		dir := filepath.Join(periodsDir, name)
		if _, err := os.Stat(filepath.Join(dir, PeriodFile)); err != nil {
			continue // not a period folder (a work or scratch folder)
		}
		meta, err := readMeta(dir)
		if err != nil {
			return nil, err
		}
		signed, err := readSigned(dir)
		if err != nil {
			return nil, err
		}
		e := Entry{Date: date, Label: meta.Label, Dir: dir, Bases: meta.Bases, Entities: meta.Entities,
			Prior: meta.Prior, PriorSigned: meta.PriorSigned, Signed: signed, Restated: len(meta.History)}
		if e.Prior == "" {
			e.Prior = "none"
		}
		switch {
		case open && signed != "":
			e.State, e.Note = StateInterrupted, noteReopenInterrupted
		case open:
			e.State = StateDraft
			if _, err := os.Stat(filepath.Join(dir, ResultsFolder)); err == nil {
				e.State = StateOpen
			}
		case signed == "":
			e.State, e.Note = StateInterrupted, noteSignInterrupted
		default:
			e.State = StateSigned
		}
		if e.Requirements, e.Failed, err = requirementCount(dir); err != nil {
			return nil, err
		}
		if j, dup := x.byDate[date]; dup {
			x.Findings = append(x.Findings, Finding{FindingError, fmt.Sprintf("period %s has two folders, %s and %s: one of them is left over", date, filepath.Base(x.Periods[j].Dir), name)})
			// The open folder is the period's (as Get reads it).
			if open {
				x.Periods[j] = e
			}
			continue
		}
		x.byDate[date] = len(x.Periods)
		x.Periods = append(x.Periods, e)
	}
	sort.Slice(x.Periods, func(i, j int) bool { return x.Periods[i].Date < x.Periods[j].Date })
	for i, e := range x.Periods {
		x.byDate[e.Date] = i
	}
	x.needsRerun()
	x.checkChain()
	return x, nil
}

// requirementCount counts requirements.yaml's open requirements and failed
// nodes; 0, 0 when the period has not been run.
func requirementCount(dir string) (open, failed int, err error) {
	path := filepath.Join(dir, RequirementsFile)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return 0, 0, nil
	}
	var rf requirementsFile
	if _, err := yamlx.Load(path, &rf); err != nil {
		return 0, 0, err
	}
	return len(rf.Open), len(rf.Failed), nil
}

// needsRerun marks each signed period whose prior's close is not the one
// it was run on: the prior re-opened and re-signed (prior_signed differs
// from the prior's SIGNED), or open again, or itself needing a re-run (in
// date order, so it carries down the chain). Computed, never written: the
// successor's folder is untouched.
//
// An open period that has run is marked too once its prior is signed on a
// close other than the one the run read (VB01_11e: a run on an open prior,
// on its last signed close or on none): sign-off waits for a re-run.
func (x *Index) needsRerun() {
	for i := range x.Periods {
		e := &x.Periods[i]
		if e.State == StateOpen && e.Prior != "none" {
			if p, ok := x.Get(e.Prior); ok && (p.State == StateSigned || p.State == StateNeedsRerun) && e.PriorSigned != p.Signed {
				e.State, e.Note = StateNeedsRerun, fmt.Sprintf("run before %s was signed on this close: re-run it on the %s close", e.Prior, e.Prior)
			}
			continue
		}
		if e.State != StateSigned || e.Prior == "none" {
			continue
		}
		p, ok := x.Get(e.Prior)
		if !ok {
			continue // a finding: the prior does not exist
		}
		switch {
		case p.State != StateSigned && p.State != StateNeedsRerun:
			e.State, e.Note = StateNeedsRerun, fmt.Sprintf("signed on the %s close, which is re-opened: re-run it once %s is signed again", e.Prior, e.Prior)
		case p.State == StateNeedsRerun:
			e.State, e.Note = StateNeedsRerun, fmt.Sprintf("its prior %s needs a re-run: re-run this period after it", e.Prior)
		case e.PriorSigned == "":
			e.State, e.Note = StateNeedsRerun, fmt.Sprintf("signed before %s was signed: re-run it on the %s close", e.Prior, e.Prior)
		case e.PriorSigned != p.Signed:
			e.State, e.Note = StateNeedsRerun, fmt.Sprintf("signed on the %s close that was later restated: re-run it on the restated close", e.Prior)
		}
	}
}

// checkChain finds forks (two periods claiming one prior for a basis they
// share), priors that do not exist, and gaps (a quarter missing between a
// period and its prior, a warn).
func (x *Index) checkChain() {
	type claim struct{ prior, basis string }
	claimed := map[claim]string{}
	for _, e := range x.Periods {
		if e.Prior == "none" {
			continue
		}
		p, ok := x.Get(e.Prior)
		if !ok {
			x.Findings = append(x.Findings, Finding{FindingError, fmt.Sprintf("period %s names the prior %s, which does not exist", e.Date, e.Prior)})
		}
		for _, b := range e.Bases {
			c := claim{e.Prior, b}
			if other, dup := claimed[c]; dup {
				x.Findings = append(x.Findings, Finding{FindingError, fmt.Sprintf("periods %s and %s both claim %s as their prior for %s: the chain forks", other, e.Date, e.Prior, b)})
				continue
			}
			claimed[c] = e.Date
		}
		if !ok {
			continue
		}
		if n := monthsBetween(p.Date, e.Date); n > 3 {
			var missing []string
			for _, q := range x.Periods {
				if q.Date > p.Date && q.Date < e.Date {
					missing = append(missing, q.Date)
				}
			}
			text := fmt.Sprintf("period %s's prior is %s, %d months before: a quarter is missing from the chain", e.Date, p.Date, n)
			if len(missing) > 0 {
				text += " (" + strings.Join(missing, ", ") + " is between them)"
			}
			x.Findings = append(x.Findings, Finding{FindingWarn, text})
		}
	}
	slices.SortStableFunc(x.Findings, func(a, b Finding) int { return strings.Compare(a.Level, b.Level) })
}

// monthsBetween is the number of calendar months from a to b (dates).
func monthsBetween(a, b string) int {
	ta, errA := time.Parse(time.DateOnly, a)
	tb, errB := time.Parse(time.DateOnly, b)
	if errA != nil || errB != nil {
		return 0
	}
	return (tb.Year()-ta.Year())*12 + int(tb.Month()) - int(ta.Month())
}
