package reinsurance

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// policies are records with the attributes a and b, "" a blank cell, and an
// optional treaty field.
func policies(rows ...[3]string) Records {
	return func(yield func(Record) bool) {
		for _, r := range rows {
			if !yield(Record{Policy: assumptions.Policy{Attrs: map[string]string{"a": r[0], "b": r[1]}}, Treaty: r[2]}) {
				return
			}
		}
	}
}

func twoMapped(extraA, extraB string) string {
	return "treaties:\n" + yrtLine("x", "excess_of_retention: 200000, quota_share: {from_inforce: a}"+extraA) +
		yrtLine("y", "excess_of_retention: 200000, quota_share: {from_inforce: b}"+extraB)
}

// The shares are added on one policy at a time: largest shares on different
// policies are not one policy's, and a share that cannot be read adds
// nothing, whichever record it is on.
func TestBandsOnRecords(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows [][3]string
		want string
	}{
		{"disjoint peaks", [][3]string{{"0.6", "0.3"}, {"0.3", "0.6"}}, ""},
		{"boundary", [][3]string{{"0.6", "0.4"}, {"0.1", "0.9"}}, ""},
		{"one policy over", [][3]string{{"0.6", "0.3"}, {"0.3", "0.6"}, {"0.55", "0.5"}}, "105% in total (x 55%, y 50%)"},
		{"blank", [][3]string{{"", "0.9"}, {"0.4", "0.5"}}, ""},
		{"not a number", [][3]string{{"bad", "0.9"}}, ""},
		{"outside 0 to 1", [][3]string{{"1.5", "0.9"}, {"-0.2", "0.9"}}, ""},
		{"blank, another over", [][3]string{{"", "0.9"}, {"0.4", "0.7"}}, "110% in total (x 40%, y 70%)"},
		{"no records", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts := mustLoad(t, twoMapped("", ""))
			err := ts.WithRecords(policies(tc.rows...), nil, nil).CheckBands("l")
			switch {
			case tc.want == "" && err != nil:
				t.Fatal(err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Fatalf("want %q, got %v", tc.want, err)
			}
			if ts.OnRecords() || ts.CheckBands("l") == nil {
				t.Error("the file's own treaties were changed")
			}
		})
	}
}

// The drawn band is the policy's that cedes the most of it, every treaty on
// it named; a share no record gives is said, and the policies keep their own.
func TestLaddersOnRecords(t *testing.T) {
	ts := mustLoad(t, twoMapped("", "")).WithRecords(policies([3]string{"0.6", "0"}, [3]string{"0", "0.5"}), nil, nil)
	ls := ts.Ladders()
	if len(ls) != 1 || ls[0].Scope != ScopeAll || len(ls[0].Bands) != 1 {
		t.Fatalf("ladders %+v", ls)
	}
	if b := ls[0].Bands[0]; b.Total != 0.6 || len(b.Treaties) != 2 || b.Treaties[0].Share != 0.6 || b.Treaties[1].Share != 0 {
		t.Errorf("band %+v", b)
	}
	if x, y := ts.Treaties[0].MaxShare(), ts.Treaties[1].MaxShare(); x != 0.6 || y != 0.5 || len(ts.UnreadShares()) != 0 {
		t.Errorf("largest %v %v, unread %v", x, y, ts.UnreadShares())
	}
	if got, err := ts.Treaties[0].layerShare(assumptions.Policy{Attrs: map[string]string{"a": "0.2"}}); err != nil || got != 0.2 {
		t.Errorf("record share %v, %v", got, err)
	}
	blank := mustLoad(t, twoMapped("", "")).WithRecords(policies([3]string{"", "0.5"}), nil, nil)
	if !slices.Equal(blank.UnreadShares(), []string{"x"}) || blank.Ladders()[0].Bands[0].Total != 0.5 {
		t.Errorf("unread %v, %+v", blank.UnreadShares(), blank.Ladders())
	}
}

// Each part of the business is checked on its own policies: the records in
// force, and the sales plan's cells. Shares the file gives still count
// where there are none.
func TestBandsRecordsByScope(t *testing.T) {
	low, high := [3]string{"0.4", "0.5"}, [3]string{"0.7", "0.5"}
	both := mustLoad(t, twoMapped("", ""))
	for _, tc := range []struct {
		name           string
		inforce, cells Records
		want           string
	}{
		{"cells only", nil, policies(low), ""},
		{"cells only, over", nil, policies(high), "from 200,000 up — 120%"},
		{"both", policies(low), policies(low), ""},
		{"sales over", policies(low), policies(high), "(on new business) — 120%"},
		{"in force over", policies(high), policies(low), "(on the business in force at the valuation date) — 120%"},
	} {
		err := both.WithRecords(tc.inforce, tc.cells, nil).CheckBands("l")
		if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", tc.name, tc.want, err)
		}
	}
	// A new business treaty's column on an in-force record is no evidence.
	split := mustLoad(t, twoMapped(", applies_to: inforce_only", ", applies_to: new_business_only")+yrtLine("z", "excess_of_retention: 200000, quota_share: 0.4"))
	if err := split.WithRecords(policies([3]string{"0.6", "0.9"}), nil, nil).CheckBands("l"); err != nil {
		t.Error(err)
	}
	constants := mustLoad(t, twoMapped("", "")+yrtLine("z", "excess_of_retention: 200000, quota_share: 0.6")+yrtLine("w", "excess_of_retention: 200000, quota_share: 0.5"))
	if err := constants.WithRecords(nil, nil, nil).CheckBands("l"); err == nil || !strings.Contains(err.Error(), "110% in total (z 60%, w 50%)") {
		t.Errorf("constants: %v", err)
	}
	named := mustLoad(t, twoMapped(", applies_to_treaty_field: true", ", applies_to_treaty_field: true"))
	if err := named.WithRecords(policies([3]string{"0.9", "0.9", "x"}, [3]string{"0.9", "0.9", "y"}), nil, nil).CheckBands("l"); err != nil {
		t.Error(err)
	}
	if named.WithRecords(policies([3]string{"0.9", "0.9", "x;y"}), nil, nil).CheckBands("l") == nil {
		t.Error("a record naming both treaties was accepted")
	}
}

// A treaty beside the mapped one that varies by rules is taken on the same
// policy; one by cohort counts at its largest on a cell with none.
func TestBandsRecordsAndRules(t *testing.T) {
	ts := mustLoad(t, "treaties:\n"+yrtLine("x", "quota_share: {from_inforce: a}")+yrtLine("y", "quota_share: [{sex: F, value: 0.6}, {value: 0.3}]"))
	of := func(sex assumptions.Sex, share string) assumptions.Policy {
		return assumptions.Policy{Sex: sex, Attrs: map[string]string{"a": share}}
	}
	read := func(ps ...assumptions.Policy) Records {
		return func(yield func(Record) bool) {
			for _, p := range ps {
				if !yield(Record{Policy: p}) {
					return
				}
			}
		}
	}
	if err := ts.WithRecords(read(of(assumptions.Male, "0.7"), of(assumptions.Female, "0.4")), nil, nil).CheckBands("l"); err != nil {
		t.Error(err)
	}
	if ts.WithRecords(read(of(assumptions.Female, "0.7")), nil, nil).CheckBands("l") == nil {
		t.Error("130% on one policy was accepted")
	}
	cohort := mustLoad(t, "treaties:\n"+yrtLine("x", "quota_share: {from_inforce: a}")+yrtLine("y", `quota_share: [{cohort: "2027", value: 0.6}, {value: 0.3}]`))
	if err := cohort.WithRecords(nil, read(of(assumptions.Male, "0.5")), nil).CheckBands("l"); err == nil || !strings.Contains(err.Error(), "110%") {
		t.Errorf("cohort: %v", err)
	}
}

// What one read found answers later checks: other shares, layers, dates and
// defaults, but not a column, an issue date or a rule it did not keep.
func TestShareBounds(t *testing.T) {
	reads := 0
	counted := func(rs Records) Records {
		return func(yield func(Record) bool) { reads++; rs(yield) }
	}
	many := func(n int, last string) Records {
		return func(yield func(Record) bool) {
			for i := range n {
				a := 0.5 * float64(i) / float64(n)
				if !yield(Record{Policy: assumptions.Policy{Attrs: map[string]string{"a": number(a), "b": number(1 - a)}}}) {
					return
				}
			}
			yield(Record{Policy: assumptions.Policy{Attrs: map[string]string{"a": "0.6", "b": last}}})
		}
	}
	ts := mustLoad(t, twoMapped("", ""))
	for n, kept := range map[int]bool{maxShareRows + 10: true, maxKeptRecords: false} {
		var b ShareBounds
		reads = 0
		for range 2 {
			if err := ts.WithRecords(counted(many(n, "0.4")), nil, &b).CheckBands("l"); err != nil {
				t.Error(err)
			}
		}
		if (reads == 1) != kept {
			t.Errorf("%d records: %d reads", n, reads)
		}
		if ts.WithRecords(many(n, "0.5"), nil, nil).CheckBands("l") == nil {
			t.Error("the last record was not checked")
		}
	}

	day := func(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }
	record := func(a, b, id string, issued time.Time) Record {
		r := Record{Policy: assumptions.Policy{Attrs: map[string]string{"a": a, "b": b, "c": "0.9"}}, ID: id, Issued: issued}
		if a == "" {
			delete(r.Attrs, "a")
		}
		return r
	}
	rows := slices.Values([]Record{record("0.6", "0.3", "p1", day(2020, 3, 8)), record("0.3", "0.6", "p2", day(2020, 3, 25)), record("0.3", "0.6", "p3", day(2021, 1, 1)), record("", "0.2", "p4", day(2020, 3, 8))})
	flat := func(second string) string {
		return "treaties:\n" + yrtLine("x", "quota_share: 0.6") + yrtLine("y", "quota_share: 0.5, "+second)
	}
	const dated = "applies_to: inforce_only, effective: "
	for _, tc := range []struct {
		name, first, then string
		reads             int
	}{
		{"another share", twoMapped("", ""), twoMapped("", "") + yrtLine("z", "excess_of_retention: 500000, quota_share: 0.1"), 1},
		{"a default", twoMapped("", ""), "treaties:\n" + yrtLine("x", "quota_share: {from_inforce: a, default: 0.2}") + yrtLine("z", "quota_share: 0.5"), 1},
		{"a recapture", twoMapped("", ""), twoMapped(", recapture_date: 2026-03-15", ""), 1},
		{"another column", twoMapped("", ""), twoMapped("", "") + yrtLine("z", "quota_share: {from_inforce: c}"), 2},
		{"the treaty field", twoMapped("", ""), twoMapped(", applies_to_treaty_field: true", ""), 2},
		{"rules", twoMapped("", ""), twoMapped("", "") + yrtLine("z", "excess_of_retention: 200000, quota_share: [{sex: F, value: 0.1}, {value: 0}]"), 2},
		{"dates not kept", twoMapped("", ""), twoMapped(", "+dated+"2020-03-15", ""), 2},
		{"another date", flat(dated + "2020-03-15"), flat(dated + "2020-03-01"), 1},
		{"dates kept", flat(dated + "2020-03-15"), flat("recapture_date: 2026-03-15"), 1},
		{"another valuation date", flat(dated + "2020-03-15"), flat(dated + "2020-03-15"), 2},
	} {
		var b ShareBounds
		reads = 0
		c := calendar(2025, 12, 31, 24)
		mustLoad(t, tc.first).On(c).WithRecords(counted(rows), nil, &b)
		if tc.name == "another valuation date" {
			c = calendar(2026, 1, 31, 24)
		}
		then := mustLoad(t, tc.then).On(c)
		got, want := then.WithRecords(counted(rows), nil, &b), then.WithRecords(rows, nil, nil)
		if reads != tc.reads {
			t.Errorf("%s: %d reads, want %d", tc.name, reads, tc.reads)
		}
		if g, w := fmt.Sprint(got.CheckBands("l")), fmt.Sprint(want.CheckBands("l")); g != w || !slices.Equal(got.UnreadShares(), want.UnreadShares()) || !slices.EqualFunc(got.Ladders(), want.Ladders(), sameLadder) {
			t.Errorf("%s: %s, want %s", tc.name, g, w)
		}
	}
}

// A treaty limited by issue date is judged on each record's own date, as the
// projection judges it (CoversIssued): in-force only before its effective
// date, new business only on it or later, in the in-force file too.
func TestBandsRecordsByIssueDate(t *testing.T) {
	issued := func(date, a, b string) Record {
		d, err := time.Parse("2006-01-02", date)
		if err != nil {
			t.Fatal(err)
		}
		return Record{Policy: assumptions.Policy{Attrs: map[string]string{"a": a, "b": b}}, Issued: d}
	}
	const inforce, sales = ", applies_to: inforce_only, effective: ", ", applies_to: new_business_only, effective: "
	for _, tc := range []struct {
		name, a, b string
		rows       []Record
		want       string
	}{
		{"in-force only, issued before", inforce + "2020-03-15", "", []Record{issued("2020-03-14", "0.6", "0.6")}, "120%"},
		{"in-force only, issued on it", inforce + "2020-03-15", "", []Record{issued("2020-03-15", "0.6", "0.6")}, ""},
		{"new only, issued before", sales + "2020-03-15", "", []Record{issued("2020-03-14", "0.6", "0.6")}, ""},
		{"new only, issued on it", sales + "2020-03-15", "", []Record{issued("2020-03-15", "0.6", "0.6")}, "120%"},
		{"in-force only, earlier in the month", inforce + "2020-03-15", "", []Record{issued("2020-03-08", "0.6", "0.6")}, "120%"},
		{"in-force only, later in the month", inforce + "2020-03-15", "", []Record{issued("2020-03-25", "0.6", "0.6")}, ""},
		{"new only, earlier in the month", sales + "2020-03-15", "", []Record{issued("2020-03-08", "0.6", "0.6")}, ""},
		{"new only, later in the month", sales + "2020-03-15", "", []Record{issued("2020-03-25", "0.6", "0.6")}, "120%"},
		{"replaced at a date", inforce + "2020-03-15", sales + "2020-03-15", []Record{issued("2020-03-14", "0.9", "0.9"), issued("2020-03-15", "0.9", "0.9")}, ""},
		{"overlapping dates", inforce + "2022-01-01", sales + "2020-01-01", []Record{issued("2021-06-01", "0.6", "0.6")}, "120%"},
		{"all, issued before", ", applies_to: all, effective: 2020-03-15", "", []Record{issued("2020-03-14", "0.6", "0.6")}, "120%"},
		{"all, issued on it", ", applies_to: all, effective: 2020-03-15", "", []Record{issued("2020-03-15", "0.6", "0.6")}, "120%"},
		{"valuation date", ", applies_to: new_business_only, effective: valuation_date", "", []Record{issued("2020-03-15", "0.6", "0.6")}, ""},
	} {
		ts := mustLoad(t, twoMapped(tc.a, tc.b))
		err := ts.WithRecords(slices.Values(tc.rows), nil, nil).CheckBands("l")
		if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", tc.name, tc.want, err)
		}
	}
	// With no records, a share the file gives counts only on the business
	// its treaty takes there.
	fixed := mustLoad(t, "treaties:\n"+yrtLine("m", "quota_share: {from_inforce: a}")+yrtLine("x", "quota_share: 0.6"+inforce+"2020-03-15")+yrtLine("y", "quota_share: 0.6"+sales+"2020-03-15"))
	if err := fixed.WithRecords(nil, nil, nil).CheckBands("l"); err != nil {
		t.Error(err)
	}
}

// Flat shares are checked on the records too when treaties limited by issue
// date are too large together for a policy of some issue date: only a policy
// the line has can be refused, in force or sold.
func TestFlatSharesByIssueDate(t *testing.T) {
	on := func(date string) Records {
		d, err := time.Parse("2006-01-02", date)
		if err != nil {
			t.Fatal(err)
		}
		return slices.Values([]Record{{Issued: d, ID: "p"}})
	}
	load := func(second string) *Treaties {
		return mustLoad(t, "treaties:\n"+yrtLine("first", "quota_share: 0.6")+yrtLine("second", "quota_share: 0.5, "+second))
	}
	const inforce, sales = "applies_to: inforce_only, effective: 2020-03-15", "applies_to: new_business_only, effective: 2020-03-15"
	for _, tc := range []struct {
		second, issued string
		want           string // in the message, "" when accepted
	}{
		{inforce, "2020-03-14", "(on policies issued before 2020-03-15, ceded from 2020-03-15) — 110% in total (first 60%, second 50%) on policy p, issued 2020-03-14."},
		{inforce, "2020-03-15", ""},
		{sales, "2020-03-14", ""},
		{sales, "2020-03-15", "(on policies issued on or after 2020-03-15, ceded from 2020-03-15) — 110% in total (first 60%, second 50%) on policy p, issued 2020-03-15."},
		{"applies_to: all, effective: 2020-03-15", "2020-03-14", "(from 2020-03-15) — 110%"},
		{"applies_to: all, effective: 2020-03-15", "2020-03-15", "(from 2020-03-15) — 110%"},
	} {
		ts := load(tc.second)
		if err := ts.CheckBands("l"); err == nil {
			t.Errorf("%s: with no records, accepted", tc.second)
		}
		for part, checked := range map[string]*Treaties{"in force": ts.WithRecords(on(tc.issued), nil, nil), "sold": ts.WithRecords(nil, on(tc.issued), nil)} {
			err := checked.CheckBands("l")
			if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s, %s on %s: want %q, got %v", tc.second, part, tc.issued, tc.want, err)
			}
		}
	}
	// Each part's policies are its own, and the words say which.
	err := load(sales).WithRecords(on("2020-03-14"), on("2020-04-01"), nil).CheckBands("l")
	if err == nil || !strings.Contains(err.Error(), "(on new business issued on or after 2020-03-15, ceded from 2020-03-15)") {
		t.Errorf("sold only: %v", err)
	}
	// No records are read for a set no policy can overfill, or with no date.
	fits := mustLoad(t, "treaties:\n"+yrtLine("x", "quota_share: 0.9, "+inforce)+yrtLine("y", "quota_share: 0.9, "+sales))
	if fits.NeedsRecords() || mustLoad(t, "treaties:\n"+yrtLine("x", "quota_share: 0.9")+yrtLine("y", "quota_share: 0.9")).NeedsRecords() || !load(inforce).NeedsRecords() {
		t.Error("NeedsRecords")
	}
	// Overlapping dates meet on the policies issued between them.
	both := mustLoad(t, "treaties:\n"+yrtLine("x", "quota_share: 0.6, applies_to: inforce_only, effective: 2022-01-01")+yrtLine("y", "quota_share: 0.6, applies_to: new_business_only, effective: 2020-01-01"))
	if err := both.WithRecords(on("2021-06-01"), nil, nil).CheckBands("l"); err == nil || !strings.Contains(err.Error(), "issued from 2020-01-01 and before 2022-01-01") {
		t.Errorf("between: %v", err)
	}
	if err := both.WithRecords(on("2019-06-01"), nil, nil).CheckBands("l"); err != nil {
		t.Error(err)
	}
}

// A treaty recaptured in or before a policy's first projected month never
// cedes it, so its share is not added to that policy's.
func TestSharesByRecaptureDate(t *testing.T) {
	c := calendar(2025, 12, 31, 24)
	for _, first := range []string{"quota_share: 0.6", "quota_share: {from_inforce: a}"} {
		ts := mustLoad(t, "treaties:\n"+yrtLine("first", first+", recapture_date: 2026-03-15")+yrtLine("second", "quota_share: 0.5")).On(c)
		if !ts.NeedsRecords() {
			t.Error("no records needed")
		}
		for month, over := range []bool{true, true, false, false} {
			rs := slices.Values([]Record{{Policy: assumptions.Policy{Attrs: map[string]string{"a": "0.6"}}, First: month}})
			for part, checked := range map[string]*Treaties{"in force": ts.WithRecords(rs, nil, nil), "sold": ts.WithRecords(nil, rs, nil)} {
				if err := checked.CheckBands("l"); (err != nil) != over {
					t.Errorf("%s, %s, from month %d: over %v, got %v", first, part, month, over, err)
				}
			}
		}
	}
}

func calendar(y, m, d, months int) *Calendar {
	c := &Calendar{Valuation: time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)}
	for t := range months {
		c.Starts = append(c.Starts, time.Date(y, time.Month(m), d+1, 0, 0, 0, 0, time.UTC).AddDate(0, t, 0))
	}
	c.End = c.Starts[0].AddDate(0, months, 0)
	return c
}

// The bands are cut where the projection's months are: two treaties whose
// dates overlap within a month never cede in the same one, and dates outside
// the projection make no band.
func TestBandsByMonth(t *testing.T) {
	c := calendar(2025, 12, 31, 24)
	for _, tc := range []struct{ until, from, want string }{
		{"2026-03-15", "2026-03-10", ""},
		{"2026-03-10", "2026-03-15", ""},
		{"2026-04-01", "2026-03-31", "(from 2026-03-31, until 2026-04-01) — 110%"},
		{"2026-01-31", "2026-01-02", ""},                          // the first month
		{"2025-12-31", "2025-06-01", ""},                          // recaptured by the valuation date
		{"2026-02-01", "2025-06-01", "(until 2026-02-01) — 110%"}, // in force before it
		{"2030-01-01", "2027-12-31", "(from 2027-12-31) — 110%"},  // the last month
		{"2030-01-01", "2028-01-01", ""},                          // past the horizon
	} {
		ts := mustLoad(t, "treaties:\n"+yrtLine("first", "quota_share: 0.6, recapture_date: "+tc.until)+yrtLine("second", "quota_share: 0.5, effective: "+tc.from)).On(c)
		if err := ts.CheckBands("l"); (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("until %s, from %s: want %q, got %v", tc.until, tc.from, tc.want, err)
		}
	}
}

func number(x float64) string { return strconv.FormatFloat(x, 'g', -1, 64) }
