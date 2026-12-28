package generate

// The output files: an interest rate layout YAML and its CSV
// (scenarios/interest.go), and an index levels layout and CSV
// (scenarios/index.go), and optional statistics. All files are staged
// before publication. The layouts carry a header comment naming the generator, the
// config, the seed, Actuarigo's version and the generation date.

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// decimals is the default CSV precision: well inside a
// double's, so a last-digit difference between architectures (1e-12
// relative at most) almost never shows.
const decimals = 10

// CheckDestinations checks the names a new generation will use without
// opening any output. Publishing checks them again as each new file is made.
func CheckDestinations(c *Config, p Plan) error {
	return checkDestinations(c, p, true)
}

func checkDestinations(c *Config, p Plan, createOnly bool) error {
	if p.Scenarios == 0 {
		return nil
	}
	outputs := []string{c.Output.Interest, csvBeside(c.Output.Interest)}
	if len(p.Indices) > 0 {
		outputs = append(outputs, c.Output.Index, csvBeside(c.Output.Index))
	}
	if c.Output.Stats != "" {
		outputs = append(outputs, c.Output.Stats)
	}
	reserved := append([]string{c.Path}, c.inputFiles...)
	switch c.Generator {
	case "airg":
		reserved = append(reserved, c.AIRG.History)
		if c.AIRG.Parameters != "default" {
			reserved = append(reserved, c.AIRG.Parameters)
		}
	case "deterministic", "ny7", "bma_sba":
		if c.Deterministic.Definition != "default" {
			reserved = append(reserved, c.Deterministic.Definition)
		}
	case "goes_import":
		reserved = append(reserved, c.GOES.File)
	}
	// An output cannot also be a folder needed by any of the outputs.
	// Reserve the folders before creating even the first one.
	for _, path := range outputs {
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		for dir := filepath.Dir(abs); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
			reserved = append(reserved, dir)
		}
	}
	readDir := os.ReadDir
	if !createOnly {
		// An internal caller may rematerialize its own output. It still
		// cannot write to any of its input names or overlap its outputs.
		readDir = func(string) ([]fs.DirEntry, error) { return nil, nil }
	}
	for _, path := range outputs {
		if err := yamlx.CheckDestination(readDir, os.Stat, path, reserved...); err != nil {
			return err
		}
		for _, r := range reserved {
			if yamlx.SamePath(os.Stat, path, r) {
				return yamlx.DestinationInUse(path)
			}
		}
		reserved = append(reserved, path)
	}
	return nil
}

type stagedOutput struct {
	final, tmp string
	f          *os.File
	info       fs.FileInfo
	published  bool
}

func stageOutput(final string) (*stagedOutput, error) {
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(filepath.Dir(final), ".actuarigo-generate-*.tmp")
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		os.Remove(f.Name())
		return nil, err
	}
	return &stagedOutput{final: final, tmp: f.Name(), f: f, info: info}, nil
}

func (o *stagedOutput) close() error {
	if err := o.f.Chmod(0o644); err != nil {
		return err
	}
	if err := o.f.Sync(); err != nil {
		return err
	}
	return o.f.Close()
}

// removeOwned leaves a file another process may have put in our file's place.
func (o *stagedOutput) removeOwned(path string) {
	if info, err := os.Lstat(path); err == nil && os.SameFile(info, o.info) {
		os.Remove(path)
	}
}

type csvOut struct {
	*stagedOutput
	w         *bufio.Writer
	line      []byte
	precision int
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
			b = strconv.AppendFloat(b, v+0, 'f', o.precision, 64) // +0: no "-0.0000000000"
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
		return err
	}
	return o.stagedOutput.close()
}

type writers struct {
	c        *Config
	p        Plan
	opt      Options
	interest *csvOut
	index    *csvOut
	staged   []*stagedOutput
}

func (w *writers) open(final string) (*stagedOutput, error) {
	o, err := stageOutput(final)
	if err == nil {
		w.staged = append(w.staged, o)
	}
	return o, err
}

func (w *writers) openCSV(final string, header []string) (*csvOut, error) {
	f, err := w.open(final)
	if err != nil {
		return nil, err
	}
	o := &csvOut{stagedOutput: f, precision: decimals, w: bufio.NewWriterSize(f.f, 1<<20)}
	if _, err := o.w.WriteString(strings.Join(header, ",") + "\n"); err != nil {
		return nil, err
	}
	return o, nil
}

func newWriters(c *Config, p Plan, opt Options) (*writers, error) {
	w := &writers{c: c, p: p, opt: opt}
	head := []string{"scenario", "time"}
	cols := append([]string(nil), head...)
	for _, t := range p.Tenors {
		cols = append(cols, t.Label)
	}
	var err error
	if w.interest, err = w.openCSV(csvBeside(c.Output.Interest), cols); err != nil {
		w.abort()
		return nil, err
	}
	if c.defaultNY7() {
		// Monthly fractions of a basis point must round-trip through the scenario file.
		w.interest.precision = -1
	}
	if len(p.Indices) > 0 {
		if w.index, err = w.openCSV(csvBeside(c.Output.Index), append(append([]string(nil), head...), p.Indices...)); err != nil {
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
	for _, o := range w.staged {
		o.f.Close()
		o.removeOwned(o.tmp)
		if o.published {
			o.removeOwned(o.final)
		}
	}
}

func (w *writers) stageBytes(path string, data []byte) error {
	o, err := w.open(path)
	if err != nil {
		return err
	}
	if _, err := o.f.Write(data); err != nil {
		return err
	}
	return o.close()
}

// finish stages the layouts and statistics alongside the CSVs, then
// publishes each complete file. The run rolls back on any failure.
func (w *writers) finish(st *stats) error {
	for _, o := range []*csvOut{w.interest, w.index} {
		if o == nil {
			continue
		}
		if err := o.close(); err != nil {
			return err
		}
	}
	if err := w.stageBytes(w.c.Output.Interest, []byte(w.interestLayout())); err != nil {
		return err
	}
	if w.index != nil {
		if err := w.stageBytes(w.c.Output.Index, []byte(w.indexLayout())); err != nil {
			return err
		}
	}
	if st != nil {
		if err := w.stageBytes(w.c.Output.Stats, st.csv()); err != nil {
			return err
		}
	}
	publish := os.Rename
	if w.opt.CreateOnly {
		publish = yamlx.PublishNewFile
	}
	for _, o := range w.staged {
		if err := publish(o.tmp, o.final); err != nil {
			return err
		}
		o.published = true
	}
	return nil
}

// header is the comment a layout starts with.
func (w *writers) header(what string) string {
	if w.opt.Header != "" {
		return w.opt.Header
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
	v := w.opt.Version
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
	fmt.Fprintf(&b, "name: %s\n", yamlx.QuoteTextScalar(w.p.Generator+" interest rate scenarios"))
	fmt.Fprintf(&b, "file:\n  path: %s\n", yamlx.TextScalar(filepath.Base(csvBeside(w.c.Output.Interest))))
	b.WriteString("scenario: {column: scenario}\ntime: {column: time}\n")
	fmt.Fprintf(&b, "rates: {type: %s, compounding: %s}\n", yamlx.TextScalar(w.p.Rates.Type), yamlx.TextScalar(w.p.Rates.Compounding))
	b.WriteString("tenors:\n")
	for _, t := range w.p.Tenors {
		fmt.Fprintf(&b, "  - {tenor: %s, column: %s}\n", yamlx.TextScalar(t.Label), yamlx.TextScalar(t.Label))
	}
	return b.String()
}

func (w *writers) indexLayout() string {
	var b strings.Builder
	b.WriteString(w.header("Index levels"))
	fmt.Fprintf(&b, "name: %s\n", yamlx.QuoteTextScalar(w.p.Generator+" index levels"))
	fmt.Fprintf(&b, "file:\n  path: %s\n", yamlx.TextScalar(filepath.Base(csvBeside(w.c.Output.Index))))
	b.WriteString("scenario: {column: scenario}\ntime: {column: time}\n")
	b.WriteString("indices:\n")
	for _, n := range w.p.Indices {
		fmt.Fprintf(&b, "  - {index: %s, column: %s}\n", yamlx.TextScalar(n), yamlx.TextScalar(n))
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
