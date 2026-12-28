package reinsurance

import (
	"encoding/binary"
	"fmt"
	"iter"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Band checks on a line's own records. When a treaty reads its share from
// the in-force file (from_inforce), the largest share it can take is not in
// the treaty file, and two treaties' largest shares may be on different
// policies. When one is limited by issue date (ScopeReadsIssueDate) or ends
// at a recapture date, which policies it cedes is not in the file either:
// two treaties too large together may never meet on one the line has.
// WithRecords therefore resolves every treaty's share, 0 on a policy it
// never cedes (takes), on one
// policy at a time and keeps, for each band, the policy that cedes the most
// of it. A share that cannot be read is unknown, not 100%: it adds nothing
// here, and the run reports the record itself. The per-month check of each
// policy (projection's checkLayers) still stops anything over-full that no
// record showed.

// Records are a line's policies as the treaties read them.
type Records = iter.Seq[Record]

// Record is one policy: its attributes, its treaty field, the date the
// projection takes it as issued on, the first projection month it is in (0 in
// force), and for a message its id in force, or its row in the sales plan's
// cells.
type Record struct {
	assumptions.Policy
	Treaty string
	Issued time.Time
	First  int
	ID     string
	Cell   int
}

// name is the policy as a message names it, "" for none.
func (r *Record) name() string {
	switch {
	case r.ID != "":
		return "policy " + r.ID
	case r.Cell > 0:
		return fmt.Sprintf("sales plan cell %d", r.Cell)
	}
	return ""
}

// maxShareRows bounds the distinct sets of shares remembered: to pass over
// repeats. Past it every record is still checked.
const maxShareRows = 4096

// ReadsRecords reports whether a treaty reads its share from the records.
func (ts *Treaties) ReadsRecords() bool {
	return slices.ContainsFunc(ts.Treaties, (*Treaty).readsRecords)
}

// NeedsRecords reports whether the band check is of the line's records: a
// share is read from them, or treaties limited by issue date or ending at a
// recapture date are too large together for a policy the line may not have.
func (ts *Treaties) NeedsRecords() bool {
	return ts.recordLadders == nil && (ts.ReadsRecords() || ts.ReadsPolicyDates() && ts.CheckBands("") != nil)
}

// ReadsRecordsOf reports whether a check on the records reads the new
// issues, or the business in force: a treaty that can take one of them reads
// its share from it, or takes it by its dates.
func (ts *Treaties) ReadsRecordsOf(newIssues bool) bool {
	return slices.ContainsFunc(ts.Treaties, func(t *Treaty) bool {
		return t.ScopeReadsIssueDate() || (t.readsRecords() || t.readsPolicyDates()) && t.Covers(newIssues)
	})
}

// ReadsPolicyDates reports whether which policies a treaty cedes depends on
// their dates (Takes).
func (ts *Treaties) ReadsPolicyDates() bool {
	return slices.ContainsFunc(ts.Treaties, (*Treaty).readsPolicyDates)
}

func (t *Treaty) readsPolicyDates() bool {
	return t.ScopeReadsIssueDate() || !t.RecaptureDate.IsZero()
}

// Takes reports whether treaty t of the set can cede a policy issued on
// issued, first projected in month first: its applies_to takes it
// (CoversIssued), and it is not recaptured by then.
func (ts *Treaties) Takes(t *Treaty, issued time.Time, first int, newIssue bool) bool {
	return t.takes(ts.months(t), issued, first, newIssue)
}

func (t *Treaty) takes(m Months, issued time.Time, first int, newIssue bool) bool {
	return t.CoversIssued(issued, newIssue) && first < m.Recapture
}

// mayCover reports whether the treaty can take a policy of the part of the
// business. One limited by issue date can take a policy of either: the
// policy's own date decides (shareOn).
func (t *Treaty) mayCover(newIssue bool) bool {
	return t.ScopeReadsIssueDate() || t.Covers(newIssue)
}

func (t *Treaty) readsRecords() bool { return t.QuotaShare.ReadsInforce() }

// WithRecords returns a line's own copy whose ladders are those of its
// records: inforce, its policies in force, and newIssues, its sales plan's
// cells (nil for none). The original is returned when the check needs none
// (NeedsRecords). The copy changes the band check only: every policy is
// still ceded on its own share, and the file's treaties, which other lines
// may name, are never changed. bounds, when not nil, answers for the
// in-force records in place of a read, or keeps what the read found.
func (ts *Treaties) WithRecords(inforce, newIssues Records, bounds *ShareBounds) *Treaties {
	if !ts.NeedsRecords() {
		return ts
	}
	largest := make([]float64, len(ts.Treaties))
	for i := range largest {
		largest[i] = math.NaN()
	}
	out := *ts
	out.recordLadders = []TreatyLadder{}
	folds := []*shareFold{ts.foldOf(false, largest), ts.foldOf(true, largest)}
	for i, newIssue := range []bool{false, true} {
		f := folds[i]
		switch {
		case !ts.ReadsRecordsOf(newIssue):
		case newIssue:
			f.read(newIssues)
		default:
			f.read(bounds.inforce(ts, inforce))
		}
	}
	for i, f := range folds {
		if !f.onRecords {
			// Shares the file gives still count, but a treaty that reads
			// the policies' dates only where the line shows none at all.
			f.anyPolicy(folds[1-i].onRecords, func(t *Treaty) float64 {
				if t.readsRecords() {
					return math.NaN()
				}
				return t.MaxShare()
			})
		}
		out.recordLadders = append(out.recordLadders, f.ladders()...)
	}
	out.recordLadders = mergeScopes(out.recordLadders)
	out.Treaties = slices.Clone(ts.Treaties)
	for i, t := range ts.Treaties {
		if !t.readsRecords() {
			continue
		}
		if math.IsNaN(largest[i]) {
			out.unreadShares = append(out.unreadShares, t.Name)
			continue
		}
		c := *t
		c.maxInforceShare = &largest[i]
		out.Treaties[i] = &c
	}
	return &out
}

// OnRecords reports whether the ladders are those of the line's records
// (WithRecords).
func (ts *Treaties) OnRecords() bool { return ts.recordLadders != nil }

// UnreadShares are the treaties whose share no record gave (WithRecords).
func (ts *Treaties) UnreadShares() []string { return ts.unreadShares }

// shareFold is the ladders of one part of the business, each band at the
// policy that cedes the most of it.
type shareFold struct {
	ts        *Treaties
	newIssue  bool
	covers    []bool   // the treaties that can take a policy of it
	months    []Months // the treaties' months
	specs     []ladderSpec
	best      []TreatyLadder  // nil until a policy is added
	onRecords bool            // the policies are the line's
	largest   []float64       // each treaty's largest share read (NaN: none; nil: not kept)
	seen      map[string]bool // the distinct sets of shares added, up to maxShareRows
}

// shareRow is one policy's shares, in the treaties' order (NaN: not read,
// or not covered), and the policy, the first with them.
type shareRow struct {
	shares []float64
	name   string
	issued time.Time
}

func (ts *Treaties) foldOf(newIssue bool, largest []float64) *shareFold {
	scope := ScopeInforceOnly
	if newIssue {
		scope = ScopeNewBusinessOnly
	}
	f := &shareFold{ts: ts, specs: ts.ladderSpecs(scope), newIssue: newIssue, largest: largest, seen: map[string]bool{}}
	for _, t := range ts.Treaties {
		f.covers, f.months = append(f.covers, t.mayCover(newIssue)), append(f.months, ts.months(t))
	}
	return f
}

// read adds each record's shares.
func (f *shareFold) read(records Records) {
	if records == nil {
		return
	}
	shares := make([]float64, len(f.ts.Treaties))
	key := make([]byte, 0, 8*len(shares))
	for r := range records {
		key = key[:0]
		for i, t := range f.ts.Treaties {
			shares[i] = t.shareOn(f.months[i], r, f.newIssue)
			key = binary.LittleEndian.AppendUint64(key, math.Float64bits(shares[i]))
		}
		if f.seen[string(key)] {
			continue
		}
		row := shareRow{slices.Clone(shares), r.name(), r.Issued}
		f.onRecords = true
		if len(f.seen) < maxShareRows {
			f.seen[string(key)] = true
		}
		f.add(row)
	}
}

// anyPolicy adds the policies the line could have, each treaty at share: one
// issued the day before and one on each date an applies_to turns on, or any
// one when none does. undated leaves out the treaties reading policies' dates.
func (f *shareFold) anyPolicy(undated bool, share func(*Treaty) float64) {
	dates := []time.Time{{}}
	if !undated && slices.ContainsFunc(f.ts.Treaties, (*Treaty).ScopeReadsIssueDate) {
		dates = nil
		for _, t := range f.ts.Treaties {
			if t.ScopeReadsIssueDate() {
				dates = append(dates, t.Effective.Date.AddDate(0, 0, -1), t.Effective.Date)
			}
		}
	}
	for _, issued := range dates {
		shares := make([]float64, len(f.ts.Treaties))
		for i, t := range f.ts.Treaties {
			if shares[i] = share(t); t.readsPolicyDates() && (undated || !t.takes(f.months[i], issued, 0, f.newIssue)) {
				shares[i] = math.NaN()
			}
		}
		f.add(shareRow{shares: shares})
	}
}

// shareOn is the treaty's share of its layer for a policy, NaN when it
// cannot be read or the treaty never cedes the policy by its dates. A cell
// with no cohort takes its issue year's as it is sold, so a share that
// varies by cohort counts at its largest.
func (t *Treaty) shareOn(m Months, r Record, newIssue bool) float64 {
	if t.readsPolicyDates() && !t.takes(m, r.Issued, r.First, newIssue) {
		return math.NaN()
	}
	if t.AppliesToTreatyField && !NamesTreaty(r.Treaty, t.Name) {
		return 0
	}
	if r.Cohort == "" && !t.readsRecords() && slices.Contains(t.QuotaShare.Attributes(), "cohort") {
		return t.MaxShare()
	}
	share, err := t.layerShare(r.Policy)
	if err != nil || !(share >= 0 && share <= 1) {
		return math.NaN()
	}
	return share
}

// add takes one policy's shares.
func (f *shareFold) add(r shareRow) {
	for i, s := range r.shares {
		if f.largest != nil && f.covers[i] && !math.IsNaN(s) && !(f.largest[i] >= s) {
			f.largest[i] = s
		}
	}
	first := f.best == nil
	if first {
		f.best = make([]TreatyLadder, len(f.specs))
	}
	for k := range f.specs {
		l := f.specs[k].ladder(func(t *Treaty) float64 { return known(r.shares[f.ts.index(t)]) })
		for i := range l.Bands {
			l.Bands[i].Policy, l.Bands[i].Issued = r.name, r.issued
		}
		if first {
			f.best[k] = l
			continue
		}
		best := &f.best[k]
		if l.Proportional > best.Proportional {
			best.Proportional, best.ProportionalTreaties = l.Proportional, l.ProportionalTreaties
		}
		for i := range l.Bands {
			if l.Bands[i].Total > best.Bands[i].Total {
				best.Bands[i] = l.Bands[i]
			}
		}
	}
}

// known is a share read, 0 for one that could not be.
func known(share float64) float64 {
	if math.IsNaN(share) {
		return 0
	}
	return share
}

// ladders are the fold's ladders. Each band also names the treaties covering
// it whose share its policy does not give, or that do not take its policy
// (0), so a page can draw them.
func (f *shareFold) ladders() []TreatyLadder {
	out := f.best
	for k := range out {
		out[k].members, out[k].onRecords = slices.Concat(f.specs[k].base, f.specs[k].treaties), f.onRecords
		for i := range out[k].Bands {
			b := &out[k].Bands[i]
			for _, t := range f.specs[k].treaties {
				named := slices.ContainsFunc(b.Treaties, func(l BandLayer) bool { return l.Name == t.Name })
				if l := (Layer{Lower: t.Lower(), Upper: t.Upper()}); (t.readsRecords() || t.readsPolicyDates()) && !named && l.Covers(b.Lower) {
					b.Treaties = append(b.Treaties, BandLayer{Name: t.Name, Layer: l})
				}
			}
		}
	}
	return out
}

// ShareBounds keeps what one complete read of a line's in-force records gave
// the check: the columns its shares are read from and, for a treaty limited
// by issue date, the issue dates, each set of them once with the first
// policy that has it. An edit to a share, a layer or a date is then checked
// without reading the file again. The caller must discard it when the line's
// records, layout or selection change. Shares by rules, treaties for the
// records naming them and, for the issue dates, another valuation date (it
// dates a record with none) need a new read.
type ShareBounds struct {
	columns   []string
	issued    bool // the records' issue dates are kept
	valuation time.Time
	records   []Record
}

// maxKeptRecords bounds the records kept: past it a check reads the file.
const maxKeptRecords = 1 << 16

// readsOf are the columns and issue dates the check reads from a record in
// force; ok false when it depends on more of it.
func (ts *Treaties) readsOf() (columns []string, issued, ok bool) {
	for _, t := range ts.Treaties {
		issued = issued || t.ScopeReadsIssueDate()
		s := t.QuotaShare.Source()
		switch {
		case t.AppliesToTreatyField, t.readsRecords() && s.Column == "", !t.readsRecords() && t.QuotaShare.IsSet() && !t.QuotaShare.IsFlat():
			return nil, false, false
		case t.readsRecords() && !slices.Contains(columns, s.Column):
			columns = append(columns, s.Column)
		}
	}
	return columns, issued, true
}

// inforce are the line's records in force for the check: those kept, when
// they answer for these treaties, else records, kept as they are read.
func (b *ShareBounds) inforce(ts *Treaties, records Records) Records {
	if b == nil || records == nil {
		return records
	}
	columns, issued, ok := ts.readsOf()
	var valuation time.Time
	if ts.calendar != nil {
		valuation = ts.calendar.Valuation
	}
	if ok && len(b.records) > 0 && (!issued || b.issued && b.valuation.Equal(valuation)) && !slices.ContainsFunc(columns, func(c string) bool { return !slices.Contains(b.columns, c) }) {
		return slices.Values(b.records)
	}
	*b = ShareBounds{}
	if !ok {
		return records
	}
	return func(yield func(Record) bool) {
		kept := ShareBounds{columns: columns, issued: issued, valuation: valuation}
		seen := map[string]bool{}
		var key []byte
		for r := range records {
			if !yield(r) {
				return
			}
			if len(kept.records) > maxKeptRecords {
				continue
			}
			key = key[:0]
			if issued {
				key = binary.LittleEndian.AppendUint64(key, uint64(r.Issued.Unix()))
			}
			for _, c := range columns {
				v, has := r.Attrs[c]
				key = append(strconv.AppendQuote(strconv.AppendBool(key, has), v), 0)
			}
			if seen[string(key)] {
				continue
			}
			seen[string(key)] = true
			kept.records = append(kept.records, r.kept(columns))
		}
		if len(kept.records) <= maxKeptRecords {
			*b = kept
		}
	}
}

// kept is the record with only the columns, sharing no text with the file.
func (r *Record) kept(columns []string) Record {
	out := Record{Issued: r.Issued, First: r.First, ID: strings.Clone(r.ID)}
	for _, c := range columns {
		if v, ok := r.Attrs[c]; ok {
			if out.Attrs == nil {
				out.Attrs = make(map[string]string, len(columns))
			}
			out.Attrs[c] = strings.Clone(v)
		}
	}
	return out
}
