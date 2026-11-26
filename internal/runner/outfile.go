package runner

import (
	"encoding/csv"
	"errors"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// fixed formats a number in an output file with the given decimals: a value
// within 1e-9 of 0 (an amount left by rounding once the policies have gone)
// is 0, and a value that rounds to 0 never shows a sign, so no file prints
// -0.000000.
func fixed(x float64, decimals int) string {
	if math.Abs(x) < 1e-9 {
		x = 0
	}
	s := strconv.FormatFloat(x, 'f', decimals, 64)
	if strings.HasPrefix(s, "-") && strings.Trim(s[1:], "0.") == "" {
		return s[1:]
	}
	return s
}

// outFile is an output file being written: to <name>.tmp in its own folder,
// renamed to its name by Close, so an output file is never half-written. A
// file a run does not rewrite stays as it was, and so does one whose writing
// fails or is aborted (Abort removes the temp file). Every output file goes
// through createOutput (an archtest checks).
type outFile struct {
	*os.File
	path string
	done bool
}

// tmpSuffix is what a file being written is named with.
const tmpSuffix = ".tmp"

// outputCreated, when set (by a test), sees each output file's path as it
// is started.
var outputCreated func(path string)

// createOutput starts writing the output file at path.
func createOutput(path string) (*outFile, error) {
	if outputCreated != nil {
		outputCreated(path)
	}
	seeOutput(path)
	f, err := os.Create(path + tmpSuffix)
	if err != nil {
		return nil, err
	}
	return &outFile{File: f, path: path}, nil
}

// Close finishes the file: it closes the temp file and renames it to the
// file's name. On an error the temp file is removed. A second Close, or a
// Close after Abort, does nothing.
func (o *outFile) Close() error {
	if o == nil || o.done {
		return nil
	}
	o.done = true
	err := o.File.Close()
	if err == nil {
		err = os.Rename(o.File.Name(), o.path)
	}
	if err != nil {
		os.Remove(o.File.Name())
	}
	return err
}

// Abort drops the file: it closes and removes the temp file, leaving any
// earlier file of that name as it was. It does nothing after Close.
func (o *outFile) Abort() {
	if o == nil || o.done {
		return
	}
	o.done = true
	o.File.Close()
	os.Remove(o.File.Name())
}

// flushClose flushes w and finishes f, or aborts f when w had an error.
func flushClose(w *csv.Writer, f *outFile) error {
	w.Flush()
	if err := w.Error(); err != nil {
		f.Abort()
		return err
	}
	return f.Close()
}

// writeCSV writes the output file at path: header, then what rows writes.
// The file is dropped when rows returns an error, or writing fails.
func writeCSV(path string, header []string, rows func(w *csv.Writer) error) error {
	f, err := createOutput(path)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	w.Write(header)
	if err := rows(w); err != nil {
		f.Abort()
		return err
	}
	return flushClose(w, f)
}

// csvOut is an output CSV file written over a run (rows added as they come)
// and finished by close or dropped by abort, whichever comes first.
type csvOut struct {
	f      *outFile
	w      *csv.Writer
	closed bool
}

// newCSVOut starts writing the output file at path.
func newCSVOut(path string) (csvOut, error) {
	f, err := createOutput(path)
	if err != nil {
		return csvOut{}, err
	}
	return csvOut{f: f, w: csv.NewWriter(f)}, nil
}

// abort drops the file unless it was closed.
func (c *csvOut) abort() {
	if !c.closed {
		c.closed = true
		c.f.Abort()
	}
}

// close finishes the file; nothing once closed or aborted.
func (c *csvOut) close() error {
	if c.closed {
		return nil
	}
	c.closed = true
	return flushClose(c.w, c.f)
}

// outputWatch records the output files started under a folder while it is
// watched (watchOutputs), so a scenario that fails can remove exactly what
// this run wrote for it, and nothing else in its folder.
type outputWatch struct {
	dir   string
	mu    sync.Mutex
	paths []string
}

// watches are the folders being watched.
var watches struct {
	mu   sync.Mutex
	list []*outputWatch
}

// watchOutputs starts recording the output files started under dir; stop
// ends it.
func watchOutputs(dir string) (w *outputWatch, stop func()) {
	w = &outputWatch{dir: filepath.Clean(dir)}
	watches.mu.Lock()
	watches.list = append(watches.list, w)
	watches.mu.Unlock()
	return w, func() {
		watches.mu.Lock()
		defer watches.mu.Unlock()
		watches.list = slices.DeleteFunc(watches.list, func(x *outputWatch) bool { return x == w })
	}
}

// seeOutput records path in each watch whose folder holds it.
func seeOutput(path string) {
	watches.mu.Lock()
	defer watches.mu.Unlock()
	path = filepath.Clean(path)
	for _, w := range watches.list {
		if strings.HasPrefix(path, w.dir+string(filepath.Separator)) {
			w.mu.Lock()
			w.paths = append(w.paths, path)
			w.mu.Unlock()
		}
	}
}

// remove removes the files recorded (and their temp files), then the
// folders in existed's keys that did not exist before (existed false) and
// are left empty, deepest first. Anything else in the folder stays.
func (w *outputWatch) remove(existed map[string]bool) error {
	w.mu.Lock()
	paths := slices.Clone(w.paths)
	w.mu.Unlock()
	for _, p := range paths {
		for _, f := range []string{p, p + tmpSuffix} {
			if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	dirs := slices.Collect(maps.Keys(existed))
	slices.SortFunc(dirs, func(a, b string) int { return len(b) - len(a) })
	for _, d := range dirs {
		if existed[d] {
			continue
		}
		if ents, err := os.ReadDir(d); err == nil && len(ents) == 0 {
			if err := os.Remove(d); err != nil {
				return err
			}
		}
	}
	return nil
}

// existing reports, for each folder, whether it exists now.
func existing(dirs ...string) map[string]bool {
	out := map[string]bool{}
	for _, d := range dirs {
		_, err := os.Stat(d)
		out[filepath.Clean(d)] = err == nil
	}
	return out
}

// WriteCSVFile writes a CSV output file outside a run (a reporting close's
// per-record file, US4: vm20_reserves.csv) through createOutput: its comment
// lines first ("# " each), then the header and the rows; the file is renamed
// into place only when complete.
func WriteCSVFile(path string, comments []string, header []string, rows [][]string) (err error) {
	f, err := createOutput(path)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Abort()
		}
	}()
	for _, c := range comments {
		if _, err := f.WriteString("# " + c + "\n"); err != nil {
			return err
		}
	}
	w := csv.NewWriter(f)
	if err := w.Write(header); err != nil {
		return err
	}
	if err := w.WriteAll(rows); err != nil {
		return err
	}
	return f.Close()
}
