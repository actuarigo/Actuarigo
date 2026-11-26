package yamlx

import (
	"testing"
	"time"
)

func TestParseDate(t *testing.T) {
	want := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	for _, s := range []string{"2025-12-31", "2025/12/31", " 2025-12-31 "} {
		if d, err := ParseDate(s); err != nil || !d.Equal(want) {
			t.Errorf("ParseDate(%q) = %v, %v; want %v", s, d, err, want)
		}
	}
	for _, s := range []string{"", "31/12/2025", "2025-13-01", "2025-12"} {
		if _, err := ParseDate(s); err == nil || err.Error() != `date "`+s+`" must be YYYY-MM-DD` {
			t.Errorf("ParseDate(%q) error = %v", s, err)
		}
	}
}

func TestMonthEnd(t *testing.T) {
	for s, want := range map[string]string{
		"2026-02-28": "", "2028-02-29": "", "2026-04-30": "", "2026-12-31": "", "2026-01-31": "",
		"2026-01-15": "2026-01-31", "2026-01-30": "2026-01-31", "2028-02-28": "2028-02-29", "2026-12-01": "2026-12-31",
	} {
		d, err := ParseDate(s)
		if err != nil {
			t.Fatal(err)
		}
		err = MonthEnd("valuation_date", d)
		switch {
		case want == "" && err != nil:
			t.Errorf("%s: %v", s, err)
		case want != "" && (err == nil || err.Error() != "valuation_date "+s+" is not the last day of its month: a projection is valued at a month-end ("+want+")"):
			t.Errorf("%s: err = %v, want a refusal naming %s", s, err, want)
		}
	}
}
