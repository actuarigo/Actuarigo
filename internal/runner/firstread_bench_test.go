package runner

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// firstReadLine is a line set up as a run sets it up (load, prepareLine),
// with its in-force file in memory: the first read's benchmark and its
// allocation guard read it through the run's own reader set-up
// (preparedLine.inforceReader: basis, product, keep rules, valuation date,
// treaties, block) and grouping (groupRecords).
type firstReadLine struct {
	sh   shared
	pl   *preparedLine
	data []byte
	n    int // records
}

// firstReadFDA is the BenchmarkHeldRecordsScenarios in-force file
// (writeHeldBench) of records records, on its FDA line.
func firstReadFDA(tb testing.TB, records int) *firstReadLine {
	tb.Helper()
	proj, _ := writeHeldBench(tb, records, 10)
	return newFirstReadLine(tb, proj, records)
}

// firstReadUL is the golden UL line's in-force file
// (testdata/golden/inputs/modelpoints_ul.csv) repeated with unique ids to
// records records, on the golden UL line's layout and basis.
func firstReadUL(tb testing.TB, records int) *firstReadLine {
	tb.Helper()
	in, err := filepath.Abs("../../testdata/golden/inputs")
	if err != nil {
		tb.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(in, "modelpoints_ul.csv"))
	if err != nil {
		tb.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
	var b strings.Builder
	b.WriteString(rows[0] + "\n")
	for i := range records {
		r := rows[1+i%(len(rows)-1)]
		id, rest, _ := strings.Cut(r, ",")
		fmt.Fprintf(&b, "%s_%07d,%s\n", id, i, rest)
	}
	dir := tb.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			tb.Fatal(err)
		}
		return p
	}
	inforce := write("inforce.csv", b.String())
	abs := func(name string) string { return filepath.Join(in, name) }
	proj := write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 11\ntime_step: monthly\ncash_flow_timing: 0.5\n"+
		"scenarios:\n  interest: "+abs("interest_scenarios_3.yaml")+"\n  index: "+abs("index_scenarios.yaml")+"\n  run: 1\n"+
		"lines_of_business:\n  - name: ul\n    product: ul\n    inforce: "+inforce+"\n    inforce_layout: "+abs("inforce/actuarigo_ul.yaml")+
		"\n    assumptions: "+abs("ul_av.yaml")+"\n")
	return newFirstReadLine(tb, proj, records)
}

func newFirstReadLine(tb testing.TB, proj string, records int) *firstReadLine {
	tb.Helper()
	o := Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Log: io.Discard}
	sh, lines, err := load(o, newRunInputs())
	if err != nil {
		tb.Fatal(err)
	}
	pl, err := prepareLine(lines[0], sh)
	if err != nil {
		tb.Fatal(err)
	}
	data, err := os.ReadFile(lines[0].Inforce)
	if err != nil {
		tb.Fatal(err)
	}
	return &firstReadLine{sh: sh, pl: pl, data: data, n: records}
}

// reader is the run's reader on the file in memory (openInforce's, with
// projectLine's unit check).
func (f *firstReadLine) reader(tb testing.TB) *projection.InforceReader {
	r, err := f.pl.inforceReader(bytes.NewReader(f.data), f.sh)
	if err != nil {
		tb.Fatal(err)
	}
	r.SetUnitCheck(f.pl.engine)
	return r
}

// build drains the reader: the records built and checked, not grouped.
func (f *firstReadLine) build(tb testing.TB) {
	r := f.reader(tb)
	n := 0
	for {
		_, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			tb.Fatal(err)
		}
		n++
	}
	if n != f.n {
		tb.Fatalf("read %d records, want %d", n, f.n)
	}
}

// records are the file's records, built and checked once.
func (f *firstReadLine) records(tb testing.TB) []projection.ModelPoint {
	r := f.reader(tb)
	var mps []projection.ModelPoint
	for {
		mp, err := r.Next()
		if errors.Is(err, io.EOF) {
			return mps
		}
		if err != nil {
			tb.Fatal(err)
		}
		mps = append(mps, mp)
	}
}

// group is the first read as a run makes it: the reader through
// groupRecords, drained. It returns the model points.
func (f *firstReadLine) group(tb testing.TB) int { return f.groupFrom(tb, f.reader(tb)) }

// groupFrom is src through groupRecords, drained.
func (f *firstReadLine) groupFrom(tb testing.TB, from projection.Source) int {
	src, c, err := groupRecords(f.pl.engine, from, "", "", io.Discard, nil)
	if err != nil {
		tb.Fatal(err)
	}
	n := 0
	for {
		_, err := src.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			tb.Fatal(err)
		}
		n++
	}
	if err := c.close(); err != nil {
		tb.Fatal(err)
	}
	return n
}

// BenchmarkFirstRead is the first read of an in-force file as a run makes
// it, on the FDA held-records file and a UL file at 5,000 and 200,000
// records: build (the reader drained: reading, conversion, building and
// checking the records), group (the same through the grouping) and
// grouping (grouping alone, on the records built once). It reports ns and
// allocations per record. Not
// run by go test ./...: go test ./internal/runner -run '^$' -bench FirstRead.
func BenchmarkFirstRead(b *testing.B) {
	for _, file := range []struct {
		name string
		make func(testing.TB, int) *firstReadLine
	}{{"fda", firstReadFDA}, {"ul", firstReadUL}} {
		for _, records := range []int{5000, 200000} {
			f := file.make(b, records)
			var built []projection.ModelPoint
			for _, step := range []string{"build", "group", "grouping"} {
				b.Run(fmt.Sprintf("%s/%d/%s", file.name, records, step), func(b *testing.B) {
					if step == "grouping" && built == nil {
						built = f.records(b)
					}
					var ms0, ms1 runtime.MemStats
					runtime.GC()
					runtime.ReadMemStats(&ms0)
					for b.Loop() {
						switch step {
						case "build":
							f.build(b)
						case "group":
							f.group(b)
						default:
							f.groupFrom(b, projection.NewSliceSource(built))
						}
					}
					runtime.ReadMemStats(&ms1)
					per := float64(b.N) * float64(records)
					b.ReportMetric(float64(b.Elapsed().Nanoseconds())/per, "ns/record")
					b.ReportMetric(float64(ms1.Mallocs-ms0.Mallocs)/per, "allocs/record")
				})
			}
		}
	}
}
