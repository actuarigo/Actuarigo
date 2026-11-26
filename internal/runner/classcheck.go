package runner

// The class check at load (EM_2b): before any line projects, each
// in-force line's file is read for its (sex, smoker, class) combinations
// alone (projection.ClassCounts) and compared with the keyed tables its
// basis reads for every policy (assumptions.ClassGaps). A combination a
// table has no block for refuses the run, with every such combination and
// its records listed per input, rather than stopping on the first such
// record part-way through.

import (
	"bufio"
	"errors"
	"fmt"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// checkClasses runs the class check on the run's in-force lines; every
// line's refusal, joined. It is skipped with reject_rows (the records a
// table has no rates for are rejected one by one, the projection check's
// work) and with a record filter (the records out of scope are not read,
// so their classes do not count). A line whose basis, layout or file does
// not load is left to the run to report.
func checkClasses(o Options, sh shared, lines []projection.Line) error {
	if o.RejectRows || o.RecordFilter != nil {
		return nil
	}
	var errs []error
	for _, line := range lines {
		if line.SalesOnly() {
			continue
		}
		if err := checkLineClasses(line, sh); err != nil {
			errs = append(errs, fmt.Errorf("line %s: %w", line.Name, err))
		}
	}
	return errors.Join(errs...)
}

// checkLineClasses is one line's class check (checkClasses).
func checkLineClasses(line projection.Line, sh shared) error {
	// The run records each file as it loads it, in order (run_inputs.csv,
	// run_manifest.yaml): this read records none, the line's own load
	// does.
	sh.inputs = nil
	basis, err := loadBasis(line, sh)
	if err != nil {
		return nil
	}
	inputs := assumptions.ClassInputsOf(basis)
	if assumptions.ClassesCovered(inputs) { // no file can hold a combination without rates: nothing to read
		return nil
	}
	layout, _, err := lineLayout(line, basis, sh.inheritOf(line))
	if err != nil {
		return nil
	}
	f, err := yamlx.Open(line.Inforce)
	if err != nil {
		return nil
	}
	defer f.Close()
	counts, ok, err := projection.ClassCounts(bufio.NewReaderSize(f, 1<<20), layout, line.Name, line.KeepRecords)
	if err != nil || !ok {
		return nil
	}
	return assumptions.ClassGapsErr(assumptions.ClassGaps(inputs, counts))
}
