package scenarios

import (
	"os"
	"path/filepath"
	"testing"
)

// The starting curve CSV reports its lines after a quoted cell over two lines
// (moved from the generator's tests with the reader).
func TestCurveCSVLines(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := write("curve.csv", "Tenor,Rate\n\"1y\n\",0.04\n  \n5y,0.05\n")
	if rows, err := readCurveCSV(p); err != nil || len(rows) != 2 {
		t.Errorf("curve: %d rows, %v", len(rows), err)
	}
	p = write("bad_curve.csv", "tenor,rate\n\"1y\n\",0.04\n5y,abc\n")
	if _, err := readCurveCSV(p); err == nil || err.Error() != p+`: line 4: rate "abc" is not a number` {
		t.Errorf("curve: %v", err)
	}
	p = write("short_curve.csv", "tenor,rate\n5y\n")
	if _, err := readCurveCSV(p); err == nil || err.Error() != p+": line 2: the row has 1 cells, expected at least 2" {
		t.Errorf("curve: %v", err)
	}
}

func TestCurveDeclaredBetweenRows(t *testing.T) {
	for _, tc := range []struct {
		header string
		want   float64
	}{
		{"# between rows: legacy source commentary\n", .04},
		{"# actuarigo table: 1\n# between rows: step\n", .03},
	} {
		p := filepath.Join(t.TempDir(), "curve.csv")
		if err := os.WriteFile(p, []byte(tc.header+"tenor,rate\n1y,0.03\n3y,0.05\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		c, err := ReadStartingCurve(nil, &p, nil, p)
		if err != nil {
			t.Fatal(err)
		}
		spots, err := AnnualSpots(c.Tenors, c.Values, c.Rates)
		if err != nil || spots[24] != tc.want {
			t.Fatalf("%q: at 2 years is %g, %v, want %g", tc.header, spots[24], err, tc.want)
		}
	}
}
