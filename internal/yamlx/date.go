package yamlx

import (
	"fmt"
	"strings"
	"time"
)

// DateLayout is the engine's date form, YYYY-MM-DD (ISO 8601): what every
// writer writes and the form ParseDate prefers.
const DateLayout = "2006-01-02"

// ParseDate reads a date in a YAML file or a fixed-format date column:
// YYYY-MM-DD (preferred) or YYYY/MM/DD, around spaces. In-force columns read
// through a layout keep the layout's own date_format.
func ParseDate(s string) (time.Time, error) {
	v := strings.TrimSpace(s)
	if t, ok := canonicalDate(v); ok {
		return t, nil
	}
	for _, layout := range []string{DateLayout, "2006/01/02"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("date %q must be YYYY-MM-DD", s)
}

// MonthEnd refuses a date that is not the last calendar day of its month
// (2026-02-28 and 2028-02-29 pass, 2026-01-30 and 2028-02-28 fail): a
// projection is valued at a month-end, so its months start on the 1st. key
// names the field in the message, which names the month-end to use.
func MonthEnd(key string, t time.Time) error {
	last := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, t.Location())
	if t.Day() == last.Day() {
		return nil
	}
	return fmt.Errorf("%s %s is not the last day of its month: a projection is valued at a month-end (%s)",
		key, t.Format(DateLayout), last.Format(DateLayout))
}

// canonicalDate reads v when it is a valid YYYY-MM-DD date, as
// time.Parse(DateLayout, v) does (TestCanonicalDate), without its general
// layout machinery: the form every in-force date takes once its layout has
// converted it. Anything else is not ok, and ParseDate reads it as before.
func canonicalDate(v string) (time.Time, bool) {
	if len(v) != 10 || v[4] != '-' || v[7] != '-' {
		return time.Time{}, false
	}
	n := 0
	for _, i := range [8]int{0, 1, 2, 3, 5, 6, 8, 9} {
		c := v[i]
		if c < '0' || c > '9' {
			return time.Time{}, false
		}
		n = n*10 + int(c-'0')
	}
	y, m, d := n/10000, n/100%100, n%100
	if m < 1 || m > 12 || d < 1 || d > daysIn(m, y) {
		return time.Time{}, false
	}
	return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC), true
}

// daysIn is the number of days in month m of year y.
func daysIn(m, y int) int {
	switch m {
	case 2:
		if y%4 == 0 && (y%100 != 0 || y%400 == 0) {
			return 29
		}
		return 28
	case 4, 6, 9, 11:
		return 30
	}
	return 31
}
