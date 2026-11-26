package rungraph

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// TimingsFile is the name of the measured timings in a store's folder.
const TimingsFile = "timings.csv"

// keepRuns is how many runs of a (line, kind) the timings keep; their
// spread is the estimate's range.
const keepRuns = 5

// Timing is one run's total for a (line, kind): the work done and the
// seconds it took.
type Timing struct {
	Line, Kind         string
	Records, Scenarios int
	Seconds            float64
}

// Timings are the measured runs, oldest first.
type Timings struct{ Rows []Timing }

// rate is the lowest and highest seconds per record-scenario measured for a
// line and kind. A nil Timings, or none for the pair, is not ok.
func (t *Timings) rate(line, kind string) (lo, hi float64, ok bool) {
	if t == nil {
		return 0, 0, false
	}
	for _, r := range t.Rows {
		units := float64(r.Records) * float64(max(r.Scenarios, 1))
		if r.Line != line || r.Kind != kind || units <= 0 {
			continue
		}
		x := r.Seconds / units
		if !ok {
			lo, hi, ok = x, x, true
		}
		lo, hi = min(lo, x), max(hi, x)
	}
	return lo, hi, ok
}

// ReadTimings reads <dir>/timings.csv. A missing file is no timings; a
// malformed one is an error.
func ReadTimings(dir string) (*Timings, error) {
	f, err := os.Open(filepath.Join(dir, TimingsFile))
	if os.IsNotExist(err) {
		return &Timings{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rows, err := yamlx.NewCSVReader(f).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", TimingsFile, err)
	}
	t := &Timings{}
	for i, row := range rows {
		if i == 0 && len(row) > 0 && row[0] == "line" {
			continue
		}
		if len(row) != 5 {
			return nil, fmt.Errorf("%s line %d: want line, kind, records, scenarios, seconds", TimingsFile, i+1)
		}
		rec, e1 := strconv.Atoi(row[2])
		sc, e2 := strconv.Atoi(row[3])
		sec, e3 := yamlx.ParseFinite(row[4])
		if e1 != nil || e2 != nil || e3 != nil || rec < 0 || sc < 0 || sec < 0 {
			return nil, fmt.Errorf("%s line %d: records, scenarios and seconds must be non-negative numbers", TimingsFile, i+1)
		}
		t.Rows = append(t.Rows, Timing{Line: row[0], Kind: row[1], Records: rec, Scenarios: sc, Seconds: sec})
	}
	return t, nil
}

// Add appends a run's rows, keeping the last keepRuns of each (line, kind).
func (t *Timings) Add(rows []Timing) {
	t.Rows = append(t.Rows, rows...)
	var out []Timing
	for i, r := range t.Rows {
		later := 0
		for _, s := range t.Rows[i+1:] {
			if s.Line == r.Line && s.Kind == r.Kind {
				later++
			}
		}
		if later < keepRuns {
			out = append(out, r)
		}
	}
	t.Rows = out
}

// Write writes the timings to <dir>/timings.csv atomically.
func (t *Timings) Write(dir string) error {
	var b strings.Builder
	b.WriteString("line,kind,records,scenarios,seconds\n")
	for _, r := range t.Rows {
		fmt.Fprintf(&b, "%s,%s,%d,%d,%s\n", csvCell(r.Line), csvCell(r.Kind), r.Records, r.Scenarios, strconv.FormatFloat(r.Seconds, 'g', -1, 64))
	}
	return yamlx.WriteFileAtomic(filepath.Join(dir, TimingsFile), []byte(b.String()), 0o644)
}

func csvCell(s string) string {
	if strings.ContainsAny(s, ",\"\n\r") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}

// RunTimings are the report's finished projecting nodes (a liability line
// or a solve), summed by line and kind. Cached, failed and skipped nodes
// say nothing about speed.
func (r *Report) RunTimings(info func(id string) NodeInfo) []Timing {
	if info == nil {
		return nil
	}
	type key struct{ line, kind string }
	sums := map[key]*Timing{}
	for _, n := range r.Nodes {
		if n.State != Done || n.notRun {
			continue
		}
		in := info(n.ID)
		if !in.Projects && !in.SolveTarget {
			continue
		}
		k := key{in.Line, in.Kind}
		t := sums[k]
		if t == nil {
			t = &Timing{Line: in.Line, Kind: in.Kind, Scenarios: max(in.Scenarios, 1)}
			sums[k] = t
		}
		t.Records += in.Records
		t.Seconds += n.End.Sub(n.Start).Seconds()
		// A (line, kind) whose nodes run different scenario counts keeps
		// the records scaled to the first count, so records × scenarios is
		// the work done.
		if sc := max(in.Scenarios, 1); sc != t.Scenarios {
			t.Records += in.Records*sc/t.Scenarios - in.Records
		}
	}
	out := make([]Timing, 0, len(sums))
	for _, t := range sums {
		out = append(out, *t)
	}
	slices.SortFunc(out, func(a, b Timing) int {
		return strings.Compare(a.Kind+"\x00"+a.Line, b.Kind+"\x00"+b.Line)
	})
	return out
}

// UpdateTimings reads <dir>/timings.csv, adds this report's timings and
// writes it back atomically (done after each graph).
func UpdateTimings(dir string, r *Report, info func(id string) NodeInfo) error {
	rows := r.RunTimings(info)
	if len(rows) == 0 {
		return nil
	}
	t, err := ReadTimings(dir)
	if err != nil {
		return err
	}
	t.Add(rows)
	return t.Write(dir)
}
