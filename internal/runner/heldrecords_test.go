package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash"
	"io"
	"math"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// countOpens runs o into out, counting by line the in-force files opened
// for their records (inforceOpened) and the line projections (engineRan);
// it returns the counts and the run log.
func countOpens(t *testing.T, o Options, out string) (opens, runs map[string]int, log string) {
	t.Helper()
	var mu sync.Mutex
	opens, runs = map[string]int{}, map[string]int{}
	inforceOpened = func(line string) { mu.Lock(); opens[line]++; mu.Unlock() }
	engineRan = func(line string) { mu.Lock(); runs[line]++; mu.Unlock() }
	defer func() { inforceOpened, engineRan = nil, nil }()
	var b bytes.Buffer
	o.Out, o.Log = out, &b
	if err := Run(context.Background(), o); err != nil {
		t.Fatalf("%v\n%s", err, b.String())
	}
	return opens, runs, b.String()
}

// timings are the run log's durations, which differ between two runs.
var timings = regexp.MustCompile(`\d+(\.\d+)?(ns|µs|ms|s|m)\b`)

// withoutHeldNote is a run log without the held records' fall-back note
// and its durations, and the number of notes taken out.
func withoutHeldNote(log string) (string, int) {
	var keep []string
	n := 0
	for _, l := range strings.SplitAfter(log, "\n") {
		if strings.HasPrefix(l, "note        ") && strings.Contains(l, "so the file is read again each time the line is projected") {
			n++
			continue
		}
		keep = append(keep, l)
	}
	return timings.ReplaceAllString(strings.Join(keep, ""), "<t>"), n
}

// heldCase is a run whose lines are projected more than once: the lines
// reading the scenarios (or the earned rate) and the times each opens its
// in-force file with held records.
type heldCase struct {
	name  string
	o     func(t *testing.T) Options
	opens map[string]int
	// notes are the fall-back notes the run logs when nothing can be held:
	// one for each line set-up projected more than once (0: one for each
	// line projected more than once).
	notes int
}

func heldCases() []heldCase {
	return []heldCase{
		{name: "scenarios", o: func(t *testing.T) Options {
			// whole_life reads no scenario (projected once); fda1 is
			// projected in each of three.
			return Options{Projection: withFixtureScenarios(t, writeScenarioProjection(t, "fda_three_scenarios.yaml")), Nonforfeiture: "none",
				Financials: "../../testdata/financials.yaml", Scenarios: "all", PolicySummary: true, LoadReport: true, Workers: 2, Batch: 2}
		}, opens: map[string]int{"whole_life": 1, "fda1": 1}},
		{name: "scenarios_seriatim", o: func(t *testing.T) Options {
			return Options{Projection: withFixtureScenarios(t, writeScenarioProjection(t, "fda_three_scenarios.yaml")), Nonforfeiture: "none",
				Financials: "../../testdata/financials.yaml", Scenarios: "all", PolicySummary: true, Seriatim: true, Workers: 1}
		}, opens: map[string]int{"whole_life": 1, "fda1": 1}},
		{name: "golden_main_scenarios", o: func(t *testing.T) Options {
			o := storeOptions("../../testdata/golden/inputs", "projection.yaml", "financials.yaml", "")
			o.Scenarios = "1-2"
			return o
		}},
		{name: "earned_passes", o: func(t *testing.T) Options {
			// One scenario: the FIA and IUL lines are projected on each pass
			// of the earned rate solve.
			return earnedOptions(earnedModel(t, nil), "")
		}, opens: map[string]int{"fia": 1, "iul": 1}},
		{name: "earned_scenarios_sensitivity", o: func(t *testing.T) Options {
			dir := earnedModel(t, map[string]string{
				"assets/interest_scenarios.csv": readFile(t, "../../testdata/earned_portfolio/assets/interest_scenarios.csv") +
					"2,0,0.0300,0.0320,0.0350,0.0380,0.0400\n2,60,0.0200,0.0220,0.0250,0.0280,0.0300\n",
				"sens_financials.yaml": "extends: financials.yaml\ninitial_surplus: 50000\n",
				"sensitivities.yaml":   "format_version: 2\nsensitivities:\n  - name: more_surplus\n    financials: sens_financials.yaml\n",
			})
			o := earnedOptions(dir, "")
			o.Scenarios, o.Sensitivities = "1,2", filepath.Join(dir, "sensitivities.yaml")
			// The base run reads each once for both scenarios and every pass;
			// the sensitivity, whose lines are prepared on its own set-up,
			// checks them (checkRecords) and reads them once more.
			return o
		}, opens: map[string]int{"fia": 3, "iul": 3}, notes: 4},
	}
}

// TestHeldRecordsReadOnce: a run projecting a line more than once (in
// several scenarios, on each pass of an earned rate solve) opens its
// in-force file once per reader set-up, and writes the same files as a run
// whose records are too large to hold (each projection reading the file
// again, as before), whose run log says so once a line, and differs in
// nothing else.
func TestHeldRecordsReadOnce(t *testing.T) {
	for _, c := range heldCases() {
		t.Run(c.name, func(t *testing.T) {
			o := c.o(t)
			held, heldOut := t.TempDir(), ""
			opens, runs, log := countOpens(t, o, held)
			heldOut = log
			repeated := 0
			for line, n := range runs {
				if n > 1 {
					repeated++
					if opens[line] >= n {
						t.Errorf("line %s: projected %d times and opened %d times", line, n, opens[line])
					}
				}
			}
			if repeated == 0 {
				t.Fatalf("no line projected more than once: %v", runs)
			}
			for line, want := range c.opens {
				if opens[line] != want {
					t.Errorf("line %s: opened %d times (projected %d), want %d", line, opens[line], runs[line], want)
				}
			}
			if _, n := withoutHeldNote(log); n != 0 {
				t.Errorf("the held run logs %d fall-back notes", n)
			}

			heldLimitForTest = 1 // nothing fits: every projection reads the file
			defer func() { heldLimitForTest = 0 }()
			read := t.TempDir()
			opensRead, runsRead, logRead := countOpens(t, o, read)
			heldLimitForTest = 0
			for line, n := range runsRead {
				if n != runs[line] {
					t.Errorf("line %s: projected %d times holding, %d reading", line, runs[line], n)
				}
				if n > 1 && opensRead[line] < n {
					t.Errorf("line %s: too large to hold, projected %d times and opened %d", line, n, opensRead[line])
				}
			}
			sameTree(t, held, read)
			a, _ := withoutHeldNote(strings.ReplaceAll(heldOut, held, "<out>"))
			b, notes := withoutHeldNote(strings.ReplaceAll(logRead, read, "<out>"))
			want := repeated
			if c.notes > 0 {
				want = c.notes
			}
			if notes != want {
				t.Errorf("the fall-back run logs %d notes, want %d:\n%s", notes, want, logRead)
			}
			if a != b {
				t.Errorf("the run logs differ beyond the fall-back notes:\n%s", lineDiff(a, b))
			}
		})
	}
}

// lineDiff lists the lines of a and b that differ, by position.
func lineDiff(a, b string) string {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	var out []string
	for i := range max(len(x), len(y)) {
		var l, r string
		if i < len(x) {
			l = x[i]
		}
		if i < len(y) {
			r = y[i]
		}
		if l != r {
			out = append(out, fmt.Sprintf("%d:\n  held %q\n  read %q", i+1, l, r))
		}
		if len(out) > 10 {
			break
		}
	}
	return strings.Join(out, "\n")
}

// TestHeldRecordsUnchanged runs every golden run (and the main run
// seriatim, and on two scenarios) holding every line's records, and checks
// that nothing the projections do changes a held model point or anything
// it points to: the records are shared by every later projection, so they
// must be read-only. Each model point's deep fingerprint (every field,
// through pointers, slices and maps, unexported ones included) is taken as
// it is held, before the engine projects it, and again when the run drops
// it.
func TestHeldRecordsUnchanged(t *testing.T) {
	var mu sync.Mutex
	seen := map[*heldRecords][][32]byte{}
	checked := 0
	heldSeen = func(h *heldRecords, mp *projection.ModelPoint) {
		f := fingerprint(mp)
		mu.Lock()
		seen[h] = append(seen[h], f)
		mu.Unlock()
	}
	heldReleased = func(line string, h *heldRecords) {
		mu.Lock()
		defer mu.Unlock()
		want := seen[h]
		got := append(slices.Clone(h.raw), h.grouped...)
		// The capture sees raw records and grouped ones interleaved as the
		// reader and grouping serve them: compare as multisets.
		var gotF [][32]byte
		for i := range got {
			gotF = append(gotF, fingerprint(&got[i]))
		}
		sortF := func(fs [][32]byte) {
			slices.SortFunc(fs, func(a, b [32]byte) int { return bytes.Compare(a[:], b[:]) })
		}
		sortF(want)
		sortF(gotF)
		if !slices.Equal(want, gotF) {
			t.Errorf("line %s: a held model point changed after it was held (%d held, %d seen)", line, len(gotF), len(want))
		}
		checked += len(gotF)
		delete(seen, h)
	}
	holdEvery = true
	defer func() { heldSeen, heldReleased, holdEvery = nil, nil, false }()

	const inputs = "../../testdata/golden/inputs"
	runs := slices.Clone(lineResultRuns)
	for _, r := range runs {
		t.Run(r.name, func(t *testing.T) {
			o := storeOptions(inputs, r.projection, r.financials, r.sensitivities)
			o.Out, o.Log = t.TempDir(), io.Discard
			if err := Run(context.Background(), o); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("main_seriatim_scenarios", func(t *testing.T) {
		o := storeOptions(inputs, "projection.yaml", "financials.yaml", "")
		o.Out, o.Log, o.Seriatim, o.Scenarios = t.TempDir(), io.Discard, true, "1-2"
		if err := Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}
	})
	if checked == 0 {
		t.Fatal("no record held")
	}
}

// fingerprint hashes everything a model point holds, through its
// pointers, slices and maps, unexported fields included.
func fingerprint(mp *projection.ModelPoint) [32]byte {
	h := sha256.New()
	fp(h, reflect.ValueOf(mp).Elem(), map[uintptr]bool{})
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

func fp(h hash.Hash, v reflect.Value, seen map[uintptr]bool) {
	var buf [8]byte
	num := func(u uint64) { binary.LittleEndian.PutUint64(buf[:], u); h.Write(buf[:]) }
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			num(0)
			return
		}
		num(1)
		if p := v.Pointer(); !seen[p] {
			seen[p] = true
			fp(h, v.Elem(), seen)
		}
	case reflect.Interface:
		if v.IsNil() {
			num(0)
			return
		}
		num(1)
		fp(h, v.Elem(), seen)
	case reflect.Struct:
		for i := range v.NumField() {
			fp(h, v.Field(i), seen)
		}
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.IsNil() {
			num(math.MaxUint64)
			return
		}
		num(uint64(v.Len()))
		for i := range v.Len() {
			fp(h, v.Index(i), seen)
		}
	case reflect.Map:
		if v.IsNil() {
			num(math.MaxUint64)
			return
		}
		var entries [][32]byte
		it := v.MapRange()
		for it.Next() {
			e := sha256.New()
			fp(e, it.Key(), seen)
			fp(e, it.Value(), seen)
			var s [32]byte
			copy(s[:], e.Sum(nil))
			entries = append(entries, s)
		}
		slices.SortFunc(entries, func(a, b [32]byte) int { return bytes.Compare(a[:], b[:]) })
		num(uint64(len(entries)))
		for _, e := range entries {
			h.Write(e[:])
		}
	case reflect.String:
		num(uint64(v.Len()))
		h.Write([]byte(v.String()))
	case reflect.Bool:
		if v.Bool() {
			num(1)
		} else {
			num(0)
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		num(uint64(v.Int()))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		num(v.Uint())
	case reflect.Float32, reflect.Float64:
		num(math.Float64bits(v.Float()))
	case reflect.Func, reflect.Chan, reflect.UnsafePointer:
		// Code, not data: whether it is set.
		if v.IsNil() {
			num(0)
		} else {
			num(1)
		}
	default:
		fmt.Fprint(h, v.Kind())
	}
}

// The fingerprint sees a change through a model point's pointers and maps,
// so TestHeldRecordsUnchanged would catch a write to what a held record
// points to.
func TestFingerprintSeesPointees(t *testing.T) {
	paid := 10.0
	mp := projection.ModelPoint{ID: "A", Attrs: map[string]string{"k": "v"}, PremiumsPaid: &paid, Premium: &projection.PremiumPattern{}}
	before := fingerprint(&mp)
	if fingerprint(&mp) != before {
		t.Fatal("the fingerprint is not stable")
	}
	for name, change := range map[string]func(){
		"pointer":        func() { paid = 11 },
		"map":            func() { mp.Attrs["k"] = "w" },
		"pointed struct": func() { mp.Premium.OnePayYear = true },
	} {
		change()
		if fingerprint(&mp) == before {
			t.Errorf("%s: a change is not seen", name)
		}
		before = fingerprint(&mp)
	}
}
