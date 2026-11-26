package yamlx

import (
	"fmt"
	"testing"
	"time"
)

// canonicalDate gives what time.Parse(DateLayout, v) gives for every
// date it accepts, and accepts every YYYY-MM-DD text time.Parse does:
// every day of 1600 to 2400 and around the edges (month and day 00, 13, 29
// to 32, every year form), so ParseDate's results do not move.
func TestCanonicalDate(t *testing.T) {
	check := func(v string) {
		want, err := time.Parse(DateLayout, v)
		got, ok := canonicalDate(v)
		switch {
		case ok && err != nil:
			t.Fatalf("%q: canonicalDate accepts it, time.Parse refuses it (%v)", v, err)
		case !ok && err == nil && len(v) == 10:
			t.Fatalf("%q: time.Parse reads %v, canonicalDate does not", v, want)
		case ok && got != want:
			t.Fatalf("%q: %#v, want %#v", v, got, want)
		}
	}
	for y := 1600; y <= 2400; y++ {
		for m := 0; m <= 13; m++ {
			for d := 0; d <= 32; d++ {
				check(fmt.Sprintf("%04d-%02d-%02d", y, m, d))
			}
		}
	}
	for _, y := range []int{0, 1, 99, 100, 400, 999, 1000, 1900, 2000, 2100, 9999} {
		for _, md := range []string{"02-28", "02-29", "02-30", "12-31", "01-01"} {
			check(fmt.Sprintf("%04d-%s", y, md))
		}
	}
	for _, v := range []string{"", "2026-1-31", "2026-01-3", "2026/01/31", "20260131", "2026-01-31 ", " 2026-01-31", "2026-0a-31",
		"+026-01-31", "-026-01-31", "2026-01-31x", "2026--1-31", "2026-01-+1", "２０２６-01-31", "2026_01_31", "2026-001-31"} {
		check(v)
	}
}
