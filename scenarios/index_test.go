package scenarios

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
)

func loadIndex(t *testing.T, layout, csv string) (IndexLevels, error) {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "index.yaml"), layout)
	write(t, filepath.Join(dir, "index.csv"), csv)
	return LoadIndexLevels(filepath.Join(dir, "index.yaml"))
}

func TestLoadIndexLevelsFixture(t *testing.T) {
	l, err := LoadIndexLevels("../testdata/index_scenarios.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(l.Indices, ",") != "SP500,NDX" || len(l.Scenarios) != 3 || len(l.Scenarios[2].Levels) != 601 {
		t.Fatalf("indices %v, %d scenarios", l.Indices, len(l.Scenarios))
	}
	if k, err := l.IndexColumn("NDX"); err != nil || k != 1 {
		t.Fatalf("IndexColumn(NDX) = %d, %v", k, err)
	}
	if l.LayoutSHA256 == "" || l.DataSHA256 == "" {
		t.Error("missing source hashes")
	}
}

// Levels with a skipped month (repeating the one before), in hundreds, read
// by position; term returns inside the file and across its end (the last
// level repeats).
func TestIndexLevelsSparseAndTermReturns(t *testing.T) {
	l, err := loadIndex(t, `
file: {path: index.csv, header: false}
scenario: {position: 1}
time: {position: 2}
indices:
  - {index: EQ, position: 3, scale: 100}
`, "1,0,10\n1,1,11\n1,3,12.1\n2,0,10\n")
	if err != nil {
		t.Fatal(err)
	}
	s := l.Scenarios[0]
	if got := []float64{s.Level(0, 0), s.Level(2, 0), s.Level(3, 0), s.Level(99, 0)}; got[0] != 1000 || got[1] != 1100 || math.Abs(got[2]-1210) > 1e-9 || got[3] != got[2] {
		t.Fatalf("levels %v", got)
	}
	for _, c := range []struct {
		sc, start, term int
		want            float64
	}{{1, 0, 1, 0.1}, {1, 1, 2, 0.1}, {1, 0, 3, 0.21}, {1, 2, 12, 0.1}, {1, 5, 12, 0}, {2, 0, 12, 0}} {
		got, err := l.TermReturn(c.sc, c.start, c.term, 0)
		if err != nil || math.Abs(got-c.want) > 1e-12 {
			t.Errorf("TermReturn(%d, %d, %d) = %v, %v; want %v", c.sc, c.start, c.term, got, err, c.want)
		}
	}
	if _, err := l.TermReturn(3, 0, 12, 0); err == nil || !strings.Contains(err.Error(), "scenario 3 is not in") {
		t.Errorf("scenario 3: %v", err)
	}
}

func TestIndexLevelsRejected(t *testing.T) {
	head := "file: {path: index.csv}\nscenario: {column: scenario}\ntime: {column: month}\n"
	for _, c := range []struct{ layout, csv, want string }{
		{head + "indices:\n  - {index: EQ, column: EQ}\n", "scenario,month,EQ\n1,0,0\n", "EQ level = 0 must be positive"},
		{head + "indices:\n  - {index: EQ, column: EQ}\n", "scenario,month,EQ\n1,0,x\n", `EQ level "x" is not a number`},
		{head + "indices:\n  - {index: EQ, column: NOPE}\n", "scenario,month,EQ\n1,0,1\n", `header has no column "NOPE"`},
		{head, "scenario,month,EQ\n1,0,1\n", `missing required key "indices"`},
		{head + "indices:\n  - {index: S&P, column: EQ}\n", "scenario,month,EQ\n1,0,1\n", "must be letters, digits and _"},
		{head + "indices:\n  - {index: EQ, column: EQ}\n  - {index: EQ, column: EQ}\n", "scenario,month,EQ\n1,0,1\n", "listed twice"},
		{head + "indices:\n  - {index: EQ, column: EQ}\ntenors: []\n", "scenario,month,EQ\n1,0,1\n", `unknown field "tenors"`},
		{head + "indices:\n  - {index: EQ, column: EQ}\n", "scenario,month,EQ\n", "no levels"},
	} {
		if _, err := loadIndex(t, c.layout, c.csv); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("err %v, want mention of %q", err, c.want)
		}
	}
	l, err := loadIndex(t, head+"indices:\n  - {index: EQ, column: EQ}\n", "scenario,month,EQ\n1,0,1\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.IndexColumn("SP500"); err == nil || !strings.Contains(err.Error(), "index SP500 is not in") {
		t.Errorf("unknown index: %v", err)
	}
}
