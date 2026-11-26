package gui

// The read-backs of a bond class's Principal, Coupon and Calls pages
// (AC3b), beside the Holdings, Current balances and Classification ones
// (describe_holdings.go): what the file says about the class's bonds,
// counted in one pass over its holdings file through its format
// (observeBonds), the words made from the counts (bondWordsOf).

import (
	"bufio"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// bondFacts are the counts a bond class's read-backs are made from.
type bondFacts struct {
	bonds, sinking, scheduled int
	callable, fromSchedule    int
	fixed, floating, zero     int
	sinkYear1                 float64
	earliestCall              string
	valuation                 time.Time
}

// bondFields are the holdings fields the pass reads.
var bondFields = []string{"asset_id", "par", "maturity_date", "coupon_type", "coupon_rate", "sink_start_date", "sink_amount", "sink_frequency", "sink_basis", "original_par", "call_date", "call_price"}

// observeBonds counts a bond class's holdings (up to summaryMaxRecords)
// as the engine reads their principal, coupon and call fields, and the
// companion files' assets that have rows.
func observeBonds(files Files, s *classSummary, l *layout.Layout) *bondFacts {
	out := &bondFacts{}
	if t, err := time.Parse("2006-01-02", s.AsOf); err == nil {
		out.valuation = t
	}
	cat := l.Catalogue()
	idx := map[string]int{}
	for _, n := range bondFields {
		idx[n] = cat.Field(n)
	}
	ids := map[string]bool{}
	callIDs := map[string]bool{}
	eachRow(files, s.Inforce, l, func(row *layout.Row) bool {
		get := func(n string) string {
			if i := idx[n]; i >= 0 && i < len(row.Fields) {
				return strings.TrimSpace(row.Fields[i])
			}
			return ""
		}
		out.bonds++
		id := get("asset_id")
		ids[id] = true
		switch ct := strings.ToLower(get("coupon_type")); {
		case ct == "float" || ct == "floating":
			out.floating++
		case ct != "":
			out.fixed++
			if n, err := yamlx.ParseFinite(get("coupon_rate")); err == nil && n == 0 && get("coupon_rate") != "" {
				out.zero++
			}
		}
		if d := get("call_date"); d != "" {
			callIDs[id] = true
			out.firstCall(d)
		}
		if get("sink_start_date") != "" {
			out.sinking++
			out.sinkYear1 += sinkYear1(get, out.valuation)
		}
		return out.bonds < summaryMaxRecords
	})
	// The companion files: the assets they give rows for.
	for _, cp := range s.Companions {
		if !cp.Exists || cp.File == "" {
			continue
		}
		in := 0
		for _, id := range cp.ids {
			if ids[id] {
				in++
				if cp.Record == assets.RecordBondCallSchedule {
					callIDs[id] = true
				}
			}
		}
		switch cp.Record {
		case assets.RecordPrincipalSchedule:
			out.scheduled += in
		case assets.RecordBondCallSchedule:
			out.fromSchedule += in
			// The schedule's first row of a bond is its first call date.
			if cl, err := assets.LoadLayout(cp.Layout); err == nil {
				cc := cl.Catalogue()
				di, ai := cc.Field("call_date"), cc.Field("asset_id")
				eachRow(files, cp.File, cl, func(row *layout.Row) bool {
					if di >= 0 && ai >= 0 && ids[strings.TrimSpace(row.Fields[ai])] {
						out.firstCall(strings.TrimSpace(row.Fields[di]))
					}
					return true
				})
			}
		}
	}
	out.callable = len(callIDs)
	return out
}

// firstCall keeps the earliest call date seen.
func (b *bondFacts) firstCall(d string) {
	if d != "" && (b.earliestCall == "" || d < b.earliestCall) {
		b.earliestCall = d
	}
}

// eachRow reads the file at path through layout l (rejected rows skipped)
// and calls fn on each accepted row until it returns false.
func eachRow(files Files, path string, l *layout.Layout, fn func(row *layout.Row) bool) {
	f, err := files.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	rd, err := layout.NewReader(bufio.NewReaderSize(f, 1<<20), l)
	if err != nil {
		return
	}
	more := true
	rd.Reject = func(layout.Rejection) {}
	rd.Accept = func(row *layout.Row) error {
		more = fn(row)
		return nil
	}
	for more && rd.Next() == nil {
	}
}

// sinkYear1 is the par a bond's sinking fund repays in the first projection
// year: each sink date after the valuation date and inside the year repays
// its amount (a share of original par when the basis says so), capped at
// the par left, as the engine's (assets/sinks.go). 0 without a valuation
// date or on a row the engine would refuse.
func sinkYear1(get func(string) string, val time.Time) float64 {
	if val.IsZero() {
		return 0
	}
	start, err1 := yamlx.ParseDate(get("sink_start_date"))
	mat, err2 := yamlx.ParseDate(get("maturity_date"))
	freq, err3 := strconv.Atoi(get("sink_frequency"))
	amt, err4 := yamlx.ParseFinite(get("sink_amount"))
	par, err5 := yamlx.ParseFinite(get("par"))
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil || !slices.Contains([]int{1, 2, 4, 12}, freq) || !(amt > 0) {
		return 0
	}
	if get("sink_basis") == "original_par_share" {
		orig, err := yamlx.ParseFinite(get("original_par"))
		if err != nil {
			return 0
		}
		amt *= orig
	}
	end := projection.AddMonths(val.AddDate(0, 0, 1), 12)
	left, total := par, 0.0
	for k := 0; ; k++ {
		at := projection.AddMonths(start, k*(12/freq))
		if !at.Before(mat) || !at.Before(end) {
			break
		}
		if !at.After(val) {
			continue
		}
		a := min(amt, left)
		total += a
		left -= a
	}
	return total
}

// isBondType reports whether a class type is a bond class: Bonds or
// Schedule BA debt.
func isBondType(typ string) bool { return slices.Contains(typesBond, typ) }

// ---- The bond pages' formula lines and read-backs (classDescribers) ---------

func describeSinkFormula(_ *classContext, _ map[string]any) described {
	var w words
	w.bold("Sink dates")
	w.say(" run from the ")
	w.bold("start date")
	w.say(" every 12 ÷ ")
	w.bold("sinks a year")
	w.say(" months to the last before maturity; each repays the ")
	w.bold("sink amount")
	w.say(", capped at the par left; what is left is repaid at ")
	w.bold("maturity")
	w.say(".")
	return w.done()
}

func describeBondCouponFormula(c *classContext, _ map[string]any) described {
	var w words
	w.say("A floating " + map[bool]string{true: "tranche", false: "bond"}[structuredType(c.typ)] + "'s coupon resets each period to the ")
	w.bold("scenario rate")
	w.say(" at its ")
	w.bold("index tenor")
	w.say(" plus its ")
	w.bold("spread")
	w.say(", within its ")
	w.bold("floor")
	w.say(" and ")
	w.bold("cap")
	w.say(".")
	return w.done()
}

func describeCallFormula(_ *classContext, _ map[string]any) described {
	var w words
	w.say("On a coupon date on or after its ")
	w.bold("call date")
	w.say(", a bond is called when its clean value, its remaining flows on the scenario curve plus its spread, is more than the ")
	w.bold("call price")
	w.say(" × par × (1 + ")
	w.bold("threshold")
	w.say("). A bond callable at any time is called on its next coupon date.")
	return w.done()
}

func describeBondPrincipal(c *classContext, _ map[string]any) described {
	b := c.facts
	if b == nil || c.bonds == nil {
		return c.noRecords()
	}
	var w words
	if b.sinking == 0 && b.scheduled == 0 {
		w.say("No bond has a sinking fund or a principal schedule: each repays its par at maturity.")
		return w.done()
	}
	w.bold(thousands(int64(b.sinking)))
	w.say(" " + plural(b.sinking, "bond sinks", "bonds sink") + ", ")
	w.bold(thousands(int64(b.scheduled)))
	w.say(" " + plural(b.scheduled, "has a schedule from the file", "have a schedule from the file"))
	if b.sinking > 0 && !b.valuation.IsZero() {
		w.say("; sinks repay ")
		w.bold(moneyWords(b.sinkYear1))
		w.say(" of par in year 1")
	}
	w.say(".")
	return w.done()
}

func describeBondCalls(c *classContext, _ map[string]any) described {
	b := c.facts
	if b == nil || c.bonds == nil {
		return c.noRecords()
	}
	var w words
	if b.callable == 0 {
		w.say("No bond is callable.")
		return w.done()
	}
	w.bold(thousands(int64(b.callable)))
	w.say(" " + plural(b.callable, "bond is callable", "bonds are callable") + ", ")
	w.bold(thousands(int64(b.fromSchedule)))
	w.say(" " + plural(b.fromSchedule, "takes its prices from the call schedule", "take their prices from the call schedule"))
	if b.earliestCall != "" {
		w.say("; the earliest call date is ")
		w.bold(b.earliestCall)
	}
	w.say(".")
	return w.done()
}

// makeWholeNote is the clause the Holdings read-back adds when the
// format maps the make-whole spread: the engine loads it and ignores it.
func makeWholeNote(s *classSummary) string {
	if _, ok := s.Mapped["make_whole_spread"]; ok && isBondType(s.Type) {
		return "; make-whole spreads are read and not modelled"
	}
	return ""
}
