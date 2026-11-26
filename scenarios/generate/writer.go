package generate

// The output files: an interest rate layout YAML and its CSV
// (scenarios/interest.go), and an index levels layout and CSV
// (scenarios/index.go), each CSV written as <name>.tmp and renamed when
// complete. The layouts carry a header comment naming the generator, the
// config, the seed, Actuarigo's version and the generation date.

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// decimals is the precision every value is written with: well inside a
// double's, so a last-digit difference between architectures (1e-12
// relative at most) almost never shows.
const decimals = 10

type csvOut struct {
	final, tmp string
	f          *os.File
	w          *bufio.Writer
	line       []byte
}

func openCSV(final string, header []string) (*csvOut, error) {
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return nil, err
	}
	o := &csvOut{final: final, tmp: final + ".tmp"}
	f, err := os.OpenFile(o.tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, err
	}
	o.f, o.w = f, bufio.NewWriterSize(f, 1<<20)
	if _, err := o.w.WriteString(strings.Join(header, ",") + "\n"); err != nil {
		return nil, err
	}
	return o, nil
}

// rows writes a scenario's rows: scenario,time,values.
func (o *csvOut) rows(k int, vals [][]float64) error {
	for t, row := range vals {
		b := o.line[:0]
		b = strconv.AppendInt(b, int64(k), 10)
		b = append(b, ',')
		b = strconv.AppendInt(b, int64(t), 10)
		for _, v := range row {
			b = append(b, ',')
			b = strconv.AppendFloat(b, v+0, 'f', decimals, 64) // +0: no "-0.0000000000"
		}
		b = append(b, '\n')
		o.line = b
		if _, err := o.w.Write(b); err != nil {
			return err
		}
	}
	return nil
}

func (o *csvOut) close() error {
	if err := o.w.Flush(); err != nil {
		o.f.Close()
		return err
	}
	if err := o.f.Sync(); err != nil {
		o.f.Close()
		return err
	}
	return o.f.Close()
}

type writers struct {
	c        *Config
	p        Plan
	version  string
	fixed    string // Options.Header, or "" for the default header
	interest *csvOut
	index    *csvOut
	written  []string // files in place, removed if the run fails after
}

func newWriters(c *Config, p Plan, version string) (*writers, error) {
	w := &writers{c: c, p: p, version: version}
	head := []string{"scenario", "time"}
	cols := append([]string(nil), head...)
	for _, t := range p.Tenors {
		cols = append(cols, t.Label)
	}
	var err error
	if w.interest, err = openCSV(csvBeside(c.Output.Interest), cols); err != nil {
		return nil, err
	}
	if len(p.Indices) > 0 {
		if w.index, err = openCSV(csvBeside(c.Output.Index), append(append([]string(nil), head...), p.Indices...)); err != nil {
			w.abort()
			return nil, err
		}
	}
	return w, nil
}

func (w *writers) write(k int, b *ScenarioBuf) error {
	if err := w.interest.rows(k, b.Rates); err != nil {
		return err
	}
	if w.index != nil {
		return w.index.rows(k, b.Levels)
	}
	return nil
}

// abort removes everything the run wrote.
func (w *writers) abort() {
	for _, o := range []*csvOut{w.interest, w.index} {
		if o != nil {
			o.f.Close()
			removeAll(o.tmp)
		}
	}
	removeAll(w.written...)
}

// finish closes the CSVs, renames them into place and writes the layouts.
func (w *writers) finish() error {
	for _, o := range []*csvOut{w.interest, w.index} {
		if o == nil {
			continue
		}
		if err := o.close(); err != nil {
			return err
		}
		if err := os.Rename(o.tmp, o.final); err != nil {
			return err
		}
		w.written = append(w.written, o.final)
	}
	if err := yamlx.WriteFileAtomic(w.c.Output.Interest, []byte(w.interestLayout()), 0o644); err != nil {
		return err
	}
	w.written = append(w.written, w.c.Output.Interest)
	if w.index != nil {
		if err := yamlx.WriteFileAtomic(w.c.Output.Index, []byte(w.indexLayout()), 0o644); err != nil {
			return err
		}
		w.written = append(w.written, w.c.Output.Index)
	}
	return nil
}

// header is the comment a layout starts with.
func (w *writers) header(what string) string {
	if w.fixed != "" {
		return w.fixed
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s written by actuarigo generate: do not edit; regenerate from the config.\n", what)
	fmt.Fprintf(&b, "# generator: %s\n", w.p.Generator)
	fmt.Fprintf(&b, "# config: %s\n", filepath.ToSlash(w.c.Path))
	if w.p.Generator == "airg" {
		fmt.Fprintf(&b, "# seed: %d\n", w.c.Seed)
		fmt.Fprintf(&b, "# mean reversion point used: %s\n", strconv.FormatFloat(w.p.MRP, 'f', -1, 64))
		if w.p.MRPNote != "" {
			fmt.Fprintf(&b, "# %s\n", w.p.MRPNote)
		}
	}
	if w.p.Note != "" {
		fmt.Fprintf(&b, "# %s\n", w.p.Note)
	}
	if line := w.p.PublishedLine(w.c.GOES.Set); line != "" {
		fmt.Fprintf(&b, "# %s\n", line)
	}
	v := w.version
	if v == "" {
		v = "dev"
	}
	fmt.Fprintf(&b, "# actuarigo version: %s\n", v)
	start := w.c.ValuationDate
	if !w.p.StartDate.IsZero() { // an imported set starts on its file's date
		start = w.p.StartDate
	}
	fmt.Fprintf(&b, "# valuation date: %s; generated: %s\n", start.Format(yamlx.DateLayout), time.Now().Format(yamlx.DateLayout))
	fmt.Fprintf(&b, "# %d scenarios, months 0 to %d\n", w.p.Scenarios, w.p.Months)
	return b.String()
}

func (w *writers) interestLayout() string {
	var b strings.Builder
	b.WriteString(w.header("Interest rate scenarios"))
	fmt.Fprintf(&b, "name: %q\n", w.p.Generator+" interest rate scenarios")
	fmt.Fprintf(&b, "file:\n  path: %s\n", filepath.Base(csvBeside(w.c.Output.Interest)))
	b.WriteString("scenario: {column: scenario}\ntime: {column: time}\n")
	fmt.Fprintf(&b, "rates: {type: %s, compounding: %s}\n", w.p.Rates.Type, w.p.Rates.Compounding)
	b.WriteString("tenors:\n")
	for _, t := range w.p.Tenors {
		fmt.Fprintf(&b, "  - {tenor: %s, column: %s}\n", t.Label, t.Label)
	}
	return b.String()
}

func (w *writers) indexLayout() string {
	var b strings.Builder
	b.WriteString(w.header("Index levels"))
	fmt.Fprintf(&b, "name: %q\n", w.p.Generator+" index levels")
	fmt.Fprintf(&b, "file:\n  path: %s\n", filepath.Base(csvBeside(w.c.Output.Index)))
	b.WriteString("scenario: {column: scenario}\ntime: {column: time}\n")
	b.WriteString("indices:\n")
	for _, n := range w.p.Indices {
		fmt.Fprintf(&b, "  - {index: %s, column: %s}\n", n, n)
	}
	return b.String()
}

// readBack loads the written files through the engine's loaders: a set
// that does not load is an error, and is removed.
func (w *writers) readBack(p Plan) error {
	r, err := scenarios.LoadInterestRates(w.c.Output.Interest)
	if err != nil {
		return fmt.Errorf("the written interest rate scenarios do not load: %w", err)
	}
	if len(r.Scenarios) != p.Scenarios {
		return fmt.Errorf("the written interest rate scenarios have %d scenarios, not %d", len(r.Scenarios), p.Scenarios)
	}
	if w.index != nil {
		l, err := scenarios.LoadIndexLevels(w.c.Output.Index)
		if err != nil {
			return fmt.Errorf("the written index levels do not load: %w", err)
		}
		if len(l.Scenarios) != p.Scenarios {
			return fmt.Errorf("the written index levels have %d scenarios, not %d", len(l.Scenarios), p.Scenarios)
		}
	}
	return nil
}
