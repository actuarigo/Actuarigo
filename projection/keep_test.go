package projection

import (
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

const (
	keepFile   = "../testdata/inforce/keep_records.csv"
	keepLayout = "../testdata/inforce/keep_records.yaml"
)

// keepRead reads the keep_records fixture through rules, as an FDA line,
// and returns the ids accepted, the rejections' reasons and the stats.
func keepRead(t *testing.T, rules []KeepRule, reject bool) ([]string, []string, ReadStats, *KeepTally, error) {
	t.Helper()
	l, err := LoadInforceLayout(keepLayout)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(keepFile)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ir, err := NewInforceReader(f, l)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.SetProduct(ProductFDA); err != nil {
		t.Fatal(err)
	}
	if err := ir.SetKeep("spda_a", rules); err != nil {
		return nil, nil, ReadStats{}, nil, err
	}
	var reasons []string
	if reject {
		ir.Reject = func(r Rejection) { reasons = append(reasons, r.Raw[0]+": "+r.Reason) }
	}
	var ids []string
	for {
		mp, err := ir.Next()
		if err == io.EOF {
			return ids, reasons, ir.Stats(), ir.KeepTally(), nil
		}
		if err != nil {
			return ids, reasons, ir.Stats(), ir.KeepTally(), err
		}
		ids = append(ids, mp.ID)
	}
}

// The status rule every case starts with leaves K7 (DTH, whose account
// value is not a number) out before the later rules test it.
var keepStatus = KeepRule{Field: "status", Test: KeepNotIn, Values: []string{"DTH"}}

// A rule of each test kind keeps and leaves out the right rows.
func TestKeepRecordsTests(t *testing.T) {
	for name, c := range map[string]struct {
		rule KeepRule
		want []string
	}{
		"in":       {KeepRule{Field: "status", Test: KeepIn, Values: []string{"ACT"}, LeftOut: []string{"SUR", "PND", "", "DTH"}}, []string{"K1", "K2", "K6"}},
		"in blank": {KeepRule{Field: "status", Test: KeepIn, Values: []string{"ACT", ""}, LeftOut: []string{"SUR", "PND", "DTH"}}, []string{"K1", "K2", "K5", "K6"}},
		"not_in":   {KeepRule{Field: "status", Test: KeepNotIn, Values: []string{"SUR", "PND"}}, []string{"K1", "K2", "K5", "K6"}},
		"above":    {KeepRule{Field: "account_value", Test: KeepAbove, Number: 0}, []string{"K1", "K3", "K4", "K5", "K6"}},
		"at_least": {KeepRule{Field: "issue_age", Test: KeepAtLeast, Number: 60}, []string{"K1", "K4", "K6"}},
		"below":    {KeepRule{Field: "issue_age", Test: KeepBelow, Number: 55}, []string{"K3", "K5"}},
		"at_most":  {KeepRule{Field: "issue_age", Test: KeepAtMost, Number: 55}, []string{"K2", "K3", "K5"}},
		"between":  {KeepRule{Field: "issue_age", Test: KeepBetween, Low: 50, High: 65}, []string{"K1", "K2", "K5", "K6"}},
		"blank":    {KeepRule{Field: "status", Test: KeepBlank, Blank: true}, []string{"K5"}},
		"nonblank": {KeepRule{Field: "status", Test: KeepBlank, Blank: false}, []string{"K1", "K2", "K3", "K4", "K6"}},
	} {
		t.Run(name, func(t *testing.T) {
			ids, _, st, tally, err := keepRead(t, []KeepRule{keepStatus, c.rule}, false)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(ids, c.want) {
				t.Fatalf("kept %v, want %v", ids, c.want)
			}
			if st.Read != 7 || st.Accepted != len(c.want) || st.LeftOut != 7-len(c.want) || st.Rejected != 0 {
				t.Fatalf("stats %+v", st)
			}
			if tally.LeftOut[0] != 1 || tally.LeftOut[1] != 6-len(c.want) || tally.Kept != len(c.want) {
				t.Fatalf("tally %+v", tally)
			}
		})
	}
}

// An undecided value stops the read, naming the line, field and value;
// with Reject it is rejected with that reason and the read goes on.
func TestKeepRecordsUndecided(t *testing.T) {
	rules := []KeepRule{{Field: "status", Test: KeepIn, Values: []string{"ACT"}, LeftOut: []string{"SUR", "DTH"}}}
	_, _, _, _, err := keepRead(t, rules, false)
	for _, want := range []string{"keep_records of line spda_a: status value PND is in neither in nor left_out; decide it", "status value (blank) is in neither"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("error %v, want %q", err, want)
		}
	}
	ids, reasons, st, _, err := keepRead(t, rules, true)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ids, []string{"K1", "K2", "K6"}) || len(reasons) != 2 || !strings.HasPrefix(reasons[0], "K4: ") || !strings.Contains(reasons[0], "PND is in neither") {
		t.Fatalf("kept %v, rejected %v", ids, reasons)
	}
	if st != (ReadStats{Read: 7, Accepted: 3, Rejected: 2, LeftOut: 2}) {
		t.Fatalf("stats %+v", st)
	}
}

// A number test on a cell that is not a number is a row error; a rule
// before it that leaves the row out leaves it out first (the order rule).
func TestKeepRecordsOrder(t *testing.T) {
	above := KeepRule{Field: "account_value", Test: KeepAbove, Number: 0}
	_, reasons, st, _, err := keepRead(t, []KeepRule{above}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(reasons) != 1 || !strings.HasPrefix(reasons[0], "K7: ") || !strings.Contains(reasons[0], `account_value "abc" is not a number`) {
		t.Fatalf("rejected %v", reasons)
	}
	if st != (ReadStats{Read: 7, Accepted: 5, Rejected: 1, LeftOut: 1}) {
		t.Fatalf("stats %+v", st)
	}
	if _, _, _, _, err := keepRead(t, []KeepRule{keepStatus, above}, false); err != nil {
		t.Fatalf("K7 left out by the first rule: %v", err)
	}
}

// A rule's field must be in the layout.
func TestKeepRecordsFieldNotInLayout(t *testing.T) {
	_, _, _, _, err := keepRead(t, []KeepRule{{Field: "channel", Test: KeepBlank}}, false)
	if want := "line spda_a: keep_records: field channel is not in layout keep_records fixture; declare it as an attribute"; err == nil || err.Error() != want {
		t.Fatalf("error %v, want %q", err, want)
	}
}

// The preview's tally: rows by rule, and the numeric fields' totals over
// the file and over the rows kept.
func TestKeepPreview(t *testing.T) {
	l, err := LoadInforceLayout(keepLayout)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(keepFile)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rules := []KeepRule{{Field: "status", Test: KeepIn, Values: []string{"ACT"}, LeftOut: []string{"SUR", "DTH"}}, {Field: "account_value", Test: KeepAbove}}
	tally, truncated, err := KeepPreview(f, l, "spda_a", rules, 0)
	if err != nil {
		t.Fatal(err)
	}
	if truncated || tally.Read != 7 || !reflect.DeepEqual(tally.LeftOut, []int{2, 1}) || tally.Kept != 2 || tally.Undecided != 2 {
		t.Fatalf("tally %+v (truncated %v)", tally, truncated)
	}
	i := -1
	for k, name := range tally.Fields {
		if name == "account_value" {
			i = k
		}
	}
	if i < 0 || tally.File[i] != 1100+520+210+310+2150 || tally.KeptTotals[i] != 1100+2150 {
		t.Fatalf("totals %v %v %v", tally.Fields, tally.File, tally.KeptTotals)
	}
	f.Seek(0, io.SeekStart)
	if tally, truncated, err := KeepPreview(f, l, "spda_a", rules, 3); err != nil || !truncated || tally.Read != 3 {
		t.Fatalf("first 3 rows: %+v, truncated %v, %v", tally, truncated, err)
	}
}

func TestKeepRuleText(t *testing.T) {
	rules := []KeepRule{
		{Field: "status", Test: KeepIn, Values: []string{"ACT", ""}},
		{Field: "account_value", Test: KeepAbove},
		{Field: "issue_age", Test: KeepBetween, Low: 20, High: 65.5},
		{Field: "plan", Test: KeepNotIn, Values: []string{"X"}},
		{Field: "plan", Test: KeepBlank},
		{Field: "face", Test: KeepAtLeast, Number: 1000},
	}
	want := "status in ACT, (blank); account_value above 0; issue_age between 20 and 65.5; plan not in X; plan is not blank; face at least 1000"
	if got := KeepRulesText(rules); got != want {
		t.Fatalf("%q, want %q", got, want)
	}
}

// keep_records in the projection file: read, and its mistakes.
func TestLoadSettingsKeepRecords(t *testing.T) {
	head := "valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\nlines_of_business:\n  - name: a\n    product: fda\n    inforce: a.csv\n    inforce_layout: a.yaml\n    assumptions: a.yaml\n"
	s, err := LoadSettings(writeTemp(t, "p.yaml", head+"    keep_records:\n      - field: status\n        in: [ACT, 1]\n        left_out: [PND, \"\"]\n      - field: account_value\n        above: 0\n      - {field: issue_age, between: [20, 65]}\n      - {field: plan_code, blank: false}\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []KeepRule{{Field: "status", Test: KeepIn, Values: []string{"ACT", "1"}, LeftOut: []string{"PND", ""}}, {Field: "account_value", Test: KeepAbove},
		{Field: "issue_age", Test: KeepBetween, Low: 20, High: 65}, {Field: "plan_code", Test: KeepBlank}}
	if !reflect.DeepEqual(s.Lines[0].KeepRecords, want) {
		t.Fatalf("rules %+v", s.Lines[0].KeepRecords)
	}
	for name, c := range map[string]struct{ body, want string }{
		"two tests":    {"    keep_records:\n      - {field: a, above: 0, below: 5}\n", "keep_records[0]: give one test, not above and below"},
		"no test":      {"    keep_records:\n      - {field: a}\n", "keep_records[0]: give one test"},
		"no field":     {"    keep_records:\n      - {above: 0}\n", "keep_records[0].field"},
		"left_out":     {"    keep_records:\n      - {field: a, not_in: [X], left_out: [Y]}\n", "left_out is allowed only with in"},
		"both":         {"    keep_records:\n      - {field: a, in: [X], left_out: [X]}\n", "X is in both in and left_out"},
		"between":      {"    keep_records:\n      - {field: a, between: [5, 1]}\n", "low 5 is above high 1"},
		"between len":  {"    keep_records:\n      - {field: a, between: [5]}\n", "give [low, high]"},
		"unknown key":  {"    keep_records:\n      - {field: a, equals: 5}\n", "equals"},
		"new business": {"    new_business: plan.yaml\n    keep_records:\n      - {field: a, above: 0}\n", "keep_records is not allowed on a line with new_business"},
	} {
		if _, err := LoadSettings(writeTemp(t, "p.yaml", head+c.body)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}
