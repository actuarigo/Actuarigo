package runner

import (
	"runtime/debug"
	"strings"
	"testing"
)

// readAllocsCeilings are the most allocations per record
// TestAllocsPerRecord allows on each BenchmarkFirstRead file, read as a
// run's first read makes it (the run's reader set-up, then grouping), at
// 5,000 records: the counts the in-force first read change reached (from
// 33.95 and 36.50 on main at 38a4a62). A change that lowers a count lowers
// its ceiling; one that raises it fails. The expense and commission items,
// with the attribute walk asking a value's type before boxing it: fda 4.54 to
// 4.49, ul 5.30 to 5.27.
var readAllocsCeilings = []struct {
	file    string
	ceiling float64
}{
	{"fda", 4.49},
	{"ul", 5.27},
}

// TestAllocsPerRecord counts the allocations of the first read per record
// and fails above its file's ceiling (readAllocsCeilings): the guard for
// the in-force read, as TestAllocsPerPolicy is for the projection.
func TestAllocsPerRecord(t *testing.T) {
	if raceEnabled || optimizationsOff() {
		t.Skip("allocation counts differ under -race and -gcflags=-N -l")
	}
	for _, c := range readAllocsCeilings {
		var f *firstReadLine
		switch c.file {
		case "fda":
			f = firstReadFDA(t, 5000)
		case "ul":
			f = firstReadUL(t, 5000)
		}
		f.group(t) // warm-up
		per := testing.AllocsPerRun(3, func() { f.group(t) }) / float64(f.n)
		t.Logf("%s: %.2f allocations per record (ceiling %.2f)", c.file, per, c.ceiling)
		switch {
		case per > c.ceiling+0.02:
			t.Errorf("%s: %.2f allocations per record, above the ceiling of %.2f: find the new allocation in the in-force reader or grouping", c.file, per, c.ceiling)
		case per < c.ceiling-0.02:
			t.Errorf("%s: %.2f allocations per record, below the ceiling of %.2f: lower its ceiling in readAllocsCeilings", c.file, per, c.ceiling)
		}
	}
}

// optimizationsOff reports whether the test binary was built with
// optimizations or inlining off (-gcflags=-N -l), as a debugger builds it.
func optimizationsOff() bool {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}
	for _, s := range info.Settings {
		if s.Key == "-gcflags" && (strings.Contains(s.Value, "-N") || strings.Contains(s.Value, "-l")) {
			return true
		}
	}
	return false
}
