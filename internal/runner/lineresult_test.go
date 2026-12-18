package runner

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The golden runs (internal/drift's goldenRuns, helpers_test.go): their
// inputs and options, here because the round trip reaches into the runner.
// TestLineResultRoundTrip checks the list covers every run under
// testdata/golden/expected.
var lineResultRuns = []struct{ name, projection, financials, sensitivities, strategy string }{
	{"main", "projection.yaml", "financials.yaml", "", ""},
	{"par", "projection_par.yaml", "none", "sensitivities.yaml", ""},
	{"alm", "projection_alm.yaml", "financials_alm.yaml", "", "assets_external"},
	{"wl", "projection_wl.yaml", "financials.yaml", "", ""},
	{"plt", "projection_plt.yaml", "financials.yaml", "", ""},
	{"av", "projection_av.yaml", "financials.yaml", "", ""},
	{"iul_loans", "projection_iul_loans.yaml", "financials.yaml", "", ""},
	{"rates", "projection_rates.yaml", "financials.yaml", "", ""},
	{"us_stat", "projection_us_stat.yaml", "financials.yaml", "", ""},
	{"structured_settlements", "projection_structured_settlement.yaml", "none", "", ""},
	{"items", "projection_items.yaml", "financials.yaml", "", ""},
}

// TestLineResultRoundTrip runs every golden run, the main run on two
// scenarios and a reject_rows run with bad rows and, for each line written
// (every scenario, every sensitivity), encodes its result, decodes it and
// writes the decoded result into a second folder: the two folders must be
// byte-identical. A field added to projection.Aggregate (or a result's
// other parts) that the encoding cannot carry fails here.
func TestLineResultRoundTrip(t *testing.T) {
	const inputs = "../../testdata/golden/inputs"
	var names []string
	for _, r := range lineResultRuns {
		names = append(names, r.name)
	}
	entries, err := os.ReadDir("../../testdata/golden/expected")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() && !slices.Contains(names, e.Name()) {
			t.Errorf("golden run %s is not in lineResultRuns", e.Name())
		}
	}
	for _, r := range lineResultRuns {
		t.Run(r.name, func(t *testing.T) {
			in := func(f string) string {
				if f == "" || f == "none" {
					return f
				}
				return filepath.Join(inputs, f)
			}
			o := Options{
				Projection:    in(r.projection),
				Nonforfeiture: in("nonforfeiture/preneed_us_snfl.yaml"), Financials: in(r.financials),
				Sensitivities: in(r.sensitivities), Strategy: r.strategy, PolicySummary: true, LoadReport: true,
				Workers: 1, Batch: 100, Log: io.Discard,
			}
			roundTrip(t, o)
		})
	}
	// Several scenarios (scenarios.go): a line reading none is projected
	// once into <out>/<line>/, the others into each scenario's folder.
	t.Run("main_scenarios", func(t *testing.T) {
		o := Options{
			Projection: filepath.Join(inputs, "projection.yaml"), Scenarios: "1-2",
			Nonforfeiture: filepath.Join(inputs, "nonforfeiture/preneed_us_snfl.yaml"),
			Financials:    filepath.Join(inputs, "financials.yaml"), PolicySummary: true, LoadReport: true,
			Workers: 1, Batch: 100, Log: io.Discard,
		}
		_, dirs := roundTrip(t, o)
		if !slices.ContainsFunc(dirs, func(d string) bool { return strings.HasPrefix(d, "scenario_2"+string(filepath.Separator)) }) {
			t.Errorf("no line written in scenario 2's folder: %v", dirs)
		}
		if !slices.ContainsFunc(dirs, func(d string) bool { return !strings.Contains(d, string(filepath.Separator)) }) {
			t.Errorf("no line projected once, outside the scenario folders: %v", dirs)
		}
	})
	// reject_rows with bad rows: rejected_records.csv is replayed.
	t.Run("reject_rows", func(t *testing.T) {
		o := Options{Projection: withPVReserves(t, badRowsProjection(t)), Nonforfeiture: "none",
			Financials: "../../testdata/financials.yaml", PolicySummary: true, LoadReport: true, RejectRows: true,
			Workers: 1, Batch: 100, Log: io.Discard}
		sawReasons = false
		out, dirs := roundTrip(t, o)
		if _, err := os.Stat(filepath.Join(out, dirs[0], "rejected_records.csv")); err != nil {
			t.Errorf("no rejected_records.csv to round trip: %v", err)
		}
		if !sawReasons {
			t.Error("no rejected reasons to round trip")
		}
	})
}

// sawReasons is set by roundTrip when a line's result carries rejected
// reasons (lineInfo.rejectedReasons, VB01_1f).
var sawReasons bool

// roundTrip runs o into a temporary folder and, for each line written,
// encodes its result, decodes it and writes the decoded result into a
// second folder, then checks each line's two folders are byte-identical.
// It returns the run's output folder and the line folders, relative to it.
func roundTrip(t *testing.T, o Options) (out string, lineDirs []string) {
	t.Helper()
	root := t.TempDir()
	out = filepath.Join(root, "out")
	again := filepath.Join(root, "again")
	o.Out, o.keepStreamed = out, true
	lineWritten = func(pl *preparedLine, o Options, sh shared, dir string, lr *lineResult) error {
		var buf bytes.Buffer
		if err := encodeLineResult(&buf, lr); err != nil {
			return err
		}
		back, err := decodeLineResult(&buf)
		if err != nil {
			return err
		}
		if back == nil {
			t.Fatalf("%s: the result read back is a miss", dir)
		}
		// rejectedReasons (VB01_1f) writes no file: compare it directly.
		if !reflect.DeepEqual(back.info.rejectedReasons, lr.info.rejectedReasons) {
			t.Errorf("%s: rejected reasons read back %v, want %v", dir, back.info.rejectedReasons, lr.info.rejectedReasons)
		}
		if lr.info.rejectedReasons != nil {
			sawReasons = true
		}
		if !back.serves(o) {
			t.Fatalf("%s: the result read back does not serve the run", dir)
		}
		pl.adopt(back)
		rel, err := filepath.Rel(out, dir) // a sensitivity writes under out too
		if err != nil {
			return err
		}
		lineDirs = append(lineDirs, rel)
		return pl.writeLine(o, sh, filepath.Join(again, rel), back)
	}
	defer func() { lineWritten = nil }()
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if len(lineDirs) == 0 {
		t.Fatal("no line written")
	}
	for _, rel := range lineDirs {
		sameFolder(t, filepath.Join(out, rel), filepath.Join(again, rel))
	}
	return out, lineDirs
}

// A stored result missing a part the run writes is a miss (serves false),
// not an error at replay: a result without a load report read by a run
// that writes one, and a result encoded without its streamed files.
func TestLineResultServes(t *testing.T) {
	back := func(lr *lineResult) *lineResult {
		t.Helper()
		var buf bytes.Buffer
		if err := encodeLineResult(&buf, lr); err != nil {
			t.Fatal(err)
		}
		got, err := decodeLineResult(&buf)
		if err != nil || got == nil {
			t.Fatalf("decode: %v, %v", got, err)
		}
		return got
	}

	// Projected with load_report off (no report), replayed with it on.
	noReport := back(&lineResult{info: &lineInfo{}, streamed: []streamedFile{}})
	if noReport.serves(Options{LoadReport: true}) {
		t.Error("a result without a load report serves a run that writes load_report.csv")
	}
	if !noReport.serves(Options{}) {
		t.Error("a result without a load report does not serve a run that writes none")
	}
	if err := noReport.writeLoadReport(filepath.Join(t.TempDir(), "load_report.csv"), "", nil); err == nil {
		t.Error("writeLoadReport wrote a load report the result does not hold")
	}

	// Encoded without its streamed files (keepStreamed off).
	noStreamed := back(&lineResult{info: &lineInfo{}, loadReportCSV: []byte("section,key,value\n")})
	if noStreamed.serves(Options{}) || noStreamed.serves(Options{LoadReport: true}) {
		t.Error("a result read back without its streamed files serves a run")
	}
	// The same result before encoding is projected, not replayed: it serves.
	if !(&lineResult{info: &lineInfo{}}).serves(Options{}) {
		t.Error("a projected result without kept streamed files does not serve")
	}

	// Both parts held: it serves.
	full := back(&lineResult{info: &lineInfo{}, loadReportCSV: []byte("section,key,value\n"), streamed: []streamedFile{}})
	if !full.serves(Options{LoadReport: true}) {
		t.Error("a result holding its load report and streamed files does not serve")
	}
}

// sameFolder fails unless folders a and b hold the same files (not
// recursing) with the same bytes.
func sameFolder(t *testing.T, a, b string) {
	t.Helper()
	files := func(dir string) map[string][]byte {
		out := map[string][]byte{}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Type()&fs.ModeType != 0 {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			out[e.Name()] = data
		}
		return out
	}
	fa, fb := files(a), files(b)
	for name, data := range fa {
		other, ok := fb[name]
		switch {
		case !ok:
			t.Errorf("%s: %s not written from the decoded result", a, name)
		case !bytes.Equal(data, other):
			t.Errorf("%s: %s differs when written from the decoded result", a, name)
		}
	}
	for name := range fb {
		if _, ok := fa[name]; !ok {
			t.Errorf("%s: %s written only from the decoded result", a, name)
		}
	}
	if len(fa) == 0 {
		t.Errorf("%s: no files", a)
	}
}
