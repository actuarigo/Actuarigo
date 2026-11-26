package gui

import "testing"

// A rate or share is read from its unit: the decimal boxes and their
// percent echo (V0a) follow the field table, not a list of keys.
func TestRateUnit(t *testing.T) {
	for unit, want := range map[string][2]bool{
		"annual":                        {true, false},
		"annual q":                      {true, false},
		"annual, per 1 of NAR":          {true, false},
		"annual, share of book value":   {true, true},
		"annual, over the curve":        {true, false},
		"rate":                          {true, false},
		"share of premium":              {true, true},
		"share of account value a year": {true, true},
		"share ceded":                   {true, true},
		"annual, per 1,000 of NAR":      {false, false},
		"per year":                      {false, false},
		"× table":                       {false, false},
		"months":                        {false, false},
		"":                              {false, false},
	} {
		if r, s := rateUnit(unit); r != want[0] || s != want[1] {
			t.Errorf("rateUnit(%q) = %v, %v; want %v, %v", unit, r, s, want[0], want[1])
		}
	}
}

// Every field of the field table and of the documents' schemas carries
// the flags its unit gives.
func TestRateFlagsFromUnits(t *testing.T) {
	check := func(where string, fs []assumptionField) {
		for _, f := range fs {
			if r, s := rateUnit(f.Unit); f.Rate != r || f.Share != s {
				t.Errorf("%s %s (unit %q): rate %v share %v", where, f.Key, f.Unit, f.Rate, f.Share)
			}
		}
	}
	check("liability", assumptionFields)
	seen := false
	for kind, s := range documentSchemas {
		check(string(kind), s.Fields)
		for _, f := range s.Fields {
			check(string(kind)+" item", f.Item)
			seen = seen || f.Rate
		}
	}
	if !seen {
		t.Error("no document field is a rate")
	}
	for _, f := range assumptionFields {
		if f.Key == "expenses.pct_of_premium" && (!f.Rate || !f.Share) {
			t.Errorf("expenses.pct_of_premium is not a share: %+v", f)
		}
	}
}
